# Assemble detection and safe outputs on the supplied graph

- **Status:** Draft
- **Deciders:** rabeckett (PR author); pending review
- **Date:** 2026-12-17
- **PR:** [#89542](https://github.com/github/gh-aw/pull/89542)
- **Issue:** [#89533](https://github.com/github/gh-aw/issues/89533)

## Context

Detection, structural-diff capture, and safe-output job assembly used to add
jobs to and read jobs from the compiler host's `jobManager`. They also resolved
engines through the host's `engineRegistry` and `engines` fields. The generated
graph therefore depended on whatever job collection and engine adapters the
compiler happened to hold at that moment.

Issue #89533 requires these decisions to work on a supplied graph, using the
actual activation and dependency results rather than a host-owned job
collection. Several forces apply:

- When activation is absent, detection must not wait for an activation
  artifact or treat the agent's prompt copy as the original instructions.
- A custom handler can need a prerequisite job that the agent never received.
- Work-queue workflows and suppressed outputs must keep their current behavior.
- Detection policy, artifact trust, tool authorization, and dependency
  eligibility must not change.

## Decision

Pass an explicit `outputJobInputs{jobs, engines, markdownPath}` value into the
output path. `buildJobs` supplies the graph it has already built. Structural
analysis, detection, and safe-output assembly add their jobs to that supplied
graph, and they no longer read `c.jobManager` from the compiler.

Each build binds engines with `c.newEngineBinding()`, which clones the host's
engine catalog for that build. The separate detector resolves its engine
through that binding (`assembleDetectionJob`, `generateBoundSetupStep`, and
`pinServicesFor(engines)`), so it uses the same engine registrations that the
build validated. `buildSafeOutputsJobNeeds` becomes a free function that reads
the supplied graph. Generated checkout origins stay with the job that emitted
them for final validation. `pkg/workflow/README.md` documents what these jobs
consume.

## Alternatives Considered

- **Keep reading `c.jobManager` and `c.engineRegistry` from the host.** This is
  the smallest change, but output depends on mutable compiler state. Two graphs
  built on the same host can then share jobs or engine adapters. The issue's
  acceptance criteria require that isolation.
- **Annotate jobs with metadata that later stages read.** Stages could
  communicate through job annotations. The issue rejects this: decisions must
  use the actual activation and dependency results.
- **Clone the whole compiler for each graph.** This would isolate state without
  changing signatures. It would also hide which inputs each stage consumes, so
  the host dependency would stay implicit. This option is inferred from the
  diff and was not discussed in the PR.

## Consequences

Positive:

- Each build has its own graph and engine binding. Tests can compare activation
  present and absent, a custom handler prerequisite, a work-queue workflow, and
  a suppressed output on the same host without shared job state.
- Each stage's inputs appear in its signature (`outputJobInputs`, `engineBinding`,
  `jobs`), so a reader can see what the stage depends on.

Negative:

- The change touches 43 files and renames several assembly functions, such as
  `buildSafeOutputsJobs` to `assembleOutputJobs` and `buildDetectionJob` to
  `assembleDetectionJob`. Test-only shims in `compiler_test_helpers_test.go`
  keep the old names alive, so two call paths must stay aligned.
- Each build now clones the engine catalog through `newEngineBinding()`. The PR
  does not include a measurement of that added per-build cost.
