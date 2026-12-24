# ADR-92830: Rewrite Windows Steps Through Their Fields

**Date**: 2026-12-24
**Status**: Draft
**Deciders**: @rabeckett (PR author)
**Pull Request**: #92830
**Related Issue**: #92635

## Context

Windows support adapts generated workflow steps for `windows-latest` runners and WSL. Before this change, it read a step's shell, script, and paths by matching lines in the rendered YAML text. A script that prints `shell: pwsh` could therefore look like a shell setting, and the Windows path rewrite had to run after the step was already text. Several steps that were built for Windows were kept as text fragments and listed in the `pkg/linters/stepyaml` text-exception files (`steps.txt`, `jobs.txt`) and in `broadparam/exceptions.txt`.

Issue #92635 asks for Windows support to read and change `shell`, `script`, path, and environment fields for both structured steps and author-written steps, before the step is written. The issue requires that generated scripts, shells, and environment values stay the same, that secret masking and session capture protect the same values, that the step and scope exceptions for this code are removed, and that lock files stay byte-for-byte unchanged. It is a non-goal to extend Windows support or change the checks that run on finished steps.

## Decision

Apply Windows adaptation to typed step fields, not to generated YAML text:

1. **Read fields, not text.** `windowsSteps(job)` and `windowsStepFields` read and rewrite an `actions.Step`'s `shell`, `run`, `with`, and `env` values before lowering. Author-written steps are parsed the same way, so a script body that only looks like YAML is treated as script text.
2. **Structured Windows bootstrap steps.** The WSL bootstrap and WSL Node steps are built as `actions.RunStep` values (for example `windowsWSLBootstrapStep()`), not as YAML string constants.
3. **Lowering options carry layout.** `actions.StepOptions` gains `BlockIf`, which keeps a literal block layout for `if:` without placing newlines inside the expression. This preserves current rendered output.
4. **Remove text exceptions for this code.** Entries for `windows_runner.go`, the migrated `redact_secrets.go` and `compiler_*` helpers, and `renderStepForRunnerWithOrigins` are removed from the stepyaml and broadparam exception lists.

## Alternatives Considered

1. **Keep text matching and add more exceptions.** This keeps the current `steps.txt` and `jobs.txt` pattern. It leaves Windows support unable to tell a script body from a step key, and it contradicts the issue's request to remove exceptions.
2. **Keep a post-render text transform on finished YAML.** This is the current approach. It leaves Windows changes after the step is written, so a rewrite can match text inside an author's script.
3. **Convert every step to typed fields in this change.** This would remove `LegacyText` across the compiler. It would widen the change beyond the Windows code the issue covers, and the issue's non-goals exclude that scope.

## Consequences

### Positive

- Windows support sees each step's `shell`, `run`, and `env` directly, so a `shell: pwsh` string inside a script body cannot change the shell.
- The `windows_runner.go` text helpers, and their exceptions in `steps.txt`, `jobs.txt`, and `broadparam/exceptions.txt`, are removed.
- Author-written steps and structured steps use the same Windows rewrite path, which makes the behavior easier to test.

### Negative

- Windows behavior now depends on each step declaring its fields correctly. A generated step that still builds its script as text would bypass the Windows rewrite. Verification of this is not established by the pre-fetched evidence alone and must be confirmed by the test suite.
- Many test files were updated to call renamed compiler helpers and to match quoting changes (for example, `"1"` and `"allow"` now use double quotes). Reviewers should confirm these changes do not hide output differences.
- The lock-file invariant from issue #92635 (byte-for-byte unchanged output) is a required outcome. It is not verified in this draft and must be checked by compiling the affected fixtures.
