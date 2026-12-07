---
description: Prove pure classification and algebraic properties with the pinned Lean 4 pilot and verify production correspondence.
---

# Lean 4

Read the shared rules in `.github/aw/formal-methods.md` first.

Use Lean 4 for classification, algebra, and unbounded predicates. Complement,
do not replace, TLA+ for outcomes: Lean covers pure classification; TLA+ retains
publication, aggregation, and scheduling. This recommendation is provisional:
Lean execution was denied. Before selecting Lean, read
`specs/outcomes/lean/README.md` and `docs/adr/lean-outcome-verification-pilot.md`
for boundaries, guards, unverified results, and second-pilot criteria.
Do not migrate other models.

## Tooling

Use `specs/outcomes/lean/install.sh` to install the checksum-pinned Linux x64
Lean 4.24.0 bundle into a fresh absolute directory, then set `LEAN_BIN` and run
`node specs/outcomes/lean/check.mjs OUTPUT_DIRECTORY`. Read its README before
installation. Setup must run before the agent; custom jobs need separate setup.
The TLA+ import does not install Lean. Keep Lean out of production dependencies
and do not install unpinned elan, Mathlib, or plugins.

## Establish the model

- Read the executable definition, independent evidence predicate,
  theorem-signature audit, differential adapter, and guard tests.
- Trace both necessary and sufficient evidence to production; a theorem about a
  weakened predicate or an always-unknown classifier is not conformance.

## Preserve and report evidence

- Passes require a fresh kernel build, every required exact theorem type, closed
  transitive axiom audit, complete differential results, and expected
  proof-mutation failures.
- Reject `sorry`/`sorryAx`, custom axioms, native proof oracles, unreviewed
  imports, and changed contract/audit pins. A self-modifiable CI script is not an
  authorization boundary.
- Record Lean/tool/input hashes, commands, verdicts, logs, and timings.
  Distinguish type-derived determinism, exhaustiveness, and mutual exclusivity
  from substantive invariants, and finite differential evidence from a
  production refinement proof.
