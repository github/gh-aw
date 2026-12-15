# ADR-89093: Group Feature Outputs Behind Typed Producers

**Date**: 2026-12-15
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89089](https://github.com/github/gh-aw/issues/89089)

---

### Context

Post-agent assembly and prompt construction gather feature outputs in shared hubs.

Before this change, the MCP scripts feature was checked in two places. `collectArtifactPaths` added `constants.TmpMcpScriptsLogsDir` when `data.Slices.MCPScripts.Enabled()` was true. `generateSummarySteps` separately emitted the "Parse MCP Scripts logs for step summary" step under the same condition. Changing how that feature publishes logs or summaries meant coordinating both checks.

The central prompt builder (`collectPromptSections` in `pkg/workflow/unified_prompt_step.go`) also read many feature slices directly. Cache, drive, ledger, and repo memory sections, and the ledger-entry guidance, were assembled inline.

Issue #89089 asks for each feature to return its related outputs together as concrete typed values. The shared builders call those producers in a fixed code order so generated YAML order does not change. The issue rules out a generic plugin registry, an untyped contribution bag, and per-feature render packages.

This pilot is limited to MCP scripts post-agent outputs and existing prompt sections. The offline compiler compatibility checks, Wasm golden tests, and repository workflow drift check passed with no lock-file changes.

### Decision

A feature that contributes post-agent artifacts, summary steps, or prompt sections exposes a small concrete producer that returns those outputs together:

- `buildMCPScriptsPostAgentOutputs` returns `postAgentOutputs{artifactPaths, summaryStep}` from the MCP scripts config and an action-pin lookup. `collectPostAgentOutputs` (renamed from `collectArtifactPaths`) appends the artifact paths. `generateSummarySteps` writes the summary step at its existing position.
- `buildMemoryPromptSections` returns the cache, drive, ledger, and repo sections in the existing order. It adds the ledger-entry guidance after the repo section, as before.
- Other prompt producers (`buildPlaywrightPromptSections`, `buildPRContextSections`, `buildSafeOutputsPromptSections`, `buildGitHubToolSection`, and similar) return `PromptSection` values.

The shared builders retain cross-feature policy, ordering, and placement. Producers receive the relevant settings and explicit inputs they need. The MCP scripts producer reuses the compiler's cached pin lookup and shared script renderer; the builder retains ARC/DinD path rewriting.

### Alternatives Considered

1. **Keep separate checks in the artifact collector and the summary generator (status quo).** Rejected. The PR removes these two checks. Keeping them leaves one feature's outputs split across two hubs, which is the problem described in issue #89089.
2. **Use a generic plugin registry or an untyped contribution bag.** Rejected. Issue #89089 lists this as a non-goal. Dynamic dispatch would hide ordering and weaken the typed outputs.
3. **Move each feature's YAML rendering into its own package.** Rejected. Issue #89089 lists per-feature render packages as a non-goal. This PR keeps rendering in `pkg/workflow` and returns the summary step as a string.

### Consequences

**Positive**

- The MCP scripts log artifact and summary step come from one function. They can be tested directly (`TestMCPScriptsPostAgentOutputs`, `TestMCPScriptsPostAgentPlacement`).
- Memory prompt sections come from one producer. Ledger-entry guidance stays tied to the repo memory section.
- Ordering stays explicit in the shared builders, and generated lock files stay unchanged.

**Negative**

- `summaryStep` is still a pre-rendered YAML string. The producer still owns YAML text, so the separation between data and rendering is partial.
- Ordering depends on call order in the shared builders, not on the type system. Prompt ordering and post-agent placement tests guard it, but a reorder would not fail to compile.

Reviewed by the PR author: @rabeckett.
