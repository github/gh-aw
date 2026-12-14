# Place compiler-owned steps in named job step slots

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88630](https://github.com/github/gh-aw/pull/88630)
- **Issue:** [#88614](https://github.com/github/gh-aw/issues/88614)

## Context

Typed steps added to a job could only be appended after the legacy text fragments in `Job.Steps`. Compiler-owned steps that belong in the middle of a job had no way to name their position. The activation run-info step, which receives the Markdown metadata catalog, is one example.

Before this PR, `embedActivationMarkdownMetadata` located that step by searching the rendered YAML for the substring `        id: generate_aw_info\n        env:\n`. Built-in job augmentation also inserted pre-steps, setup steps, and activation steps by scanning rendered text for step names, such as `name: Stage ambient folders for activation artifact`.

Issue #88614 records the problem. Placement depended on exact YAML formatting, and an authored step that shared the same text could be matched by mistake. The PR's test `TestActivationMetadataUsesCompilerSlotAfterPreSteps` covers this case: an authored step named `Lookalike` with `id: generate_aw_info` and an `env:` block.

Constraints from the issue and PR:

- Lock-file output must stay byte-identical. The PR reports that all 381 repository workflows recompile with no lock-file changes.
- Issue #88614 lists two non-goals: no new custom YAML step printer, and no rewrite of all step builders in one pass.
- Activation metadata chunks must still precede setup steps, with `shell` before `run`, as in existing lock files.

## Decision

Give `Job` explicit named placement slots (`jobStepSlot`). Each slot records a boundary in the legacy `Steps` fragment list (`before`). The run-info slot also records a byte offset for its env entries (`envStart`). Slots are declared during job construction and lowered in emission order.

- `buildActivationJob` declares `activation-run-info` at the index of the run-info step. `generateCreateAwInfo` returns the byte offset where its `env:` entries begin.
- `embedActivationMarkdownMetadata` finds the slot by name (`stepSlot(activationRunInfoSlot)`) and inserts the `GH_AW_INFO_MARKDOWN_METADATA` entry at `envStart`. It does not search YAML.
- Typed steps assigned to a slot go through `lowerStepSlot`, which reuses the existing `actions.LowerStep` and step-conversion path. Each step is inserted at `before`. Unplaced `Actions.Steps` still append last.
- `insertLegacySteps` shifts later slot offsets whenever legacy fragments are inserted, so slot positions stay correct after pre-step, setup-step, and activation-step insertion.
- The pre-step, setup-step, and activation-step helpers become `Job` methods so they can keep slot offsets consistent.
- Metadata chunks use a slot at position 0, so they precede setup steps.
- `actionsContribution()` treats a job with only slot steps as having an Actions contribution, so the typed lowering path runs.
- Slot offsets must be non-decreasing and within range. `jobToActions` returns an error for an invalid offset.

## Alternatives Considered

1. **Keep YAML substring anchors (status quo).** This is the smallest diff, and existing tests keep working. Placement still depends on exact formatting and can match authored steps that share the same text, as issue #88614 records. Each new intermediate compiler-owned step would need its own text anchor.
2. **Make all step builders typed, or add a custom YAML step printer.** This would remove the legacy text fragments. It is a large change across every engine and builder. Issue #88614 lists it as a non-goal, because the byte-identical lock-file requirement is hard to verify in one pass.
3. **Named slots over legacy fragments (chosen).** Placement is declared by name when the step is created, and the existing typed lowering and YAML rendering are reused. The cost is that slot offsets must be maintained whenever legacy fragments are inserted.

## Consequences

**Positive:**

- Activation metadata placement no longer searches rendered YAML. An authored step that shares the anchor text, such as `Lookalike`, no longer receives the catalog.
- Compiler-owned steps can be placed at intermediate positions by name, which issue #88614 identifies as the goal for future steps.
- Slot ordering is covered by unit tests (`TestActionsASTOrderedStepSlots`, `TestActionsASTEmptySlotPreservesLegacyAliases`, `TestActionsASTStepSlotRejectsForwardReference`).

**Negative:**

- `Job` now has two positional mechanisms: legacy fragment indices in `Steps` and slot offsets in `stepSlots`. Every legacy insertion must go through `insertLegacySteps` to keep `before` correct. Direct writes to `Job.Steps` bypass this bookkeeping.
- `envStart` is a byte offset into a rendered step string. It depends on `generateCreateAwInfo` returning the right position. This is compiler-owned, but it is still a formatting-coupled value, and it is protected only by a comment and tests.
- Several package-private helpers changed signature and their tests were updated. Legacy steps remain text fragments, so the goal of avoiding text matching applies only to slot-placed steps.

Verification evidence cited by the PR: all 381 repository workflows recompile with no lock-file changes, and checkout lint exemptions are unchanged.
