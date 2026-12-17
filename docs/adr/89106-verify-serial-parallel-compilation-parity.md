# ADR-89106: Verify Serial and Parallel Compilation Parity with One End-to-End Test

**Date**: 2026-12-15
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89101](https://github.com/github/gh-aw/issues/89101)

---

### Context

Parallel directory compilation is enabled by default. `--workers 1` and `--workers 4` must therefore produce identical files, `--json` validation output, warnings, and diagnostics.

The existing parallel tests in `pkg/cli/compile_parallel_test.go` each cover one concern: local include replay (`TestCompileParallelReplaysLocalIncludes`, `TestCompileParallelReplay`), invalid suppression reporting, cancellation, and exclusions. None runs one batch that combines several features and compares serial and parallel results across all of them.

Issue #89101 asks for a single offline fixture batch covering multiple engines (including an imported custom engine), shared imports, a cross-workflow dispatch replay, pin mappings, warning generation, orphan lock purge, auxiliary workflow generation, and action lockfile pruning.

The PR adds regression coverage and changes no production compiler code.

### Decision

Add `TestCompileParallelMultiFeatureParity` to the fast unit suite. The test:

- builds one self-contained fixture under `.github/workflows` with a stubbed `gh` and no network access;
- runs `CompileWorkflows` with `Workers: 1` and `Workers: 4` at the same directory path, restoring the full repository to the same baseline before each run;
- compares `--json` output, ordered buffered stderr, sorted direct stderr lines, and generated lock, auxiliary, and `actions-lock.json` contents;
- compares nonzero aggregate warning counts separately using in-process directory compilation because `--json` omits them.

The test is skipped on Windows because the `gh` stub is a shell script. Compiler behavior is unchanged.

### Alternatives Considered

1. **Keep only the focused parallel tests (status quo).** Rejected. No existing test runs replay, pin mapping, orphan purge, and auxiliary generation in one batch, so an interaction between them can pass in isolation and still diverge under parallel compilation.
2. **Compare the full production workflow directory in scheduled CI only.** Rejected for the unit suite. Issue #89101 lists full-corpus verification as a non-goal for unit tests. Scheduled CI does not gate pull requests and gives slower feedback.
3. **Rely on the Go race detector over the existing tests.** Rejected as a substitute. The race detector finds unsynchronized memory access. It does not detect a serial/parallel output difference in race-free code. The issue asks for the new test to pass under the race detector as well, so the detector complements this test.

### Consequences

**Positive**

- The fast unit suite can check serial-versus-parallel parity offline across the features that share compiler state.
- Regressions in shared state, merge order, or post-processing surface in the unit suite instead of only in later full-corpus runs.

**Negative**

- The fixture asserts on user-visible strings such as `Install Codex CLI` and `safe update mode detected unapproved changes`. Rewording those messages breaks the test.
- The test adds runtime to the fast suite. It took 4.64 seconds in the offline WSL run, below the 10-second budget, and passed with the race detector in 24.10 seconds.
- The shell-script `gh` stub means Windows receives no parity coverage from this test.

Reviewed by the PR author: rabeckett.
