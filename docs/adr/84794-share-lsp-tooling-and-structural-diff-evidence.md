# ADR-84794: Share LSP Tooling Across Engines and Add Structural Diff Evidence

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84794](https://github.com/github/gh-aw/pull/84794)

> This record describes the original proposal. For current configuration and
> language coverage, see [`tools.lsp`](../src/content/docs/reference/tools.md#language-server-protocol-lsp).

## Context

Before this PR, the top-level `lsp` field applied only to the Copilot engine. The PR body describes three consumers that need the same server selection and provisioning but are configured independently:

- the native Copilot agent LSP,
- read-only MCP symbol tools (`list_symbols` and `get_symbol`) for JavaScript and TypeScript on Copilot, Claude, and Codex,
- post-agent structural diffs that compare before and after snapshots.

Forces:

- Native `servers` overrides must not change MCP or structural analysis, and structural evidence must not depend on the agent engine.
- MCP symbol tools query a bounded pre-agent snapshot, not the live checkout, so opaque symbol IDs stay valid across turns on the same backend.
- Structural analysis runs after the agent, so it needs offline, isolated language servers and bounded input.
- Retained source snapshots may contain sensitive or proprietary content.
- The bundled PHP server's license restricts unattended use.
- Structural evidence must be deterministic and observational. It must not affect agent inputs or authorization.

## Decision

Make `tools.lsp` the single registry for language-server selection and provisioning. Three independently configured consumers read from it:

1. **Native agent LSP** (Copilot only) uses `servers` overrides and generates the `lspServers` block.
2. **MCP symbol tools** expose read-only `list_symbols` and `get_symbol` over a bounded pre-agent snapshot.
3. **Structural diffs** capture before and after snapshots, run a dependency-free Node.js LSP client against isolated, offline servers, and publish the result.

Specifically:

- `tools.lsp.languages` selects built-in servers. `tools.lsp.servers` declares custom servers. The legacy top-level `lsp` still works, and `gh aw fix` migrates it to `tools.lsp.servers`.
- `structural-diffs: true` is the unfiltered shorthand. `structural-diff.includes` and `structural-diff.excludes` select checkout-relative paths before either snapshot reads source. Exclusions take precedence.
- Structural analysis supports Bash, Go, JavaScript, Markdown, Python, TypeScript, and YAML. Java, Ruby, and Rust remain native-only. The built-in PHP selector is removed.
- Evidence appears in the Unified Agent Session as compact, versioned edit fingerprints, groups, provenance, and coverage. Missing capabilities and textual fallback are explicit. Reports omit raw paths and source.
- Edit grouping is deterministic. It borrows the grouping step from Deligiannis et al. (arXiv:2612.06202, §4.1), not that paper's AST analysis or LLM clustering.

## Alternatives Considered

1. **Reuse the native agent LSP for structural diffs.** Rejected. Structural evidence would depend on the Copilot engine and on native `servers` overrides, and it would run during the agent job instead of in isolated post-agent analysis. The PR requires that native overrides leave structural analysis unaffected.
2. **Give MCP tools a live view of the checkout.** Rejected. The checkout changes during a run, so symbol IDs would not stay valid across turns. The PR binds IDs to a pre-agent snapshot and marks them stale when that backend is replaced.
3. **Adopt the cited paper's AST analysis or LLM-based clustering for edit grouping.** Rejected. Evidence must be reproducible, so the PR borrows only the deterministic grouping step.

## Consequences

Positive:

- One registry governs server selection and installation, so the three consumers agree on servers and versions.
- Structural evidence works without native agent LSP and without the Copilot engine.
- Analysis uses isolated, offline servers and bounded snapshots, and it publishes deterministic, versioned evidence.
- Evidence is observational only and does not affect agent inputs or authorization.

Negative:

- The screened source snapshot is retained for one day and can contain sensitive or proprietary content, even though reports omit raw paths and source.
- The PR adds install paths for Bash, Go, Markdown, Python, TypeScript, YAML, and Java (with its own JDK), plus a hand-written LSP client and snapshot pipeline. This raises the maintenance surface.
- Structural coverage is uneven: Java, Ruby, and Rust are native-only, and PHP is removed.
- The PR does not verify live Docker or runner conformance. The TLC model is bounded and is not proof of runtime isolation.
