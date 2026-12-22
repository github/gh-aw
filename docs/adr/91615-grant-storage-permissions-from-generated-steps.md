# ADR-91615: Grant Storage Permissions From Generated Steps

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91615, issue #91588, ADR-91554 (same construction-time approach for generated step settings)

## Context

A job needs storage permissions (`drives`, `id-token`, `actions`) only when gh-aw adds a restore or save step that uses them. Before this change, the compiler decided this by scanning each job's rendered step text for strings such as `actions/gh-drives-preview/checkout@`, `actions/gh-drives-preview/commit@`, and `id: durable_checkpoint`.

Issue #91588 and PR #91615 describe the result. A custom job that declared only `contents: read` and called the drive checkout action itself also received `id-token: write` and drive access. A step that happened to share the durable checkpoint step's ID received `actions: read`. The author never asked for either grant.

The issue's acceptance criteria require:

- Jobs that restore drive memory get read access, and only jobs that save it get write access. This covers pre-activation, custom jobs that restore memory, the agent job, and the separate update job.
- A durable session restore grants `actions: read` only when that step is generated into the job.
- An author's own drive step gets only the permissions the job declares. The compiler warns when permissions are missing and names them.
- Existing overrides, restrictions, and other permission sources are unchanged, and generated jobs keep their current permissions.

Non-goals: changing when memory or sessions are restored, or combining permissions from unrelated sources.

Unknown: the PR evidence does not show whether any existing repository workflow depends on the old implicit grant.

## Decision

Record storage access when the compiler builds the step that needs it, not by searching rendered text. Each `Job` carries a `storageRequirements` value:

- `drive`: `read` when a generated restore step is emitted (pre-activation, a custom job with drive-memory restore, or the agent job's mount). `write` when a generated commit step or the separate update job publishes drive changes.
- `durableRestore`: set only when the generated durable checkpoint restore step is emitted.

`ensureStoragePermissions` applies these values after overrides and before jobs are rendered. A job with no requirement is left unchanged. A generated restore does not downgrade a job that already declares `drives: write`.

Author-written drive steps are inspected only to determine the access they need: `checkout` needs read, and `checkout` with `write: true` or `commit` needs write. They do not trigger a generated grant. If the job lacks the needed permissions, the compiler warns and names the ones to add (`contents: read`, `id-token: write`, `drives: read` or `drives: write`).

## Alternatives Considered

1. **Keep text matching and exclude author-written steps.** The compiler would still search rendered YAML for action names and step IDs. Rejected: an author-written step can still match, and results depend on text layout, the failure mode ADR-91554 removed.
2. **Require authors to declare all storage permissions and never grant generated ones.** Generated restore and save steps would fail without author changes. Rejected: it changes permissions for generated jobs, which the issue excludes.
3. **Grant `drives: write` and `id-token: write` to any job that calls a drive action.** Simple to implement, but it gives write access to jobs that only restore. Rejected by the issue's acceptance criteria.

## Consequences

Positive:

- Generated restore steps get read access, and only generated save paths get write access. The update job keeps write access.
- A custom job that declares only `contents: read` and calls the drive checkout no longer receives `id-token` or drive access silently. It gets a warning that names the missing permissions.
- A step whose ID matches `durable_checkpoint` no longer grants `actions: read` to unrelated jobs.
- Permission decisions are made where each step is built, and unit tests cover each case.

Negative:

- Custom jobs that relied on the old implicit grant may lose access at runtime until their author declares the permissions. The drive memory docs include a release note for this.
- Author-written step fields (`uses`, `with.write`) are still read to decide which warning to emit, so one structural check remains.
- The change adds a return value to `generateRuntimeAndWorkspaceSetupSteps`, `buildActivationHooksMemoryRestoreSteps`, and `generatePostAgentCollectionAndUpload`, and their callers and tests must be updated.
