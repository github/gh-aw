# ADR-88295: Read Compiler Plugins Only from the Plugins Slice and Remove the Duplicate Fields

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88295](https://github.com/github/gh-aw/pull/88295), [Issue #88289](https://github.com/github/gh-aw/issues/88289), [ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice and Remove the Legacy Field](88200-switch-mcp-scripts-readers-to-slice.md)

## Context

The plugins slice (`pkg/workflow/feature/plugins`) decodes `plugins` from frontmatter and imports, applies import order and version resolution, and stores the result in `WorkflowData.Slices.Plugins`. `resolvePlugins` in `feature_plugins.go` also copied that result into two compatibility fields on `WorkflowData`: `Plugins []string` and `PluginReferences []PluginReference`. `PluginReference` was an alias for `plugins.Reference`.

Several readers still used the copies:

- Codex config and post-config install steps (`codex_config.go`, `codex_engine.go`)
- GitHub App token steps and the lock file manifest (`compiler_yaml_ai_execution.go`, `compiler_yaml_header.go`)
- Post-agent artifact paths (`compiler_yaml_post_agent.go`)
- Checkout, local path, and token expression helpers (`plugin_installation.go`)
- The Pi incompatibility check (`system_prompt_features.go`)

Two helpers existed only to reconcile the copies. `effectivePluginReferences` rebuilt references from whichever copy was populated and returned an error when their lengths differed. `syncResolvedPlugins` rewrote both copies after each resolution.

Issue #88289 asks for one representation. The PR body reports that recompiling all 381 repository workflows produced no lock file changes. The gate's pre-fetched count is 118 added lines in business-logic directories. The diff touches 16 files, all under `pkg/workflow/`.

Forces:

- Two representations of the same value can drift. The length-mismatch error exists because they can.
- Plugin references carry per-plugin `GitHubToken` and `GitHubApp` values. A string list cannot carry them, so checkout and token steps need the reference structs.
- Compiled workflow output must not change. Plugin syntax, import order, deduplication, validation, and version resolution are out of scope.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed.

## Decision

1. **Delete the compatibility fields.** Remove `Plugins` and `PluginReferences` from `WorkflowData` (`workflow_data.go`). Remove the `PluginReference` alias, `syncResolvedPlugins`, and `effectivePluginReferences` (`feature_plugins.go`). Lower `maxWorkflowDataFields` from 121 to 119 (`hub_field_ratchet_test.go`).
2. **Resolve into the slice only.** `resolvePlugins`, `validateResolvedPlugins`, and `resolveFrontmatterPluginRefs` read and write `workflowData.Slices.Plugins`. Pins are published only after every reference resolves, so a failed resolution leaves the slice unchanged.
3. **Use one enabled check.** `isPluginsEnabled` returns `workflowData != nil && workflowData.Slices.Plugins.Enabled()`.
4. **Readers use the slice.** Readers use `Slices.Plugins.References` for per-plugin data and `Slices.Plugins.Strings()` where a spec list is needed, such as the manifest.
5. **Pass the reference, not a lookup index.** `pluginTokenExpression` takes a `plugins.Reference` and its index. `newPluginCheckoutStep` takes the computed token expression instead of workflow data and an index.
6. **Tests build the slice.** Tests use the `testPluginSlices(...)` helper to populate `Slices.Plugins` instead of the removed fields. A new assertion in `feature_plugins_test.go` checks that the lock file manifest lists the same pinned specs as the install steps for main and imported plugins.

## Alternatives Considered

- **Keep the mirror fields and keep syncing them.** Rejected. The sync and length-check helpers exist only to hold two copies together. Keeping them preserves the drift risk that the reconciliation code was written to handle, and the field-count ratchet stays higher.
- **Keep only a string list (`Plugins []string`) and remove `PluginReferences`.** Rejected. Checkout and GitHub App token steps need per-plugin token and app settings, which a string list cannot hold. The string list would still be a second representation of the slice's specs.
- **Migrate readers in several PRs and delete the fields last.** Rejected. Issue #88289 scopes this as one change, and a partial migration keeps the copies in sync for longer. [ADR-88200](88200-switch-mcp-scripts-readers-to-slice.md) rejected the same multi-PR approach for `mcp-scripts`.

## Consequences

**Positive**

- `Slices.Plugins` is the only place plugin settings live on `WorkflowData`. Install steps, token steps, artifact paths, and the manifest read the same resolved references.
- The manifest and the install steps cannot list different pins. The new test checks this for a workflow with main and imported plugins.
- The `WorkflowData` field count drops by two, and the ratchet is tightened to match.
- A missed reader becomes a compile error, because the fields no longer exist.

**Negative**

- Code that builds `WorkflowData` by hand must now populate `Slices.Plugins`. Tests use the new `testPluginSlices` helper.
- Hand-built workflow data that set only the removed fields is now treated as plugins-disabled. Production resolution set both representations together, so this affects tests and direct callers only.
- Helper signatures change (`pluginTokenExpression`, `newPluginCheckoutStep`), so the change touches more code than the field deletion alone.
