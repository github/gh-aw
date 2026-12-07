# Trial Lean 4 alongside TLA+ for outcome evaluation

Date: 2026-12-07

Status: Proposed; local verification passed, review-fix CI pending

## Context

Outcome evaluation has a small deterministic snapshot decision core inside a
larger API-backed reporting pipeline. The existing TLA+ model combines the
classifier with two historical abstract evaluator identities, publication,
aggregation, and weak-fairness eventual publication. Both identities normally
call the same normative classifier: `RuntimeParity` is not evidence that two
production programs agree. Current production evaluation is Go.

The baseline explores 2,712 abstract records. Its last recorded exhaustive run
had 18,984 generated states, 16,272 distinct states, depth five, and zero queued
states. Those are historical bounds, not results from this change. At the time
this ADR was first drafted, the 95-fixture corpus and ten negative controls had
pending revalidation.
The existing Go formal tests are executable behavioral tests; formal notation
in earlier ADRs is not a kernel-checked proof.

The experiment asks whether agents can maintain executable classification
proofs with Lean without replacing production code or losing TLA+'s protocol
checks. It deliberately does not migrate other specifications.

## Decision

Trial **Lean 4 as a complement**, not a replacement, for outcome evaluation.
Keep `OutcomeEvaluation.tla` and its configuration unchanged. Add a standard-
library-only Lean classifier, seven behavioral theorem obligations, a pinned
kernel equality check for the acceptance predicate, an axiom audit, and a
differential harness that runs the production Go evaluators.
Use direct checksum-pinned Lean 4.24.0 tooling; add no production runtime,
generated Go classifier, Mathlib dependency, or new agent workflow.

This remains a proposed experiment, not authorization to make Lean a required
repository-wide gate. The current review changes passed local pinned Lean proof
checking, the differential harness, proof-mutation controls, and the retained
TLC suite. The latest GitHub Actions run predates these review changes; a new CI
result is still required. Earlier authoring-time tool-access limitations are
historical, not the current verification state.

## Pilot design and guarantees

The Lean function returns exactly one status/strength/signal/zero-touch record.
Determinism, exhaustiveness, and mutual exclusivity are guaranteed by totality
and the finite `Status` type, so the pilot does not spend theorem obligations on
these type-derived properties. The independent acceptance predicate captures
action-specific evidence; its equivalence theorem prevents both unjustified
acceptance and an always-unknown classifier. The pinned audit also proves that
the resolved predicate is definitionally equal to the reviewed predicate body.
Further obligations cover primary failures, open creations, strictly
post-action human reviews, primary-404 deletion, complete zero-touch evidence,
and zero-touch acceptance.
Proofs quantify over abstract Boolean and string facts, not concrete API
payloads or the Go program.

The Lean executable uses the definition under proof. Its results must match all
four fields of 95 shared expected records and then serve as the oracle for Go.
Another 96 reproducible raw-input cases vary creation evidence and review
actor/time boundaries, giving 191 intended production comparisons across the
16 families represented in the shared corpus. Duplicate Lean executions must
produce identical output. Ordinary Go tests do not require Lean; the dedicated
gate supplies the fresh oracle and fails on missing/incomplete results.

Lean and TLA+ share the raw-input fact projector, while Go independently consumes
the original payloads. This avoids maintaining a third adapter but creates a
common-mode Lean/TLA+ risk. Inspection exposed two existing correspondence
problems: the checker read `outcome_status` rather than the corpus's
`adoption_status`, and agent assignment borrowed a same-number local PR instead
of the recorded repository. The pilot corrects these adapter defects and tests
repository identity without altering production semantics or the baseline model.

The bridge is finite testing, not a formal refinement proof. Neither model
proves actor authenticity, arbitrary timestamp normalization, complete API
pagination, arbitrary review histories, host authorization, or the live adoption
pipeline. Lean does not port TLA+'s export, summary, or eventual-publication
properties. The baseline `skipped` constructor is not a live action evaluator;
newer adoption statuses and `set_issue_status` remain outside this classifier
pilot. Those limits must accompany every success report.

## Anti-bypass policy

