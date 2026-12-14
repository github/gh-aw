# ADR-88222: Read Compiler `sandbox` Settings Only from the Sandbox Slice and Remove the Legacy Workflow Data Field

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88222](https://github.com/github/gh-aw/pull/88222), [Issue #88214](https://github.com/github/gh-aw/issues/88214), [ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice](88200-switch-mcp-scripts-readers-to-slice.md)

## Context

The `sandbox` settings are decoded and resolved into the sandbox feature slice (`WorkflowData.Slices.Sandbox`, implemented in `pkg/workflow/feature/sandbox`). Issue #88214 assumes the slice is already the sole resolver during compilation. A compatibility field, `WorkflowData.SandboxConfig` (`pkg/workflow/workflow_data.go`), still exists and is read by the compiler. Two problems follow:

- **Two representations of one value.** Readers can see different data depending on which field they use.
- **Shared-state mutation.** MCP gateway defaulting (`mcp_gateway_config.go`) appended to and overwrote the mount list and fields of the shared config in place. Threat-detection setup (`threat_detection_external.go`) did the same when it added its read-write and input mounts.

Readers that used the compatibility field included AWF config generation (`awf_config_build.go`, `awf_command_builder.go`), firewall checks (`firewall.go`), MCP gateway setup (`mcp_gateway_config.go`, `mcp_setup_gateway.go`), DIFC proxy setup (`compiler_difc_proxy.go`), LSP and memory write-path checks (`lsp_mcp.go`, `repo_memory_validation.go`), and sandbox validators (`sandbox_validation.go`). The sibling migration for `mcp-scripts` in ADR-88200 used the same approach.

Forces:

- Compiled workflow output and the `sandbox` user syntax must not change. The PR reports that all 379 repository workflows recompile with zero lock-file drift.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed.
- A missed reader should fail at compile time, not silently read stale data.

## Decision

1. **Delete the compatibility field.** Remove `SandboxConfig *SandboxConfig` from `WorkflowData` and the mirror assignment that populated it. Lower `maxWorkflowDataFields` from 144 to 143.
2. **Read the slice everywhere.** Every compiler reader uses `workflowData.Slices.Sandbox` (or `&workflowData.Slices.Sandbox` where a helper takes a pointer). The `sandbox` settings are decoded only by the slice decoder.
3. **Extend configs by copy.** Changes to sandbox defaults or mounts go through immutable helpers in `pkg/workflow/feature/sandbox/sandbox.go`:
   - `Config.WithMCPDefaults(defaults, extraMounts...)` fills missing MCP gateway fields and appends deduplicated mounts without mutating the receiver or `defaults`.
   - `Config.WithAgentMounts(mounts...)` appends deduplicated agent mounts to a cloned config.
4. **Isolate threat-detection config.** The threat-detection workflow data gets its own `sandbox.Config`, built as a new value and extended with `WithAgentMounts`, instead of appending to the shared agent mount list.
5. **Keep output identical.** The change is a refactor. Generated YAML and the `sandbox` user syntax do not change.

## Alternatives Considered

- **Keep the compatibility field as a mirror until a later cleanup.** Rejected. This keeps two representations alive, leaves the ratchet unchanged, and extends the drift risk that ADR-88200's precedent accepted only as a temporary cost.
- **Add accessor methods on `WorkflowData` that delegate to the slice.** Rejected. Accessors would add a second name for the same value and would not remove the field. Readers would still have two access paths.
- **Keep in-place mutation and only fix the aliasing at call sites.** Rejected. Each call site would need its own copy logic, and the shared-state risk would remain. Copy-on-extend helpers in the feature package put the rule in one place.
- **Migrate readers across several PRs.** Rejected. Issue #88214 scopes this as one stage. Splitting it would keep the mirror alive across several intermediate states.

## Consequences

**Positive**

- `Slices.Sandbox` is the only place `sandbox` settings live on `WorkflowData`. There is one source of truth for every compiler reader.
- Missed readers fail at compile time, because the field no longer exists.
- MCP gateway defaults and threat-detection mounts no longer change shared configuration, which removes an aliasing risk.
- The `WorkflowData` field count drops by one, and the ratchet is tightened to match.

**Negative**

- The change is wide. The PR touches 140 files in `pkg/workflow` (+1155/−1316 lines), and most of the additions are in test files. Review cost is high, and the diff is hard to check by reading alone.
- Code that holds a pointer obtained before defaulting or mount extension will not see the copied values. Any such code must re-read `Slices.Sandbox` after the helpers run. This is the main behavioral risk of the move.
- Recompiling all repository workflows is the main check against output drift. Compile-only coverage would miss runtime-only behavior that is not reflected in lock files.

Status remains Draft until the PR author reviews and completes it.
