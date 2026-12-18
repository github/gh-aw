# ADR-89990: Support Cloud Hypervisor Browser Enclaves Paired with HTTP Servers

**Date**: 2026-12-18\
**Status**: Draft\
**Deciders**: lpcox (PR author)\
**Related**: [PR #89990](https://github.com/github/gh-aw/pull/89990), [Issue #89989](https://github.com/github/gh-aw/issues/89989), [ADR-88109](docs/adr/88109-support-standalone-awf-http-server-enclaves.md)

## Context

AWF can run an isolated headless Chromium browser in a Cloud Hypervisor microVM, paired with a standalone HTTP server enclave. The compiler rejected `enclaves[].server.browser` and did not register the browser tools that AWF's gateway readiness check requires (`proveGatewayReadiness` performs an exact `tools/list` comparison). Issue #89989 asks for schema, validation, tool routing, and readiness-timeout support.

Forces:

- The browser must stay isolated. The PR requires Cloud Hypervisor for both the server and the browser, with no Docker fallback.
- The browser can reach only its paired server through AWF's host proxy. ADR-88109 already limits HTTP responses to `public` or `trusted` sensitivity, and that restriction still applies.
- AWF starts the server and the browser VMs sequentially. The existing fixed 120-second MCP readiness timeout cannot cover both startup budgets.
- The AWF minimum for this feature is provisional. The PR sets `v0.29.33` and states that it must be verified against the first release that includes AWF #13447 and #13465. The default AWF pin is unchanged.
- Browser-specific limits need Chromium shared memory (`shm_limit`) and a separate static-asset request budget.

## Decision

1. **Nest `browser` under `enclaves[].server`.** The browser is a companion to one server enclave, not a separate entry. `image` is required and must be digest-pinned. Optional fields are `runtime`, `readiness_timeout` (default 60 s), `writable_paths`, `receipts` (default `true`; an explicit `false` is preserved), `redact_headers`, and `limits`. The browser `limits` add `shm_limit` and `max_static_asset_requests`.
2. **Require Cloud Hypervisor and reject Docker.** `server.runtime` and `browser.runtime` must both be `cloud-hypervisor`. `server.sensitivity` must remain `public` or `trusted`.
3. **Register the browser tools on the existing route.** When a browser is configured, the compiler registers `enclave_browser_run`, `enclave_browser_open`, `enclave_browser_action`, and `enclave_browser_close` alongside `enclave_http_request` on `awf-enclave`.
4. **Gate on versions.** Browser enclaves require AWF `v0.29.33` (provisional, see Context) and MCPG `v0.5.20`.
5. **Derive the MCP readiness timeout from both VM budgets.** The timeout is `server.readiness_timeout` (default 30 s) + `browser.readiness_timeout` (default 60 s) + a transport allowance, with the floor at the existing 120 s and the ceiling at AWF's 600 s maximum. Server-only enclaves keep the 120 s value.

## Alternatives Considered

- **Keep the static 120-second readiness timeout.** Rejected for browser enclaves. The fixed value does not cover two sequential VM starts. The PR keeps it as the floor for server-only enclaves.
- **Allow a Docker runtime for the browser.** Rejected. The browser schema accepts only `cloud-hypervisor`, and validation rejects `docker`. This keeps the browser on the same isolation boundary as the server.
- **Expose only `enclave_http_request` and omit the browser tools.** Rejected. AWF's gateway readiness check requires exact `tools/list` parity, so the enclave would not become ready.

## Consequences

**Positive**

- Browser enclave configurations can be declared, validated, and compiled into AWF config JSON.
- The browser stays on Cloud Hypervisor, and the server keeps its `public` or `trusted` sensitivity restriction.
- Explicit `receipts: false` survives compilation, and receipts default to `true`.
- The derived readiness timeout lets sequential server and browser startup fit within the enclave's startup budget, up to AWF's 600-second limit.

**Negative**

- The AWF minimum `v0.29.33` is provisional. Until the first release containing AWF #13447 and #13465 is verified, the pin may need to change.
- Users must pin a newer AWF release, because the default AWF pin is unchanged.
- Startup can take up to 600 seconds, which lengthens the enclave lifetime.
- Browser-mediated responses are not metered by repository disclosure budgets. The `public` or `trusted` restriction depends on operators choosing sites whose full responses may be returned to the agent.
- The feature adds four tools and more validation logic (for example, combined `tmpfs_limit` and `shm_limit` must fit within half of `memory_limit`).

**Open items (not stated in PR evidence)**

- Whether a separate top-level browser entry was evaluated and rejected.
- The exact value of the transport allowance in the readiness formula. Test expectations imply 60 seconds.
