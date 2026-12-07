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

Choose `eager` to include detailed AW guidance in the system prompt, or `lazy` to include a compact routing table and load detailed guidance on demand. Pi registers native skills; Copilot (CLI and SDK), Claude, and Codex receive explicit paths to the same immutable skill files. Eager is the default. To select a mode at run time, compile once with an Actions expression:

```yaml wrap
engine:
  id: pi
  bare: true
features:
  system-prompt: ${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}
```

Set `AW_SYSTEM_PROMPT_MODE` to `lazy` for the experimental runs. After the initial compilation, changing the variable does not change the lock file. Invalid literals fail compilation; an expression that resolves to anything other than `eager` or `lazy` fails setup.

Lazy is experimental and requires standard Docker AWF settings and XPIA enabled. Pi requires the pinned bare CLI without custom setup, engine extensions, or external skill installation. Copilot, Claude, and Codex use the managed default engine version with file-reading tools enabled; existing workflow setup and imports are retained. Custom engine commands, configurations, drivers, arguments, environment overrides, durable sessions, MCP scripts, and custom sandbox or MCP mounts are unsupported. Setup stops rather than running with unverified isolation. Workflows that omit the feature still use the legacy eager assembly path.

Lazy mode supports inline `## agent:` and `## skill:` blocks, including blocks from runtime imports. Activation stages them separately from the verified AW guidance bundle. Inline skill names beginning with `aw-` are reserved when `features.system-prompt` is configured.

### Rendering and isolation

The compiler passes a JSON-encoded projection of workflow capabilities in `GH_AW_SYSTEM_PROMPT_FEATURES` and the Actions-resolved mode in `GH_AW_SYSTEM_PROMPT_MODE`. Expressions in the projection remain literal data. Previously compiled base64-encoded projections remain supported. The projection contains selected capability flags, tool names and bounds, checkout facts, and memory configuration—not entire execution or credential configurations. JavaScript selects and orders the templates and reads runtime facts from explicit GitHub and AW environment variables. It does not expand arbitrary environment variables.

For new instructions, add a packaged Markdown template under `actions/setup/md/` with `name: aw-…` and a quoted, trigger-first `description`. Add an activation rule to the renderer in `actions/setup/js/system_prompt.cjs`. Use `{{aw:key}}` for explicitly supplied values; validate or escape data before substitution. Rendered values cannot change template metadata. Multiple templates can share a skill identity and routing description. Both modes use the same operational bodies.

The lazy prompt puts the XPIA trust boundary first. For workflows with GitHub context, it includes validated run identity and triggering-item facts. The routing table names the configured read and write transports, comment operation, and available completion and blocker signals. It includes the runner scratch path and, when enabled, the comment-memory path pattern. Detailed instructions and checkout paths stay in the skills.

Activation hands the generated files to the agent job and passes the SHA-256 manifest digest separately as a job output. Trusted setup verifies and moves the bundle outside the checkout and agent-writable staging area. Before execution, setup rejects writable mounts, aliases and replaceable mount ancestors. Pi receives explicit `--skill` paths with ambient discovery disabled. Copilot, Claude, and Codex read the exact absolute paths named in the routing table through a read-only `/gh-aw-runtime` alias, independent of runner temp paths; sandbox preflight verifies that their combined task prompt starts with the trusted routing policy. Copilot SDK grants reads of verified skill files without granting writes or access to neighboring files. Trusted cleanup verifies the digest and file inventory after execution. The generated source directory is outside Git and agent artifact collection roots; this does not prevent an agent from transcribing content it can read.

Actions step debug logging (`ACTIONS_STEP_DEBUG=true`) includes `system_prompt` diagnostics for the runtime renderer: the resolved mode, aggregate counts, and fixed failure categories. These diagnostics omit rendered text, environment and event values, configured names, paths, and content fingerprints. For the local renderer, set `NODE_DEBUG=gh-aw-system-prompt` to enable the same render diagnostics on stderr.

### Local evaluation

From the repository root, run the same renderer used by setup:

```sh
node actions/setup/js/scripts/render_system_prompt.cjs \
  --features actions/setup/js/testdata/system-prompt/feature-rich.json \
  --env actions/setup/js/testdata/system-prompt/env.json \
  --mode compare --load aw-xpia --out "$TMPDIR/aw-prompt-comparison"
```

Use a new output directory. Inspect `eager/system-prompt.md`, `lazy/system-prompt.md`, `lazy/skills/`, and `comparison.json`. Replace `feature-rich.json` with `minimal.json`, `safe-outputs.json`, `playwright.json`, `memory.json`, `transports.json`, or `security.json` to exercise another configuration.

| Fixture | Eager tokens | Lazy routing + discovery tokens | Initial reduction | Routing words |
| --- | ---: | ---: | ---: | ---: |
| Minimal | 829 | 162 | 80.5% | 52 |
| Feature-rich | 4,766 | 644 | 86.5% | 177 |

Across seven fixtures, the renderer estimates 19,169 eager tokens and 2,614 lazy tokens (86.4% less initial context). These estimates use four characters per token and relative paths and metadata for skill discovery, not actual Pi serialization. They exclude tool schemas, user content, and engine defaults. Loading XPIA alone brings the minimal fixture to an estimated 860 tokens, above its eager baseline.

Offline simulations at `dc5c9f12b39` scored 21 matched task pairs per model:

| Model | Eager | Lazy |
| --- | ---: | ---: |
| Claude Haiku 5.5 | 59/59 | 56/59 |
| Claude Sonnet 5.5 | 58/59 | 59/59 |
| GPT-6.2 Sol | 59/59 | 59/59 |
| GPT-6.1 Terra | 58/59 | 58/59 |
| GPT-6 Luna | 55/59 | 58/59 |

