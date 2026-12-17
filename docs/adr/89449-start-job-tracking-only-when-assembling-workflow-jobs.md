# ADR-89449: Start job tracking only when assembling workflow jobs

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

Creating a compiler host, parsing a source and restoring the idle host each allocated a job graph, a step-order tracker and an artifact tracker. An editor inspecting several documents paid this cost without generating any jobs. [Run isolation](./88818-isolate-per-workflow-run-state.md) already kept successive builds independent.

[Issue #89434](https://github.com/github/gh-aw/issues/89434) asks for job tracking to begin at an explicit point in the build, with each build starting from an empty graph and independent step tracking. The artifact tracker had no remaining readers, so it is unused state.

### Decision

`buildJobs` creates a fresh `JobManager` and `StepOrderTracker` before adding the first job. Both fields are nil on idle hosts, on newly cloned workers and during parsing. Removing the unused compiler field does not change the standalone artifact API.

Initial assembly takes the graph, step history, source path and validated engine binding directly. Admission and activation see the declared version. The main agent uses activation's deferred prompt bindings and checks redaction against its own uploads, including any durable checkpoint.

Only after the agent is added do later builders receive that same graph and step history through the run. They also receive the post-installation workflow settings and activation result, not the agent's durable plan. `finishRun` discards the trackers without allocating replacements.

### Alternatives Considered

- **Keep eager construction and reset between builds.** This still prepares a graph and step tracker for parse-only and idle compilers, which is the cost the issue asks to remove.
- **Create the trackers on first access.** A read of the graph would then silently start compilation and hide the lifetime boundary, which the issue explicitly rules out.

### Consequences

Parsing, idle hosts, and teardown no longer allocate job or step tracking state, and consecutive or failed-then-successful builds start from fresh trackers. Tests can check the construction boundary directly.

Readers must run after assembly starts. Starting tracking again would discard jobs and the evidence used to check redaction before uploads. Tests exercising an individual builder use `newJobBuilderCompiler` or explicitly start tracking on their configured host.

---

*Drafted by the Design Decision Gate for [PR #89449](https://github.com/github/gh-aw/pull/89449) and reviewed by the PR author.*
