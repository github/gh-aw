---
title: Sandbox Configuration
description: Configure sandbox environments for AI engines including AWF agent container, mounted tools, runtime environments, and MCP Gateway
sidebar:
  order: 1350
disable-agentic-editing: true
---

The `sandbox` field configures sandbox environments for AI engines (coding agents), providing two main capabilities:

1. **Coding Agent Sandbox** - Controls the agent runtime security using AWF (Agent Workflow Firewall)
2. **Model Context Protocol (MCP) Gateway** - Routes MCP server calls through a unified HTTP gateway

## Configuration

### Coding Agent Sandbox

Configure the coding agent sandbox type to control how the AI engine is isolated:

```yaml wrap
# Use AWF (Agent Workflow Firewall) - default
sandbox:
  agent: awf

# Disable coding agent sandbox - requires an explicit feature flag
features:
  dangerously-disable-sandbox-agent: true
sandbox:
  agent: false

# Or omit sandbox entirely to use the default (awf)
```

**Default Behavior**

If `sandbox` is not specified in your workflow, it defaults to `sandbox.agent: awf`. The coding agent sandbox is recommended for all workflows.

**Disabling Coding Agent Sandbox**

Setting `sandbox.agent: false` disables the agent firewall while keeping the MCP gateway enabled. This removes a trust boundary and is only supported when `strict: false`.

To disable the agent sandbox, you **must** set `features.dangerously-disable-sandbox-agent: true`. Missing, false, and non-boolean values are rejected by the compiler.

```yaml wrap
features:
  dangerously-disable-sandbox-agent: true
sandbox:
  agent: false
strict: false
```

> [!WARNING]
> Disabling the agent sandbox removes a security trust boundary and is always rejected in strict mode. Only use this opt-out in controlled environments where the agent can be trusted with direct network access.

### Runtime Profiles

`sandbox.agent.runtime` is the single selector for the sandbox security and topology profile. Each value resolves to one supported combination of container runtime, AWF privileges, and host access:

| Runtime | Effective behavior |
| --- | --- |
| `docker` (default) | Default Docker runtime, rootless AWF, network isolation |
| `docker-sudo-iptables` | Docker with privileged AWF, legacy `iptables` networking, and host/service access |
| `cloud-hypervisor` | Preview KVM runtime with its required privileged launcher |
| `nvx` | Fail-closed preview NVX one-shot microVM; requires explicit configuration and a Linux x86_64 KVM host |

Omitting `runtime` is equivalent to `runtime: docker`, which keeps the secure default.

