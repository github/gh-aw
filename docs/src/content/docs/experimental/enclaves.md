---
title: Repository and HTTP server enclaves
description: Configure AWF script, agent, and isolated HTTP server enclaves through the trusted MCP gateway.
---

The top-level `enclaves` array selects one isolated HTTP server or finite-disclosure access to approved repositories. Omit the array to disable enclaves.

Enclaves require the AWF firewall, AWF `v0.25.3` or newer, and network isolation, which every supported `sandbox.agent.runtime` profile provides. The compiler launches mcpg in bridge mode so AWF can attach it to the isolated topology.

## Standalone HTTP server

Use `enclaves[].server` as the only entry. Replace the example image and digest with a pinned Linux/amd64 service that listens on port 3000 and returns HTTP 2xx for `GET /health`. No repository seed, `host-github-token`, delegation controller, or extra network domain is needed.

```aw wrap
on: workflow_dispatch
network:
  allowed: [defaults]
sandbox:
  agent:
    runtime: cloud-hypervisor
enclaves:
  - server:
      runtime: cloud-hypervisor
      image: ghcr.io/example/api@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
      port: 3000
      healthcheck: /health
      sensitivity: trusted
      writable_paths: [/app/cache]
      limits:
        memory_limit: 1g
        max_requests: 10
    timeout: 120
```

To check connectivity, call `enclave_http_request` with `{"path":"/health"}`. This is the only tool on the `awf-enclave` route unless you add a browser. AWF fixes the destination; the agent receives no direct URL or published port. Use an origin-relative path, not a full URL. The broker defaults to GET, accepts `bodyEncoding: "base64"` for binary request bodies, and supports `rawPath: true` to preserve the original path without changing the origin.

Server enclaves require AWF `v0.29.28` or newer and MCPG `v0.5.20` or newer. AWF `v0.29.28` requires a Docker primary. Starting with AWF `v0.29.29`, the primary and enclave runtimes must match. The default `server.runtime` is `cloud-hypervisor`; set `sandbox.agent.runtime: cloud-hypervisor` to run the primary and server in separate microVMs on a GitHub-hosted Ubuntu x86_64 KVM runner.

Allow memory for both VMs and free disk space for two sparse `rootfs.ext4` copies. A standard `ubuntu-24.04` runner can fail with `sparse artifact copy failed (ENOSPC)`. Free disk space before startup or select a larger KVM runner with `runs-on`, such as `ubuntu-latest-8-cores` or `githubnext-ace-ubuntu-24.04-xl` if available to your organization. If actionlint rejects a custom label, list it under `self-hosted-runner.labels` in `.github/actionlint.yaml`. This lint setting does not establish runner eligibility.

AWF through `v0.29.30` rejects self-hosted Cloud Hypervisor enclaves, including servers. The primary-agent minimum (`v0.29.26`) is insufficient. Only attempt this with a newer verified `sandbox.agent.version` that supports self-hosted enclaves, not `latest` or a custom `sandbox.agent.command`. The compiler requests the self-hosted profile explicitly. If AWF rejects it or host validation fails, the job stops without Docker fallback.

