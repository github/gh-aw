# ADR-89543: Assemble activation and the main agent on the build's graph

**Date**: 2026-12-17\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

[ADR-89449](./89449-start-job-tracking-only-when-assembling-workflow-jobs.md) gave every build a fresh job graph and step history. Initial job builders still needed the compiler to have those objects installed before they could run. [Issue #89529](https://github.com/github/gh-aw/issues/89529) asks them to work directly with the build's inputs. For example, only redaction recorded in the same build can establish that a durable checkpoint was ready to upload.

### Decision

`buildJobs` supplies a fresh graph and step tracker to `buildInitialJobs`. The source path and validated engine binding travel together in `jobInputs`. Builders that need only the registry or the source path receive just that input.

Admission and activation see the declared engine version. The main agent uses activation's deferred prompt bindings. Redaction is checked against the agent's own uploads, including any durable checkpoint.

Only after the agent job is added does `buildJobs` attach that same graph and step history to the run for later builders. They receive the post-installation workflow settings and the activation result, not the agent's durable plan. `finishRun` discards the trackers without allocating replacements.

### Alternatives Considered

- **Keep the graph on the compiler throughout assembly.** A failed build would still leave a partially assembled graph installed until cleanup.
- **Share a mutable context across all builders.** Activation results and the installed engine version become available at different times. Returning each result explicitly keeps earlier jobs from seeing later settings.

### Consequences

Tests can retain a graph after a duplicate job error and retry on the same host with independent step history. Later builders still depend on the run, so the handoff must preserve the original graph and tracker rather than starting either again.

---

*Drafted by the Design Decision Gate for [PR #89543](https://github.com/github/gh-aw/pull/89543) and reviewed by the PR author.*
