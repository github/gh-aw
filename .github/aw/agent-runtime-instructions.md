---
description: Choose and configure agent runtimes for GitHub Agentic Workflows.
disable-model-invocation: true
---

# Agent Runtime Instructions

Use these instructions when creating or updating workflows that mention Docker, Cloud Hypervisor, ARC DinD, or self-hosted runners.

## Runtime fields

- Omit `sandbox.agent.runtime` for the default Docker agent runtime.
- Set `sandbox.agent.runtime: docker-sudo-iptables` only when the workflow needs `sandbox.agent.allow-host-ports` or published GitHub Actions service ports.
- Select `sandbox.agent.runtime: cloud-hypervisor` or `nvx` explicitly for a microVM primary agent.
- Set `runner.topology: arc-dind` for ARC or equivalent Kubernetes runners that use a Docker-in-Docker sidecar. This is a runner topology, not an agent runtime.

## Compatibility

- Do not combine `runner.topology: arc-dind` with either microVM runtime.
- ARC DinD workflows must be rootless: do not add `sudo`, `apt-get install`, or other host package bootstrap steps.
- For self-hosted microVMs, use AWF `v0.29.26+` and the [operator-provisioned runner profile](../../docs/src/content/docs/reference/agent-runtimes.md#self-hosted-microvm-requirements). Do not use containerized jobs or override runner metadata. Failed checks stop the job; no Docker agent fallback.

## Cloud Hypervisor guidance (preview)

- The compiler emits host preflight and release-asset provisioning steps that download and checksum-verify the pinned Cloud Hypervisor bundle before AWF starts.
- AWF launches with the host privileges required to create the VM but keeps strict network isolation. The guest defaults to 2 vCPUs and 4096 MiB.
- Not supported: `tools.github.mode: gh-proxy`, integrity reactions, `sandbox.agent.allow-host-ports`, or published service ports. Cloud Hypervisor [enclaves](enclaves.md) remain GitHub-hosted only.
- To replace the primary agent's root filesystem, set `sandbox.agent.guest` with all four literal fields: `rootfs` (absolute runner path to a staged ext4 image), `sha256` (lowercase 64-hex digest), `repo` (`owner/repo`) and `signer-workflow` (workflow file in that repo). Requires `runtime: cloud-hypervisor`, AWF `v0.30.4+` and a GitHub-hosted Ubuntu x86_64 KVM runner; enclaves and self-hosted runners are unsupported. The host verifier needs a token with access to the image repository and its attestations: grant the workflow token `attestations: read` and repository access, or set `sandbox.agent.host-github-token` to a secret expression for a token with that access. Verification failures stop the job with no Docker fallback. See [attested custom root filesystem](../../docs/src/content/docs/reference/agent-runtimes.md#attested-custom-root-filesystem).
- If the runner does not meet the preview requirements, omit `sandbox.agent.runtime` to use Docker.

## ARC DinD guidance

- Use `runner.topology: arc-dind` when `DOCKER_HOST` points to a DinD sidecar such as `tcp://localhost:2375` or `tcp://dind:2375`.
- Ensure the runner container and DinD sidecar share `/home/runner/_work`.
- Use a daemon-visible tool cache path such as `/tmp/gh-aw/tool-cache`, not `/opt/hostedtoolcache`.
- If the Docker socket is bind-mounted at a nonstandard path, set `GH_AW_DOCKER_SOCK_PATH`. Set `GH_AW_DOCKER_SOCK_GID` only when group detection with `stat` fails.
