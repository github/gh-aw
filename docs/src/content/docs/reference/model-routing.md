---
title: Model Routing
description: Let each workflow run choose a model, pick a routing level, and check which model did the work.
sidebar:
  order: 605
---

An issue triage workflow might get a one-line question today and a hard-to-reproduce bug tomorrow. With `model: router`, the main agent can use a less expensive model for the question and a more capable one for the bug. Routing chooses a model and reasoning effort for each run, not for each message.

Use routing when the work varies. Pin a model if the workflow needs a particular capability or you want the same model every time. Routing does not guarantee success or cap spending.

## Get started

Set `model: router` in your workflow's frontmatter. This workflow reads each new issue and posts one suggested next step:

```aw wrap
---
on:
  issues:
    types: [opened]
permissions:
  contents: read
  issues: read
  copilot-requests: write
engine: copilot
model: router
safe-outputs:
  add-comment:
---

Read the issue. Suggest one next step that would help the author, and explain why.
```

If your workflow already pins a model under `engine`, remove that pin so the top-level choice takes effect. Run `gh aw compile` and commit the updated workflow and lock file together. This example uses [GitHub Copilot authentication](/gh-aw/reference/auth/#copilot-requests-write-permission) and the default firewall.

<span id="setting-the-level-yourself"></span>

## Choose a routing level

| Set `model` to | When to use it |
|---|---|
| `router` | Let each task determine the level. Start here for a workflow that handles a mix of requests. |
| `router/economy` | Favor lower cost for routine work, such as labeling issues or summarizing activity. |
| `router/balanced` | Use a consistent middle ground for general work, such as reviewing issues for missing information. |
| `router/robust` | Aim for a higher chance of success when a missed finding or a second attempt would be costly. |

These are levels, not model names. Two runs at the same level need not use the same model.

**Size aliases.** On eligible Copilot CLI, Copilot SDK, Claude, Codex and Pi runs with AWF and `apiProxy` v0.29.25 or newer, `small` selects `router/economy`, `medium` selects `router/balanced`, and `large` selects `router/robust`. This applies to both main agents and inline sub-agents. If you used `large` for Sonnet-like costs, switch to `medium`: robust routing can select an Opus-class model.

Unlike explicit router values, sizes keep [alias resolution](/gh-aw/reference/model-tables/#meta-aliases) when routing is unavailable at compile time, the catalogue is disabled, `model-routing: false` or `engine.fallback-models` is set, or the alias has parameters such as `small?effort=low`. A workflow or import defining `models.small` overrides that size only. Once a main agent is routed, the normal router startup requirements apply.

**Deprecated `auto` values.** `model: auto` and `model: copilot/auto` in the main agent are deprecated. On eligible workflows using AWF v0.29.21 or newer, they route like `model: router`. Elsewhere, such as with `model-routing: false`, `engine.fallback-models`, `engine.model-catalog: false`, an incompatible model policy, a custom engine, or an older AWF pin, they emit a deprecation warning. Run `gh aw fix --write` to migrate eligible workflows to `model: router`. For other workflows, omit `model` and set `model-routing: false`, or pin an explicit model or alias. When migrating `copilot/auto` on Claude or Codex, also set `engine.model-provider: github` to keep GitHub Copilot inference.

The retired `engine.model-routing.goal: cost-speed` option is no longer supported. Choose a level explicitly. `cost-speed` is not an alias for `cost`.

## A shortlist of models

To let the main agent choose between specific models, give it a shortlist alongside a literal router value:

```aw wrap
model: router
model-routing:
  allowed-models: [gpt-5.6-luna, gpt-6-sol]
```

Use exact model names or [model aliases](/gh-aw/reference/model-tables/), not wildcard patterns. Declare the list once, either in the workflow or in a [shared import](/gh-aw/reference/imports/).

The shortlist does **not** restrict sub-agents. For example, a Claude sub-agent can still use its own model while the main agent chooses between the two GPT models above, if the engine supports that combination. To restrict *every* model request in the main agent's job, including sub-agent requests, use a [model policy](/gh-aw/reference/glossary/#model-policy-modelsallowed-modelsblocked) instead. A shortlist cannot override that policy.

## Default routing for workflows without a model

Eligible workflows using GitHub Copilot inference on AWF v0.29.21 or newer already route when no model is set. Workflows pinned to an older AWF release without router fallback keep their non-routed default when `model` is omitted. Expression-driven dynamic routing still works on older routing-capable AWF pins.

To keep your usual model overrides and engine default **without** routing, omit `model` and set:

```aw wrap
model-routing: false
```

Don't combine the opt-out with a router value or shortlist. A configured runtime model override can take precedence over implicit routing, but it does not bypass an explicit `model: router`.

Routing picks models from the live model catalogue. With [`engine.model-catalog: false`](/gh-aw/reference/engines/#model-aliases), for example with Azure AI Gateway, implicit routing is not applied and `model: router` fails compilation.

<span id="engines-and-providers"></span>

## Which engines can route?

| Engine | Routing support |
|---|---|
| Copilot | Yes, on GitHub Copilot |
| Pi | Yes, on GitHub Copilot |
| Claude | Yes, on GitHub Copilot with `model-provider: github`. Chooses among Claude models. |
| Codex | Yes, on GitHub Copilot with `model-provider: github`. Chooses among GPT models. |
| Aider, DeepSeek Harness, OpenCode, Crush | Opt in, as described below |
| Gemini | No |

Aider, DeepSeek Harness, OpenCode, and Crush opt in by importing a routing-capable definition (`shared/aider.md`, `shared/deepseek-harness.md`, `shared/opencode.md`, or `shared/crush.md`) and setting a router value. They require AWF and the `apiProxy` image at v0.29.22 or newer, an enabled model catalogue, and the default GitHub Copilot inference target. Each launcher applies AWF's selection or stops before launch. It never makes a second selection. To keep non-routed tier selection instead, use `copilot/auto`.

- Aider and OpenCode use Chat Completions.
- DeepSeek Harness supports Messages, Responses, and Chat Completions. Its efforts run from `minimal` to `max`, or are omitted. Explicit `none` is not supported.
- Crush uses Chat Completions for the routed model, even when a fixed pin to that model would use Responses. It forwards the selected reasoning effort, or omits it if AWF selected none.

Pi uses AWF's selected endpoint for the main agent when endpoint constraints are present, even if its local catalogue prefers another API. For example, a `/responses` selection uses Pi's `openai-responses` API. Pi stops before launch if the selection conflicts with `engine.config.model.api`. Without endpoint constraints, Pi keeps its catalogue-based API resolution and verifies the result against AWF.

### Endpoint and effort constraints

On AWF and `apiProxy` v0.29.21 or newer, gh-aw passes each engine's supported endpoints in `apiProxy.routing.endpoints`. AWF then excludes models the engine cannot drive before ranking or fallback. Engines declare their defaults under `engine.options.model-selection` in the shared definitions, and workflow or runtime settings narrow them further. For example, a configured Copilot CLI wire API narrows to its single endpoint. Older AWF pins omit this field to stay compatible with their config schemas.

On AWF and `apiProxy` v0.29.22 or newer, gh-aw also emits `apiProxy.routing.supportedEfforts` from each engine's `supported-efforts` declaration. It applies `effort-min-versions` to pinned engines. For example, `max` is excluded before Pi 1.3.0. Models without effort settings stay eligible.

Non-routed built-in launches (`copilot`, `claude`, `codex`, and `pi` with `model-routing: false` and no `model`, or with an unshadowed `auto`) use the same contract through AWF's read-only `POST /select-model` endpoint when sandboxed on AWF v0.29.22 or newer. Concrete pins bypass automatic selection. These include `GH_AW_MODEL_AGENT_*`, `COPILOT_PROVIDER_WIRE_MODEL`, CLI `-m`/`--model`, Codex `config.toml` `model`, and authored `models[""]` aliases. With `engine.model-catalog: false`, gh-aw omits `apiProxy.models`, makes no selector calls, and passes the configured model unchanged. See the [Automatic Model Selection Specification](/gh-aw/specs/automatic-model-selection-specification/#4-built-in-engine-capability-table) for the capability table.

To run the opt-in offline Pi launch fixture, set `GH_AW_PI_TEST_CLI` to the Pi executable and `GH_AW_PI_TEST_COMPILER` to a locally built `gh-aw` executable. Then run `npm --prefix actions/setup/js run test:js -- pi_v1_live.test.cjs` from the repository root. The [fixture file](https://github.com/github/gh-aw/blob/main/actions/setup/js/pi_v1_live.test.cjs) describes the cases it covers.

### Sub-agents and threat detection

Threat detection keeps its lightweight `detection` default, even when the workflow pins a main model on GitHub Copilot inference. On sandboxed AWF v0.29.22 or newer with the catalogue enabled, it uses tier selection only for an effective, unshadowed `auto` model. For example, `safe-outputs.threat-detection.model: auto` opts in. Otherwise, the detector makes no selector calls. An explicit detector model always wins. An explicit `threat-detection.engine` is configured independently and can opt into or out of the catalogue.

On the same supported AWF runs, `model: auto` and `model: router` share one unified contract across main agents and sub-agents:

- **Router-backed inline sub-agents (`AWF v0.29.25+`):** Inline sub-agents (`## agent:`) across Copilot CLI, Copilot SDK, Claude, Codex, and Pi accept explicit `model: router`, `router/economy`, `router/balanced`, and `router/robust`, whether the main agent is routed or pinned. On eligible workflows without `model-routing: false` and without a shadowed `models.auto` alias, unshadowed `model: auto` (including matching `<provider>/auto` and `auto?effort=...`) on inline sub-agents uses the same router-backed path (`objective: "auto"`). Before AWF starts, the existing inline sub-agent setup step stages each routed child's static role prompt and effective provider (`copilot`, `openai`, or `anthropic`) into a private host file (`apiProxy.routing.subagentsFile`). AWF classifies those prompts once during trusted startup and resolves each child read-only through `POST /select-model` with the child's `role`, `objective`, any `effort_override`, and engine constraints, falling back to level-aligned tiers (`lightweight` first for `economy`, `standard` first for `balanced` and `auto`, `premium` first for `robust`) if the router sidecar is unavailable. Workflows declaring explicit router inline sub-agents require AWF sandboxing, an enabled model catalogue, AWF and `apiProxy` at v0.29.25 or newer, a compatible runtime/auth/provider/launcher (excluding token-broker auth, connector inference wire-model overrides, custom native targets, and unsupported providers), and a `router` entry whenever a closed `sandbox.agent.images` manifest is configured. When `awf-router` is already active and `model-routing: false` is not set, repository-tracked sub-agents declaring explicit router values or unshadowed `auto` also use router-backed `POST /select-model` without enabling `experimental.modelRouting` at compile time (Claude repository agents remain warned and skipped).
- **Non-routed `model: auto` fallback (`AWF v0.29.22+`):** When `model-routing: false` is set, `models.auto` shadows built-in `auto`, or a workflow or role is ineligible for sub-agent routing (for example unsandboxed, `engine.model-catalog: false`, older AWF pin, closed `sandbox.agent.images` without `router`, or unsupported provider), `model: auto` cleanly preserves its existing tier-only or compatibility behavior without failing compilation. Both routed and tier-only sub-agent selections honor each engine's constraints:

| Sub-agent | Behavior |
|---|---|
| Copilot CLI | Selects after the main model resolves. The child uses the session's provider, wire endpoint, and the main model's family when known. Without a configured effort, the pinned CLI uses `medium` for reasoning-capable models and omits effort for others. The child's definition gets the selected model, not a separate effort setting. |
| Copilot SDK | Same selector, with an explicit unshadowed `auto` (including a `<provider>/auto` prefix or `?effort=`). Mixed model families are allowed across endpoints the SDK can drive independently. Providers with a single wire-API registration, such as native OpenAI or native Anthropic, keep their existing SDK binding. |
| Claude inline | Stays within the configured provider, the Claude model family, and `/v1/messages`. If the main session sets `CLAUDE_CODE_EFFORT_LEVEL=medium`, the child must also use `medium`. An explicit `model: auto?effort=high` fails before launch if Claude cannot apply it. A tracked Claude repository agent that declares built-in `auto` is left unchanged, with a warning. |
| Pi | Stays within the parent's provider and respects `engine.config.model.api`. Excludes `max` on Pi 1.0 to 1.2. An effort-free selection disables child thinking rather than inheriting a shared default. If the chosen model conflicts with the child's endpoint or reasoning settings, Pi can retry a tier-only selection with the same provider. A routed role fails before launch instead; use a compatible pinned model to avoid the conflict. |
| Codex | Restricted to the configured provider and `/responses`. Always requests an explicit effort, because a role without `model_reasoning_effort` could inherit the parent's effort. |

The Claude CLI `--effort` flag is a session default, not a per-agent override. In Claude Code 2.1.257 and newer, an automatic child with no effort of its own fails if it selects the same model as the main agent. The selector has already evaluated that model's efforts and returned none. Older pins verify that model with AWF and record the inherited CLI default instead.

An omitted or `inherit` child model makes no selector call. Concrete pins, `models.auto` defined in the workflow, and catalogue-disabled, older-AWF, or unsandboxed runs keep their existing behavior. The name `main` is reserved for sub-agents. Each selection is recorded under the child's role in `usage/aw_session.jsonl`.

For the full rules covering main agents, threat detection, and sub-agents, see the [Automatic Model Selection Specification](/gh-aw/specs/automatic-model-selection-specification/).

### Native Anthropic and OpenAI routing

For [Claude on Anthropic](/gh-aw/reference/engines/claude/) or [Codex on OpenAI](/gh-aw/reference/engines/codex/), set a router value explicitly. Routing uses your configured provider and its billing. It does not switch accounts or providers to find a model.

## Which models does the router support?

The [routing tables in Agent Workflow Firewall (AWF) v0.29.21](https://github.com/github/gh-aw-firewall/tree/v0.29.21/containers/router/routing) include these GitHub Copilot model IDs:

<!-- When DefaultFirewallVersion changes, check this list against the new AWF routing tables. -->

| Family | GitHub Copilot model IDs |
|---|---|
| Claude | `claude-haiku-5.5`, `claude-sonnet-5`, `claude-sonnet-5.5`, `claude-opus-5.5` |
| GPT 5.6 | `gpt-5.6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra` |
| GPT 6 | `gpt-6-astra`, `gpt-6-luna`, `gpt-6-sol` |
| GPT 6.1 | `gpt-6.1-sol`, `gpt-6.1-terra` |
| GPT 6.2 | `gpt-6.2-sol` |
| Gemini | `gemini-3.8-flash`, `gemini-4-argon`, `gemini-4-carbon`, `gemini-4-hydrogen` |
| MAI | `mai-code-1.1-flash`, `mai-code-2`, `mai-code-2-flash` |

For native OpenAI, the tables use the same GPT IDs. For native Anthropic, they use `claude-haiku-5-5`, `claude-sonnet-5`, `claude-sonnet-5-5`, and `claude-opus-5-5`.

At least one model must be enabled for the workflow's provider account and must fit its engine endpoints, model policy, and shortlist. On AWF v0.29.21 and newer, if no eligible model appears in the router tables, or the router cannot choose, AWF falls back to the highest-tier eligible model. It does not fail before the agent starts. For example, if the account or shortlist enables only `gpt-5.3-codex` and `gpt-5-nano`, AWF selects `gpt-5.3-codex` because standard coding models outrank lightweight ones. It records `selection_source=fallback` and `fallback_reason=no_route` in the unified session. The run fails before the main agent starts only when no compatible model exists at all, or on AWF pins older than v0.29.21, which do not support fallback. If the workflow pins a different AWF version, check that version's routing tables.

## Check which model was used

Run `gh aw audit <run-url>` and look at **Model Routing**. Compare the level you requested, the model and effort selected, and the cost with the work the agent produced. Use `gh aw logs` to compare several runs before you change the level.

If the router found no eligible model, run `gh aw audit <run-url> --models` to see which models were available for that run. Then check whether your engine, shortlist, or policy ruled them out. Widen the shortlist if appropriate. The router won't pick a model outside it.

<span id="migrate-nested-routing"></span>

Updating an existing workflow after a compiler warning? See [Migrate routing settings](/gh-aw/setup/working-with-workflows/#migrate-routing-settings).
