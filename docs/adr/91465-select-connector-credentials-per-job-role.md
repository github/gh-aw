# ADR-91465: Select Connector Credentials Once per Job Role

**Date**: 2026-12-21\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91465, issue #91456

## Context

Connector credentials are used by two job roles: the `agent` job (reads) and the `safe-output` job (writes). Before this change, several compiler paths independently re-derived which credential routes apply to a job: GitHub App mint steps, GitHub OIDC mint steps, Azure OIDC broker start/stop steps, broker runner validation, Azure tier identity collection, and writer environment reservation. Each path re-checked the same secrets, plan membership, and staged/dry-run conditions.

Permission and runner checks rendered steps they discarded. They must agree with setup even when the agent reads through a connector and all writes are staged. In that case the reader still needs access but the writer needs no broker.

Issue #91456 asks for one ordered route selection per job role, used by token creation, broker startup, and checks. Inference permissions, writer environment restrictions, firewall requirements, and unsupported runner errors must be preserved. Connector configuration, provider support, credential exchange, and evidence publication are out of scope.

## Decision

Select connector routes once per job phase for setup, permissions and runner checks:

- `selectConnectorRoutes` builds an ordered `connectorJobRoutes` value (`apps`, `oidc`, `brokers`) for `agent` or `safe-output`. Each `connectorRoute` carries the alias, name, secret, mint condition, and staged expression.
- `buildJobs` stores the projection in `compileState.connectorRoutes` for the current build, after dry-run filtering. `routesForJob` reads that projection and falls back to direct selection only for standalone step generation.
- Token and broker setup, job grants, runner checks, peer identity checks and writer environment isolation consume these lists. Inference access remains independent.
- For conditional writes, keep the permissions needed for live delivery and guard setup with `GH_AW_CONNECTOR_STAGED`. Fully staged writes require no writer setup.

## Alternatives Considered

1. **Keep per-generator derivation and extract shared predicates.** Each generator would still evaluate the predicates separately and could disagree about which routes to check.
2. **Compute routes in `WorkflowData` at parse time.** Rejected for this change. Dry-run and trial filtering are applied during the build, and the compile-state projection is scoped to that build. Moving the projection earlier would require widening the change to parsing.

## Consequences

Permission and runner checks no longer render disposable setup steps. Job builders must preserve the selected connector plans and staging options when copying workflow data. A new build selects routes again. Pre-build boundary validation and evidence publication remain separate.

Reviewed by the PR author.
