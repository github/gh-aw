# ADR-87393: Read Observability Settings Through the Slice Adapter and Remove Flattened Fields

**Date**: 2026-12-11\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87387](https://github.com/github/gh-aw/issues/87387), [PR #87393](https://github.com/github/gh-aw/pull/87393), [ADR-87346](./87346-resolve-observability-settings-in-observability-slice.md)

## Context

ADR-87346 made the observability slice (`pkg/workflow/feature/observability`) the only resolver of observability settings. The compiler still copied the resolved OTLP state onto four flattened fields on `WorkflowData` (`OTLPEndpoint`, `OTLPHeaders`, `OTLPEndpoints`, `OTLPUsesEnterpriseDefaults`) so that downstream builders could read them. Those readers include OTLP environment injection, firewall domain allowlisting, MCP gateway telemetry forwarding, and the enterprise-default credentials check. Dry-run and work-queue claim preparation cleared the same fields by hand. Issue #87387 asks for these readers to move to the slice and for the flattened fields to be deleted. Auth-step readers and the temporary raw observability projection are out of scope and remain for a follow-up PR.

## Decision

- Environment, firewall-domain, gateway-telemetry, and default-credentials readers obtain observability state from the resolved slice through a compiler adapter (`observabilityPrimaryEndpoint`, `resolvedObservability`) instead of `WorkflowData` flattened fields.
- Gateway telemetry and default-credentials checks read `WorkflowData.Slices.Observability` once OTLP environment wiring is active (`OTEL_EXPORTER_OTLP_ENDPOINT` for gateway telemetry). Validation (`validateWorkflowData`) validates unresolved caller-provided data without mutating `Slices.Observability`, so programmatic callers that skip parse/injection keep a zero slice and do not emit unwired gateway telemetry or enterprise-default checks, while parsed workflows that override all enterprise-default env keys retain both.
- Slice accessors `Resolved.PrimaryEndpoint()` and `Resolved.NeedsDefaultCredentialsCheck()` expose the values the readers need.
- Dry-run and work-queue claim preparation suppress observability with the slice's `DryRun()` state rather than zeroing individual fields.
- The four flattened `WorkflowData` fields are removed.

## Alternatives Considered

- **Keep the flattened fields and continue copying them in `injectOTLPConfig`.** Rejected: this leaves two sources of truth, and every suppression path (dry-run, work-queue) must clear each field by hand, which is the drift this change is meant to remove.
- **Have readers re-run `observability.Resolve` or read `ImportsResult.MergedObservability`.** Rejected: ADR-87346 retired the compiler-side merge. Re-resolving in readers would add a second owner of resolution.
- **Migrate all readers, including auth-step and job-builder readers, in one PR.** Rejected for now: the issue splits the cutover into two PRs to keep each diff reviewable. The auth-step readers and the raw projection move in the follow-up.

## Consequences

**Positive**
- Readers have one read path through the slice. Dry-run suppression is a single slice state (`IsSuppressed()`), not a list of field resets.
- Workflow lock files and Wasm goldens remain unchanged.

**Negative**
- The raw projection and the auth-step readers still exist until the follow-up PR, so two read paths remain during the transition.

---

*Drafted by the Design Decision Gate for PR #87393 and reviewed by the PR author.*
