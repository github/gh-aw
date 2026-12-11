# ADR-87408: Read Observability Auth and Dry-Run Settings Through the Slice Adapter

**Date**: 2026-12-11\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87406](https://github.com/github/gh-aw/issues/87406), [PR #87408](https://github.com/github/gh-aw/pull/87408), [PR #87393](https://github.com/github/gh-aw/pull/87393), [ADR-87346](./87346-resolve-observability-settings-in-observability-slice.md), [ADR-87393](./87393-switch-observability-readers-to-slice-adapter.md)

## Context

ADR-87346 made the observability slice (`pkg/workflow/feature/observability`) the only resolver of observability settings. ADR-87393 moved the environment, firewall-domain, gateway-telemetry, and default-credentials readers to the slice. It explicitly deferred the auth-step readers and the temporary raw observability projection to a follow-up PR.

Before this PR, the remaining readers still depended on raw frontmatter:

- OTLP GitHub App token minting, workload identity, `id-token: write` permission checks, and job-level telemetry checks read `RawFrontmatter` and `ParsedFrontmatter` through helpers such as `hasOTLPGitHubOIDCAuth(config, frontmatter)` and `isOTLPDisabled(frontmatter)`.
- `Resolved.ProjectRaw()` copied merged imported settings back into a raw map so those helpers could read them.
- Dry runs stripped `observability` from cloned raw and parsed frontmatter maps. Work-queue claim preparation cleared raw frontmatter and env before building setup steps.

Issue #87406 asks for these readers to use the slice through the compiler adapter and for the raw fallbacks and projection to be deleted.

## Decision

1. Auth-step, permission, and job-level telemetry readers query the resolved slice through the compiler adapter `resolvedObservability(data)`. This covers `hasOTLPGitHubOIDCAuth(data)`, `requiresOTLPUserIDTokenPermission(data)`, the OTLP OIDC mint step generation, and the observability branch of secrets-serialization validation (`observabilitySecretsSerializationExpressions`).
2. Dry runs and work-queue claim preparation swap `Slices.Observability` to its `DryRun()` state instead of stripping cloned raw or parsed frontmatter maps. The final dry-run pass that removes telemetry environment variables authored outside `observability` stays compiler-owned.
3. Remove the temporary projection and its state: `Resolved.ProjectRaw`, `Resolved.ImportsContributed`, `Resolved.rawEndpoints`, `fillTypedObservability`, `validateOTLPWorkloadIdentity`, and the raw-map helpers `isOTLPDisabled`, `isOTLPEnabled`, and `isOTLPLocalTelemetryEnabled`. Resolution no longer writes an `observability` projection into `RawFrontmatter`.

## Alternatives Considered

- **Keep `ProjectRaw` as a compatibility projection until a later PR.** Rejected: it leaves two read paths for the same settings, and the issue asks for its deletion. The projection also duplicates endpoint and header data, which is the drift this series removes.
- **Keep cloned raw and parsed maps and strip `observability` in each dry-run and work-queue path.** Rejected: every suppression path must mirror field-by-field edits. A single slice state (`DryRun()`) gives suppression one owner.
- **Re-run `observability.Resolve` inside each auth or permission builder.** Rejected: ADR-87346 made the slice the only resolver. Re-resolving in builders would create a second owner of merge logic.

## Consequences

**Positive**
- Auth-step, permission, and telemetry readers share one source of truth with the environment and domain readers migrated in ADR-87393.
- Dry-run suppression is a single state transition (`Slices.Observability.DryRun()`). Slice accessors (`GitHubAppCredentials`, `ActiveGitHubAppOIDC`, `HasGitHubOIDCAuth`, `RequiresUserIDTokenPermission`) replace raw-map inspection.
- The raw projection and its typed fallbacks are removed, so there is no second read path to keep in sync.
- The PR body reports zero lock-file drift across 378 repository workflows and passing Wasm golden tests. This is the author's report and was not independently re-verified in this gate.

**Negative**
- Suppression now depends on every cloned build path swapping the slice to `DryRun()`. A future clone that skips the swap could reintroduce telemetry auth steps in dry-run or claim-preparation output. `TestDryRunTelemetryConfiguration` covers the dry-run path.
- Any future code that reads `RawFrontmatter["observability"]` will see no settings and fail silently rather than at compile time.
- The change spans about 30 files across the compiler and slice packages, so review scope is broad.

---

*Drafted by the Design Decision Gate for PR #87408. Requires author review before merge.*
