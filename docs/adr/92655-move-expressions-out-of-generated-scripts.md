# ADR-92655: Move expressions out of generated scripts

**Date**: 2026-12-24
**Status**: Draft
**PR**: #92655
**Issue**: #92642

## Context

GitHub Actions substitutes `${{ ... }}` expressions into a step's script text before the script runs. An unexpected character in a substituted value can therefore change what the script does. Issue #92642 gives an example: a step that fetches extra branches writes the checkout folder into its `git` command, and a folder name containing a quote breaks that command.

Generated steps in compiled lock files currently paste author-controlled and runner-derived values directly into script text. Examples in the PR evidence:

- The work queue summary `github-script` step passes `'${{ runner.temp }}/gh-aw-activation/work-queue.snapshot.json'` into JavaScript source. This appears in 91 lock files.
- The Copilot execution step interpolates `${{ github.workspace }}` into `awf` mount arguments.
- The checkout and engine-URL values are also written into generated shell commands.

Constraints from the issue's acceptance criteria:

- No generated shell script, and the work queue JavaScript step, contains an expression. This includes checkout folder, engine address, and service port values.
- Every workflow that compiles today still compiles.
- Each command receives the same values as before. The only exception is a checkout folder whose name contains shell-special characters, which the command now handles correctly.
- A Copilot command set from an expression still runs as a full command, including quoted arguments.
- No new variable exposes a secret to the agent that it could not read before.
- Lock file changes are limited to the listed steps.
- Non-goals: author-written scripts, other JavaScript steps, Windows support, and command behavior.

Related prior decisions in `docs/adr/` cover overlapping expression-to-environment handling: `28998-auto-extract-shell-injection-expressions-into-env-vars.md` and `92168-quote-unquoted-run-step-expression-bindings.md`. This draft did not review them in full.

PR scope, from the PR body and diff: 384 workflows compile, 97 lock files change, and 164 files change overall, including 67 non-lock files.

## Decision

Generated scripts read expression values from environment variables set on the step with `env:`. Shell steps reference them as `"$VAR"`, and JavaScript steps read them from `process.env`. The generated text no longer contains `${{ ... }}` for these values.

This applies only to generated `run:` and `github-script` steps. Author-written scripts and other JavaScript steps are out of scope.

Evidence in the PR:

- The PR body states: "Generated steps now read values from the environment instead of pasting them into shell or JavaScript source."
- The work queue summary step binds `GH_AW_WORK_QUEUE_SNAPSHOT` in `env:` and calls `process.env.GH_AW_WORK_QUEUE_SNAPSHOT`.
- The Copilot execution step binds `GH_AW_LAUNCH_VALUE_0` and `GH_AW_LAUNCH_VALUE_1` to `${{ github.workspace }}`, uses them in the `awf` mount arguments, and unexports them with `export -n` before the command runs.
- `pkg/workflow/shelltext/shelltext.go` adds `ExpressionQuotes`, which records the shell quote around each expression. This lets quoted arguments survive the move to environment variables.

## Alternatives Considered

1. **Keep inline expressions and quote or escape them per context.** This is the current pattern, for example `'${{ runner.temp }}/...'`. It is rejected because escaping must be right for each shell and JavaScript context, and issue #92642 reports a quote-containing folder name that breaks the current form.
2. **Fix only the reported `git` command.** This is rejected because the issue's acceptance criteria require that no generated shell script or the work queue JavaScript step contain an expression. A single-command fix would not meet that.

Both alternatives are inferred from the issue and diff. No discussion record was available to confirm them. The author should confirm or replace them.

## Consequences

Positive:

- Expression values can no longer change the shell or JavaScript text. The checkout folder is one literal value.
- One rule covers the 91 work queue summary steps and the Copilot execution step, so the generated steps follow the same pattern.

Negative:

- 97 lock files change. The next recompile changes these steps once. The issue says behavior is the same, and that must be stated in the user docs.
- Every new environment binding must be checked so no secret becomes readable by the agent. This is an acceptance criterion and is not verified by this draft.
- Checkout folder names with shell-special characters now behave differently. The command uses the same folder as the checkout step, which is the intended fix.
- The diff is large. It deletes 75 lines from `pkg/workflow/engine_helpers.go` and 404 lines across the two `engine_helpers` test files. The draft does not confirm that the behavior moved elsewhere rather than being dropped.
