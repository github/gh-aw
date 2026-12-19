# ADR-90224: Keep Authorization Coverage Recognition With the Workflow Compiler

**Date**: 2026-12-19
**Status**: Draft
**Deciders**: rabeckett (PR author); [TODO: verify other reviewers]

---

### Context

Safe-output authorization is described by three Go components that each need to agree on the same route vocabulary:

- the resolver in `pkg/workflow/safe_outputs_authorization.go`, which assigns each route a coverage value;
- the inventory in `pkg/workflow/authorization_inventory.go`, which reconstructs each route's executor;
- the policy verifier in `pkg/cli/authorization_verify.go`, which reports `executor_uncovered` for routes whose coverage it does not recognize.

Work-queue continuation admission (`request_continuation:admit`) is classified as `queue` by the resolver. The verifier kept its own hard-coded allowlist of coverage values, which omitted `queue`. Policy-matching workflows therefore received a false `executor_uncovered` finding. Issue #90189 notes that adding `queue` to the verifier's switch would fix this one case but leave the next executor change dependent on the same separate lists.

### Decision

The workflow package owns the authorization coverage vocabulary:

- Executor names (`manager`, `standalone`, `workflow`, `script`, `action`, `job`, `queue`) and non-executing coverage states (`staged`, `builtin-exempt`, `unconfigured`) are named constants in `pkg/workflow/safe_outputs_authorization.go`.
- `IsRecognizedAuthorizationCoverage` exports the recognition check. `pkg/cli/authorization_verify.go` calls it instead of a local switch.
- The queue admission executor comes from `safeOutputAuthorizationExecutor`, so the resolver and inventory share one mapping for `request_continuation:admit` to `queue`. The inventory no longer hard-codes `"queue"`.

The verifier still fails closed: unknown or empty coverage still produces `executor_uncovered`. Runtime authorization gates, authority binding, staging behavior, diagnostic exemptions, and the report format are unchanged.

### Alternatives Considered

#### Alternative 1: Add `queue` to the verifier's switch

This is the smallest change and fixes the reported false positive. It was not chosen because the verifier and resolver would still maintain separate lists that must be edited together, so the same drift would recur with the next executor.

#### Alternative 2: Accept any non-empty coverage value in the verifier

This removes the allowlist entirely. It was not chosen because it would stop failing closed on unknown coverage values. The new test explicitly requires `unknown` and empty coverage to produce `executor_uncovered`.

#### Alternative 3: Pass full resolved route descriptions to the verifier

Issue #90189 also suggests this direction. It was not chosen for this PR. The verifier continues to consume `AuthorizationRoute` values from the inventory, and only the coverage vocabulary moved into the workflow package.

### Consequences

#### Positive

- The resolver, inventory, and verifier classify the queue admission route the same way, and the policy-matching case no longer reports a false `executor_uncovered`.
- Recognition of coverage values lives in one place, so the verifier no longer needs an independent list to stay in sync.
- Unknown and empty coverage values still fail closed, and the new test covers that behavior.

#### Negative

- Adding a new executor still requires updating the constants and `IsRecognizedAuthorizationCoverage` in `pkg/workflow`. If that update is missed, the route fails closed rather than passing silently.
- `IsRecognizedAuthorizationCoverage` is now an exported symbol used by `pkg/cli`, which widens the `pkg/workflow` surface.
- Inventory test expectations still name `"queue"` and `"unconfigured"` directly, so they must be updated alongside any executor change.
