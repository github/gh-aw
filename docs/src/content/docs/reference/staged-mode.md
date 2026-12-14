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

Most staged safe outputs get a standard entry in the step summary, in the same layout as a live result. The entry shows the target and any title, labels, or temporary ID that are available. It does not show message bodies, such as an issue body or comment text, because step summaries can expose secrets. A few types use a dedicated preview with more detail: `create-agent-session` shows the task description, and `create-security-advisory` shows its request as JSON with secrets redacted.

For a staged `add-comment`, the entry shows the target, not the comment text:

```markdown
<details>
<summary>✅ Add Comment - Success (Message 1)</summary>

### Add Comment

**Target:** [owner/repo#42](https://github.com/owner/repo/issues/42)

</details>
```

To review the proposed comment, download the `agent` artifact and open `agent_output.json`. See [Artifacts](/gh-aw/reference/artifacts/). Staged entries use the same status labels as live results, so `Success` in a staged run does not mean a write happened.

## Supported Output Types

All built-in safe output types support staged mode:

| Output type | What the preview shows |
|---|---|
| [`create-issue`](/gh-aw/reference/safe-outputs/#issue-creation-create-issue) | Title, labels, assignees |
| [`update-issue`](/gh-aw/reference/safe-outputs/#issue-updates-update-issue) | Target issue, updated fields |
| [`close-issue`](/gh-aw/reference/safe-outputs/#close-issue-close-issue) | Target issue |
| [`add-comment`](/gh-aw/reference/safe-outputs/#comment-creation-add-comment) | Target issue/PR/discussion |
| [`add-labels`](/gh-aw/reference/safe-outputs/#add-labels-add-labels) | Target item, labels to add |
| [`remove-labels`](/gh-aw/reference/safe-outputs/#remove-labels-remove-labels) | Target item, labels to remove |
| [`create-discussion`](/gh-aw/reference/safe-outputs/#discussion-creation-create-discussion) | Title, category |
| [`update-discussion`](/gh-aw/reference/safe-outputs/#discussion-updates-update-discussion) | Target discussion, updated fields |
| [`close-discussion`](/gh-aw/reference/safe-outputs/#close-discussion-close-discussion) | Target discussion |
| [`create-pull-request`](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-creation-create-pull-request) | Title, branch, diff |
| [`update-pull-request`](/gh-aw/reference/safe-outputs/#pull-request-updates-update-pull-request) | Target PR, updated fields |
| [`close-pull-request`](/gh-aw/reference/safe-outputs/#close-pull-request-close-pull-request) | Target PR |
| [`create-pull-request-review-comment`](/gh-aw/reference/safe-outputs/#pr-review-comments-create-pull-request-review-comment) | File, line |
| [`push-to-pull-request-branch`](/gh-aw/reference/safe-outputs-pull-requests/#push-to-pr-branch-push-to-pull-request-branch) | Branch, patch summary |
| [`create-project`](/gh-aw/reference/safe-outputs/#project-creation-create-project) | Project title, description |
| [`update-project`](/gh-aw/reference/safe-outputs/#project-board-updates-update-project) | Target project, project items and fields to update |
| [`create-project-status-update`](/gh-aw/reference/safe-outputs/#project-status-updates-create-project-status-update) | Status |
| [`update-release`](/gh-aw/reference/safe-outputs/#release-updates-update-release) | Target release |
| [`upload-asset`](/gh-aw/reference/safe-outputs/#asset-uploads-upload-asset) | File names and sizes |
| [`dispatch-workflow`](/gh-aw/reference/safe-outputs/#workflow-dispatch-dispatch-workflow) | Target workflow, inputs |
| [`assign-to-agent`](/gh-aw/reference/safe-outputs/#assign-to-agent-assign-to-agent) | Target issue/PR |
| [`assign-to-user`](/gh-aw/reference/safe-outputs/#assign-to-user-assign-to-user) | Target item, user |
| [`create-agent-session`](/gh-aw/reference/copilot-cloud-agent/#create-agent-session) | Session details |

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
