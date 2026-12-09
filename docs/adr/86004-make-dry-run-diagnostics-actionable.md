# ADR-86004: Make Dry-Run Diagnostics and Repo-Memory Validation Actionable at Compile Time

**Date**: 2026-12-08
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [Issue #86001](https://github.com/github/gh-aw/issues/86001), [PR #86004](https://github.com/github/gh-aw/pull/86004)

## Context

Reported by a downstream repository (Cracktro) using `gh aw v1.4.4` (see issue #86001). Three compile-time paths produced failures that did not point to an actionable source change:

- **Dry-run placeholders.** `gh aw compile --dry-run` replaces authored jobs with inert placeholders. The placeholders were emitted as `${{ '' }}`, which the obfuscation lint reports as "Literal string is hidden inside an Actions expression". The user's authored outputs were ordinary `${{ steps.* }}` references, so the warning blamed source that was not at fault. Dry-run validation fails on any warning.
- **Engine release cooldown.** For `engine: pi` without `engine.version`, the compiler checks the pinned default release. The lookup requested the npm abbreviated install metadata (`application/vnd.npm.install-v1+json`), which omits the `time` publication timestamps. The lookup therefore could not verify age, and the warning did not name the endpoint, the cause, or a remedy. Unavailable metadata and a genuine cooldown violation were not clearly distinguished.
- **Repo-memory branch names.** `tools.repo-memory.branch-name: repo-memory` compiled. The `push_repo_memory` job rejected it only at delivery time, after the workflow had already been compiled and dispatched. Errors also did not identify the frontmatter field or location, including entries in an array or flow mapping.

A fourth observation (proxy reads returning PR metadata instead of a diff, or an empty file list) is documented in `github-tools.md`. It is not addressed by code in this PR.

Forces:

- Compiler-generated placeholders are not user source and should not trigger source-level lint findings.
- Cooldown enforcement must stay fail-closed for genuine violations. Unavailable metadata must not be reported as a violation, and must not be silently skipped either.
- Literal branch names can be checked at compile time. Expressions (`${{ ... }}`) resolve only at runtime and must be deferred to the runtime validator (`push_repo_memory.cjs`).
- Wiki repositories legitimately use bare branch names (`main`, `master`, `gh-pages`).
- This PR does not measure how often each failure occurs, or how much larger full npm metadata responses are than abbreviated ones.

## Decision

Move the checks to the earliest point where the information is available, and make each diagnostic name its source.

1. **Placeholders emit plain empty strings.** `makeDryRunJobInert` and `dryRunReferencedOutputs` set placeholder outputs to `''` rather than `${{ '' }}`. A regression test runs the `obfuscation` lint over the rendered dry-run placeholder YAML and requires zero findings.
2. **Cooldown uses full npm metadata and separates failure modes.** `fetchEngineReleaseTime` requests `application/json` (full packument) for npm packages, because only that form includes `time`. A metadata failure produces a warning that includes the target, version, endpoint, and underlying cause, and recommends restoring endpoint access or pinning `engine.version` to a release with a verifiable timestamp. Metadata failure remains a warning, not a cooldown violation.
3. **Literal repo-memory branch names are validated at compile time.** `validateRepoMemoryBranchName` rejects bare names without a namespace (`repo-memory`), empty namespace or suffix segments, and bare `master`, `main`, or `gh-pages` unless `wiki: true` or `target-repo` ends in `.wiki`. Expressions are skipped and deferred to runtime. Errors set `tools.repo-memory.branch-name` (or `tools.repo-memory[N].branch-name` for array entries), and the frontmatter compile path resolves a file line and column.
4. **Documentation** in `engines.md`, `repo-memory.md`, and `github-tools.md` states the remedies. It does not claim that hosted proxy behavior has been fixed.

## Alternatives Considered

1. **Keep `${{ '' }}` and exempt compiler placeholders from the obfuscation lint.** This would keep the emitted dry-run text unchanged, but it weakens a lint rule for all generated expressions. The chosen change removes the trigger at its source. Visible from the diff: the test now asserts that the lint produces no findings for the placeholders.
2. **Keep runtime-only repo-memory validation.** This leaves the status quo, in which invalid names fail after dispatch in the delivery job. Compile-time validation fails earlier and can point at the frontmatter field. Runtime checks remain for expressions, which cannot be resolved at compile time.
3. **Keep abbreviated npm metadata and skip age verification when `time` is missing.** This avoids the larger response, but it would silently skip the cooldown for default Pi versions. The chosen approach verifies age from full metadata and warns with a remedy when the lookup fails.

## Consequences

Positive:

- Dry-run output no longer contains literal-only expressions, so the obfuscation lint no longer flags compiler-generated code.
- Invalid literal repo-memory branch names fail at compile time with the frontmatter field and line, instead of at delivery.
- Cooldown warnings name the endpoint and cause, and the default Pi release is verified against its publication timestamp rather than skipped.

Negative:

- Workflows that used bare repo-memory branch names (for example `branch-name: repo-memory`) now fail to compile. Those workflows must be updated, for example to `memory/...`. Previously they compiled and failed later.
- The dry-run placeholder form changed from `${{ '' }}` to `''`. Any consumer that matched the old literal text must be updated. The test expectations were updated accordingly.
- Full npm packuments are larger than abbreviated metadata. The size cost is not measured in this PR.
- When metadata lookup fails, compilation still succeeds with a warning. Operators must verify release age manually, as documented, so a fail-open path remains for compile-time lookups.

## Open Questions

- Frequency of bare branch names in existing workflows, and the migration impact, are not measured here.
- Hosted recovery for proxy reads (`gh-proxy` returning PR metadata instead of a diff) is not verified by this PR.
