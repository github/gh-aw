# Run observability rule tests with the observability package

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-20
- **PR:** [#90935](https://github.com/github/gh-aw/pull/90935)
- **Issue:** [#90927](https://github.com/github/gh-aw/issues/90927)

## Context

The standalone telemetry rules (endpoint order, header normalization, destination-specific headers, Azure endpoint authority, Google Workload Identity audiences, and related invariants) were tested from `pkg/workflow`. Those tests therefore needed the compiler to run, even though the rules themselves live in `pkg/workflow/feature/observability`.

Issue #90927 asks for these tests to move to the package that interprets telemetry settings, so contributors can check the rules without compiling a workflow. It also requires that:

- checks of the environment and steps generated for a job still run in the compiler;
- both suites keep the same test names, assertions, and build coverage;
- the observability specification's coverage table points each requirement to the suite that verifies it.

No production behavior, CI scheduling, or telemetry semantics change in this PR.

## Decision

Move the standalone rule tests into `pkg/workflow/feature/observability` as `package observability_test`:

- Split `observability_otlp_azure_test.go`, `observability_otlp_test.go`, and `otel_observability_formal_test.go` by behavior. Only the standalone tests move to the feature package.
- `TestGoogleWIFAudiences` moves from `pkg/workflow/setup_step_version_test.go` to the new observability suite.
- Compiler-dependent checks (for example `TestInjectOTLPConfig*`, `TestFormal_ServiceNameFormation`, `TestFormal_InvalidIfMissingFallsBackToDefault`, and `TestOTLPEndpointErrorsAreActionableAndSafe`) stay in `pkg/workflow`.
- `specs/otel-observability-spec.md` updates its coverage table so each endpoint, header, and fan-out requirement names the suite that now verifies it.

The compiler still owns the environment and step checks. This decision only changes which package owns the standalone rule tests.

## Alternatives Considered

- **Keep all observability tests in `pkg/workflow`.** Rejected: the rules stay testable only through the compiler, which issue #90927 excludes.
- **Leave the tests in place and only remap the spec coverage table.** Rejected: contributors still could not run the rules without compiling a workflow, which issue #90927 requires.

## Consequences

**Positive**

- The moved rules run in `pkg/workflow/feature/observability` without loading the compiler.
- The moved tests keep their names and assertions, so the set of checked cases is unchanged.
- The specification's coverage table maps each requirement to the suite that verifies it.

**Negative**

- Observability tests are now split across two packages. Contributors must check both suites to see full OTLP coverage.
- The spec coverage table must be kept in sync with test locations whenever tests move again.

This decision was reviewed by the PR author.
