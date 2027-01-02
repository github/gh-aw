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
> **Not using ARC?** Other Kubernetes DinD sidecar setups follow the same principles: the pod needs a privileged DinD sidecar, a shared work volume, and a reachable Docker endpoint. Set `runner.topology: arc-dind` regardless of operator. For a non-standard Docker socket path, see [Docker socket override](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies).

## Prerequisites

You need a Kubernetes cluster, `helm` and `kubectl`, and runner registration credentials (a GitHub PAT or GitHub App). The runner needs working Docker and Compose access and Node.js for framework scripts; Copilot access separately requires applicable licensing, inference credentials, and policy authorization. See [component prerequisites](/gh-aw/reference/enterprise-configuration/#component-versions-and-validation-evidence). The example commands do not pin or certify a chart version; validate and pin the chart, runner image, and pod configuration yourself.

> [!IMPORTANT]
> DinD (`containerMode.type="dind"`) is required for this gh-aw ARC execution path. Kubernetes mode (`containerMode.type="kubernetes"`) without a Docker daemon does not satisfy this setup.

## 1. Install the ARC controller

```bash
helm install arc \
  --namespace "arc-system" --create-namespace \
  oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set-controller
```

## 2. Create the runner namespace and auth secret

Create a secret with your runner registration credentials, using either a GitHub PAT or GitHub App:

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
    "image": "ghcr.io/actions/actions-runner:<RUNNER_VERSION>",
    "command": ["/home/runner/run.sh"]
  }]' \
  oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set
```

ARC runs the DinD sidecar in privileged mode by default. The runner container needs neither `privileged: true` nor `NET_ADMIN`; if you use a custom pod template, keep the sidecar's privileged setting.

## 4. Verify the runner is online

Confirm the `arc-runner-set` runner is online at `https://github.com/<OWNER>/<REPO>/settings/actions/runners` (or the organization runners page).

## 5. Target the runner set from a workflow

Target the scale set and ARC DinD topology in frontmatter:

```aw
---
on: issues
runs-on: arc-runner-set
runner:
  topology: arc-dind
---
```

`runner.topology: arc-dind` is required so compiled workflows enable ARC DinD split-filesystem handling. Configure only the `.md` frontmatter; gh-aw generates the AWF configuration and sandbox invocation, so do not write or edit AWF configuration yourself. The operator must still provide shared volumes, Docker socket access for the MCP gateway, and deployment-specific connectivity and policy configuration.

After editing the frontmatter, recompile the lock file:

```bash
gh aw compile
```

Commit both the `.md` workflow file and the generated `.lock.yml` file.

## 6. How it works

With `runner.topology: arc-dind`, the compiled workflow configures split-daemon paths and chroot identity for both the ARC chart's default `unix:///var/run/docker.sock` and custom `tcp://` `DOCKER_HOST` endpoints. Only TCP endpoints are forwarded to AWF with `--docker-host`.

If either runner ID is non-positive, gh-aw keeps the configured chroot home and lets AWF resolve the process identity. Before the agent starts, the generated command rejects a root or invalid resolved UID.

- **Sysroot staging** — AWF stages system binaries and libraries from the release-tagged `build-tools` image into a Docker named volume for the agent chroot. The runner's private `/usr`, `/lib`, `/bin`, and `/sbin` stay invisible to the daemon, so runner-installed tools still need shared paths.
- **Workspace mount** — the checked-out repository at `GITHUB_WORKSPACE` is explicitly mounted into the agent container. Both runner and daemon can see it because ARC DinD shares the `/home/runner/_work/` volume.
- **Prompt file** — the workflow stages the prompt on the shared work volume and points `GH_AW_PROMPT` at that copy inside the agent container.
- **Chroot identity** — the generated configuration includes the runner's user, UID, and GID only when both IDs are positive; it always includes a job-scoped agent home inside the chroot.
- **Artifact consolidation** — the safe-outputs MCP server writes PR patches and bundles to a shared directory under `RUNNER_TEMP`. The runner collects them before redaction and ingestion. Agent output files are consolidated under `${{ runner.temp }}/gh-aw/` before upload so downstream jobs (detection, safe-outputs) can find them.
- **Network isolation** — egress is enforced by Docker network topology, not host `iptables`: an internal `awf-net` network with no internet route and a dual-homed Squid proxy as the sole egress path. The runner sends Docker API commands to the DinD daemon, which creates the networks and manages traffic.

