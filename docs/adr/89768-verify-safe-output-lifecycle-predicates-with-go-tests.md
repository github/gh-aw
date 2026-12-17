# Verify safe-output lifecycle predicates with Go unit tests

- **Status:** Draft
- **Deciders:** Not recorded in PR evidence. The PR was opened by the Daily Formal Spec Verifier workflow; a human owner must confirm.
- **Date:** 2026-12-17
- **PR:** [#89768](https://github.com/github/gh-aw/pull/89768)

## Context

`specs/safe-output-lifecycle.md` states the delivery, adoption-registry, and merge/survival rules for safe outputs as `MUST` statements. The implementation is in `pkg/lifecycle`.

Existing tests in `pkg/lifecycle/lifecycle_test.go` and `pkg/lifecycle/spec_test.go` cover related behavior. The PR states that several rules are not explicit in those tests:

- identity stability across snapshots, with distinct invocations and run attempts kept distinct
- separation of delivery event time from observation time
- exact HTTPS target binding to the execution host
- fail-closed handling of unknown and non-value-eligible output types
- fallback-delivery acceptance limits
- API-failure handling that does not fabricate reversal
- reversal preconditions, replay monotonicity, equal-clock conflicts, and observation ordering

These rules are per-operation invariants over one record or a pair of records. They are not temporal or concurrency properties. The repository has no existing TLA+ or Koka models under `specs/` or `pkg/lifecycle/`.

## Decision

Encode predicates P1–P11 from the spec as deterministic, finite Go unit tests in `pkg/lifecycle/safe_output_lifecycle_formal_test.go`. The tests call the exported `Delivered`, `Observe`, `Merge`, and `RuleFor` functions. Each predicate maps to one `TestFormal*` function and runs under the existing `go test ./pkg/lifecycle` command. No executable TLA+ or Koka model is added.

## Alternatives Considered

- **Executable TLA+ model checked with TLC.** A model checker can explore interleavings and temporal properties. The spec's rules are per-operation, so a model would add coverage these rules do not need. It would also be a second statement of the lifecycle that must stay in sync with `pkg/lifecycle`.
- **Koka model.** It has the same trade-off as TLA+: a second language and a second model to maintain, with no additional coverage for per-operation rules.
- **Rely on the existing tests in `lifecycle_test.go` and `spec_test.go`.** This has the lowest cost. However, several spec rules are not stated explicitly, so a regression in them could pass unnoticed.

## Consequences

Positive:

- The checks run in the existing `go test ./pkg/lifecycle` path with no new tooling.
- Each predicate has a named test, so a failure identifies the violated spec rule.
- Rules that were previously unstated, such as API-failure reversal handling, equal-clock conflicts, and replay monotonicity, are now asserted explicitly.

Negative:

- The tests are example-based. They check chosen inputs and do not prove the predicates for all inputs or interleavings.
- The predicate list is maintained by hand. If the spec changes and the tests are not updated, they can drift silently.
- The Go test file restates part of the spec, so spec and test changes must be reviewed together.
