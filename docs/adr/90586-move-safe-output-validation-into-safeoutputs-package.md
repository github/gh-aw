# Move safe-output validation rules and data schemas into a package

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90586](https://github.com/github/gh-aw/pull/90586)
- **Issue:** [#90579](https://github.com/github/gh-aw/issues/90579)

## Context

The safe-output field rules (`ValidationConfig`, `FieldValidation`, `TypeValidationConfig`) and the structured data schema handling lived in `pkg/workflow`, beside the compiler. Checking which inputs an output accepts, or whether a data schema is valid, required building the workflow compiler.

Issue #90579 asks for these rules to be testable on their own. It also sets limits: the compiler still decides which outputs are enabled and how jobs run. The public schema, job generation, and runtime request validation must not change. Data schemas stay per output: a verdict schema on issue creation does not apply to issue closure, and a later workflow does not inherit it.

## Decision

Move the rules and data schema code into `pkg/workflow/safeoutputs`:

- `safe_outputs_validation_config.go` becomes `safeoutputs/validation.go`. It keeps the validation constants, including `DefaultMaxAddLabelsCalls` and `LedgerMutationDefaultMax`.
- `safe_outputs_data_schema.go` becomes `safeoutputs/data_schema.go`.
- Their tests move with them.

The compiler still selects outputs and builds jobs. It calls `safeoutputs.ValidateDataSchema`, `safeoutputs.GetValidationConfigJSONWithDataSchema`, and `safeoutputs.ValidationConfig`. The package uses the shared `model` and `conditions` packages and takes no compiler callbacks.

The PR also updates `pkg/workflow/README.md` (a package decision note and the generated appendix), the safe-outputs specification's requirement mapping, and the Daily Safe Output Integrator's list of files to read.

## Alternatives Considered

- **Keep the rules in `pkg/workflow`.** This is the status quo. Rule tests still need the compiler package, which is the problem issue #90579 describes.
- **Place the package at the top level (for example `pkg/safeoutputs`).** The PR does not discuss this option, and the rationale is not recorded. A top-level package would have a shorter import path, but the package would still depend on `pkg/workflow/conditions` and `pkg/workflow/model`.
- **Move job generation together with the rules.** The issue excludes this, and it would split the compiler's job logic across two places.

## Consequences

**Positive**

- `go test ./pkg/workflow/safeoutputs` runs the rule and data schema tests without building the compiler, as issue #90579 requires.
- Contributors can find the accepted fields for each output in one package.

**Negative**

- 27 files change. Most are call-site renames or test updates, so review is larger.
- Documentation and automation that name the old paths (the specification mapping, the README appendix, and the Daily Safe Output Integrator prompt) can go stale again. This ADR does not enforce those updates.
- The package is isolated from compiler callbacks but is not standalone. It still depends on `pkg/workflow/conditions` and `pkg/workflow/model`.
- The error-message quality test now calls `ValidateDataSchema` where it used to call `simplifyDataSchemaNode`. Error-path coverage now enters through the new function.

**Not verified in this draft**

- Whether the moved rules are byte-identical to the originals. The large test-file rename (`safe_output_validation_config_test.go`) was not compared line by line.