Fresh source copies and `.olean` builds prevent stale-artifact success.
Warnings are errors. The gate checks fixed hashes for the independent acceptance
contract and exact-signature audit, requires all seven behavioral theorems and
the pinned predicate-equality theorem, and permits
only `propext`, `Classical.choice`, and `Quot.sound` in their transitive axiom
closures. It rejects `sorryAx`, custom axioms, native proof oracles, proof escapes,
and unreviewed imports or metaprogramming. Three deliberately broken classifiers
must fail during proof checking; syntax errors and timeouts are not controls.
Separate Node tests exercise specification weakening and missing/reclassified
outputs without requiring Lean.

Intentional semantic changes require coordinated review of production,
contracts, expectations, baseline, and pins. Agents must not refresh pins or
weaken hypotheses to obtain a green run. The reviewed verifier/CI configuration,
Lean kernel/distribution, and allowed standard axioms form the trust boundary.
A malicious PR can rewrite its own verifier: hashes inside that PR cannot
authorize themselves. Maintainer review and protected required checks are
prerequisites for using this as an enforcement mechanism.

## Agentic development evaluation

| Dimension | Evidence from this authoring attempt | Interpretation |
|---|---|---|
| Proof complexity | Seven behavioral obligations; determinism, exhaustiveness, and mutual exclusivity are derived from the `Status` type; substantive proofs use `simp`/`grind`, without external libraries | One local kernel run passed; repeatability and maintenance cost need further measurement |
| Token consumption | Agent-session token/billing telemetry was not exposed; report field is `null` | No numerical token saving, Lean/TLA+ ratio, or cost claim is justified; source size is not consumed tokens |
| Verification time | One local Lean/TLC run completed; per-process timing is retained in the Lean report | One run does not support a comparative speed claim |
| Installation overhead | Publisher ZIP is 729,882,304 bytes; Linux x64 only; no zstd/Lake/Mathlib installation | Large cold download and disk overhead despite a small model; archive extracted size and install duration unmeasured |
| Maintenance | One classifier, one independent acceptance predicate, exact-signature audit, adapter, Go bridge, negative controls, installer and scoped CI | More review obligations than TLC-only; shared adapter reduces duplication but introduces correlated failures |
| Guarantees | Intended universal abstract-classifier proofs versus historical finite TLC state exploration | Lean can strengthen pure decision claims; TLA+ retains order/fairness/protocol checks; neither proves the Go/API implementation through fixture agreement |
| Feedback quality | Static guard tests found no bypass in their exercised controls; source review found expectation-field and repository-identity projector defects | Concrete adapter findings, not evidence that Lean itself discovered defects |

Initial authoring state (superseded by the review-follow-up evidence below):
Lean installation was denied before startup; the Lean-dependent test was not
executed. The focused Go command did not terminate cleanly, and the final
repository gate was unfinished. Those setup/publication blockers are separate
from mathematical counterexamples and did not provide a verification result.

On 2026-12-07, the dispatch-ID projector was corrected to accept production's
numeric-string run IDs and normalize their API endpoint, while retaining
malformed-ID rejection and the distinct numeric/string upper bounds. The
unchanged TLC model passed the 95-case fixture corpus (455 generated/390
distinct states, zero queued), the baseline (18,984 generated/16,272 distinct,
zero queued), and all ten named negative controls. Six Node guard/projector
tests passed. The run used the checksum-verified v1.7.4 JAR with available
Temurin 27.0.1.1, not CI's separately pinned JRE 21. This resolves the previously
identified TLC fixture blocker. Lean kernel/differential verification was still
unconfirmed at that point; the historical record is not rewritten.

