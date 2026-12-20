# ADR-90934: Run memory validation tests with the memory package

**Date**: 2026-12-20
**Status**: Draft
**PR**: #90934 (fixes #90928)

## Context

Standalone memory settings rules (cache identifiers, branch prefixes, file-glob policies, allowed extensions, validation timeouts, and JSON schema declarations) were tested from `pkg/workflow`, the compiler package. Running only the memory suite therefore required building the compiler. Standalone runs also missed cases such as fractional timeouts and extensions without a leading dot (PR body).

Some tests must stay with the compiler: checks against shared schema fixtures (`TestMemorySchemaContractFixtures`, which reads `actions/setup/js/memory_schema_contract.fixtures.json` by a path relative to `pkg/workflow`) and checks of generated workflow jobs (`TestCompileDeclarativeMemorySchemasWithoutScripts`).

Issue #90928 requires that the moved rules run without loading the compiler, that the two suites together keep the same test names, assertions, and build coverage, and that production behavior, validation limits, storage formats, and CI test selection do not change.

Not inferable from PR evidence: whether the memory specifications were updated. The issue asks for it, but the diff only adds a note to `pkg/workflow/README.md`.

## Decision

Move tests of standalone memory rules into the memory package `pkg/workflow/feature/memory`:

- `validation_test.go` (`//go:build !integration`): `TestIsValidCacheID`, `TestBranchPrefixValidation`, `TestValidateFileGlobPatterns`.
- `validation_config_test.go`: allowed-extension, timeout, JSON schema declaration, and schema-target tests.

Remove the moved copies from `pkg/workflow` (`cache_id_validation_test.go`, `memory_validation_config_test.go`, `repo_memory_config_test.go`). Keep tests that need compiler output or shared fixtures in `pkg/workflow`.

Document the boundary in `pkg/workflow/README.md`: run `go test ./pkg/workflow/feature/memory` for standalone memory settings, and keep fixture and compiled-job checks in `pkg/workflow`.

No production code, validation limits, storage formats, or CI test selection change.

## Alternatives Considered

1. **Keep all memory tests in `pkg/workflow` and select them with `go test -run`.** Rejected: a standalone run still compiles the compiler package, which the issue requires avoiding.
2. **Duplicate the tests in both packages.** Rejected: the issue asks that the two suites together keep the tests, not that the same tests run twice. Duplicated assertions can drift apart.
3. **Move every memory test, including the fixture and compiled-job checks, into the memory package.** Rejected: the fixture path is relative to `pkg/workflow`, and compiled-job checks need compiler output.

## Consequences

Positive:

- Contributors can check standalone memory rules with `go test ./pkg/workflow/feature/memory` without building the compiler.
- The standalone run now covers cases that the compiler-attached suite hid, such as fractional timeouts and extensions without a leading dot.

Negative:

- Memory rule coverage now spans two suites. A run that skips `pkg/workflow` misses compiler-context checks, and a run that skips the memory package misses the moved rules.
- About 470 added lines are mostly relocated test code. Reviewers must confirm that moved names and assertions are unchanged, and the README note is the only new documentation.
