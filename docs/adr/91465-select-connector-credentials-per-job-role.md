# ADR-91465: Select Connector Credentials Once per Job Role

**Date**: 2026-12-21\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91465, issue #91456

## Context

Connector credentials are used by two job roles: the `agent` job (reads) and the `safe-output` job (writes). Before this change, several compiler paths independently re-derived which credential routes apply to a job: GitHub App mint steps, GitHub OIDC mint steps, Azure OIDC broker start/stop steps, broker runner validation, Azure tier identity collection, and writer environment reservation. Each path re-checked the same secrets, plan membership, and staged/dry-run conditions.

This produced unused startup steps. An agent can read through a connector while its proposed write is staged, and the reader still needs its own access. A fully staged write, however, must not start a writer broker. When staging depends on an input, the writer keeps the permissions it needs for live delivery but should only run setup when at least one write using that credential is live.

Issue #91456 asks for one ordered route selection per job role, used by token creation, broker startup, and checks. Inference permissions, writer environment restrictions, firewall requirements, and unsupported runner errors must be preserved. Connector configuration, provider support, credential exchange, and evidence publication are out of scope.

Not verified by this gate: test results and the behavior of the compiled workflows beyond the diff.

## Decision

Select connector routes once per job phase and reuse that projection everywhere:

- `selectConnectorRoutes` builds an ordered `connectorJobRoutes` value (`apps`, `oidc`, `brokers`) for `agent` or `safe-output`. Each `connectorRoute` carries the alias, name, secret, mint condition, and staged expression.
- `buildJobs` stores the projection in `compileState.connectorRoutes` for the current build, after dry-run filtering. `routesForJob` reads that projection and falls back to direct selection only for standalone step generation.
- GitHub App, OIDC, and Azure broker step generators, `ensureConnectorOIDCJobPermissions`, `validateConnectorAzureBrokerRunners`, `connectorAzureTierIdentities`, and `isolateConnectorWriterEnvironment` all consume the same route lists. No consumer re-derives plan membership or staging conditions.
- A fully staged writer emits no writer broker, token, or OIDC setup, and no writer environment is reserved for it. A conditionally staged writer keeps its `id-token` permission and emits setup guarded by `GH_AW_CONNECTOR_STAGED`, so setup runs only for live delivery.

## Alternatives Considered

1. **Keep per-generator derivation and extract shared predicates.** Rejected. The predicates would still be evaluated separately by each generator, so drift between step generation, permissions, and runner validation remains possible. The diff already shows the broker count check duplicated between step generation and runner validation.
2. **Compute routes in `WorkflowData` at parse time.** Rejected for this change. Dry-run and trial filtering are applied during the build, and the compile-state projection is scoped to that build. Moving the projection earlier would require widening the change to parsing.
3. **Keep generating writer broker steps and gate them at runtime.** Rejected. Runtime gating still generates unused steps and starts the writer broker for fully staged writes, which is the behavior issue #91456 asks to remove.

## Consequences

**Positive**

- Fully staged writes no longer generate or start writer broker, token, or OIDC setup.
- Token creation, broker startup, permissions, runner validation, and writer isolation share one selection, which reduces the risk of disagreement between them.
- Conditionally staged writes keep their required permissions and start setup only for live delivery.

**Negative**

- `compileState` now carries a per-build projection that consumers must read after `buildJobs` populates it. The standalone fallback in `routesForJob` creates a second path that must stay equivalent.
- Conditional writes still depend on the runtime `GH_AW_CONNECTOR_STAGED` guard, so the emitted behavior for those writes depends on runtime input and is harder to read in compiled YAML.
- The change touches several compiler files and docs, which raises review cost for reviewers unfamiliar with connector lifecycle.