The subsequent [CI run 47768610842](https://github.com/github/gh-aw/actions/runs/47768610842)
at revision `6a5f897cc340a1e4fea123e8b3a0a740b2d491ed` completed kernel
proof checking, all ten axiom audits, and both executable classifications with
exit zero. Comparison then failed on the captured string dispatch run ID;
TLC failed `FixtureAgreement` for the same pre-existing projector defect.
The Go differential and three Lean proof-mutation controls were not reached.
After the projector correction, six Node tests and the complete TLC baseline,
95 fixtures, and ten controls passed locally again. Full Lean verification of
the corrected revision remained pending at that point; local Lean execution had
not yet been retried.

The [next CI run 47769773607](https://github.com/github/gh-aw/actions/runs/47769773607)
at `fe3dcc0ca0079383ef86c612b23193272b31464d` passed kernel proofs, all ten axiom
audits, both executable classifications, and the 95 shared expectations. Its
retained TLC report verified the baseline, 95 fixtures, and ten controls using
the pinned JRE 21. The Go differential failed on twelve generated cases with
primary HTTP 503: Lean returned `error/weak/evaluation_error`, while Go returned
`rejected/strong/deleted`. The inherited fixture mock formatted every status as
`HTTP <status> Not Found`; the pilot's new 503 coverage exposed that false
deletion signal. The mock is corrected to use the actual HTTP status text, with
focused 404/deletion and 503/error regression cases. Production evaluators,
fixture expectations, theorem signatures, independent acceptance predicate,
audit pins, and controls are unchanged. The three Lean proof-mutation controls
were not reached in this CI run. After correcting the mock, the 95 shared Go
cases, two HTTP-error regressions, and all 191 comparisons against that run's
retained Lean oracle passed locally, as did all six Node guard tests. The oracle
and unchanged proof, audit, executable, checker, projector, and fixture sources
match the retained CI hashes. This was a replay of CI evidence, not a fresh local
Lean run; no successful full Lean verdict was claimed for that revision.

## Review-follow-up verification

On 2026-12-07, the current review changes passed a fresh local run using the
checksum-verified Lean 4.24.0 installation and Go 1.27.4. Kernel compilation,
all eight axiom audits (seven behavioral theorems plus the reviewed-predicate
equality), repeated classification, 95 shared and 96 generated Go comparisons,
and all three proof-mutation controls passed. The report records hashes for the
Go toolchain inputs, including evaluator sources, fixture inputs, and the
fixture-count specification.

Nine Node guard/projector tests and focused Go conformance/API-error tests also
passed. The retained TLC checker passed its baseline (18,984 generated/16,272
distinct states), all 95 fixtures (455 generated/390 distinct states), and all
ten negative controls. The `make merge-main` build/recompile steps succeeded.
The full final `make agent-report-progress` gate and CodeQL review are still
pending; the latest GitHub Actions run predates these review changes. No
comparative performance or token-use claim is made.

Before accepting the experiment, retain both runners' reports and complete logs
for the same revision. Require fresh kernel checking, eight exact theorem audits,
191 native Go comparisons, three proof-mutation failures, current TLC baseline/
fixture verdicts, and all ten TLC controls. Record cold installation, cold proof,
warm proof, differential, and baseline times separately; the Lean report already
records individual process durations. Collect real agent token telemetry with
the same task, model/inference, context, and success criteria for each approach;
use repeated runs rather than a single guessed token count. Do not rewrite the
historical baseline results.

## Daily AI Credits as a second pilot

Daily AI Credits is appropriate **only for a second pure-decision slice after
this pilot passes**, not as a whole-system Lean migration.
`CancelledRerunAccounting.tla` has a bounded decision table over outcome, current
producer, prior producer, and accounting completeness. A next experiment could
prove current-producer precedence, no carried usage without a unique verified
prior producer, cancellation eligibility, missing-accounting rejection, and
exact/nonnegative contribution arithmetic over a clearly defined input type.
Correspondence would target `daily_aic_component_coverage.cjs` and its existing
boundary tests, not provider billing.

Keep `DailyAICGuardrail.tla` for pagination, quota deferrals, freshness/attempt
identity, retry ordering, fail-open policy, and progress assumptions. A pure
sum proof cannot prove a complete trusted artifact listing, concurrent budget
reservations, or billing accuracy. The second pilot should use exact integer or
rational units and explicitly bridge JavaScript number bounds/rounding. Its
admission condition is measured proof/differential success and acceptable
maintenance cost here. No Daily AIC files change in this PR.

## Alternatives and consequences

Keeping only TLA+ avoids a new proof language and download, but leaves pure
classification evidence bounded and implementation correspondence example-based.
Replacing TLA+ loses already-modeled temporal/publication coverage and is rejected.
A full Go refinement proof would provide stronger correspondence but is far
outside the narrow pilot and has substantially larger parsing/API obligations.

The complement approach keeps both kinds of guarantees explicit and makes
agent verification reproducible and fail-closed. Its costs are duplicate semantic
review, a large pinned distribution, additional CI time, and the risk of mistaking
abstract proofs for production guarantees. Until permission and verification
evidence are available, the outcome is a reviewable experimental scaffold, not a
completed formal-verification result.
