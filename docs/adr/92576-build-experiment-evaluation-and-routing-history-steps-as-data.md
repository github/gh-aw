# ADR-92576: Build Experiment, Evaluation and Routing History Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92576, issue #92567, ADR-92459, ADR-92511

## Context

The experiment, evaluation, and adaptive routing history jobs each build their steps as hand-written YAML text. Each job downloads results, runs a script, and saves state, and the same shared steps are repeated with their own quoting and indentation. Values such as experiment variant names containing apostrophes and evaluation questions containing line breaks are written directly into that YAML text.

Issue #92567 asks that these steps be built from named fields, that every value be written safely, that each job read and save the same state under the same conditions, and that the step and scope exceptions for this code be removed. The issue also requires lock files to stay byte-for-byte unchanged. This gate did not verify that requirement.

## Decision

Build the experiment, evaluation, and adaptive routing history steps with the shared `actions` step types. Each job passes its own named values (workflow ID, experiment source, routing settings, evaluation inputs) to the builders, and the renderer owns quoting, field order, and `env` / `with` layout. The change:

- replaces the text builders in `compiler_experiments.go`, `compiler_experiments_broker.go`, `evals_job.go`, `evals_steps.go`, and `adaptive_routing.go` with functions that return `actions.Step` values;
- passes each builder only the settings and workflow sections it uses, for example `generateExperimentSteps(refs, experiments, experimentSource{...})`;
- removes the matching entries from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.

The jobs are not merged. Job conditions, state keys, artifact names, and experiment, evaluation, and routing decisions are unchanged.

## Alternatives Considered

- **Keep the text builders and add more lint exceptions.** This needs no new types, but each builder keeps its own quoting and indentation, and the exception lists keep growing. Rejected because the quoting risk stays.
- **Use one generic YAML template with string substitution.** This reduces duplication, but substituted values still land in the YAML as raw text, so the quoting risk stays. Rejected.
- **Merge the experiment and evaluation jobs into one step list.** This removes more duplication, but it changes job structure and state handling, which issue #92567 excludes. Rejected for this change.

## Consequences

Positive:
- Experiment names, evaluation questions, models, and routing settings are escaped by one renderer instead of by each builder.
- The exception entries for this code are removed from both lint lists.

Negative:
- Structured and legacy step output coexist until the remaining setup and prompt steps are converted, so tests must cover both forms.
- A missing or misnamed field is caught by rendered-output tests, not by the type system alone, so those tests must check each environment value.

Not verified by this gate: that recompiled lock files and warnings are byte-for-byte unchanged, as issue #92567 requires.

Drafted by the Design Decision Gate from PR evidence. The PR author must review and complete this draft before merge.
