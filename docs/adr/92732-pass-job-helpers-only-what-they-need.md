# ADR-92732: Pass Job Helpers Only What They Need

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92732, issue #92726

## Context

The compiler builds the activation, pre-activation, and main jobs through helpers that were written against the whole workflow. Many of them took the `compilation` receiver or the full `WorkflowData` even when they read only a few settings. For example, deciding whether a trigger needs its own concurrency group only needs the triggers and the author's concurrency setting, not the whole workflow. Issue #92726 asks to finish narrowing these inputs. Its scope is job order, permissions, concurrency, time limits, and activation settings. Steps inside the jobs are out of scope.

The PR touches 153 files under `pkg/workflow` (+1093 / −1164 lines) and removes 100 lines of scope exceptions in `pkg/linters`.

## Decision

Job-building helpers take only the values they read.

Concrete shape, as visible in the diff:

- Activation job helpers share an `activationJobBuildContext` that carries activation-only state. Helpers such as `addActivationEngineOutputs` and `buildActivationPermissions` take that context plus the specific inputs they need.
- Helpers that do not use compiler state become free functions. Examples are `buildMainJobCondition`, `buildMainJobDependencies`, `shouldAddCheckoutStep`, and `buildPreActivationBaseIfCondition`.
- Explicit parameters replace whole-object reads. Examples are `buildMainJobEnv(engines, utcOffset, data)` and `ensureStoragePermissions(warn, jm, data)`, where the warning sink is passed as a function instead of the compilation.
- Unused inputs are removed.

Job order, permissions, conditions, and time limits stay the same. Lock files stay byte-for-byte unchanged, and warnings and errors stay unchanged. These are the acceptance criteria in issue #92726 and the PR body. This ADR does not verify them. The CI results are the evidence for that.

## Alternatives Considered

1. **Keep whole-object signatures (status quo).** Every helper keeps taking `compilation` and `WorkflowData`. This needs no churn, but hides which settings each job depends on. It also keeps the scope exceptions the issue asks to remove.
2. **One shared job-context struct for all jobs.** A single struct would carry every job's inputs and be passed everywhere. This is simpler to wire, but it recreates the coupling problem: any job can read any setting. The PR instead scopes context per job, starting with activation.

## Consequences

**Positive**

- Each helper's dependencies are visible in its signature, which makes it easier to reason about and to test in isolation. Test helpers such as `newActivationStepsTestContext` now return the narrow context directly.
- Unused inputs and scope exceptions are removed, so the linter has fewer exceptions to maintain.

**Negative**

- The change is wide (153 files in `pkg/workflow`), so review and rebase effort is high.
- Call sites carry more parameters. A subtle ordering, permission, or condition change could slip through unless the byte-identical lock-file check catches it.
