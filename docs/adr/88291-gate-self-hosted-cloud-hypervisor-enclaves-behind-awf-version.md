# ADR-88291: Gate Self-Hosted Cloud Hypervisor Enclaves Behind a Verified AWF Version

**Date**: 2026-12-14
**Status**: Draft
**Deciders**: Not stated in PR evidence (PR author: lpcox)

---

## Context

Cloud Hypervisor enclaves (`enclaves[].runtime: cloud-hypervisor`, including two-VM `enclaves[].server` configurations) were restricted to GitHub-hosted Ubuntu x86_64 KVM runners. Primary agents on dedicated self-hosted KVM runners were already supported by #87403. The enclave restriction is enforced in several places:

- `pkg/workflow/enclaves_runtime.go` rejects explicitly self-hosted runners and container jobs for Cloud Hypervisor enclaves.
- `pkg/workflow/cloud_hypervisor_install.go` emits a hosted-only `runner.environment == 'github-hosted'` guard.
- `actions/setup/sh/cloud_hypervisor_host_preflight.sh` and `actions/setup/sh/cloud_hypervisor_kvm_access.sh` reject non-hosted runners.
- `.github/aw/enclaves.md` and the experimental enclave docs state that enclaves remain hosted-only.

The PR body states that AWF through `v0.29.29` explicitly rejects self-hosted enclaves. Because of this, gh-aw cannot assume that a self-hosted enclave will run just because the runner is correct. Forces in play:

- **Upstream dependency**: enclave support on self-hosted runners depends on an AWF release that accepts the self-hosted profile. The PR evidence does not establish which release, if any, provides that support. The PR states it prepares gh-aw "without assuming support."
- **Isolation**: the runtime must not weaken isolation or fall back to Docker when a prerequisite is missing.
- **Compatibility**: existing GitHub-hosted enclave workflows and their acceptance restrictions must not change.
- **Operability**: self-hosted runners are operator-provisioned, so host prerequisites are not guaranteed by GitHub. Linked issue #88290 requests self-hosted support for security testing and private-network targets.

## Decision

Allow self-hosted Cloud Hypervisor enclaves only when all of the following hold. Otherwise, keep the existing fail-closed rejection.

1. **Version gate (`canAttemptSelfHostedEnclaves`)**: the workflow uses Cloud Hypervisor enclaves, the primary runtime is Cloud Hypervisor, self-hosted microVM is supported, and the pinned `sandbox.agent.version` is strictly newer than `v0.29.29`. Floating pins such as `latest`, pre-release pins at or below `v0.29.29`, and custom `sandbox.agent.command` values are rejected. The PR tests cover `v0.29.26`, `v0.29.29`, `latest`, and `v0.30.0-rc.1` (rejected) and `v0.30.0` (accepted).
2. **Explicit profile request**: when the runner environment is not `github-hosted`, the compiled AWF command appends `--cloud-hypervisor-self-hosted`. AWF remains the authority that accepts or rejects the profile.
3. **Runner-aware setup**: the hosted-only preflight guard is removed for qualifying workflows. The hosted KVM ACL step runs only on GitHub-hosted runners. The host preflight accepts `github-hosted` or `self-hosted` runner environments and, for self-hosted runners, checks direct host execution (no container markers, no ARC/Kubernetes), non-interactive sudo, Docker Compose, `/dev/net/tun`, writable cgroup v2, and Landlock.
4. **Fail-closed constraints remain**: ARC/DinD, containerized jobs, `tools.github.mode: gh-proxy`, and `integrity-reactions` remain incompatible. Failed prerequisites stop the job. No Docker fallback is introduced.
5. **Documentation**: the enclave and runtime docs describe the self-hosted host profile, the AWF version constraint, and the memory and disk requirements for two-VM server enclaves.

## Alternatives Considered

#### Alternative 1: Keep the hosted-only restriction

Leaving enclaves hosted-only avoids any dependency on AWF release behavior and keeps the current validation surface. It does not meet the use case in #88290, where isolated targets must run on private or custom-sized KVM pools. This was rejected because it blocks that use case without a stronger security reason.

#### Alternative 2: Enable self-hosted enclaves for all Cloud Hypervisor pins

Removing the restriction without a version gate would let existing pins (including `v0.29.29` and earlier) through. The PR body states that these AWF releases explicitly reject self-hosted enclaves, so the failure would appear at runtime rather than at compile time, and the gate would rely on assumptions the PR says it does not make. This was rejected.

#### Alternative 3: Fall back to the Docker runtime when self-hosted enclave prerequisites or AWF acceptance fail

A fallback would keep jobs running on misconfigured runners. It would also silently move a workload from the selected microVM boundary to a shared-kernel Docker boundary. The PR requires fail-closed behavior with no Docker fallback. This was rejected.

## Consequences

### Positive

- Operators can run two-VM and single-enclave Cloud Hypervisor workloads on dedicated self-hosted KVM hosts once AWF supports that profile.
- Host checks and AWF's own eligibility checks both apply, so the runtime does not assume support the upstream release has not provided.
- GitHub-hosted behavior and existing acceptance restrictions for agent enclaves are unchanged, per the PR body.
- Failures stop before the workload starts, with no silent downgrade to Docker.

### Negative

- Self-hosted enclaves depend on an AWF release newer than `v0.29.29` that explicitly accepts the profile. The PR evidence does not establish that such a release exists or has been verified. Until one is pinned, the feature is unavailable in practice.
- The version gate couples gh-aw's compile-time validation to AWF release cadence. Each newer AWF release that supports the profile may require an update to `v0.29.29` and the gate logic.
- Operators must provision and maintain a dedicated Ubuntu 24.04 x86_64 host with KVM, TUN, cgroup v2, Landlock, sudo, and rootful Docker with Compose. Setup skips the hosted KVM ACL bootstrap, so operators own that access.
- The setup script and compiler gain additional branches for runner environment, so the test matrix grows. The PR's synthetic `v0.30.0` pin tests the gate, but not a real upstream release.
- The feature remains experimental, and configuration may change without deprecation, as documented in `.github/aw/enclaves.md`.

## Open Items (not established by PR evidence)

- Which AWF release, if any, accepts the self-hosted enclave profile.
- Whether the self-hosted enclave path has been qualified end-to-end on a real dedicated runner (the PR body does not record this).
