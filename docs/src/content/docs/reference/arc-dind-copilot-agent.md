---
title: How to run the gh-aw Copilot engine on ARC with Docker-in-Docker
description: Configure the gh-aw Copilot CLI engine's ARC/DinD execution path, including prerequisites, shared filesystems, and applicability boundaries.
sidebar:
  order: 440
---

Use this guide to configure the gh-aw Copilot engine on an [Actions Runner Controller (ARC)](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/about-actions-runner-controller) runner scale set with Docker-in-Docker (DinD). This engine runs Copilot CLI inside an Actions job; it is not the separate GitHub Copilot coding-agent service.

> [!IMPORTANT]
> This walkthrough describes the gh-aw Copilot CLI execution path; it does not certify ARC or GHES availability. See the [deployment and runner applicability summary](/gh-aw/reference/enterprise-configuration/#deployment-and-runner-applicability). For firewall-specific requirements, see [AWF applicability](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#environment-and-runner-applicability) and [AWF ARC/DinD configuration](https://github.com/github/gh-aw-firewall/blob/main/docs/arc-dind.md).

For the full self-hosted runner reference (including `runs-on` formats, framework job runners, Docker socket overrides, and GHES), see [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/).

> [!NOTE]
> **Not using ARC?** If you run a custom Kubernetes operator with a DinD sidecar pattern (not ARC), the same principles apply: your pod needs a privileged DinD sidecar, a shared work volume, and `DOCKER_HOST` set to a `tcp://` endpoint. Set `runner.topology: arc-dind` in workflow frontmatter — the topology applies to any DinD sidecar setup, not just ARC specifically. If your Docker socket is at a non-standard path, see [Docker socket override](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies).

## Prerequisites

Before starting, confirm you have a Kubernetes cluster, `helm` and `kubectl` installed, and credentials for runner registration (a GitHub PAT or GitHub App credentials).

The runner needs working Docker and Compose access, Node.js for framework scripts, and separate Copilot inference credentials/licensing/policy authorization. See [component prerequisites](/gh-aw/reference/enterprise-configuration/#component-versions-and-validation-evidence). The example chart commands do not pin or certify a chart version; validate and pin the chart, runner image, and pod configuration for your cluster.

> [!IMPORTANT]
> DinD (`containerMode.type="dind"`) is required for this gh-aw ARC execution path. Kubernetes mode (`containerMode.type="kubernetes"`) without a Docker daemon does not satisfy this setup.

## 1. Install the ARC controller

```bash
helm install arc \
  --namespace "arc-system" --create-namespace \
  oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set-controller
```

## 2. Create the runner namespace and auth secret

Create the namespace and a Kubernetes secret with your runner registration credentials. You can use either a GitHub PAT or GitHub App credentials:

```bash
kubectl create ns arc-runners

# Option A: Personal access token
kubectl create secret generic arc-runner-secret \
  --namespace=arc-runners \
  --from-literal=github_token=<YOUR_PAT>

# Option B: GitHub App (recommended for production)
kubectl create secret generic arc-runner-secret \
  --namespace=arc-runners \
  --from-literal=github_app_id=<APP_ID> \
  --from-literal=github_app_installation_id=<INSTALL_ID> \
  --from-literal=github_app_private_key=<PRIVATE_KEY>
```

See [Authenticating to the GitHub API](https://docs.github.com/en/actions/hosting-your-own-runners/managing-self-hosted-runners-with-actions-runner-controller/authenticating-to-the-github-api) for details on each option.

## 3. Install a runner scale set in DinD mode

```bash
helm install "arc-runner-set" \
  --namespace "arc-runners" --create-namespace \
  --set githubConfigUrl="https://github.com/<OWNER>/<REPO>" \
  --set githubConfigSecret="arc-runner-secret" \
  --set containerMode.type="dind" \
  --set-json 'template.spec.containers=[{
    "name": "runner",
    "image": "ghcr.io/actions/actions-runner:latest",
    "command": ["/home/runner/run.sh"]
  }]' \
  oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set
```

When `containerMode.type="dind"` is enabled, ARC configures the DinD sidecar in privileged mode by default so the Docker daemon can run. The runner container does not require `privileged: true` or `NET_ADMIN`. If you use a custom pod template, ensure you do not remove the privileged setting on the DinD sidecar.

## 4. Verify the runner is online

Open `https://github.com/<OWNER>/<REPO>/settings/actions/runners` (or the organization-level runners page) and confirm the `arc-runner-set` runner is online.

## 5. Target the runner set from a workflow

Set your workflow frontmatter to use the runner scale set label and ARC DinD topology:

```aw
---
on: issues
runs-on: arc-runner-set
runner:
  topology: arc-dind
---
```

`runner.topology: arc-dind` is required so compiled workflows enable ARC DinD split-filesystem handling (a shared runner/daemon workspace root, Docker-daemon-visible mount paths, and ARC-specific sandbox setup). Configure the `.md` workflow frontmatter; gh-aw generates the AWF configuration and sandbox invocation. Do not write or edit AWF configuration for this setup. The compiler handles staging and default network isolation, but the operator must provide shared volumes, Docker socket access for the MCP gateway, and deployment-specific connectivity and policy configuration.

> [!TIP]
> `runner.topology: arc-dind` enables sysroot staging and tool-cache redirection in the compiled workflow. The default Docker sandbox uses network isolation; the compiled workflow also detects a `tcp://` value in `DOCKER_HOST` at runtime to configure split-daemon connectivity and chroot identity.

After editing the frontmatter, recompile the lock file:

```bash
gh aw compile
```

Commit both the `.md` workflow file and the generated `.lock.yml` file.

## 6. How it works

With `runner.topology: arc-dind`, the compiled workflow configures split-filesystem handling. ARC DinD normally sets `DOCKER_HOST` to a `tcp://` endpoint, which the workflow detects at runtime for split-daemon connectivity and identity:

- **Sysroot staging** — AWF stages the release-tagged `build-tools` image's system binaries and libraries into a Docker named volume for the agent chroot. It does not make the runner's private `/usr`, `/lib`, `/bin`, or `/sbin` visible to the daemon. Runner-installed tools still need daemon-visible shared paths.
- **Workspace mount** — the checked-out repository at `GITHUB_WORKSPACE` is explicitly mounted into the agent container. Both runner and daemon can see it because ARC DinD shares the `/home/runner/_work/` volume.
- **Chroot identity** — the generated configuration provides the runner's UID/GID and a job-scoped home for the agent inside the chroot.
- **Artifact consolidation** — agent output files are consolidated under `${{ runner.temp }}/gh-aw/` before upload so downstream jobs (detection, safe-outputs) can find them.
- **Network isolation** — the default Docker sandbox enforces egress via Docker network topology: an internal Docker network (`awf-net`) with no internet route and a dual-homed Squid proxy as the sole egress path. The runner container issues Docker API commands to the DinD sidecar daemon; the daemon creates the networks and manages all traffic enforcement. No host `iptables` rules are applied from the runner container.

## Network requirements

ARC DinD runners need outbound HTTPS (port 443) access from the runner pod. If your cluster uses Kubernetes NetworkPolicies or a service mesh, ensure the runner pod can reach:

| Destination | Purpose |
| --- | --- |
| `github.com` (or your GHES instance) | Git clone, API calls, Actions runtime |
| `api.github.com` | Copilot CLI release-age metadata when required by the installer |
| `api.githubcopilot.com` (or your enterprise Copilot endpoint) | Copilot engine communication |
| `ghcr.io` and `pkg-containers.githubusercontent.com` | Pull MCP gateway and AWF container images |
| Domains in your workflow's `network.allowed` list | Agent egress (npm registries, PyPI, etc.) |

### Intra-pod communication

The runner container communicates with the DinD sidecar over `DOCKER_HOST` (typically `tcp://localhost:2375`). This is intra-pod traffic over the loopback interface — no NetworkPolicy is needed for it.

AWF creates Docker networks inside the DinD daemon for sandbox isolation. All agent egress is routed through a Squid proxy container on the `awf-net` Docker network. This is internal to the DinD daemon and invisible to Kubernetes networking.

### What is NOT required

- **`NET_ADMIN` capability** — AWF uses Docker network topology for egress enforcement, not host `iptables`.
- **`iptables` binary** — not used in network-isolation mode. Log lines mentioning `iptables` are a legacy artifact from the privileged `docker-sudo-iptables` runtime profile and can be ignored.
- **Host network mode** — the runner pod uses standard pod networking. Do not set `hostNetwork: true`.
- **Privileged runner container** — only the DinD sidecar needs `privileged: true`. The runner container runs unprivileged.

> [!NOTE]
> If you see `iptables`-related output in workflow logs, it does not mean `iptables` is required. In network-isolation mode (the default for `topology: arc-dind`), AWF logs this as informational context but does not execute any `iptables` commands from the runner container.

## 7. Required versions

These are historical component-specific fix floors, not an end-to-end support matrix. Use a reviewed compiler release and its matching AWF pin, then recompile; meeting these floors does not certify an arbitrary newer release, GHES version, or ARC chart:

| Component | Minimum version | Why |
| --- | --- | --- |
| `gh-aw` | `v0.82.8` | Historical floor for this walkthrough, including the MCP gateway Docker socket access fix. |
| AWF (`agentic-workflow-firewall`) | `v0.27.22` | Includes DinD squid log permission fixes. |

The compiler's narrower ARC startup gate is AWF `v0.27.20+` for sysroot/chroot mount fixes; the walkthrough's `v0.27.22` floor includes subsequent log-permission fixes. See [version constants](https://github.com/github/gh-aw/blob/main/pkg/constants/version_constants.go) and [ARC validation](https://github.com/github/gh-aw/blob/main/pkg/workflow/runner_topology_validation.go).

If you're on a `gh-aw` release earlier than `v0.82.8`, upgrade and recompile before using this guide:

```bash
gh aw upgrade
gh aw compile
```

## Required and optional configuration

| Item | Required? | Notes |
| --- | --- | --- |
| DinD container mode | **Yes** | This gh-aw ARC path needs a Docker daemon in the runner pod. |
| `NET_ADMIN` capability | **No** | Not required. AWF enforces egress via Docker network topology (network isolation mode), not host `iptables`. The DinD sidecar daemon manages all network enforcement internally. |
| `ghcr.io/actions/actions-runner:latest` | Recommended | Use the official runner image, or a compatible custom image with equivalent runner requirements. |
| Runner user | **Yes** | Non-root runner users are supported. ARC/DinD installs the Copilot CLI in rootless mode by default, so `sudo` is not required. For clusters that enforce `allowPrivilegeEscalation: false`, see [Pod security and rootless install](#pod-security-and-rootless-install) below. |
| DinD sidecar privilege | **Yes** | ARC DinD mode configures a privileged sidecar for Docker daemon operation. |
| Shared work volume (`/home/runner/_work`) | **Yes** | Runner and Docker daemon share this volume in ARC DinD mode, so workspace mounts work without host path translation. |
| Specific Kubernetes distribution | Not established | No distribution/chart validation matrix is declared; validate cluster networking, volumes, and privilege policies. |
| Specific namespace names | **No** | `arc-system` and `arc-runners` are conventions only. |

## Tool cache redirection

If your runner image uses the default `RUNNER_TOOL_CACHE` location (`/opt/hostedtoolcache`), tools installed by `setup-*` actions (for example `setup-node`, `setup-python`) will be invisible to the DinD daemon because `/opt` is not on a shared volume.

For `runner.topology: arc-dind`, the compiled workflow adds a **Redirect tool cache and install paths for ARC/DinD** step before runtime setup. It sets `RUNNER_TOOL_CACHE` to `${RUNNER_TEMP}/gh-aw/tool-cache` for subsequent steps, overriding any value set in the pod template. It also sets `DOTNET_INSTALL_DIR` and `GOPATH` under that cache. The redirect does not emit a tool-cache warning.

Ensure `RUNNER_TEMP` is on a shared volume that the runner and daemon see at the same absolute path. It is typically `/home/runner/_work/_temp`; a private runner `/tmp` path is not sufficient.

## Finding AWF logs

On ARC DinD runners, sandbox logs are written to `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/`, **not** `/tmp/gh-aw/`. This is because `$RUNNER_TEMP` (typically `/home/runner/_work/_temp`) is on the shared work volume, while `/tmp` may not be.

Key log files:

| Log | Path | Contains |
| --- | --- | --- |
| Squid access | `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/access.log` | Egress requests (allowed/denied) |
| AWF startup diagnostic | `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/awf-startup-error.json` | Startup failure details, when generated |

With the configured `proxyLogsDir`, the [pinned AWF version](https://github.com/github/gh-aw-firewall/blob/v0.29.21/docs/logging_quickref.md#with---proxy-logs-dir-path) writes Squid's `access.log` directly in the logs directory. Other artifact layouts may place it under `sandbox/firewall/logs/squid-logs/access.log`. For CLI-proxy startup failures, inspect the agent execution step log; a separate `cli-proxy.log` is not guaranteed.

> [!NOTE]
> On rootless or non-privileged runner containers, the post-job log permission repair (`chmod -R a+rX`) may fail with `Operation not permitted`. If this happens, the logs are still written but may only be readable inside the container. AWF v0.27.22+ automatically repairs log directory ownership between runs on persistent ARC runners.

## Upgrading from manual workarounds

If you previously used custom bootstrap actions, copilot shims, `/etc` pre-seeding, XDG environment overrides, or manual `DOCKER_HOST` / `MCP_GATEWAY_DOMAIN` settings to run on ARC DinD, remove them when adopting `runner.topology: arc-dind`. The compiler now handles all of these automatically. Leftover workarounds may conflict with the generated workflow steps.

To migrate:

1. Remove any `pre-agent-steps`, `resources`, or `safe-outputs.threat-detection.steps` blocks that were workarounds for ARC DinD.
2. Remove manual `engine.env` overrides for `XDG_CACHE_HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `MCP_GATEWAY_DOMAIN`, `MCP_GATEWAY_PORT`, and `DOCKER_HOST`.
3. Remove `sandbox.agent.mounts` entries that staged files for the DinD daemon.
4. Add `runner.topology: arc-dind` to frontmatter.
5. Run `gh aw compile` and commit the updated lock file.

## Pod security and rootless install

For a runner container with `allowPrivilegeEscalation: false`, configure `runner.topology: arc-dind` in the workflow frontmatter as shown above and recompile. For the standard Copilot engine, gh-aw installs the CLI without `sudo` to `$RUNNER_TEMP/gh-aw/bin` and adds that directory to `$GITHUB_PATH`; no setup file or manual installation is required. The compiled workflow exposes the directory read-only to the sandbox. Ensure `RUNNER_TEMP` is writable and shared with the DinD daemon as described in [Tool cache redirection](#tool-cache-redirection). The DinD sidecar still requires `privileged: true`. If you supply a custom engine command, its installation is your responsibility.

An optional `copilot-setup-steps.yml` is not a top-level gh-aw frontmatter key. To reuse such a file alongside an agentic workflow in `.github/workflows/`, explicitly import it in the workflow frontmatter:

```aw
---
imports:
  - copilot-setup-steps.yml
---
```

The file must contain `jobs.copilot-setup-steps.steps`. gh-aw imports only those steps, ignores the job's `runs-on` and other job settings, and removes all `actions/checkout` steps. Select the runner with the agentic workflow's `runs-on` instead. The similarly named [Copilot coding-agent setup file](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/customize-the-agent-environment) configures the separate coding-agent service; it is not automatically applied to gh-aw workflows, though a workflow can explicitly import its steps.

## Known limitations

- **MCP gateway Docker socket access** — AWF's TCP `DOCKER_HOST` handling does not remove the gateway's Unix socket requirement. Expose the DinD sidecar's socket on the runner through a shared volume with the correct owning-group access; a symlink alone does not expose a daemon-private socket. For non-standard paths, configure [Docker socket overrides](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies). See [#44251](https://github.com/github/gh-aw/issues/44251) for tracking.

## Troubleshooting

### Agent reports empty workspace

The agent sees no files and exits with a no-op message. Upgrade to the [required version](#7-required-versions) and recompile, and check that the runner and DinD daemon share the workspace at the same absolute path:

```bash
gh aw upgrade
gh aw compile
```

### Detection job fails with `spawn /usr/local/bin/copilot ENOENT`

The threat-detection job can't find the Copilot binary. This was fixed in gh-aw `v0.82.7` ([#44445](https://github.com/github/gh-aw/pull/44445)). If you're on an earlier release, upgrade and recompile. For this walkthrough, use at least `v0.82.8` as described in [Required versions](#7-required-versions).

### `sudo: The "no new privileges" flag is set`

If the runner container has `allowPrivilegeEscalation: false`, check that the workflow uses `runner.topology: arc-dind` and has been recompiled. Check any custom install steps for `sudo` as well. See [Pod security and rootless install](#pod-security-and-rootless-install) for the rootless default.

### `awf-cli-proxy could not connect to the external DIFC proxy`

The AWF firewall's CLI proxy cannot reach the DIFC proxy at startup. Check the agent execution step log for AWF and CLI-proxy startup diagnostics.

**If the log shows `getaddrinfo EAI_AGAIN <hostname>`:** The proxy hostname is a Kubernetes service name (for example `awmg-cli-proxy`) that DinD-spawned containers cannot resolve. Docker containers created by the DinD daemon run on Docker's internal network, which does not have access to Kubernetes cluster DNS. To fix this, ensure the proxy is reachable by IP address or configure DNS forwarding from the DinD Docker network to the Kubernetes DNS resolver.

**If the log shows connection timeouts:** The DinD daemon may not be ready when AWF starts. AWF retries probes up to 10 times with 2-second delays. If this is insufficient, check that the DinD sidecar starts before the runner job begins and that no network policies block communication between the runner container and the DinD sidecar.

### `Docker daemon is not accessible` in MCP gateway

The MCP gateway cannot connect to the Docker daemon. On ARC DinD, `DOCKER_HOST` is typically a TCP endpoint (`tcp://localhost:2375`) and no Unix socket exists at `/var/run/docker.sock`.

Set `GH_AW_DOCKER_SOCK_PATH` and `GH_AW_DOCKER_SOCK_GID` in your runner pod spec to tell the MCP gateway where to find the Docker socket. See [Docker socket override for split-daemon topologies](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies) for details and a YAML example.

### `chmod: Operation not permitted` on log or audit directories

The post-job cleanup tries to make sandbox logs world-readable but fails on non-root containers. This does not affect workflow execution — the agent has already finished. The logs are still present but may require container-level access to read. AWF v0.27.22+ automatically repairs ownership on persistent ARC runners at the start of each run.

## Learn More

- [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/) — `runs-on` formats, Docker socket overrides, framework job runners, GHES compatibility
- [Docker socket override for split-daemon topologies](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies) — `GH_AW_DOCKER_SOCK_PATH` and `GH_AW_DOCKER_SOCK_GID` configuration
- [ARC Helm charts](https://github.com/actions/actions-runner-controller/tree/master/charts)
- [Rootless Copilot CLI install tracking](https://github.com/github/gh-aw/issues/46046) — removes the last `sudo` requirement for ARC/DinD
