# ADR-84760: Pass Expression Timeouts to AWF on All Runtimes and Keep Steering Without a Credit Budget

**Date**: 2026-12-05
**Status**: Draft
**Deciders**: Not recorded in PR evidence (PR author: pelikhan)

---

### Context

An agent step's `timeout-minutes` can be a literal (for example `30`) or an expression, including the default `${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}` that workflows without `timeout-minutes` compile to. AWF receives an agent deadline through `container.agentTimeout`, which is integer-only, so an expression cannot be written there.

Before this PR, Cloud Hypervisor and NVX runs with an expression timeout got no AWF deadline and no `--agent-timeout` flag. Runtime timeout notices therefore never fired on those runtimes for the default timeout. The PR body records this gap.

`max-ai-credits: -1` removes the per-run credit budget. Before this PR it also disabled token steering in the AWF config (`enableTokenSteering: false`). AWF v0.29.12 and newer can send timeout and hard-cap notices without a per-run budget, so the disable removed notices that remain useful.

ADR-67597 covers the AWF v0.28.51 gate for `agentTimeout`, the literal/expression split for non-microVM runtimes, and the first unified-session steering work. It does not cover the microVM expression path, the v0.29.12 steering default, or the frontmatter `-1` steering rule. Those are the decisions this PR introduces.

Constraints:

- The AWF deadline counts from agent start, while the GitHub step timeout counts from step start. AWF's deadline must not be shorter than the step timeout (see ADR-67597).
- Live timeout delivery was not verified. Synthetic tests cover Copilot, OpenAI, Anthropic, and Gemini request shapes. A notice needs a later eligible model request, and an Actions timeout can end the run first (PR body).

### Decision

1. **Expression timeouts reach AWF at run time on every runtime.** The agent step sets `GH_AW_ENGINE_STEP_TIMEOUT_MINUTES` to the step timeout expression, and `awf` receives `--agent-timeout "$GH_AW_ENGINE_STEP_TIMEOUT_MINUTES"`. Cloud Hypervisor and NVX now use this path. The integer `container.agentTimeout` is still not emitted for expressions.
2. **Literal timeouts still produce `container.agentTimeout`.** The resolved literal step timeout is written to the AWF config. Cloud Hypervisor and NVX keep this on every AWF version, as before. Other runtimes need AWF v0.28.51 or newer.
3. **Steering stays enabled for `max-ai-credits: -1` on AWF v0.29.12 or newer.** `enableTokenSteering` defaults to `true` on those releases for both frontmatter and runtime `-1`. An explicit `sandbox.agent.token-steering` value overrides that default. Older AWF releases keep the previous behavior: frontmatter `-1` disables steering by default.
4. The gate for item 3 is a new constant, `AWFSteeringWithoutBudgetMinVersion = "v0.29.12"` in `pkg/constants/version_constants.go`.

The reference (`docs/src/content/docs/reference/sandbox.md`) and the AI Credits specification (version 1.5.6, requirement T-AIC-PR-008) document these rules.

### Alternatives Considered

#### Alternative 1: Keep expression timeouts omitted on Cloud Hypervisor and NVX

This is the pre-PR behavior. Microvm runs with an expression timeout get no AWF deadline and no timeout notices. The step timeout still stops the job, so this is safe, but it leaves the runtime steering feature unavailable on the microVM runtimes for the default timeout. Rejected because the PR's purpose is to close this gap.

#### Alternative 2: Approximate expression timeouts at compile time

The compiler could write a fixed integer (for example 20 minutes) into `container.agentTimeout`. Rejected, as in ADR-67597 (Alternative 1). The compiler cannot evaluate `vars.GH_AW_DEFAULT_TIMEOUT_MINUTES`. A guess could end the agent before the real step timeout, or make the notices meaningless.

#### Alternative 3: Keep disabling steering when `max-ai-credits` is `-1`

This keeps the previous rule that `-1` removes steering. Rejected for AWF v0.29.12 and newer, because timeout and hard-cap notices do not depend on a per-run budget. An explicit `sandbox.agent.token-steering: false` remains available for operators who want the old behavior.

### Consequences

#### Positive

- Cloud Hypervisor and NVX runs with a default or custom expression timeout get the same AWF deadline and timeout notices as other runtimes on supported AWF versions.
- Workflows with `max-ai-credits: -1` on AWF v0.29.12 and newer keep timeout and hard-cap notices, and an explicit `token-steering` value still takes precedence.
- Synthetic tests cover the literal and expression cases, the microVM and Docker runtimes, the version boundary, and the sentinel from both frontmatter and runtime sources (for example `TestCompileWorkflow_AgentTimeoutExpressionMicroVM`, `TestBuildAWFCommand_DisabledBudgetKeepsTimeoutSteering`).

#### Negative

- Live delivery of timeout notices is unverified. Notices need a later eligible model request, and the Actions timeout can end the run first.
- Compiled output changes. Workflows on microVM runtimes with expression timeouts gain an `--agent-timeout` argument and a `GH_AW_ENGINE_STEP_TIMEOUT_MINUTES` environment variable on the next compile. This PR also updates `copilot-centralization-optimizer.lock.yml`.
- The deadline is still split between the config file (literal timeouts) and a CLI flag (expression timeouts), which ADR-67597 already noted.
- Steering behavior for `max-ai-credits: -1` now depends on the pinned AWF version. Workflows on v0.29.11 and older keep the disabled behavior.

#### Neutral

- Omitting `timeout-minutes` still resolves to the default step timeout. The `step default is independent of the compiler environment` test expects 20 minutes even when `GH_AW_DEFAULT_TIMEOUT_MINUTES` is set at compile time.
- Unsupported AWF versions still emit no `enableTokenSteering` field.
