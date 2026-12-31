---
title: Pi reference
description: Pi engine configuration, supported tools, runtime behavior, and limitations.
---

For first-time setup, see [Using Pi](/gh-aw/engines/pi/). Shared options are in [AI engines](/gh-aw/reference/engines/).

## Providers and authentication

| Model prefix | Credential |
| --- | --- |
| `copilot/` or no prefix | `copilot-requests: write` or `COPILOT_GITHUB_TOKEN` |
| `anthropic/` | `ANTHROPIC_API_KEY` |
| `openai/` or `codex/` | `CODEX_API_KEY` or `OPENAI_API_KEY` |
| `google/` | `GEMINI_API_KEY` |

The default Pi version is `1.3.0`. Copilot defaults to `copilot/auto` with the gateway; native execution without the gateway retains `copilot/gpt-5.4`. `auto` delegates to the gateway and need not appear in its model inventory. OpenAI/Codex routes use the Responses API, not Chat Completions.

Without `model`, `engine.model`, or `engine.model-routing`, Pi on Copilot inference uses [model routing](/gh-aw/reference/model-routing/#default-routing-for-workflows-without-a-model) (`goal: cost`, `mode: auto`) for its main agent. Pi has no model variables, so run-time configuration cannot bypass this default. To opt out, set top-level `model-routing: false` or set a model.

Threat detection defaults to Copilot regardless of Pi's provider. Supply its separate Copilot credential or [configure another detection engine](/gh-aw/reference/threat-detection/).

## Capabilities and limitations

Pi supports native MCP tools and resources, codemode, tool search, provider-prefixed models, and workflow-installed Pi packages. Native MCP connects only to the compiler-managed gateway, so provider and GitHub credentials stay outside the sandbox.

Safe-output instructions use native MCP by default. Workflows with `tools.bash: false` must set `tools.cli-proxy: false`. Explicit `tools.cli-proxy: true` selects CLI-only instructions for mounted safe-output tools. GitHub `gh-proxy` mode changes GitHub reads only and does not disable native safe-output tools.

Codemode batches tool calls and reduces results before they reach model context. Its classifier and image-generation APIs are available when the provider route supports those model types. Custom providers still need a compatible API-proxy target and credentials; codemode adds no access.

For Copilot models on the Responses API, gh-aw sets `model.compat.supportsOpenAIGrammarTools: false`, so codemode is sent as a JSON-schema function tool. Other provider routes keep their configured compatibility settings.

Provider-facing schemas for OpenAI-compatible requests omit `uniqueItems`, including for deferred tools, because strict inference schema compilation rejects it. Original schemas are unchanged, and duplicate safe-output dependency IDs are still rejected before handler execution.

| Option | Pi behavior |
|---|---|
| `max-turns`, `max-ai-credits` | Enforced by the AWF inference proxy. |
| `max-tool-calls` | Pre-dispatch limit covering local, MCP, and nested codemode calls. |
| `max-tool-denials` | Stops inference after repeated policy denials. |
| `tools.bash` | Supports disabling bash, executable-name rules, exact multiword commands, and `:*` or ` *` argument wildcards. Restricted commands reject shell comments, dynamic expansions, redirections, grouping, and background execution. Every segment must be allowed; execution-sensitive `NAME=value` assignments are rejected. |
| `tools.edit: false` | Disables native `edit` and `write` tools. |
| `engine.bare: true` | Disables automatic context, skill, prompt-template, extension, and theme discovery. Retains explicit workflow infrastructure extensions and workflow-declared or imported inline skills. |
| `engine.extensions` | Installs npm, pinned git, or local Pi packages into the managed runtime directory. |
| `engine.driver: pi_agent_core_driver.cjs` | Uses the full coding-agent SDK session layer, including tools, resources, compaction, and retries. |
| `engine.driver: pi_rpc_driver.cjs` | Runs a headless RPC subprocess through Pi's RPC client. |

In bare mode, ambient repository and user skills are not discovered. Inline skills (`## skill:` blocks) from the workflow, its imports, or runtime imports stay available through explicit paths. With `features.system-prompt: lazy`, the Pi CLI and its sub-agents register verified AW skills first, then load workflow skills from a read-only snapshot.

Project-local executable resources are untrusted by default. Workflow-installed packages and activation-installed skills use the managed agent directory. Model metadata survives gateway routing, and workflow system instructions stay separate from user instructions so compaction cannot summarize them away.

If AWF `/reflect` completes model discovery and reports reasoning-effort support for the selected model, Pi uses that information instead of model-name exceptions. Otherwise, it keeps the model catalog or `engine.config.model` reasoning setting. Missing effort fields alone do not disable reasoning. Custom executables without the npm SDK must supply complete model metadata (`reasoning`, `input`, `contextWindow`, and `maxTokens`) in `engine.config.model`.

When AWF reports a higher long-context input price for the selected Copilot model, Pi uses the price threshold as its context window, including for Pi threat detection. With Pi's default 16,384-token reserve, a 100,000-token threshold triggers compaction at about 84,000 tokens. This does not cap an oversized first prompt. Without a price increase, Pi keeps its usual window.

Set `engine.context-window` to override the automatic window in tokens for the main model and all Pi subagents. It takes precedence over `engine.config.model.contextWindow`, which overrides the price threshold for the main model only. The unified session records automatic thresholds in a `compaction_ceilings:` message.

The integration runs Pi headlessly; terminal UI controls, interactive authentication, and `/share` uploads are not workflow outputs. Provider fixes and model switching come from the installed Pi release. In v1.3.0, `kimi-coding` uses Chat Completions, so custom native base URLs must include `/v1`. Sandboxed custom routes still need a compatible AWF endpoint.

The built-in `tools.playwright` integration uses `playwright-cli`; omit its `mode` field. Native `tools.web-search`, `max-continuations`, native `engine.agent` selection, and custom `engine.harness` scripts remain unsupported. Custom drivers cannot use the built-in aggregate tool budgets.

Pi resolves [model aliases](/gh-aw/reference/engines/#model-aliases) for the main model and sub-agents as Copilot does (`model: copilot/opus` runs on the newest live Opus). Exact IDs are checked against AWF `/reflect` before start; an unlisted ID fails with `model_unavailable`. If discovery is incomplete, exact IDs pass through and aliases fail with `catalog_unavailable`. Sub-agents never fall back to Pi's built-in model list.

## Session artifacts

The agent artifact contains native `pi-streaming.jsonl` evidence and the normalized `agent-session.jsonl`. Conclusion publishes the essential event projection as `usage/aw_session.jsonl`. When no source-event clock exists, timestamps are kept on canonical messages, reasoning, and tool calls. Older artifacts may supply them from `data.messageMetadata.timestamp`. Only finite, in-range milliseconds or calendar-valid, timezone-qualified ISO strings are promoted. Missing clocks are never filled with collection time.

Unified tool lifecycle events keep `messageId` and `model` next to `toolCallId`, correlating each call with its model response. Full native metadata, provider envelopes, and signatures stay in the archival evidence. Child usage is not added to parent session totals.

## Durable runs

> [!WARNING]
> Pi session continuation is experimental. Enabling `engine.pi.durable` or `engine.durable` emits a compile-time warning. Configuration and behavior may change without deprecation.

Pi chains native coding-agent sessions across runs using the same artifact restoration and publication as other engines:

```aw wrap
on: workflow_dispatch
engine:
  pi:
    durable:
      retention-days: 7
```

`durable: {}` uses the default seven-day retention. `retention-days` accepts 1 to 90, subject to repository and organization artifact retention policy and gh-aw's global overrides. Durable storage does not use `tools.repo-memory` or `tools.cache-memory`.

The Pi CLI and the SDK (`pi_agent_core_driver.cjs`) and RPC (`pi_rpc_driver.cjs`) modes persist a native JSONL session at `/tmp/gh-aw/agent/durable-sessions/pi/session.jsonl`. No extra library or dependency is installed. MCP, codemode, compaction, extensions, and tool policies remain available. Sub-agents stay isolated and ephemeral.

The compiler owns session selection. Custom commands, drivers and harnesses, `engine.config.session`, and CLI arguments that select sessions or disable persistence cannot override it. Only the built-in SDK and RPC drivers are supported.

Before execution, a trusted host step selects the parent run from inbound `aw_context.run_id`, or `parent_run_id` when the context describes the current run. Without an explicit parent, it uses the last successful run of the same workflow and branch among the latest 100 successful matches. Artifacts are scoped to the repository, workflow, and branch; fork-originated and in-progress runs are excluded. An explicit parent must match that workflow and branch and may have failed or been cancelled if it published a checkpoint. A missing or expired explicit-parent checkpoint fails rather than switching lineage; a missing implicit-parent artifact starts a fresh session. On retry, an unexpired checkpoint from an earlier attempt of the same run takes precedence.

Each run opens the exact restored session and submits the current prompt with freshly configured models, credentials, and tool policy. With no history, the first run creates a session. Missing or corrupt transcripts fail rather than starting an unrelated conversation. Historical content is untrusted; current workflow instructions take precedence.

This is conversation continuation, not recovery of an exact pending submission or tool phase. A retry resubmits the current prompt into the restored session. Tool budgets apply to the current run, not the chain. Continuation gives no exactly-once side effects, so reconcile uncertain prior actions before repeating them.

Artifacts from the former experimental Pi Durable task runtime are incompatible, are not migrated, and are rejected on restore rather than read as conversation history.

To reset a chain blocked by a legacy artifact, remove the `durable` block, recompile, publish, and let a run succeed without durable mode. Then re-enable durable mode, recompile, and publish on the same workflow and branch. The non-durable run has no checkpoint, so the next run starts fresh and older artifacts are not searched. For that run, omit explicit `aw_context.run_id` and `parent_run_id` lineage, especially references to legacy history. This discards continuation history rather than migrating it.

Workflow-level concurrency serializes execution and publication without cancelling the previous writer. Explicit concurrency, reusable workflow calls, and work-queue workers are unsupported. Only the restore job gets `actions: read`, and GitHub credentials never reach the harness. The host validates checkpoint integrity after secret redaction, then publishes. Upload failures are not treated as successful persistence.

Ordinary Pi streaming events feed the unified session parser. Current-run session capture and trace propagation remain enabled; the restored transcript is not replayed into the streaming log.

> [!IMPORTANT]
> Checkpoints preserve conversation history, not the checkout or workspace edits. A hard timeout, cancellation, runner loss, or upload failure can prevent publication. Start a later run to continue from the last published checkpoint; durable mode does not dispatch continuation runs automatically.

## Sub-agents

Define [inline sub-agents](/gh-aw/reference/inline-sub-agents/) with a non-empty `description` and instruct the parent to call the `subagent` tool:

```aw wrap
Use subagent with {"agent":"reader","task":"Summarize README.md"}.

## agent: `reader`
---
description: Reads and summarizes files
model: small
tools: [read, grep, find, ls]
---
Read the requested files and report the facts.
```

Built-in CLI, SDK, and RPC modes load managed delegation, including with `engine.bare: true`. Each call starts an isolated, ephemeral child session with the agent's instructions and the workflow system prompt. Each call takes one agent and one task; chain and parallel parameters are unsupported, and children cannot delegate recursively.

An omitted model inherits the parent's model. Bare model IDs use the parent's provider, and aliases such as `small` resolve against that provider's models in AWF `/reflect`. A declaration cannot switch providers or silently fall back to the parent model when alias resolution fails. The optional `?effort=` parameter accepts `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max`; Pi maps `none` to `off` and clamps thinking to model capabilities. `max` requires Pi v1.3.0 or newer. Other model parameters are rejected, and an explicit `name` must match the agent marker.

Children keep the workflow's inference gateway, MCP configuration, steering, bash allowlist, and edit restrictions, and share tool-call and denial budgets with the parent. They use compiler-managed execution arguments, not `engine.args` overrides. Automatically discovered optional extensions are disabled; only managed infrastructure extensions load. Custom drivers do not support delegation.

Children return results to the parent instead of emitting completion reports or `noop` safe outputs. Task-required safe-output actions remain available. Time-pressure steering applies only to ongoing tool turns, not completed answers.

Dispatch logs record the requested alias and resolved model. `gh aw audit` reports `subagent_model_not_observed` when usage exists but no agent inference matches a declared model, meaning the agent may not have run or its model was not honored. Model presence alone does not prove delegation, and detection requests are not agent-model evidence.

## Additional providers

`google/` models use the Gemini gateway and `GEMINI_API_KEY`. Other API-compatible providers can use an explicit inference family and endpoint:

```yaml wrap
engine:
  id: pi
  model: openrouter/anthropic/claude-sonnet-4
  model-provider: openai
  env:
    OPENAI_BASE_URL: https://openrouter.ai/api/v1
    OPENAI_API_KEY: ${{ secrets.OPENROUTER_API_KEY }}
network:
  allowed: [defaults, openrouter.ai]
```

Compatible provider catalogs, including classifier and image models, use the same credential-isolated gateway, and requests must be supported by that gateway and the upstream endpoint. Providers needing different protocols or ambient cloud authentication run natively only with the agent sandbox disabled. That removes credential isolation and is not recommended. Unsupported sandboxed routes fail compilation.

For OpenRouter, the first slash separates the provider; the rest is the exact upstream model ID (`anthropic/claude-sonnet-4` above). Use the full catalog ID, such as `openrouter/moonshotai/kimi-k3`. Pi infers no vendor namespace, so once discovery completes the ID must match the endpoint's `/reflect` catalog exactly.

Sandboxed OpenRouter requires the `model-provider: openai`, endpoint, and `OPENAI_API_KEY` mapping shown above. The native `openrouter` provider's `OPENROUTER_API_KEY` mapping applies only with the sandbox disabled and does not supply a credential-isolated AWF route.

## Pi runtime configuration

`engine.config` accepts JSON with four optional objects:

| Object | Purpose |
|---|---|
| `settings` | Pi settings, including `defaultThinkingLevel`, `codemode`, compaction, retries, and cache warming. Project trust remains disabled. |
| `model` | Model metadata overrides: API protocol, reasoning, input types, context/output limits, pricing, compatibility, and prompt-cache lifetimes. |
| `mcp` | Default `exposure` (`direct`, `deferred`, `codemode`, or `hidden`) and per-server `toolExposure` patterns. Defaults to `direct`. Does not add servers or credentials. |
| `session` | `enabled`, optional `id`, `resume` or `fork`, and `export`. |

The compiler supplies `mcp.exposure: "direct"` when omitted, even with other objects or per-tool overrides. Explicit modes and overrides are preserved.

```yaml wrap
engine:
  id: pi
  config: |
    {
      "settings": {"defaultThinkingLevel": "high", "codemode": {"mode": "on"}},
      "session": {"enabled": true, "export": true}
    }
max-tool-calls: 100
```

Sessions are ephemeral by default. Persistent JSONL sessions are written under `/tmp/gh-aw/agent/pi-sessions`; to use `resume` or `fork`, restore a previous session artifact there first. HTML exports go to `/tmp/gh-aw/pi-agent-dir/session.html`. Both are secret-redacted before upload.

Pi's streaming log is written to `/tmp/gh-aw/sandbox/agent/logs/pi-streaming.jsonl` for step summaries and session artifacts. With sandboxed `runner.topology: arc-dind`, the compiler uses `${RUNNER_TEMP}/gh-aw/sandbox/agent/logs/pi-streaming.jsonl` inside the writable agent mount. With `sandbox.agent: false`, the `/tmp` path is kept. Historical artifacts with `pi-streaming.jsonl` at the artifact root are still accepted.

Settings pass through to Pi, including `codemode.inlineBudget`, per-model thinking and compaction overrides, and `sessionShareDestination` (v1.3.0), which configures `/share` only. Installed `defaultTools` merge with gh-aw's `+codemode` and `+tool_search` defaults; an explicit `engine.config.settings.defaultTools` replaces that list. On resume, saved-session tool activations are restored, but explicit CLI `--tools` selections or exclusions still apply. See the [Pi settings reference](https://github.com/earendil-works/pi/blob/v1.3.0/packages/coding-agent/docs/settings.md) and the [AI engine feature comparison](/gh-aw/reference/engines/#engine-feature-comparison).

## Pi Extensions (`extensions`)

The Pi engine installs packages listed in `engine.extensions` with `pi install <source>` into the managed agent directory used at execution. Sources can be npm, pinned git, or local packages that contain extensions, skills, and prompt templates. Only Pi reads this field, and Pi packages are distinct from the top-level Agent Plugins `plugins` field.

```yaml wrap
engine:
  id: pi
  extensions:
    - "npm:@example/pi-tools@1.0.0"
```

Each listed extension adds one install step to the compiled workflow. If `engine.command` is set, the same executable installs the extensions.
