---
title: Agent Runtime Selection
description: Choose and configure Docker, Cloud Hypervisor, NVX, or ARC DinD for an agentic workflow.
sidebar:
  order: 1340
---

Agentic workflows use AWF (Agent Workflow Firewall) to isolate the agent. The supported agent runtime profiles are Docker, privileged Docker with legacy iptables networking, preview Cloud Hypervisor, and preview NVX. ARC DinD is a runner topology, not a value of `sandbox.agent.runtime`.

## Runtime and topology fields

| Field | Purpose | Supported values |
| --- | --- | --- |
| `sandbox.agent.runtime` | Selects the isolation backend for the main agent | `docker`, `docker-sudo-iptables`, `cloud-hypervisor`, `nvx`, or omitted for Docker |
| `runner.topology` | Describes how the runner reaches Docker | `arc-dind`, or omitted for a local Docker daemon |
| `runtimes` | Installs language toolchains such as Node.js, Python, and Go | Unrelated to agent isolation |

## Choose a runtime

| Choice | Isolation boundary | Runner requirements | Main tradeoff |
| --- | --- | --- | --- |
| Docker | Linux namespaces, cgroups, and the host kernel | Linux and a usable Docker daemon | Broad compatibility; the agent shares the host kernel |
| Docker with legacy iptables | Docker with privileged AWF networking and host/service access | Linux, Docker, and host privileges | Supports host ports and Actions services but increases AWF privileges |
| Cloud Hypervisor (preview) | A KVM-backed microVM for the agent | Eligible GitHub-hosted Ubuntu x86_64 KVM runner or [dedicated self-hosted runner](#self-hosted-microvm-requirements); Landlock | Stronger isolation with strict host requirements |
| NVX (preview) | A one-shot NVX microVM with a workload-specific guest layer | Linux x86_64, effective root for AWF, read/write `/dev/kvm`, cgroup v2 (`cpu`, `memory`, `pids`), and seccomp `kill_process` | Strong isolation; requires trusted, attested AWF assets and explicit pre-agent provisioning |
| ARC DinD | Standard Docker agent container in a DinD sidecar | ARC or equivalent Kubernetes runner with a privileged DinD sidecar and shared work volume | Supports Kubernetes runner fleets but adds split-filesystem complexity |

Use `docker-sudo-iptables` only when the workflow requires `sandbox.agent.allow-host-ports` or access to published GitHub Actions `services:` ports. Use `cloud-hypervisor` or `nvx` only when the runner satisfies the selected preview runtime's requirements. Otherwise, omit `sandbox.agent.runtime` to use Docker.

## Requirements shared by all choices

The main agent job requires a Linux runner with enough CPU, memory, and disk for the agent, AWF, the MCP Gateway, proxy containers, and configured MCP servers.

Docker must be reachable by the runner user. Verify the baseline before investigating a specialized topology:

```bash
docker version
docker info
docker compose version
docker run --rm hello-world
```

The runner also needs outbound HTTPS access to GitHub, the selected AI provider, `ghcr.io`, and the domains required by setup steps and `network.allowed`.

## Docker

Docker is the default. Leave `sandbox.agent.runtime` unset:

```aw wrap
---
on: issues
sandbox:
  agent:
    id: awf
---

Investigate this issue.
```

The entire `sandbox` block may be omitted when its defaults are sufficient. AWF still provides network isolation and proxy enforcement.

### Docker with host and service access

Use `docker-sudo-iptables` when the agent must reach explicitly allowed host ports or published GitHub Actions service ports:

```aw wrap
---
sandbox:
  agent:
    id: awf
    runtime: docker-sudo-iptables
    allow-host-ports: [8080]
---
```

This profile runs AWF with the host privileges required for legacy iptables networking. Other profiles reject `allow-host-ports` and published service connectivity.

## Self-hosted microVM requirements

For either preview runtime, use AWF `v0.29.26` or newer and attested runtime assets matching the selected release. Select the pool with `runs-on` (for example, `[self-hosted, linux, x64, awf-kvm]`, using your own label) and the primary agent runtime with `sandbox.agent.runtime`. Omitting the runtime still selects Docker. The minimum AWF version for existing GitHub-hosted workflows is unchanged.

Provision these prerequisites on the runner before scheduling a job:

| Component | Self-hosted requirement |
| --- | --- |
| Host | Dedicated Ubuntu 24.04 x86_64 machine or VM with usable nested virtualization. Run directly on the host, not in a job or runner container or on ARC/DinD. |
| Devices and kernel | `/dev/kvm` and `/dev/net/tun` character devices that privileged AWF can open read/write; network namespaces, nftables, seccomp, and writable cgroup v2 with `cpu`, `memory`, and `pids` controllers. Enable Landlock for Cloud Hypervisor, or seccomp `kill_process` for NVX. |
| Privileges and Docker | A non-root runner user with non-interactive sudo. Local rootful Docker Engine with no user namespace remapping, a local Unix socket, Compose v2, and a filesystem shared by the runner and daemon. Docker still runs the proxies, not the agent. |
| Tools and storage | Install the selected runtime's trusted host tools and `gh` for attestation verification. Provide trusted, root-owned artifact storage on an executable filesystem. NVX also requires a reviewed, unpacked guest layer. |

Generated setup uses the actual Actions runner environment, not labels or `ImageOS`. It preserves `GITHUB_ACTIONS` and `RUNNER_ENVIRONMENT` across sudo so AWF applies its self-hosted checks. Do not set these variables yourself. Self-hosted setup does not apply the GitHub-hosted KVM ACL bootstrap. If a requirement or runtime preflight fails, the job stops before the agent starts; AWF does not retry the agent in Docker. AWF through `v0.29.30` supports only self-hosted primary agents. [Cloud Hypervisor enclaves](/gh-aw/experimental/enclaves/#standalone-http-server) require a newer release with explicit self-hosted enclave support.

Qualify both runtimes on the same runner image: for each, confirm the self-hosted profile in AWF logs, verify that a benign command ran inside the requested guest, and confirm teardown. On a disposable runner missing a prerequisite, confirm the job stops before the command runs and no Docker agent starts. A successful compilation or job conclusion alone is not evidence that these checks passed. See the [AWF runner provisioning and acceptance checklist](https://github.com/github/gh-aw-firewall/blob/v0.29.26/docs/cloud-hypervisor-runner-guide.md).

## Cloud Hypervisor (preview)

Cloud Hypervisor runs the primary agent in a KVM-backed microVM on eligible GitHub-hosted Ubuntu x86_64 runners or on the self-hosted profile above.

```aw wrap
---
on: issues
sandbox:
  agent:
    id: awf
    runtime: cloud-hypervisor
---

Investigate this issue.
```

Generated setup downloads and verifies the Cloud Hypervisor bundle for the pinned AWF release. The default guest size is 2 vCPUs and 4096 MiB.

On GitHub-hosted runners, Cloud Hypervisor and NVX share compiler-managed KVM permission setup: verify that `/dev/kvm` exists and is a character device, grant only the runner UID read/write access through an ACL, and verify both effective access and the scoped ACL entry. Setup fails closed with separate diagnostics for a missing device, wrong device type, ACL setup failure, or access verification failure. These device ACLs are discarded when the ephemeral GitHub-hosted runner is torn down; setup does not change device ownership or grant all users access.

Cloud Hypervisor is incompatible with:

- `runner.topology: arc-dind`
- non-Ubuntu or non-x86_64 runners
- `tools.github.mode: gh-proxy`
- `sandbox.agent.allow-host-ports`
- GitHub Actions services with published ports
- enclaves, except for the [documented enclave configurations](/gh-aw/experimental/enclaves/)

If the runner does not meet these requirements, omit the runtime to use Docker.

## NVX (preview)

NVX runs the agent in AWF's fail-closed, one-shot microVM runtime. It requires AWF `v0.28.49` or newer on GitHub-hosted runners and `v0.29.26` or newer on self-hosted runners. The host must provide Linux x86_64, non-interactive sudo and effective UID 0 for AWF, a `/dev/kvm` character device, cgroup v2 `cpu`, `memory`, and `pids` controllers, and seccomp `kill_process` support. GitHub-hosted setup grants scoped KVM access; self-hosted runners use the [operator-provisioned profile](#self-hosted-microvm-requirements). NVX never falls back to Docker or Cloud Hypervisor.

Declare the runtime to use secure NVX defaults:

```aw wrap
---
on:
  workflow_dispatch:
  # A custom provisioning job must be listed in on.needs.
  needs: [build_nvx_artifacts]
sandbox:
  agent:
    id: awf
    runtime: nvx
    nvx: {}
---

Run the workload in the pre-provisioned NVX guest.
```

The defaults expect the workload-specific guest layer and trusted assets under `${{ runner.temp }}/nvx/` (`guest-layer`, `openvmm`, `vmlinux`, `initramfs.cpio.gz`, and the manifest and Sigstore bundle). For AWF `v0.29.27` or newer, also place the attested `nvx` executable beside `openvmm`. Download and extract the trusted assets from the same pinned AWF release used by the workflow, then build the guest layer before the generated preflight step. The manifest and bundle are verified offline with `gh attestation verify`; hashes alone are not accepted. Setup stages the verified files root-owned and read-only, and removes the staging directory after agent execution. Install these host packages before pre-agent setup: `acl bubblewrap e2fsprogs erofs-utils jq nftables uidmap`. The required host tools are resolved only from `/usr/sbin`, `/usr/bin`, `/sbin`, or `/bin`.

The compiler selects the musl-compatible Copilot package for NVX guests, downloads the release's checksum-verified `linuxmusl` artifact alongside the host CLI, and exports only that guest variant. Workflows do not configure or detect the guest libc ABI. Other `sandbox.agent.nvx` fields optionally override paths, mount policy, resource limits, and working directory. Preview mode, strict network isolation, and the API proxy always remain enabled.

The compiler stages its Node.js runtime, harness, compiler-selected engine CLI, MCP CLI wrappers, and selected agent inputs under a temporary `.gh-aw-nvx` directory in the workspace. Only the selected native MCP configuration file under the compiler runtime directory is exported; Copilot's home configuration uses AWF's credential-filtered guest home layer. Other dynamically linked Linux executables include their loader and shared libraries, so glibc-based runner tools can run in musl-based guest layers. Setup installs `patchelf` on the Ubuntu host if needed and relocates those staged executables to their guest paths, preserving Node/Bun subprocess execution. The guest uses `/workspace/.gh-aw-nvx` rather than host runner paths. An always-running collection step restores only allowlisted guest artifacts: `agent/`, `threat-detection/`, `sandbox/agent/logs/`, `pi-streaming.jsonl`, `claude-debug.log`, `agent-step-summary.md`, `step-summary.md`, and safe-output `outputs.jsonl` and `upload-artifacts/`. It rejects guest safe-output policy files, leaves host scripts and configuration untouched, and removes the staged assets before repository bundling. The compiler does not export the host runner temporary directory or provider credentials. `workspace-only` does not require `RUNNER_TOOL_CACHE`; additional workload toolchains must be present in the guest layer.

For migration from the firewall repository's manual smoke workflows, keep each workflow's custom artifact-building job and workload-specific layer build, declare the artifact job under `on.needs`, and replace the manual AWF NVX command with the declarative runtime above. The build-test layer must still contain its pinned Go toolchain and other workload dependencies. Download the workflow-attested AWF assets and restore the paths before pre-agent setup finishes. Do not pass provider credentials into the guest; the required API proxy keeps real credentials in its sidecar.

NVX rejects TTY/interactive execution, `runner.topology: arc-dind`, host or service port access, extra host mounts, Docker-in-Docker options, custom AWF arguments, DIFC proxy features, custom network subnets, DNS-over-HTTPS, and primary-agent enclaves. Do not disable preview, strict network isolation, or the API proxy. `workspace-and-tool-cache` fails if the runner tool cache is absent.

## ARC with Docker-in-Docker

Select the ARC runner scale set with top-level `runs-on` and set `runner.topology: arc-dind` when the runner reaches Docker through a DinD sidecar:

```aw wrap
---
on: issues
runs-on: arc-runner-set
runner:
  topology: arc-dind
---
```

Replace `arc-runner-set` with the name of your runner scale set. For runner group and label filtering, use the `runs-on` object form with `group` and `labels`, not `runner.labels`; see [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/#runs-on-formats). For setup instructions, see the [ARC DinD walkthrough](/gh-aw/reference/arc-dind-copilot-agent/).

The runner and DinD sidecar must share `/home/runner/_work`. `DOCKER_HOST` must point to the sidecar, and the sidecar must be privileged. The compiler stages binaries and configuration into daemon-visible paths and installs Docker Compose when needed.

Do not combine ARC DinD with `cloud-hypervisor` or `nvx`. Use the default Docker profile.

## Troubleshooting

Debug runtime failures in this order:

1. Confirm the runner operating system and architecture.
2. Verify Docker access with `docker version`, `docker info`, and `docker compose version`.
3. Verify `DOCKER_HOST` and shared-volume visibility for ARC DinD.
4. Verify `/dev/kvm` and the host requirements for the selected microVM runtime.
5. Inspect the generated setup step that failed.
6. Recompile with the latest compatible gh-aw version.

Compilation rejects unsupported runtime values and known incompatible combinations before a workflow runs.
