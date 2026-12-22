# ADR-91674: Keep agent steps as structured lists until the lock file is written

- **Status:** Draft
- **Date:** 2026-12-22
- **Pull request:** [#91674](https://github.com/github/gh-aw/pull/91674)
- **Related issue:** [#91662](https://github.com/github/gh-aw/issues/91662)

## Context

Agent step sections (`pre-steps`, `steps`, `pre-agent-steps`, `post-steps`) are merged from the main workflow and its imports. Before this change, the merged result was held as YAML text. Several checks then parsed that text again to learn what the steps do, including:

- the checkout-ref warning (`hasCheckoutRefWarningSteps`),
- DIFC proxy detection for `GH_TOKEN` use (`hasPreAgentStepsWithGHToken`),
- checkout detection (`ContainsCheckout`),
- dry-run validation of pre-steps and pre-agent-steps,
- package collection and dependency checks.

Proxy routing (`injectProxyEnvIntoCustomSteps`) also parsed and re-serialized YAML. Per the diff, this change removes 24 YAML unmarshal/marshal call sites and adds 5.

The forces are:

- Checks and the lock-file writer could disagree about what a step does, because each re-read the same text independently.
- A malformed step in an import was hard to attribute to its source file and section.
- Lock files must stay byte-identical, including pinned version comments, quoting, multi-line scripts, and Windows runners.

Issue #91662 sets the acceptance criteria: after merge, no check or job parses agent step text; an unreadable step is reported once, at merge time, naming its section and file; lock files are unchanged; and a present but empty section still counts as present.

## Decision

Store the merged agent step sections as structured lists instead of YAML strings.

- `WorkflowData.PreSteps`, `Steps`, `PreAgentSteps`, and `PostSteps` hold `stepList` values (an alias of `model.StepList`), which are lists of merged step maps.
- A nil list means the section is absent. An empty list means it is declared.
- Checks read the structured lists directly, through `AgentStepSections()` and `AgentJobSteps()`.
- The job writer renders YAML only when it writes the job. It applies job-local adjustments at that point: the sandboxed AWF install step, the sandboxed step index environment variable, generated checkout IDs, and DIFC proxy environment routing.
- Job-local adjustments build new step values and do not change the author's merged steps. `injectProxyEnvIntoCustomSteps` clones each step before merging proxy variables.
- The position of the sandboxed AWF install is recorded in `SandboxedInstallSection`, not found by searching text.

Not inferable from PR evidence: the design discussion that led to this option. The alternatives below are inferred from the issue text and the diff.

## Alternatives Considered

1. **Keep YAML strings and re-parse in each check.** This is the status quo. It repeats parsing work and lets checks drift from the writer. Rejected.
2. **Keep YAML strings and add a parsed cache beside them.** This keeps two representations that must stay in sync, and a stale cache could still disagree with the writer. Rejected.
3. **Store structured steps and render YAML at write time.** Chosen. Checks and the writer read one list, and parse errors are reported once with section and file.
4. **Move triggers, runners, environment variables, and custom jobs to structured storage in the same change.** Rejected. The issue lists these as non-goals, and bundling them would enlarge the risk of a change that must leave lock files unchanged.

## Consequences

**Positive**

- Checks and the lock-file writer read the same list, so what the gate inspects is what gets written.
- Parsing happens once, when steps are merged. Errors name the section and the source file.
- Removes 24 YAML parse/marshal call sites. Checks such as the checkout-ref warning and DIFC proxy detection become list inspections.

**Negative**

- This is a broad change: 80 files, with about 950 business-logic lines added. Many test fixtures move to a `testSteps` helper. The PR states that all 383 repository workflows compile with no lock-file changes. That check is the main evidence of rendering parity, and it is not repeated here.
- Public Go fields and functions change type, for example `ContainsCheckout(model.StepList)`. Callers that used string fields must migrate. `pkg/workflow/README.md` documents the new ownership and timing.
- Exact rendering (quoting, version comments, multi-line scripts) now depends entirely on the renderer. Regressions there would show up only in lock-file diffs.