Meet the [self-hosted microVM requirements](/gh-aw/reference/agent-runtimes/#self-hosted-microvm-requirements) and install `gh` and `rsync`. Run directly on a dedicated Ubuntu 24.04 x86_64 host, not in a container or ARC/DinD. Provision KVM and TUN access yourself. Setup skips the hosted image and KVM ACL steps and preserves `GITHUB_ACTIONS` and `RUNNER_ENVIRONMENT` across sudo.

For a Docker primary, set `server.runtime: docker` for shared-kernel isolation. Docker server enclaves require executable static BusyBox at `/usr/bin/busybox` on the Docker daemon host (for example, install `busybox-static`). The runner checks this prerequisite using `readelf` when not using ARC DinD; for a separate Docker daemon, verify it on the daemon host as well. Both runtimes provide a read-only root and no external network. Up to eight unique, normalized, absolute non-system `writable_paths` receive private `rw,nosuid,nodev,noexec` tmpfs mounts.

For example, a Juice Shop image that writes data and uploads can use `writable_paths: [/juice-shop/data, /juice-shop/ftp]`. Include any asset directories the application modifies. A tmpfs mount hides existing files at that path and loses its contents on shutdown. If the service needs those files, publish a wrapper image that copies seed files from a read-only location into the mounts at startup. Set `server.image` to the published image's literal `@sha256:` digest reference at compile time, not a tag alone or a runtime expression.

`timeout` sets the lifetime including startup (1–4740 seconds, default 600). `readiness_timeout` allows 1–300 seconds for the health check (default 30, capped by the lifetime). `receipts` defaults to `false`. Under `limits`, set `memory_limit`, `cpu_limit`, `pids_limit`, `tmpfs_limit`, `max_requests`, `max_request_bytes`, `max_response_bytes`, `requests_per_second`, or `request_timeout_ms`. For VM sizing, the unpacked image and each tmpfs must individually fit within half the VM memory. See the [AWF configuration reference, §14.1b](https://github.com/github/gh-aw-firewall/blob/v0.29.29/docs/awf-config-spec.md).

> [!CAUTION]
> HTTP responses do not use repository disclosure budgets. Use only services whose responses may be returned in full to the agent. `server.sensitivity` is a required gh-aw compile-time policy, not an AWF field. Specify `public` or `trusted` to allow the HTTP tool. The compiler rejects `internal`, `confidential`, and `sealed` because the broker cannot enforce those restrictions. `trusted` does not grant credentials or additional network access.

### Pair a browser with the server

Add `browser` under the same `enclaves[].server` entry, alongside `image` and `port`. Replace the example digest with a pinned image containing headless Chromium and the AWF guest runner. The browser runs in a separate microVM and can reach only the paired server through AWF's proxy.

```yaml
browser:
  image: ghcr.io/example/browser@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
  readiness_timeout: 60
  receipts: true
  limits:
    shm_limit: 256m
    max_requests: 512
```

The compiler requires AWF `v0.29.33` or newer (provisional minimum; verify the release includes [#13447](https://github.com/github/gh-aw-firewall/pull/13447) and [#13465](https://github.com/github/gh-aw-firewall/pull/13465)) and MCPG `v0.5.20` or newer. Set `sandbox.agent.runtime: cloud-hypervisor`. Both `server.runtime` and `browser.runtime` default to `cloud-hypervisor` and reject Docker. Keep `server.sensitivity` at `public` or `trusted`.

Use `enclave_browser_run` for a declarative sequence, or `enclave_browser_open`, `enclave_browser_action`, and `enclave_browser_close` for a session. These tools share the `awf-enclave` route with `enclave_http_request`.

Browser receipts default to `true`. Setting `redact_headers` replaces the defaults (`authorization`, `cookie`, `set-cookie`, `proxy-authorization`, and `x-api-key`); include these names in any custom list to keep them redacted in audit logs. Browser `writable_paths` follow the server path rules. Browser `limits` also support `shm_limit` for Chromium and `max_static_asset_requests` for a separate asset budget. AWF starts the server before the browser, so allow time for both in the enclave lifetime.

## Repository executors

The compiler registers `enclave_run_script` or `enclave_run_agent` from the keyed entries on the `awf-enclave` MCP route.

```yaml
sandbox:
  agent:
    id: awf
enclaves:
  - script:
    repos:
      - repo: octo-org/private-service
        sensitivity: confidential
    timeout: 45
  - agent:
      model: gpt-5
    repos:
      - repo: octo-org/private-service
        sensitivity: confidential
    timeout: 180
```

Each `repos` entry uses `public`, `trusted`, `internal`, `confidential`, or `sealed` sensitivity. `trusted` is unmetered and permits free-form string values inside an otherwise strict structured response schema, but is appropriate only when repository content is approved for unrestricted return to the primary agent without confidentiality accounting. Do not select it merely to obtain string output. All other sensitivities are finite-schema-only. Each type can appear at most once. When the same repository appears in both entries, its sensitivity must match because its information budget is shared across executor types. AWF fixes the script enclave network and interpreter and the agent enclave network internally; workflows cannot override those security invariants.

The generated gateway upstream uses a fresh masked capability for each workflow run. That capability is passed only to mcpg and AWF and is excluded from the primary agent environment. The gateway allows 120 seconds for the AWF-owned HTTP upstream to become available. It enforces a 4,860-second tool timeout, covering AWF's maximum 4,800-second finite-disclosure timing bucket plus a 60-second transport allowance. Executor timeouts are capped at 4,740 seconds because AWF reserves 60 seconds in the final bucket for processing and cleanup. The gateway timeout is an enforcement bound, not an absolute AWF wall-clock guarantee under pathological host cleanup or scheduler stalls.

### Docker setup and host repository credentials

For Docker enclaves, compilation generates authenticated installation and probing of the same-release, runner-UID-scoped storage helper. See [Enterprise Configuration](/gh-aw/reference/enterprise-configuration/#component-versions-and-validation-evidence) for the default AWF release. Only helper provisioning is privileged; AWF remains rootless with network isolation and writable invocation storage mounted `noexec`. Copilot native addons load from the sealed image runtime, not writable storage.

Use `sandbox.agent.host-github-token` for host-side repository staging:

```aw wrap
sandbox:
  agent:
    runtime: docker
    host-github-token: ${{ secrets.GH_AW_GITHUB_TOKEN }}
```

The execution step rejects a missing staging credential and binds it as host `GH_TOKEN`, automatically excluded from the primary agent environment. This is separate from the enclave GitHub-tool credential and does not persist secrets through `GITHUB_ENV`. Grant only the repository read access needed for staging. Both agent and detection installers verify the release-bound checksum manifest against a trusted SHA256 pin and verify payload checksums, without querying release attestations.

### Public Docker diagnostics

Set `sandbox.agent.enclave-debug-public: true` only for static, public-only Docker enclaves using official release images. The default is `false`, explicitly serialized to disable AWF's automatic public capture. Confidential, private, mixed, dynamic, custom-image, and unsupported runtime configurations cannot opt in. AWF additionally verifies repository visibility anonymously before capture.

Public collection currently supports the reviewed AWF `v0.29.5` release; later releases require aligned collector and interpreter pins before they can opt in.

Compilation installs the version-aligned upstream diagnostic collector and a checksum-verified Node executable under protected host paths. It generates `prepare` before execution, `collect` after execution and teardown (including execution failure), and a pinned artifact upload of only the collector's validated runner-readable `upload/` directory. Collection rejection can publish bounded status without partially validated streams; execution failure, collection failure, and absent evidence remain distinct.

Diagnostic artifacts have a fixed one-day retention ceiling, unaffected by repository retention variables. Credential redaction does not redact private repository content: never enable public diagnostics for confidential targets. No collector, interpreter, trusted-root, or retention override is exposed.

## Cloud Hypervisor enclave runtime

> [!WARNING]
> `enclaves[].runtime: cloud-hypervisor` is an experimental preview. Configuration and behavior may change without deprecation. Unsupported hosts, artifacts, and configurations fail closed; execution never falls back to Docker or another runtime.

Set `runtime: cloud-hypervisor` on a static script or agent entry to select AWF's trusted host enclave microVM executor. Starting with AWF `v0.29.29`, also set `sandbox.agent.runtime: cloud-hypervisor`. Omitting `runtime`, or setting it to `docker`, retains Docker execution. Cloud Hypervisor enclaves require release-attested enclave artifacts and AWF `v0.28.47` or newer on GitHub-hosted Ubuntu x86_64 KVM runners. The same self-hosted restrictions as for [HTTP servers](#standalone-http-server) apply. The compiler provisions the primary and enclave artifacts from the same AWF release tag so their identities stay coordinated.

```aw wrap
on: workflow_dispatch
runs-on: ubuntu-24.04
engine: copilot
sandbox:
  agent:
    runtime: cloud-hypervisor
    version: v0.28.51
enclaves:
  - script:
    runtime: cloud-hypervisor
    repos:
      - repo: octo-org/private-service
        sensitivity: confidential
```

The compiler enables the AWF preview and stages its runtime artifacts without changing the primary agent's runtime, mounts, or TTY. A Cloud Hypervisor primary may be combined with static script enclaves when both explicitly select `cloud-hypervisor` and AWF is `v0.28.51` or newer; pin `sandbox.agent.version` explicitly when the compiler's default is older. This primary-plus-enclave configuration is experimental and not evidence of Linux/KVM isolation acceptance or production readiness. Static agent enclaves with a Cloud Hypervisor primary remain unsupported except for the acceptance fixture described below. All enclave entries must select Cloud Hypervisor together: mixed Docker/default and VM entries, `dynamic`, and enclave `image` overrides are unsupported. The primary agent cannot use `sbx` or `nvx`; `runner.topology: arc-dind` and Docker host path prefixes are also unsupported.

Agent enclaves additionally require `agent.model`, the API proxy with a configured provider route matching their fixed engine/profile, and no Docker-in-Docker. Only the default `agent.engine: copilot` is currently implemented; its route requires the emitted `COPILOT_GITHUB_TOKEN` or `COPILOT_PROVIDER_API_KEY` credential, not just a target hostname or pricing overlay. Static `agent.github` and `agent.tools.github` access is unavailable in this VM preview because the scoped executor bearer handoff is not yet supported. Repository disclosure limits and the existing MCP tool contract remain unchanged.

### Cloud Hypervisor agent acceptance fixture

The checked-in boolean `features.cloud-hypervisor-agent-acceptance: true` admits only `smoke-enclave-cloud-hypervisor-copilot.md`, with `on: workflow_dispatch` as its sole trigger and exactly `if: github.repository == 'github/gh-aw-firewall' && github.ref_type == 'branch'`. An ambient `GH_AW_FEATURES` flag cannot enable it. Both runtimes must explicitly select `cloud-hypervisor`; the primary uses Copilot, and the sole enclave uses explicit `agent.engine: copilot`, `agent.model: claude-sonnet-5`, no profile override, and only `github/gh-aw-firewall` with `sensitivity: public`.

This fixture requires `sandbox.agent.version: v0.28.62`, `timeout: 90`, `max-output-bytes: 256`, `max-invocations: 1`, `agent.max-task-bytes: 4096`, `agent.max-model-requests: 8`, and `agent.max-model-tokens: 2048`. The model request/token settings are advisory, not enforced inference ceilings in the pinned guest. Existing API proxy, credential routing, static repository, attested artifact, and no-GitHub-tools restrictions still apply.

The acceptance path requires branch-built AWF host code containing the corresponding acceptance gate, paired with the checked-in compatibility pin's attested `v0.28.62` guests. Published `v0.28.62` host code does not provide this acceptance capability. This compiler opt-in neither provisions a branch-built host nor bypasses verification; the acceptance workflow owns that host build. No companion setup action or runtime script changes are required. Successful compilation is not evidence of successful inference or production support.

## GitHub tool access from agent enclaves

Prefer `agent.tools.github` for new workflows:

```yaml
sandbox:
  agent:
    id: awf
  mcp:
    version: v0.4.17
enclaves:
  - agent:
      model: gpt-5
      tools:
        github:
          allowed: [list_issues, issue_read]
          allowed-repos: [octo-org/private-service]
          min-integrity: none
    repos:
      - repo: octo-org/private-service
        sensitivity: confidential
    timeout: 180
```

- `allowed` is required and currently accepts only `list_issues` and `issue_read`.
- `allowed-repos` is optional. If omitted, the enclave identity inherits the enclave's `repos` list. If set, every entry must also appear in that list.
- `min-integrity` is optional and defaults to `approved`.
- GraphQL, search, writes, and every other GitHub tool remain denied.
- The minimum supported versions are AWF `v0.28.9` (or `v0.28.14` when using `trusted`) and mcpg `v0.4.15`.

Set `tools.github: false` so the GitHub MCP server is rendered for the enclave identity only. When primary-agent GitHub access is disabled, the compiler emits `"forcePublicRepos": false` in the gateway config: the gateway's runtime public-repos override would otherwise rewrite the enclave's allow-only scope to `repos: "public"` in a public repository, silently discarding `allowed-repos` and leaving the enclave with nothing to read. Disclosure stays bounded by the enclave's sensitivity ledger, `max-output-bytes`, and `max-invocations`, and safe outputs keep their explicit `sink-visibility` enforcement.

If the primary agent also enables GitHub MCP access (`tools.github` other than `gh-proxy`), the override must stay on to protect the primary read path, and the compiler warns that the enclave cannot read the declared private repositories in a public repository.

## Dynamic agent repository policies

Agent enclaves can admit one repository per invocation at runtime without listing every repository in frontmatter. Dynamic entries use the same `awf-enclave` MCP backend, but replace static `repos` with a closed compiler-owned policy envelope:

```yaml
sandbox:
  agent:
    id: awf
    version: v0.28.14
  mcp:
    version: v0.4.17
enclaves:
  - agent:
      model: gpt-5
      max-task-bytes: 4096
      max-model-requests: 8
      max-model-tokens: 1024
    dynamic:
      allowed-owners: [octo-org]
      sensitivity: confidential
      github-policy: github-repository-read-v1
      max-repositories: 4
      quotas:
        max-invocations: 8
        max-output-bytes: 32768
        max-execution-seconds: 900
      audit-labels: [dynamic-enclave]
      expires-at: "2026-09-06T00:32:00Z"
    timeout: 120
    memory-limit: 512m
    cpu-limit: "1"
    pids-limit: 128
    tmpfs-limit: 64m
    max-output-bytes: 8192
    max-invocations: 8
```

- Dynamic mode is supported only for `agent` entries. `script` entries must use static `repos`.
- An entry must declare either non-empty static `repos` or `dynamic`, never both.
- `allowed-owners` and `allowed-repositories` use canonical lowercase ASCII selectors. Repository selectors must already match `owner/repo`; the compiler does not trim, case-fold, URL-decode, or normalize them.
- `github-policy` must be `github-repository-read-v1`, which exposes only `list_issues` and `issue_read` through per-invocation delegated identities.
- Dynamic entries require finite resource limits, total quotas, audit labels, an absolute `expires-at` timestamp, AWF `v0.28.14` or newer, and mcpg `v0.4.17` or newer (the first mcpg release that accepts the delegation controller's atomic bootstrap configuration; see `github/gh-aw-mcpg#12605`). `expires-at` is an upper bound checked into the workflow file; the compiler resolves the effective envelope expiry at workflow setup time as `min(expires-at, job-start + enclave timeout)`, so a fixed, checked-in timestamp never needs to be a short-lived compile-time value.
- The primary and enclave agents do not receive repository credentials or the delegation-control capability. The compiler starts mcpg's `github-repository-delegation-v1` controller with five settings as one atomic configuration (`MCP_GATEWAY_DELEGATION_ENVELOPE`, `MCP_GATEWAY_DELEGATION_CONTROL_KEY`, `MCP_GATEWAY_DELEGATION_STATE_PATH`, `MCP_GATEWAY_DELEGATION_GENERATION`, `MCP_GATEWAY_DELEGATION_CONTROL_LISTEN`) and hands AWF an explicit, host-private control endpoint (`AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_ENDPOINT`) and capability so AWF can request short-lived mcpg identities for admitted repositories. That endpoint is distinct from the executor-facing `AWF_ENCLAVE_MCP_GATEWAY_ENDPOINT` data plane and is excluded from the primary agent's environment.

## Deprecated `issues-read-v1` profile

Agent enclaves can still opt into the legacy profile during migration:

```yaml
enclaves:
  - agent:
      model: gpt-5
      github:
        cli: issues-read-v1
    repos:
      - repo: octo-org/private-service
        sensitivity: confidential
    timeout: 180
```

`issues-read-v1` is the only accepted `agent.github.cli` value, and it is deprecated in favor of `agent.tools.github`. Script enclaves cannot configure `github`. The first profile version accepts at most one repository whose sensitivity is neither `public` nor `trusted`; additional assigned repositories may declare `sensitivity: public` or `trusted`.

The profile permits only `list_issues` and `issue_read` through the GitHub MCP
server. GraphQL, search, writes, and every other GitHub tool are denied.

The compiler configures a shared mcpg gateway with separate primary and enclave
identities. The enclave identity can access only those tools and the union of
repositories declared for the enclave. AWF stages that identity privately and
connects the enclave directly to `/mcp/github`; the enclave has no `gh`
executable or GitHub token. Neither the primary agent nor the enclave receives
the PAT or the other identity.

Provide `GH_AW_GITHUB_MCP_SERVER_TOKEN` or `GH_AW_GITHUB_TOKEN` with read access
to the assigned repository's Issues. The fallback `GITHUB_TOKEN` can only
access repositories that token can already read (typically just the current
repository in Actions).

The minimum supported versions are AWF `v0.28.9` (or `v0.28.14` when using `trusted`) and mcpg `v0.4.15`. The
compiler does not fall back to older versions.
