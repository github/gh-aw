# ADR-91515: Keep Setup Requirements with the Steps a Job Accepts

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91515, issue #91507

## Context

Setup generation in the workflow compiler used to return only rendered YAML step strings. Callers that needed to know whether a job checked out the actions folder or minted a telemetry (OTLP OIDC) identity had to recover that fact in other ways. Examples from the PR diff:

- `buildMainJobPermissions` recomputed `needsCheckout` by calling `generateCheckoutActionsFolder` again.
- Pre-activation inferred contents read access from `len(steps) > 0` after building checkout steps.
- Tests checked telemetry identity by searching printed step text.

Repeating checkout generation to answer an access question duplicates work. Inferring facts from printed step names is fragile. Both make it hard to tell whether a setup request belongs to a job that actually accepts it. Suppressed telemetry, discarded jobs, dry runs, and retries must not leave requests on another job.

Existing grant rules (the permission and telemetry access policy) are authoritative and out of scope. Authentication, the restricted setup used by custom graders, and compiled output are not expected to change.

## Decision

Setup generators return a `setupResult` that pairs rendered steps with `setupRequirements`:

- `setupRequirements` records `actionsCheckout` and `telemetryOIDC`. It describes facts only; it does not grant permissions. Direct telemetry mints and workload identity exchanges request the latter. A federated App installation gets its token through the independent App grant.
- `generateSetupStepForJob` and `generateBoundSetupStep` take the already-built checkout as an argument and return a `setupResult`. The telemetry flag comes from the OTLP OIDC mint generator (`generateOTLPOIDCMintStepForJob`).
- A `Job` stores its requirements in `Job.setup`, installed with `job.addSetup(...)`. Jobs built in parts return a `preparedJobSteps` value and install both fields on the candidate job.
- Requirements are recorded only when the job accepts setup. Helpers such as `buildCustomJobAWFInstallSteps` leave requirements empty when setup is not included.
- Masks and downloads stay outside setup.
- Existing permission logic keeps its policy. Callers read `setup.requirements.actionsCheckout` instead of rebuilding checkout work.
- Tests compare the facts with rendered steps for generated jobs. An authored or injected step with a matching ID can trigger the old permission check without a generated request. Changing that behavior needs a separate policy decision.

## Alternatives Considered

1. **Keep returning `[]string` and continue inspecting step names.** This is the status quo. It is fragile, and tests still depend on text matching.
2. **Call `generateCheckoutActionsFolder` again at each caller to decide access.** This duplicates work, which the issue forbids for agent, unlock, and cache jobs.
3. **Use a compilation-wide flag set during generation.** A flag would leak requests from discarded jobs, dry runs, and retries, which the issue forbids.
4. **Derive permissions directly from requirements.** This changes the grant policy, which the issue lists as a non-goal and which would change compiled permissions.

## Consequences

Positive:

- Access facts travel with the steps they describe. A job records requirements only when it accepts setup.
- Callers no longer rebuild checkout work to answer access questions.
- `requireSetupParity` cross-checks recorded facts against rendered steps, catching drift between the two representations.

Negative:

- Rendered steps and requirements must stay in sync. Parity tests guard this for covered jobs, but they do not prove it for future setup operations.
- Contributors must learn `addSetup` and `preparedJobSteps`. `DEVGUIDE.md` documents the pattern in this PR.

Reviewed by the PR author.
