# Resolve experiments settings only in the experiments feature slice

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-13
- **PR:** [#88156](https://github.com/github/gh-aw/pull/88156)
- **Issue:** [#88146](https://github.com/github/gh-aw/issues/88146)

## Context

The top-level `experiments` frontmatter (bare-list or object form, plus the reserved `storage` and `broker-url` keys) was decoded in two places: central frontmatter parsing and the compiler orchestrator. Imported broker settings were serialized by the import accumulator into a per-feature `MergedExperiments` JSON-lines string, then merged back by patching a copy of the raw frontmatter map before storage mode and broker endpoint were read. The feature-slice migration needs one owner for this setting. The CLI readers are large in number and are deferred to a follow-up PR, so existing compatibility fields must stay populated.

## Decision

Move decoding, validation, imported broker-setting merging, and storage/broker resolution into `pkg/workflow/feature/experiments`:

- `Decode` decodes the main `experiments` section.
- `DecodeImport` reads only `storage` and `broker-url` from imported frontmatters.
- `Resolve` applies precedence across ordered imports, and experiment definitions come only from the main workflow.

A compiler adapter (`resolveExperiments` in `pkg/workflow/feature_experiments.go`) writes the resolved output into the existing compatibility fields (`ExperimentConfigs`, `Experiments`, `ExperimentsStorage`, `ExperimentsBrokerURL`). Central typed parsing delegates to the same decoder. The raw-map patching helper and the `MergedExperiments` producer are removed.

The workflow schema continues to enforce the minimum variant count in both forms before decoding. Metric references and other semantic checks remain at the compiler boundary so standalone frontmatter readers can still load experiment metadata.

## Alternatives Considered

1. **Keep the import merge in the generic import accumulator.** This leaves two decoders (central parsing and the compiler) and keeps the string-based merge format that the slice would have to re-parse. Import precedence would stay split across two owners.
2. **Migrate every reader in the same PR.** This would remove the compatibility fields immediately, but it widens the change to more than twenty files, including two CLI commands. The linked issue splits this into two PRs so each stays reviewable.

## Consequences

Positive:

- One decoder owns `experiments`, and imported broker precedence (including shadowed invalid imported URLs) is covered by slice unit tests.
- Raw frontmatter is no longer mutated during compilation, and the import-time JSON serialization is removed.

Negative:

- Compatibility fields and type aliases (for example `ExperimentConfig` aliasing `experiments.Experiment`) remain until the follow-up reader migration, so two names exist for the same types.
- CLI commands keep reading the central typed compatibility field until that follow-up lands.

The workflow drift check passed on the implementation commit. The ownership change does not change compiled workflow lock files.

Reviewed by the PR author.
