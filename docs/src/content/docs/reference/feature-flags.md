---
title: Feature Flags
description: "Enable experimental or optional compiler and runtime behaviors in GitHub Agentic Workflows using the features: frontmatter field"
sidebar:
  order: 670
---

The `features:` frontmatter field enables experimental or optional compiler and runtime behaviors as key-value pairs.

```yaml wrap
features:
  my-experimental-feature: true
  action-mode: "script"
```

## System Prompt Mode (`features.system-prompt`)

`eager` (default) includes the full AW guidance in the system prompt. `lazy` includes a compact routing table and loads detailed guidance from skill files on demand. To select the mode at run time, compile once with an Actions expression:

```yaml wrap
engine:
  id: pi
features:
  system-prompt: ${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}
```

With this expression, set `AW_SYSTEM_PROMPT_MODE` to `lazy` for experimental runs without recompiling. A literal fixes the mode at compilation. Invalid literals fail compilation; invalid expression results fail setup.

Lazy mode is experimental and requires:

- Standard Docker AWF settings and XPIA enabled.
- **Pi:** the pinned managed CLI, with no custom setup, engine extensions, or external skills.
- **Copilot, Claude, and Codex:** the managed default engine version, with file-reading tools enabled. Existing setup and imports are kept.

Custom engine commands, configurations, drivers, arguments, environment overrides, durable sessions, MCP scripts, and custom sandbox or MCP mounts are unsupported. Compilation rejects literal `lazy` for an incompatible Pi workflow. If an expression resolves to `lazy` without verified isolation, setup stops rather than falling back to eager mode. Workflows that omit the feature keep the legacy eager assembly path.

Lazy mode supports inline `## agent:` and `## skill:` blocks, including those from runtime imports. Activation stages them apart from the verified AW guidance bundle. When `features.system-prompt` is set, inline skill names beginning with `aw-` are reserved.

### Pi native skills in lazy mode

Pi discovers native skills in both eager and lazy mode, including when an expression selects the mode. Set `engine.bare: true` to disable native skill discovery. For example:

```yaml wrap
engine:
  id: pi
features:
  system-prompt: lazy
```

Pi keeps its normal skill discovery under `--no-approve`, so this does not grant trust to project `.pi` or `.agents` resources. In lazy mode, context files, prompt templates, themes, and ambient executable extensions stay disabled in both the main agent and delegated agents. AW instructions use verified absolute paths rather than Pi skill names. An ordinary skill with the same name cannot replace the AW file at its routing path.

In non-bare lazy mode, a delegated Pi agent with an explicit tool list must be able to read those files. Delegation fails before launch if neither `read` nor `bash` with an allowlist that permits reading the guidance is available. No tools are added automatically.

### Rendering and isolation

The compiler passes a capability projection in `GH_AW_SYSTEM_PROMPT_FEATURES` and the resolved mode in `GH_AW_SYSTEM_PROMPT_MODE`. The projection holds only selected flags, tool names and bounds, checkout facts, and memory settings. Expressions in it stay literal, earlier base64-encoded projections remain supported, and the renderer does not expand arbitrary environment variables.

To add instructions, create a packaged template under `actions/setup/md/` with a `name: aw-…` and a quoted, trigger-first `description`, then add an activation rule in `actions/setup/js/system_prompt.cjs`. Validate or escape values before substituting them into `{{aw:key}}`. Rendered values cannot change template metadata. Both modes share the same bodies.

The lazy prompt starts with the XPIA trust boundary, then run identity and a routing table naming the configured transports, completion and blocker signals, runner scratch path, and comment-memory path when enabled. Detailed instructions stay in the skills.

Activation passes the generated files and a separate SHA-256 manifest digest to the agent job. Trusted setup verifies the bundle and moves it outside the checkout and agent-writable staging area. Before execution, setup rejects writable mounts, aliases, and replaceable mount ancestors. Engines read skill files as follows:

- **Pi:** explicit `--skill` paths in bare mode, or exact routing paths through the read-only `/gh-aw-runtime` alias with native skills.
- **Copilot, Claude, and Codex:** the exact paths in the routing table, through a read-only `/gh-aw-runtime` alias independent of runner temp paths.
- **Copilot SDK:** reads of verified skill files only, with no writes or access to neighboring files.

For Copilot, Claude, and Codex, sandbox preflight checks that the task prompt starts with the trusted routing policy. Trusted cleanup verifies the digest and file inventory after execution. The generated source sits outside Git and artifact roots, but an agent can still transcribe content it can read.

With `ACTIONS_STEP_DEBUG=true`, renderer diagnostics report the mode, aggregate counts, and fixed failure categories, but omit rendered text, values, names, paths, and fingerprints. For the local renderer, set `NODE_DEBUG=gh-aw-system-prompt`.

