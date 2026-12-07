# Lean 4 outcome evaluation pilot

This verification-only experiment complements the retained
[TLA+ model](../README.md). It adds no production dependency, does not generate Go
code, and does not migrate any other model.

**Verification status:** Lean installation/execution was denied during authoring.
The [first CI run](https://github.com/github/gh-aw/actions/runs/47765787456)
failed proof compilation because `zeroTouchAccepted` supplied an unused `result`
simplifier argument. That argument is removed without changing the theorem,
acceptance predicate, or audit pins; the corrected proofs, executable,
differential run, and proof-mutation controls remain unverified locally.
TLC's baseline passed with 18,984 generated and 16,272 distinct states, but
`FixtureAgreement` failed: the pre-existing shared projector marked the valid
numeric-string dispatch run ID `"123456"` as missing. That projector defect is
now corrected; neither the fixture expectation nor the check was weakened.

The [latest CI run](https://github.com/github/gh-aw/actions/runs/47769773607)
at `fe3dcc0` passed kernel proofs, all ten axiom audits, repeated executable
classification, the 95 shared expectations, and the complete TLC baseline,
fixtures, and ten controls. The Go differential failed on twelve generated
HTTP-503 cases because the fixture mock incorrectly labeled every HTTP error
`Not Found`, causing production to report deletion. The mock now uses the actual
HTTP status text; production semantics and the Lean contract are unchanged.
After the mock correction, the 95 shared Go cases, two HTTP-error regressions,
all 191 comparisons against the hash-checked retained CI Lean oracle, and six
Node guard tests passed locally. This replays existing CI evidence without
executing Lean locally. The three Lean proof-mutation controls were not reached,
so fresh full verification remains pending. See the
[draft decision record](../../../docs/adr/lean-outcome-verification-pilot.md).

## Boundary and correspondence

`Outcome.lean` implements the snapshot classifier in `OutcomeEvaluation.tla`,
including status, strength, signal, and zero-touch. It uses 17 action-family
constructors, nine baseline statuses, and four strengths. Strings and Booleans
represent already-projected API, actor, time, identity, and retention facts.
Proofs quantify over these facts, not raw GitHub payloads or the Go program.
The abstract `skipped` constructor is retained for baseline comparison; the live
entry point filters those items before evaluation. The newer production
`not_applicable`/adoption pipeline and `set_issue_status` are outside this pilot,
not silently mapped into the old classifier.

The independent `AcceptanceEvidence` predicate specifies both necessary and
sufficient acceptance evidence. It is not defined using `classify`.
`acceptanceIff` is the substantive classification theorem: it rules out unjustified
acceptance **and** an always-unknown/always-rejected implementation.
Other obligations cover primary failure, open creations, strictly post-action
human reviews, primary-404 deletion, and complete zero-touch evidence.
Determinism, exhaustiveness, and mutual exclusivity follow from a total function
returning one typed result; these are useful but comparatively trivial.

`Main.lean` accepts projected JSON records on stdin and emits typed JSON results.
`check.mjs` runs that **same** `classify` definition twice, compares its four fields
with the 95 shared fixture expectations, then supplies Lean-computed results to
the production Go evaluators through `TestOutcomeLeanDifferential`.
An additional 96 deterministic raw-input cases vary PR state, primary errors,
reference availability, effort completeness, human activity, and review
actor/time boundaries: 191 production comparisons in total, spanning the 16
families present in the shared corpus.

The Go test executes native per-action evaluators and normalization through
existing API mocks. It does not reimplement classification. Every case must
match status, strength, signal, and zero-touch. Expected fixture results never
enter Lean input. The TLA+ and Lean runners deliberately share the raw-input
projector in `../check.mjs`; that reduces maintenance but is a common-mode risk.
Go consumes raw inputs independently, and repository-identity projector
regressions are tested separately.

This is a finite differential bridge, **not** a Go refinement proof.
Pagination, timestamp parsing, actor authenticity, arbitrary API histories,
host authorization, normalization outside the corpus, summary aggregation,
telemetry delivery, economics, and later reevaluation remain outside the Lean
proof boundary. TLA+ retains publication, aggregation, scheduling, and
weak-fairness eventual-publication checks that this pilot does not port.

## Reproduce on Linux x64

Use Node 24, the Go version in `go.mod`, `curl`, `sha256sum`, and `unzip`.
From a trusted checkout, install into a fresh absolute directory:

```bash
bash specs/outcomes/lean/install.sh "$TMPDIR/lean-4.24.0"
export LEAN_BIN="$TMPDIR/lean-4.24.0/bin/lean"
node --test specs/outcomes/lean/check.test.mjs
node specs/outcomes/lean/check.mjs "$TMPDIR/outcome-lean-evidence"
```

Preserve provisioned Go caches; when absent, use the `developer` skill's
`$TMPDIR` defaults. Do not reuse a failed installation destination. A missing
tool, download/checksum failure, compilation failure, timeout, missing oracle,
unauthorized axiom, unexpected result, or unfinished run is not a pass.
Never automatically substitute another compiler or weaken an assertion.

`lean-toolchain` records `leanprover/lean4:v4.24.0` for editor/elan users. The
reproducible gate uses the direct verified binary, not an unpinned elan installer
or a PATH-selected compiler. There is no Lake package, package download, Mathlib,
or custom tactic plugin. Proof processes have a 120-second timeout and a
400,000-heartbeat per-command budget. Each run copies source to a new directory
and recompiles its `.olean`; repository build artifacts are never trusted.

The installer verifies publisher asset **303975753**, release `v4.24.0`, with
SHA-256 `8f2ce2aa6de5ede5847a3e9517a930ede3d6954444f44535155da3250ac7f2fc`
before extraction or execution. The digest was independently read from GitHub's
publisher release API on 2026-12-07, not derived from downloaded bytes. The
729,882,304-byte ZIP avoids adding a zstd dependency. GitHub marks this release
non-immutable: replacement must fail closed, not trigger checksum refresh.
Other operating systems/architectures require separately reviewed assets.

For agentic workflows, use the installer in a frontmatter setup step before the
agent starts and expose `LEAN_BIN` through `GITHUB_ENV`. Select a fresh path on the
sandbox-visible mount. Custom verification jobs need their own setup. Installation
does not grant network access, shell tools, or safe outputs. There is intentionally
no new shared workflow import or production-runtime integration in this pilot.

The ordinary read-only `lean-outcomes.yml` CI job performs the guarded Lean run
and the retained TLC checker, and uploads evidence on success or failure. Its
first automatic run produced the failures recorded above; no workflow was
manually dispatched.
It does not add Lean to ordinary Go unit tests or the production CLI.

## Evidence and anti-bypass contract

The runner writes `report.json`, full process logs, projected `facts.jsonl`, the
fresh oracle, and mutated source files. The report includes tool/source/input
hashes, exact commands, exit statuses, durations, audited dependencies, coverage,
and a final verdict. Retain the whole output directory. Token use is explicitly
`null` unless supplied by independent agent-session telemetry; process timing is
not token accounting.

`Audit.lean` checks exact required theorem types and prints their transitive
axiom dependencies. The gate rejects any axiom except Lean's standard
`propext`, `Classical.choice`, and `Quot.sound`. In particular it rejects
`sorryAx`, custom axioms, and native-evaluation proof oracles. Warnings are errors;
a conservative source gate also rejects proof escapes, metaprogramming
commands, and unreviewed imports.

The independently specified acceptance predicate and the theorem-signature
audit have fixed hashes in the verifier. Changing either fails the gate.
Proof-only fixes must not update those pins. Intentional semantic changes require
review of production behavior, the contract, fixture expectations, baseline, and
pins together. No historical evidence is rewritten.

Three live negative controls deliberately accept generic target existence, omit
zero-touch completeness, or omit the human-review condition. Each must fail
during proof checking, not through a parser/setup/timeout error. Node tests also
reject proof escapes, unauthorized/missing axiom audits, weakened contracts,
missing outputs, and reclassified fixture results.

The trusted base is the reviewed verifier, audit/contract pins, CI job, Lean
distribution and kernel, and standard axioms. A PR able to rewrite its own gate
can also rewrite its pins or skip a CI job: source hashing is not a branch-policy
boundary. Require maintainer review and a protected required check before treating
this pilot as an enforcement mechanism. No repository-local script can authorize
its own specification weakening.
