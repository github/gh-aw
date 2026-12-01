---
engine:
  id: deepseek-harness
  detection-engine: copilot
  version: "0.2.0-rc.2"
  display-name: DeepSeek Harness
  options:
    model-selection:
      endpoints: ["/v1/messages", "/responses", "/chat/completions"]
      allow-endpoint-override: false
      supported-efforts: [minimal, low, medium, high, xhigh, max]
      selector-providers: [copilot]
  description: DeepSeek Harness (dsh) with headless execution and multi-provider LLM support
  experimental: true
  mcp: false
  provider:
    name: github
  behaviors:
    secret-strategy: universal-llm-consumer
    capabilities:
      task-model-routing: true
    manifest:
      files:
        - AGENTS.md
        - AGENTS.local.md
        - CLAUDE.md
        - CLAUDE.local.md
      path-prefixes:
        - .dsh/
    network:
      defaults:
        - host.docker.internal
        - github.com
        - raw.githubusercontent.com
        - api.github.com
        - objects.githubusercontent.com
      provider-domains:
        copilot: api.githubcopilot.com
        anthropic: api.anthropic.com
        openai: api.openai.com
    installation:
      package-manager: npm
      package-name: "@deepseek-ai/dsh"
      step-name: Install DeepSeek Harness
      binary-name: dsh
      include-node-setup: true
      # dsh ships native addons and profile bundles that are wired by npm
      # lifecycle scripts, so they must run for `dsh --profile headless` to boot.
      # Risk is bounded by the pinned version above.
      post-install-scripts: true
      cooldown: false
      verify-command: dsh --version
      verify-step-name: Verify DeepSeek Harness installation
      docs-url: https://github.com/deepseek-ai/deepseek-harness
    execution:
      command-name: dsh
      args:
        - --profile
        - headless
      step-name: Execute DeepSeek Harness
      model-env-var: DSH_MODEL
      provider-env-mode: universal-llm-consumer
      write-timestamp: true
      env:
        # dsh's sandbox-policy defaults to workspace-write + interactive approval;
        # an unattended workflow run has nobody to answer the prompts, and the
        # agent already runs inside the gh-aw sandbox, so approvals are waived here.
        DSH_PERMISSION_MODE: danger-full-access
        DSH_TELEMETRY_DISABLED: "1"
        # Tool *presentation* mode, not MCP: `native` shows every tool schema
        # directly, whereas `code` would expose a single `run_code` entry point.
        DSH_TOOLS_MODE: native
        NO_COLOR: "1"
    harness-script: |
      const { mkdirSync, mkdtempSync, readFileSync, writeFileSync } = require("fs");
      const { join } = require("path");
      const { spawnSync } = require("child_process");
      const { constants } = require("os");
      const { fetchAWFReflect, deriveBaseUrlFromModelsURL, normalizeReflectProviderName, REFLECT_PROVIDER_ALIASES } = require("./awf_reflect.cjs");
      const { PI_ROUTING_ENDPOINT_APIS, resolveDeclarativeModelRouting, selectDeclarativeModelFromAWF } = require("./awf_model_routing.cjs");

      const [command, ...commandArgs] = process.argv.slice(2);
      const log = message => process.stderr.write(`[deepseek-harness] ${message}\n`);
      const fail = (result, action) => {
        if (result.error) throw result.error;
        if (result.status !== 0) {
          const exitCode = result.status ?? (result.signal && constants.signals[result.signal] ? 128 + constants.signals[result.signal] : 1);
          const error = new Error(`${action} failed with exit code ${exitCode}${result.signal ? ` (signal=${result.signal})` : ""}`);
          error.exitCode = exitCode;
          throw error;
        }
      };

      const main = async () => {
        if (!command) throw new Error("DeepSeek Harness command is required");
        const workspace = process.env.GITHUB_WORKSPACE;
        if (!workspace) throw new Error("GITHUB_WORKSPACE is required");

        const routingRequired = process.env.GH_AW_MODEL_ROUTING === "1";
        const selectedModel = process.env.DSH_MODEL;
        const separator = selectedModel?.indexOf("/") ?? -1;
        if (!routingRequired && (separator <= 0 || separator === selectedModel.length - 1)) {
          throw new Error("DSH_MODEL must use provider/model format");
        }
        let model = routingRequired ? "" : selectedModel.slice(separator + 1);

        const provider = process.env.GH_AW_LLM_PROVIDER;
        if (!["github", "anthropic", "openai"].includes(provider)) {
          throw new Error("GH_AW_LLM_PROVIDER must be github, anthropic, or openai");
        }
        if (routingRequired && (provider !== "github" || process.env.AWF_REFLECT_ENABLED !== "1")) {
          throw new Error("DeepSeek Harness task-level routing requires GitHub Copilot inference in the AWF sandbox");
        }
        const isAnthropic = provider === "anthropic";
        const apiKeyEnv = isAnthropic ? "ANTHROPIC_API_KEY" : "OPENAI_API_KEY";
        let api = isAnthropic ? "anthropic-messages" : "openai-completions";
        let reasoningEffort = null;
        let selection = null;

        let baseURL;
        let apiKey;
        if (process.env.AWF_REFLECT_ENABLED === "1") {
          const result = await fetchAWFReflect({ logger: log });
          if (!result.ok || !result.reflectData) {
            throw new Error(`Unable to discover the DeepSeek Harness LLM endpoint from /reflect: ${result.reason || "empty response"}`);
          }
          const aliases = REFLECT_PROVIDER_ALIASES[provider];
          const endpoint = result.reflectData.endpoints?.find(
            entry => entry?.configured === true && aliases.has(normalizeReflectProviderName(entry.provider))
          );
          if (!endpoint || typeof endpoint.models_url !== "string") {
            throw new Error(`No configured /reflect models endpoint found for provider ${provider}`);
          }
          baseURL = deriveBaseUrlFromModelsURL(endpoint.models_url);
          // AWF supplies the real credentials; dsh only needs a nonempty key.
          apiKey = "awf-proxy";
          const selectionResult = routingRequired
            ? resolveDeclarativeModelRouting("deepseek-harness", result.reflectData)
            : await selectDeclarativeModelFromAWF({
                engine: "deepseek-harness",
                configuredModel: selectedModel,
                provider,
                reflectData: result.reflectData,
                logger: log,
              });
          if (selectionResult.status === "selected") {
            const selectedApi = PI_ROUTING_ENDPOINT_APIS[selectionResult.selection.endpoint];
            if (!selectedApi) {
              throw new Error(`Unsupported DeepSeek Harness endpoint ${selectionResult.selection.endpoint}`);
            }
            selection = selectionResult;
            model = selectionResult.selection.wire_model;
            api = selectedApi;
            reasoningEffort = selectionResult.mappedEffort;
            log(`inference routing: mode=${routingRequired ? "awf-router" : "awf-tier-selector"} model=${model} effort=${selectionResult.selection.effort || "(unset)"} endpoint=${selectionResult.selection.endpoint}`);
          }
        } else {
          if (provider === "github") throw new Error("DeepSeek Harness Copilot routing requires the AWF sandbox");
          baseURL = isAnthropic ? process.env.ANTHROPIC_BASE_URL || "https://api.anthropic.com" : process.env.OPENAI_BASE_URL || "https://api.openai.com/v1";
          apiKey = isAnthropic ? process.env.ANTHROPIC_API_KEY : process.env.OPENAI_API_KEY || process.env.CODEX_API_KEY;
          if (!apiKey) throw new Error(`${apiKeyEnv} is required without AWF`);
        }
        // The Anthropic SDK appends /v1/messages itself.
        if (api === "anthropic-messages") baseURL = baseURL.replace(/\/+$/, "").replace(/\/v1$/, "");

        const promptPath = process.env.GH_AW_PROMPT;
        if (!promptPath) throw new Error("GH_AW_PROMPT is required");
        const prompt = readFileSync(promptPath, "utf8");
        const homeRoot = join(workspace, ".dsh");
        mkdirSync(homeRoot, { recursive: true, mode: 0o700 });
        const dshHome = mkdtempSync(join(homeRoot, "gh-aw-"));
        const patchPath = join(dshHome, "cordis.patch.yml");
        const modelEntry = {
          id: model,
          name: model,
          ...(reasoningEffort
            ? {
                reasoningEfforts: { [reasoningEffort]: reasoningEffort },
                ...(api === "anthropic-messages" ? { compat: { forceAdaptiveThinking: true } } : {}),
              }
            : {}),
        };
        const patch = [
          {
            id: "agent-default-model",
            config: {
              provider: "awf-proxy",
              model,
              ...(reasoningEffort ? { reasoningEffort } : {}),
            },
          },
          {
            id: "llm-pi-ai",
            config: {
              providers: {
                "awf-proxy": {
                  displayName: "GitHub Agentic Workflows",
                  apiKeyEnv,
                  api,
                  baseURL,
                  models: [modelEntry],
                },
              },
            },
          },
        ];
        writeFileSync(patchPath, JSON.stringify(patch, null, 2) + "\n", { mode: 0o600 });
        selection?.publish();
        const env = { ...process.env, DSH_HOME: dshHome, [apiKeyEnv]: apiKey };
        log(`configured provider=${provider} model=${model}`);
        fail(
          spawnSync(command, [...commandArgs, "--patch", patchPath, "-"], {
            cwd: process.env.GH_AW_ENGINE_CWD || workspace,
            env,
            input: prompt,
            stdio: ["pipe", "inherit", "inherit"],
          }),
          "DeepSeek Harness execution"
        );
      };

      main().catch(error => {
        log(error instanceof Error ? error.message : String(error));
        process.exitCode = typeof error?.exitCode === "number" && error.exitCode !== 0 ? error.exitCode : 1;
      });