## Network requirements

ARC DinD runners need outbound HTTPS (port 443) access from the runner pod. If your cluster uses Kubernetes NetworkPolicies or a service mesh, ensure the runner pod can reach:

| Destination | Purpose |
| --- | --- |
| `github.com` (or your GHES instance) | Git clone, API calls, Actions runtime |
| `api.github.com` | Copilot CLI release-age metadata when required by the installer |
| `api.githubcopilot.com` (or your enterprise Copilot endpoint) | Copilot engine communication |
| `yourorg.ghe.com` (data residency) | Tenant Git and GitHub services |
| `api.yourorg.ghe.com` (data residency) | Tenant CLI proxy upstream |
| `copilot-api.yourorg.ghe.com` (data residency) | Tenant Copilot API and AWF api-proxy |
| `ghcr.io` and `pkg-containers.githubusercontent.com` | Pull MCP gateway and AWF container images |
| Domains in your workflow's `network.allowed` list | Agent egress (npm registries, PyPI, etc.) |

Replace `yourorg` with your tenant name. Runner egress is separate from the agent-firewall allow-list; see [Debugging GHE Cloud with Data Residency](/gh-aw/troubleshooting/debug-ghe/#required-domains-reference) for sandbox domains and configuration.

### Intra-pod communication

The runner talks to the DinD sidecar through the shared Unix socket by default. A TCP endpoint on `localhost` uses loopback inside the pod instead. Neither requires a NetworkPolicy rule for runner-to-sidecar traffic. AWF's sandbox networks and Squid proxy live inside the DinD daemon and are invisible to Kubernetes networking.

### What is NOT required

- **`NET_ADMIN` capability** — not needed; egress is enforced by Docker network topology.
- **`iptables` binary** — not used in network-isolation mode. Log lines that mention `iptables` are a legacy artifact of the `docker-sudo-iptables` runtime profile and can be ignored.
- **Host network mode** — do not set `hostNetwork: true`; use standard pod networking.
- **Privileged runner container** — only the DinD sidecar needs `privileged: true`.

## 7. Required versions

These are minimum versions for this guide, not a support matrix. Use a reviewed compiler release with its matching AWF pin, then recompile; meeting these floors does not certify other releases, GHES versions, or ARC charts:

| Component | Minimum version | Why |
| --- | --- | --- |
| `gh-aw` | `v0.85.4` | Includes the MCP gateway Docker socket access fix and is the first release unaffected by the advisory below. |
| AWF (`agentic-workflow-firewall`) | `v0.27.22` | Includes DinD squid log permission fixes. |

> [!WARNING]
> gh-aw versions `v0.82.8` through `v0.85.3` are blocked due to [GHSA-8h78-hpm7-29gg](https://github.com/github/gh-aw/security/advisories/GHSA-8h78-hpm7-29gg); workflows compiled with these versions fail at activation. See [version enforcement in compiled workflows](/gh-aw/reference/releases/#version-enforcement-in-compiled-workflows).

The compiler's ARC startup gate is AWF `v0.27.20+` (sysroot/chroot mount fixes); this walkthrough's `v0.27.22` floor adds log-permission fixes. See [version constants](https://github.com/github/gh-aw/blob/main/pkg/constants/version_constants.go) and [ARC validation](https://github.com/github/gh-aw/blob/main/pkg/workflow/runner_topology_validation.go).

If you're on a `gh-aw` release earlier than `v0.85.4`, upgrade the extension and recompile before using this guide:

```bash
gh extension upgrade gh-aw
gh aw version
gh aw upgrade
gh aw compile
```

## Required and optional configuration

| Item | Required? | Notes |
| --- | --- | --- |
| DinD container mode | **Yes** | This gh-aw ARC path needs a Docker daemon in the runner pod. |
| `ghcr.io/actions/actions-runner:<RUNNER_VERSION>` | Recommended | Use the official runner image, or a compatible custom image with equivalent runner requirements. |
| Runner user | **Yes** | Non-root users are supported; ARC/DinD installs the Copilot CLI rootless by default, so `sudo` is not required. For `allowPrivilegeEscalation: false`, see [Pod security and rootless install](#pod-security-and-rootless-install). |
| DinD sidecar privilege | **Yes** | ARC DinD mode configures a privileged sidecar for Docker daemon operation. |
| Shared work volume (`/home/runner/_work`) | **Yes** | Runner and Docker daemon share this volume in ARC DinD mode, so workspace mounts work without host path translation. |
| Specific namespace names | **No** | `arc-system` and `arc-runners` are conventions only. |

## Tool cache redirection

With the default `RUNNER_TOOL_CACHE` (`/opt/hostedtoolcache`), tools installed by `setup-*` actions (for example `setup-node`) are invisible to the DinD daemon because `/opt` is not shared.

For `runner.topology: arc-dind`, the compiled workflow adds a **Redirect tool cache and install paths for ARC/DinD** step before runtime setup. It sets `RUNNER_TOOL_CACHE` to `${RUNNER_TEMP}/gh-aw/tool-cache` for subsequent steps, overriding any value set in the pod template. It also sets `DOTNET_INSTALL_DIR` and `GOPATH` under that cache.

`RUNNER_TEMP` must sit on a volume the runner and daemon share at the same absolute path, typically `/home/runner/_work/_temp`; a private `/tmp` path is not enough.

## Finding AWF logs

On ARC DinD runners, sandbox logs are written to `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/`, not `/tmp/gh-aw/`, because `$RUNNER_TEMP` sits on the shared work volume and `/tmp` may not.

Key log files:

| Log | Path | Contains |
| --- | --- | --- |
| Squid access | `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/access.log` | Egress requests (allowed/denied) |
| AWF startup diagnostic | `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/awf-startup-error.json` | Startup failure details, when generated |

With the configured `proxyLogsDir`, the [pinned AWF version](https://github.com/github/gh-aw-firewall/blob/v0.29.21/docs/logging_quickref.md#with---proxy-logs-dir-path) writes Squid's `access.log` directly in the logs directory. Other layouts may place it under `sandbox/firewall/logs/squid-logs/access.log`. For CLI-proxy startup failures, check the agent execution step log; `cli-proxy.log` is not guaranteed.

## Upgrading from manual workarounds

Remove custom bootstrap actions, copilot shims, `/etc` pre-seeding, XDG overrides, and manual `DOCKER_HOST` or `MCP_GATEWAY_DOMAIN` settings when adopting `runner.topology: arc-dind`. The compiler handles these automatically, and leftovers may conflict with the generated steps.

To migrate:

1. Remove any `pre-agent-steps`, `resources`, or `safe-outputs.threat-detection.steps` blocks that were workarounds for ARC DinD.
2. Remove manual `engine.env` overrides for `XDG_CACHE_HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `MCP_GATEWAY_DOMAIN`, `MCP_GATEWAY_PORT`, and `DOCKER_HOST`.
3. Remove `sandbox.agent.mounts` entries that staged files for the DinD daemon.
4. Add `runner.topology: arc-dind` to frontmatter.
5. Run `gh aw compile` and commit the updated lock file.

## Pod security and rootless install

For a runner container with `allowPrivilegeEscalation: false`, set `runner.topology: arc-dind` and recompile as shown above. The standard Copilot engine installs its CLI without `sudo` to `$RUNNER_TEMP/gh-aw/bin`, adds that directory to `$GITHUB_PATH`, and exposes it read-only to the sandbox; no manual installation is needed. Keep `RUNNER_TEMP` shared with the daemon (see [Tool cache redirection](#tool-cache-redirection)). The DinD sidecar still requires `privileged: true`. If you supply a custom engine command, you must install it yourself.

To reuse `copilot-setup-steps.yml`, import it explicitly in the frontmatter; it is not a top-level gh-aw key:

```aw
---
imports:
  - copilot-setup-steps.yml
---
```

The file must define `jobs.copilot-setup-steps.steps`. gh-aw imports only those steps, ignoring the job's `runs-on` and other settings and removing `actions/checkout` steps; select the runner with the workflow's `runs-on`. The similarly named [Copilot coding-agent setup file](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/customize-the-agent-environment) configures the separate coding-agent service; it is not automatically applied to gh-aw workflows, though a workflow can explicitly import its steps.

## Known limitations

- **MCP gateway Docker socket access** — AWF's TCP `DOCKER_HOST` handling does not remove the gateway's Unix socket requirement. Expose the DinD sidecar's socket on the runner through a shared volume with the correct owning-group access; a symlink alone does not expose a daemon-private socket. See [#44251](https://github.com/github/gh-aw/issues/44251) for tracking.

## Troubleshooting

### Agent reports empty workspace

The agent sees no files and exits with a no-op message. Upgrade to the [required version](#7-required-versions) and recompile, and check that the runner and DinD daemon share the workspace at the same absolute path:

```bash
gh aw upgrade
gh aw compile
```

### Detection job fails with `spawn /usr/local/bin/copilot ENOENT`

The threat-detection job can't find the Copilot binary. This was fixed in gh-aw `v0.82.7` ([#44445](https://github.com/github/gh-aw/pull/44445)). Upgrade and recompile using `v0.85.4` or later as required by this walkthrough ([Required versions](#7-required-versions)).

### `sudo: The "no new privileges" flag is set`

With `allowPrivilegeEscalation: false`, confirm the workflow uses `runner.topology: arc-dind` and was recompiled, and check custom install steps for `sudo`. See [Pod security and rootless install](#pod-security-and-rootless-install) for the rootless default.

### `awf-cli-proxy could not connect to the external DIFC proxy`

The AWF firewall's CLI proxy cannot reach the DIFC proxy at startup. Check the agent execution step log for AWF and CLI-proxy startup diagnostics.

**If the log shows `getaddrinfo EAI_AGAIN <hostname>`:** Kubernetes service names (for example `awmg-cli-proxy`) do not resolve inside DinD-spawned containers, which run on Docker's internal network. Make the proxy reachable by IP address, or forward DNS from the DinD network to the cluster resolver.

**If the log shows connection timeouts:** The DinD daemon may not be ready when AWF starts; AWF retries probes 10 times at 2-second intervals. If that is not enough, confirm the sidecar starts before the runner job and that no NetworkPolicy blocks runner-to-sidecar traffic.

### `Docker daemon is not accessible` in MCP gateway

The MCP gateway cannot connect to the Docker daemon. On the default ARC chart setup, verify that `/var/run/docker.sock` is available to the runner. A custom TCP setup may not expose a Unix socket at this path.

Set `GH_AW_DOCKER_SOCK_PATH` and `GH_AW_DOCKER_SOCK_GID` in the runner pod spec to locate the socket for the MCP gateway. See [Docker socket override for split-daemon topologies](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies) for a YAML example.

### `chmod: Operation not permitted` on log or audit directories

Post-job cleanup cannot make sandbox logs world-readable on non-root containers. This does not affect execution, since the agent has already finished, but reading the logs may require container-level access. AWF v0.27.22+ repairs ownership on persistent ARC runners at the start of each run.

## Learn More

- [ARC Helm charts](https://github.com/actions/actions-runner-controller/tree/master/charts)
- [Rootless Copilot CLI install tracking](https://github.com/github/gh-aw/issues/46046) — removes the last `sudo` requirement for ARC/DinD
