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

- GitHub can mask secret-valued job outputs, and tokens minted in `safe_outputs` may already be revoked when the upload job runs.
- Configuring an upload credential must not grant the checkout App write access.

## Decision

Running the upload in a separate job changes where the token is minted, not which identity publishes the findings. Follow the [safe-output credential rules](../src/content/docs/specs/safe-outputs-specification.md#gp5a-type-specific-github-app-override) in this order:

1. **Scanning override.** Use the `create-code-scanning-alert` App if configured, otherwise its `github-token`. Either overrides both shared credentials.
2. **Shared credentials.** If there is no scanning override, use `safe-outputs.github-app` if configured, otherwise `safe-outputs.github-token`.
3. **Checkout restore token.** If no output credential is set, keep the existing fallback.

Mint a fresh token for the selected App with `security-events: write` and `actions: read`. Missing credentials fail the job unless the App sets `ignore-if-missing: true`. If minting is skipped, use the scanning `github-token`, then the shared `github-token` if no scanning token is configured. With neither token configured, use `GH_AW_GITHUB_TOKEN` or `GITHUB_TOKEN`, not the checkout restore token.

The checkout App keeps its own restore-token mint with `contents: read`. It gains `security-events: write` only when it is the upload fallback. Checkout authentication is otherwise unchanged.

## Alternatives Considered

1. **Pass the App token minted in `safe_outputs` to the upload job through job outputs.** Rejected. The upload cannot rely on a masked or revoked token.
2. **Keep the checkout or restore token as the upload credential and document it.** Rejected. This is the behavior reported in #90193. The read-only checkout token cannot write code scanning alerts.
3. **Widen the checkout App to `security-events: write` for all uploads.** Rejected as the default. This would give checkout credentials code scanning write access even when a scanning App is configured, and would blur the checkout and upload identities. The PR widens the checkout App only in the fallback case.

## Consequences

**Positive**

- SARIF uploads use the configured App identity with `security-events: write`, resolving #90193.
- With a separate upload credential, the checkout App stays read-only and no token crosses jobs.
- Without an output App, the scanning `github-token` still takes precedence over the shared token.
- Compiler regression tests assert the checkout and upload credentials separately, covering App inheritance, overrides, and fallbacks.

**Negative**

- Selecting an App adds a minting step and an API call. The installation must grant the requested permissions.
- The upload identity changes for workflows that previously used a shared token despite configuring a scanning App, or used the checkout token despite configuring a shared App.
- Tests verify compiled YAML only. Live upload behavior against GitHub is not verified by this PR.
