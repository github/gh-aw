# ADR-91985: Pass Pull Request SHAs to Reviewers Started by Slash Commands

**Date**: 2026-12-23\
**Status**: Draft\
**Deciders**: elefthei (PR author)\
**Related**: PR #91985, PR #91832 (failing run 51136871423)

## Context

Slash commands such as `/review` go through the centralized router (`agentic_commands.yml` → `route_slash_command.cjs`). The router starts the reviewer with `workflow_dispatch`, not with a `pull_request` event.

`bindReviewSnapshot` in `actions/setup/js/pr_review_snapshot.cjs` took the head and base SHAs only from a `pull_request` or `pull_request_target` payload. A `workflow_dispatch` run has no such payload, so every reviewer with `require-fresh-snapshot: true` that was started by a slash command failed with `require-fresh-snapshot needs head and base SHAs from the triggering pull request` (run 51136871423 on PR #91832).

Two forces constrain the fix:

- The snapshot check must bind a published review to the PR head and base that were current when the review was triggered. A review of a closed or moved PR must not be published.
- Any `workflow_dispatch` caller can supply inputs. If the snapshot were accepted from any dispatch, a user could bind arbitrary SHAs to a review.

Out of scope for this decision: the default AWF firewall pin move to v0.30.2 and the reclassification of routing failures as `agent_startup_failure`. Both ship in the same PR but are separate decisions.

## Decision

1. **The router records the snapshot at dispatch.** When it dispatches a reviewer, `route_slash_command.cjs` records the pull request head SHA, base SHA and state as `aw_context.pr_snapshot` (`{ head_sha, base_sha, state }`). For a comment on a pull request, it uses the pull request it already reads to resolve the dispatch ref. For a `pull_request` event, it uses the payload.
2. **`aw_context.pr_head_sha` is unchanged.** It stays event-recorded only. `pr_snapshot` is a dispatch-time record, not approval of a revision.
3. **`bindReviewSnapshot` accepts `pr_snapshot` only from a router dispatch.** It must be `workflow_dispatch`, with actor `github-actions[bot]`, sender type `Bot`, and a command or label marker. This is the same rule `checkout_pr_branch.cjs` already applies. A user's direct dispatch never binds.
4. **Existing checks still apply.** The PR number, repository, SHA format and open or closed state are validated. Before publishing, the reviewer re-reads the PR live. It rejects a PR closed since the trigger (`stale_review_snapshot`) or a head or base that has moved.
5. **Supersede older blocking reviews.** The PR Code Quality Reviewer sets `supersede-older-reviews: true`, as `ponytail-sec-reviewer` and `pr-specification-reviewer` already do.

## Alternatives Considered

1. **Have each reviewer read the PR head and base SHAs itself at startup.** This avoids router changes. However, the snapshot would be taken later than the trigger, and every reviewer would need its own lookup and trust logic.
2. **Accept `pr_snapshot` from any `workflow_dispatch`.** This is the simplest change. It lets a direct user dispatch bind arbitrary SHAs to a review, so it is rejected.
3. **Set `require-fresh-snapshot: false` for slash-command reviewers.** This removes the failure, but it also removes the stale-review guard that prevents publishing against a closed or moved PR. It is rejected.

## Consequences

**Positive**

- Reviewers with `require-fresh-snapshot: true` that a slash command starts can bind their review to the PR head and base that were current at dispatch.
- A user's direct dispatch cannot bind a snapshot. The fail-closed checks block publishing when the PR is closed or its head or base has moved.

**Negative**

- Trust now depends on the router being the only producer of `pr_snapshot` and on the actor, sender and marker checks. Weakening those checks weakens the gate.
- The fix cannot be proven on this PR. `/review` runs the router from `main`, so verification needs a run after merge.
- `aw_context` carries three more fields for every router dispatch.
