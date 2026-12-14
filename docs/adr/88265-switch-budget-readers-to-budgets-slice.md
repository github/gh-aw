# ADR-88265: Switch Engine, AWF, and Metadata Budget Readers to the Budgets Slice

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88248](https://github.com/github/gh-aw/issues/88248), [PR #88265](https://github.com/github/gh-aw/pull/88265), [ADR-87785](87785-resolve-per-run-budgets-in-budgets-slice.md)

## Context

ADR-87785 introduced the `budgets` feature slice (`pkg/workflow/feature/budgets`) as the owner of the six per-run engine budget limits: `max-turns`, `max-runs`, `max-ai-credits`, `max-turn-cache-misses`, `max-tool-denials`, and `max-tool-calls`. That PR kept the existing compatibility fields populated so that the AWF, engine, and metadata readers continued to work. It also kept a dry-run write of resolved `max-ai-credits` expressions into raw frontmatter. ADR-87785 deferred switching those readers to a follow-up PR.

Before this change, the following readers still used the compatibility copies or raw frontmatter:

- AWF environment and config builders (`awf_env.go`, `awf_config_build.go`, `awf_command_builder.go`) read `EngineConfig.MaxAICredits`, `GetMaxRuns()`, and `GetMaxTurnCacheMisses()`.
- `aw_info` model metadata (`aw_info_model_config.go`) read `EngineConfig.MaxAICredits` and fell back to `RawFrontmatter["max-ai-credits"]` in dry-run mode.
- Dry-run preparation wrote a compatibility `max-ai-credits` entry to raw frontmatter and deleted `max-daily-ai-credits`.
- Engine validators (`validateMaxTurnsSupport`, `validateMaxToolDenialsSupport`, `validateMaxToolCallsSupport`) re-extracted engine config from frontmatter rather than using the resolved budgets.

Issue #88248 asks for these readers to use the budgets slice directly and for the duplicate copies to be removed. The PR's evidence (`pkg/workflow` diff across 45 files) shows this is the planned second step of the ADR-87785 migration.

## Decision

Compiler readers of per-run budget limits read from `Slices.Budgets` (`budgets.Config`) and never from raw frontmatter or engine-config copies. Concretely:

1. **Readers switch to the slice.** AWF environment and config builders, `aw_info` model metadata, the daily AI credit activation env builder, and engine command builders read `Slices.Budgets` (numeric `max-ai-credits`, `MaxRuns`, `MaxTurnCacheMisses`, `MaxTurns`) instead of `EngineConfig` fields.
2. **Validators take the resolved budgets.** `validateMaxTurnsConfig`, `validateMaxToolDenialsConfig`, `validateMaxToolCallsConfig`, and `validateAgyEngineConfig` accept `budgets.Config`. They run from `runPostEngineValidations` after the budgets slice is resolved, so imported values are validated the same way as main-workflow values.
3. **Dry-run no longer writes budget keys to raw frontmatter.** The compatibility `max-ai-credits` write is removed. Dry-run `max-ai-credits` expressions come from `Slices.Budgets.MaxAICredits`. `max-daily-ai-credits` is left in raw frontmatter.
4. **Compatibility copies are removed from engine configuration.** Per the PR, the duplicate fields and getters for the six limits are deleted, and `applyBudgetsToEngineConfig` is removed. The one remaining private field is `EngineConfig.deprecatedMaxTurns`, which is passed to the budgets resolver as the `engine.max-turns` override input. It is not a reader of the resolved value.

Resolved values flow in one direction: frontmatter and imports → `budgets.Resolve` → `Slices.Budgets` → readers. Readers do not consult `EngineConfig` or raw frontmatter for these six limits.

## Alternatives Considered

- **Keep the compatibility fields populated until a later cleanup.** This leaves two sources of truth and keeps the ADR-87785 coexistence period open. It also keeps the dry-run raw-frontmatter write alive for readers that were never audited. Rejected.
- **Keep validators on `ExtractEngineConfig(frontmatter)`.** This keeps the validators as they were, but they read main-workflow frontmatter rather than the resolved budgets. Validation would then diverge from the values the compiler actually emits. Rejected.
- **Split the reader migration into more PRs.** Each reader is small, but the readers share the same fields. Splitting would extend the period where some readers use the slice and others use compatibility fields. Rejected in favour of one reviewable migration with the lock-file and golden-test gates.

## Consequences

**Positive**

- One resolved source for per-run budgets reaches every compiler reader. The PR reports zero raw-frontmatter budget reads or writes in compiler logic.
- Dry-run preparation no longer mutates `RawFrontmatter` for `max-ai-credits`. Tests now assert that `max-daily-ai-credits` remains in raw frontmatter.
- Validation applies to resolved values, including imported `max-tool-denials` (new test coverage).
- `EngineConfig` is smaller, and the compatibility getters are gone.

**Negative**

- Any missed reader that still uses `EngineConfig.MaxAICredits` or raw frontmatter would silently use the default instead of the configured value. The mitigation is the PR's lock-file check across the repository's 379 workflows and the Wasm golden tests. These checks are reported by the PR author and have not been independently re-run for this ADR.
- Validator ordering changed. `max-turns`, `max-tool-denials`, and `max-tool-calls` checks moved from `validateEngineToolRequirements` to `runPostEngineValidations`. If more than one validation error applies, a different error may be reported first.
- `deprecatedMaxTurns` remains on `EngineConfig` as a private compatibility input for the `engine.max-turns` override. A full removal needs a follow-up in the budgets resolver.

---

*Drafted by the Design Decision Gate from PR #88265 evidence and reviewed by the PR author.*
