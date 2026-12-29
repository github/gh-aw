---
title: Custom AI Engines
description: Import declarative engine definitions and configure third-party coding agents.
sidebar:
  order: 330
---

Third-party coding agents integrate through a Markdown engine definition, maintained by the engine's publisher. Its `engine.behaviors` frontmatter declares installation, configuration, execution, and log parsing. Importing the definition registers the engine at compile time without changing the gh-aw binary.

For built-in engines and their feature matrix, see [AI engines](/gh-aw/reference/engines/).

## Shared imported engines

Custom engines require object form with `engine.id`. String form accepts only built-in IDs; there is no `engine: custom`.

```yaml wrap
engine:
  id: example-engine
imports:
  - owner/repository/.github/workflows/example-engine.md@v1.2.3
```

The ID must match the imported definition. Prefer a publisher-maintained definition pinned to a reviewed commit SHA or tag. Local definitions can be vendored under `.github/workflows/shared/` and imported by path.

An imported definition is executable configuration. Review its installation commands, permissions, network access, secret handling, tool restrictions, and parser. The publisher owns compatibility and support; compiling a definition does not mean gh-aw guarantees its native features or restrictions.

Agent Plugins are available only when the definition declares `behaviors.plugins`; see [plugin configuration](/gh-aw/reference/frontmatter/#agent-plugins-plugins).

## Authentication and inference

Credentials, model prefixes, and provider routing come from the definition. Configure the secrets and network destinations it declares. Supporting multiple providers does not imply compatibility with every provider API.

`safe-outputs.threat-detection: true` uses Copilot by default, even when the main agent is custom. Supply Copilot authentication or choose a supported detection engine explicitly; see [Threat detection](/gh-aw/reference/threat-detection/).

## Unsupported engine samples

These are integration examples, **not supported gh-aw engines**, with no compatibility or maintenance commitment. Production users should use a definition maintained by the engine owner.

| Engine | Sample definition |
| --- | --- |
| [OpenCode](https://opencode.ai) | [opencode.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/opencode.md) |
| [Aider](https://aider.chat/docs/) | [aider.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/aider.md) |
| [Crush](https://github.com/charmbracelet/crush) | [crush.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/crush.md) |
| [Cursor](https://cursor.com/docs/cli) | [cursor.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/cursor.md) |
| [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) | [deepseek-harness.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/deepseek-harness.md) |
| [Factory Droid](https://factory.com/product/cli) | [factory.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/factory.md) |
| [Goose](https://github.com/aaif-goose/goose) | [goose.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/goose.md) |
| [Kiro](https://kiro.dev/) | [kiro.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/kiro.md) |
| [LangGraph](https://docs.langchain.com/oss/python/langgraph/quickstart) | [langgraph.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/langgraph.md) |
| [mini-SWE-agent](https://github.com/SWE-agent/mini-swe-agent) | [mini-swe-agent.md](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/mini-swe-agent.md) |
| [Pydantic AI](https://ai.pydantic.dev/) | [Publisher definition](https://github.com/pydantic/pydantic-ai/blob/main/src/pydantic_ai_harness/gh-aw/pydantic.md) |

### Sample-specific constraints

| Sample | Runtime and limitations |
| --- | --- |
| OpenCode | Installs OpenCode 2 from `@opencode/cli` with `--standalone`; native MCP with Code Mode disabled; JSONL events. On GitHub Copilot with AWF, [`model: router`](/gh-aw/reference/model-routing/#engines-and-providers) opts into task routing; unshadowed `copilot/auto` uses the non-routed tier selector. Both apply the selected model and effort through Chat Completions. Direct Anthropic/OpenAI BYOK works without AWF. Repository JSON/JSONC settings are overlaid; updates and sharing are disabled. V2 has no language servers; V1 plugins need porting. Native npm plugins are not gh-aw Agent Plugins. |
| Crush | Pins Crush v0.98.1. On GitHub Copilot, `model: router` uses the AWF-selected Chat Completions model and effort without a second selection ([requirements](/gh-aw/reference/model-routing/#which-engines-can-route)). Unshadowed `copilot/auto` keeps non-routed tier selection. |
| DeepSeek Harness | Pins `dsh` v0.2.0-rc.2. Uses headless stdin prompts, a private per-run configuration patch, and CLI-proxy tools rather than native MCP. On GitHub Copilot with AWF, `apiProxy` v0.29.22+, and the catalogue enabled, `model: router` [opts into task routing](/gh-aw/reference/model-routing/#engines-and-providers); unshadowed `copilot/auto` keeps non-routed tier selection (`POST /select-model`). Both apply the selected model, protocol (Messages, Responses, or Chat Completions), and effort (`minimal` through `max`, or omitted) in `cordis.patch.yml` and record the choice in `usage/aw_session.jsonl`. The pinned harness cannot send explicit `none`. Fixed models and direct Anthropic/OpenAI credentials are unchanged (direct BYOK applies only without AWF). Per-command native bash restrictions are rejected. Native reasoning, tool, refusal, and token observations are never inferred from stdout. |
| Factory Droid | Pins `@factory/cli` 0.248.0 with lifecycle scripts disabled. Uses custom models through the AWF API proxy with placeholder credentials; real provider and Factory keys stay out of the agent. Supports Copilot, Anthropic, and OpenAI inference, file-based prompts, high autonomy inside the sandbox, and native HTTP MCP. Native MCP keeps the gateway session authorization in agent-readable `.factory/mcp.json`. This is not an upstream provider credential and not a security boundary against the agent ([gateway authentication](/gh-aw/reference/mcp-gateway/#71-authorization-header-format)); removing it breaks authenticated MCP calls. No Factory API key is required. Unsupported: Factory-managed inference, direct-key execution, structured session parsing, gh-aw tool allowlists, max-turn enforcement, and Agent Plugins. |
| Goose | Pins CLI v1.54.0 with archive checksum verification. Uses OpenAI-compatible inference, native authenticated MCP, file-based prompts, and JSONL tool/usage events. Configuration and session state are temporary; keyring is disabled. `tools.web-fetch` uses the built-in MCP server. Copilot can use `copilot-requests: write` without a PAT. On AWF v0.29.23+, unshadowed `copilot/auto` uses the shared `/chat/completions` tier selector with `supported_efforts: null` (model-only; records `effort: null` in `usage/aw_session.jsonl`). AWF v0.29.22 keeps strict omitted-effort selection; older proxies without `/select-model` pass models through. |
| Kiro | Sample pins CLI 2.31.1 with the V2 harness; Powers plugins are not supported. |
| LangGraph | Pins PyPI `langgraph` 1.2.23 with hash-locked LangChain OpenAI/Anthropic wheels on Python 3.12, installed via `installation.requirements`. Runs a Graph API tool-calling agent (`llm_call`, `tool_node`) with shell, file read, and file write tools over AWF-only Copilot, OpenAI/Codex, or Anthropic inference. Success requires a final answer without tool calls; `max-turns` bounds model calls. LangSmith tracing is disabled. Tools use CLI proxies, not native MCP. The redacted trajectory is normalized into unified-session messages, tool calls and results, per-response usage, and observed exit status; native metadata does not prove shell success or billing. No native shell allowlists, edit disabling, checkpointers, or Agent Plugins. |
| mini-SWE-agent | Pins PyPI 2.4.6 on Python 3.12. Uses the non-interactive Python API, text-based shell actions, file-based prompts, and AWF-only Copilot, OpenAI/Codex, or Anthropic inference. Success requires native task submission; `max-turns` limits model calls. Tools use CLI proxies, not native MCP. The untrusted native trajectory enters the unified agent artifact only after secret redaction and recovery-envelope validation, including failed executions. No native shell allowlists, edit disabling, Agent Plugins, repository mini configuration, or structured session parser. |

Read the pinned definition for its exact install and provider contract. Native events and accounting are retained only when observed; process exit zero alone does not prove task completion.

### mini-SWE-agent package access

The mini-SWE sample downloads hash-locked wheels in trusted `pre-agent-steps`
before AWF starts. Agent-time installation is offline, and pip re-verifies the
hashes. Nothing installs into the host user site.

The shared import declares `runtimes.python`, which grants the agent access to
`pypi.org` and `files.pythonhosted.org`. Engine defaults do not. For
registry-free execution, vendor the definition without `runtimes`, keep its
bootstrap steps, and supply Python 3.12 on a Linux x86-64 runner. Callers can opt
back in with `network.allowed: [python]` or `runtimes.python`.

## Defining an engine

A definition contains `engine.id`, metadata, and `engine.behaviors`. Its behaviors install the CLI, configure inference and MCP, invoke it headlessly, and expose logs for session reconstruction. Keep secrets outside the agent sandbox and fail explicitly when required credentials, endpoints, or restrictions cannot be honored.

### Automatic model selection (AWF tier selector)

By default, declarative engines pass configured model strings through unchanged and do not call AWF's model selector. A repository-maintained, AWF-backed engine can opt into non-routed `POST /select-model` without enabling task-level router classification or changing threat detection:

1. Declare the launch constraints under `engine.options.model-selection` in the shared engine definition's frontmatter in `.github/workflows/shared/`. List `endpoints`, `allow-endpoint-override`, `supported-efforts`, and `selector-providers`. For example, Goose uses `endpoints: ["/chat/completions"]`, `allow-endpoint-override: false`, `supported-efforts: null` (model-only selection without reasoning effort on AWF v0.29.23+), and `selector-providers: [copilot]`. Add a new engine's definition to the generator's source list, then run `make sync-model-routing-engines`. Adding this block to an arbitrary workflow import does not enable selection.
2. Call `selectDeclarativeModelFromAWF` from `awf_model_routing.cjs` inside the engine's `harness-script` after `/reflect` discovers the provider endpoint. Apply the returned `wire_model` and `mappedEffort` (or omit effort when `mappedEffort` is `null`), then call `publish()` before spawning the CLI so `usage/aw_session.jsonl` records the `model.resolution` event.

When opted in, the compiler automatically forwards `GH_AW_MODEL_CATALOG` and workflow `GH_AW_MODEL_ALIASES` overrides to the execution step and uploads `agent/model-resolution.json` for unified session collection. Concrete pins, shadowed `models.auto` definitions, non-opted-in providers, `engine.model-catalog: false`, and older AWF proxies without `/select-model` skip the selector without inventing a fallback picker.

### Task-level model routing

The Aider, Crush, DeepSeek Harness, and OpenCode samples set `engine.behaviors.capabilities.task-model-routing: true`. On GitHub Copilot, their harnesses apply the main agent's required `/reflect` selection, whether it came from ranking or AWF fallback. The harness must use the selected wire model, endpoint, and effort, and stop if any part is incompatible. Aider, Crush, and OpenCode bind to Chat Completions. A routed launch must not call `POST /select-model`. This is not a general opt-in for declarative engines. See [Model Routing](/gh-aw/reference/model-routing/#which-engines-can-route) for workflow syntax and version requirements.

### Child sessions

An engine definition may set `engine.behaviors.capabilities.child-sessions: true` if its runtime can expose delegation without workflow-declared agents. When a workflow sets `engine.child-sessions: true`, the compiler passes `GH_AW_CHILD_SESSIONS=1` to the main agent runtime, not to bundled detection. The engine must handle the flag and run child sessions under the workflow's tool and permission restrictions. Declaring the capability does not install a delegation tool.

### Web fetch fallback

`engine.behaviors.capabilities.web-fetch-fallback: true` opts an engine into the built-in `web_fetch` MCP tool when a workflow enables `tools.web-fetch`. The engine must support MCP and provide a `behaviors.mcp.config-adapter` that calls `addWebFetchMCPServer` from `convert_gateway_config_shared.cjs` and renders the supplied command as a local stdio server. The workflow must run the agent inside AWF.

### Python package installation

Python engines can declare a complete, hash-locked dependency list instead of
custom install steps. Without `requirements`, `package-manager: pip` remains
metadata for engines that install themselves. Every distribution, including transitive dependencies, needs an
exact version and wheel SHA-256; `package-name` must appear at the engine
version:

```yaml wrap
engine:
  id: my-agent
  version: "1.2.0"
  behaviors:
    installation:
      package-manager: pip
      package-name: my-agent
      requirements:
        - name: my-agent
          version: "1.2.0"
          sha256: 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
        # ...one entry per transitive dependency
```

Before AWF starts, the compiler runs `pip install --require-hashes
--only-binary=:all:` into `/tmp/gh-aw/agent/<engine-id>-python/site-packages`,
rejecting missing, unpinned, or mismatched dependencies, then verifies the
installed `package-name` version against the effective `engine.version`.
Execution receives the directory as `GH_AW_PYTHON_PACKAGES`; prepend it to
`sys.path` rather than setting `PYTHONPATH`. Wheel hashes are platform
specific. Aider and LangGraph lock CPython 3.12 Linux x86-64 wheels and keep
`runtimes.python` to provision that interpreter.

If an upstream engine requires a distribution that must not be installed, pin
all replacement wheels in `requirements` and list the original distribution
under `exclude-dependencies`. This uses `uv pip install` with the same binary
and hash checks for the remaining dependencies. Pin a compatible
`runtimes.uv.version` (0.13.14 or later). Aider and LangGraph use this to
exclude `orjson` and install Trail of Bits' patched [`meteorjson`](https://github.com/trailofbits/meteorjson)
and its `orjson` import compatibility shim. The fork is temporary; Trail of Bits
plans to maintain it through May 31, 2027.

Start from a sample with a matching transport rather than copying installation or configuration code into every workflow. Publish the definition with versioned changes and document its credentials, models, tool restrictions, supported platforms, and [unified session](/gh-aw/specs/unified-agent-session-specification/) coverage.

See [imports](/gh-aw/reference/imports/) for resolution and pinning rules.

### MCP CLI capabilities

`engine.behaviors.capabilities.github-cli-proxy: true` includes the GitHub CLI
bridge when a workflow enables `tools.cli-proxy`. CLI-mounted servers are then
excluded from native MCP configuration. GitHub in `gh-proxy` mode remains separate.

`engine.behaviors.capabilities.auto-mcp-cli: true` augments active CLI mounts with
configured GitHub, work-queue and custom MCP servers, including when infrastructure
tools activate the mount without `tools.cli-proxy`. Neither capability changes
server credentials or permissions.

### Secret environment overrides

An imported definition declares supported environment variable names in
`engine.behaviors.supported-env-var-keys`. In strict mode, these names are
allowed to carry secret references in the consuming workflow's `engine.env`.
The compiler checks those overrides after resolving imports and registering
the engine, so the imported definition's allowlist applies.

This does not permit arbitrary secret-bearing variables: undeclared keys in
`engine.env` remain subject to strict-mode validation, and secret references in
top-level `env` are still rejected. In strict mode, secret overrides require
AWF v0.25.3 or newer to exclude them from the agent container. See
[workflow environment variables](/gh-aw/reference/frontmatter/#environment-variables-env)
for the restrictions on top-level `env`.

### Durable execution

> [!WARNING]
> Durable execution is experimental, including for imported engines. Enabling
> `engine.durable` emits a compile-time warning. Configuration and behavior may
> change without deprecation.

A workflow can opt into artifact-backed continuation using `engine.durable:
{ retention-days: 7 }` alongside its custom `engine.id`. Compilation fails unless
the definition declares `behaviors.durable`. Engines that implement the Go
interface provide `GetDurableExecutionPlan` with the files to persist and the
continuation execution steps.

An engine does not need a native durable library. It can declare its session
folder and provide a harness that continues the restored session:

```aw wrap
engine:
  id: example-engine
  behaviors:
    durable:
      files:
        - /tmp/gh-aw/agent/example/sessions
      execution:
        command-name: example-engine
        step-name: Continue example-engine session
      harness-script: |
        const resumed = process.env.GH_AW_DURABLE_RESUMED === "true";
        // Invoke this engine's resume command when resumed, or start a new session.
```

Merge this fragment into the publisher's existing definition. Configure the
agent to write its sessions to the declared directory. The harness must use its
engine-specific continuation API or CLI flags when `GH_AW_DURABLE_RESUMED` is
`true`; the parent run is available as `GH_AW_DURABLE_PARENT_RUN_ID`. No extra
durable dependencies are needed for session-file continuation. This restores
conversation state, not the native library's durable task or replay guarantees.

`behaviors.durable.files` is required. Paths must be explicit, non-overlapping
files or directories under `/tmp/gh-aw/agent/`, without globs or symlinks. gh-aw
recursively snapshots only these paths and restores them before the harness
runs. A native implementation can declare `$GH_AW_DURABLE_CHECKPOINT` to persist
the compiler-managed checkpoint file instead.

The `execution` object is required; `installation` and `harness-script` are
optional. When a native implementation needs extra dependencies, each dependency
uses the existing installation fields: `package-manager: npm`, a valid
`package-name`, an exact literal `version`, and a `verify-command`. Durable
dependencies are installed and verified in addition to the ordinary engine
installation. The durable execution and harness replace the ordinary ones;
workflow-level command, driver, and harness overrides are rejected.
Durable and ordinary execution must use the same `protected-session-capture`
setting so capture verification and publication remain consistent.

The harness also receives `GH_AW_DURABLE_STORAGE=artifact`,
`GH_AW_DURABLE_DIR`, and `GH_AW_DURABLE_CHECKPOINT`. Persist only session state,
never credentials or runtime authentication. gh-aw restores and publishes the artifact and applies
the configured retention period. The engine is responsible for checkpoint
compatibility, replay safety, fresh credential binding, telemetry, and unified
session events. See [Durable runs](/gh-aw/reference/engines/#durable-runs)
for parent selection, retention, and continuation limitations.

Artifact files include an integrity-checked UTF-8 projection so host secret
redaction also examines binary session state. If redaction changes a snapshot,
publication fails instead of uploading credentials or a corrupted session.

### Protected session capture

`engine.behaviors.execution.protected-session-capture` is a boolean, defaulting to `false`. It belongs to the shared declarative engine definition, not the workflow root or built-in `engine.harness`. Merge this fragment into a definition that already has its installation, isolated recorder, and verifying `behaviors.log-parser`:

```aw wrap
engine:
  id: example-engine
  behaviors:
    execution:
      command-name: example-engine
      protected-session-capture: true
```

The consuming workflow imports the compatible definition:

```aw wrap
imports:
  - shared/example-engine.md
engine:
  id: example-engine
sandbox:
  agent:
    runtime: docker
```

`engine.behaviors.execution.protected-session-capture: true` uses AWF's native `--capture-command-output` (AWF v0.28.67 or newer). It requires a Linux runner and an enabled, non-TTY Docker runtime; external microVM runtimes and agent access to a Docker socket are unsupported. AWF validates effective mount isolation before execution, including aliases and custom mounts. Capture paths are scoped to the workflow run, attempt, job, and matrix index, with a separate explicit AWF working directory. Outer startup retries are disabled; AWF owns native attempt boundaries.

The definition's `parseLog(logContent)` receives a string and returns `{ markdown, logEntries, mcpFailures, maxTurnsHit }`. Publication requires nonempty canonical `logEntries` after recorder verification; Markdown alone is insufficient. gh-aw manages the native invocation and capture paths, and the harness must not override them. `docker` is the default runtime; `docker-sudo-iptables` is also supported.

The parser receives only the final started attempt's **stderr**, selected from `metadata.json`. Stdout, runner presentation, and sandbox-written `agent-stdio.log` are never fallbacks. Missing, incomplete, undrained, or truncated capture fails publication. A nonzero command exit can still have a complete capture; the native exit code remains authoritative over any shared exit-code sidecar. The 64 MiB limit covers both streams and all attempts together. Raw captures stay private; only redacted structured events and normalized metrics are published. Configured secrets and mask requests from either stream redact event payloads and summaries; mask requests are never session observations. The sandbox-writable `agent-errors.jsonl` source and its temporary sibling are discarded. Redaction that alters structural fields fails publication and removes stale session artifacts. Unified session uploads proceed only after verification, publication, and cleanup all succeed.

Protected session capture is not compatible with `evals`, which runs a secondary engine invocation that consumes `evals.log`; compilation rejects this combination.

Protected verification and publication run before safe-output ingestion. The trusted parser step receives configured secret values for publication redaction, but these bindings are not added to the guest environment. Outcome collection uses only the verified canonical session, with no shared-log or error-sidecar recovery. Unified and fallback artifact uploads both require successful protected parsing.

The definition's parser is repository-authorized executable configuration, not untrusted captured data. It runs on the runner in `actions/github-script`, outside the agent sandbox, with the agent job's GitHub token permissions and runner network access. Protected capture does not isolate malicious engine definitions: review and pin the parser along with the definition's other executable behaviors before importing it. Secret bindings are limited to references collected from the workflow environment and generated workflow YAML; their values are required for exact-match redaction of configured secrets that have no recognizable token format. Supplying only secret names would leave those values exposed in published artifacts and summaries.

> [!CAUTION]
> Native capture protects storage, not the origin of guest-side bytes. The engine must isolate its recorder from same-UID tools and verify its session framing before returning events. A matching key prefix or a public-key header on an otherwise accessible pipe is not authentication. The compiler explicitly `exec`s the final harness, but the harness must replace remaining launchers, protect its key and capture descriptors, route ordinary tool output to stdout, and reject invalid or incomplete signed streams without a legacy-parser fallback. Pydantic's existing keyed-stdout integration must adapt before enabling this option.

The [session ingestion specification](/gh-aw/specs/unified-agent-session-specification/#protected-declarative-session-ingestion) defines the source, verification, and publication requirements. Compile a consuming workflow with `gh aw compile <workflow-name> --strict` to check configuration and generated wiring; compilation does not prove recorder authenticity or descriptor isolation.

Engine authors can exercise the generated launcher's Linux descriptor boundary with `GH_AW_NATIVE_CAPTURE_E2E=1 go test -tags integration ./pkg/workflow -run '^TestProtectedSessionCaptureAWFDescriptorIsolation$' -count=1`. This opt-in regression requires the pinned `awf` CLI, Docker, and a `RUNNER_TEMP` outside agent-visible mounts. It uses a non-dumpable Python recorder reached through Node `execve`; it does not validate an engine's signing protocol.
