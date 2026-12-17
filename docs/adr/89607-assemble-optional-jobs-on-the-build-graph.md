# Assemble optional jobs on the build's graph

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89607](https://github.com/github/gh-aw/pull/89607)
- **Issue:** [#89598](https://github.com/github/gh-aw/issues/89598)

## Context

Activation, agent and safe-output builders already receive the build's graph.
Other builders relied on the compiler installing that graph before they ran.
For example, repository memory must download the temporary ID map only if
this build actually added a consolidated safe-output job. The configuration
alone cannot answer that question.

## Decision

Pass the same `JobManager` to each producer in the existing order. The scheduled
queue job still precedes output jobs. After outputs, add evaluations, apply
built-in pre-steps, then add custom jobs, persistence jobs, experiment reporting
and routing history. Custom jobs also use the build's source path and engine
binding to determine which jobs must precede activation.

Once all persistence builders succeed, append their explicit dependencies to
`conclusion` in the existing order. Drive memory is not in that list. It joins
the remaining eligible jobs in the later alphabetical pass.

Only then hand the graph to the compiler for completion. Apply built-in
dependency overrides before completing `conclusion`'s dependencies. Add the
command failure reporter afterwards so it can observe all prior jobs without
introducing a cycle. This does not move permission checks or change which
jobs are eligible.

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
- A failed assembly never reaches completion. `TestOptionalJobsUseSuppliedGraphAfterConflict`
  checks the first conflicting name and builds enabled and disabled workflows
  on fresh graphs with the same compiler.
- Each optional family can be tested on a fresh graph, including disabled,
  conflicting, and enabled cases, without installing a compiler-wide graph.

Negative:

- Completion and rendering still require the compiler to hold the graph.
  This change isolates producers, not the full compilation.
- A failed assembly leaves jobs added before the failure in the discarded graph.
  Callers must not reuse that graph.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
