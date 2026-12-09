# ADR-86417: Detection Checkout Cleanup Gate and Local Rollback Readiness

- **Status**: Draft
- **Date**: 2026-12-09
- **PR**: #86417
- **Related**: #86404 (checkout resilience SLA), #86402 (audit discussion)

## Context

Threat detection replays the agent's recorded checkout identities, paths, commits, and fetched refs. Preparation uses checkout-scoped credentials with `persist-credentials: false`. Credential cleanup and verification run as a separate step with `if: always()`, and built-in and custom detectors require that step to succeed (`docs/src/content/docs/reference/checkout.md`).

Issue #86404 asks for a controlled, credential-free regression check covering cleanup on success, failure, and cancellation, plus a timed rollback to a known-good configuration. It also requires holding expansion until a reviewer accepts the evidence. The audit sample did not demonstrate rollout recovery. No credential exposure is alleged.

Forces:

- `always()` cannot guarantee cleanup after forced termination, runner loss, or job timeout.
- Local checks cannot establish hosted cancellation scheduling or production recovery time.
- Threat detection and credential verification must not be disabled as a workaround.
- Unknown from PR evidence: the reviewer confirmation (nominee @dsyme, due 2026-12-11), hosted cancellation results, and an approved production rollback target.

## Decision

Keep detection-checkout credential cleanup as a separately scheduled `always()` verifier gate. Require credential-free lifecycle regression tests and record a local source/lock rollback drill separately.

1. The `detection_checkout_credentials` step runs with `if: always()`, sets no `continue-on-error`, and gates detector execution.
2. `TestDetectionCheckoutCleanupLifecycle` runs the generated cleanup command against the real cleanup and verifier helpers, using synthetic credentials across root, additional, submodule, and temporary-directory checkouts. It models success, failed preparation, a SIGTERM-interrupted preparation stub, cleanup failure, residual credentials, and idempotent re-run.
3. A one-off local drill restored a compiled fixture source/lock pair with local Git and verified both files byte-for-byte; it is not a regression test or a production recovery measurement.
4. Production recovery stops new runs for the affected workflow and restores a previously reviewed source/lock revision through maintainer review. Expansion stays on hold until the reviewer accepts the evidence.

## Alternatives Considered

1. **Rely only on existing credential-verifier and fail-closed cleanup checks.** Rejected. Those checks do not cover interrupted preparation, residual credentials after an interrupted run, idempotent re-run, or a timed rollback.
2. **Clean up inside the preparation process (trap or inline cleanup).** Rejected. The lifecycle test models cleanup as a separate `always()` step, because an interrupted process cannot be relied on to run its own cleanup.
3. **Use remote Git or live credentials for rollback drills.** Rejected for this stage. The checks use local Git and synthetic credentials only, so they can run without remote access.
4. **Disable threat detection or remove credential verification to unblock rollout.** Rejected. The documentation explicitly prohibits this workaround.

## Consequences

Positive:

- Cleanup success, failure, interruption, residual-credential, and idempotency paths are regression-tested locally without real credentials.
- A one-off local fixture source/lock restore and byte verification took 5.72 ms, excluding compilation and hosted recovery; this machine-specific observation is not a reproducible performance bound.
- Detection gating and credential verification remain in place during recovery.

Negative:

- `always()` does not guarantee cleanup after forced termination, runner loss, or timeout. Affected runners must have their workspace and temporary credential files inspected and removed before reuse.
- Local evidence does not prove hosted cancellation behavior or production recovery time. Expansion stays on hold until the reviewer accepts hosted evidence and an approved rollback target is recorded.
- The lifecycle test depends on helper script paths (`../../actions/setup/sh`) and a `find` wrapper, so refactors of those helpers must keep the test in sync.
