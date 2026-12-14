# Place compiler-owned steps in named job step slots

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88630](https://github.com/github/gh-aw/pull/88630)
- **Issue:** [#88614](https://github.com/github/gh-aw/issues/88614)

## Context

Typed steps added to a job could only be appended after the legacy text fragments in `Job.Steps`. Compiler-owned steps that belong in the middle of a job had no way to name their position. The activation run-info step, which receives the Markdown metadata catalog, is one example.

Before this PR, metadata placement found run info by matching the rendered `id` and `env` lines. Built-in job augmentation may still use its existing step lookup; this decision only makes augmentation preserve named slot positions.

Issue #88614 records the problem. Placement depended on exact YAML formatting, and an authored step that shared the same text could be matched by mistake. The PR's test `TestActivationMetadataUsesCompilerSlotAfterPreSteps` covers this case: an authored step named `Lookalike` with `id: generate_aw_info` and an `env:` block.

Constraints from the issue and PR:

- Lock-file output must stay byte-identical. The PR reports that all 381 repository workflows recompile with no lock-file changes.
- Issue #88614 lists two non-goals: no new custom YAML step printer, and no rewrite of all step builders in one pass.
- Activation metadata chunks must still precede setup steps, with `shell` before `run`, as in existing lock files.

## Decision

Give `Job` explicit named placement slots (`jobStepSlot`). Each slot records a boundary in the legacy `Steps` fragment list (`before`). The run-info slot also records a byte offset for its env entries (`envStart`). Slots are declared during job construction and lowered in emission order.

- `buildActivationJob` declares `activation-run-info` at the index of the run-info step. `generateCreateAwInfo` returns the byte offset where its `env:` entries begin.
- `embedActivationMarkdownMetadata` finds the slot by name (`stepSlot(activationRunInfoSlot)`) and inserts the `GH_AW_INFO_MARKDOWN_METADATA` entry at `envStart`. It does not search YAML.
- Typed steps assigned to a slot go through `lowerStepSlot`, which reuses the existing `actions.LowerStep` and step-conversion path. The graph decodes legacy steps as one YAML sequence so anchors remain available across populated slots, and interleaves typed steps in emission order. Unplaced `Actions.Steps` still append last.
- `insertLegacySteps` shifts later slot offsets whenever legacy fragments are inserted, so slot positions stay correct after pre-step, setup-step, and activation-step insertion.
- The pre-step, setup-step, and activation-step helpers become `Job` methods so they can keep slot offsets consistent.
- Metadata chunks lower directly into a slot at position 0 after job validation. They precede setup steps without changing which steps are inspected by duplicate-name or token scans.
- `actionsContribution()` treats a job with only slot steps as having an Actions contribution, so the typed lowering path runs.
- Slot offsets must be non-decreasing and within range. `jobToActions` returns an error for an invalid offset.

## Alternatives Considered

1. **Keep YAML substring anchors (status quo).** This is the smallest diff, and existing tests keep working. Placement still depends on exact formatting and can match authored steps that share the same text, as issue #88614 records. Each new intermediate compiler-owned step would need its own text anchor.
2. **Make all step builders typed, or add a custom YAML step printer.** This would remove the legacy text fragments. It is a large change across every engine and builder. Issue #88614 lists it as a non-goal, because the byte-identical lock-file requirement is hard to verify in one pass.
3. **Keep just the run-info offset and print chunks as text.** This fixes the immediate anchor lookup, but leaves no way for other typed steps to participate in graph order at an intermediate position.
4. **Named slots over legacy fragments (chosen).** Placement is declared by name when the step is created, and the existing typed lowering and YAML rendering are reused. The cost is that slot offsets must be maintained whenever legacy fragments are inserted.

## Consequences

**Positive:**

- Activation metadata placement no longer searches rendered YAML. An authored step that shares the anchor text, such as `Lookalike`, no longer receives the catalog.
- Compiler-owned steps can be placed at intermediate positions by name, which issue #88614 identifies as the goal for future steps.
- Slot tests cover emission order, aliases spanning a populated slot, and rejection of forward step references.

**Negative:**

- A slot points to a boundary in the legacy fragments. Inserting a legacy fragment before a slot must update its position.
- Run info is still one legacy fragment. Its builder supplies the insertion offset while writing the environment block, without re-reading the emitted text.
- Several package-private helpers changed signature and their tests were updated. Legacy steps remain text fragments, so the goal of avoiding text matching applies only to slot-placed steps.

Verification evidence cited by the PR: all 381 repository workflows recompile with no lock-file changes, and checkout lint exemptions are unchanged.

Reviewed by the PR author, @rabeckett.
