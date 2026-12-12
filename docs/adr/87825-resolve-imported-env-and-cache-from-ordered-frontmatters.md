# ADR-87825: Resolve Imported `env` and `cache` from Ordered Markdown Frontmatters

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87819](https://github.com/github/gh-aw/issues/87819), [PR #87825](https://github.com/github/gh-aw/pull/87825)

## Context

Shared Markdown workflows contribute `env` and `cache` configuration through `imports:`. The import resolver serialized each import's `env` and `cache` into dedicated `ImportsResult` fields: `MergedEnv` (newline-delimited JSON), `MergedEnvSources` (env key to import path), and `MergedCaches` (JSON strings). The compiler's env and cache merge and `gh aw doctor` secret scanning (`pkg/cli/doctor_tokens.go`) each parsed those strings back into maps. A typed `cache` field on `FrontmatterConfig` duplicated the same data and was not read.

Issue #87819 asks to remove this round trip. The compiler and `gh aw doctor` should read `env` and `cache` directly from the ordered imported frontmatters. Duplicate imported `env` keys must still be rejected at the shared import boundary with the same error, `gh aw doctor` must report the same secrets, and compiled lock files should not change. Imported `jobs` and `services` are out of scope.

## Decision

1. The import accumulator stops building `env` and `cache` strings. `ImportsResult` drops `MergedEnv`, `MergedEnvSources`, and `MergedCaches`. The accumulator drops `envBuilder`, `envSources`, and `caches`.
2. Duplicate top-level `env` keys across two imports are rejected during import extraction by `validateImportedEnvConflicts`. It compares each key against earlier entries in `ImportsResult.Frontmatters`. The error message is unchanged.
3. `mergeEnv(topEnv, frontmatters)` merges imported `env` maps in frontmatter order, then applies the main workflow's `env` last so the main workflow overrides imported values.
4. `collectImportedEnvSources` derives key-to-import-path provenance from the same ordered frontmatters. It feeds connector inference validation and the lock-header env listing. Main-workflow keys are labeled `(main workflow)`.
5. `mergeImportedCaches` reads `cache` from each imported frontmatter in order, skips absent or empty-map values, and places them before the main workflow `cache`. `validateFrontmatterCacheShape` validates the raw `cache` value. The typed `FrontmatterConfig.Cache` field and its `ToMap()` emission are removed.
6. `gh aw doctor` (`scanDoctorImportedTokens`) scans imported `env` from `imports.Frontmatters` rather than `imports.MergedEnv`.
7. Hub field-count ratchets are lowered to match: `ImportsResult` 43 to 40, `importAccumulator` 40 to 37, `FrontmatterConfig` 45 to 44.

## Alternatives Considered

- **Keep the serialized `MergedEnv` and `MergedCaches` fields (status quo).** Every consumer keeps reparsing the same data, and the unused typed `cache` field remains. Not chosen because the issue asks to retire these fields.
- **Replace the strings with typed per-import `env` and `cache` structs on `ImportsResult`.** This removes the JSON round trip but adds a parallel data model next to `Frontmatters`, which already holds the ordered source data. Not chosen.
- **Generalize into a single deep merge of all frontmatter fields in the resolver.** This is broader than the issue and would pull in `jobs`, `services`, and other fields the issue keeps out of scope. Not chosen.

## Consequences

### Positive

- Removes three import-resolver fields and one unused typed field. Lowering the hub field-count caps prevents silent regrowth.
- One ordered source (`ImportsResult.Frontmatters`) feeds both the compiler and `gh aw doctor`, so they report the same env and secrets.
- The issue's acceptance criteria call for unchanged lock files. This draft has not verified that.

### Negative

- Provenance and conflict detection now depend on `Frontmatters` order. First-wins in `collectImportedEnvSources` and prior-only comparison in `validateImportedEnvConflicts` are correct only while that order is stable.
- Non-map `env` values in imports are skipped by type assertion instead of being parsed and rejected here. Correctness therefore relies on upstream schema validation, which this diff does not show.
- `FrontmatterConfig.ToMap()` no longer emits `cache`. Any caller that reads `cache` from that map would lose the key.
