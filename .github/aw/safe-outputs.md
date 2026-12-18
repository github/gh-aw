---
description: Compact index for safe-output operations and runtime configuration in GitHub Agentic Workflows.
---

# Safe Outputs Index

Safe outputs are the write path for agentic workflows. Keep the main agent job read-only and use the focused reference files below.

| Topic | File |
|---|---|
| Issues, discussions, comments, pull requests, and review operations | [safe-outputs-content.md](safe-outputs-content.md) |
| Updates, labels, milestones, projects, releases, uploads, and delivery operations | [safe-outputs-management.md](safe-outputs-management.md) |
| Workflow dispatch, automation, code scanning, checks, agent sessions, and assignment flows | [safe-outputs-automation.md](safe-outputs-automation.md) |
| Runtime defaults, custom jobs, scripts, actions, global config, and output variables | [safe-outputs-runtime.md](safe-outputs-runtime.md) |

For inline comments on pull-request code lines, use [`create-pull-request-review-comment`](safe-outputs-content.md#create-pull-request-review-comment).

For versioned review evidence, use [`create-pull-request-artifact`](https://github.github.com/gh-aw/reference/safe-outputs-pull-requests/#pull-request-artifacts-create-pull-request-artifact), not a conversation comment or downloadable Actions artifact. Keep AI threat detection enabled. Evaluate the PR head, not the merge commit. Pass `head_sha` if the event lacks that PR's head. Reuse the same `name` and `artifact_type` (`generic` Markdown or `embedded_html` with `details`/`summary`, no scripts or resources). Pass `content` or a `file` basename under `/tmp/gh-aw/agent/`. Never include secrets, private logs or sensitive screenshots.

## Shared Rules

- Prefer the most specific built-in safe output before creating a custom job.
- Always scope mutating operations as tightly as possible.
- For `update-issue` scope keys `target`, `required-labels`, and `required-title-prefix`, see [update operations](safe-outputs-management.md).
- Use `set-issue-status` for native planning statuses; load the
  [status contract](safe-outputs-automation.md#native-issue-statuses) before
  configuring it. `update-issue.status` remains the legacy open/closed state.
  For initial planning status use `create-issue.planning-status` and
  `allowed-statuses`; see [content operations](safe-outputs-content.md).
- For pull-request or branch mutation, always restrict `allowed-files`.
- Use `noop` when no visible change is required after successful execution.
- `target:` is enforced, not merely validated: when set to `"triggering"` or a fixed number, any issue/PR number the agent supplies in its JSON output (including temporary-id references) is ignored in favor of the configured target. Only `target: "*"` lets the agent's own output select which issue/PR is affected.
- Set `max` explicitly for `create-issue` and `add-comment`, even though both have defaults; choose the smallest number of outputs the workflow can legitimately need (often `1`).
- Avoid `target: "*"` when the triggering item or a fixed target is sufficient. It lets the agent choose any issue or PR, so use it only when that broader selection is required, state the reason in the workflow instructions, and add available constraints such as `required-labels` or `required-title-prefix`.
- Each recorded call returns an `output_id` (`so_` + 12 URL-safe chars) that acknowledges recording, not success; it is distinct from `temporary_id` (`aw_…`), which references created resources. Pass one ID or a nonempty array of distinct IDs as `depends-on` to run an output only after every prerequisite succeeds. Failed, skipped, cancelled, warning, staged, or delegated prerequisites fail dependents (transitively) without executing; missing or deferred prerequisites remain waiting and are retried, allowing dependents to run only if they later succeed. Missing, ambiguous, or cyclic IDs fail closed. Scope is one processing pass (same Claim for queues), with no rollback. `submit_pull_request_review` and `create_pull_request_review_comment` can be prerequisites: their buffered review is submitted at the end of message processing, and dependents run only after it is actually published. Do not list a review's own inline comments in its `depends-on`: they attach automatically. If listed, successfully buffered comments submit with the review; failed or skipped prerequisites still fail the review. `upload_code_coverage`, `dispatch_workflow`, `dispatch_repository`, and custom action outputs delegate their effects, so they never satisfy a prerequisite. Custom safe jobs, `call_workflow`, `push_repo_memory`, `upload_asset`, `noop`, `request_continuation`, and `report_*` diagnostics reject `depends-on`. No frontmatter is required.
