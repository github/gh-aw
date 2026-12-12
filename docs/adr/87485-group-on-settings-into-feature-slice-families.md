# ADR-87485: Group `on.*` Feature Settings into Slice Families and Share Generic Resolve Helpers

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #87485](https://github.com/github/gh-aw/pull/87485), [Issue #87482](https://github.com/github/gh-aw/issues/87482), [ADR-87097](./87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [ADR-87437](./87437-move-excluded-env-into-feature-slice.md)

## Context

Compiler features live in standalone slice packages under `pkg/workflow/feature/<name>/`. ADR-87097 introduced the pattern, and ADR-87437 moved `excluded-env` into a slice as the first agent-side example. Issue #87482 and PR #87485 identify three gaps before the next migration waves copy this pattern:

- **Granularity is undocumented.** Contributors and coding agents cannot tell whether a small `on:` option should join a cohesive family slice or get its own single-field package.
- **Early slices repeat boilerplate.** Each imported slice has its own decode-and-import loop and resolve wrapper. The PR body estimates that a simple imported feature needed a roughly 50-line adapter file, thin nil-check wrappers, and a new ADR. Threat detection also changed `excluded-env` data by direct slice mutation in compiler helpers, which weakens the slice boundary.
- **Per-migration ADRs repeat the same pattern.** ADR-87097 already records the slice pattern.

PR evidence: the diff adds `decodeSection`, `resolveImportedSection`, and `resolveImportedSectionValue` to `pkg/workflow/feature_slices.go`. It moves `ambient-folders`, `daily-ai-credits`, `secret-masking`, and `excluded-env` onto those helpers. It adds `Append` and `Prepend` to `excludedenv.Config`, deletes `pkg/workflow/feature_excluded_env.go` and its helper functions, and switches `awf_env.go`, `codex_config.go`, and the threat-detection builders to read `Slices.ExcludedEnv` through the slice. It documents the rules in `.github/agents/developer.instructions.md`, `.github/skills/developer-internals/SKILL.md`, and `DEVGUIDE.md`.

## Decision

1. **Uniform package rule.** Every feature slice is a standalone package under `pkg/workflow/feature/<name>/` with no plain-file exceptions. It never imports `pkg/workflow` or `pkg/parser`, performs no file or network I/O, and decodes only its own section. The Go package boundary enforces this.

2. **Granularity.** Group `on.*` options into these named families, one slice each:

   | Family slice | Settings owned |
   |---|---|
   | `skipconditions` | `on.skip-if-match`, `on.skip-if-no-match`, `on.skip-if-check-failing`, `on.skip-roles`, `on.skip-bots`, `on.skip-author-associations` |
   | `activationfeedback` | `on.reaction`, `on.status-comment`, `on.issues.lock-for-agent`, `on.issue_comment.lock-for-agent` |
   | `activationchecks` | `check-for-updates` (top-level), `on.report-blocked-version`, `on.stale-check`, `on.activation-context` |
   | `activationcredentials` | `on.github-token`, `on.github-app` |
   | `activationhooks` | `on.steps`, `on.permissions`, `on.restore-memory`, `on.needs` |
   | `triggeraccess` | `on.roles`, `on.bots`, `on.allow-bot-authored-trigger-comment`, `user-rate-limit` (top-level) |
   | `rungating` | `on.stop-after`, `on.cooldown`, `on.manual-approval`, `on.admission` |

   Every other top-level workflow key gets one slice per key.

3. **Shared resolve helpers.** Slice adapters use `decodeSection`, `resolveImportedSection`, and `resolveImportedSectionValue` in `pkg/workflow/feature_slices.go` instead of hand-written decode and import loops. The helpers receive each slice's decode and resolve functions as values, so the slice packages still do not import `pkg/parser`.

4. **Lean adapters.** Query and immutable-update methods belong on the slice `Config` (for example, `excludedenv.Config.Append` and `Prepend`), not in nil-check wrapper functions or direct slice mutation. An adapter file is created only when a slice needs YAML rendering or cross-feature logic. Deprecated alias re-exports are avoided unless external packages import them.

5. **Shared pattern reference.** Migration PRs reuse ADR-87097 as the pattern reference and do not write a new ADR per migration. This ADR records only the cross-cutting granularity and helper decisions, which ADR-87097 does not cover.

6. **Supersedes ADR-87437 adapter details.** `resolveExcludedEnv`, `excludedEnvNames`, `appendExcludedEnvNames`, and `inheritExcludedEnvNames` are removed. Consumers read `workflowData.Slices.ExcludedEnv.Names`, and threat detection uses `Append` and `Prepend`. ADR-87437's decision to use a shared `excludedenv` slice is unchanged.

## Alternatives Considered

- **One slice per `on.*` key (single-field packages).** Rejected. Each small option would need its own package, its own `FeatureSlices` field, and its own resolve call, which makes the slice layout noisier than the code it replaces.
- **Keep per-slice decode and import loops with nil-check wrappers (the ADR-87437 adapter shape).** Rejected. Each imported slice repeats the same loop, and the adapter files add boilerplate without changing behavior.
- **Let adapters mutate slice data directly.** Rejected. Threat detection needs OTLP exclusions appended and source policy inherited. Direct mutation weakens the slice boundary, so immutable methods on `Config` are used instead.
- **Write a new ADR for each migration PR.** Rejected. ADR-87097 already documents the pattern, and per-migration ADRs repeat it. This ADR is limited to the cross-cutting rules, not a single migration.

## Consequences

**Positive**
- Simple imported slices resolve in one generic helper call. The `excluded-env` adapter file is removed.
- Consumers read slice values through immutable methods, so updates do not alias backing arrays. Unit tests in `excludedenv_test.go` and `feature_slices_test.go` cover non-aliasing.
- Contributors get one answer for where an `on.*` option belongs, and the Go package boundary still enforces isolation.

**Negative**
- Family slices share one package. A change to one setting, such as `triggeraccess`, touches code that other settings in the same family use.
- The family table is documentation, not tooling. Only the package import boundary is enforced by the compiler.
- Helper names removed from ADR-87437 (`excludedEnvNames`, `appendExcludedEnvNames`, `inheritExcludedEnvNames`) need updates in any out-of-tree code that uses them. Within this repository, the PR updates the callers.
- The developer instructions are limited to the 7,500-byte prefix budget, so detailed rules live in `developer-internals` and `DEVGUIDE.md`.
- The PR acceptance criteria (no lock-file changes on recompile, Wasm golden tests passing) are not verified by this draft.