Haiku's lazy responses missed the native comment tool name, the fully resolved comment-memory path, and the runner scratch path. The current prompts make those cues explicit and have not been rerun with models. Scores are descriptive: there was one response per model, mode, and task; prompt delivery and verification varied across slices. The simulations did not exercise native Pi discovery or AWF isolation.

To evaluate deployed cohorts, group Unified Agentic Session (UAS) records by `workflow.info.data.systemPromptMode` and match workflow revision, engine, model, and task. Live conclusion records include the field only when activation reports a valid mode; offline collection can infer it from artifact metadata. Compare provider-reported input, output and cached token counts alongside latency, cost, completion, grader results and safe-output correctness. Assess skill discovery and XPIA behavior separately; attribute AW-only overhead from captured prompts and inventory as an estimate unless the engine reports it directly. CAO consumers can use the same UAS field. Live AWF isolation and production reliability and token savings have not been established by the offline comparison.

See the [Agent Skills specification](https://agentskills.io/specification) and [Freehand: The Bitter Lesson Comes to Agent Harnesses](https://arxiv.org/abs/2612.02442).

## Action Mode (`features.action-mode`)

Controls how the workflow compiler generates custom action references in compiled workflows. Can be set to `"dev"`, `"release"`, `"action"`, or `"script"`.

```yaml wrap
features:
  action-mode: "script"
```

**Available modes:**

- **`dev`** (default): References custom actions using local paths (e.g., `uses: ./actions/setup`). Best for development and testing workflows in the gh-aw repository.

- **`release`**: References custom actions using SHA-pinned remote paths within `github/gh-aw` (e.g., `uses: github/gh-aw/actions/setup@sha`). Used for production workflows with version pinning.

- **`action`**: References custom actions from the `github/gh-aw-actions` external repository at the same release version (e.g., `uses: github/gh-aw-actions/setup@sha`). Uses SHA pinning when available, with a version-tag fallback. Use this when deploying workflows from the `github/gh-aw-actions` distribution repository.

- **`script`**: Generates direct shell script calls instead of using GitHub Actions `uses:` syntax. The compiler:
  1. Checks out the `github/gh-aw` repository's `actions` folder to `/tmp/gh-aw/actions-source`
  2. Runs the setup script directly: `bash /tmp/gh-aw/actions-source/actions/setup/setup.sh`
  3. Uses shallow clone (`depth: 1`) for efficiency

**When to use script mode:**

- Testing custom action scripts during development
- Debugging action installation issues
- Environments where local action references are not available
- Advanced debugging scenarios requiring direct script execution

**Example:**

```yaml wrap
---
name: Debug Workflow
on: workflow_dispatch
features:
  action-mode: "script"
permissions:
  contents: read
---

Debug workflow using script mode for custom actions.
```

**Note:** The `action-mode` can also be overridden via the CLI flag `--action-mode` or the environment variable `GH_AW_ACTION_MODE`. The precedence is: CLI flag > feature flag > environment variable > auto-detection.

## Unrestricted `pull_request_target` Forks

Strict mode rejects `on.pull_request_target.forks: ["*"]` because it admits every fork. To explicitly permit this in strict mode, set the flag in the main workflow's top-level frontmatter (an imported feature does not enable the opt-in):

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
4. Setting `COPILOT_MODEL` to `${{ vars.GH_AW_MODEL_AGENT_COPILOT || 'default' }}` — Copilot BYOK providers require a non-empty model, so the compiler provides the `default` sentinel as the fallback when `GH_AW_MODEL_AGENT_COPILOT` is not set.

No feature flag is required.

To use a different model, set the `GH_AW_MODEL_AGENT_COPILOT` repository variable. The compiled workflow uses `${{ vars.GH_AW_MODEL_AGENT_COPILOT || 'default' }}` for `COPILOT_MODEL`.

> [!IMPORTANT]
> `features.byok-copilot` is deprecated and no longer needed. Existing workflows may still include it, but it has no effect.
>
> For Copilot BYOK setup and policy details, see [Using your LLM provider API keys with Copilot](https://docs.github.com/en/copilot/how-tos/administer-copilot/manage-for-enterprise/use-your-own-api-keys).

> [!NOTE]
> Copilot BYOK defaults apply only to `engine: copilot` workflows. Other engines are unchanged.

## AWF Failure Diagnostics (`features.awf-diagnostic-logs`)

Enables AWF Docker operational diagnostics collection on failure by adding `--diagnostic-logs` to AWF runtime arguments.

When enabled, AWF includes failure diagnostics under the `diagnostics/` subdirectory in the `firewall-audit-logs` artifact (for example, container logs, exit codes, mount metadata, and sanitized compose configuration).

```yaml wrap
features:
  awf-diagnostic-logs: true
```

## Bundled Threat Detection (`features.gh-aw-detection`)

Threat detection uses the JavaScript detector bundled with the setup action by default.
Enabling `gh-aw-detection` does not emit an experimental-feature warning. Set
`features.gh-aw-detection: false` to use the legacy inline engine path.

```yaml wrap
features:
  gh-aw-detection: false
```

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

Without `min-integrity`, `integrity-proxy` has no effect. When both are configured, the proxy enforces network-boundary integrity filtering in addition to the MCP gateway-level filtering. Set `integrity-proxy: false` when you only need gateway-level filtering.

## Learn More

- [Frontmatter Reference](/gh-aw/reference/frontmatter/) — Complete frontmatter field reference
- [AI Engines](/gh-aw/reference/engines/) — Engine configuration including Copilot BYOK
- [Integrity Filtering](/gh-aw/reference/integrity/) — Integrity levels, reactions, and DIFC proxy
- [Network Permissions](/gh-aw/reference/network/) — Network access configuration
