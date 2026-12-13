# ADR-88109: Support Standalone AWF HTTP Server Enclaves

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: lpcox (PR author)\
**Related**: [PR #88109](https://github.com/github/gh-aw/pull/88109), [Issue #88108](https://github.com/github/gh-aw/issues/88108)

## Context

AWF `v0.29.28` can run isolated HTTP server enclaves: digest-pinned OCI services that run in a Cloud Hypervisor microVM (default) or a Docker container. They have no external network access, no published ports, and a read-only root filesystem. gh-aw compiled only `script` and `agent` enclaves, which are repository-scoped and governed by finite-disclosure budgets. Issue #88108 asks for compiler support for `enclaves[].server`, so a workflow can reach a containerized service through the trusted MCP gateway without expanding the agent's network allowlist.

Forces:

- The primary agent must not receive a direct URL or a published port. Access has to go through a brokered tool.
- Repository executors need repository staging, delegation, and disclosure budgets. An HTTP service needs none of these.
- HTTP responses are not covered by repository disclosure budgets, and the current HTTP broker cannot enforce finite-disclosure budgets on them.
- AWF `v0.29.28` accepts only `server` and `timeout` keys in a server entry, so gh-aw-only fields must be stripped before the config is forwarded.
- The default Cloud Hypervisor path needs GitHub-hosted Ubuntu x86_64 KVM runners, AWF `v0.29.28` or newer, and MCPG `v0.5.20` or newer.

## Decision

1. **Add `enclaves[].server` as a standalone entry.** A workflow may declare one server entry, and it cannot be combined with `script`, `agent`, `repos`, `dynamic`, or other repository executors. Required fields are `image` (digest-pinned), `port`, and `healthcheck`. Optional fields are `runtime` (`cloud-hypervisor` by default, or `docker`), `readiness_timeout`, `writable_paths`, `receipts`, `limits`, and the entry-level `timeout` (1–4740 seconds, default 600).
2. **Expose only `enclave_http_request`.** The compiler registers this single tool on the `awf-enclave` MCP route. No repository seed, `host-github-token`, delegation controller, or extra network domain is required.
3. **Apply a compile-time sensitivity policy.** Accept `public`, `trusted`, or an omitted value. Reject `internal`, `confidential`, and `sealed`, because HTTP responses cannot be disclosure-budgeted. The `sensitivity` field is removed before the config is sent to AWF.
4. **Default the server runtime to Cloud Hypervisor.** The server VM bundle is provisioned even when the primary agent uses Docker. `runtime: docker` is an explicit opt-in for shared-kernel isolation.
5. **Require minimum component versions.** Server enclaves require AWF `v0.29.28` and MCPG `v0.5.20` or newer.

## Alternatives Considered

- **Reuse `script` or `agent` repository entries for HTTP services.** Rejected. Those entries require repository staging and `repos` sensitivity budgets, the agent form also needs delegation controls, and neither can express a port or a health check.
- **Accept every sensitivity level on server entries and rely on AWF to enforce it.** Rejected. AWF `v0.29.28` rejects a `sensitivity` key in server entries, and the HTTP broker cannot enforce finite-disclosure budgets, so restricted levels would be advertised but not enforced.
- **Default the server runtime to Docker.** Rejected as the default because Docker shares the host kernel. Cloud Hypervisor gives each server its own kernel. Docker remains available as an explicit opt-in.

## Consequences

**Positive**

- Workflows can call an isolated HTTP service through one brokered tool, with no extra network allowlist entries and no published ports.
- The Cloud Hypervisor default gives each server its own kernel. The read-only root and the private tmpfs `writable_paths` further limit what the service can change.
- Compile-time validation rejects unpinned images, unsafe or reserved writable paths, out-of-range limits, and restricted sensitivity levels before any run starts.

**Negative**

- HTTP responses are not metered. The `public` and `trusted` policy depends on operators choosing services whose full responses may be returned to the agent. `sensitivity` is a compile-time gh-aw policy only, and AWF does not enforce it.
- The default Cloud Hypervisor runtime requires a GitHub-hosted Ubuntu x86_64 KVM runner and the release-attested VM bundle. Self-hosted runners fail compilation.
- The change adds a second enclave code path plus minimum-version gates that must be kept in step with AWF and MCPG releases.
- The feature is documented as experimental, so its schema and behavior may still change.
