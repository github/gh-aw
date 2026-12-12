---
title: Repository and HTTP server enclaves
description: Configure AWF script, agent, or job-scoped HTTP server enclaves through the trusted MCP gateway.
---

Use the top-level `enclaves` array for either a standalone HTTP server or approved repository executors. The primary agent accesses them only through the `awf-enclave` MCP route. Omit the array to disable enclaves.

Enclaves require AWF network isolation, which every supported `sandbox.agent.runtime` profile provides, so the compiler launches mcpg in bridge mode and AWF can attach it to the isolated topology.

## Job-scoped HTTP server

Use one `server` entry to test a service through `enclave_http_request`, the only enclave tool exposed in this mode. AWF `v0.29.27` or newer is required. Replace the example digest with the SHA-256 digest of a registry-qualified OCI image whose default command starts the service.

```aw wrap
enclaves:
  - server:
      image: ghcr.io/example/content-api@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
      port: 3000
      healthcheck: /healthz
      runtime: docker
      writable_paths: [/app/state]
      receipts: true
      limits:
        max_requests: 100
        requests_per_second: 5
    timeout: 600
```

Only `timeout` can appear alongside `server`. Do not add `repos`, `dynamic`, `script`, `agent`, or another entry. Put `image`, `port`, `healthcheck` (all required), and any runtime or limit overrides **inside** `server`.

Keep the primary agent on the default `sandbox.agent.runtime: docker`. You can use `network.allowed: [defaults]` without adding a host port, service URL, or GitHub staging token.

The default `server.runtime` is `cloud-hypervisor`. It requires KVM and the Kata Cloud Hypervisor shim (`io.containerd.kata-clh.v2`). AWF never falls back automatically. The example explicitly selects `docker` for shared-kernel testing. Both modes require a local Linux Docker daemon and static BusyBox at `/usr/bin/busybox` on the daemon host.

AWF starts a read-only container with no external network, published ports, workspace, repository, Docker socket, or runner credentials. Images declaring `VOLUME` are rejected. State persists across requests in memory, a private `/tmp`, or up to eight distinct absolute non-system `writable_paths`. Each additional path gets a private, ephemeral `noexec` tmpfs. AWF removes the instance at expiry or job cleanup.

The service must return 2xx to a GET at `healthcheck` within `readiness_timeout` (default 30 seconds, maximum 300). The lifetime (`timeout`, default 600 seconds, maximum 4,740) includes startup and caps readiness. Probes do not count against quotas.

| `server.limits` field | Default | Maximum |
| --- | --- | --- |
| `max_requests` | 500 | 10,000 |
| `requests_per_second` | 10 | 100 |
| `request_timeout_ms` | 10,000 | 60,000 |
| `max_request_bytes` | 65,536 | 131,072 |
| `max_response_bytes` | 65,536 | 262,144 |
| `pids_limit` | 128 | 4,096 |

The other resource limits are `memory_limit` (default `512m`), `cpu_limit` (default `"1"`), and `tmpfs_limit` (default `64m` per mount).

For example, call `enclave_http_request` with:

```json
{"method":"POST","path":"/items","headers":{"Content-Type":"application/json"},"body":"{\"name\":\"sample\"}","timeoutMs":2000}
```

Only the origin-relative `path` is required. Requests default to GET and stay pinned to the configured guest loopback port. `timeoutMs` can shorten the deadline. Redirects default to `manual`; `follow` permits up to five same-origin redirects, each counting against quotas and sharing the deadline. Retry `rate_limited` calls later; `quota_exhausted` lasts for the run.

Treat response `status`, `headers`, and `body` as untrusted test data. Non-UTF-8 bodies use `bodyEncoding: "base64"`; oversized responses fail rather than being truncated. With `receipts: true` (off by default), completed calls return a receipt with image, method, status, and SHA-256 hashes of the normalized request and final response. AWF logs receipts without headers or bodies.

## Repository executors

The compiler registers `enclave_run_script` or `enclave_run_agent` according to the entries present. These tools provide finite-disclosure access to approved repositories.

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

Set `runtime: cloud-hypervisor` on a static script or agent entry to select AWF's trusted host enclave microVM executor. Omitting `runtime`, or setting it to `docker`, retains Docker execution. Cloud Hypervisor enclaves require AWF `v0.28.47` or newer, GitHub-hosted Ubuntu x86_64 KVM runners, and release-attested enclave artifacts. The compiler provisions the primary and enclave artifacts from the same AWF release tag so their identities stay coordinated.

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
- A repository executor must declare either non-empty static `repos` or `dynamic`, never both.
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
