# Decide firewall enablement from sandbox and network settings

- **Status:** Draft
- **Deciders:** rabeckett (PR author), pending review
- **Date:** 2026-12-21
- **PR:** [#91038](https://github.com/github/gh-aw/pull/91038)
- **Issue:** [#91029](https://github.com/github/gh-aw/issues/91029)

## Context

Whether the AWF firewall is enabled was previously decided by `isFirewallEnabled(engineInput)`. That function accepted an assembled engine run and read its sandbox and network settings through the engine's accessors. As a result, any check that only needed to know whether the firewall is on had to build an entire agent run, including its tools and engine configuration.

About 50 call sites depend on this decision across the compiler:

- **Engine execution and installation** (Claude, Codex, Copilot, Gemini, Pi, and the universal LLM consumer) decide command wrapping, AWF installation, and Copilot BYOK routing.
- **Validation** (Codex, Pi, OpenAI and Databricks OIDC, enclaves, model routing, token broker, connectors) rejects configurations that need an enabled sandbox.
- **Compiler outputs** (artifacts, post-agent summaries, threat detection logs, system prompt features) choose which firewall logs and steps to emit.

The firewall rule has explicit precedence that must be preserved:

- An explicit `sandbox.agent: false` disables the firewall, even when `network.firewall` is enabled.
- An explicit `network.firewall` value wins over an implied enablement from the sandbox.
- When neither is set, an enabled agent sandbox or legacy sandbox type implies the firewall.

Forces:

- The decision should be testable from the settings alone, without preparing an agent run or inspecting tools (issue #91029).
- Validation and generated steps must give the same answer for the same settings. Otherwise a configuration could validate but compile to a different sandbox mode.
- Evaluating the rule must not modify its inputs, and generated firewall commands, permissions, and diagnostics must not change.

## Decision

Split the rule from the role that supplies its inputs:

- `isFirewallEnabled(sandbox SandboxConfig, net network.Config) bool` is the single pure rule. It checks `sandbox.AgentDisabled()` first, then an explicit `net.Firewall`, then implicit enablement from the sandbox. It takes its inputs by value and does not modify them.
- `workflowFirewallEnabled(data *WorkflowData)` and `runFirewallEnabled(run *EngineRun)` are thin adapters. Each passes the sandbox and network settings of its role to the rule and returns `false` for a nil input.
- Engine defaults are still applied before the rule reads network settings. The rule does not apply defaults itself.
- Every former `isFirewallEnabled(...)` call site uses one of the two adapters, so the rule is written in one place.

The rule can be tested directly. `TestFirewallEnablementFromSettings` covers absent settings, agent disabled overriding an explicit firewall, explicit firewall off overriding the sandbox, implicit enablement from the agent sandbox and the legacy sandbox type, and agent presence alone. It also checks that neither input changes after evaluation.

## Alternatives Considered

- **Keep `isFirewallEnabled(engineInput)` and build a run for every check.** Rejected: this is the status quo that issue #91029 asks to remove. Validation would still need a full agent run just to read two settings.
- **Duplicate the precedence logic at each role.** Rejected: the rules would drift. For example, one call site could treat `sandbox.agent: false` as overriding `network.firewall`, and another could not.
- **Move the rule onto `SandboxConfig` or `network.Config` as methods.** Not chosen: the rule needs both sandbox and network settings. A method on either type would require the other as an argument, and the methods would sit in packages that do not own the firewall policy.

## Consequences

**Positive**

- There is one enablement rule, and it can be tested from settings alone. The PR adds a table test for the precedence cases.
- Validation and generated steps share the rule through the same adapters, so they cannot disagree for the same settings.
- The rule is pure, so callers can evaluate it repeatedly during compilation without side effects.

**Negative**

- The rename touches about 50 call sites across the compiler. Most changes are mechanical, but each caller must now choose the correct adapter (`workflowFirewallEnabled` or `runFirewallEnabled`).
- The requirement that engine defaults are applied first is enforced by convention and a code comment, not by the type system. A caller that passes unprepared network settings would get a different answer.
- Two adapters with similar names can be confused in review. The choice between them is a boundary that must be maintained.
