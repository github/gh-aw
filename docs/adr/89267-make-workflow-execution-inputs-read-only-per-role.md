# Make workflow execution inputs read-only for each role

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89267](https://github.com/github/gh-aw/pull/89267)
- **Issue:** [#89253](https://github.com/github/gh-aw/issues/89253)

## Context

Each execution role has its own inputs: the main agent, threat detection, standalone evals Decisions, and custom graders. The compiler builds these inputs, and renderers then read them while emitting workflow steps.

Two problems follow from how this is structured today:

- **Shared mutable settings.** Renderers could change settings that another step later reads. For example, installing a detector temporarily replaced its runtime settings, so unrelated steps could observe the swapped values.
- **Convention, not enforcement.** Issue #89253 notes that any file in the main compiler package can construct or mutate a role struct directly. Per-role constructors and "exclude this field" comments are the only guard.

ADR-88379 introduced narrow `DecisionsInput` and `GraderJobInput` types and an `EngineRun` projection. Those types still live inside the main compiler package, so the boundary is not enforced by Go's package system.

Constraints:

- Compiled output must not change. The PR reports identical compiler JSON and byte-identical lock files for all 381 workflows.
- The compiler decides which settings each role receives. Renderers must not decide this.

## Decision

1. **Leaf package.** Move the role inputs to `pkg/workflow/agentrun`. It consumes the resolved model and feature types without importing `pkg/workflow`.
2. **Unexported fields and per-role constructors.** Every role is built through an explicit constructor:
   - `NewMain` projects the resolved workflow for the main agent.
   - `NewDetection` takes explicit `DetectionOptions`. These options cannot grant agent tools, MCP servers, or skipped questions.
   - `NewEvalsEngine` exercises legacy engine rendering in tests, not standalone Decisions.
   - `NewDecisions` builds standalone Decisions input with no engine configuration.
   - `NewGraderJob` builds custom grader job input with no workflow authentication or telemetry.
3. **Read-only accessors.** Renderers read through accessor methods that return copies (`maps.Clone`, `slices.Clone`, and the reflection-based `snapshot`). Writes are not exposed.
4. **Independent variants.** Rendering variants (`WithModel`, `WithVersion`, `WithoutRouting`, `ForSubagent`, `WithGatewaySandbox`, `WithInstallNode`) return new values. They never edit a shared run.
5. **Boundary copies.** Executions snapshot their inputs. Synchronous policy checks use `MainSettings` to borrow the resolved model and copy only what they read. This avoids repeatedly copying the entire model catalogue. Runs keep only the selected connector domains, inference flag and Azure reader secret names, never connector plans.

## Alternatives Considered

1. **Keep the types in `pkg/workflow` with unexported fields and accessors.** Rejected. Code in the same package can still construct and mutate the structs, which is the gap issue #89253 describes.
2. **One shared execution struct with optional role fields.** Rejected. Optional fields let any caller set a forbidden field, such as tools or workflow auth on a grader (issue #88376).
3. **Temporarily swap settings during a render, then restore them.** This is the previous detector-install pattern. Rejected. Steps that run during the swap see the wrong settings, and the restore depends on convention.
4. **Snapshot with a JSON round trip.** Rejected. It drops non-serialized fields and changes numeric types, as noted in `snapshot.go`.

## Consequences

**Positive**

- Go's package boundary stops `pkg/workflow` from setting role input fields directly. Only the constructors can populate them.
- Renderers receive copies. Installing a detector no longer changes settings that another step sees.
- Per the PR evidence, compiler JSON and all 381 lock files are byte-for-byte identical, so this refactor introduces no output drift.

**Negative**

- The package carries many accessor methods and per-field copying code. Each new setting needs a constructor, accessor, and copy update.
- `snapshot` copies only settable (exported) fields. Unexported reference fields inside nested values remain shared, so new types must keep their reference state exported or be handled explicitly.
- Reflection adds runtime cost to each copy and makes the copy behavior depend on reflection semantics.
- A synchronous policy view must not be retained across changes to its source model.

Reviewed by the PR author.
