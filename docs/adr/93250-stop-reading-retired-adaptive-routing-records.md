# ADR-93250: Stop reading retired adaptive routing records

- **Status:** Draft
- **Date:** 2026-12-25
- **PR:** #93250
- **Related issue:** #93246

## Context

Adaptive routing history (`state.json` and `runs.jsonl` on the routing history branch) still holds data that nothing writes any more:

- nine diagnostic answers (`observations`) recorded on eval results and run lines;
- observe-mode runs (`mode: "observe"`, `role: "observe"`);
- selection reasons and roles from earlier versions of adaptive routing (`all_suspended`, `share_taken`, `probe_due`, and the `probe` role);
- the retired `unexplained_window.unverified` key, which readers used to fail closed on.

Readers keep special checks for these values, so each change to routing history must also handle formats that no longer matter (issue #93246).

Constraints stated in the issue and PR body:

- every history in today's format must load without a reset, including histories with old rows;
- grades, counts, costs and chosen models must not change;
- an unsupported history must still produce a clear message.

Not inferable from PR evidence: the exact AWF release that sends the four new selection reasons (`lower_effort`, `go_down`, `go_up`, `next_model`). The issue says only that "the next AWF release" will send them.

## Decision

Readers stop supporting retired records and values, and old rows stay in place:

1. Readers no longer fail on the retired `unexplained_window.unverified` key. `hasRetiredUnexplainedUnverified` and its fail-closed checks are removed (`routing_history_contract.cjs`, `routing_history.cjs`, `prepare_routing_history.cjs`, `routing_judge.cjs`).
2. Diagnostic observations are no longer read, rendered or stored in run lines, session evidence, state or the evals summary (`routing_evidence.cjs`, `push_routing_history.cjs`, `render_evals_summary.cjs`). Limit evidence is kept.
3. Observe-mode rows remain in history and are not counted. Status reports no live runs instead of an observe-mode note.
4. Retired selection reasons and the `probe` role are dropped. The reason and role sets in `routing_firewall_paths.cjs` are the single shared source for `model_attribution.cjs`. Every reason in use today, plus the four new reasons, stays accepted.
5. No conversion, deletion or reset of existing history. Unsupported histories keep their existing refusal message.

## Alternatives Considered

1. **Keep reading and validating retired records (status quo).** Keeps the fail-closed guards and full diagnostic output. Cost: every change to routing history keeps handling obsolete formats, which is the problem the issue describes.
2. **Convert or rewrite old history rows into the current format.** Gives a single schema and no skip logic. Cost: a migration writes to the routing history branch and could change grades or counts. The issue rules this out ("No conversion").
3. **Reset or delete history for affected workflows.** Simplest reader code. Cost: loses learned routing state and grades for every workflow. The issue lists this as out of scope.

## Consequences

**Positive**

- Routing readers and writers lose dead branches and retired-key guards, so future history changes touch less code.
- Existing histories keep their learned state, so grades, counts and chosen models do not reset on upgrade.

**Negative**

- Retired rows stay in history permanently. Every reader must keep skipping unknown rows and fields rather than failing on them.
- Diagnostic answers and observe-mode evidence no longer appear in status, the session file or the evals summary, which reduces visibility when debugging older runs.
