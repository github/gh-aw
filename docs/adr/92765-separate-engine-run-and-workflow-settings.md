# ADR-92765: Separate Engine Run and Workflow Settings

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92765, issue #92755

## Context

The agent and a detector can run in the same workflow with different tools and time limits. A helper accepting either a workflow or an engine run can silently select the main agent's settings when the caller meant to ask about a detector.

Not every setting belongs to a run. An imported detector declares its own runtime prerequisites, but the workflow that imports it supplies the action pins.

## Decision

Pass the selected `*EngineRun` to internal helpers that need run-specific settings. Pass the relevant section or value for workflow questions, such as the feature map or a job timeout. Keep the source of action pins explicit and independent of runtime selection.

Keep `HasMCPServers` and `GetMCPCLIPathSetup` compatible with both workflow and run callers. External engines use these entry points, so the conversion to a concrete run happens inside the public adapters.

## Alternatives Considered

- Keep the shared input throughout the compiler. This leaves the choice between the agent and detector implicit.
- Convert every workflow to a main run. This would tie workflow checks and source pins to agent settings even when the agent is not involved.
- Require runs at the public boundary too. This would break existing workflow callers.

## Consequences

Callers must select the appropriate run or source document explicitly. Tests can exercise detector settings independently of the agent. The public adapters still need coverage for both input forms. Generated workflows, diagnostics and timeout defaults must remain unchanged.

---

Reviewed by the PR author.
