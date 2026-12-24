# ADR-92761: Separate Workflow and Engine Run Settings for Firewall and Sandbox Checks

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92761, issue #92754

## Context

Many compiler questions about the firewall, sandbox, container images, enclaves, model policy, and API proxy CA certificates have two possible subjects. The question can be about the workflow as a whole (its `WorkflowData` sections) or about one engine run, such as the agent or the threat detector. The two can have different answers. For example, the firewall can be enabled for the agent and configured differently for the detector, and each run has its own network, sandbox, permissions, and AWF version.

Before this change, many helpers accepted an `engineInput` value that could be either a `*WorkflowData` or a `*EngineRun`, and converted it with `engineSettings(input)`. A call such as `isNVXRuntime(config.Run)` did not show which run it meant, so new code had to guess. Issue #92754 asks that each question take either the workflow's settings or one run, never both.

Evidence from the PR: 53 removed diff lines reference `engineInput`, and none are added back. Helpers such as `getAgentConfig`, `buildAWFImageTagWithDigests`, `resolveContainerImageWithPins`, and `applyContainerPinMappingWithPins` now take concrete types instead.

Not inferable from the PR evidence: whether code outside this repository calls the changed exported helpers.

## Decision

Each helper takes the concrete settings it reads.

- **Questions about one run** take a `*EngineRun` for the agent or detector. Examples: `getAgentConfig(run *EngineRun)`, and the runtime, enclave, and container-image checks that call it.
- **Questions about the workflow** take the section they read. Examples: `resolveModelPolicyForAWFConfig(policy modelpolicy.Resolved)`, `extractAPIProxyCACert(agent *AgentSandboxConfig)`, and `usesArcDindSafeOutputsExchange`, which reads `data.Runner.IsArcDind()` directly.
- **Unused inputs are removed.** `buildAWFImageTagWithDigests` no longer takes a workflow argument, and `lookupContainerDigest` no longer takes an unused `*WorkflowData`.
- **The documented workflow helper stays.** `ComputeAWFExcludeEnvVarNames(*WorkflowData, ...)` keeps its signature and delegates to the new `ComputeAWFExcludeEnvVarNamesForRun(*EngineRun, ...)`. Engine hooks that have a run should call the run-specific helper, which is documented in `pkg/workflow/README.md`.

The change is a refactor only. Model and tool questions are out of scope. Firewall and sandbox behavior does not change, and engines do not move into new packages. The PR reports that all 384 workflows compile with no lock file changes, and the issue requires warnings and errors to stay the same.

## Alternatives Considered

1. **Keep the `engineInput` union.** Helpers keep accepting either a workflow or a run and coerce it with `engineSettings(input)`. This was the status quo. It was rejected because a call site cannot show which run it means, so a detector question can silently answer for the agent.
2. **Pass the full `*WorkflowData` everywhere.** Each helper would choose the agent or detector section itself. This was rejected because every helper keeps the whole workflow in scope, which conflicts with the requirement that checks take only what they need.

## Consequences

### Positive

- Call sites name the run they mean, so new firewall and sandbox code is less likely to answer for the wrong run.
- Helpers take narrower inputs, and some unused parameters are gone, which makes them easier to test.
- The documented `ComputeAWFExcludeEnvVarNames` entry point keeps working for existing engine extensions.

### Negative

- The refactor touches 117 files, so review and merge conflicts with other work in `pkg/workflow` are likely.
- Engine hooks that have a run must use the `ForRun` helper. Two similarly named helpers may confuse contributors until the convention is familiar.
- Any out-of-tree code that passed an `engineInput` value to the changed helpers must be updated.