### Local evaluation

From the repository root, run the same renderer used by setup:

```sh
node actions/setup/js/scripts/render_system_prompt.cjs \
  --features actions/setup/js/testdata/system-prompt/feature-rich.json \
  --env actions/setup/js/testdata/system-prompt/env.json \
  --mode compare --load aw-xpia --out "$TMPDIR/aw-prompt-comparison"
```

Use a new output directory. Inspect `eager/system-prompt.md`, `lazy/system-prompt.md`, `lazy/skills/`, and `comparison.json`. To try another configuration, replace `feature-rich.json` with `minimal.json`, `safe-outputs.json`, `playwright.json`, `memory.json`, `transports.json`, or `security.json`.

| Fixture | Eager tokens | Lazy routing + discovery tokens | Initial reduction | Routing words |
| --- | ---: | ---: | ---: | ---: |
| Minimal | 829 | 162 | 80.5% | 52 |
| Feature-rich | 4,766 | 644 | 86.5% | 177 |

Across seven fixtures, estimated initial context falls from 19,169 eager tokens to 2,614 lazy tokens (86.4% less). Estimates use four characters per token and exclude tool schemas, user content, engine defaults, and Pi serialization. Loading XPIA alone brings the minimal fixture to about 860 tokens, above its eager baseline.

Offline simulations at `dc5c9f12b39` scored 21 matched task pairs per model:

| Model | Eager | Lazy |
| --- | ---: | ---: |
| Claude Haiku 5.5 | 59/59 | 56/59 |
| Claude Sonnet 5.5 | 58/59 | 59/59 |
| GPT-6.2 Sol | 59/59 | 59/59 |
| GPT-6.1 Terra | 58/59 | 58/59 |
| GPT-6 Luna | 55/59 | 58/59 |

Haiku's lazy responses missed the native comment tool name, the comment-memory path, and the runner scratch path. These cues are now explicit but unverified with models. Scores are descriptive (one response per model, mode, and task), and the simulations did not exercise native Pi discovery or AWF isolation.

To evaluate deployed cohorts, group Unified Agentic Session (UAS) records by `workflow.info.data.systemPromptMode`, matched on workflow revision, engine, model, and task. Live records carry the field only when activation reports a valid mode; offline collection can infer it from artifact metadata. Compare provider-reported tokens with latency, cost, completion, grader results, and safe-output correctness. Assess skill discovery and XPIA behavior separately, and treat AW-only overhead from captured prompts as an estimate unless the engine reports it directly. CAO consumers can use the same UAS field. The offline comparison does not establish live AWF isolation, production reliability, or token savings.

