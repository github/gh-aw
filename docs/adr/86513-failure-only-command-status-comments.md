# ADR-86513: Failure-Only Status Comments for Command Workflows

**Date**: 2026-12-09
**Status**: Accepted
**Deciders**: pelikhan (PR author)
**Related**: [PR #86513](https://github.com/github/gh-aw/pull/86513)

## Context

Command workflows (`slash_command` and `label_command`) currently acknowledge a request with a reaction and post a started comment, then update that comment on completion. Some users want the reaction but no start or success comments. They still need to learn when an accepted command run fails.

- The failure notice must cover the whole run, including user jobs that run after the conclusion job. The conclusion job must continue to report integrity at its existing point in the job graph.
- The central command router invokes target workflows with `workflow_dispatch`. The target must validate the dispatch metadata before posting; that untrusted input must not direct a privileged comment to another repository.
- Dry-run builds must not post comments.

## Decision

Add `on.status-comment: failure-only` for `slash_command` and `label_command` triggers. In this mode:

1. The acknowledgement reaction is kept. The router does not post a started comment, and no completion update is posted.
2. The compiler emits a dedicated `command_failure_status` job. It depends on every other job, runs only when `failure() && !cancelled()`, and only when the pre-activation job has activated the run. It also requires the matching command or label conditions.
3. The job calls a dedicated notification entry point that posts the fixed message `Command workflow failed.` with a link to the run. It includes no diagnostics.
4. For router-dispatched runs, the script checks that the event repository matches the workflow repository and that the dispatch matches either the command confirmed by pre-activation or a configured label and event.
5. The mode is rejected unless the workflow has a `slash_command` or `label_command` trigger. The job is not emitted in dry-run builds.

## Alternatives Considered

- **Reuse the conclusion job.** This would avoid a separate job, but a notice inside conclusion cannot observe a failure in a user job that depends on it. Reordering conclusion would change when integrity is reported and could create a dependency cycle.
- **Add a dedicated terminal job (chosen).** This waits for all other jobs, including user jobs after conclusion, without changing conclusion or its integrity reporting.

## Consequences

### Positive

- Successful, cancelled, skipped, and unrelated runs stay quiet, and the acknowledgement reaction is kept.
- A failed command run gets one short comment with a link to the run. Diagnostics are not copied into the comment.
- Direct and router-dispatched slash and label commands use the same user-facing behavior.

### Negative

- Each opted-in, non-dry-run workflow gets one extra job. On a qualifying failure, the job uses runner time and the notice arrives only after the rest of the graph settles.
- The failure job uses the configured activation authentication. When it can use `GITHUB_TOKEN`, the job receives only the issue or discussion write permissions required by the configured events, plus `contents: read` for checkout.
- The job inherits the activation environment so environment-scoped credentials remain available, including GitHub App credentials where configured. Environment protection rules can also delay or prevent the notice.
- In failure-only workflows, `command_failure_status` is reserved for the generated job; a custom job of that name conflicts with it.

## Verification

- Compiler tests assert that the failure job exists for each command variant, has the expected `needs` and `if`, and is absent in dry-run builds.
- Script tests assert the fixed failure body, and that router-dispatched events for other repositories or unmatched labels post nothing.
- Before review, the PR reported passing `make agent-report-progress`, focused Go compiler tests, a TypeScript check, and 117 JavaScript comment and router tests. One parser check was blocked by a sandbox write restriction.
- No live workflow run was tested. Before merge, verify that a command run with a user job that fails after conclusion posts exactly one notice without changing integrity reporting. Include an activation environment with environment-scoped credentials to verify that authentication works and observe any protection rules.
