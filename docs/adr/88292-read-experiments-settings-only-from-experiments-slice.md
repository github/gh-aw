# Read experiment settings only from the experiments feature slice

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88292](https://github.com/github/gh-aw/pull/88292)
- **Issue:** [#88267](https://github.com/github/gh-aw/issues/88267)
- **Predecessor:** [ADR 88156: Resolve experiments settings only in the experiments feature slice](88156-resolve-experiments-settings-only-in-experiments-slice.md)

## Context

ADR 88156 moved decoding, validation, and imported broker-setting resolution for the top-level `experiments` frontmatter into `pkg/workflow/feature/experiments`. It kept compatibility copies so that readers could migrate later, and it deferred the CLI reader migration to a follow-up PR.

Until this PR, the same settings were still held in several places:

- `WorkflowData` carried `Experiments`, `ExperimentConfigs`, `ExperimentsStorage`, and `ExperimentsBrokerURL`, which `resolveExperiments` filled from the slice.
- `FrontmatterConfig` carried `Experiments` and `ExperimentConfigs`, which `ParseFrontmatterConfig` decoded separately.
- The CLI experiment loaders (`pkg/cli/experiments_fetch.go`) and forecast metadata (`pkg/cli/forecast_metadata.go`) read the central typed `FrontmatterConfig` copy.

Two copies of the same setting can drift, and the compiler and CLI can then disagree about what a workflow declares. Issue #88267 asks for every reader to use the slice and for the duplicate fields to be removed.

## Decision

Make `workflowData.Slices.Experiments` and `experiments.Decode` the only source for experiment settings:

- **Compiler readers** (experiment steps, cache/repo/broker storage, activation outputs and permissions, adaptive and dynamic model routing, the push-state job, and the usage artifact) read `data.Slices.Experiments` directly. Storage uses `EffectiveStorage()`, and the broker endpoint uses `BrokerURL`.
- **`resolveExperiments`** only writes `Slices.Experiments`. The compatibility copies are no longer written.
- **Central typed settings:** `WorkflowData` drops `Experiments`, `ExperimentConfigs`, `ExperimentsStorage`, and `ExperimentsBrokerURL`. `FrontmatterConfig` drops `Experiments` and `ExperimentConfigs`, and `ParseFrontmatterConfig` no longer decodes `experiments`. The `ExperimentStorageMode` alias and the `ExperimentsStorage*` constants are removed.
- **CLI readers** share one helper, `parseExperimentFrontmatter`. It runs `ParseFrontmatterConfig` for validation first, then calls `experiments.Decode(frontmatter[experiments.FieldName])`. Forecast metadata calls `experiments.Decode` directly.
- **Spec JSON:** `buildExperimentSpecJSON(configs)` serializes the resolved full config map. The bare-variant fallback for names without a config is removed.
- **Ratchets:** `maxWorkflowDataFields` drops from 121 to 117, and `maxFrontmatterConfigFields` drops from 26 to 24.

Experiment syntax, import precedence, storage behavior, and CLI output are unchanged, as stated in issue #88267.

## Alternatives Considered

1. **Keep the compatibility fields and fill them from the slice.** This keeps the status quo with one more sync point. Two copies still exist, and the ratchet caps stay higher. Rejected because the goal is to remove the duplicate state.
2. **Migrate only the compiler and keep the CLI on `FrontmatterConfig.ExperimentConfigs`.** This is a smaller diff, but the CLI would keep a second decoding path and could still disagree with the compiler. Rejected because the issue requires the CLI to use the slice decoder.
3. **Keep the bare-variant fallback in `buildExperimentSpecJSON`.** This would keep the spec text for shorthand declarations byte-for-byte identical. Rejected because the new `buildExperimentSpecJSON` comment states that both shorthand and object declarations resolve to full configs, so the fallback is no longer needed. Keeping it would preserve a second representation of the same data. The cost is the spec-format change listed under Consequences.

## Consequences

Positive:

- The slice is the only decoder and the only copy of experiment settings. The compiler and the CLI use the same resolved values.
- Four `WorkflowData` fields and two `FrontmatterConfig` fields are removed, and the hub field ratchets are tightened to match.
- The CLI keeps its validation step: invalid frontmatter still yields no experiment data. `TestExperimentLoadersIgnoreInvalidFrontmatter` covers this.

Negative:

- `buildExperimentSpecJSON` now always embeds full config objects. Any declaration that previously fell back to a bare variant array now serializes as a config object, which changes the spec text for the pick-experiment step even though variants and weights are the same. This draft does not verify whether any shorthand declaration in practice takes that path, or whether any compiled lock file changes. Issue #88267 requires that recompiling the repository's workflows produces no lock file changes, so reviewers should confirm this before merging.
- Removing `ExperimentStorageMode`, the `ExperimentsStorage*` constants, and the compatibility fields breaks any out-of-tree Go code that referenced them in `pkg/workflow`.
- The `ExperimentConfig` alias for `experiments.Experiment` remains in use, so two names for the same type persist after this PR, as ADR 88156 anticipated.
