# ADR-89284: Return the durable plan with the prepared agent

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

An engine that can resume a session supplies installation steps, execution steps and a list of session files. The compiler used to store that plan in per-compile state. Preparing another agent on the same compiler cleared the previous plan, even if the first agent had not run yet.

This decision supersedes only the durable plan placement in [ADR-87476](87476-move-compile-scratch-data-into-per-compile-state.md). Other per-compile state is unchanged.

### Decision

Main agent preparation builds the durable plan once, after installation selects an engine version and before MCP setup selects safe-output input variables. Those variables must not appear in the prepared execution steps. Parsing still checks the engine declaration independently so invalid workflows keep their original diagnostics.

Preparation rejects a missing plan, empty execution steps or invalid file paths for a durable workflow. It returns the validated plan on `preparedAgent.durablePlan`. Only ordinary jobs proceed without one.

The plan lasts through restore, execution, staging, redaction, validation and checkpoint upload for that main job. Threat detection starts a fresh session.

### Alternatives Considered

1. **Reset the compiler field between workflows.** This protects sequential compiles but still ties execution to whichever agent was prepared last.
2. **Rebuild the plan at execution time.** This repeats engine work and can include inputs that were unavailable before MCP setup.

### Consequences

Callers must pass the prepared agent to execution. In return, a failed compile needs no plan cleanup, and a second preparation cannot replace the first agent's steps. Checkpoint formats, retention and sample replay do not change.

*Reviewed by the PR author.*
