# Outcome evaluation: executable TLA+ specification

A narrowly scoped [Lean 4 pilot](lean/README.md) adds an executable snapshot
classifier, proof obligations, and a production differential harness. The TLA+
module and configuration remain unchanged as the baseline; Lean is not a
replacement for their publication, aggregation, or temporal checks. Lean
verification has since passed, as recorded in the
[Lean pilot report](lean/README.md). The latest CI run
[47773908697](https://github.com/github/gh-aw/actions/runs/47773908697)
predates these review changes, so CI must verify the updated revision separately.

`OutcomeEvaluation.tla` specifies snapshot-based outcome classification and its
typed reporting contract. `OutcomeEvaluation.cfg` checks a finite abstraction of
the Go CLI evidence rules, including creation, engagement, close provenance,
retained changes, review attribution, milestone identity, pushed-commit ancestry,
agent assignment, dispatch, unsupported types, and generic fallback.

## Model and assumptions

One evidence record is chosen nondeterministically. Historical abstract Go and JavaScript
evaluators compute in either order, then publish their typed results and count
each status. There are six phases and two evaluator identities; the count vector
represents two observations of the same action, not two production actions.
Evidence is immutable during this evaluation. `WF_vars(Next)` excludes indefinite
stuttering before publication; it is an assumption, not a guarantee about the
scheduling of later CLI evaluations. These model identities do not imply two
production evaluators; `gh aw logs --adoption` is the live evaluation entry point.

The finite universe has **2,712 distinct evidence records**. Each action family
varies relevant state, missing/available execution evidence, API success/failure,
reference availability, actor provenance, time eligibility, or retention.
PR effort additionally varies completeness, human activity, and timestamp
validity. Actors, timestamps, snapshots, reviews, and SHAs are abstracted into
facts rather than unbounded concrete strings, histories, or API pages.

`Classify` is the normative classifier. `Evaluate` normally delegates to it for
both abstract engines; the `Bug` constant enables deliberate deviations.
`RuntimeParity` alone therefore does not prove that native runtimes agree.
`AcceptanceEvidence` checks refinement to the normative classifier; independent
invariants also constrain the evidence that can justify acceptance.

| Invariant or property | Requirement |
|---|---|
| `TypeOK` | Valid phase, status, strength, and zero-touch flag |
| `PrimaryFailureCannotAccept` | Primary API failure cannot justify acceptance |
| `AcceptanceEvidence` | Accepted results require normative action-specific evidence |
| `ExecutionAttributionRequired` | Identity-sensitive actions require recorded, matched execution evidence |
| `ReviewRequiresPostActionHuman` | Ready-for-review acceptance requires a strictly post-action visible non-bot review |
| `OpenCreationsPending` | Open PR/issue creation is pending, not accepted through existence or engagement |
| `DeletionRequiresPrimary404` | Deleted signal requires a primary-object 404 |
| `ZeroTouchRequiresCompleteEvidence` | Accepted PR plus valid action time, complete effort evidence, and no human activity |
| `RuntimeParity` | Both abstract engines return identical typed results |
| `TypedExportPreserved` | Publication does not reinterpret result, strength, signal, or zero-touch |
| `SummaryReconciles` | All statuses, including unknown/errors/lifecycle/skipped, are counted exactly |
| `FixtureAgreement` | Input projections classify to the shared fixture's expected typed result |
| `EventuallyPublished` | Publication and aggregation eventually finish under weak fairness |

## Verify

Follow these operations in order:

1. Provide Node.js, a working Java runtime, and the official
   [TLA+ Tools v1.7.4 JAR](https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar).
   The checker rejects any other SHA-256:
   `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`.
   It does not download tools or install dependencies.
2. From the repository root, run the checker and retain its output:

   ```sh
   JAVA_BIN=/path/to/java TLA2TOOLS_JAR=/path/to/tla2tools.jar \
     node specs/outcomes/check.mjs /path/to/verification-output
   ```

3. Confirm the baseline and fixture verdicts and all named negative controls
   against the bounds below. Keep the report directory as run-level evidence.

Omit the output argument to use a new temporary directory. Each TLC process is
limited to two workers, 1 GiB heap, seed 1, and 60 seconds. Successful positive
runs require exit zero, TLC's exhaustive-success verdict, and an empty remaining
state queue. Each negative control requires exit 12 and its exact named invariant
violation; syntax errors, timeouts, and unrelated failures do not count.

The output contains configs, generated fixture module, raw logs, input
projections, and `report.json` with source/tool/fixture/projection hashes, command
arguments, state counts, Java version, and verdicts. Retain that directory for
run-level evidence; generated artifacts are not source files.

## Verification after dispatch-ID projection correction (2026-12-07)

The checker now normalizes numeric-string dispatch run IDs with the same parser
used for other execution identities and queries the normalized numeric endpoint.
Numeric IDs preserve production's inclusive `2^53` bound; strings must be positive
safe integers. Malformed, fractional, and out-of-range IDs remain missing
execution evidence. No fixture expectations, model rules, or invariants changed.

TLC 2.19 from the checksum-verified v1.7.4 JAR passed using the available
Temurin 27.0.1.1 runtime (`--jar-only` installation). This does not validate CI's
separately pinned JRE 21 installation.

| Model | Current exhaustive result |
|---|---|
| Baseline | 18,984 generated states, 16,272 distinct states, zero queued states |
| Shared fixtures | All 95 cases; 455 generated states, 390 distinct states, zero queued states |

All ten negative controls below produced exit 12 and their required named
invariant violations. Thirteen Node guard/projector tests passed in
[`lean/check.test.mjs`](lean/check.test.mjs), including normalized endpoint
selection, malformed IDs, and numeric-versus-string boundary regressions.
Complete configs, source/tool/input hashes, commands, exit statuses, and logs
are retained in the run-level report. These are finite checks, not a Go refinement
proof; Lean verification is reported above.

## Historical bounds and controls

The following are the last recorded TLC 2.19 results (official v1.7.4
distribution) before the dispatch-ID correction. TLC was not rerun then because
`TLA2TOOLS_JAR` was not configured. The shared corpus now contains 95 cases,
all projected by `check.mjs`; TLA+ verification was pending at that time.
The controls column identifies what each positive run is paired with; mutation
controls must fail with the exact invariant named below.

| Model | Exhaustive bound | Controls |
|---|---|---|
| Baseline | 18,984 generated states, 16,272 distinct states, depth 5, zero queued states | Ten deliberate defects below check acceptance evidence, delivery/deletion, attribution, publication, and summary invariants. |
| Shared fixtures | 95 cases in the current corpus; the last recorded run covered 77 cases and had 420 generated states, 360 distinct states, and zero queued states | `FixtureAgreement` checks each case's expected typed result. Equal projected records collapse into the same initial state. |

These are reproducible finite bounds, not a proof over arbitrary inputs.

In the last recorded run, all ten negative controls produced their required
invariant counterexamples. That update did not rerun them; the current rerun is
recorded separately above.

| Deliberate defect | Required invariant violation |
|---|---|
| Target existence accepted | `AcceptanceEvidence` |
| Open issue bot activity accepted | `OpenCreationsPending` |
| Merged push without execution identity accepted | `AcceptanceEvidence` |
| Supplementary API failure treated as deletion | `DeletionRequiresPrimary404` |
| Incomplete effort evidence marked zero-touch | `ZeroTouchRequiresCompleteEvidence` |
| Typed result reinterpreted on publication | `TypedExportPreserved` |
| Unknown results omitted from summary | `SummaryReconciles` |
| Submitted review borrows an unrelated review ID | `ExecutionAttributionRequired` |
| Team review assumed attributable without membership proof | `ExecutionAttributionRequired` |
| Review at/before action boundary accepted | `ReviewRequiresPostActionHuman` |

## Connection to runtime behavior and limits

`check.mjs` independently projects raw inputs from
`pkg/cli/testdata/outcome_conformance.json` into model facts. It never derives
facts from expected results and rejects unmapped fixture types. Expectations are
checked by TLC, including status, evidence strength, signal, and zero-touch.
The Go CLI executes the current corpus through its conformance test:

```sh
go test ./pkg/cli -run '^TestOutcomeConformance$' -count=1
```

Fixture agreement is an example-based bridge, not a refinement proof of the
adapter, native evaluators, or every API payload. The model does not prove
pagination completeness, string normalization, actor authenticity, timestamp
parsing, merge ancestry returned by GitHub, transport persistence, later CLI
reevaluation, or economic/AIC attribution. It also does not prove unbounded
multi-action aggregation or telemetry delivery. No TLAPS, F*, or Z3 proof is
claimed.

The checker now reads the corpus's `adoption_status` expectation field and
projects agent-linked PRs using their recorded repository identity, rather than
a same-number local PR. These adapter corrections are covered by the pilot's
Node tests; they do not change the normative TLA+ classifier or its bounds.
The dispatch-ID correction and current TLC fixture results are recorded above.

## Last synced with implementation (2026-12-05)

- **Go evaluators and tests:** `pkg/cli/outcome_evaluation.go`,
  `pkg/cli/outcome_eval.go`, the per-action `pkg/cli/outcome_eval_*.go`
  evaluators, `pkg/cli/outcome_conformance_test.go`, and
  `pkg/cli/outcome_eval_formal_test.go`.
- **Shared conformance input:** `pkg/cli/testdata/outcome_conformance.json`,
  projected by `check.mjs` and consumed by the Go conformance test.
- **TLA+:** `specs/outcomes/OutcomeEvaluation.tla` and
  `specs/outcomes/OutcomeEvaluation.cfg`.
- **Checker:** `specs/outcomes/check.mjs`.
