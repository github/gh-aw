# ADR-92761: Separate Workflow and Engine Run Settings for Firewall and Sandbox Checks

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92761, issue #92754

## Context

Many compiler questions about the firewall, sandbox, container images, enclaves, model policy, and API proxy CA certificates have two possible subjects. The question can be about the workflow as a whole (its `WorkflowData` sections) or about one engine run, such as the agent or the threat detector. The two can have different answers. For example, the firewall can be enabled for the agent and configured differently for the detector, and each run has its own network, sandbox, permissions, and AWF version.

Previously, passing a workflow to a run-specific helper implicitly selected the main agent. For example, a caller looking up the detector's container images could accidentally use the main agent's firewall version instead.

## Decision

Each helper takes the concrete settings it reads.

- **Questions about one run** take a `*EngineRun` for the agent or detector. Examples: `getAgentConfig(run *EngineRun)`, and the runtime, enclave, and container-image checks that call it.
- **Questions about the workflow** take the section they read. Examples: `resolveModelPolicyForAWFConfig(policy modelpolicy.Resolved)`, `extractAPIProxyCACert(agent *AgentSandboxConfig)`, and `usesArcDindSafeOutputsExchange`, which reads `data.Runner.IsArcDind()` directly.
- **Unused inputs are removed.** `buildAWFImageTagWithDigests` no longer takes a workflow argument, and `lookupContainerDigest` no longer takes an unused `*WorkflowData`.
- **Existing extensions remain compatible.** `ComputeAWFExcludeEnvVarNames` retains both public call forms and delegates to `ComputeAWFExcludeEnvVarNamesForRun`. Compiler code uses the latter directly so it cannot silently select the main agent.

The refactor preserves firewall and sandbox behavior, including diagnostics and generated workflows. It does not change model selection, tool behavior, or engine packages.

## Alternatives Considered

1. **Keep the `engineInput` union.** Helpers keep accepting either a workflow or a run and coerce it with `engineSettings(input)`. This was the status quo. It was rejected because a call site cannot show which run it means, so a detector question can silently answer for the agent.
2. **Pass the full `*WorkflowData` everywhere.** Each helper would choose the agent or detector section itself. This was rejected because every helper keeps the whole workflow in scope, which conflicts with the requirement that checks take only what they need.

## Consequences

### Positive

- Call sites name the run they mean, so new firewall and sandbox code is less likely to answer for the wrong run.
- Helpers take narrower inputs, and some unused parameters are gone, which makes them easier to test.
- The documented `ComputeAWFExcludeEnvVarNames` entry point keeps working for existing engine extensions.

### Negative

- The public compatibility adapter still accepts both inputs. It must stay separate from the compiler's run-specific checks.

Reviewed by the PR author.
