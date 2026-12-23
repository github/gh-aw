# ADR-92336: Return job, checkout, memory and sandbox settings as results

**Date**: 2026-12-23
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: #92336
**Issue**: #92326

## Context

Workflow compilation still builds one shared, half-built `WorkflowData`. Job settings (runner, environment, container, services, cache, permissions), checkout, memory, and sandbox are read from frontmatter and imports, then written onto that object in separate steps. A later step can change a value that an earlier step already used. For example, memory adds its cache and repo-memory write paths to the sandbox after the sandbox is resolved (`applySandboxCacheMemoryWritePaths`, `applySandboxRepoMemoryWritePaths`).

Forces:
- Imported values must merge in the same order and with the same precedence.
- Compiled lock files must stay byte-for-byte unchanged. The PR reports that all 384 workflows recompile without lock file changes.
- Checkout must still know whether the workflow is triggered only by `pull_request_target`, without waiting for commands and filters (issue #92326).
- Memory's ledger rule needs the checkout and permissions results.
- Issue #92326 excludes defaults that combine several sections and any change to sandbox or network rules.
- ADR-92319 moved source, engine, and independent settings to value-returning resolvers. This PR covers the next group.

## Decision

Resolve each group once, in code that returns a value. Pass earlier results to later stages as explicit inputs.

- `resolveJobSettings` returns `jobSettings` (permissions, runs-on, runs-on-slim, agent image runner, environment, container, cache, services, and service port expressions).
- `mergeWorkflowEnv` returns the `model.WorkflowEnv` and the merged env map instead of writing to `WorkflowData`. Env-secret and routing validation run in the same resolution step.
- `resolveCheckout` takes a `targetOnly` boolean from the trigger set and returns `checkout.Resolved`. It no longer reads `workflowData.Triggers`.
- `resolveMemory` takes the tools map, markdown directory, workflow ID, and a `ledgerCheckout` boolean, and returns `memory.Config`.
- The sandbox is resolved after memory. Memory's cache and repo paths are added as inputs with `initial.Sandbox.WithAllowWritePaths(...)`.
- `resolveSkipIfDecision` takes the firewall state derived from sandbox and network settings, plus the engine, and returns `skipifdecision.Config`.
- `applyResolutionResults` stays the single place where these results are copied into `WorkflowData`.

## Alternatives Considered

1. **Keep writing onto `WorkflowData` and only move the calls.** Not chosen. Moving calls does not stop a later function from reading a field before it is ready, which is the problem described in issue #92326.
2. **Keep memory's sandbox path updates as post-steps on the resolved sandbox.** Not chosen. The issue asks that memory's paths be an input to sandbox resolution, so the sandbox should never exist in a half-updated state.
3. **Convert triggers, commands, filters, steps, and safe outputs in the same change.** Not chosen. Issue #92326 keeps these in the current flow, and the diff stays limited to the listed groups.

## Consequences

Positive:
- Memory paths are an input to sandbox resolution. `applySandboxCacheMemoryWritePaths` and `applySandboxRepoMemoryWritePaths` are removed.
- Checkout receives the trigger as an explicit boolean and no longer depends on the order of trigger, command, and filter processing.
- Linter allowlists (`pkg/linters/broadparam/exceptions.txt`, `pkg/linters/workflowwrite/writes.txt`) lose entries for the old shapes.
- Compiled output is unchanged for all 384 workflows, according to the PR.

Negative:
- `applyResolutionResults` copies each field by hand. A field added to `resolutionResults` but not copied will be silently missing from `WorkflowData`.
- Error precedence can change. A workflow with several errors may report a different one first. The issue accepts this.
- `ledgerCheckout` is computed from checkout and permissions and passed into memory as a boolean. Any future change to checkout or permissions rules must keep that boolean correct.
- During migration, value-returning stages and older mutating stages run in the same pipeline.

Drafted by the Design Decision Gate and reviewed by the PR author.
