# Route compiled YAML and invalid-YAML diagnostics through an explicit output sink

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88577](https://github.com/github/gh-aw/pull/88577)
- **Issue:** [#88575](https://github.com/github/gh-aw/issues/88575)

## Context

The compiler decides whether to write files from the `--no-emit` flag, not from the contract of the caller that invoked it. Two places show the consequences:

- In-memory string compilation (`CompileToYAML`) is meant to write nothing. However, a validation failure in `generateAndValidateYAML` still called `writeInvalidWorkflowYAML`, which checks only `c.noEmit`. String callers leave that flag unset, so a failure could leave an unexpected `.invalid.yml` file on disk. Issue #88575 and the PR body both report this for an oversized inline prompt.
- Protected verification (`CompileAuthorizationSnapshot`) captured generated YAML through a `verificationYAML *string` pointer on the compiler, set by the caller and cleared with a `defer`. This is an ad-hoc side channel rather than an output policy.

Constraints:

- CLI file compilation must keep its current lock-file and `.invalid.yml` behavior. It still writes `.invalid.yml` on validation failure unless `--no-emit` is set.
- `--no-emit` semantics and user-facing error messages do not change.
- Compiler option structs and batch reporting are out of scope.

## Decision

1. **Explicit sink.** Compiler output goes through a `workflowOutput` interface with two methods, `writeLock` and `writeInvalid`. There are two implementations:
   - `fileWorkflowOutput` writes the lock file, skips the write when content is unchanged, reports oversized lock files, and writes `.invalid.yml` diagnostics.
   - `memoryWorkflowOutput` keeps the YAML in memory and never touches the filesystem. Its `writeInvalid` does nothing.
2. **The host picks the sink per call.** `CompileWorkflowDataWithResult` uses `c.workflowOutput()`, which returns the memory sink when `noEmit` is set and the file sink otherwise. `CompileToYAML` and `CompileAuthorizationSnapshot` always pass a `memoryWorkflowOutput`, so a validation failure cannot write a file on those paths.
3. **Remove the capture pointer.** The `verificationYAML` field and its `defer` reset are removed. Protected verification reads its YAML from the memory sink.
4. **Pure template validation.** `validateTemplateInjection` becomes a package-level function that takes no compiler receiver or lock path. The caller in `generateAndValidateYAML` writes any diagnostic through the sink.
5. **Regression coverage.** `TestCompilerHostInvalidOutput` compiles an oversized workflow through the string, verification, file, and no-emit hosts. It asserts that the string, verification, and no-emit hosts leave the directory tree unchanged, and that only the file host writes `.invalid.yml`.

## Alternatives Considered

- **Keep `--no-emit` as the only write gate and add a boolean for in-memory callers.** Rejected. This is the smallest change, but it adds a second switch beside `--no-emit`. Every new caller would have to set the right combination of flags, and a missed flag would bring back the leak. The `verificationYAML` pointer already shows the cost of per-caller switches.
- **Return YAML from the compiler and move all writes to the caller.** Rejected for this change. `CompileWorkflow` also owns the lock-file write, the size warning, and the `.invalid.yml` diagnostic. Moving those would change CLI behavior and the call sites outside `pkg/workflow`. Issue #88575 lists this kind of redesign as a non-goal.

## Consequences

Positive:

- A memory-only host cannot write files on any path, including validation failure. The string and verification hosts share one sink type, so the guarantee comes from the type rather than from a flag.
- The `verificationYAML` side channel and its stale-pointer risk are removed.
- `validateTemplateInjection` no longer needs a compiler instance or a lock-file path, so tests can call it directly.
- `TestCompilerHostInvalidOutput` checks the filesystem contract on four hosts for an oversized workflow.

Negative:

- `generateAndValidateYAML` and `compileWorkflowData` gain an `output` parameter, and about 20 test call sites change. Future callers must pass a sink explicitly.
- `CompileWorkflowDataWithResult` still chooses its sink from `noEmit`. A caller that uses it with `noEmit` unset can still write files, so the explicit guarantee covers only the string and verification entry points.
- The file sink and the memory sink now have different `writeInvalid` behavior, so a future change to diagnostic output must be checked in both.

*Drafted by the Design Decision Gate. Pending review by the PR author.*
