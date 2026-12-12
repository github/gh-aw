# ADR-87825: Resolve Imported `env` and `cache` from Ordered Markdown Frontmatters

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87819](https://github.com/github/gh-aw/issues/87819), [PR #87825](https://github.com/github/gh-aw/pull/87825)

## Context

Shared Markdown workflows contribute `env` and `cache` configuration through `imports:`. The import resolver serialized each import's `env` and `cache` into dedicated `ImportsResult` fields: `MergedEnv` (newline-delimited JSON), `MergedEnvSources` (env key to import path), and `MergedCaches` (JSON strings). The compiler's env and cache merge and `gh aw doctor` secret scanning (`pkg/cli/doctor_tokens.go`) each parsed those strings back into maps. A typed `cache` field on `FrontmatterConfig` duplicated the same data and was not read.

Issue #87819 asks to remove this round trip. The compiler and `gh aw doctor` should read `env` and `cache` directly from the ordered imported frontmatters. Duplicate imported `env` keys must still be rejected at the shared import boundary with the same error, `gh aw doctor` must report the same secrets, and compiled lock files should not change. Imported `jobs` and `services` are out of scope.

## Decision

1. The import accumulator stops building `env` and `cache` strings. `ImportsResult` drops `MergedEnv`, `MergedEnvSources`, and `MergedCaches`. The accumulator drops `envBuilder`, `envSources`, and `caches`.
2. Duplicate top-level `env` keys across two imports are rejected during import extraction by `validateImportedEnvConflicts`. A temporary key-to-path index avoids rescanning earlier imports and is not returned with the result. The error message is unchanged.
3. `mergeEnv(topEnv, frontmatters)` merges imported `env` maps in frontmatter order, then applies the main workflow's `env` last so the main workflow overrides imported values.
4. `collectImportedEnvSources` derives key-to-import-path provenance from the same ordered frontmatters. It feeds connector inference validation and the lock-header env listing. Main-workflow keys are labeled `(main workflow)`.
5. `mergeImportedCaches` reads `cache` from each imported frontmatter in order, skips absent or empty-map values, and places them before the main workflow `cache`. Cache shape is still checked when validating parsed frontmatter, including normalization of typed Go containers to preserve the previous validation behavior. The unused typed `FrontmatterConfig.Cache` field and its `ToMap()` emission are removed.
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
- Validation on [the initial implementation commit](https://github.com/github/gh-aw/commit/89552759afa9ab97fc9af5c127cf618e0a052838) compiled all 379 repository workflows without lock-file drift and passed the Wasm golden tests. The conflict index changes only how the parser finds the same duplicate keys.

### Negative

- Provenance and conflict detection rely on the resolver preserving `Frontmatters` order. The compiler and `gh aw doctor` continue to skip non-map imported `env` values, as they did when those values failed to decode into a map.

_Reviewed by the PR author._
