# ADR-88715: Keep Core Workflow Settings Without Retaining the Frontmatter Decoder Result

**Date:** 2026-12-14
**Status:** Draft
**PR:** [#88715](https://github.com/github/gh-aw/pull/88715)
**Related issue:** [#88713](https://github.com/github/gh-aw/issues/88713)

## Context

`WorkflowData` carried the full typed decoder result in a `ParsedFrontmatter *FrontmatterConfig` field. Several compiler paths read only a few values from it:

- label validation read `ParsedFrontmatter.Labels`
- resource validation read `ParsedFrontmatter.Resources`
- threat-detection diagnostic suppression read `ParsedFrontmatter.ThreatDetectionSuppressions`
- timeout formatting read `ParsedFrontmatter.TimeoutMinutes` during YAML section extraction

Because the field was required by these readers, the code also needed workarounds: the dry-run path made a copy of the decoder result, and setup-only and lint paths built `&WorkflowData{ParsedFrontmatter: &FrontmatterConfig{}}` placeholders so they would not dereference nil. The PR diff removes 125 lines that reference `ParsedFrontmatter` across 55 changed files, mostly tests and setup helpers. Linked issue #88713 asks for the remaining live readers to move onto direct core fields and for the field to be deleted before a later layout change.

The central decoder and its validation must remain for parse-only callers. Decode-only fields and the feature-slice wrapper are out of scope.

## Decision

Core settings that the compiler still needs are stored directly on `WorkflowData`, and `ParsedFrontmatter` is removed.

1. `buildInitialWorkflowData` copies `Labels`, `Resources`, and `ThreatDetectionSuppressions` from the parsed frontmatter onto new `WorkflowData` fields.
2. The timeout is formatted once during construction into the existing `WorkflowData.TimeoutMinutes` string (`"timeout-minutes: " + value`). The second read in `extractYAMLSections` is removed.
3. The dry-run copy in `dryRunConclusionData` and the placeholder `ParsedFrontmatter` values in setup-job and gateway/lint helpers are removed. Setup-only callers construct `&WorkflowData{Name: ...}` directly.
4. Engine, tools, safe outputs, connectors, triggers, and Actions settings remain in their typed compiler subsystems. The `FrontmatterConfig` decoder stays for parse-only callers.

Evidence: `pkg/workflow/workflow_data.go` adds `Labels`, `Resources`, and `ThreatDetectionSuppressions`; `workflow_builder.go` populates them and formats `TimeoutMinutes`; `labels_validation.go`, `compiler_lint.go`, and `compiler.go` read the new fields; `compiler_development.go` drops the frontmatter copy.

## Alternatives Considered

1. **Keep `ParsedFrontmatter` and add nil-safe accessors.** Each reader would check for a nil decoder result. This keeps the full decoder result attached to every compile and leaves the dry-run copy and placeholder construction in place. It was rejected because it preserves the coupling that the linked issue asks to remove.

2. **Pass `*FrontmatterConfig` as an explicit argument to each validator and formatter.** Readers would receive only the decoder result they need, and `WorkflowData` would no longer carry it. This still threads the full typed decoder result through call sites, including setup-only paths that have no use for it. It was rejected because it does not remove the placeholder construction, and it spreads the decoder type into functions that only need a few values.

## Consequences

**Positive**

- `WorkflowData` no longer retains the decoder result, which removes the dry-run frontmatter copy and the placeholder `&FrontmatterConfig{}` construction in several setup and lint paths.
- Timeout expressions are formatted once during construction, so the YAML section extraction no longer has a second read path for timeout values.
- Label, resource, and threat-detection suppression readers depend on direct typed fields rather than a nested config struct.

**Negative**

- `WorkflowData` gains three fields. Future readers of core settings must look at `WorkflowData` rather than a single decoder struct.
- Timeout formatting now happens in the builder. Any change to timeout rendering must update the builder, not only the YAML section extractor.
- The change touches 55 files, most of them tests. Compatibility depends on the offline differential gate, Wasm golden tests, and full workflow recompilation, which the PR reports as passing with no lock-file changes. Those results are not independently re-verified in this ADR.
