# ADR-89543: Assemble activation and the main agent on the build's graph

**Date**: 2026-12-17\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Admission, activation and the main agent job are built by the compiler. Before this change, those builders read the compiler's own state while they assembled jobs: the engine registry, the markdown source path, the engine binding and the job graph and step-order tracker. Examples include `generateCheckoutGitHubFolderForActivation`, `activationSparseCheckoutExtraPaths`, `generateAndValidateYAML` and `buildMainJobOutputs`.

[Issue #89529](https://github.com/github/gh-aw/issues/89529) asks that the current build assemble these jobs on its own graph. The builders already know which work they produce and should not have to find a current graph or step tracker on the reusable compiler. A checkpoint prepared before a later upload depends on redaction being recorded in the same build's step history, so that history must belong to the build.

[ADR-89449](./89449-start-job-tracking-only-when-assembling-workflow-jobs.md) starts job tracking inside `buildJobs` and discards it in `finishRun`. This decision builds on that lifecycle.

### Decision

Initial assembly passes an explicit `jobInputs` value. It embeds the build's `engineBinding` and carries `markdownPath`. The value is passed to `buildJobs`, the admission and provenance jobs, the pre-activation and activation builders, and the main agent builder (`buildMainJob`). These builders take the engine registry, source path and validated engine binding from their inputs rather than from `Compiler` fields.

Admission and activation see the declared engine version. The main agent uses activation's deferred prompt bindings. Redaction is checked against the agent's own uploads, including any durable checkpoint.

Only after the agent job is added do later builders receive the same graph and step history through the run (`builderInputs()`). They also receive the post-installation workflow settings and the activation result. They do not receive the agent's durable plan. `finishRun` discards the trackers without allocating replacements.

### Alternatives Considered

- **Keep reading the graph, trackers, registry and engine binding from the reusable compiler and reset them between builds.** This is the previous shape. It keeps a per-build lookup on a shared object, which the issue asks to remove. Its isolation depends on every reset happening in the right order.
- **Pass one combined build context to every builder from the start.** The diff separates values that exist only after activation and agent assembly, such as the activation result and post-installation settings, from the initial inputs. A single up-front context would either be incomplete or change after it was handed out. The PR does not record a comparison, so this rationale is inferred from the two-phase split in the diff.

### Consequences

**Positive**

- Each builder's dependencies appear in its signature, so tests can construct the exact inputs they need through `builderInputs()` or `engineBinding`.
- Redaction-before-upload checks are scoped to the build's own step history. A failed build followed by a successful one starts from fresh trackers.

**Negative**

- The change touches about 110 files, mostly through signature updates in builders and tests. It is a wide diff to review.
- Builders run in two phases with different input sets. Readers of the graph must run after assembly starts. Starting tracking again would discard jobs and the evidence used for redaction checks. Misordering could read values that have not been set yet.

---

*Drafted by the Design Decision Gate for [PR #89543](https://github.com/github/gh-aw/pull/89543). Requires author review before merge.*
