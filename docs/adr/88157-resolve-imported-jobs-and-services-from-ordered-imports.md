# ADR-88157: Resolve Imported Jobs and Services from Ordered Markdown and YAML Imports

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88144](https://github.com/github/gh-aw/issues/88144), [PR #88157](https://github.com/github/gh-aw/pull/88157)

## Context

Both Markdown shared workflows and imported `.yml`/`.yaml` GitHub Actions workflows can contribute `jobs` and `services`. Before this change, the import resolver handled the two formats differently:

- YAML-imported jobs and services were serialized into JSON/YAML string builders (`MergedJobs`, `MergedServices`) during import processing.
- Markdown frontmatter `jobs` and `services` were read from ordered frontmatters, with a separate central copy of the typed fields.
- Preserving one breadth-first (BFS) encounter order across both formats relied on concatenating those string builders.

The JSON round trip also changed native YAML scalars. `fetch-depth: 1` in `shared/pageindex.md` was emitted as `fetch-depth: 1.0` in `daily-doc-updater.lock.yml` and `spec-librarian.lock.yml`.

`gh aw doctor` secret scanning read the merged string fields, so it had to stay in step with any change to how they are built.

Issue #88144 asks for YAML imports to be exposed as structured entries that share the Markdown encounter order, with the merged string fields removed. The forces are:

- Cross-format precedence and injected-step ordering must not change. The main workflow still wins, and duplicate imported service IDs retain the legacy behavior of skipping imported services.
- `gh aw doctor` must report the same secrets as before.
- The import resolver should not hold two homes for the same `jobs` and `services` data.

The two `fetch-depth` corrections are intentional exceptions to the issue's byte-identical lock-file goal. Preserving the source YAML integer avoids adding a conversion solely to reproduce the old serialization artifact.

## Decision

1. **Expose YAML imports as structured entries.** `ImportsResult.YAMLWorkflowImports` holds one `ImportedYAMLWorkflow` per imported `.yml`/`.yaml` file, with `Path`, `Sequence`, `IsCopilotSetupSteps`, `Jobs`, `SetupSteps`, and `Services`. Values stay as native `map[string]any`/`[]any`, so there is no JSON round trip.
2. **Share one encounter sequence.** `importAccumulator.nextImportSequence()` returns `len(frontmatters) + len(yamlWorkflowImports) + 1`. Markdown frontmatters and YAML imports therefore share one 1-based BFS order, which is recorded at encounter time rather than reconstructed later.
3. **Merge `jobs` and `services` from generic inputs.** The compiler reads imported jobs and services directly from `Frontmatters` (Markdown) and `YAMLWorkflowImports` (YAML), keeping main-workflow precedence.
4. **Retire the jobs and services string fields.** Remove `MergedJobs` and `MergedServices` from `ImportsResult`, along with `jobsBuilder` and `servicesBuilder` from the accumulator and the unused central typed copies. The existing merged Copilot setup steps remain populated until the separate step-field migration; the structured entries carry setup steps for that later migration.
5. **Doctor scans the same inputs.** `scanDoctorImportedTokens` scans `jobs` and `services` from ordered Markdown frontmatters and from `YAMLWorkflowImports`, so it reports the same secrets as before.

## Alternatives Considered

1. **Keep the JSON/YAML string builders and fix only number formatting.** This is the smallest change and keeps the existing concatenation-based ordering. It keeps two parallel representations and the round-trip risk that caused the `fetch-depth: 1.0` regression. Rejected.
2. **Keep a separate YAML import list with its own ordering, merged at compile time.** This leaves the Markdown path untouched. However, it needs two sequence spaces to be reconciled after the fact, so the merged order is reconstructed instead of recorded when imports are encountered. Rejected.
3. **Keep `MergedJobs` and `MergedServices` as derived compatibility fields.** This avoids changing consumers. It keeps two homes for the same data, which the field-count ratchet tests (`maxImportsResultFields`, `maxImportAccumulatorFields`) are meant to prevent. Rejected.

## Consequences

**Positive:**
- Native YAML types survive the import path. `fetch-depth: 1` is preserved in the generated lock files without a JSON round trip.
- One encounter sequence defines precedence across Markdown and YAML imports, and it is recorded rather than inferred.
- Two string builders and two merged fields are removed. The ratchet constants are lowered (`maxImportsResultFields` 35 → 34, `maxImportAccumulatorFields` 32 → 31).
- `gh aw doctor` scans the same secrets through structured inputs. A new test covers mixed Markdown and YAML `jobs` and `services` imports.

**Negative:**
- Two generated lock files change (`daily-doc-updater.lock.yml`, `spec-librarian.lock.yml`), each only to preserve the original integer.
- Consumers must read two ordered collections (`Frontmatters` and `YAMLWorkflowImports`) and respect `Sequence`. This puts more responsibility on call sites.
- Ordering regressions are the main risk across the parser, workflow compiler, and CLI. Mixed-format tests and the Wasm golden tests mitigate that risk.

Reviewed by the PR author.