---

<!--
# DeepSeek Harness

Shared engine definition for [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness),
the open-source `dsh` coding agent. Import this file and set
`engine.id: deepseek-harness` with a `provider/model` model selection:

```yaml
engine:
  id: deepseek-harness
model: copilot/claude-haiku-5.5
imports:
  - shared/deepseek-harness.md
```

This unsupported sample pins `@deepseek-ai/dsh@0.2.0-rc.2` and runs its one-shot
`headless` profile. The prompt is piped verbatim through stdin, not exposed in
process arguments. Each run uses a fresh private `$DSH_HOME` under `.dsh`;
`cordis.patch.yml` selects the model and provider endpoint without overwriting
repository settings. The patch contains credential environment-variable names,
never keys. AWF routing requires a configured endpoint matching the selected
provider; Copilot requires AWF. On GitHub Copilot inside AWF v0.29.22+ with
the model catalogue enabled, an unshadowed automatic model such as
`copilot/auto` (or `copilot/auto?effort=...`) uses the shared
`selectDeclarativeModelFromAWF` helper (`POST /select-model`) with the
model-selection capabilities declared above. It writes the selected
concrete model and matching `llm-pi-ai` protocol (`anthropic-messages`,
`openai-responses`, or `openai-completions`) into `cordis.patch.yml`, and
records `model.resolution` in `usage/aw_session.jsonl`. Reasoning efforts
`minimal` through `max` are applied through `agent-default-model.reasoningEffort`
and the model's `reasoningEfforts` map; omitted effort leaves reasoning unset;
explicit `none` is excluded because `dsh` v0.2.0-rc.2's `llm-pi-ai` adapter
cannot declare an `off`-only model or send `reasoning_effort: "none"`. Concrete
pins, shadowed `models.auto` aliases, non-Copilot providers,
`engine.model-catalog: false`, and older AWF proxies without `/select-model`
keep their existing passthrough behavior. With AWF disabled, Anthropic and
OpenAI/Codex use their API-key and base-URL environment variables. Telemetry is disabled and the harness
runs with `DSH_TOOLS_MODE: native`, which selects how dsh's own tools are
presented to the model (every tool schema, rather than Code Mode's single
`run_code` entry point). Native MCP configuration is intentionally disabled for
this initial integration; gh-aw exposes configured tools through its CLI proxy.

Use `model: router` instead to opt the main agent into task routing on GitHub
Copilot. This requires AWF and its API proxy at v0.29.22 or newer and an enabled
model catalogue. The harness binds the model, protocol, and optional effort
chosen by AWF, including on router fallback, without calling `/select-model`.
Missing or incompatible routes stop launch.
-->
