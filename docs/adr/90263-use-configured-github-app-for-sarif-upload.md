# ADR-90263: Use the Configured GitHub App for SARIF Uploads

**Status**: Draft
**Date**: 2026-12-19
**PR**: #90263
**Related issue**: #90193

## Context

The separate `upload_code_scanning_sarif` job, built by `buildCodeScanningUploadJob` in `pkg/workflow/create_code_scanning_alert.go`, runs after `safe_outputs` in a fresh workspace and uploads SARIF with `github/codeql-action/upload-sarif`.

Before this change, the upload token came only from:

- static `github-token` values (per-output, then `safe-outputs`), or
- the checkout-derived restore token.

A GitHub App configured on `create-code-scanning-alert` or inherited from `safe-outputs.github-app` was not used for the upload. The upload could therefore run with a read-only checkout token that lacks `security-events: write`, or under the wrong identity (issue #90193).

Constraints from the existing code:

- Tokens cannot be passed between jobs through job outputs. GitHub masks secret references, and `safe_outputs` App tokens have expired by the time the upload job runs.
- Checkout credentials must remain read-only and separate from the upload credential.

## Decision

The upload job resolves the SARIF upload token in this order:

1. **Explicit static token.** Use `github-token` on `create-code-scanning-alert`, then on `safe-outputs`. Use it unchanged. Static tokens take precedence over any App.
2. **GitHub App.** If no static token is set, use the App configured on `create-code-scanning-alert`, or the inherited `safe-outputs.github-app`. The upload job mints a fresh token with `security-events: write` and `actions: read` and uses it for the upload.
3. **Checkout restore token.** If no output credential is set, keep the existing fallback.

If the App is optional (`ignore-if-missing: true`) and minting yields nothing, the token expression falls back to the non-App safe-output token resolution (`GH_AW_GITHUB_TOKEN` or `GITHUB_TOKEN`), not the checkout restore token.

The checkout App keeps its own restore-token mint with `contents: read`. It gains `security-events: write` only when it is the upload fallback. Checkout authentication is otherwise unchanged.

## Alternatives Considered

1. **Pass the App token minted in `safe_outputs` to the upload job through job outputs.** Rejected. Existing code comments state that tokens cannot cross jobs this way: GitHub masks secret references, and `safe_outputs` App tokens are expired by the upload job. The removed comment in `addUploadSARIFToken` also notes that these tokens are unavailable downstream.
2. **Keep the checkout or restore token as the upload credential and document it.** Rejected. This is the behavior reported in #90193. The read-only checkout token cannot write code scanning alerts.
3. **Widen the checkout App to `security-events: write` for all uploads.** Rejected as the default. This would give checkout credentials code scanning write access even when a scanning App is configured, and would blur the checkout and upload identities. The PR widens the checkout App only in the fallback case.

## Consequences

**Positive**

- SARIF uploads use the configured App identity with `security-events: write`, resolving #90193.
- Checkout credentials stay read-only, and no token crosses jobs.
- Explicit `github-token` precedence is unchanged.
- Compiler regression tests assert the checkout and upload credentials separately, covering App inheritance, overrides, and fallbacks.

**Negative**

- When an App is configured, the upload job mints an extra token. This adds a step and an API call. The App must also be installed with security-events permission, or the upload fails.
- Token selection now has more branches: handler vs. shared App, optional App fallback, and checkout App fallback. Each branch needs test coverage.
- Behavior change: a workflow that configured only a `safe-outputs` App previously uploaded with the checkout token. It now mints and uses an App token, which changes the upload identity. The regression case that previously asserted the old behavior was removed.
- Tests verify compiled YAML only. Live upload behavior against GitHub is not verified by this PR.
