---
title: QMD Documentation Search
description: Build an incremental documentation index in a separate job, persist it with cache-memory, and search it from the agent through QMD.
sidebar:
  order: 820
---

:::caution[Experimental]
QMD documentation search is experimental and may change.
:::

[QMD](https://github.com/tobi/qmd) (Query Markup Documents) combines BM25 keyword search, vector similarity search, and local LLM reranking. In gh-aw, a shared agentic workflow file supplies an indexing job, cache-memory, and an MCP search server, so agents can search documentation without checking out the source repository.

This page covers [QMD v2.8.3](https://github.com/tobi/qmd/releases/tag/v2.8.3), the latest upstream release at the time of writing. It requires Node.js 22 or newer and is published as `@tobilu/qmd`.

## Index/Search Pattern

Separate corpus preparation from agent execution:

```mermaid
flowchart LR
    previous[Previous cache-memory snapshot] --> indexing[Incremental indexing job]
    source[Documentation checkout] --> indexing
    indexing --> artifact[Current-run index artifact]
    artifact --> agent[Agent job: search and retrieve]
    agent --> publish[Cache-memory publication]
    publish --> next[Snapshot for the next run]
```

The indexing job restores the previous snapshot, checks out documentation, runs `qmd update` (reconciling added, changed, and removed documents), then runs `qmd embed` (processing content that still needs embeddings). Do not use `qmd embed --force` on every run: it discards the incremental benefit.

The agent job receives the new snapshot through an artifact and searches a working copy. gh-aw's cache-memory lifecycle persists the snapshot, not the search tool.

**The artifact is the same-run handoff; cache-memory is the cross-run handoff.** Jobs have separate filesystems, `restore-memory: true` does not publish custom-job changes, and a `needs` dependency alone does not make the indexing job's files available. Without an artifact download, the agent could search an older restored cache.

### Example Shared Workflow

Keep the integration in a shared workflow file and import it from the consuming workflow. The example uses a local `shared/qmd.md`; adjust the import path for your repository.

```aw wrap title=".github/workflows/docs-search.md"
---
on: workflow_dispatch
engine: copilot
permissions:
  contents: none
  copilot-requests: write
checkout: false
imports:
  - shared/qmd.md
---

# Documentation Search

Use QMD to find documentation about workflow permissions.
Search the docs collection, retrieve relevant passages, and summarize them
with document references. Do not update collections or regenerate embeddings.
```

The shared component indexes Markdown documentation in a deterministic custom job. Only that job needs `contents: read`; the consumer disables checkout and uses QMD's search and retrieval tools.

```aw wrap title=".github/workflows/shared/qmd.md"
---
tools:
  cache-memory:
    - id: qmd
      key: qmd-docs-v2.8.3
      allowed-extensions: [".sqlite", ".yml"]

jobs:
  indexing:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    restore-memory: true
    env:
      INDEX_PATH: /tmp/gh-aw/qmd-work/index.sqlite
      QMD_CONFIG_DIR: /tmp/gh-aw/qmd-work
      QMD_FORCE_CPU: "1"
      CI: ""
    steps:
      - uses: actions/checkout@v7
        with:
          persist-credentials: false
          sparse-checkout: docs
      - uses: actions/setup-node@v7
        with:
          node-version: "24"
      - name: Install QMD
        run: npm install -g @tobilu/qmd@2.8.3
      - name: Prepare index and collection
        run: |
          mkdir -p /tmp/gh-aw/qmd-work
          if [ -f /tmp/gh-aw/cache-memory-qmd/index.sqlite ]; then
            cp /tmp/gh-aw/cache-memory-qmd/index.sqlite "$INDEX_PATH"
          fi
          python3 - <<'PY'
          import json, os
          from pathlib import Path
          config = {
              "collections": {
                  "docs": {
                      "path": str(Path(os.environ["GITHUB_WORKSPACE"]) / "docs"),
                      "pattern": "**/*.md",
                  }
              }
          }
          (Path(os.environ["QMD_CONFIG_DIR"]) / "docs.yml").write_text(json.dumps(config))
          PY
      - name: Update documents and missing embeddings
        run: |
          qmd --index docs update
          qmd --index docs embed
      - name: Snapshot the index
        run: |
          python3 - <<'PY'
          import os, sqlite3
          from pathlib import Path
          root = Path("/tmp/gh-aw/cache-memory-qmd")
          root.mkdir(parents=True, exist_ok=True)
          with sqlite3.connect(os.environ["INDEX_PATH"]) as source:
              with sqlite3.connect(root / "index.sqlite") as target:
                  source.backup(target)
          PY
          cp /tmp/gh-aw/qmd-work/docs.yml /tmp/gh-aw/cache-memory-qmd/docs.yml
      - uses: actions/upload-artifact@v7
        with:
          name: qmd-index
          path: |
            /tmp/gh-aw/cache-memory-qmd/index.sqlite
            /tmp/gh-aw/cache-memory-qmd/docs.yml
          if-no-files-found: error
          retention-days: 1

  agent:
    needs: [indexing]

pre-agent-steps:
  - uses: actions/download-artifact@v8
    with:
      name: qmd-index
      path: /tmp/gh-aw/cache-memory-qmd
  - name: Prepare search working copy
    run: |
      test -s /tmp/gh-aw/cache-memory-qmd/index.sqlite
      mkdir -p /tmp/gh-aw/qmd-search
      cp /tmp/gh-aw/cache-memory-qmd/index.sqlite /tmp/gh-aw/qmd-search/index.sqlite
      cp /tmp/gh-aw/cache-memory-qmd/docs.yml /tmp/gh-aw/qmd-search/docs.yml

mcp-servers:
  qmd:
    container: node:24-bookworm
    entrypoint: npx
    entrypointArgs: ["--yes", "@tobilu/qmd@2.8.3", "--index", "docs", "mcp"]
    mounts:
      - /tmp/gh-aw/qmd-search:/tmp/gh-aw/qmd-search:rw
    env:
      INDEX_PATH: /tmp/gh-aw/qmd-search/index.sqlite
      QMD_CONFIG_DIR: /tmp/gh-aw/qmd-search
      QMD_FORCE_CPU: "1"
      CI: ""
    allowed: [query, get, multi_get, status]
---
```

The configuration is regenerated from the current checkout path on each run, so no runner-specific path carries over. JSON is valid YAML, so QMD reads the generated `docs.yml`. Explicit `--index docs` avoids adopting a checked-out `.qmd/index.yml`.

SQLite's backup API produces a consistent, standalone snapshot. Keep the active database and its WAL/shared-memory sidecars outside cache-memory. The default extension policy rejects SQLite files, so this example allows `.sqlite` and `.yml` explicitly. The MCP server gets only a disposable search copy; its bookkeeping writes do not change the next run's corpus.

`CI` must be empty: QMD v2.8.3 treats any nonempty value, including `"false"`, as its test-mode switch, which disables real LLM operations. `QMD_FORCE_CPU=1` selects CPU execution. For GPU indexing, choose a GPU runner for `jobs.indexing.runs-on` and remove that override; the search server can still run on CPU.

The Node container installs the pinned QMD package at startup. For production, use a digest-pinned image with QMD and its native dependencies preinstalled. Embedding and reranking models download on demand; provision them ahead of time when startup latency or network restrictions matter.

### Persistence and Failure Handling

A missing cache is a cold start: generate the collection configuration, build the index, and embed it in full. A corrupt database or failed indexing command must fail the indexing job, not silently fall back to an old snapshot. A missing current-run artifact must likewise block search.

gh-aw appends the run ID to the cache save key and generates stable restore prefixes, so do not put `${{ github.run_id }}` in the configured `key`. Change the key when the corpus definition, embedding model, or incompatible QMD/index format changes. Actions caches are immutable, branch-scoped, and evictable; cache-memory is an optimization, not an authoritative document store.

Publication happens after the agent job. With threat detection enabled, the generated `update_cache_memory` job publishes only after successful agent execution, detector acceptance, memory validation, and an eligible trigger; otherwise the agent-job cache action persists the snapshot. If publication fails, the next run starts from the last published snapshot and repeats the missing work. See [Cache access boundaries](/gh-aw/reference/cache-memory/#cache-access-boundaries).

For a separately scheduled indexing workflow, share a compatible cache-memory key/scope and set `restore-only: true` on the search workflow's memory entry. The search workflow reads the latest accessible published snapshot and cannot assume a refresh ran for its trigger. Record the indexed source revision and time in a JSON manifest (allow `.json`), and define a freshness limit and cache-miss behavior. Do not reconstruct compiler-generated integrity prefixes or bypass them with a hand-written cache save.

Keep model downloads in a separate dependency cache, not cache-memory. QMD stores them in `$XDG_CACHE_HOME/qmd/models` (or `~/.cache/qmd/models`). Models are often much larger than the document database; include the model identity, platform, and QMD version in the cache key, and provide the downloads when that cache misses.

## Search and Retrieval in QMD v2.8.3

The MCP server exposes four tools:

| Tool | Purpose |
|------|---------|
| `query` | Combine typed lexical, vector, or hypothetical-document searches with reciprocal rank fusion and optional reranking |
| `get` | Retrieve a document by path or docid, optionally limiting the line range |
| `multi_get` | Retrieve multiple documents by glob, comma-separated paths, or docids |
| `status` | Inspect index health and collections |

The MCP `query` tool requires `searches`, an array of 1-10 objects. Use `lex` for BM25 keywords, `vec` for semantic questions, and `hyde` for a hypothetical passage describing the answer. The first sub-query receives twice the fusion weight.

```json
{
  "searches": [
    {"type": "lex", "query": "permissions contents"},
    {"type": "vec", "query": "How can an agent search documentation without cloning the repository?"}
  ],
  "collections": ["docs"],
  "intent": "Least-privilege agent jobs",
  "limit": 5,
  "minScore": 0.3,
  "rerank": true
}
```

`intent` gives disambiguation context and is not a search query. `collections` must be an array; the MCP tool ignores the singular `collection`. `candidateLimit` sets the reranking pool (default 40), and `rerank: false` skips reranking for lower latency. Unknown parameter names are silently ignored, so verify names when results appear unscoped.

Use `get` with `file`, `fromLine`, and `maxLines` to retrieve only the needed passages. Indexed contents stay retrievable without the checkout; prefer docids or `qmd://` references over runner-specific absolute paths.

For CLI clients, `qmd search` (keyword), `qmd vsearch` (vector), and `qmd query` (hybrid, with query expansion and reranking) are available. Use `--format json` for structured output or `--format files` for file references.

## Release Compatibility and Security

QMD v2.8.3 uses MCP protocol revision `2026-07-28`. Stdio stays compatible with older clients; HTTP is sessionless and uses the newer discovery and request-header contract. The example uses stdio through the MCP gateway.

Project-local configuration requires approval for update hooks, paths outside the project, and custom model URIs. Do not set `QMD_TRUST_UPDATE_HOOKS=1` or `QMD_TRUST_LOCAL_CONFIG=1` to bypass those checks for untrusted checkouts. The example generates its own collection configuration and runs no project-defined update commands.

HTTP mode (`qmd mcp --http`) defaults to `localhost:8181`, exposes `/mcp`, `/query` (alias `/search`), and `/health`, and validates `Origin` and `Host` headers. Off-host exposure needs authentication outside QMD; do not disable the allowlists to expose an unauthenticated index.

## Learn More

- [Imports](/gh-aw/reference/imports/) - Reusing shared agentic workflow files
- [Custom Steps and Jobs](/gh-aw/reference/steps-jobs/) - Job dependencies, memory restoration, and pre-agent hooks
- [Cache Memory](/gh-aw/reference/cache-memory/) - Persistence, validation, branch scope, and cache access
- [Using MCPs](/gh-aw/guides/mcps/) - Custom server configuration and transport
- [QMD v2.8.3 README](https://github.com/tobi/qmd/blob/v2.8.3/README.md) - Release-specific CLI, MCP, and SDK reference
