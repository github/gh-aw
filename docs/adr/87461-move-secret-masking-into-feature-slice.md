# ADR-87461: Move `secret-masking` into a Feature Slice

**Date:** 2026-12-12
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** #87461
**Related Issue:** #87455

## Context

Custom `secret-masking` steps were handled outside the feature-slice pattern:

- The main workflow's section was read by a raw extractor (`extractSecretMaskingConfig`) that silently dropped entries that were not objects.
- Imported `secret-masking` sections were serialized as newline-delimited JSON into `importAccumulator.secretMaskingBuilder`. `MergeSecretMasking` split that text by newlines and decoded it a second time, silently skipping any entry that failed to decode.
- The result lived in a separate `SecretMasking *SecretMaskingConfig` field on `WorkflowData`. Redaction step generation, lint and template-injection checks, dry-run safety checks, the Azure connector hook check, and sandboxed run-step placement each read that field or its steps directly.
- `gh aw doctor` scanned the import resolver's merged text for secret references.

Issue #87455 asks for this feature to move into a standalone slice with one decoder, following the earlier slice work (ADR-87097, ADR-87445). Imported steps must keep their current order: main workflow steps first, then each import's steps in import order.

## Decision

Make `pkg/workflow/feature/secretmasking` the single owner of `secret-masking` decoding and ordering:

- **Decoding:** `secretmasking.Decode(section)` decodes one workflow's `secret-masking` section. It accepts `steps` as `[]any` or `[]map[string]any`, returns a zero config for empty or nil shapes, and returns an error for non-object sections, non-list steps, or non-object or nil step entries.
- **Ordered merge:** `secretmasking.Resolve(main, imports)` returns main steps first, then each import's steps in import order.
- **Compiler adapter** (`pkg/workflow/feature_secret_masking.go`): `resolveSecretMasking` validates sandboxed run-step placement on each decoded source before flattening, preserving source-local step indices. The adapter runs in the settings-features phase and stores only the resolved `Config` in `WorkflowData.Slices.SecretMasking`.
- **Compatibility and errors:** Shared imports retain legacy case-insensitive matching of `steps`. Imported decoding and placement errors name the source import. The main workflow's malformed entries also fail instead of being ignored.
- **Import resolver:** `MergedSecretMasking` and its accumulator builder are removed, so the resolver no longer serializes or re-parses this section.
- **CLI (`gh aw doctor`):** Doctor scans each ordered import's authored `secret-masking` section directly. It keeps reporting secret references in valid and malformed imports, and it does not depend on the compiler slice.
- **Cleanup:** The `SecretMasking` field on `WorkflowData`, the raw extractor, and `MergeSecretMasking` are removed. All consumers read `Slices.SecretMasking` through `secretMaskingSteps` and `hasSecretMaskingSteps`.

## Alternatives Considered

1. **Keep the status quo** (raw extractor, newline-delimited JSON import merge, and a second decode in `MergeSecretMasking`). Rejected. Decoding and ordering stay split across the import resolver and the compiler, and malformed entries are still skipped without a message.
2. **Fix only the silent skip in `MergeSecretMasking`** and keep serialized import text. Rejected. It would report errors from the existing merge without giving the feature one decoder, and the import resolver would still carry this section as text.
3. **Keep the flattened `SecretMasking` field alongside the slice** during migration. Rejected. Two sources for the same steps invite drift between redaction, lint, dry-run, and placement checks.

## Consequences

### Positive

- One decode point for main and imported `secret-masking`. Slice unit tests cover decoding shapes, malformed entries, and ordered merging.
- Malformed imported entries fail compilation with the import named, instead of being dropped silently.
- All compiler consumers read one resolved value, so they cannot disagree about which steps apply.
- The import resolver no longer serializes or re-parses this section.

### Negative

- **Behavior change:** Workflows whose main or imported `secret-masking` entries are malformed, and which previously compiled with those entries ignored, now fail to compile.
- Doctor still reads imported `secret-masking` sections directly. This is a deliberate second reader, but it is one more place that depends on the section's authored shape.

### Verification

- Local validation recompiled all repository workflows with no lockfile changes. Lint, impacted unit tests, Wasm goldens, and integration test compilation passed.

Reviewed by the PR author.
