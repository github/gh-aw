# ADR-86509: Run Azure Connectors as Microsoft Entra Agent ID Identities

**Date**: 2026-12-09
**Status**: Draft
**Deciders**: sudivate (PR author)
**Related**: [PR #86509](https://github.com/github/gh-aw/pull/86509), [Issue #86510](https://github.com/github/gh-aw/issues/86510), [ADR-80825](80825-extend-azure-oidc-to-reads-remote-mcp-and-safe-outputs.md) (parent: extends the `azure-oidc` exchange and broker)

## Context

ADR-80825 moved `azure-oidc` connector credentials (agent and safe-output phases) into a runner-side broker. Each route exchanges a GitHub OIDC assertion for an Entra access token issued to a plain Entra application identified by `azure-client-id`.

A plain application identity gives no per-agent governance in Microsoft Agent 365. Azure calls made by a gh-aw workflow cannot be targeted by per-agent Conditional Access, cannot be assessed by ID Protection risk, are not attributed to a specific agent in sign-in logs, and do not appear in the Agent 365 registry. Issue #86510 describes the operator needs: a kill switch for one workflow's Azure access, risk response, attribution, and least-privilege RBAC per agent.

Forces:

- The change must be opt-in. Connectors without the new field must keep plain-identity behavior.
- A failed or empty identity resolution must fail closed and must never fall back to a broader identity.
- Readers and writers must keep separate identities (ADR-80825, Alternative 4).
- The agent identity blueprint holds the GitHub federated credential, so it is a trust boundary.
- Model inference keeps its existing auth path and is out of scope.

Unknown from the PR evidence: the rollout beyond the tenant used for live validation, and whether sovereign clouds or inference will ever be supported. The PR body reports live validation in one tenant with an Agent 365 license, but no broader rollout plan.

## Decision

1. **Opt-in field.** Add optional `azure-agent-id` to `azure-oidc`. It is valid only for `agent` and `safe-output` credentials and only with `azure-cloud: public`. It must be a UUID or a standalone `vars` reference, and it must differ from `azure-client-id`. When it is unset, the broker keeps plain-identity behavior.
2. **Two-hop exchange.** When `azure-agent-id` is set, `azure-client-id` is the agent identity blueprint. The broker (`actions/setup/js/connector_azure_oidc.cjs`):
   - exchanges the GitHub OIDC assertion for a blueprint token with scope `api://AzureADTokenExchange/.default` and `fmi_path` set to the agent identity;
   - exchanges that blueprint token for the resource scope with `client_id` set to the agent identity.
3. **Fixed at compile time, fail closed.** The compiler emits `GH_AW_AZURE_AGENT_ID` and a literal `GH_AW_AZURE_AGENT_ID_REQUIRED` (`true` or `false`) on every Azure broker step, so a plain route cannot inherit an ambient agent ID from the job or workflow environment. The sandbox cannot choose the agent. The broker fails when the marker is missing or unknown, when it disagrees with whether an agent ID is present, or when the agent ID resolves empty, instead of using the blueprint. A refused or malformed hop fails with a generic error. The blueprint token is never served to callers.
4. **Separation.** Readers and writers must not share an `azure-client-id` or an `azure-agent-id`. The compile-time boundary check records both identities per tier (`addAzureIdentities` in `pkg/workflow/connector_azure_broker.go`). Because `vars` references can resolve to the same value at runtime, the compiler also passes the opposite tier's literal or `vars` identities as `GH_AW_AZURE_PEER_IDS`, and the broker fails if its own client or agent ID matches one.
5. **Operator contract.** Operators must restrict the blueprint's federated credential to a GitHub environment, use one blueprint per risk tier, and register agents in the Agent 365 registry as a one-time administrator step. This is documented in `docs/src/content/docs/reference/connectors.md`.
6. **Revocation timing.** Conditional Access and risk policy apply when a token is issued. The broker caches the agent token until shortly before expiry, so blocking an agent stops new and renewed tokens, but an issued token stays valid until it expires unless the resource enforces continuous access evaluation. Immediate cutoff also requires removing the agent identity's role assignments or cancelling the run.

## Alternatives Considered

1. **Keep the plain Entra application identity.** This is the current behavior and remains the default when `azure-agent-id` is unset. It was rejected for these workflows because it provides none of the per-agent governance in the Driver section.
2. **Single hop with the blueprint as the resource client.** The broker would request the resource token directly as the blueprint. This was rejected because the blueprint can obtain tokens for some resources, including Microsoft Graph with permission to create agent identities. Routing every workflow through the blueprint would give each workflow the blueprint's wider reach. The implementation also refuses `azure-agent-id` equal to the blueprint.
3. **Share one blueprint or one agent identity between read and write tiers.** This was rejected because it couples read exposure to write permissions, as ADR-80825 already decided for plain identities. The compiler rejects shared identities across tiers.
4. **Fall back to the blueprint when the agent ID resolves empty.** This was rejected because it fails open and silently drops governance. The literal `GH_AW_AZURE_AGENT_ID_REQUIRED` marker prevents this.

## Consequences

**Positive**

- A workflow's Azure connector and safe-output calls can be blocked by Conditional Access on its agent or blueprint without affecting other workflows.
- Sign-in logs and the Activity Log attribute each call to the specific agent identity. Live validation in the PR shows foreign, disabled, and blueprint-direct tokens are refused.
- The feature is opt-in. Existing `azure-oidc` connectors keep plain-identity behavior; their broker steps gain the explicit empty agent binding and, since #91438, the opposite tier's `GH_AW_AZURE_PEER_IDS`, so the runtime separation check also applies without Agent ID.
- Empty or refused identity resolution fails closed, and the tests check that diagnostics do not leak tokens.

**Negative**

- Each token renewal now needs two Entra exchanges, which adds latency and one more failure point. The broker renews from the agent token lifetime.
- The blueprint's federated credential is a broad trust point. Any workflow its subject admits can request any agent identity under that blueprint, so operator hygiene (per-tier blueprints, environment-restricted subjects) carries the security weight.
- Operators must create agent identities and register them in the Agent 365 registry, which adds setup cost.
- Blocking an agent is not instantaneous: an already-issued token (up to about an hour) remains usable until expiry.
- Support is limited to public cloud and to agent and safe-output phases. Sovereign-cloud and inference users cannot adopt it.
- Rollout beyond the single live-validated tenant is not described in the PR evidence.