For Cloud Hypervisor on eligible GitHub-hosted runners, `sandbox.agent.guest` selects an [attested custom root filesystem](/gh-aw/reference/agent-runtimes/#attested-custom-root-filesystem) for the primary agent. Use this field instead of `sandbox.agent.args` or `sandbox.agent.env`. It requires AWF `v0.30.4` or newer.

The runtime determines whether the agent can reach the host. Cloud Hypervisor needs elevated privileges to start the VM, but the guest does not gain host access. The execution role determines which supporting services join the isolated network. For example, a threat detector can run on an isolated network without attaching the main agent's MCP services.

On a dedicated self-hosted runner, set `runs-on` to the runner pool and explicitly select `cloud-hypervisor` or `nvx` for the **primary agent**. Both require AWF `v0.29.26` or newer and attested runtime assets matching the selected AWF release. A runner label routes the job; it does not select a microVM or establish that the host is eligible. AWF checks the actual runner and fails without starting a Docker agent if the self-hosted microVM prerequisites are not met.

The operator must provision Ubuntu 24.04 x86_64, usable `/dev/kvm` and `/dev/net/tun`, writable cgroup v2 with `cpu`, `memory`, and `pids`, non-interactive sudo, and local rootful Docker with Compose v2 sharing the runner filesystem. Cloud Hypervisor also needs Landlock; NVX needs seccomp `kill_process` and a workload-specific guest layer. ARC/DinD and containerized jobs are not supported. AWF through `v0.29.30` requires GitHub-hosted runners for [Cloud Hypervisor enclaves](/gh-aw/experimental/enclaves/). See [Self-hosted microVM requirements](/gh-aw/reference/agent-runtimes/#self-hosted-microvm-requirements).

Privileged profiles invoke the system-installed AWF binary and preserve exported runner variables by name, including on `sudo-rs` hosts that ignore `sudo -E`. AWF's agent credential exclusions still apply; preserving the launcher environment does not grant those credentials to the agent.

Prefer `nvx` for workflows that untrusted actors can trigger, such as those with `on.roles: all`. The default Docker runtime runs the agent as the runner's user and shares the runner's `/tmp`, so a sandbox escape can reach runner processes and their tokens. The [`untrusted-roles-detection`](/gh-aw/reference/workflow-linters/) linter recommends `nvx` when such workflows also disable threat detection.

The `nvx` runtime never falls back to another runtime. It requires a workload-specific guest layer, the AWF release's provenance bundle and manifest, and all three security opt-ins. The compiler checks the host and verifies the offline attestation before starting AWF. See [Agent Runtime Selection](/gh-aw/reference/agent-runtimes/#nvx-preview) for the complete configuration and compatibility requirements.

```yaml wrap
sandbox:
  agent:
    runtime: docker-sudo-iptables
    allow-host-ports: [9000]
```

The compiler derives every privilege the selected runtime needs. Unsupported combinations, such as `allow-host-ports` outside `docker-sudo-iptables`, fail at compile time. See [Agent Runtimes](/gh-aw/reference/agent-runtimes/) for runner prerequisites.

### MCP Gateway (Experimental)

Route MCP server calls through a unified HTTP gateway:

```yaml wrap
features:
  mcp-gateway: true

sandbox:
  mcp:
    port: 8080
    agent-id: "${{ secrets.MCP_GATEWAY_AGENT_ID }}"
```

### Combined Configuration

Use both coding agent sandbox and MCP gateway together:

```yaml wrap
features:
  mcp-gateway: true

sandbox:
  agent: awf
  mcp:
    port: 8080
```

## Coding Agent Sandbox Types

### AWF (Agent Workflow Firewall)

AWF is the default coding agent sandbox that provides network egress control through domain-based access controls. Network permissions are configured through the top-level [`network`](/gh-aw/reference/network/) field.

```yaml wrap
sandbox:
  agent: awf

network:
  firewall: true
  allowed:
    - defaults
    - python
    - "api.example.com"
```

#### Custom CA certificate for the API proxy

Set `sandbox.agent.ca-cert` to a host path containing a PEM CA certificate to trust it when verifying upstream TLS connections through AWF's API proxy. The file is bind-mounted read-only into the API proxy sidecar. This setting requires AWF v0.28.10 or later.

This setting applies to the agent job. The detection job runs separately; see [Private CA certificates in Threat detection](/gh-aw/reference/threat-detection/#private-ca-certificates) for its CA inheritance and provisioning behavior.

#### Filesystem Access

AWF makes the host filesystem visible inside the container with appropriate permissions:

| Path Type | Mode | Examples |
|-----------|------|----------|
| User paths | Read-write | `$HOME`, `$GITHUB_WORKSPACE`, `/tmp` |
| System paths | Read-only | `/usr`, `/opt`, `/bin`, `/lib` |
| Docker socket | Hidden | `/var/run/docker.sock` (security) |

#### Host Binaries

All host binaries are available without explicit mounts: system utilities, `gh`, language runtimes, build tools, and anything installed via `apt-get` or setup actions. Verify with `which <tool>`.

> [!WARNING]
> Docker socket is hidden for security. Agents cannot spawn containers.

#### Host Service Ports (`services:`)

The AWF sandbox reaches GitHub Actions `services:` containers through `--allow-host-service-ports`, which resolves each service's actual (possibly dynamically assigned) host port at runtime. This mechanism, and the explicit `allow-host-ports` escape hatch below, both require `sandbox.agent.runtime: docker-sudo-iptables`: the default (strict) runtime profile does not provide a route to host services, even when host-access flags are combined.

```yaml wrap
sandbox:
  agent:
    runtime: docker-sudo-iptables

services:
  postgres:
    image: postgres:18
    ports:
      - 5432:5432
```

For host daemons that are not declared in `services:`, add an explicit allowlist (also `docker-sudo-iptables` only):

```yaml wrap
sandbox:
  agent:
    runtime: docker-sudo-iptables
    allow-host-ports: [9000]
```

Use `allow-host-ports` only for ports that cannot be represented by `services:`. The compiler rejects values outside the TCP port range `1` through `65535`, and rejects ports AWF always blocks as dangerous (e.g. `22`, `3306`, `5432`, `6379`, `9200`) — reach those through `services:` instead.

#### Environment Variables

AWF forwards environment variables via `--env-all` with compiler-managed exclusions. Host-only temporary-directory variables (`TMPDIR`, `GH_AW_RUNTIME_TMP_DIR`, and `GH_AW_RUNTIME_TMP_ID`) are excluded from agent and threat-detection sandboxes, allowing each sandbox to use its own temporary directory. Host-side steps retain the private runtime directory. The host `PATH` is captured as `AWF_HOST_PATH` and restored inside the container, preserving setup action tool paths.

> [!NOTE]
> Go's "trimmed" binaries require `GOROOT` - AWF automatically captures it after `actions/setup-go`.

#### Runtime Tools

Setup actions work transparently. Runtimes update `PATH`, which AWF captures and restores inside the container.

```yaml wrap
---
jobs:
  setup:
    steps:
      - uses: actions/setup-go@v5
        with:
          go-version: '1.25'
      - uses: actions/setup-python@v5
        with:
          python-version: '3.12'
---

Use `go build` or `python3` - both are available.
```

#### Memory Limit (`sandbox.agent.memory`)

By default, AWF uses its own built-in memory limit for the agent container. Set `sandbox.agent.memory` to override this limit on large-memory runners:

```yaml wrap
sandbox:
  agent:
    memory: 8g
```

Valid values are a positive integer followed by a unit: `b`, `k`, `m`, or `g` (case-insensitive). Examples: `512m`, `4g`, `8g`, `1024m`.

When omitted, AWF's own default memory limit applies. Specifying an invalid format (e.g., `48gb` or `48`) is rejected at compile time.

> [!NOTE]
> Exit code 137 means the process received `SIGKILL`. A memory limit can be one cause, but verify with logs before changing `memory`. If you increase `memory`, leave headroom for the runner OS and other processes.

#### Release integrity (`sandbox.agent.checksums-sha256`)

To download an AWF version not covered by the setup action's built-in pins, set its version and checksum-manifest digest together:

```yaml wrap
sandbox:
  agent:
    version: v0.28.62
    checksums-sha256: "0b03f6ea5b638356a799fa541ade4fd7902a6ac8d7c3f0252ee09d8259a4ce8f"
```

The example pins v0.28.62; change both fields for another release. `checksums-sha256` authenticates the release's **`checksums.txt` manifest**, which supplies digests for the Node bundle and platform binaries. It is not an individual binary or container-image digest.

The value must contain exactly 64 lowercase hexadecimal characters from an independently trusted channel. The version must be a literal semantic release tag, with an optional `v` prefix. Missing versions, `latest`, expressions, disabled sandboxes, and custom `command` installers are rejected when a pin is supplied. Without a supplied pin, only releases covered by the setup action's built-in pins can be downloaded.

The version and pin propagate to AWF installations in agent, threat-detection, and eval jobs. A mismatch fails installation before execution; a bundle integrity failure cannot fall back to a binary. Container-image pins and guest attestations remain separate controls. For the Copilot CLI, use [`engine.checksums-sha256`](/gh-aw/reference/engines/copilot/#copilot-release-checksum-pins).

#### Model fallback (`sandbox.agent.model-fallback`)

On AWF v0.29.22 and newer, the API proxy automatically recovers from retired or unavailable models using same-provider coding-tier ordering when no explicit `fallback-models` chain is configured. Recovery keeps model-policy and budget guards. Legacy `middle_power` selection is removed; its `strategy` field is accepted as a deprecated no-op. Set `model-fallback: false` to disable automatic recovery:

```yaml wrap
sandbox:
  agent:
    model-fallback: false
```

Older AWF releases may rewrite unrecognized model IDs using their built-in catalog. Disable fallback for provider-specific identifiers such as BYOK Azure OpenAI deployment names and self-hosted routers. When an [`OPENAI_BASE_URL` or `ANTHROPIC_BASE_URL` custom endpoint](/gh-aw/reference/engines/#custom-api-endpoints-via-environment-variables) is configured in `engine.env`, automatic fallback is disabled; set this field explicitly to override that default. Explicit fallback chains and connector inference always disable automatic substitution.

#### Token steering (`sandbox.agent.token-steering`)

This setting controls AWF's budget notices, which warn the agent when the run's AI credits or time are nearly spent. Notices are on by default; steering never changes the provider or model. To turn the notices off for a workflow:

```yaml wrap
sandbox:
  agent:
    token-steering: false
```

With notices on, AWF adds a notice to the next eligible model request after the run crosses 80, 90, 95 or 99% of its AI-credit budget or its runtime deadline. With AWF releases after v0.29.11, each conversation in the run, sub-agents included, gets the latest notice once rather than every notice: if several thresholds pass before its next request, only the newest is sent. The notice states how much budget or time is left, then says what to do, and a further notice comes when about five requests' worth of credits, or about five minutes, remain. On those releases, notices stay on when [`max-ai-credits: -1`](/gh-aw/reference/frontmatter/#ai-credits-guardrail-max-ai-credits) removes the budget, unless `token-steering: false` is set: time notices use the agent deadline and credit notices use AWF's hard cap. The hard cap is 10,000 AI credits by default; the runner operator can change it with `AWF_AI_CREDITS_HARD_CAP` (gh-aw does not set it), and AWF clamps any larger budget to it. Up to AWF v0.29.11, notices are on only when gh-aw enables them in the AWF config, which it does for every workflow with a credit budget. This setting does not apply to threat-detection runs, whose notices always follow these defaults.

Runtime notices need an agent deadline, which gh-aw sends for all runtimes with AWF v0.28.51 or newer:

- **Literal `timeout-minutes`** (for example `timeout-minutes: 30`): the AWF config gets `container.agentTimeout` set to that value and `GH_AW_TIMEOUT_MINUTES` stays at that value, while the GitHub Actions `agentic_execution` step `timeout-minutes` receives 2 minutes of teardown headroom (for example `32`) so AWF can stop the container, persist its host-owned timeout outcome, and finish cleanup before Actions cancels the step. The implicit default `agent` job timeout reserves 10 minutes above the padded step for setup and artifact upload within runner limits.
- **Expression timeout**, including the default that workflows without `timeout-minutes` compile to (`${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}`): the agent step gets the step timeout in `GH_AW_ENGINE_STEP_TIMEOUT_MINUTES`, and `awf` receives it at run time as `--agent-timeout`. The AWF config has no `agentTimeout`, and the step `timeout-minutes` passes through unchanged without teardown headroom.
- **AWF older than v0.28.51**: other runtimes receive neither timeout. Cloud Hypervisor and NVX retain their runtime limit using the same literal or expression handling, but those releases do not have the same guaranteed steering support.

Explicit `jobs.agent.timeout-minutes` caps and GitHub Actions limits (such as the 360-minute step limit, standard GitHub-hosted runners' 360-minute job limit, or `ubuntu-slim`'s 15-minute cap) are honored without shrinking `GH_AW_TIMEOUT_MINUTES` or `container.agentTimeout`. When an explicit job cap, runner limit, or expression-based timeout leaves insufficient headroom, host-timeout deadline ordering is not guaranteed and GitHub Actions can cancel the step or job before AWF's deadline (AWF exit code 124), possibly before a notice is sent. A notice cannot interrupt an in-progress tool or guarantee another eligible model request. The threat-detection run uses its own job timeout without extra step headroom. Delivered notices are listed in `gh aw audit` and `gh aw logs --json` (see [Artifacts](/gh-aw/reference/artifacts/)); when the unified session cannot be read, these outputs report `steering_notices_unavailable: true` instead of an empty list.

#### Custom infrastructure images (`sandbox.agent.images`)

Self-hosted and air-gapped deployments can mirror, scan, approve, and preload every privileged image AWF launches. Set `sandbox.agent.images` to select digest-pinned replacements for AWF's infrastructure images (requires AWF v0.28.4 or newer):

```yaml wrap
sandbox:
  agent:
    version: v0.28.4
    images:
      squid: registry.example.com/approved/squid:v0.28.4@sha256:<64-hex-digest>
      agent: registry.example.com/approved/agent:v0.28.4@sha256:<64-hex-digest>
      api-proxy: registry.example.com/approved/api-proxy:v0.28.4@sha256:<64-hex-digest>
```

The compiler emits the manifest as `container.images` in the generated AWF configuration.

Supported image roles: `squid`, `agent`, `api-proxy`, `router`, `cli-proxy`, `build-tools`, `doh-proxy`, `enclave-script`, `enclave-agent`, `enclave-mcp-server`, and `dind-staging`.

Rules enforced at compile time:

- Every value must be a literal, registry-qualified reference with both a tag and an immutable digest: `registry/repository:tag@sha256:<64 lowercase hex characters>`. Expressions (`${{ ... }}`), environment interpolation, and any other dynamic value are rejected, so no runtime input can influence an infrastructure image.
- Unknown roles are rejected.
- The manifest must cover every role required by the enabled features: `squid`, `agent`, and `api-proxy` are always required; `router` is required when [`engine.model-routing`](/gh-aw/reference/model-routing/) is set; `cli-proxy` is required with [`tools.github.mode: gh-proxy`](/gh-aw/reference/tools/), the `integrity-reactions` feature, or raw `--difc-proxy-host` AWF arguments; `build-tools` is required with [`runner.topology: arc-dind`](/gh-aw/reference/self-hosted-runners/); `doh-proxy` is required when legacy-security raw AWF arguments enable `--dns-over-https`; `dind-staging` is required when raw AWF arguments enable `--dind-pre-stage-dirs`, `--dind-stage-engine-binary-path`, or `--dind-stage-engine-binary-target-path`; `enclave-script` and `enclave-agent` are required for their corresponding [enclave](/gh-aw/experimental/enclaves/) executors, and `enclave-mcp-server` is required whenever any enclave is enabled. AWF fails closed rather than falling back to a default, so an incomplete manifest is a compile error.
- The manifest cannot be combined with controls that select a different effective image: SSL bump, per-enclave `image` overrides, and AWF arguments such as `--image-tag`, `--image-registry`, `--agent-image`, `--build-local`, `--sysroot-image`, and `--dind-staging-image`. The compiler-owned `container.imageTag` is suppressed when the manifest is set.

Omit the field to keep AWF's default role references and gh-aw's existing digest-pin resolution.

> [!NOTE]
> AWF does not accept registry credentials in configuration. The Docker daemon on the runner must already be authenticated to the registry hosting these images.

> [!NOTE]
> Repository-level `.github/workflows/aw.json` `container_pins` mappings already participate in AWF predownload and lock metadata by redirecting AWF's default references. They do not configure the role references AWF resolves at runtime. `sandbox.agent.images` is the authoritative per-workflow runtime manifest and matching predownload set.
>
> `container_pins` never redirects an AWF role supplied by `sandbox.agent.images`: each manifest reference is already a complete, digest-pinned literal, so gh-aw pre-pulls and records it in lock metadata unchanged. Mappings continue to transform non-AWF workflow containers, and they continue to transform default AWF predownload references when `sandbox.agent.images` is omitted.

#### Copilot BYOK request customization (`sandbox.agent.targets.copilot`)

When routing Copilot through a BYOK-compatible upstream behind the AWF proxy, you can attach custom headers, extra request body fields, and an explicit session identifier on upstream requests:

```yaml wrap
sandbox:
  agent:
    targets:
      copilot:
        extra-headers:
          x-openrouter-title: my-workflow
          http-referer: https://github.com/${{ github.repository }}
        extra-body-fields:
          custom-field: custom-value
        session-id: ${{ github.run_id }}
```

Use this for OpenAI-compatible proxies and gateways that expect additional request metadata. `session-id` is opt-in only; gh-aw does not derive it automatically.

> [!NOTE]
> Set `session-id` only when your upstream expects a session identifier. Some strict OpenAI-compatible providers reject unknown `session_id` fields, so automatic injection would be unsafe.

#### Go cache paths in AWF (`GOMODCACHE` / `GOCACHE`)

Runner-home cache directories may not be writable inside AWF. Set `GOMODCACHE` and `GOCACHE` to explicit writable paths in workflow-level `env` or `engine.env`, and make the cache's `path` match. Environment variables written to `$GITHUB_ENV` in a custom setup job do not carry over to the agent job.

See [Go cache configuration](/gh-aw/reference/faq/#how-should-i-configure-go-caches-safely-in-agentic-workflows) for separate module and build caches, checksum verification, trust scopes, and a pre-build artifact handoff.

## MCP Gateway

The MCP Gateway routes all MCP server calls through a unified HTTP gateway, enabling centralized management, logging, and authentication for MCP tools.

## Feature Flags

Some sandbox features require feature flags:

| Feature | Flag | Description |
|---------|------|-------------|
| MCP Gateway | `mcp-gateway` | Enable MCP gateway routing |

Enable feature flags in your workflow:

```yaml wrap
features:
  mcp-gateway: true
```

## Long Build Times

Repositories with lengthy build or test cycles — C++ codebases, large monorepos, or complex integration suites — can exhaust the default 20-minute job timeout or hit individual tool-call time limits. This section describes how to tune those limits.

### Setting the Job Timeout (`timeout-minutes`)

The `timeout-minutes` frontmatter field sets the maximum wall-clock time for the entire agent job. The default is 20 minutes. For repositories where a full build or test run takes 10 minutes or more, increase this value:

```yaml wrap
---
on: issues

timeout-minutes: 60   # 60-minute budget for the agent job
---

Fix the failing test in the C++ core library.
```

**Recommended values by repository type:**

| Repository type | Typical build time | Suggested `timeout-minutes` |
|-----------------|-------------------|------------------------------|
| Small (scripts, docs) | < 2 min | 20 (default) |
| Medium (Go, Python, Node) | 2–10 min | 30–60 |
| Large (C++, Rust, Java monorepo) | 10–30 min | 60–120 |
| Very large (distributed, full CI) | > 30 min | 120–360 |

GitHub Actions enforces a hard upper limit of 360 minutes (6 hours) for a single job.

`timeout-minutes` also accepts a GitHub Actions expression, making it easy to parameterize in `workflow_call` reusable workflows:

```yaml wrap
on:
  workflow_call:
    inputs:
      job-timeout:
        type: number
        default: 60

---

timeout-minutes: ${{ inputs.job-timeout }}
```

### Concrete Example: 30-Minute Timeout for a C++ Repository

```yaml wrap
---
on:
  issues:
    types: [opened, labeled]

engine: copilot

runs-on: [self-hosted, linux, x64, large]   # fast self-hosted runner
timeout-minutes: 30                          # 30-minute agent budget

tools:
  bash: [":*"]
  timeout: 300                               # 5-minute per-tool-call budget

network:
  allowed:
    - defaults
    - go
    - node
---

Reproduce the bug described in this issue, add a regression test, and fix it.
Build with `cmake --build build -j$(nproc)` and verify with `ctest --output-on-failure`.
```

### Splitting Build and Test into Separate Steps

Instead of relying on a single large timeout, break long workflows into a custom `jobs:` setup step that caches build outputs, then runs the agent on the pre-built workspace:

```yaml wrap
---
on: issues

timeout-minutes: 45

jobs:
  setup:
    steps:
      - name: Restore build cache
        uses: actions/cache@v4
        with:
          path: build/
          key: cpp-build-${{ hashFiles('CMakeLists.txt', 'src/**') }}
          restore-keys: cpp-build-
      - name: Build (if cache miss)
        run: |
          cmake -B build -DCMAKE_BUILD_TYPE=Release
          cmake --build build -j$(nproc)
      - name: Save build cache
        uses: actions/cache/save@v4
        with:
          path: build/
          key: cpp-build-${{ hashFiles('CMakeLists.txt', 'src/**') }}
---

The build artifacts are already in `build/`. Run the failing tests with
`ctest --test-dir build --output-on-failure -R <pattern>` and fix any failures.
```

Pre-building in a setup job ensures the agent's `timeout-minutes` budget is spent on analysis and code changes, not waiting for compilation.

### Per-Tool-Call Timeout (`tools.timeout`)

`tools.timeout` sets a per-operation timeout in seconds where supported by the engine. For Codex, it controls native MCP tool calls and does not limit shell-command duration. Pi does not apply this setting to shell commands. Use `timeout-minutes` to bound overall execution.

```yaml wrap
tools:
  timeout: 600   # 10 minutes per supported tool operation
```

Claude and Codex default to 60 seconds. See [Tool Timeout Configuration](/gh-aw/reference/tools/#tool-timeout-configuration) for details.

### Self-Hosted Runners for Fast Hardware

For repositories where build time exceeds 10 minutes on standard GitHub-hosted runners, self-hosted runners with more CPU cores, faster storage, and pre-warmed dependency caches can dramatically reduce wall-clock time:

```yaml wrap
---
on: issues

runs-on: [self-hosted, linux, x64, large]   # 32-core self-hosted runner
timeout-minutes: 30
---

Run the full test suite and fix any failures.
```

See [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/) for setup instructions, including Docker and `sudo` requirements.

### Caching Build Artifacts Between Runs

Use `actions/cache` in a custom `jobs.setup` block to persist build artifacts across agentic runs. This avoids redundant compilation and keeps the agent job within tighter time budgets:

```yaml wrap
---
on: issues

timeout-minutes: 30

jobs:
  setup:
    steps:
      - uses: actions/cache@v4
        with:
          path: |
            ~/.gradle/caches
            build/
          key: gradle-${{ hashFiles('**/*.gradle*') }}
          restore-keys: gradle-
      - run: ./gradlew build -x test --parallel
---

Review the failing tests and apply a fix. Build artifacts are pre-cached.
```

## Learn More

- [Network Permissions](/gh-aw/reference/network/) - Configure network access controls
- [AI Engines](/gh-aw/reference/engines/) - Engine-specific configuration
- [Tools](/gh-aw/reference/tools/) - Configure MCP tools and servers
- [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/) - Use custom hardware for long-running jobs
- [Frontmatter Reference](/gh-aw/reference/frontmatter/#run-configuration-run-name-runs-on-runs-on-slim-timeout-minutes) - `timeout-minutes` syntax
