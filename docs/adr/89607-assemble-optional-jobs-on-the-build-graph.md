# Assemble optional jobs on the build's graph

- **Status:** Draft
- **Deciders:** rabeckett (PR author, to confirm)
- **Date:** 2026-12-17
- **PR:** [#89607](https://github.com/github/gh-aw/pull/89607)
- **Issue:** [#89598](https://github.com/github/gh-aw/issues/89598)

## Context

Evaluation, memory, experiment, routing-history, scheduled work-queue, and
custom frontmatter jobs were added by builders that read the compiler's
installed job graph. That graph was whichever one the compiler most recently
installed, so these builders could not tell which jobs belonged to the workflow
being compiled. Completion steps that change shared jobs, such as appending to
`conclusion`'s `needs`, ran interleaved with job creation. A later error could
therefore leave earlier changes on the installed graph. Issue #89598 asks these
producers to use the build's own graph while keeping their eligibility rules and
the first reported error unchanged.

## Decision

Optional job builders take the build's `*JobManager` as an explicit argument.
This covers evaluations, built-in pre-step augmentation, frontmatter custom
jobs, repo, ledger, cache, and drive memory, experiment state and reporting,
routing history, and the scheduled work-queue job. `buildJobs` runs them in
`assembleOptionalJobs` after the activation, agent, and output jobs are added.
Their existing eligibility rules do not change.

Completion is a separate phase. After every optional family has been added,
`buildJobs` installs the graph on the compiler and runs `finalizeBuiltJobs`.
That pass applies built-in needs augmentation, enforces that `conclusion` runs
last, adds the command failure reporter (which depends on every other job), and
applies the permission and annotation passes. Memory, experiment-state, and
evaluation-state jobs append their names to `conclusion` during assembly, after
all of them have been added successfully.

Assembly and completion have a clear boundary. If assembly fails, the new graph
is discarded before completion runs, and the compiler's installed graph is not
replaced. Jobs added before the failing builder stay in that discarded graph,
but no completion change is applied to it.

## Alternatives Considered

- **Keep installing the graph on the compiler before optional assembly.**
  Builders would keep reading whichever graph is installed. A failed build would
  also leave a partial graph installed until cleanup.
- **Pass one shared mutable build context to every builder.** This hides which
  inputs each job family needs. Explicit `*JobManager` arguments keep each
  dependency visible in the signature. This is the same trade-off rejected in
  [ADR-89543](./89543-assemble-activation-and-agent-on-build-graph.md).
- **Run completion inside each builder as its job is added.** Conclusion-last
  ordering and the failure reporter must observe every job, including jobs added
  later, so they cannot run early.

## Consequences

Positive:

- Custom and optional jobs resolve `needs` against the agent and output jobs of
  the build being compiled. A duplicate name is reported by the builder that
  adds it.
- A failed assembly never reaches completion. Conclusion's `needs` and the
  failure reporter are not changed by a partial build. The new
  `TestOptionalJobsUseSuppliedGraphAfterConflict` test covers this case.
- Each optional family can be tested on a fresh graph, including disabled,
  conflicting, and enabled cases, without installing a compiler-wide graph.

Negative:

- Many helper signatures gain a `jobs *JobManager` parameter. The test helper
  file now wraps two production functions under their old names
  (`buildCustomJobs`, `buildPushRepoMemoryJob`), and those wrappers can drift
  from the production code.
- Assembly and completion must stay in step. A new optional family that appends
  to `conclusion` or must run before the failure reporter has to follow the same
  boundary.
- A failed assembly leaves jobs added before the failure in the discarded graph.
  Callers must not reuse that graph.

---

*Drafted by the Design Decision Gate for [PR #89607](https://github.com/github/gh-aw/pull/89607). Review and complete before merging.*
