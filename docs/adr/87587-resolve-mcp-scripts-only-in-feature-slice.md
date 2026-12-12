# ADR-87587: Resolve mcp-scripts Settings Only in the MCP Scripts Slice

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87566](https://github.com/github/gh-aw/issues/87566), [PR #87587](https://github.com/github/gh-aw/pull/87587)

## Context

`mcp-scripts` defines custom MCP tools. Imported workflows can also define them. Before this change:

- The import accumulator serialized every imported `mcp-scripts` block into a slice of JSON strings (`mcpScripts`, exposed as `ImportsResult.MergedMCPScripts`).
- The compiler parsed the main workflow's raw frontmatter in `extractMCPScriptsConfig`, then unmarshaled each imported JSON string and merged them in `mergeMCPScripts`.
- Downstream compiler and CLI readers rely on the resulting `WorkflowData.MCPScripts` compatibility field.

Forces on the design:

- Decoding, validation, and precedence were split between the import resolver and the compiler, and the imports path round-tripped through JSON.
- The feature-slice pattern expects a feature's settings to be decoded inside its own slice, not from raw frontmatter or shared import fields.
- Downstream readers are numerous. Migrating them in the same PR would make review harder, so the work is split across two PRs.
- Compiled workflow output and the user-facing `mcp-scripts` syntax must not change (issue #87566 acceptance criteria).

## Decision

Move `mcp-scripts` decoding, validation, and import merging into a new package, `pkg/workflow/feature/mcpscripts`:

- `Decode(section any) (Config, error)` decodes and validates one `mcp-scripts` section. Each tool must specify exactly one implementation (`script`, `run`, `py`, or `go`). The package also validates input types, `items`, defaults, `env`, and `dependencies`, and falls back to the 60-second default for invalid timeouts. The deprecated `mode` key is ignored.
- `Resolve(main Config, imports []Config) Config` merges tools without mutating its inputs. The main workflow wins on name conflicts, and earlier imports win over later imports.
- The compiler passes the main section and each ordered import section through the same decoder. An invalid import fails with its source path, even when its tool name would lose on precedence. The slice does no file or network I/O and does not depend on the compiler or parser.
- The resolved value is stored in `WorkflowData.Slices.MCPScripts` by `resolveSettingsFeatures` in `pkg/workflow/feature_slices.go`. The compatibility field `WorkflowData.MCPScripts` is populated from that value and is nil when no tools are configured.
- The import accumulator and `ImportsResult` no longer carry `mcp-scripts`. The compiler no longer calls `extractMCPScriptsConfig` or `mergeMCPScripts`.

## Alternatives Considered

1. **Keep the JSON-string merge in the import resolver and decode only in the slice.** This is a smaller change. It keeps a resolver-owned field and the JSON round-trip that issue #87566 asks to remove.
2. **Migrate all downstream readers to the slice in this PR.** This would remove the compatibility field sooner, but it broadens the review beyond decoding and import merging. The PR defers that migration to a follow-up.
3. **Keep reading raw frontmatter in the compiler and add validation helpers.** This keeps today's shape, but precedence and validation stay outside the feature slice, which the feature-slice pattern is meant to avoid.

## Consequences

**Positive:**

- One decoder and one precedence rule (main first, then earlier imports) govern `mcp-scripts`. Unit tests cover decoding, timeouts, validation errors, precedence, and isolation of resolved output.
- The import resolver no longer has an `mcp-scripts` field, and the JSON round-trip for imports is removed.
- User-facing syntax is unchanged. The local workflow compilation check reported no generated lockfile changes.

**Negative:**

- Until the follow-up PR, `WorkflowData.MCPScripts` duplicates `WorkflowData.Slices.MCPScripts`. Two representations of the same value must stay in sync.
- The `mode` key is still silently ignored, so a stale `mode` setting produces no diagnostic.
- Parity with the old JSON-string merge path is established by the new tests and existing compile tests, not by a side-by-side comparison.

---

*Drafted by the Design Decision Gate for PR #87587 and reviewed by the PR author.*
