# ADR-89423: Use the installed engine version throughout the prepared agent

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Engine installation can select a default version (for example, Gemini can choose its default when installation steps are generated) even when the workflow does not declare a version. The compiler stored that selection in per-compile state and then re-applied it with `withInstalledEngineVersion` at six call sites across job building, YAML preparation, main-job generation, and installation. Each stage had to know the rule for merging the declared and installed versions.

Earlier setup steps must still see the declared version, which may be empty. Later jobs must still receive the selection through compile state, as before. Linked issue #89418 requires that the preparation result be used directly and that a failure or retry not modify the supplied engine settings.

This decision builds on [ADR-89284](89284-return-durable-plan-with-prepared-agent.md), which made the prepared agent the carrier of the durable plan.

### Decision

Installation remains the only source of the selected version. Engine installation returns the prepared agent with a `data` field that holds the workflow data in effect after installation. `generateMainJobSteps` returns that data, and `generateEngineExecutionSteps` and `generateAgentRunSteps` read `data` and `engine` from the prepared agent rather than taking `data` as a separate argument.

The compiler still records `compileState.installedEngineVersion` for later jobs and metadata, but it sets that value once in `buildMainJob`. The per-stage `withInstalledEngineVersion` calls are removed, and the helper becomes a pure function of the workflow data and the version it is given.

A failed preparation does not change the caller's engine settings. The selection first becomes available after installation has generated its steps, and before durable planning and MCP setup.

### Alternatives Considered

1. **Keep re-applying compile state at each stage.** This keeps the current signatures, but each of the six call sites must repeat the merge rule, and the main job still reads the version from compile state rather than from the preparation result.
2. **Pass the installed version as an explicit parameter through each generator.** This avoids carrying a copied `WorkflowData`, but every stage must still combine the declared and installed values, and the signatures of several generators would change.
3. **Resolve the version before installation.** This was rejected because installation must remain the only source of the decision, and issue #89418 excludes resolving a version early.

### Consequences

**Positive:**
- The main job reads the post-installation settings from one place, `preparedAgent.data`, and the six re-application sites are removed.
- Tests cover explicit, installation-default, and no-selection engines, check steps before and after installation, and confirm that a failed preparation leaves the caller's engine config unchanged.

**Negative:**
- `generateMainJobSteps` now returns data, and many test call sites change accordingly.
- Two sources of the version remain: `compileState.installedEngineVersion` for later jobs and `preparedAgent.data` for the main job. If one is updated without the other, they can diverge.
- Callers must use `agent.data` rather than the original `data` pointer after installation, or they will see the declared version only.
