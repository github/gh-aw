# ADR-92811: Build Engine Launch Steps as Data

**Date**: 2026-12-24
**Status**: Draft
**Pull Request**: #92811
**Related Issue**: #92803

## Context

Engine launch, setup, and check steps were assembled as YAML text fragments (`[]string`) and joined line by line. Helpers such as `executionHeader` and `formatExecutionStep` wrote the step name, `id`, `timeout-minutes`, `run`, and `env` as text. Because of this, the compiler could not inspect a step's environment, conditions, or timeout without reading them back out of the text.

Some of these steps carry author-supplied content. Examples include an engine's configured `command`, a verification command that the author provides to confirm an install, and the generated MCP tool, safe-output script, and gateway-start scripts. The author's text must pass through unchanged, including expressions, quoting, and line breaks. The typed lowering path refuses `${{` inside `run:` scripts, so author commands containing expressions were routed through the text path to avoid that refusal. Issue #92803 asks for these steps to be built from named fields, with an explicit exception for author-written text and refusal of any other generated script that contains an expression.

Per the PR evidence, 42 files changed (41 under `pkg/workflow`, 1 under `pkg/linters`). The lint exception list `pkg/linters/stepyaml/steps.txt` loses entries for the migrated steps.

## Decision

Represent engine launch, setup, and check steps as typed `actions` values instead of text:

1. **Launch step as a typed `RunStep`.** `engineExecution.header` is now an `actions.RunStep`, built by `executionHeader`. Timeout, `id`, and `Before` fields are set on the struct, not in text.
2. **Setup steps as `installStep{typed: ...}`.** Behavior-defined setup, AWF installation, config writes, and the cleanup step use typed steps. The `engineScriptStep` text bridge in `installation.go` is removed.
3. **Author text marked explicitly.** `actions.WithAuthorText(step)` marks a generated step that embeds an author's command or file. `LowerStep` skips the `${{` refusal only for steps carrying this marker. All other `RunStep` values that contain `${{` are still refused. This applies to `verificationStep`, the engine execution header (when a configured command is present), config writes, and script-write steps.
4. **Safe-output and work-queue scripts as typed steps.** `buildCustomScriptFilesStep` returns an `actions.Step` instead of `[]string`. `assembleConsolidatedSafeOutputsJob` and the work-queue adapter now call `jobsteps.Generated` for these scripts.
5. **Text kept at the edges.** `jobsteps.LegacyText` and the public line-oriented `FormatStepWithCommandAndEnv` remain for externally registered engines and for compatibility consumers. They are not used by compiled built-in jobs.

## Alternatives Considered

1. **Keep text fragments and add more lint exceptions.** This keeps the existing `//nolint:generatedyamlheredoc` pattern and the `steps.txt` entries. It leaves the compiler unable to inspect launch steps, and it contradicts the issue's request to remove step and scope exceptions.
2. **Route all author text through environment bindings.** This would stop the compiler from needing a marker, because author expressions would never appear in `run:`. It would also rewrite what the author wrote, which the issue lists as a non-goal. The code comment on the old `engineScriptStep` notes this was not yet feasible for every input.
3. **Migrate externally registered engines to typed steps in the same change.** This would remove `LegacyText` entirely. It would widen the blast radius beyond the built-in engines, and the issue explicitly keeps the one named adapter for those engines.

## Consequences

### Positive

- The compiler can read an engine launch's `env`, `if`, timeout, and `id` directly from `actions.RunStep`. The public text API is generated from those fields only at the edges.
- Expression-bearing generated scripts that lack the author marker are refused by `LowerStep`. A targeted test (`TestMainLaunchAuthorCommandOnly`) checks both sides of that rule.
- Lint exceptions in `pkg/linters/stepyaml/steps.txt` are reduced for the migrated steps. Legacy rendering remains only where the issue allows.

### Negative

- `WithAuthorText` is an opt-in exemption. The safety property now depends on each author-text call site being tagged correctly. A future generated step that is wrongly tagged would bypass the `${{` refusal.
- `LegacyText` and `FormatStepWithCommandAndEnv` remain for external engines and some MCP tool rendering. Two rendering paths must be kept in sync until they are retired.
- Test helpers changed shape (`renderAgentSteps`, `generateMCPGatewaySetup`), which adds churn in several test files.
- Lock-file byte-for-byte stability and warning stability depend on the ordering and rendering of typed steps. The PR relies on tests and the compiler to verify this; this ADR does not independently confirm it.

## References

- PR #92811: Build engine launch steps as data
- Issue #92803: Build engine launch steps from named fields
