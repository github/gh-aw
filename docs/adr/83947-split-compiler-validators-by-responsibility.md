# ADR-83947: Split Compiler Validators by Responsibility

**Date:** 2026-12-03\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR author: gh-aw-bot; workflow actor: pelikhan)\
**Pull Request:** [#83947](https://github.com/github/gh-aw/pull/83947)\
**Related issue:** [#83888](https://github.com/github/gh-aw/issues/83888)

## Context

`pkg/workflow/compiler_validators.go` had grown to 1,195 lines. It combined four unrelated concerns: expression and prompt-path checks, tool and safe-output configuration orchestration, warning emitters, and provider authentication rules (WIF, Databricks, Azure, OpenAI, and OTLP). The linked issue #83888 reports the file as the largest of 2,145 non-test Go files under `pkg/`, above the 800-line threshold, with 21 compiler methods and 25 package functions sharing one file.

The forces are:

- Validation order is significant. `validateExpressions` deliberately checks secrets serialization before the general expression allowlist, and `validateToolConfiguration` sequences cooldown, integrity, plugin, sandbox, permission, and dispatch checks. Moving code must not reorder these checks or change their diagnostics.
- The env YAML parser (`parseEnvYAMLSection`) is shared by Databricks auth, the expression validator, work-queue adapters, and credential-free prompt handling, so it cannot live in only one feature file.
- Test coverage already exists in `compiler_validators_test.go` (about 1,119 lines), so the split should keep tests passing without a broad test rewrite.

## Decision

We will split the validator code by responsibility within the existing `workflow` package:

- `compiler_expression_validation.go` (149 lines): `validateExpressions`, runtime-import validation seeding, and prompt `/tmp/` path warnings.
- `compiler_tool_validation.go` (326 lines): `validateFeatureConfig`, `validateToolConfiguration`, the ordered core validation table, concurrency checks, and GitHub toolset and dispatch checks.
- `compiler_tool_warnings.go` (373 lines): warning emitters for legacy cooldown, sandbox runtime, threat-detection auth, general tool, and experimental features.
- `compiler_auth_validation.go` (362 lines): WIF, Databricks, Azure, OpenAI, and OTLP workload identity validation.
- `validation_helpers.go`: the single shared `parseEnvYAMLSection` implementation.

The split is organizational. It keeps the same package, function signatures, and call order. The PR adds a characterization test for `validateConcurrencyConfiguration` and `validateResourcesAndDispatches` so that later changes to the split have a regression signal. The driver is maintainability: each file has one area of responsibility, and each validator can change without reviewing unrelated code.

## Alternatives Considered

#### Alternative 1: Keep one file and add section comments

Considered because it changes nothing in the build and keeps `git blame` continuous. Rejected because the file would stay at 1,195 lines, and the four concerns would remain coupled in one review diff.

#### Alternative 2: Split into one file per validator

Considered because it gives the finest granularity and the smallest per-file diff. Rejected because the validators are tightly coupled through the ordered validation tables in `validateToolConfiguration` and `validateCoreToolConfiguration`. Splitting them into one file each would spread that ordering across many files and make call-order review harder.

#### Alternative 3: Move validation into a new sub-package

Considered because it enforces the boundary through Go visibility. Rejected because the validators call many unexported functions and methods in the package, and exporting them would widen the package API.

## Consequences

### Positive

- Each validation file is between about 150 and 375 lines and maps to one responsibility, which makes individual validators easier to find and change.
- The validation table and the call order in `validateToolConfiguration` are intended to stay intact, so diagnostics should not change. This is a reviewer expectation from the diff, not an automated check.
- `parseEnvYAMLSection` has one implementation, which removes the risk of the shared env parser drifting between callers.
- The new characterization test gives a regression check for concurrency and resource validation.

### Negative

- `git blame` and history for moved functions now point at new files, which makes historical review harder to follow.
- Reviewers must confirm the order-preservation claim by reading the diff, because the PR does not record an automated ordering check.
- The new files still depend on each other through unexported symbols. A future change can still couple them, and the file split alone does not enforce the boundary.

### Neutral

- The package API and public behavior are unchanged, so no downstream code needs updating.
- Test coverage is unchanged except for the one added characterization test. The PR does not report measured execution coverage.

---

*Draft generated by the Design Decision Gate from PR evidence. The PR author should review and complete the context, alternatives, and consequences before merging. Items marked as reviewer inference or not recorded above were not verified from the PR.*
