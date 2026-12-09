# ADR-86513: Failure-Only Status Comments for Command Workflows

**Date**: 2026-12-09
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [PR #86513](https://github.com/github/gh-aw/pull/86513)

## Context

Command workflows (`slash_command` and `label_command`) currently acknowledge a request with a reaction and post a started comment, then update that comment on completion. Some users want the reaction but no start or success comments. They still need to learn when an accepted command run fails.

Constraints visible in the PR evidence:

- The failure notice must cover failures in any job of the run, including jobs that settle after the agent or conclusion job. The PR states this requirement, and the generated job graph tests cover a custom job (`verify`).
- Commands can be routed through the central command router. The router dispatches the target workflow with `workflow_dispatch`, so the target must determine from dispatch metadata whether it should post. That metadata is untrusted input, and the PR states that it must not direct a privileged comment to another repository.
- Dry-run builds must not post comments.
- The PR reports these checks: `make agent-report-progress`, focused Go compiler tests, a TypeScript check, and 117 JavaScript comment and router tests passed. One parser check was blocked by a sandbox write restriction.

## Decision

Add `on.status-comment: failure-only` for `slash_command` and `label_command` triggers. In this mode:

1. The acknowledgement reaction is kept. The router does not post a started comment, and no completion update is posted.
2. The compiler emits a dedicated `command_failure_status` job. It depends on every other job, runs only when `failure() && !cancelled()`, and only when the pre-activation job has activated the run. It also requires the matching command or label conditions.
3. The job posts one fixed message, `Command workflow failed.`, with a link to the run. It includes no diagnostics.
4. For router-dispatched runs, `add_workflow_run_comment.cjs` gates the comment in the script. It checks that the event repository matches the workflow repository, and that the matched command or trigger label is one the workflow declared.
5. The mode is rejected unless the workflow has a `slash_command` or `label_command` trigger. The job is not emitted in dry-run builds.

The notice is a separate job, not a change to the conclusion job, because the requirement is that it waits for the full job graph.

## Alternatives Considered

The PR description does not record which alternatives were discussed. The following are inferred from the diff and are the realistic options the design implies:

1. **Post the failure notice from the conclusion job.** Rejected. The PR requires that failures after the agent or conclusion job still count. A notice inside conclusion cannot wait for jobs that settle after it.
2. **Post a failure notice from a failure step in the agent job.** Rejected. This misses failures in downstream jobs such as safe outputs and custom jobs. It would also require comment permissions in the agent job.
3. **Keep the existing boolean status comments and set `status-comment: false`.** Rejected. This removes all status comments, including the failure signal.

## Consequences

### Positive

- Successful, cancelled, skipped, and unrelated runs stay quiet, and the acknowledgement reaction is kept.
- A failed command run gets one short comment with a link to the run. Diagnostics are not copied into the comment.
- Direct and router-dispatched slash and label commands use the same user-facing behavior.

### Negative

- Each opted-in workflow gets one extra job. That job waits for the whole graph, which adds runner time and delays the final signal.
- The failure job needs `issues: write` or `discussions: write` when GitHub tokens are used. It runs with a broader permission set than the rest of the graph.
- Router gating depends on the `aw_context` payload and on two environment variables that carry label configuration. This is more moving parts than the existing started-comment path.
- The name `command_failure_status` is reserved. Workflows with a custom job of that name fail to compile.

## Verification Plan

- Compiler tests assert that the failure job exists for each command variant, has the expected `needs` and `if`, and is absent in dry-run builds.
- Script tests assert the fixed failure body, and that router-dispatched events for other repositories or unmatched labels post nothing.
- Before merge, a maintainer should confirm that a live command run that fails after the conclusion job produces the notice.
