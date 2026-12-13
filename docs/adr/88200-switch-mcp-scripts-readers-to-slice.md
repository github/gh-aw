# ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice and Remove the Legacy Field

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88200](https://github.com/github/gh-aw/pull/88200), [Issue #88195](https://github.com/github/gh-aw/issues/88195), [ADR-87587: Resolve mcp-scripts Only in the MCP Scripts Slice](87587-resolve-mcp-scripts-only-in-feature-slice.md)

## Context

ADR-87587 moved `mcp-scripts` decoding, validation, and import merging into `pkg/workflow/feature/mcpscripts`. The resolved value is stored in `WorkflowData.Slices.MCPScripts`. That ADR kept the compatibility field `WorkflowData.MCPScripts` populated as a mirror and deferred the reader migration to a follow-up PR.

Before this PR, many compiler and CLI readers still used the mirror field. They checked it with `!= nil`, `IsMCPScriptsEnabled(...)`, or `len(Tools) != 0`. The readers were:

- MCP config rendering (`mcp_renderer.go`, `mcp_manifest.go`, `mcp_environment.go`)
- Setup script generation (`mcp_setup_scripts.go`, `mcp_setup_generator.go`, `mcp_setup_gateway.go`)
- Secret and env extraction (`awf_env.go`)
- Engine tool arguments and SDK tool detection (`copilot_engine_*.go`, `claude_engine.go`, `mcp_cli_mount.go`)
- Runtime detection, dry-run validation, lint input, and post-agent artifacts (`runtime_detection.go`, `compiler_development_safety.go`, `compiler_lint.go`, `compiler_yaml_post_agent.go`)
- `mcp inspect` (`pkg/cli/mcp_inspect.go`)

Issue #88195 asks for every reader to use the slice and for the field to be deleted. The PR's claim that compiled output stays byte-identical across repository workflows is not verified in this draft. It must be confirmed by the existing recompile and Wasm golden tests.

Forces:

- Two representations of the same value must not drift. ADR-87587 lists this as a known negative consequence.
- `Slices.MCPScripts` is a value type. Its `Enabled()` method returns `len(c.Tools) > 0`. Presence checks must use one rule.
- Compiled workflow output and the `mcp-scripts` user syntax must not change.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed.

## Decision

1. **Delete the compatibility field.** Remove `MCPScripts *MCPScriptsConfig` from `WorkflowData` (`workflow_data.go`). Remove the mirror assignment in `resolveSettingsFeatures` (`feature_slices.go`). Lower `maxWorkflowDataFields` from 171 to 170 (`hub_field_ratchet_test.go`).
2. **Use one presence check.** Every reader uses `workflowData.Slices.MCPScripts.Enabled()`. Readers do not use `!= nil` or `len(Tools)` checks on the removed field.
3. **Pass the slice by pointer where helpers need it.** Helpers that take `*MCPScriptsConfig` receive `&workflowData.Slices.MCPScripts`. Helpers that only need the tools read `.Tools` directly.
4. **Simplify CLI mount computation.** `getMountedCLIServerNamesIfBashRestricted` is removed. `withMountedCLIShellCommandsInRestrictedBash` returns early when there is no restricted bash allowlist. It then calls `getMCPCLIServerNames` on the copied workflow data. `buildCLIWorkflowDataForMounts` copies the slice only when it is not already enabled.
5. **Keep the test intent.** The dry-run rejection test now builds an enabled `mcp-scripts` tool (`Run: "echo unsafe"`) instead of an empty config. The old empty config is no longer treated as enabled.

## Alternatives Considered

- **Keep the mirror field until a later cleanup.** Rejected. This keeps the drift risk ADR-87587 accepted only as a temporary cost, and it leaves the ratchet unchanged.
- **Add an accessor method instead of rewriting readers.** For example, `func (d *WorkflowData) MCPScriptsConfig() *MCPScriptsConfig` returns `&d.Slices.MCPScripts`. This keeps call sites unchanged and produces a smaller diff. It still leaves a second name for the same value and does not remove the presence-check inconsistency. This option is inferred from the diff and was not documented by the author.
- **Migrate readers in several PRs.** Rejected. Issue #88195 scopes this as one PR. Several PRs would keep the mirror alive longer and extend the ADR-87587 transition period.

## Consequences

**Positive**

- `Slices.MCPScripts` is the only place `mcp-scripts` settings live on `WorkflowData`.
- All readers use one presence rule (`Enabled()`). The old checks mixed `!= nil` with `len(Tools)`.
- The `WorkflowData` field count drops by one, and the ratchet is tightened to match.
- Compile-time checks catch any missed reader, because the field no longer exists.

**Negative**

- The diff is broad. It touches about 47 files across compiler, engine, MCP, and CLI packages, which makes review harder.
- Behavior differs only for hand-built `WorkflowData` with an empty, non-nil `MCPScripts` config. Production resolution already set the mirror to nil when no tools were configured, so compiled output should not change. This still needs confirmation from the recompile and Wasm tests.
- Helpers that take a pointer into `Slices` depend on the `WorkflowData` lifetime. This is a small aliasing risk, not a current bug.
