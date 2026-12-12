# ADR-87784: Resolve Imported Tools and MCP Servers from Ordered Imported Frontmatters

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87776](https://github.com/github/gh-aw/issues/87776), [PR #87784](https://github.com/github/gh-aw/pull/87784)

## Context

Imported workflows contribute `tools` and `mcp-servers` configuration. The import resolver serialized each import's `tools` and `mcp-servers` sections into newline-delimited JSON strings (`ImportsResult.MergedTools` and `MergedMCPServers`). Three consumers then parsed those strings back into maps:

- the compiler's tools resolution,
- `gh aw doctor` token discovery (`pkg/cli/doctor_tokens.go`),
- the bash-allowlist and CLI-proxy codemods (`pkg/cli/codemod_bash_allowlist_unsupported_engine.go`).

This round trip duplicated merge logic across packages and added fields to `ImportsResult` and the import accumulator. Issue #87776 asks for the merge to move into the compiler's tools subsystem while preserving deep-merge precedence, explicit tool-disable tracking (`bash: false`, `github: false`), and strict-mode network validation. Legacy markdown `<!-- include: -->` tool blocks still arrive as text and must keep working.

## Decision

1. Fold imported definitions in breadth-first order. Within each import, `mcp-servers` shadows a same-named `tools` entry, except that `mcp-servers.lsp` stays outside tool resolution. Merge each import's tool projection in turn so earlier HTTP MCP allowlists survive. The separate resolved MCP-server map retains last-wins precedence and remains the only source of MCP server settings from imports that require relaxed validation.
2. Have `gh aw doctor` token scanning and the bash-allowlist and CLI-proxy codemods read `tools` and `mcp-servers` from `ImportsResult.Frontmatters` instead of parsing JSON strings. Doctor skips tool entries shadowed within the same import.
3. Build `gh aw mcp inspect` frontmatter from the immutable `SourceDocument`, overlaid with the resolved tools and servers, instead of the mutable raw frontmatter map.
4. Remove `MergedTools` and `MergedMCPServers` from `ImportsResult` and the import accumulator. Validate unchanged imported frontmatter from the existing parse instead of rereading the file.
5. Keep legacy markdown include tool blocks on their existing text path.

## Alternatives Considered

- **Keep the newline-delimited JSON string fields (status quo).** Every consumer reparses the same data, and merge rules stay duplicated across the parser and CLI. Rejected because this coupling is what issue #87776 asks to remove.
- **Return typed maps from the parser instead of strings.** This removes the reparse but leaves deep-merge, disable-tracking, and shadowing logic in the parser package, not the compiler tools subsystem that issue #87776 names as the owner. Rejected.
- **Have each consumer merge the ordered frontmatters itself.** This avoids a shared helper but lets the doctor scan, codemods, and compiler drift on precedence rules. Rejected because the compiler and codemods must agree on shadowing, such as same-file `mcp-servers` shadowing an imported `tools.github.mode: gh-proxy`.

## Consequences

**Positive**

- The compiler and CLI codemods share the ordered tools fold; token discovery can inspect each import directly.
- Two string fields and their builders are removed from the import resolver, and the hub field-count ratchets are lowered to match.
- `gh aw doctor` scans imported `tools` and `mcp-servers` directly, so imported secrets in those sections are detected.
- `gh aw mcp inspect` no longer depends on mutable raw frontmatter, and a regression test checks that `SourceDocument` is not mutated.

**Negative**

- The compiler and CLI now depend on the ordering of `ImportsResult.Frontmatters`. Any change to BFS order or shadowing must be reflected in every consumer.
- Legacy markdown include tool blocks still use a text path, so two tool-merge paths remain.

Pre-push validation compiled all 379 repository workflows with no lock-file changes.

*Drafted by the Design Decision Gate for PR #87784 and reviewed by the PR author.*
