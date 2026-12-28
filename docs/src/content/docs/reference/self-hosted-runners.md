---
title: Self-Hosted Runners
description: How to configure and run agentic workflows on self-hosted runners, ARC/Kubernetes, and GHES environments.
sidebar:
  order: 810
---

Use the `runs-on` frontmatter field to target a self-hosted runner instead of the default `ubuntu-latest`.

Runners must be Linux with Docker support. macOS and Windows are not supported.

> [!IMPORTANT]
> **Runner configuration is not a product availability statement.** Choose your GitHub deployment separately from your runner topology in the [deployment and runner applicability summary](/gh-aw/reference/enterprise-configuration/#deployment-and-runner-applicability). GHES, data-residency tenant, and Kubernetes ARC end-to-end combinations remain unconfirmed unless explicitly confirmed by the product owners. See also [AWF applicability and CI boundaries](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#environment-and-runner-applicability) and [AWF ARC/DinD requirements](https://github.com/github/gh-aw-firewall/blob/main/docs/arc-dind.md).

To enforce self-hosted runners for every generated job, set `require_self_hosted_runners` in `.github/workflows/aw.json` or pass `--require-self-hosted-runners` for a one-off compile:

```json title=".github/workflows/aw.json"
{
  "require_self_hosted_runners": true
}
```

The compiler checks all generated jobs, including framework and safe-output jobs. Each must use the `self-hosted` label or a runner group. The `GH_AW_REQUIRE_SELF_HOSTED_RUNNERS=true` compiler environment variable also enables this enforcement.

## Host isolation checklist

A self-hosted runner processes potentially hostile repository content even in private or internal repositories. The agent sandbox does not establish that the underlying host is clean. An ephemeral runner registration accepts one job, but re-registering on reused hardware, a reused VM disk, or persistent Kubernetes volumes can preserve an earlier job's compromise.

Before admitting untrusted work:

- Provision a clean, disposable VM or equivalent isolated environment for each job and destroy its writable state afterward. For ARC, include the DinD daemon's state and mounted volumes; replacing only the runner pod is insufficient when those persist.
- Separate trusted release, publish, and deployment jobs from untrusted execution using distinct runner groups and infrastructure. Restrict group access to the intended repositories and workflows; do not share writable disks, Docker daemons, or credentials between trust domains.
- Isolate or discard local npm/pip caches, build directories, tool caches, installed binaries, home directories, and Docker images/volumes. Audit Actions dependency-cache restores and writers separately from [cache-memory](/gh-aw/reference/cache-memory/); service-side cache restrictions do not protect persistent host caches.
- Restrict Docker socket access to trusted runner components, never make the socket world-accessible, and prevent untrusted workloads from reaching other jobs' daemons. Limit host/internal-network and cloud metadata access independently of the agent's firewall.
- Remove ambient Git, cloud, registry, SSH, and Kubernetes credentials from the host; grant only job-scoped credentials to the components that need them. Verify teardown after cancelled or failed jobs, not just successful runs.

Runner labels, runner-group selection, and `require_self_hosted_runners` route or constrain jobs; they do not prove host ephemerality or enforce this checklist. Host provisioning, access controls, and lifecycle verification remain operator responsibilities.

Self-hosted runners may require `sudo` depending on the selected engine and configuration. For the default GitHub Copilot engine, there are two distinct sudo considerations:

- **AWF (Agentic Workflow Firewall)**: Runs rootless in the default network-isolation mode. Egress is enforced via Docker network topology — an internal Docker network (`awf-net`) with no internet route and a dual-homed Squid proxy as the sole egress path. No `sudo` and no `NET_ADMIN` are required on the runner for AWF in this mode. Container-level `iptables`, Squid proxy ACLs, and capability drops provide defense in depth, all managed inside the Docker daemon's domain.

- **Copilot CLI installation**: Root and passwordless-sudo runners install the CLI to `/usr/local/bin`. Rootless installation uses the job-scoped `$RUNNER_TEMP/gh-aw/bin` directory without `sudo`.

### Unprivileged CLI installation

Set `runner.installation: rootless` for a native Linux runner without `sudo` or write access to `/usr/local/bin`:

```aw
---
on: issues
runs-on: linux64-selfhosted
runner:
  installation: rootless
---
Triage this issue.
```

This setting applies to Copilot CLI installation in the agent and detection jobs, including when `safe-outputs.threat-detection.runs-on` selects a different runner. Rootless installs use `$RUNNER_TEMP/gh-aw/bin`, a job-scoped directory that AWF mounts read-only, and publish it through `GITHUB_PATH`. The directory must be writable during setup. The detector itself ships with the setup action and needs no separate installation.

Omitting `runner.installation` preserves the existing defaults. Explicit `privileged` selects the native sudo-based installation and is rejected with `runner.topology: arc-dind`.

Installation privilege does not change AWF runtime privileges or enable split-filesystem handling. Leave `runner.topology` unset for a native runner; use `arc-dind` only for a split runner/daemon filesystem. Other engines, custom steps, and privileged runtime profiles may still require `sudo`. Recompile with `gh aw compile` after changing the setting; do not edit the generated lock file.

When `runner.installation` is omitted, native installers automatically choose rootless mode if the runner is neither root nor able to run `sudo -n true`; root and passwordless-sudo runners retain privileged installation. ARC/DinD explicitly selects rootless mode even when sudo is available.

`engine.command` skips standard Copilot installation only for the primary agent. Bundled Copilot threat detection still installs and uses the standard `copilot` executable; it does not run the primary agent's custom command. A preinstalled executable on `PATH` does not skip the installer or its privilege checks.

Rootless installation cannot repair root-owned state from previous privileged AWF runs. If preparing `~/.copilot` fails, installation stops with an ownership-repair diagnostic. Before retrying, a runner administrator must restore ownership of that directory and its contents to the runner's UID and GID and make it writable. Installers clean only their own staging directories, not shared `/tmp/awf-*-chroot-home` or `/tmp/awf-chroot-*` directories that may belong to active jobs. A runner administrator must remove confirmed stale directories before the runner is reused.

## Shared-daemon concurrency

Self-hosted jobs using the same Docker daemon are **serialized**, not run concurrently inside AWF. Setup acquires the daemon-visible `gh-aw-daemon-lease` container before modifying shared runtime state and holds it through the action's always/post cleanup. Another job waits up to ten minutes, then fails without starting AWF or stopping the lease owner's services. Startup retries retain the lease. Separate runs, reruns, and matrix copies receive distinct SHA-256 invocation identities incorporating run metadata and a random UUID.

The lease and its private image carry the `io.github.gh-aw.invocation` label. The image is imported locally from a minimal archive containing a static pause executable for the Docker daemon's architecture; the network-isolated lease container runs that executable with an `unless-stopped` restart policy so ordinary Docker prune operations do not remove an active lease. No lock image or executable is downloaded. The container also records repository, run ID, attempt, and job labels. Acquisition uses Docker's atomic container-name reservation, not a local lock file, so separate runner processes targeting the same daemon coordinate. Cleanup verifies the invocation label and removes the lease by immutable container ID.

### Compatibility resource inventory

The current AWF compatibility boundary includes these shared resources:

| Resource | Names or listeners | Coordination |
| --- | --- | --- |
| gh-aw containers | `awmg-mcpg`, `awmg-cli-proxy`, `awmg-proxy` | Startup and stop scripts require a validated lease; replacement and cleanup also verify the container's invocation label. |
| AWF containers | `awf-agent`, `awf-squid`, `awf-iptables-init`, `awf-api-proxy`, `awf-router`, `awf-doh-proxy`, `awf-cli-proxy`, `awf-enclave-mcp-server`, `awf-enclave-agent-api-proxy` | Upstream fixed names remain inside the exclusive lease. |
| Networks and addresses | `awf-net`, `awf-ext`, enclave networks; default subnet `172.30.0.0/24` and fixed sidecar addresses | Serialized with AWF's setup and teardown. Changing a subnet alone does not isolate resource names. |
| Host listeners | MCP gateway `8080` by default, delegation control at gateway port + 10, MCP scripts `3000`, DIFC/CLI proxy `18443` | The entire listener lifecycle is serialized, including custom gateway ports. The MCP Scripts host PID is tracked and must exit before lease release. |
| Sandbox listeners | Inspector `3001`, Copilot SDK `3002`; Squid `3128`, CLI proxy `11000`, provider proxies `10000`–`10005`, DNS `53` | Private to the sandbox topology, whose fixed names and addresses are serialized. |
| Volumes and storage | Runtime bind mounts, Compose-managed state, shared `/tmp/gh-aw`, caches and image tags | No new shared named data volume is introduced. Residual `awf-*`/`awmg-*` containers, networks, volumes, and resources labelled with an `awf-*` Compose project block reuse. Image pulls retain normal content-addressed Docker behavior. |

The pinned AWF release has no general resource-namespace option. gh-aw therefore cannot independently rename all upstream containers, networks, and listeners. Per-job runtime paths do **not** imply unrestricted same-host concurrency. Full parallelism requires separate hosts/VMs and Docker daemons, including isolated writable state and host listener namespaces.

All jobs sharing this boundary must use this setup/cleanup implementation and the same daemon. Do not mix it with older gh-aw actions, standalone AWF commands, or unrelated workloads using the reserved names or ports. Separate daemons sharing one host's runtime paths or host networking do not coordinate with each other. Runner administrators must provide isolation for that topology. A lease is coordination between trusted runner components, not a security boundary between trust domains.

### Failed or interrupted jobs

Normal failure cleanup stops invocation-owned host listeners before lease release. If an MCP Scripts process, AWF container, network, or volume remains, cleanup fails closed and retains the lease instead of guessing that the resource is stale. A hard interruption that prevents post cleanup also leaves the running lease in place. There is no age-based expiry or automatic lock stealing: an old job can still have live listeners or containers.

For recovery, first drain the affected runners and confirm that the recorded workflow invocation and all its processes have stopped. Inspect the lease metadata:

```bash
docker container inspect gh-aw-daemon-lease --format '{{json .Config.Labels}}'
```

A runner administrator must identify and remove only that invocation's confirmed stale resources and listeners, then remove its lease container and private image by their inspected IDs. Do not prune the daemon or remove resources by name while another invocation might be active. A lease-free daemon containing reserved AWF resources is also rejected during setup; ownership cannot be inferred merely from a stopped container or an old timestamp.

## Runner HTTP proxy settings

On runners that require an HTTP proxy for outbound access, configure `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` in the runner environment before the CLI proxy and MCP gateway start. Both containers inherit defined values, including the lowercase forms `http_proxy`, `https_proxy`, and `no_proxy`. Explicit MCP gateway environment settings take precedence over inherited values.

Repo-memory clones ignore the runner's system and global git config, so `http.proxy`, `http.sslCAInfo`, and client certificate settings there do not apply. Provide a proxy through `HTTPS_PROXY`/`https_proxy` and `NO_PROXY`, and a custom CA through `GIT_SSL_CAINFO` or `GIT_SSL_CAPATH`, in the runner environment.

The MCP gateway extends inherited proxy exclusions for its internal backend hosts so local MCP traffic remains reachable. If you explicitly override the gateway's `NO_PROXY` or `no_proxy`, include the internal hosts `host.docker.internal` and `awf-enclave-mcp` along with your organization's exclusions.

CLI proxy startup checks upstream GitHub API connectivity before reporting readiness. A passing local health check alone does not establish upstream connectivity. Proxy values are redacted from CLI proxy and MCP gateway diagnostics.

## ARC with Docker-in-Docker (DinD)

For a complete ARC DinD setup walkthrough for the gh-aw Copilot engine, see [How to run the gh-aw Copilot engine on ARC with Docker-in-Docker](/gh-aw/reference/arc-dind-copilot-agent/).

Actions Runner Controller (ARC) deployments that use a Docker-in-Docker sidecar split the runner container and the Docker daemon container across separate filesystems.

Set `runner.topology: arc-dind` in workflow frontmatter for this environment.
This topology supports both the ARC chart's default `DOCKER_HOST=unix:///var/run/docker.sock` and custom `tcp://` endpoints such as `tcp://localhost:2375`. A Unix socket alone does not select the ARC DinD topology.

With this topology, shared-volume staging and chroot configuration apply to either endpoint. The compiled workflow passes `--docker-host` to AWF only for TCP endpoints. It does not use `--docker-host-path-prefix`.

### Docker socket override for split-daemon topologies

When `DOCKER_HOST` is a TCP address (e.g., `tcp://localhost:2375`) and the Docker socket is mounted via a bind mount at a non-standard path, the MCP gateway needs explicit configuration to find the socket and determine its group ID.

Set these environment variables at the runner level (e.g., in your ARC runner pod spec or Kubernetes deployment):

- **`GH_AW_DOCKER_SOCK_PATH`** — absolute path to the bind-mounted Docker socket (e.g., `/dind-sock/docker.sock`)
- **`GH_AW_DOCKER_SOCK_GID`** — numeric group ID of the Docker socket (e.g., `999`)

**Example runner pod configuration:**

```yaml
env:
  - name: GH_AW_DOCKER_SOCK_PATH
    value: /dind-sock/docker.sock
  - name: GH_AW_DOCKER_SOCK_GID
    value: "999"
```

When both overrides are set, the MCP gateway will mount the specified socket path and add the specified group to the container without attempting automatic detection. If either variable is omitted, the gateway falls back to auto-detection from `DOCKER_HOST` and `stat`, and will fail with an actionable error if resolution fails.

## runs-on formats

**String** — single runner label:

```aw
---
on: issues
runs-on: self-hosted
---
```

**Array** — runner must have *all* listed labels (logical AND):

```aw
---
on: issues
runs-on: [self-hosted, linux, x64]
---
```

**Object** — named runner group, optionally filtered by labels:

```aw
---
on: issues
runs-on:
  group: my-runner-group
  labels: [linux, x64]
---
```

The string, array, and object forms are supported by the top-level `runs-on`, `runs-on-slim`, `safe-outputs.runs-on`, `safe-outputs.threat-detection.runs-on`, and custom `safe-outputs.jobs.<job>.runs-on` fields.

## Sharing configuration via imports

`runs-on` must be set in each workflow — it is not merged from imports. Other settings like `network` and `tools` can be shared:

```aw title=".github/workflows/shared/runner-config.md"
---
network:
  allowed:
    - defaults
    - private-registry.example.com
tools:
  bash: {}
---
```

```aw
---
on: issues
imports:
  - shared/runner-config.md
runs-on: [self-hosted, linux, x64]
---

Triage this issue.
```

## Configuring the detection job runner

When [threat detection](/gh-aw/reference/threat-detection/) is enabled, the detection job runs on GitHub-hosted `ubuntu-latest` by default, independently of the agent job's runner. For self-hosted-only setups, set `safe-outputs.threat-detection.runs-on` to a self-hosted runner:

```aw
---
on: issues
runs-on: [self-hosted, linux, x64]
safe-outputs:
  create-issue: {}
  threat-detection:
    runs-on: [self-hosted, linux, x64]
---
```

The detection job runs on a separate runner from the agent job. Ensure the selected runner has the network access needed for AI detection.

## Configuring the framework job runner

Framework jobs — activation, pre-activation, safe-outputs, unlock, APM, update_cache_memory, and push_repo_memory — generally default to GitHub-hosted `ubuntu-slim`. The `safe-outputs` job defaults to GitHub-hosted `ubuntu-latest` when it creates or pushes pull requests, because it checks out and publishes repository code; staged handlers do not trigger this switch. An explicit job timeout over 15 minutes can also select `ubuntu-latest` when the framework runner is not overridden.

Setting only `runs-on:` does not select the runner for these jobs. To keep them on a self-hosted pool, set `runs-on-slim:` for framework jobs or `safe-outputs.runs-on:` specifically for safe-output jobs:

```aw
---
on: issues
runs-on: [self-hosted, linux, x64]
runs-on-slim: [self-hosted, linux, x64]
safe-outputs:
  runs-on: [self-hosted, linux, x64]
  create-issue: {}
---
```

> [!NOTE]
> `runs-on` controls only the main agent job. `runs-on-slim` controls the framework jobs listed above, but not every generated job. `safe-outputs.runs-on` takes precedence for safe-output jobs.
> `runs-on-slim` accepts the same string, array, or runner-group object forms as `runs-on`.
>
> The detection job defaults to `ubuntu-latest` and uses `safe-outputs.threat-detection.runs-on`; the main evals job defaults to `ubuntu-latest` and uses `evals.runs-on`. Neither inherits `runs-on-slim`. The custom graders job and drive-memory update job always use `ubuntu-latest` and have no runner override. Drive memory also requires the agent job to use `ubuntu-latest` during the private preview. A self-hosted-only policy cannot be used with these fixed-runner jobs.

Enable `require_self_hosted_runners` to fail compilation if any generated job, including `safe-outputs`, defaults to a GitHub-hosted runner such as `ubuntu-latest`. The check accepts the `self-hosted` label or a runner group; ensure any selected group contains the intended self-hosted runners.

## Configuring the maintenance workflow runner

The generated `agentics-maintenance.yml` workflow defaults to `ubuntu-slim` for all its jobs. To use a self-hosted runner for maintenance jobs, set `runs_on` in `.github/workflows/aw.json`:

**Single label:**

```json
{
  "maintenance": {
    "runs_on": "self-hosted"
  }
}
```

**Multiple labels** (runner must match all):

```json
{
  "maintenance": {
    "runs_on": ["self-hosted", "linux", "x64"]
  }
}
```

This setting applies to every job in `agentics-maintenance.yml` (close-expired-entities, cleanup-cache-memory, run_operation, apply_safe_outputs, create_labels, validate_workflows, and activity_report) and to the `dispatch` job of every generated `wq-<pool>.yml` work queue dispatcher unless `work_queue.runs_on` is set; set `work_queue.runs_on` to choose the dispatcher runner separately or while maintenance is disabled. Re-run `gh aw compile` after changing `aw.json` to regenerate the workflow.

> [!NOTE]
> `aw.json` is separate from individual workflow frontmatter. It provides repository-level settings for generated infrastructure workflows.

## Action and container substitutions (`aw.json`)

Enterprises running in private clouds or air-gapped environments can redirect action and container image references to internal mirrors using `action_pins` and `container_pins` in `.github/workflows/aw.json`. These substitutions are applied at compile time and baked into the generated `.lock.yml` files, so workflows never reference unreachable public registries at runtime.

### Action substitutions (`action_pins`)

`action_pins` maps `owner/repo@ref` source references to replacement `owner/repo@ref` values before pin resolution. The rest of the resolution pipeline (cache → GitHub API → embedded pins) operates on the mapped target.

```json title=".github/workflows/aw.json"
{
  "action_pins": {
    "actions/checkout@v4": "acme-corp/checkout-mirror@v4",
    "actions/setup-node@v4": "acme-corp/setup-node-mirror@v4"
  }
}
```

Keys and values must use the `owner/repo@ref` format. Each source version must be mapped individually. A console message is emitted once per applied mapping during compilation.

### Version-independent action mirrors (`action_pin_prefixes`)

Use `action_pin_prefixes` to mirror an entire family of actions without updating the configuration when action versions change:

```json title=".github/workflows/aw.json"
{
  "action_pin_prefixes": {
    "actions/": "acme-corp/actions-"
  }
}
```

For example, `actions/checkout@<sha> # v4` becomes `acme-corp/actions-checkout@<sha> # v4`. The original repository is pinned first; the mirror must contain the same commits, and no network lookup of the mirror is needed. The longest matching prefix wins, and an exact `action_pins` entry takes precedence. A console message is emitted once per redirected repository.

### Container image substitutions (`container_pins`)

`container_pins` maps source container image references to replacement image targets. The mapping is applied before digest-pin resolution, so a privately mirrored image can be used in place of the public source. Each value is an object with separate `image` and `digest` fields for independent validation:

```json title=".github/workflows/aw.json"
{
  "container_pins": {
    "ghcr.io/github/gh-aw-firewall:0.27.22": {
      "image": "registry.acme.com/gh-aw-firewall:0.27.22",
      "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    },
    "node:lts-alpine": {
      "image": "registry.acme.com/node:lts-alpine",
      "digest": "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
    }
  }
}
```

Keys are source image references as they appear in compiled workflows. `image` must be a valid image reference without a digest, and `digest` must be a full `sha256:<64 lowercase hex characters>` digest.

### AWF infrastructure image overrides (`sandbox.agent.images`)

Use `container_pins` for general container substitutions, and use `sandbox.agent.images` when replacing AWF infrastructure roles themselves. This is the supported path for self-hosted and air-gapped setups that must mirror and approve AWF sidecar images with explicit digests.

```aw wrap
sandbox:
  agent:
    version: v0.28.8
    images:
      squid: registry.example.com/approved/squid:v0.28.8@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
      agent: registry.example.com/approved/agent:v0.28.8@sha256:1123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
      api-proxy: registry.example.com/approved/api-proxy:v0.28.8@sha256:2123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
```

> [!NOTE]
> The digest values in this example are placeholders. Replace them with the exact digests from your approved registry images.

When this manifest is set, AWF uses these references as authoritative runtime role images. Keep values literal and digest-pinned; expressions are rejected at compile time. For role requirements and constraints (for example `cli-proxy` with `tools.github.mode: gh-proxy`, or `build-tools` with `runner.topology: arc-dind`), see [Sandbox custom infrastructure images](/gh-aw/reference/sandbox/#custom-infrastructure-images-sandboxagentimages).

### Combined example

```json title=".github/workflows/aw.json"
{
  "action_pins": {
    "actions/checkout@v4": "acme-corp/checkout-mirror@v4"
  },
  "container_pins": {
    "ghcr.io/github/gh-aw-firewall:0.27.22": {
      "image": "registry.acme.com/gh-aw-firewall:0.27.22",
      "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    }
  }
}
```

Re-run `gh aw compile` after modifying `aw.json` to regenerate all affected lock files.

> [!NOTE]
> `action_pins`, `action_pin_prefixes`, and `container_pins` are repository-level settings in `aw.json`, not individual workflow frontmatter.

## Learn More

- [Frontmatter](/gh-aw/reference/frontmatter/#run-configuration-run-name-runs-on-runs-on-slim-timeout-minutes) — `runs-on` and `runs-on-slim` syntax reference
- [Threat Detection](/gh-aw/reference/threat-detection/) — detection job configuration
- [Network Access](/gh-aw/reference/network/) — configuring outbound network permissions
- [Sandbox](/gh-aw/reference/sandbox/) — container and Docker requirements
- [Ephemerals](/gh-aw/reference/ephemerals/#maintenance-configuration) — full `aw.json` maintenance configuration reference
- [Enterprise Configuration](/gh-aw/reference/enterprise-configuration/) — custom API endpoints for GHEC/GHES

## GitHub Official Documentation

These links point to the official GitHub documentation for self-hosted runners and related infrastructure:

### Self-hosted runners

- [About self-hosted runners](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/about-self-hosted-runners) — overview, system requirements, and supported architectures
- [Adding self-hosted runners](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/adding-self-hosted-runners) — step-by-step setup for repository, organization, or enterprise
- [Using self-hosted runners in a workflow](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/using-self-hosted-runners-in-a-workflow) — how to target self-hosted runners with `runs-on`
- [Configuring the self-hosted runner application as a service](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/configuring-the-self-hosted-runner-application-as-a-service) — running the runner as a background service
- [Monitoring and troubleshooting self-hosted runners](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/monitoring-and-troubleshooting-self-hosted-runners) — runner logs, diagnostics, and connectivity checks

### Labels and runner groups

- [Using labels with self-hosted runners](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/using-labels-with-self-hosted-runners) — default and custom labels for routing jobs
- [Managing access to self-hosted runners using groups](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners/managing-access-to-self-hosted-runners-using-groups) — runner groups for organization and enterprise

### Actions Runner Controller (ARC)

- [About Actions Runner Controller](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/about-actions-runner-controller) — overview of the Kubernetes-based autoscaling solution
- [Quickstart for Actions Runner Controller](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/quickstart-for-actions-runner-controller) — getting started with ARC on Kubernetes
- [Deploying runner scale sets with Actions Runner Controller](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/deploying-runner-scale-sets-with-actions-runner-controller) — Helm-based deployment of runner scale sets
- [Authenticating to the GitHub API for Actions Runner Controller](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/authenticating-to-the-github-api) — PAT and GitHub App authentication for ARC

### Security

- [Security hardening for GitHub Actions](https://docs.github.com/en/actions/security-guides/security-hardening-for-github-actions) — best practices for secrets, permissions, and self-hosted runner security
- [About security hardening with OpenID Connect](https://docs.github.com/en/actions/deployment/security-hardening-your-deployments/about-security-hardening-with-openid-connect) — using OIDC tokens instead of long-lived credentials

## Runner environment requirements

Self-hosted runners must meet these requirements for agentic workflows to run reliably.

### Docker

A working Docker daemon is required. The MCP gateway and sandbox run as containers.

AWF documents Docker Engine `20.10+` and Docker Compose `v2.0+` as installation baselines, not certified deployment versions. Verify `docker info` and `docker compose version` on the actual runner. See [component prerequisites and evidence](/gh-aw/reference/enterprise-configuration/#component-versions-and-validation-evidence).

- **Unix socket**: Docker must be accessible via a Unix socket (typically `/var/run/docker.sock`). If `DOCKER_HOST` is unset, the gateway mounts `/var/run/docker.sock`. If `DOCKER_HOST` is `unix://...` or a bare absolute path, the gateway mounts that socket path. Other schemes (for example `tcp://...`) are ignored for mounts and default back to `/var/run/docker.sock`.
- **Docker group**: Grant the runner user access through the socket's owning group (typically `docker`). Do not make the socket world-accessible; Docker daemon access is a privileged host capability.
- **ARC/Kubernetes**: Docker-in-Docker (DinD) is **required** for this ARC execution path. Set `containerMode.type="dind"` in your ARC Helm configuration. The `containerMode.type="kubernetes"` mode without a Docker daemon does not satisfy this setup. The dind sidecar must share the Docker socket via an `emptyDir` volume, and the gateway retries the socket check for up to 10 seconds to handle startup race conditions. See [How to run the gh-aw Copilot engine on ARC with Docker-in-Docker](/gh-aw/reference/arc-dind-copilot-agent/) for the complete setup guide, and [ARC (Actions Runner Controller)](#arc-actions-runner-controller) below for pod security details.
- **Split-daemon override**: On ARC or other split-daemon topologies where the socket path or group ID cannot be auto-detected, set `GH_AW_DOCKER_SOCK_PATH` and `GH_AW_DOCKER_SOCK_GID` environment variables at the runner level. See [Docker socket override for split-daemon topologies](#docker-socket-override-for-split-daemon-topologies) for details.

### Node.js

Node.js is required for gh-aw framework scripts (`start_safe_outputs_server.sh`, `start_mcp_scripts_server.sh`, and related scripts) that invoke `node` directly.

**Standard GitHub-hosted runners** (`ubuntu-latest`, `ubuntu-22.04`, `ubuntu-24.04`, etc.) have Node.js pre-installed — no additional configuration is required.

**Self-hosted and GPU runners** may not have Node.js on `PATH`. To prevent cryptic mid-run failures, the compiler automatically emits an [`actions/setup-node`](https://github.com/actions/setup-node) step (Node.js 24) at the start of the agent job whenever a non-standard runner is detected. This step runs before any agent or framework scripts and fails fast with a clear error if Node.js cannot be installed.

To pin a specific Node.js version, use `runtimes:` in your workflow frontmatter:

```aw
---
on: issues
runs-on: self-hosted
runtimes:
  node:
    version: '22'
---
```

> [!NOTE]
> The automatic Node.js setup is emitted only for non-standard runners. If your self-hosted runner already has Node.js installed and on `PATH`, the `actions/setup-node` step still runs but is a no-op when the requested version is already present.

### Filesystem

- **Use `RUNNER_TEMP` for transient state.** Put sandbox state, tool downloads, and intermediate outputs in `$RUNNER_TEMP`. The runner attempts cleanup between jobs, but files it cannot delete can persist. On shared runners, avoid writing arbitrary workflow data to `/tmp`.
- **No root assumption.** Tool installs, file operations, and sandbox setup should run as the unprivileged runner user. The Copilot CLI install script escalates via `sudo` for specific operations; see the sudo requirements above.
- **No global installs.** Do not install packages to `/usr/local/`, `/opt/hostedtoolcache/`, or other system-wide paths. These may be read-only, shared across runners, or bind-mounted read-only inside the sandbox. Use job-scoped writable locations instead.
- **No hardcoded `HOME` paths.** The runner's home directory may not be `/home/runner`. Use `$HOME` or `$RUNNER_TEMP` instead of hardcoded paths.

### Post-job cleanup

For reused self-hosted runners, post-job cleanup reduces residual state but is not recovery from a compromised host:

- Check that `$RUNNER_TEMP` cleanup succeeded; permissions or interrupted teardown can leave files behind.
- Sandbox teardown stops and removes its Docker containers; this does not establish that the daemon's other containers, images, volumes, or build caches are clean.
- Explicitly manage files outside `$RUNNER_TEMP`, including `$GITHUB_WORKSPACE` and `$HOME`. Workspace cleanup is not a whole-host reset. Use the [host isolation checklist](#host-isolation-checklist) before switching trust domains.

### Network

Self-hosted runners need outbound HTTPS access to:

- `api.githubcopilot.com` (or your enterprise Copilot endpoint)
- `github.com` (or your GHES instance)
- `ghcr.io` and `pkg-containers.githubusercontent.com` (to pull the MCP gateway and AWF container images)
- Any domains listed in your workflow's `network.allowed` configuration

For GitHub Enterprise Cloud with data residency, a tenant such as `yourorg.ghe.com` also needs runner-side access to:

- `yourorg.ghe.com` for Git and GitHub services
- `api.yourorg.ghe.com` for the CLI proxy upstream
- `copilot-api.yourorg.ghe.com` for the Copilot API and AWF api-proxy

These runner egress requirements are separate from the agent-firewall allow-list. See [Debugging GHE Cloud with Data Residency](/gh-aw/troubleshooting/debug-ghe/#required-domains-reference) for the sandbox domains and configuration.

## GHES (GitHub Enterprise Server)

gh-aw implements GHES compatibility paths; these are not an owner-confirmed end-to-end GHES support commitment. See the [applicability summary](/gh-aw/reference/enterprise-configuration/#deployment-and-runner-applicability) and [AWF enterprise routing scope](https://github.com/github/gh-aw-firewall/blob/main/docs/enterprise-configuration.md).

### GHES compatibility mode

GHES instances without the `@actions/artifact` v2.0.0+ backend cannot use `upload-artifact@v4+` and `download-artifact@v4+`. Default compiled artifact actions fail there with `GHESNotSupportedError`.

Enable GHES compatibility mode in `.github/workflows/aw.json` to compile with GHES mode explicitly enabled:

```json
{
  "ghes": true
}
```

Or compile with `--ghes` for one-off workflow generation:

```bash
gh aw compile --ghes my-workflow.md
```

Compatibility mode emits `upload-artifact@v3.2.2` and `download-artifact@v3.1.0`, which use the artifact backend supported by GHES. Default GitHub.com compilation continues to use the latest artifact actions.

Compatibility mode also omits compiler-generated `cache-mode` fields. The historical GHES 3.21.x-and-earlier guidance concerns artifact-backend compatibility only; Actions Runner `2.327.1+` is the pinned actions' Node.js 24 requirement. Neither is a stack certification or a tested GHES release matrix. See [GHES compatibility mode and its cache security caveat](/gh-aw/reference/enterprise-configuration/#ghes-compatibility-mode).

### API endpoint

For Copilot compatibility investigations, configure the inference endpoint confirmed for your deployment, independently of the GHES repository/API host. The example below is an enterprise endpoint routing example, not proof that Copilot is available on the server. See [Copilot prerequisites](/gh-aw/troubleshooting/common-issues/#copilot-engine-prerequisites-on-ghes).

```aw
---
engine:
  id: copilot
  api-target: api.enterprise.githubcopilot.com
network:
  allowed:
    - defaults
    - github.company.com
    - api.enterprise.githubcopilot.com
---
```

## ARC (Actions Runner Controller)

The gh-aw Copilot engine's ARC path **requires** Docker-in-Docker (DinD). It runs Copilot CLI in an Actions job, not the separate GitHub Copilot coding-agent service. Set `containerMode.type="dind"` in your ARC Helm configuration; Kubernetes mode without a Docker daemon does not satisfy this path.

Set `runner.topology: arc-dind` in workflow frontmatter to enable ARC DinD split-filesystem handling. See the [ARC with Docker-in-Docker (DinD)](#arc-with-docker-in-docker-dind) section above and the [ARC DinD setup guide](/gh-aw/reference/arc-dind-copilot-agent/) for a complete walkthrough.

### Docker-in-Docker (dind) sidecar

The MCP gateway:

1. Resolves the Docker socket path from `DOCKER_HOST` (supports `unix://` paths and bare absolute paths)
2. Auto-detects the socket's group ID for correct permissions
3. Retries the socket check for up to 10 seconds to handle the race condition where the gateway starts before `dockerd`

### Pod security

The dind sidecar requires `privileged: true` so `dockerd` can run. The runner container does **not** need `privileged: true` or `NET_ADMIN`.

In network-isolation mode (the default for `topology: arc-dind`), AWF enforces egress via Docker network topology — an internal Docker network with no internet route and a dual-homed Squid proxy. All network enforcement happens inside the Docker daemon's domain (the dind sidecar). The runner container only issues Docker API commands via the socket; it never manipulates host `iptables` or network namespaces.

> [!NOTE]
> ARC DinD selects rootless installation by default. If you install Copilot CLI manually in a setup step on a runner that enforces `allowPrivilegeEscalation: false` or `no-new-privileges`, pass `--rootless` so it installs to `$RUNNER_TEMP/gh-aw/bin` without `sudo`. See [Pod security and rootless install](/gh-aw/reference/arc-dind-copilot-agent/#pod-security-and-rootless-install) in the ARC DinD guide.
