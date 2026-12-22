# ADR-91940: Stop Builds From Carrying the Compiler

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91940, issue #91927, ADR-91689

## Context

A build of one workflow used to contain the whole compiler. Job builders could therefore reach any compiler operation, including changing options and compiling another workflow. Issue #91927 counts 674 such operations reachable from a single job builder. For example, a cache job needed only the build's settings and action references, but it could reset a shared cache or start reading another file.

Constraints from issue #91927 and PR #91940:

- A build has named parts for its settings, action references, engines, and results. It does not contain the compiler or the file reader.
- Nothing copies a compiler and clears part of it.
- Failed, repeated, and parallel builds leave no state behind.
- Existing public compiler functions keep working.
- Lock files, warnings, and errors are unchanged. The PR reports that all 383 workflows compile without lock file changes.

Forces that constrain the design:

- Per-file rebuilds must use their own inputs. For example, rebuilding the same source with a different network policy must use the new domains.
- A failed worker must still keep the original lock file so that safe updates work, as in a serial compile.
- Issue #91927 excludes moving job builders into new packages and changing what a job contains.

## Decision

Give each workflow build its own value that holds only its named parts: settings, action references, engines, and results. Job builders receive that value, and the compiler and file reader are not part of it.

- The host `Compiler` keeps the shared services and public functions. It embeds a `resolver`, which owns the file reader and its engine registrations. Each build is an `operation` that binds `buildSettings` and lookup services to one file and reporter.
- `compilerInputs` is removed. Its fields are split between the resolver and per-build state, so a build does not reach the host compiler.
- Job builders stay in `pkg/workflow` and keep their current output. Only the inputs they receive change.

## Alternatives Considered

1. **Keep the whole compiler in each build (status quo).** Each build copies the compiler and clears parts it should not use. This leaves 674 reachable operations and violates the issue's "nothing copies a compiler and clears part of it" requirement.
2. **Move job builders into new packages with narrow interfaces.** This would limit reach, but issue #91927 explicitly excludes it as a non-goal. It would also add package churn that this change does not need.

## Consequences

Positive:

- A job builder can reach only its build's settings, action references, engines, and results. Rebuilding the same source with different settings uses the new values.
- Failed, repeated, and parallel builds leave no shared state, and a failed worker keeps the original lock file.
- The type layout enforces these lifetimes, so tests that sorted values by name are no longer needed.

Negative:

- The change touches about 426 files in `pkg/workflow` (2054 added lines according to the PR file list), including many test files. Review cost is high.
- The embedding chain (`Compiler` → `resolver` → `operation` → `buildSettings`) adds indirection that contributors must learn.
- Public compiler functions must keep their behavior, so the host still exposes the wider surface even though builds do not use it.

## Evidence Notes

- `pr.diff` was unavailable (the PR exceeds the 300-file diff API limit), so this draft uses the file-level patches in the PR file list. The `compiler_types.go` structure is verified from those patches. The job-builder behavior is taken from the PR and issue descriptions and was not checked line by line.
