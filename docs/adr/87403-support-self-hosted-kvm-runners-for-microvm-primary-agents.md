# ADR-87403: Support Self-Hosted KVM Runners for MicroVM Primary Agents

**Date**: 2026-12-11
**Status**: Draft
**Deciders**: Not stated in PR evidence (PR author: lpcox)

---

## Context

Cloud Hypervisor and NVX are microVM runtimes for a workflow's primary agent (`sandbox.agent.runtime`). Before this change, `gh-aw` blocked Cloud Hypervisor on self-hosted runners before AWF started. The generated setup includes a hosted-only KVM access step and a hosted-only host preflight (`pkg/workflow/cloud_hypervisor_install.go`, `actions/setup/sh/cloud_hypervisor_kvm_access.sh`, `actions/setup/sh/cloud_hypervisor_host_preflight.sh`). Per the PR body, NVX preflight also rejected the release's attested guest manifest, and it still needs end-to-end qualification on the same self-hosted profile (linked issue #87402).

AWF v0.29.26 can run either primary-agent microVM on a dedicated self-hosted runner. It fails closed and does not fall back to a Docker agent. The release publishes attested runtime bundles for both runtimes. Forces in play:

- **Security**: host checks must stay authoritative, and the agent must not silently run in a weaker Docker runtime.
- **Release integrity**: runtime artifacts must match the selected AWF release.
- **Compatibility**: existing GitHub-hosted workflows must keep their current behavior and minimum AWF version.
- **Operability**: self-hosted runners are operator-provisioned, so their prerequisites are not guaranteed by GitHub.

## Decision

Enable self-hosted microVM primary agents for Cloud Hypervisor and NVX, using existing `runs-on` and `sandbox.agent.runtime` configuration with no new frontmatter:

1. **Select setup from the actual Actions runner environment**, not from runner labels or `ImageOS`. Self-hosted primary-agent jobs skip the hosted KVM permission changes and the `ImageOS` check. Both runtimes preserve `GITHUB_ACTIONS` and `RUNNER_ENVIRONMENT` across sudo so AWF selects its no-fallback host profile.
2. **Require AWF v0.29.26 or newer** on the self-hosted microVM path. Older pins are rejected with an actionable error before agent execution. The minimum for existing GitHub-hosted workflows does not change. The default AWF pin moves to v0.29.26, and the checksum pin, infrastructure image digests, and NVX provenance checks are updated for that release.
3. **Document the operator-provisioned runner profile**: dedicated Ubuntu 24.04 x86_64, usable KVM and TUN, writable cgroup v2 with CPU, memory, and PID controllers, non-interactive sudo, and local rootful Docker/Compose with a shared filesystem. Cloud Hypervisor requires Landlock, and NVX requires seccomp `kill_process`.
4. **Keep existing restrictions**: ARC/DinD and containerized jobs remain unsupported for the self-hosted microVM path. Cloud Hypervisor enclaves remain GitHub-hosted only. Self-hosted enclaves are rejected at compile time.

Failed prerequisite checks stop the job. No Docker agent is started.

## Alternatives Considered

#### Alternative 1: Select setup by runner labels or `ImageOS`

Gating on a label such as `awf-kvm`, or on the `ImageOS` value, would be simpler to express in workflow config. The PR body rejects this approach because it selects host behavior from metadata that does not reflect the actual runner environment. Using the runner environment ties the decision to the same signals AWF checks.

#### Alternative 2: Fall back to the Docker agent when microVM prerequisites are unmet

A fallback would let workflows keep running on a misconfigured runner. It would also silently weaken the isolation the author selected. The PR rejects this, and the decision requires fail-closed behavior with no Docker fallback.

#### Alternative 3: Keep the hosted-only gate

Leaving Cloud Hypervisor and NVX hosted-only would avoid new host-privilege paths and avoid the operator burden. It would also block dedicated self-hosted KVM runners that the release now supports, so it is not a viable option for this feature.

## Consequences

### Positive

- Dedicated self-hosted runners can run microVM primary agents, and AWF's host checks remain the authority for whether the environment is valid.
- A missing prerequisite stops the workflow before agent execution, so there is no silent Docker fallback.
- GitHub-hosted behavior and minimum AWF version are unchanged.
- Runtime artifacts are checked against the selected AWF release.

### Negative

- Operators must provision and maintain dedicated runners with KVM, TUN, cgroup v2, sudo, and Docker/Compose. This is an ongoing operational burden.
- Host-profile selection depends on `GITHUB_ACTIONS` and `RUNNER_ENVIRONMENT` being preserved across sudo. This is a trust boundary that needs review.
- Self-hosted microVM use requires AWF v0.29.26 or newer, so older pins must be upgraded.
- Qualification is pending. Live runs of both runtimes on the same self-hosted image, confirming guest execution and teardown, and a missing-prerequisite run on a disposable runner have not been completed (PR body and issue #87402).
- ARC/DinD, containerized jobs, and self-hosted enclaves remain unsupported.
