# ADR-91959: Set up every job in one place

- **Status:** Draft
- **Date:** 2026-12-22
- **Pull request:** #91959
- **Linked issue:** #91944

## Context

Compiler jobs each resolved the setup action and built their own setup steps. Issue #91944 counts about twenty such call sites, many going through `generateBoundSetupStep`, a helper with ten inputs.

Jobs that need only an identity, such as gateway admission and gateway provenance, could not pass just a workflow name and ID. The setup helper expects a complete `WorkflowData`, so those jobs built a nearly empty workflow to satisfy it. A setting read from that partial workflow could be silently missing.

Connector choices were also looked up during the build rather than handed to the jobs that use them. Lock files must stay byte-for-byte unchanged.

## Decision

Job setup is decided in one place. `workflowSetup` takes a `jobSetup` value that names the job and, when needed, its upstream trace job and artifact-client setting. The returned steps and permission requirements are used together.

Isolated jobs use `identitySetup`, which takes the setup source plus only the allowed workflow name and ID. It does not receive engine metadata or telemetry credentials.

Connector routes are selected once in `buildJobs` through `bindConnectorRoutes`. They reach the jobs that use them through `jobInputs.routes` and `outputJobInputs.routes`.

`DEVGUIDE.md` documents this pattern for new jobs.

Rationale: a single decision point keeps setup steps, permissions, and their order consistent across job kinds and action modes. Giving isolated jobs their own path makes it harder for them to inherit workflow credentials by accident.

## Alternatives Considered

1. **Keep per-job setup calls.** Each job keeps resolving the action reference and calling the setup helper. Rejected: the drift across about twenty call sites is the problem being fixed.
2. **Keep building a partial `WorkflowData` for isolated jobs.** Reuse the full setup helper with a stub workflow. Rejected: missing fields fail silently, and the stub hides what the helper actually requires.
3. **Compute one shared setup result for every job.** Rejected: trace IDs, job names, and the artifact-client flag differ per job, so a shared result would still need per-job changes.

## Consequences

Positive:
- One function decides setup steps, permissions, and ordering for every job kind and action mode.
- Isolated jobs (gateway admission, gateway provenance, structural diffs) receive only the workflow name and ID. Tests assert that they get no engine metadata or OTLP/OIDC credential minting.
- The PR reports that recompiling all 383 workflows left every lock file unchanged, so the refactor preserves behavior.

Negative:
- The change spans about 58 files, including many test call sites, and several function signatures change.
- Contributors must choose between `workflowSetup` and `identitySetup`. Choosing the wrong one could leak credentials or drop trace parents.
- `jobInputs` now carries connector routes, so future jobs must thread routes explicitly.
