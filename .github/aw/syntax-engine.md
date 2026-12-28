---
description: `engine:` frontmatter field detail for GitHub Agentic Workflows.
---

# Engine Configuration

See [syntax-agentic.md](syntax-agentic.md) for the full frontmatter field index.

For selection policy, use [Choose an Agentic Engine and Inference](agentic-engine.md).
Before configuring engine fields, load the relevant entries in the
[field reference](#field-reference), including capability and security limits.

<!-- instruction-prefix-end -->

## Field Reference

- **`engine:`** - AI processor configuration
  - String format: `"copilot"` (compiler default), `"claude"`, `"codex"`, `"gemini"` (deprecated), `"agy"` (experimental), or `"pi"`. Omission uses the configured compiler default.
  - The experimental `opencode` engine is available through `imports: [shared/opencode.md]`; see [`smoke-opencode.md`](../workflows/smoke-opencode.md) for an example.
  - The experimental `deepseek-harness` engine is available through `imports: [shared/deepseek-harness.md]`; see [`smoke-deepseek-harness.md`](../workflows/smoke-deepseek-harness.md) for an example. It runs the developer-preview `dsh` headless profile with AWF provider routing and uses `provider/model` syntax.
  - The experimental `cursor` engine is available through `imports: [shared/cursor.md]`; see [`smoke-cursor.md`](../workflows/smoke-cursor.md) for an example. Requires the `CURSOR_API_KEY` secret. Cursor reads project rules from `.cursor/rules/*.mdc` and respects the root-level `.cursorignore` and `AGENTS.md`; both are protected in the manifest. Use `model: cursor/auto` or a specific model such as `cursor/claude-3-7-sonnet`.
  - The experimental `kiro` engine is available through `imports: [shared/kiro.md]`; see [`smoke-kiro.md`](../workflows/smoke-kiro.md) for an example. Requires the `KIRO_API_KEY` secret. Kiro reads steering documents from `.kiro/steering/` and hook definitions from `.kiro/hooks/`; these directories and `AGENTS.md` are protected in the manifest. Model must use `kiro/` prefix, e.g. `model: kiro/claude-sonnet-4-5`.
  - The `pydantic-ai` engine is available through `imports: [pydantic/pydantic-ai/src/pydantic_ai_harness/gh-aw/pydantic.md@main]`; see [`smoke-pydantic.md`](../workflows/smoke-pydantic.md) for an example. It runs the Pydantic AI CLAI 2 headless CLI (`clai2`) with the `pydantic-ai-harness` coder agent and uses `provider/model` syntax.
  - The experimental `crush`, `aider`, `goose`, `factory` (Factory Droid), and `langgraph` engines are also available through `imports: [shared/<engine>.md]`; see `smoke-<engine>.md` under `.github/workflows/` (for example [`smoke-langgraph.md`](../workflows/smoke-langgraph.md)). Full list of import-based engines: see `.github/aw/engines.json`.
  - Object format for extended configuration:

    ```yaml
    engine:
      id: copilot                       # Required: coding agent identifier (copilot, claude, codex, gemini, agy, pi)
      version: beta                     # Optional: version of the action (has sensible default); also accepts GitHub Actions expressions: ${{ inputs.engine-version }}
      cooldown: 7                       # Optional: minimum release age in days for compiler-managed engine installs (integer, default 3). 0 disables it, including in strict mode
      model: gpt-5                      # Deprecated alias for the top-level `model`; prefer the top-level field
      model-provider: anthropic         # Optional: inference provider override (github, anthropic, openai). Defaults to the engine's native provider
      fallback-models: ["gpt-5-mini"]   # Optional: ordered alternate models tried after model-specific failures on engines with a built-in retry harness. Not combinable with model-routing, a custom driver, or harness
      context-window: 200000            # Optional: model context window metadata; only consumed by the Pi engine's gateway models.json, ignored elsewhere
      permission-mode: dontAsk          # Optional (claude only): default | dontAsk | auto | acceptEdits | plan | bypassPermissions. Default: dontAsk. Other modes may approve actions beyond the workflow's pre-approved tools
      agent: technical-doc-writer       # Optional: custom agent file (Copilot only, references .github/agents/{agent}.agent.md)
      max-turns: 5                      # Deprecated alias for the top-level `max-turns`; prefer the top-level field
      max-continuations: 3              # Optional: max autopilot continuations (copilot only; >1 enables --autopilot mode, default: 1)
      concurrency: "gh-aw-${{ github.workflow }}"  # Optional: agent job concurrency group (string or GitHub Actions concurrency object)
      env:                              # Optional: custom environment variables (object)
        DEBUG_MODE: "true"
      args: ["--verbose"]               # Optional: custom CLI arguments injected before prompt (array)
      api-target: api.acme.ghe.com      # Optional: custom API endpoint hostname for GHEC/GHES (hostname only, no protocol/path; recommended for Copilot GHE data residency, alternatively set `GITHUB_COPILOT_BASE_URL` in `env`; AWF proxy target precedence: `api-target`, `GITHUB_COPILOT_BASE_URL`, literal BYOK `COPILOT_PROVIDER_BASE_URL`; keep hosts consistent)
      command: /usr/local/bin/copilot   # Optional: override default engine executable (skips installation)
      bare: true                        # Optional: disable automatic context loading. Supported by 'copilot' (--no-custom-instructions), 'claude' (--bare), and 'pi'; ignored with a warning on other engines. Default: false
      dynamic-workflows: true           # Optional: enable dynamic workflows for engines that support them. Default: false. Copilot dynamic workflows are experimental.
      durable:                          # Optional (experimental; compile warning): artifact-backed session continuation, see below
        retention-days: 7               # 1-90, default 7
      user-agent: "myapp/1.0"           # Optional: custom user agent string (codex engine only)
      config: |                         # Optional: codex: TOML appended to config.toml; pi: JSON object of session settings
        [extra]
        key = "value"
    ```

  - **`engine.durable:`** (experimental, all built-in engines) — persists native session files as checkpoint artifacts and restores them on the next run: the explicit `aw_context` parent, otherwise the last successful run of the same workflow on the same branch (reruns prefer an earlier attempt's checkpoint). Copilot, Claude, Codex, and Pi resume the exact native session with the current workflow prompt; Gemini/Agy get restoration metadata. The first run starts fresh; it never dispatches another run. Restores session files only — not workspace edits, credentials, pending tool phases, or exactly-once tool execution; threat detection keeps a fresh session. Rejects `engine.command`, custom drivers, and harness replacements (Pi's built-in SDK/RPC drivers remain supported; Copilot also cannot override `COPILOT_HOME`); imported engines must declare `behaviors.durable` files and execution. Restored history is untrusted and can carry cross-run prompt injection, and artifacts hold redacted-but-sensitive session content — enable only when artifact access and retention suit that content. See [Durable runs](https://github.github.com/gh-aw/reference/engines/#durable-runs).
  - **`pi` engine**: Supports native MCP tools and resources through the compiler-managed policy gateway in CLI, SDK, and RPC modes. Safe outputs use native MCP by default; `tools.cli-proxy: true` explicitly selects CLI transport for mounted servers. `tools.github.mode: gh-proxy` changes only GitHub reads and does not disable native safe-output tools. See [Pi engine](https://github.github.com/gh-aw/engines/pi/).
  - **`engine.behaviors.execution.protected-session-capture`** (declarative engines only; boolean, default `false`): uses AWF-native final-attempt stderr capture on Linux with AWF v0.28.67+ and a non-TTY Docker runtime. Requires an isolated recorder and a verifying `behaviors.log-parser`; native storage alone does not authenticate events. See [Configure protected session capture](custom-declarative-agentic-engine.md#configure-protected-session-capture) before enabling it.
  - **`engine.behaviors.installation.requirements`** (declarative engines with `package-manager: pip`): list every Python distribution, including transitive dependencies, as `name`, exact quoted `version`, and wheel `sha256`; include `package-name` at `engine.version`. AWF installs hash-locked binary wheels before the agent sandbox and exposes them through `GH_AW_PYTHON_PACKAGES`. Wheel hashes depend on the target platform. See the [Python engine installation reference](https://github.github.com/gh-aw/reference/third-party-agent/#python-package-installation) and [`shared/langgraph.md`](../workflows/shared/langgraph.md) for a complete pattern.
  - **`gemini` engine** (deprecated): Google Gemini CLI. Requires `GEMINI_API_KEY` secret. Does not support `web-search`. Supports AWF firewall and LLM gateway. Prefer `agy` where supported.
  - **`agy` engine** (experimental): Google Antigravity CLI, the successor to `gemini`. Requires `GEMINI_API_KEY` secret. Uses its native harness for main execution and bundled threat detection; inline sub-agents use the Copilot-style `.agents/agents/` directory and `.agent.md` extension.
  - **`engine.driver:`** — canonical field to run a custom inner driver script instead of the engine's built-in CLI. For the `pi` engine it launches the driver directly with Node.js (e.g. built-in `pi_agent_core_driver.cjs`, or a workspace-relative path like `.github/drivers/pi_agent_core_driver_sample_node.cjs`); the driver must emit JSONL compatible with `parse_pi_log.cjs` so step summaries and token tracking keep working. Accepts a bare basename (resolved from the setup-action directory) or a workspace-relative path; no absolute paths, no `..`, only `.js`/`.cjs`/`.mjs` (pi).
  - **`copilot-sdk`** (copilot only): set `copilot-sdk: true` to start a headless Copilot CLI SDK sidecar. **`engine.driver`** (experimental, copilot only): set `driver: <path-or-command>` to supply a custom SDK driver (`.js`/`.cjs`/`.mjs`/`.py`/`.ts`/`.mts`/`.rb`, or a bare PATH command); this also enables `copilot-sdk: true` automatically. Tune the repeated-tool-denial safeguard with the top-level `max-tool-denials:` field (default `5`).

    **Inline driver source** (copilot engine only): instead of pointing to a checked-in file, you can embed the driver source directly in the frontmatter using an object with exactly one runtime key (`node`, `python`, `go`, or `java`). The compiler materializes the source under `.gh-aw/copilot-sdk/` at runtime and generates a launcher wrapper. The required SDK package is installed automatically.

    ```yaml
    # Node.js / TypeScript inline driver (SDK installed via npm)
    engine:
      id: copilot
      driver:
        node: |
          const sdk = require("@microsoft/copilot-sdk");
          // ... driver implementation
    ```

    ```yaml
    # Python inline driver (SDK installed via pip into workspace target dir)
    engine:
      id: copilot
      driver:
        python: |
          import sys
          from github_copilot_sdk import CopilotAgent
          # ... driver implementation
    ```

    ```yaml
    # Go inline driver (SDK installed via go get; go.mod generated automatically)
    engine:
      id: copilot
      driver:
        go: |
          package main
          import "github.com/github/copilot-sdk/go"
          func main() { /* driver implementation */ }
    ```

    ```yaml
    # Java inline driver (SDK resolved via Maven pom.xml generated automatically)
    engine:
      id: copilot
      driver:
        java: |
          public class Main {
              public static void main(String[] args) { /* driver implementation */ }
          }
    ```

    Constraints: exactly one runtime key per `driver` object; source must be non-empty; only supported on the `copilot` engine. Use `runtimes.<id>.version` to pin the runtime version used for the generated module files (e.g. `runtimes.go.version: "1.22"`).
  - **`engine.auth:`** — keyless Workload Identity Federation via the AWF API proxy instead of a static API key; requires `id-token: write`. Set `type: github-oidc` (only supported type) plus `provider: azure` (`azure-tenant-id`, `azure-client-id`, optional `azure-scope`/`azure-cloud`) for Azure OpenAI, `provider: anthropic` (`federation-rule-id`, `organization-id`, `service-account-id`, `workspace-id`) for Claude, or `provider: gcp` (`workload-identity-provider`, `service-account`, optional `project`/`location`, default region `us-central1`) for Vertex AI / Gemini Enterprise. Optional `audience:`. Maps to `AWF_AUTH_*` env vars.
  - **`model: router`** (experimental; Copilot, Claude, Codex, and pi engines) — the preferred way to route the main agent: set the top-level `model` (or `engine.model`, or an imported workflow's `model`) to `router` (router judges each task, = `goal: cost, mode: auto`), `router/economy` (routine low-risk tasks: triage, labeling, summaries), `router/balanced` (general-purpose work), or `router/robust` (tasks where a failed run is costly). Usual precedence: `engine.model` over top-level `model`, the workflow's own model over an imported one. Same engines, providers, family restrictions and requirements as `engine.model-routing` below; `models.allowed`/`models.blocked` still narrow the choice. Inline sub-agents can also use these four literal values when the AWF router-backed model selector is available (AWF v0.29.25+); see [subagents.md](subagents.md). Rejected: other `router/*` values, parameters (`router/economy?effort=high`; pin a model to set effort), combining main-agent router values with `engine.model-routing` or `fallback-models`, and router values in `models.allowed`/`models.blocked`/`fallback-models`/`models:` aliases, threat detection or evals. Router values must be written literally; a `${{ vars.* }}` expression or `GH_AW_DEFAULT_MODEL_<ENGINE>` that resolves to one stops the run. A workflow with no model already behaves like `model: router` when eligible. Example: `model: router/economy`.
  - **`model-routing.allowed-models`** (top level, experimental): With a literal main-agent router value, narrow the router's candidates without restricting other model requests. Declare the shortlist once, in the workflow or a shared import. Do not mix it with `engine.model-routing`. To opt out without pinning a model, use top-level `model-routing: false` instead of a shortlist.
  - **`model-routing.adaptive`** (top level, experimental): Set `adaptive: true` under `model-routing` to record eligible routed runs and adapt model selection using the workflow's own history. Does not require `tools.repo-memory`; `adaptive: false` stops recording and adapting without disabling model routing. See the [adaptive routing reference](https://github.github.com/gh-aw/reference/adaptive-routing/) for eligibility and repository defaults.
  - **`engine.model-routing:`** (deprecated; `goal: cost-speed` is removed and not aliased to `cost`) — lets AWF pick a model per task from the rendered prompt instead of a fixed `model`/effort. Routes on GitHub Copilot by default; Claude and Codex can instead route natively on their own provider (Anthropic/OpenAI, via `model-provider: anthropic`/`openai` or by omission) using the workflow's own API key and that provider's native HTTPS endpoint — incompatible with a custom `api-target`, custom `ANTHROPIC_BASE_URL`/`OPENAI_BASE_URL`, a `sandbox.agent.targets` gateway, or `engine.auth` for another cloud. Requires the AWF firewall and a minimum AWF version; not combinable with `fallback-models`, a custom driver, or harness. Required sub-fields: `goal` (`cost`), `mode` (`economy` | `balanced` | `robust` | `auto`). Optional `allowed-models` (exact model names of the routing provider — GitHub Copilot, or native Anthropic/OpenAI names such as `claude-sonnet-5-5` — or gh-aw model aliases, narrowing the router's choice for the main agent only; this is not a request policy — put patterns like `gpt-*` in `models.allowed`/`models.blocked` instead; when omitted, the router picks from whatever the policy allows, with Claude/Codex limited to their own model family; across imported workflows routing the same engine, any one omission means no shortlist, otherwise their lists are combined; GitHub Actions expressions are allowed only when neither `models.allowed` nor `models.blocked` is set). See [model-routing reference](https://github.github.com/gh-aw/reference/model-routing/).
  - **Advanced engine sub-fields** (see the `engine_config` definition in `pkg/parser/schemas/main_workflow_schema.json`): `model-provider` (`github` | `anthropic` | `openai`), `harness` (`max-retries`/`initial-delay-ms`/`backoff-multiplier`/`max-delay-ms` retry policy, plus `watchdog-timeout` — a post-result idle-process watchdog, in seconds, for the built-in Copilot/Codex harnesses), engine-level `mcp` (`session-timeout`/`tool-timeout`), `extensions`, and `cwd`. See [Harness Settings and Runtime Tuning Variables](https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/environment-variables.md#harness-settings-and-runtime-tuning-variables) for defaults, units, and `GH_AW_HARNESS_*` env var equivalents.
