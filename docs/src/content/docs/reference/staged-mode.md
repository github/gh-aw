---
title: Staged Mode
description: Preview built-in safe output operations without applying their writes; custom jobs and other workflow effects require separate controls.
sidebar:
  order: 820
---

Staged mode lets you run a workflow and preview the built-in [safe outputs](/gh-aw/reference/safe-outputs/) it would create — issues, comments, pull requests, and more — without applying those writes. Staged built-in operations are replaced with a preview in the GitHub Actions step summary. Most previews show targets and metadata, not message bodies.

Use it to review proposed safe outputs before enabling their production writes.
Staging is not a sandbox: custom jobs, scripts, external MCP servers, custom
credentials, memory/cache persistence, and diagnostic exports require separate
controls. [Compile dry-run](/gh-aw/reference/compilation-process/#development-testing-mode)
disables additional compiler-managed mutations but does not sandbox custom code.

## Enabling Staged Mode

Add `staged: true` to the `safe-outputs:` block in your workflow frontmatter:

```aw wrap
---
on: issues

safe-outputs:
  staged: true
  create-issue:
    title-prefix: "[ai] "
    labels: [automation]
---

# Issue Analyzer

Analyze the issue and suggest follow-up tasks.
```

The workflow runs fully, but no issues are created; the run summary shows a preview instead.

## Scoping Staged Mode per Output Type

Use `staged: true` on a specific type to preview only that output type while letting others execute normally:

```aw wrap
---
safe-outputs:
  staged: false         # default: execute normally
  create-pull-request:
    staged: true        # PRs: preview only
  add-comment:          # comments: execute normally
---
```

A built-in output is staged when either the global setting or its type-level
setting is true. With global staging false or unset, type-level staging lets you
preview one output type while keeping others active. Type-level `staged: false`
cannot disable global staging, including staging forced by compile `--staged`
or `--dry-run`.

## What the Preview Looks Like

Most staged safe outputs get a standard entry in the step summary, in the same layout as a live result. A successful standard entry can show the target, title, labels, and temporary ID when available; it does not show message bodies, such as an issue body or comment text.

Dedicated previews can include more text: `create-agent-session` shows the task description, and `create-security-advisory` shows its request as JSON with secrets redacted. `create-pull-request` can show the PR body and a patch preview, PR review finalization can show the review body and inline comment excerpts, and `push-to-pull-request-branch` can show the commit message and a patch preview. `assign-to-agent` can show configured custom instructions. Step summaries can expose secrets, so review their contents accordingly.

For a staged `add-comment`, the entry shows the target, not the comment text:

```markdown
<details>
<summary>✅ Add Comment - Success (Message 1)</summary>

### Add Comment

**Target:** [owner/repo#42](https://github.com/owner/repo/issues/42)

</details>
```

To review the proposed comment, download the `agent` artifact and open `agent_output.json`. See [Artifacts](/gh-aw/reference/artifacts/). Standard staged entries use the same status labels as live results, so `Success` in a staged run does not mean a write happened.

With detection enabled, a read-only top-level custom job can declare `needs: [agent, detection]` and download the `agent` artifact to inspect `agent_output.json`. Do not try to access this file from `post-steps`; keep the detection dependency so the review job remains behind the detection gate. Do not publish raw artifact contents to logs or summaries. See the [Custom Jobs guidance](/gh-aw/reference/steps-jobs/#custom-jobs-jobs).

## Supported Output Types

All built-in safe output types support staged mode:

Standard entries use the fields described above, not every field in the proposed operation. `update-release` instead produces a skipped entry with reason `staged_mode`.

| Output type | Summary |
|---|---|
| [`create-issue`](/gh-aw/reference/safe-outputs/#issue-creation-create-issue) | Standard entry |
| [`update-issue`](/gh-aw/reference/safe-outputs/#issue-updates-update-issue) | Standard entry |
| [`close-issue`](/gh-aw/reference/safe-outputs/#close-issue-close-issue) | Standard entry |
| [`add-comment`](/gh-aw/reference/safe-outputs/#comment-creation-add-comment) | Standard entry |
| [`add-labels`](/gh-aw/reference/safe-outputs/#add-labels-add-labels) | Standard entry |
| [`remove-labels`](/gh-aw/reference/safe-outputs/#remove-labels-remove-labels) | Standard entry |
| [`create-discussion`](/gh-aw/reference/safe-outputs/#discussion-creation-create-discussion) | Standard entry |
| [`update-discussion`](/gh-aw/reference/safe-outputs/#discussion-updates-update-discussion) | Standard entry |
| [`close-discussion`](/gh-aw/reference/safe-outputs/#close-discussion-close-discussion) | Standard entry |
| [`create-pull-request`](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-creation-create-pull-request) | Dedicated preview |
| [`update-pull-request`](/gh-aw/reference/safe-outputs/#pull-request-updates-update-pull-request) | Standard entry |
| [`close-pull-request`](/gh-aw/reference/safe-outputs/#close-pull-request-close-pull-request) | Standard entry |
| [`create-pull-request-review-comment`](/gh-aw/reference/safe-outputs/#pr-review-comments-create-pull-request-review-comment) | Standard entry and dedicated PR review preview |
| [`push-to-pull-request-branch`](/gh-aw/reference/safe-outputs-pull-requests/#push-to-pr-branch-push-to-pull-request-branch) | Dedicated preview |
| [`create-project`](/gh-aw/reference/safe-outputs/#project-creation-create-project) | Standard entry |
| [`update-project`](/gh-aw/reference/safe-outputs/#project-board-updates-update-project) | Standard entry |
| [`create-project-status-update`](/gh-aw/reference/safe-outputs/#project-status-updates-create-project-status-update) | Standard entry |
| [`update-release`](/gh-aw/reference/safe-outputs/#release-updates-update-release) | Skipped: `staged_mode` |
| [`upload-asset`](/gh-aw/reference/safe-outputs/#asset-uploads-upload-asset) | Dedicated asset summary |
| [`dispatch-workflow`](/gh-aw/reference/safe-outputs/#workflow-dispatch-dispatch-workflow) | Standard entry |
| [`assign-to-agent`](/gh-aw/reference/safe-outputs/#assign-to-agent-assign-to-agent) | Dedicated preview |
| [`assign-to-user`](/gh-aw/reference/safe-outputs/#assign-to-user-assign-to-user) | Standard entry |
| [`create-agent-session`](/gh-aw/reference/copilot-cloud-agent/#create-agent-session) | Dedicated preview |

## Staged Mode for Custom Safe Output Jobs

[Custom safe output jobs](/gh-aw/reference/custom-safe-outputs/) receive `GH_AW_SAFE_OUTPUTS_STAGED=true` when staged mode is active. They are not automatically skipped: their code must check it to show a preview instead of the real operation, and their credentials and external effects still require review.

```javascript
if (process.env.GH_AW_SAFE_OUTPUTS_STAGED === 'true') {
  core.info('🎭 Staged mode: would send Slack notification');
  await core.summary
    .addHeading('🎭 Staged Mode: Slack Notification Preview', 2)
    .addRaw(`**Would send**: ${process.env.MESSAGE}`)
    .write();
  return;
}

// Production path — actually send the notification
await sendSlackMessage(process.env.MESSAGE);
```

See [Custom Safe Outputs — Staged Mode Support](/gh-aw/reference/custom-safe-outputs/#staged-mode-support) for a complete example.

## Customizing Preview Messages

Override the default preview heading and description using the `messages:` block:

```aw wrap
---
safe-outputs:
  staged: true
  messages:
    staged-title: "🎭 Preview: {operation}"
    staged-description: "The following {operation} would occur if staged mode was disabled:"
  create-issue:
---
```

The `{operation}` placeholder is replaced with the safe output operation name (for example, `issue creation`).

## Recommended Workflow

Enable `staged: true`, trigger the workflow on a real event, review the 🎭 preview, and adjust the prompt or configuration until the output looks correct. Then disable staged mode.

> [!TIP]
> Re-enable staging for a single output type when introducing a new safe output.

## Learn More

See [Safe Outputs](/gh-aw/reference/safe-outputs/), [Custom Safe Outputs](/gh-aw/reference/custom-safe-outputs/), [Frontmatter (Full)](/gh-aw/reference/frontmatter-full/), and [Threat Detection](/gh-aw/reference/threat-detection/).
