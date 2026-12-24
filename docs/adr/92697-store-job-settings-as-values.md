# ADR-92697: Store job settings as values

- **Status:** Draft
- **Date:** 2026-12-24
- **PR:** #92697
- **Linked issue:** #92679

## Context

Several job settings (runner, environment, container, services, concurrency, and time limits) are held as ready-made YAML text. For example, a job's runner is stored as the text `runs-on: ubuntu-latest`, so code that needs the runner must take that text apart again. The compiler writes the workflow at the end, so the YAML text is only needed for output.

Forces in play:

- All 384 generated workflows must compile byte-for-byte unchanged (stated in the PR body).
- Text, list, and object author forms accepted today must keep working.
- Author values containing `#`, `:`, or versions such as `1.10` must be written safely.
- The step-YAML linter keeps exception lists (`pkg/linters/stepyaml/jobs.txt` and `steps.txt`) for job-setting code that renders YAML text.

Not verified from the diff: whether `defaults`, `strategy`, and `snapshot` (named in the issue) are converted in this PR.

## Decision

Store job settings as Go values (`any`: strings, lists, or maps as authored) on the job model. Render them to YAML once, when the compiler writes the workflow, using a single encoder that applies the quoting rules. Remove the text round-trips, such as `formatRunsOnSnippetForInlineValue`, the `timeout-minutes:` prefix stripping in `agentic_engine.go`, and the YAML unmarshal and marshal in `buildActivationEnvironment`, along with the matching step-check exceptions.

## Alternatives Considered

These alternatives are inferred from the diff and the issue. The author should confirm them.

1. **Keep YAML text and parse it where needed (status quo).** Rejected: every reader must re-parse the text, prefix rules drift (for example, `timeout-minutes:` handling), and linter exceptions accumulate.
2. **Give each setting a dedicated typed struct** (for example, a runner type with string, list, and object variants). Not chosen: it gives stronger typing, but it needs a larger model change and new public types for each setting, and the issue asks only to store the settings as values.

## Consequences

Positive:

- Readers get the runner, environment, and container as values. For example, `resolveCentralSlashRunsOn` now counts runner values directly through `centralRunnerValue`.
- Fewer text round-trips and prefix-stripping rules, and a shorter linter exception list.
- Generated lock output is unchanged, so the risk of rendering regressions is contained.

Negative:

- `any` fields lose compile-time checks. Readers need type assertions (for example, `ctx.data.Environment.(map[string]any)`), and a wrong type surfaces only at runtime.
- Rendering now depends on one encoder's quoting rules, so generated-output diffs are the main safety net.
- Wide churn: 141 files are touched, and many test expectations move from YAML strings to values.
