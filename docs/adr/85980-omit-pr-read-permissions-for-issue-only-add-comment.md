# ADR-85980: Omit Pull Request Read Permissions for Issue-Only add-comment Workflows

**Date**: 2026-12-08
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [Issue #85669](https://github.com/github/gh-aw/issues/85669), [PR #85980](https://github.com/github/gh-aw/pull/85980)

## Context

A workflow that sets `safe-outputs.add-comment.pull-requests: false` and targets a known issue still gets `pull-requests: read` in its generated safe-outputs and conclusion jobs, and in the GitHub App tokens those jobs mint. The compiler adds that read through `addPRLifecycleReadPermission` and `computeConclusionJobPermissions` whenever the trigger set could involve a pull request. A GitHub App that has `Issues: write` but no Pull requests permission then fails with HTTP 422 (issue #85669).

Forces:

- Least-privilege App tokens should carry only the permissions the configured outputs need.
- PR reads must stay when a PR can still be the target or when another output needs them. That covers `target: "*"`, a reusable workflow's `"triggering"` target, PR-capable or `issue_comment` triggers, and independent PR outputs such as `close-pull-request` or `create-pull-request`.
- Runtime lifecycle and failure checks (`pr_lifecycle.cjs`, `handle_agent_failure.cjs`) call `pulls.get` and PR search. In issue-only mode they need the Issues API, and optional PR metadata lookups must be skipped without weakening fail-closed state checks.
- The issue-or-PR question is answerable at compile time only for explicit targets and `issues`-triggered workflows. An unknown target must keep PR reads.

## Decision

Add `addCommentHasKnownIssueTarget` in `pkg/workflow/add_comment.go`. It returns true only when all of these hold:

- `pull-requests` is explicitly `false`, `issues` is not disabled, and `discussions` is not enabled;
- no other safe output resolves to a PR read or write permission;
- no PR-capable trigger (`pull_request`, `pull_request_target`, `pull_request_review`, `pull_request_review_comment`) or `issue_comment` trigger is declared;
- the target is an explicit value other than `"*"`, or is `""`/`"triggering"` on an `issues`-triggered workflow that is not also `workflow_call`.

When it returns true, the compiler:

- omits PR read from the safe-outputs and conclusion job permissions, and from the App token `permission-pull-requests` input;
- sets `GH_AW_ISSUE_ONLY="true"` on the safe-outputs job and on the `handle_agent_failure` step.

In issue-only mode, `pr_lifecycle.cjs` and `handle_agent_failure.cjs` read state through `issues.get` instead of `pulls.get`. They skip optional PR search and metadata enrichment and still fail closed on lookup errors. Otherwise, behavior is unchanged.

## Alternatives Considered

1. **Add an explicit configuration field** (for example `target-type: issue`). This is unambiguous, but the existing `pull-requests: false` plus an explicit target already expresses the intent, so the PR adds no new field.
2. **Drop PR reads whenever `pull-requests: false` is set.** This is simpler, but it would break `target: "*"`, reusable-workflow `"triggering"` targets, PR-capable triggers, and independent PR outputs that still need PR access.
3. **Keep PR reads and document the App permission requirement.** This needs no compiler change, but least-privilege Apps stay unusable for issue-only comments.

## Consequences

Positive:

- Issue-only comment workflows can run with a GitHub App that has only `Issues: write`. Generated jobs and tokens stop requesting PR permissions.
- Ambiguous and PR-capable configurations keep their current permissions, so the change is narrow.
- In issue-only mode, runtime checks use the Issues API, which returns PR state for lifecycle checks.

Negative:

- The detection function gates several places: job permissions, conclusion permissions, the conclusion scope limiter, and the failure-step environment variable. Any new trigger or output that needs PR reads must be added to the exclusion logic, or it will silently lose access.
- Detection is conservative but heuristic, based on trigger and config inspection.
- Issue-only failure reports skip PR metadata enrichment, so they carry less PR context.
- Validation in this PR is compile-level and unit-level with mocked GitHub clients. It does not exercise a live GitHub App.
