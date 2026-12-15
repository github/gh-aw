# ADR-89102: Group Firewall Domains and Agent Setup Steps by Feature

**Date**: 2026-12-15
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89097](https://github.com/github/gh-aw/issues/89097)
**Related**: [ADR-89093](89093-group-feature-outputs-with-typed-producers.md) (MCP scripts post-agent outputs and prompt sections)

---

### Context

Two central builders inspected feature slices directly:

- The egress allowlist in `mergeDomainsWithNetworkToolsAndRuntimes` (`pkg/workflow/domains.go`) collected Playwright and runtime ecosystem domains through helpers defined in `domains.go`.
- The agent-job builders (`generateEngineInstallAndPreAgentSteps` and `generateAgentRunSteps` in `pkg/workflow/compiler_yaml_*.go`) emitted setup and cleanup steps for LSP, Playwright, NVX, plugins, rate limits, and work queues. Several of these were emitted from separate call sites. For example, NVX setup and cleanup came from two generator functions, and the LSP snapshot removal step lived in the gateway-stop generator.

Issue #89097 asks each feature to return its firewall domain additions and named-slot agent steps as small typed outputs. The builders should combine them in a fixed order and keep cross-feature policy. The issue's non-goals are to avoid moving cross-feature checks into isolated feature packages, to avoid per-feature render subpackages, and to keep lock-file bytes unchanged.

ADR-89093 limits its pilot to MCP scripts post-agent outputs and prompt sections. This decision extends the same pattern to egress domains and agent setup and cleanup steps.

The compiler validation gate recompiled all 381 workflows without lock-file changes.

### Decision

A feature contributes firewall domains and agent steps through a concrete producer that returns a typed value:

- **Firewall domains** are returned as `firewallDomains`. `extractPlaywrightDomains` (`playwright_cli.go`) and `getDomainsFromRuntimes` (`feature_runtimes.go`) each return this type. `mergeDomainsWithNetworkToolsAndRuntimes` adds base domains, network domains (only when `network` is non-nil and has allowed entries), Playwright domains, and runtime domains in a fixed order, then sorts and deduplicates once. Only explicitly mapped runtimes contribute an ecosystem.
- **Agent step slots** are returned in `agentStepSlots`, with named slots `afterEngineInstall`, `afterPlugins`, `beforeMCPSetup`, `afterAgent`, `afterGatewayStop`, and `beforeRedaction`. Producers include LSP, Playwright, NVX, plugins, and the work queue. A producer that needs both setup and cleanup returns both in one value. For example, `buildNVXAgentSteps` returns setup in `beforeMCPSetup` and cleanup in `afterAgent`.
- **Paired execution steps** are returned separately as `executionStepPair` by the GitHub rate-limit and system prompt skill producers. The run builder writes each pair's `before` and `after` steps at their existing positions around agent execution.
- **Phase handoff** uses `preparedAgent`, which carries the engine and the `afterAgent` and `afterGatewayStop` slots from the setup phase to the run phase.
- **Builders keep policy and order.** The builders decide where each slot is written and retain cross-feature policies such as the LSP and sandbox filesystem check. Explicit network grants, API targets, gateway-only link sanitization, and cache policy remain separate from feature domain collection. The builder derives Playwright Node setup from the custom engine command. NVX asset collection is suppressed during sample replay, while NVX cleanup still runs.

Slots are written eagerly in builder order inside the legacy YAML fragment because redaction examines the YAML written before it. Late-bound activation metadata slots would not preserve that input or the existing lock bytes.

### Alternatives Considered

1. **Keep direct slice checks in `domains.go` and the agent builders (status quo).** Rejected. Each new feature that needs an egress domain or a setup step must edit the central hubs. Setup and cleanup can drift apart when they come from different call sites, as NVX did before this change.
2. **Use a generic plugin registry or an untyped contribution bag.** Rejected. Dynamic dispatch hides ordering and weakens the output types. ADR-89093 records the same rejection for issue #89089.
3. **Move each feature's producers into its own package, including YAML rendering.** Rejected. Producers such as `buildAgentRateLimitSteps` use the compiler's cached action pin lookup and `WorkflowData` helpers. Moving them out of `pkg/workflow` would pull compiler dependencies across the feature boundary, and issue #89097 rules out per-feature render subpackages.

### Consequences

**Positive**

- Playwright and runtime egress domains come from their feature files. `mergeDomainsWithNetworkToolsAndRuntimes` is the single place that combines and deduplicates them.
- Setup and cleanup for a feature come from one producer. `TestAgentRuntimeStepSlots` checks that NVX cleanup still runs when samples suppress guest-output collection.
- Producers return values that tests can call directly, such as `buildNVXAgentSteps` and `buildPlaywrightAgentSteps`. The domain merge has a direct test (`TestFirewallDomainContributions`).

**Negative**

- Slot placement depends on call order in the builders, not on the type system. Placement tests and lock-file parity checks guard that ordering.
- Producers still return pre-rendered YAML lines (`GitHubActionStep` as `[]string`), so data and rendering are only partly separated.
- Six named slots plus `preparedAgent` add indirection. A reader must follow slot names across two phases to find where a step lands.
- `firewallDomains` is a named slice type. Plain `[]string` values remain assignable to it, so the type does not stop callers from passing unchecked lists.

Reviewed by the PR author.
