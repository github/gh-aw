---
description: Reference for repo-memory with wiki backend (`wiki: true`) and comment-memory managed comment persistence.
---

# Memory Backends: Wiki and Comment Memory

Load this file only after the [memory decision guide](memory.md#quick-decision-guide) selects `repo-memory` with `wiki: true` or `comment-memory`.

## `repo-memory` with `wiki: true` — GitHub Wiki Backend

`repo-memory` variant that stores files in the **GitHub Wiki** (`<repo>.wiki.git`) instead of a branch.

### When to use

- Structured, human-readable documentation pages
- Knowledge for **human consumption** (browsable wikis)
- Living knowledge base or FAQ

### Configuration

```yaml
tools:
  repo-memory:
    wiki: true
    allowed-extensions: [".md"]
```

The compiler creates a separate `push_repo_memory` job with `contents: write`; the main agent job stays read-only.

Use GitHub Wiki conventions: `[[Page Name]]` for internal links, hyphens instead of spaces in filenames.

### Tradeoffs

| ✅ Pros | ❌ Cons |
|---|---|
| Browsable in the GitHub Wiki UI | Produces Git commits to wiki repo |
| Great for human-readable knowledge bases | Restricted to `.md` files in practice |
| Standard Markdown with wiki link syntax | Less suitable for structured JSON state |
| Separate from main repo history | |

---

## `comment-memory` — Managed Comment Persistence

Uses a `<gh-aw-comment-memory>` XML block in an issue/PR comment as persistent memory. The agent edits markdown files under `/tmp/gh-aw/comment-memory/`; the safe-output processor syncs changes back to the managed comment.

### When to use

- Workflow notes/statuses visible inline on the triggering issue or PR
- State tied to a specific issue or PR lifecycle
- Running track records (status tables, checklists, summaries) readable without leaving the issue

Do NOT use for high-volume ephemeral state (use `cache-memory`), long-lived knowledge bases (use `repo-memory`), or cross-issue data.

### Configuration

```yaml
tools:
  comment-memory: true   # enable with defaults
```

Advanced:

```yaml
tools:
  comment-memory:
    memory-id: status          # Optional: identifier in XML marker (default: "default")
    target: triggering         # Optional: "triggering" (default), "*", or explicit number
    target-repo: owner/other   # Optional: cross-repository
    max: 1                     # Optional: max updates per run (default: 1)
    footer: false              # Optional: omit AI-generated footer (default: true)
```

### How it works

1. **Pre-agent**: reads `<gh-aw-comment-memory id="<memory-id>">` and writes to `/tmp/gh-aw/comment-memory/<memory_id>.md`.
2. **Agent**: edits the markdown file directly — no safe-output tool call needed.
3. **Post-agent**: processor reads edited file and upserts the managed comment, replacing only the XML-fenced block.

Multiple memory IDs in one comment are supported; each maps to a separate `*.md` file.

### Tradeoffs

| ✅ Pros | ❌ Cons |
|---|---|
| Visible in GitHub UI inline on the issue/PR | Requires `issues:write` or `pull-requests:write` |
| No separate branch or cache | One comment block per `memory-id` per target |
| Agent edits plain markdown — no tool call needed | Not suited for large structured data |
| Tied to issue/PR lifecycle | Not available without a triggering issue or PR |
