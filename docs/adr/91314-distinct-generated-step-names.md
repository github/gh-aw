# ADR-91314: Give generated workflow steps distinct display names

- **Status**: Draft
- **Date**: 2026-12-21
- **PR**: #91314
- **Related issue**: #91280

## Context

Generated `agent` and `detection` jobs reuse display names for different steps:

- `Configure Git credentials` runs both before and after the agent.
- `Validate recovery envelopes before upload` is used for staging, cache memory, final agent, and repo memory validation.
- Detection checkouts can render as `Checkout  into ` with blank repository and ref placeholders when checkout state expressions are empty.

Per the linked issue #91280, the OpenTelemetry GitHub receiver derives span IDs from the raw step name. Duplicate or blank names therefore collide, which merges distinct steps and drops trace rows. The receiver's display-name disambiguation does not change the hashed input.

Step IDs, order, conditions, inputs, and user-authored step names must stay unchanged. Downstream `steps.<id>.outcome` references depend on IDs.

## Decision

Make every generated step name nonempty and unique within its job.

- Name the post-agent Git setup step `Configure Git credentials after agent execution`.
- Pass an upload target into `generateRecoveryEnvelopeValidationStep`, so each validation step names what it validates: `staging uploads`, `final agent uploads`, `cache memory (<id>)`, `drive memory (<id>)`, or `repo memory (<id>)`.
- Label detection checkouts with stable indexes (`Checkout recorded repository (N)`) instead of interpolated repository or path values.
- Derive the GitHub App owner step name from the token step name, so the owner and token steps stay distinct.
- Add `TestCompiledWorkflowStepNames`, which asserts that each job in a compiled workflow with Git setup, memory uploads, and two skipped optional checkouts has nonempty, unique step names.

## Alternatives Considered

1. **Interpolate repository and path values into checkout labels** (for example `Checkout owner/repo into path`). Rejected: those values can be absent, which produced the blank `Checkout  into ` names reported in #91280.
2. **Rely on the OpenTelemetry receiver's `-1`, `-2` disambiguation.** Rejected: the receiver still hashes the raw step name, so the collision remains (per #91280).
3. **Change step IDs, order, or conditions to make names unique.** Rejected: out of scope. Those values drive outputs and `steps.<id>.outcome` references.

## Consequences

**Positive**

- Each generated step in the `agent` and `detection` jobs has a distinct span identity, so traces no longer merge or drop steps because of name collisions.
- Step IDs, order, and conditions are unchanged, so existing outcome references and job outputs keep working.
- The regression test fails if a future generator reuses a name or emits a blank one.

**Negative**

- Display names change in 383 regenerated `.lock.yml` files and in golden fixtures. Dashboards, alerts, or log searches keyed on old names such as `Configure Git credentials` will need updates.
- Indexed labels such as `Checkout recorded repository (0)` are less self-describing than the repository name they replace.
- The regression test covers one fixture configuration. Other generator branches, such as the GitHub App paths, rely on code review for uniqueness.
- Not inferable from PR evidence: whether any external consumer depends on the old step names.
