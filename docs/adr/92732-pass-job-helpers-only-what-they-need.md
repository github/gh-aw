# ADR-92732: Pass Job Helpers Only What They Need

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92732, issue #92726

## Context

The compiler builds the activation, pre-activation, and main jobs through helpers that were written against the whole workflow. Many of them took the `compilation` receiver or the full `WorkflowData` even when they read only a few settings. For example, deciding whether a trigger needs its own concurrency group only needs the triggers and the author's concurrency setting, not the whole workflow. Issue #92726 asks to finish narrowing these inputs. Its scope is job order, permissions, concurrency, time limits, and activation settings. Steps inside the jobs are out of scope.

## Decision

Job-building helpers take only the values they read.

- Activation job helpers share an `activationJobBuildContext` that carries activation-only state. Helpers such as `addActivationEngineOutputs` and `buildActivationPermissions` take that context plus the specific inputs they need.
- Helpers that do not use compiler state become free functions. Examples are `buildMainJobCondition`, `buildMainJobDependencies`, `shouldAddCheckoutStep`, and `buildPreActivationBaseIfCondition`.
- Explicit parameters replace whole-object reads. Examples are `buildMainJobEnv(engines, utcOffset, data)` and `ensureStoragePermissions(warn, jm, data)`, where the warning sink is passed as a function instead of the compilation.
- Unused inputs are removed.

The refactor must preserve job order, permissions, conditions, time limits, warnings and errors. Compare compiled lock files byte for byte and exercise settings not covered by the repository workflows with focused tests.

## Alternatives Considered

1. **Keep whole-object signatures (status quo).** Every helper keeps taking `compilation` and `WorkflowData`. This needs no churn, but hides which settings each job depends on. It also keeps the scope exceptions the issue asks to remove.
2. **One shared job-context struct for all jobs.** A single struct would carry every job's inputs and be passed everywhere. This is simpler to wire, but it recreates the coupling problem: any job can read any setting. The PR instead scopes context per job, starting with activation.

## Consequences

**Positive**

- Each helper's dependencies are visible in its signature. Tests can supply trigger settings without constructing a complete workflow.
- Unused inputs and scope exceptions are removed, so the linter has fewer exceptions to maintain.

**Negative**

- Passing the workflow separately from mutable job state adds parameters to helpers that need both.

Reviewed by the PR author.