See the [Agent Skills specification](https://agentskills.io/specification) and [Freehand: The Bitter Lesson Comes to Agent Harnesses](https://arxiv.org/abs/2612.02442).

## Action Mode (`features.action-mode`)

Controls how the compiler references custom actions in compiled workflows: `dev`, `release`, `action`, or `script`.

```yaml wrap
features:
  action-mode: "script"
```

| Mode | Generates | Use for |
| --- | --- | --- |
| `dev` (default) | Local paths, such as `uses: ./actions/setup` | Development and testing in the gh-aw repository |
| `release` | SHA-pinned paths in `github/gh-aw`, such as `uses: github/gh-aw/actions/setup@sha` | Production workflows with version pinning |
| `action` | `uses: github/gh-aw-actions/setup@sha` at the same release version, SHA-pinned when available and version-tagged otherwise | Workflows deployed from the `github/gh-aw-actions` distribution repository |
| `script` | Direct shell script calls instead of `uses:` | Debugging action installation, testing action scripts, or environments without local action references |

In `script` mode, the compiler performs a shallow clone (`depth: 1`) of the `actions` folder from `github/gh-aw` to `/tmp/gh-aw/actions-source` and runs `bash /tmp/gh-aw/actions-source/actions/setup/setup.sh` directly.

**Note:** The `action-mode` can also be overridden via the CLI flag `--action-mode` or the environment variable `GH_AW_ACTION_MODE`. The precedence is: CLI flag > feature flag > environment variable > auto-detection.

## Unrestricted `pull_request_target` Forks

Strict mode rejects `on.pull_request_target.forks: ["*"]` because it admits every fork. To permit it, set the flag in the main workflow's top-level frontmatter; an imported feature does not enable the opt-in:

```yaml wrap
features:
  dangerously-allow-pull-request-target-forks-all: true
```

The compiler still warns when unrestricted admission is enabled, including when this feature is set, `acknowledge-risk: true` is used, or checkout is disabled. Fork filtering does not make PR content trustworthy; event-actor authorization and checkout restrictions remain separate controls.

## Copilot BYOK Mode (Default for `engine: copilot`)

Copilot offline Bring Your Own Key (BYOK) behavior is now the default for `engine: copilot`, bundling four behaviors:

1. Injecting a dummy `COPILOT_API_KEY` to trigger the AWF BYOK runtime path.
2. Implicitly enabling `cli-proxy`.
3. Forcing the Copilot CLI to install at `latest` (ignoring any pinned `engine.version`).
4. Setting `COPILOT_MODEL` to `${{ vars.GH_AW_MODEL_AGENT_COPILOT || 'default' }}`, because BYOK providers require a non-empty model.

No feature flag is required. Other engines are unchanged.

To use a different model, set the `GH_AW_MODEL_AGENT_COPILOT` repository variable.

> [!IMPORTANT]
> `features.byok-copilot` is deprecated and no longer needed. Existing workflows may still include it, but it has no effect.
>
> For Copilot BYOK setup and policy details, see [Using your LLM provider API keys with Copilot](https://docs.github.com/en/copilot/how-tos/administer-copilot/manage-for-enterprise/use-your-own-api-keys).

## AWF Failure Diagnostics (`features.awf-diagnostic-logs`)

Adds `--diagnostic-logs` to AWF runtime arguments. On failure, AWF writes diagnostics (container logs, exit codes, mount metadata, and sanitized compose configuration) to the `diagnostics/` subdirectory of the `firewall-audit-logs` artifact.

```yaml wrap
features:
  awf-diagnostic-logs: true
```

## Bundled Threat Detection (`features.gh-aw-detection`, deprecated)

`features.gh-aw-detection` is deprecated and ignored. After recompilation, omitting the flag or setting it to either `true` or `false` selects the JavaScript detector bundled with the setup action. Previously, `false` selected inline detection; it never disabled detection.

Remove the flag from workflow sources. The compiler warns whenever it is present, regardless of its value, and a future compiler version may reject it. Existing lock files pinned to older actions keep their compiled behavior until recompiled.

To disable detection, use `safe-outputs.threat-detection: false` or `safe-outputs.threat-detection.enabled: false`. The runtime guard still skips detection when there are no agent outputs or patches to analyze. See [Threat Detection](/gh-aw/reference/threat-detection/) for engine compatibility and artifact migration details.

## Draft Issue Status (`features.draft-issues`)

Enables experimental support for the native `Draft` status in `create-issue`
and `set-issue-status`. Set `draft-issues: true` under `features` in the main
workflow; imports do not enable it. Use `draft: true` under `create-issue` to
enforce Draft at creation. See [Draft issues](/gh-aw/reference/safe-outputs/#draft-issues-experimental).

## Reaction-based Trust Signals (`features.integrity-reactions`)

Enables maintainers to promote or demote content past the integrity filter using GitHub reactions (👍, ❤️, 👎, 😕), without adding labels or modifying issue state. Available from gh-aw v0.68.2.

```yaml wrap
features:
  integrity-reactions: true
```

When set, the compiler automatically enables the CLI proxy (required to identify reaction authors) and injects default endorsement and disapproval reaction configuration. Only the `features.integrity-reactions` flag is required — the reaction fields under `tools.github` (`endorsement-reactions`, `disapproval-reactions`, `endorser-min-integrity`, `disapproval-integrity`) are optional overrides.

See [Promoting and demoting items via reactions](/gh-aw/reference/integrity/#promoting-and-demoting-items-via-reactions) in the Integrity Filtering Reference for complete configuration details.

## DIFC Proxy (`tools.github.integrity-proxy`)

Controls DIFC (Data Integrity and Flow Control) proxy injection. When `tools.github.min-integrity` is configured, the compiler inserts proxy steps around the agent that enforce integrity-level isolation at the network boundary. The proxy is **enabled by default** — set `integrity-proxy: false` to opt out.

```yaml wrap
tools:
  github:
    min-integrity: approved
    # integrity-proxy: false  # uncomment to disable proxy injection
```

Without `min-integrity`, `integrity-proxy` has no effect. When both are configured, the proxy adds network-boundary integrity filtering to MCP gateway-level filtering. Set `integrity-proxy: false` to keep only gateway-level filtering.

## Learn More

- [Frontmatter Reference](/gh-aw/reference/frontmatter/) — Complete frontmatter field reference
- [AI Engines](/gh-aw/reference/engines/) — Engine configuration including Copilot BYOK
- [Integrity Filtering](/gh-aw/reference/integrity/) — Integrity levels, reactions, and DIFC proxy
- [Network Permissions](/gh-aw/reference/network/) — Network access configuration
