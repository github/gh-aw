---
title: Agent Runtime Selection
description: Choose and configure Docker, Cloud Hypervisor, NVX, or ARC DinD for an agentic workflow.
sidebar:
  order: 1340
---

Agentic workflows use AWF (Agent Workflow Firewall) to isolate the agent. The supported runtime profiles are Docker, privileged Docker with legacy iptables networking, preview Cloud Hypervisor, and preview NVX. ARC DinD is a runner topology, not a `sandbox.agent.runtime` value.

## Runtime and topology fields

| Field | Purpose | Supported values |
| --- | --- | --- |
| `sandbox.agent.runtime` | Selects the isolation backend for the main agent | `docker`, `docker-sudo-iptables`, `cloud-hypervisor`, `nvx`, or omitted for Docker |
| `runner.topology` | Describes how the runner reaches Docker | `arc-dind`, or omitted for a local Docker daemon |
| `runtimes` | Installs language toolchains such as Node.js, Python, and Go | Unrelated to agent isolation |

## Choose a runtime

| Choice | Isolation boundary | Runner requirements | Main tradeoff |
| --- | --- | --- | --- |
| Docker | Linux namespaces, cgroups, and the host kernel | Linux and a usable Docker daemon | Broad compatibility; shared host kernel |
| Docker with legacy iptables | Privileged AWF networking | Linux, Docker, and host privileges | Host ports and Actions services; more AWF privileges |
| Cloud Hypervisor (preview) | KVM-backed microVM | Eligible GitHub-hosted Ubuntu x86_64 KVM runner or [dedicated self-hosted runner](#self-hosted-microvm-requirements); Landlock | Stronger isolation; strict host requirements |
| NVX (preview) | One-shot microVM with a guest layer | Linux x86_64, effective root for AWF, read/write `/dev/kvm`, cgroup v2 (`cpu`, `memory`, `pids`), seccomp `kill_process` | Strong isolation; needs trusted, attested AWF assets and pre-agent provisioning |
| ARC DinD | Standard Docker agent container in a DinD sidecar | ARC or Kubernetes runner with a privileged DinD sidecar and shared work volume | Kubernetes runner fleets; split-filesystem complexity |

Use `docker-sudo-iptables` only for `sandbox.agent.allow-host-ports` or published GitHub Actions `services:` ports. Use `cloud-hypervisor` or `nvx` only when the runner meets that preview runtime's requirements. Otherwise, omit `sandbox.agent.runtime` to use Docker.

## Requirements shared by all choices

Use a Linux runner with enough CPU, memory, and disk for the agent, AWF, the MCP Gateway, proxies, and MCP servers. Verify that the runner user can reach Docker before investigating a specialized topology:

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

The `sandbox` block may be omitted when its defaults suffice. AWF still provides network isolation and proxy enforcement.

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

Other profiles reject `allow-host-ports` and published service connectivity.

## Self-hosted microVM requirements

For either preview runtime, use AWF `v0.29.26` or newer with attested runtime assets matching the selected release. Select the pool with `runs-on` (for example, `[self-hosted, linux, x64, awf-kvm]`, using your own label) and the runtime with `sandbox.agent.runtime`. The minimum AWF version for existing GitHub-hosted workflows is unchanged.

Provision these prerequisites before scheduling a job:

| Component | Self-hosted requirement |
| --- | --- |
| Host | Dedicated Ubuntu 24.04 x86_64 machine or VM with nested virtualization; not a job or runner container, and not ARC/DinD. |
| Devices and kernel | Character devices `/dev/kvm` and `/dev/net/tun` that privileged AWF can open read/write; network namespaces, nftables, seccomp, and writable cgroup v2 with `cpu`, `memory`, and `pids` controllers. Enable Landlock for Cloud Hypervisor, or seccomp `kill_process` for NVX. |
| Privileges and Docker | Non-root runner user with non-interactive sudo. Local rootful Docker Engine without user namespace remapping, a local Unix socket, Compose v2, and a filesystem shared by the runner and daemon. Docker still runs the proxies, not the agent. |
| Tools and storage | The selected runtime's trusted host tools and `gh` for attestation verification. Trusted, root-owned artifact storage on an executable filesystem. NVX also needs a reviewed, unpacked guest layer. |

Setup uses the actual Actions runner environment, not labels or `ImageOS`, and preserves `GITHUB_ACTIONS` and `RUNNER_ENVIRONMENT` across sudo; do not set these yourself. Self-hosted setup skips the GitHub-hosted KVM ACL bootstrap. A failed requirement or preflight check stops the job before the agent starts; AWF does not fall back to Docker. AWF through `v0.29.30` supports only self-hosted primary agents. [Cloud Hypervisor enclaves](/gh-aw/experimental/enclaves/#standalone-http-server) need a newer release with explicit self-hosted enclave support.

Qualify both runtimes on the same runner image. For each, confirm the self-hosted profile in AWF logs, a benign command running in the requested guest, and teardown. On a disposable runner missing a prerequisite, confirm the job stops before the command runs and no Docker agent starts. Compilation or job success alone does not prove these checks passed. See the [AWF runner provisioning and acceptance checklist](https://github.com/github/gh-aw-firewall/blob/v0.29.26/docs/cloud-hypervisor-runner-guide.md).

## Cloud Hypervisor (preview)

Cloud Hypervisor runs the primary agent in a KVM-backed microVM on eligible GitHub-hosted Ubuntu x86_64 runners or the self-hosted profile above.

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

Setup downloads and verifies the Cloud Hypervisor bundle for the pinned AWF release. The default guest size is 2 vCPUs and 4096 MiB.

On GitHub-hosted runners, Cloud Hypervisor and NVX share compiler-managed KVM setup. It verifies that `/dev/kvm` is a character device, grants only the runner UID read/write access through an ACL, and verifies effective access plus the exact `user:<runner_uid>:rw-` ACL entry. Failures report distinctly for a missing device, wrong device type, ACL failure, or access-verification failure. ACLs are discarded with the ephemeral runner. Device ownership never changes, and other users gain no access.

Cloud Hypervisor is incompatible with `runner.topology: arc-dind`, non-Ubuntu or non-x86_64 runners, `tools.github.mode: gh-proxy`, `sandbox.agent.allow-host-ports`, published GitHub Actions service ports, and enclaves other than the [documented enclave configurations](/gh-aw/experimental/enclaves/). If the runner does not meet these requirements, omit the runtime to use Docker.

### Attested custom root filesystem

Set `sandbox.agent.guest` to replace the bundled root filesystem (rootfs) for the primary agent only. This requires `runtime: cloud-hypervisor`, AWF `v0.30.4` or newer (including version overrides), and a GitHub-hosted Ubuntu x86_64 runner with KVM. Self-hosted runners and enclaves are not supported. The host needs GitHub CLI `2.102.0` or newer with read access to the image repository's attestations.

The host uses the workflow's GitHub token for attestation verification, excluded from the guest. Grant it `attestations: read` and access to the image repository. If it cannot access that repository, set `sandbox.agent.host-github-token` to a secret expression for a token with access to its attestations.

Stage the image on the agent runner before launch. Replace the example release URL, digest, repository, and signer with values from a trusted build:

```aw wrap
---
on: workflow_dispatch
runs-on: ubuntu-24.04
permissions:
  contents: read
  attestations: read
pre-agent-steps:
  - name: Stage the guest image
    run: |
      curl --fail --location --output "$RUNNER_TEMP/integration.ext4" \
        https://github.com/octo/images/releases/download/v1.0.0/integration.ext4
      sudo install -d -m 0755 /var/lib/guest
      sudo install -m 0444 "$RUNNER_TEMP/integration.ext4" /var/lib/guest/integration.ext4
sandbox:
  agent:
    id: awf
    runtime: cloud-hypervisor
    guest:
      rootfs: /var/lib/guest/integration.ext4
      sha256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
      repo: octo/images
      signer-workflow: octo/images/.github/workflows/build.yml
---

Run the integration tests in the guest.
```

All four fields are required. Use an absolute runner path, a literal lowercase 64-hex-digit SHA-256 digest of the raw image, an `owner/repo`, and a specific workflow file in that repository. Do not use expressions or derive the pin from the job's download. Run `gh aw compile --strict` and review the digest and signer policy in both the source and generated lock.

The image must be a regular file. It and every parent directory must belong to root or the trusted operator, must not be symlinks, and must not be group- or world-writable. Use an uncompressed, unpartitioned ext4 filesystem compatible with the release kernel. See the [AWF guest image requirements](https://github.com/github/gh-aw-firewall/blob/18a44cdcdf02b7025277ed7533e7d8a2c7290373/docs/cloud-hypervisor-foundation.md#attested-custom-primary-rootfs) for required tools, directories, and free space.

AWF checks a protected snapshot against the digest and GitHub attestation, rejecting builds signed on self-hosted runners. Attestation proves provenance, not image safety: trust the builder to supply a filesystem safe for host tools to process. Verification failures stop execution without a Docker fallback. AWF still verifies the pinned release manifest and remaining bundle artifacts. Threat detection does not use the custom image.

## NVX (preview)

NVX runs the agent in AWF's fail-closed, one-shot microVM runtime. It requires AWF `v0.28.49` or newer on GitHub-hosted runners and `v0.29.26` or newer on self-hosted runners. The host must provide Linux x86_64, non-interactive sudo with effective UID 0 for AWF, a `/dev/kvm` character device, cgroup v2 `cpu`, `memory`, and `pids` controllers, and seccomp `kill_process` support. GitHub-hosted setup grants scoped KVM access. Self-hosted runners use the [operator-provisioned profile](#self-hosted-microvm-requirements). NVX never falls back to Docker or Cloud Hypervisor.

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

By default, NVX expects the guest layer and trusted assets under `${{ runner.temp }}/nvx/` (`guest-layer`, `openvmm`, `vmlinux`, `initramfs.cpio.gz`, the manifest, and the Sigstore bundle), plus the attested `nvx` executable beside `openvmm` for AWF `v0.29.27` or newer. Use assets from the same pinned AWF release and build the guest layer before the generated preflight step. Verify the manifest and bundle offline with `gh attestation verify`; hashes alone are not accepted. Setup stages verified files root-owned and read-only, and removes them after agent execution. Install these host packages before pre-agent setup: `acl bubblewrap e2fsprogs erofs-utils jq nftables uidmap`. Host tools resolve only from `/usr/sbin`, `/usr/bin`, `/sbin`, or `/bin`.

The compiler selects the musl-compatible Copilot package and its checksum-verified `linuxmusl` artifact for NVX guests. Workflows never configure the guest libc ABI. Other `sandbox.agent.nvx` fields optionally override paths, mount policy, resource limits, and working directory. Preview mode, strict network isolation, and the API proxy always remain enabled.

The compiler stages runtime files and agent inputs under `.gh-aw-nvx` in the workspace. Only the selected native MCP configuration file under the compiler runtime directory is exported; Copilot's home configuration uses AWF's credential-filtered guest home layer. Setup relocates dynamically linked executables with `patchelf` (installed if needed) so glibc tools run in the musl guest. The guest sees `/workspace/.gh-aw-nvx`, not host runner paths. An always-running step restores only allowlisted guest-state artifacts (`agent/`, `threat-detection/`, `sandbox/agent/logs/`, `pi-streaming.jsonl`, `claude-debug.log`, `agent-step-summary.md`, and `step-summary.md`) and separately collects `outputs.jsonl` and `upload-artifacts/` from safe-output staging. It rejects guest safe-output policy files and removes staged assets before repository bundling. Host temporary directories and provider credentials are never exported. `workspace-only` does not require `RUNNER_TOOL_CACHE`; put extra toolchains in the guest layer.

To migrate from the firewall repository's manual smoke workflows, keep the custom artifact job and workload layer (including its pinned Go toolchain), add the artifact job to `on.needs`, and replace the manual AWF NVX command with the runtime above. Restore the attested AWF assets before pre-agent setup finishes. Never pass provider credentials into the guest; the API proxy keeps them in its sidecar.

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

Replace `arc-runner-set` with your runner scale set name. For runner group and label filtering, use the `runs-on` object form with `group` and `labels`, not `runner.labels`; see [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/#runs-on-formats). For setup, see the [ARC DinD walkthrough](/gh-aw/reference/arc-dind-copilot-agent/).

The runner and DinD sidecar must share `/home/runner/_work`. `DOCKER_HOST` must point to the sidecar, and the sidecar must be privileged. The compiler stages binaries and configuration into daemon-visible paths and installs Docker Compose when needed.

## Troubleshooting

Debug runtime failures in this order:

1. Confirm the runner operating system and architecture.
2. Verify Docker access with `docker version`, `docker info`, and `docker compose version`.
3. Verify `DOCKER_HOST` and shared-volume visibility for ARC DinD.
4. Verify `/dev/kvm` and the host requirements for the selected microVM runtime.
5. Inspect the generated setup step that failed.
6. Recompile with the latest compatible gh-aw version.

Compilation rejects unsupported runtime values and known incompatible combinations before a workflow runs.
