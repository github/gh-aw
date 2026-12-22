# ADR-91701: Build Memory and State Jobs From Their Own Inputs

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91701, issue #91695, ADR-91690 (build pinned steps without a compiler)

## Context

The builders for cache, drive and repo memory, ledger changes, experiment state, evaluations, saved evaluation state and routing history were compiler methods. Testing one of these jobs required a compiler even when the job needed only a few settings and action versions.

Two further problems follow from this shape:

- Setup, checkout, cleanup, and ledger steps were assembled inside each builder, so a job's inputs were hard to see.
- Information that a later check needs, such as which App tokens a job generated, was recorded in compiler state as a side effect of building the job. Issue #91695 asks for it to be returned with the job.

Forces that constrain the design:

- Compiled jobs, permissions, conditions, and warnings must not change, including trial, dry run, and sample builds (issue #91695 acceptance criteria).
- The timing of state saves is out of scope, and the agent, safe output, and detection jobs are not changed (issue #91695 non-goals).
- Generated lock files must not change.

## Decision

Each memory and state job builder returns the job and takes only the inputs it needs:

- the build's action references (`actionrefs.References`) for its pinned steps
- a prepared setup (`stateJobSetup`) and, where needed, a cleanup step
- the runner placement and the few workflow facts it uses, passed as values or as a small per-job input struct (for example `routingHistoryInput` or `usageArtifacts`)

Where a job mints App tokens, the builder also returns their origins (`appTokenOrigins`) with the job, so a later check reads them from the result.

The compiler prepares setup, checkout and dependencies. For repo memory, daily usage ledger preparation returns ordered steps and identifies the store that writes the ledger. The trusted job downloads memory, resets the untrusted ledger, hydrates and updates it, then pushes the stores. Only the selected store receives the writer flag.

## Alternatives Considered

1. **Keep compiler-bound builders and record App token origins in compiler state (status quo).** Each job would still need a compiler to be built and tested, which is the problem in issue #91695. Recording origins as a side effect also makes the later check depend on build order. Not chosen.
2. **Pass one shared settings object to every builder.** A single struct would be simpler to call, but each job would receive fields it does not use, and the dependency would be harder to bound. The PR gives each builder its own input (`routingHistoryInput`, `usageArtifacts`, `stateJobSetup`). Not chosen.

## Consequences

### Positive

- The converted jobs can be built and tested without a compiler. `TestPushRepoMemoryWithoutCompiler` builds the repo memory job from explicit inputs and checks its App token origins and step order.
- The caller collects the returned App token origins in the existing validation state. The standalone builders do not mutate compiler state.
- `DEVGUIDE.md` gives contributors one pattern for new state-saving jobs.

### Negative

- Each builder has a longer parameter list or its own input struct, and the `prepare*` and `build*` halves must be kept in sync when a setting changes.
- The main check that compiled output is unchanged is the existing compile and lock-file tests. This PR adds one direct test, for the repo memory job.
- The agent, safe output, and detection jobs still use the compiler-bound pattern.

This decision was reviewed by the PR author.
