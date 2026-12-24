# ADR-92513: Build Drive Memory and Ledger Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92513, issue #92473, ADR-92419 (build shared workflow steps from named fields), ADR-92414 (build shared steps as data)

## Context

The compiler builds the steps for drive memory and the ledger by writing YAML text directly into a `strings.Builder`. Each step decides its own indentation, quoting, and field order, and the result is only checked when the lock file is written.

Drive memory and ledger steps handle sensitive work. They mount folders, recover saved state, validate changes, and publish results, often with credentials. Today a drive's folder is written separately into each step that uses it, so the same value can drift between steps. Issue #92473 asks for these steps to be built from named fields so that a drive's name, folder, limits, and ledger settings come from one value.

Constraints from issue #92473 and PR #92513:

- Recovery, validation, and publishing must behave the same, including after a failed run.
- Each step must use the same credentials as before.
- Lock files must stay byte-for-byte unchanged and warnings must not change.
- Cache memory and repository memory are out of scope and must not change.

## Decision

Build drive memory and ledger steps as typed step values (`actions.Step`) from named fields, not as YAML text. The change has four parts:

- Drive steps (`driveMemorySteps`, `driveInputs`, `driveCheckout`, `driveValidation`, `driveCommit`, `drivePersistenceSteps`) are built from `DriveMemoryEntry` values and a `driveSetup` or `drivePersistence` settings struct. The folder comes from one value.
- Ledger steps (`ledgerProjectionSteps`, `ledgerPersistenceSteps`, `ledgerAuditMergeSteps`) are built through a shared `ledgerScript` helper and a `ledgerCredentials` helper. Publishing still waits for successful safe outputs and uses the same credential source.
- Builders take only the settings they use. For example, `ledgerPersistencePolicy` takes the ledger, comment, and queue inputs, and `authoredDriveAccess` takes the steps, activation hooks, jobs, and safe-output config it reads.
- The step and scope exceptions for this code are removed from `pkg/linters/stepyaml/steps.txt` and `pkg/linters/broadparam/exceptions.txt`.

The PR reports that all 384 workflows compile with no generated changes.

## Alternatives Considered

1. **Keep text-based YAML and only remove the lint exceptions.** This would not fix the repeated folder value, and the lint exceptions would be removed without the structure they exist to enforce. Rejected.
2. **Convert cache memory and repository memory in the same change.** This would widen the blast radius. Issue #92473 excludes these stores, and a separate change keeps the lock-file and warning guarantees easier to check. Rejected for this PR.

## Consequences

### Positive

- A drive's folder is written once and reused by checkout, commit, validation, and recovery steps.
- Drive and ledger code has fewer exceptions in the step and scope linters.
- Builders take narrower inputs, which makes their dependencies explicit.
- Lock files are expected to stay unchanged, so the refactor is checked by the existing compile output.

### Negative

- Drive and ledger code now uses two styles of step generation, while cache and repository memory still use text builders.
- Tests now depend on new helpers such as `testDrivePersistence` and `renderedSharedSteps`, so later refactors must keep these helpers in sync.
- The PR's stated evidence is the compile-output check (no generated changes across 384 workflows). Recovery and publishing after a failed run are not separately verified in this ADR.
