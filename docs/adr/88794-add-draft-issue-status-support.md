# ADR-88794: Add Experimental Draft Issue Status Support

**Date**: 2026-12-15\
**Status**: Draft\
**Deciders**: pelikhan (PR author; not yet confirmed by review)\
**Related**: [PR #88794](https://github.com/github/gh-aw/pull/88794), [GitHub Draft issues announcement](https://github.com/github/issues/discussions/26144)

## Context

Workflows create repository issues through `create-issue` and move them through native planning statuses with `set-issue-status`. Today every workflow-created issue starts in an open planning status such as `Backlog`, so an agent-proposed item looks ready to start as soon as it exists.

GitHub now offers a native `Draft` issue status. A draft issue is an open repository issue, not a private issue and not a Projects draft item. The PR body states that the feature should let workflows propose work without marking it ready to start, in the same way the pull-request draft policy works.

Forces:

- Draft is a preview API surface. Its availability, names, and numeric IDs can differ by repository, and the API's Draft ID `0` must not be treated as a universal value.
- The work queue reads statuses by category. It must keep using `Backlog` even when GitHub lists `Draft` first.
- Authorization for status changes is fail-closed. Draft must not bypass status allowlists, close or reopen permissions, or the reopen rule for closed issues.
- Existing workflows must not change behavior unless they opt in.

## Decision

Add Draft support as an opt-in, experimental feature. The gate has these parts:

- **Opt-in in the main workflow only.** `features.draft-issues: true` must be set in the main workflow. Imports cannot enable it. Without it, requests for `Draft` fail at compile time or at runtime with an error that names the flag.
- **Enforced creation.** `safe-outputs.create-issue.draft: true` creates issues in `Draft` regardless of the status the agent requests. `draft: false` rejects `Draft`. Draft still has to pass `allowed-statuses`.
- **Status changes.** When enabled, `set-issue-status` can move an issue to `Draft` if `allowed` permits it. Moving a closed issue to `Draft` still requires `allow-reopen: true`.
- **Category rule.** Draft must belong to the `backlog` category. Name resolution stays case-insensitive. The numeric ID `0` is accepted only for the Draft status, never as a generic selector.
- **Work queue.** The work queue ignores Draft when it chooses the status for each category, so `Backlog` remains its backlog status.
- **Failure behavior.** Missing preview support, ambiguous names, unknown categories, and API errors all fail closed. There is no fallback to state-only updates.

## Alternatives Considered

1. **Backlog plus a `draft` label.** Labels are free-form and nothing enforces them. A label would not appear in native status views, and the work queue would still treat the issue as ready. Rejected because the decision needs an enforced, native signal.
2. **GitHub Projects draft items.** Project drafts are private to a project and are not repository issues. They do not show in issue search, cannot be created through the existing issue handler, and fall outside the PR's stated goal. Rejected.
3. **Prompt-level guidance only.** Asking agents to avoid "ready" wording gives no guarantee at the handler level. Rejected.
4. **Enable Draft for all workflows without a flag.** This would change existing behavior for workflows that already use the status APIs and would expose a preview API to every workflow. Rejected in favor of an explicit opt-in while the feature is experimental.

## Consequences

Positive:

- Agent-proposed work can be created in a native, non-ready state, and `draft: true` enforces that state at creation.
- Authorization stays fail-closed. Draft cannot bypass allowlists, close or reopen rules, or the work queue's category mapping.
- Existing workflows keep their current behavior unless they set the flag. The schema, feature registry, and documentation are updated together.

Negative:

- The feature depends on a preview GitHub API. Workflows will fail closed when it is unavailable in a repository, and the token needs access to Draft.
- The status resolver has more branches (Draft opt-in, ID `0` handling, backlog-only category check), which adds maintenance cost.
- `is:draft` does not find draft issues during the preview. Users must search with `status:Draft`.
- Because the feature is experimental, the flag, names, and behavior may change before it is stable.

## Validation Notes

- Evidence in the PR: changes to `create_issue.cjs`, `set_issue_status.cjs`, `planning_status.cjs`, `work_queue_issue_api.cjs`, the Go compiler and handler registry, the experimental feature registry, the schema, and the reference docs. Tests cover opt-in rejection, enforced creation, the allowlist check against Draft, the closed-issue reopen rule, and the work queue's `Backlog` mapping.
- Not verified in this review: the PR's own validation report says `make agent-report-progress` passed, but no live issue was created.
