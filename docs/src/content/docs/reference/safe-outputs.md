---
title: Safe Outputs
description: Learn about safe output processing features that enable creating GitHub issues, comments, and pull requests without giving workflows write permissions.
sidebar:
  order: 800
---

The [`safe-outputs:`](/gh-aw/reference/glossary/#safe-outputs) (validated GitHub operations) element of your workflow's [frontmatter](/gh-aw/reference/glossary/#frontmatter) declares that your agentic workflow should conclude with optional automated actions based on the agentic workflow's output. This enables your workflow to write content that is then automatically processed to create GitHub issues, comments, pull requests, or add labels - all without giving the agentic portion of the workflow any write permissions.

Safe outputs separate action requests from execution: the agent requests actions through structured output, and separate permission-controlled jobs execute permitted requests. This separation limits the agent's direct permissions and supports validation, auditability and per-operation limits.

Configured outputs may publish content, update metadata or merge pull requests automatically. Review requirements depend on the output configuration and applicable policy gates.

`safe-outputs.authorization` can require permission from an external authority before eligible output invocations execute. Missing configuration, authority errors, or denied decisions block protected invocations. Requirements can apply to one output, a workflow, or a repository. See [Safe-output authorization](/gh-aw/reference/governance/#safe-output-authorization) for configuration, diagnostic exemptions, and staged-preview behavior.

When no `safe-outputs:` section is present (or when only [system types](#system-types-auto-enabled) are configured), `create-issue` is automatically enabled with conservative defaults (`max: 1`, labels and title-prefix set to the workflow ID).

Setting `create-issue: false` disables the `create_issue` tool and its automatic reporting instruction while leaving system outputs enabled:

```yaml wrap
safe-outputs:
  create-issue: false
```

Example:

```yaml wrap
safe-outputs:
  create-issue:
```

The agent requests issue creation; a separate job with `issues: write` creates it.

## CLI Payloads

When the runtime exposes safe outputs through the `safeoutputs` CLI, tool names
use underscores, such as `create_issue`. Run `safeoutputs --help` to list
available tools and `safeoutputs create_issue --help` for usage and required options.
Calls request real actions for downstream processing; they are not previews.

Tool help includes an **Allowed values (any other value is rejected)** section
for up to six options whose schemas declare an enum. These values reflect
workflow-specific restrictions, such as `submit-pull-request-review.allowed-events`;
values outside an option's enum are rejected.

Pass a complete JSON object as one single-quoted shell argument:

```bash
safeoutputs create_issue '{"title":"Documentation findings","body":"First finding.\nSecond finding."}'
```

Inside JSON strings, encode newlines as `\n`, double quotes as `\"`, backslashes
as `\\`, and apostrophes as `\u0027` to preserve the surrounding shell quote.
For a Markdown report already saved in a file, per-field stdin avoids manually
escaping its body:

```bash
cat /tmp/gh-aw/agent/report.md | safeoutputs create_issue --title "Documentation findings" --body .
```

The `--body .` form supplies the text to one field. The bare
`safeoutputs create_issue .` form instead requires the entire stdin content to
be a valid JSON object. Raw Markdown is not valid input for that bare form,
and `{"body": .}` is not valid JSON. Use only tools and shell operations
available in the workflow's runtime.

## Output Dependencies

Each recorded safe-output call returns a unique, compact URL-safe `output_id`,
such as `so_AbCdEf012345`. This identifies the queued operation,
not a created issue or pull request. It is distinct from `temporary_id` (`aw_…`),
which remains the mechanism for referencing newly created resources.

For handler-managed safe outputs, `depends-on` is available by default and is
optional; omit it to run an operation independently. When provided, it accepts
one `output_id` or a nonempty array of distinct identifiers. All prerequisites
must complete successfully before the dependent operation runs. For example,
after a call returns the identifier above:

```json
{
  "item_number": 123,
  "body": "The prerequisite update completed.",
  "depends-on": "so_AbCdEf012345"
}
```

The identifier acknowledges recording, not execution success. If a prerequisite
fails, its dependents fail without executing, including transitive dependents.
Skipped, cancelled, staged, deferred, or delegated results do not establish
success. Missing, ambiguous, or cyclic dependencies also fail closed. Independent
outputs retain their existing behavior and policy checks.

`submit_pull_request_review` and `create_pull_request_review_comment` can be
prerequisites. Inline comments and the review body are buffered and submitted
together at the end of message processing, before dependent outputs run.
Buffering alone does not confirm success: dependents wait for submission and
run only if their prerequisite was actually published.
Review comments released by a dependency are submitted in a subsequent batch.
Do not make a review depend on its own inline comments: they are included
automatically. If such a dependency is supplied, the review and its comments
are submitted together; other dependents still wait for publication. If the
review cannot run, its buffered batch is not submitted without the review.
If a required inline comment cannot be anchored, the batch fails instead of
falling back to a review without that comment.
Avoid indirect cycles too: a review cannot wait for an output that itself
requires publication of a comment in that same review.

Dependencies apply within a single safe-output processing pass (and within the
same Claim in queue workflows). Custom safe jobs, `call_workflow`,
`push_repo_memory`, `upload_asset`, `noop`, and out-of-band diagnostics
(`report_incomplete`, `report_missing_tool`, `report_missing_data`) reject
`depends-on`. `upload_code_coverage`, `dispatch_workflow`, `dispatch_repository`,
and custom action outputs delegate effects outside this manager, so they cannot
establish successful prerequisites. Dependencies do not provide rollback for
operations that have already succeeded.

## Available Safe Output Types

The tables below summarize the built-in safe output handlers. `noop`, `report-missing-tool`, and `report-missing-data` are always available, and `create-issue` is auto-injected only when no non-system safe outputs are configured and it is not explicitly disabled.

### Issues & Discussions

| Output | Key | Description |
|--------|-----|-------------|
| [Create Issue](#issue-creation-create-issue) | `create-issue` | Create GitHub issues (max: 1) |
| [Create Issue Artifact](#create-issue-artifact) | `create-issue-artifact` | Attach a new artifact to an existing issue (max: 1, experimental) |
| [Update Issue](#issue-updates-update-issue) | `update-issue` | Update issue properties or artifacts (max: 1) |
| [Close Issue](#close-issue-close-issue) | `close-issue` | Close issues with comment (max: 1) |
| [Link Sub-Issue](#link-sub-issue-link-sub-issue) | `link-sub-issue` | Link issues as sub-issues (max: 1) |
| [Create Discussion](#discussion-creation-create-discussion) | `create-discussion` | Create GitHub discussions (max: 1) |
| [Update Discussion](#discussion-updates-update-discussion) | `update-discussion` | Update discussion title, body, or labels (max: 1) |
| [Close Discussion](#close-discussion-close-discussion) | `close-discussion` | Close discussions with comment and resolution (max: 1) |

### Pull Requests

| Output | Key | Description |
|--------|-----|-------------|
| [Create PR](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-creation-create-pull-request) | `create-pull-request` | Create pull requests with code changes (default max: 1, configurable) |
| [Update PR](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-updates-update-pull-request) | `update-pull-request` | Update PR title or body (max: 1) |
| [Close PR](/gh-aw/reference/safe-outputs-pull-requests/#close-pull-request-close-pull-request) | `close-pull-request` | Close pull requests without merging (max: 10) |
| [Approve Workflow Run](/gh-aw/reference/safe-outputs-pull-requests/#approve-workflow-run-approve-workflow-run) | `approve-workflow-run` | Approve a pending workflow run in the "action required" state (max: 1) |
| [Merge PR](/gh-aw/reference/safe-outputs-pull-requests/#merge-pull-request-merge-pull-request) | `merge-pull-request` | Merge pull requests after policy gates pass (max: 1, experimental) |
| [PR Review Comments](/gh-aw/reference/safe-outputs-pull-requests/#pr-review-comments-create-pull-request-review-comment) | `create-pull-request-review-comment` | Create review comments on code lines (max: 10) |
| [Reply to PR Review Comment](/gh-aw/reference/safe-outputs-pull-requests/#reply-to-pr-review-comment-reply-to-pull-request-review-comment) | `reply-to-pull-request-review-comment` | Reply to existing review comments (max: 10) |
| [Resolve PR Review Thread](/gh-aw/reference/safe-outputs-pull-requests/#resolve-pr-review-thread-resolve-pull-request-review-thread) | `resolve-pull-request-review-thread` | Resolve review threads after addressing feedback (max: 10) |
| [Add Reviewer](/gh-aw/reference/safe-outputs-pull-requests/#add-reviewer-add-reviewer) | `add-reviewer` | Add reviewers to pull requests (max: 3) |
| [Push to PR Branch](/gh-aw/reference/safe-outputs-pull-requests/#push-to-pr-branch-push-to-pull-request-branch) | `push-to-pull-request-branch` | Push changes to PR branch (default max: 1, configurable; cross-repo supported via `target-repo` when the target repository is checked out) |

### Labels, Assignments & Reviews

| Output | Key | Description |
|--------|-----|-------------|
| [Add Comment](#comment-creation-add-comment) | `add-comment` | Post comments on issues, PRs, or discussions (max: 1) |
| [Hide Comment](#hide-comment-hide-comment) | `hide-comment` | Hide comments on issues, PRs, or discussions (max: 5) |
| [Add Labels](#add-labels-add-labels) | `add-labels` | Add labels to issues or PRs (max: 5 calls) |
| [Remove Labels](#remove-labels-remove-labels) | `remove-labels` | Remove labels from issues or PRs (max: 3) |
| [Assign Milestone](#assign-milestone-assign-milestone) | `assign-milestone` | Assign issues to milestones (max: 1) |
| [Assign to Agent](#assign-to-agent-assign-to-agent) | `assign-to-agent` | Assign Copilot coding agent to issues or PRs (max: 1) |
| [Assign to User](#assign-to-user-assign-to-user) | `assign-to-user` | Assign users to issues (max: 1) |
| [Unassign from User](#unassign-from-user-unassign-from-user) | `unassign-from-user` | Remove user assignments from issues or PRs (max: 1) |
| [Set Issue Type](#set-issue-type-set-issue-type) | `set-issue-type` | Set or clear the type of GitHub issues (max: 5) |
| [Set Issue Status](#set-issue-status-set-issue-status) | `set-issue-status` | Set a native issue planning status with explicit state-transition authorization (max: 5) |
| [Set Issue Field](#set-issue-field-set-issue-field) | `set-issue-field` | Set one issue field value by name/value (max: 5) |

### External Integrations

| Output | Key | Description |
|--------|-----|-------------|
| [Jira connector](/gh-aw/reference/connectors/#jira) | `jira-create-issue`, `jira-update-issue`, `jira-add-comment`, `jira-add-label` | Independently selected connector effects; requires an import and exact resource grants |

### Projects, Releases & Assets

| Output | Key | Description |
|--------|-----|-------------|
| [Create Project](#project-creation-create-project) | `create-project` | Create new GitHub Projects boards (max: 1, cross-repo) |
| [Update Project](#project-board-updates-update-project) | `update-project` | Manage GitHub Projects boards (max: 10, same-repo only) |
| [Create Project Status Update](#project-status-updates-create-project-status-update) | `create-project-status-update` | Create project status updates |
| [Update Release](#release-updates-update-release) | `update-release` | Update GitHub release descriptions; requires an existing GitHub Release, not just a Git tag (max: 1) |
| [Create Security Advisory](#security-advisory-drafts-create-security-advisory) | `create-security-advisory` | Create draft repository security advisories with an external token or GitHub App (max: 1) |
| [Add Security Advisory Comment](#security-advisory-comments-add-security-advisory-comment) | `add-security-advisory-comment` | Comment on an existing repository security advisory with an external token or GitHub App (max: 1) |
| [Upload Artifact](#artifact-uploads-upload-artifact) | `upload-artifact` | Upload files as run-scoped GitHub Actions artifacts (max: 1 by default) |
| [Upload Assets](#asset-uploads-upload-asset) | `upload-asset` | Upload files to orphaned git branch (max: 10, same-repo only). **Prefer `upload-artifact` with `skip-archive` instead.** |

### Azure DevOps Work Items

[Azure DevOps connector safe outputs](/gh-aw/reference/connectors/#azure-devops)
replace the former built-in work-item handlers.

### Security & Agent Tasks

| Output | Key | Description |
|--------|-----|-------------|
| [Dispatch Workflow](#workflow-dispatch-dispatch-workflow) | `dispatch-workflow` | Trigger other workflows with inputs (max: 3, same-repo only) |
| [Call Workflow](#workflow-call-call-workflow) | `call-workflow` | Call reusable workflows via compile-time fan-out (max: 1, same-repo only) |
| [Dispatch Repository Event](#repository-dispatch-dispatch-repository) | `dispatch-repository` | Trigger `repository_dispatch` events in external repositories (cross-repo) |
| [Code Scanning Alerts](#code-scanning-alerts-create-code-scanning-alert) | `create-code-scanning-alert` | Generate SARIF security advisories (max: unlimited, same-repo only) |
| [Autofix Code Scanning Alerts](#autofix-code-scanning-alerts-autofix-code-scanning-alert) | `autofix-code-scanning-alert` | Create automated fixes for code scanning alerts (max: 10, same-repo only) |
| [Create Check Run](#check-run-creation-create-check-run) | `create-check-run` | Create GitHub Check Runs to surface analysis results in the PR checks UI (default max: 1, same-repo only) |
| [Create Pull Request Artifact](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-artifacts-create-pull-request-artifact) | `create-pull-request-artifact` | Publish versioned Markdown or interactive HTML evidence on a PR's Artifacts tab (default max: 1, same repository only, experimental) |
| [Create Agent Session](/gh-aw/reference/copilot-cloud-agent/#create-agent-session) | `create-agent-session` | Create Copilot coding agent sessions (max: 1) |

### Linear

#### Linear Safe Outputs

`linear-create-issue`, `linear-update-issue`, and `linear-add-comment` are
capabilities selected from the imported Linear connector. There are no separate
built-in Linear handlers or `linear-token` option. See
[Connectors](/gh-aw/reference/connectors/#linear) for credential boundaries,
approved resource arguments, staging, and migration limitations.

### System Types (Auto-Enabled)

| Output | Key | Description |
|--------|-----|-------------|
| [No-Op](#no-op-logging-noop) | `noop` | Log completion messages for transparency (max: 2, same-repo only) |
| [Continuation Request](#continuation-requests-request-continuation) | `request-continuation` | Record remaining work for follow-up; with `route`, start one queue successor, approval-gated successor, or dispatched workflow (max: 1) |
| [Missing Tool](#missing-tool-reporting-report-missing-tool) | `report-missing-tool` | Report missing tools (max: unlimited, same-repo only) |
| [Missing Data](#missing-data-reporting-report-missing-data) | `report-missing-data` | Report missing data required to achieve goals (max: unlimited, same-repo only) |
| [Create Issue](#issue-creation-create-issue) | `create-issue` | Auto-injected when no `safe-outputs:` section is present or when only system types (`noop`, `report-missing-tool`, `report-missing-data`) are configured (max: 1, labels and title-prefix set to workflow ID). |

### Custom Safe Output Jobs (`jobs:`)

Create custom post-processing jobs registered as Model Context Protocol (MCP) tools. Support standard GitHub Actions properties and auto-access agent output via `$GH_AW_AGENT_OUTPUT`. See [Custom Safe Output Jobs](/gh-aw/reference/custom-safe-outputs/).

Custom implementations should include a generated-by footer and workflow metadata on published content. Direct API calls do not add these automatically; without them, provenance searches and workflow-output tracking cannot identify the content. Use the [stable issue-creation API](/gh-aw/reference/custom-safe-outputs/#issue-creation-api) for GitHub issues.

Do not read internal safe-output files from `post-steps`. Their paths and format are implementation details, and the compiler rejects direct reads:

```yaml wrap
post-steps:
  - name: Read safe output
    run: jq '.items[]' /tmp/gh-aw/safeoutputs/output.json
```

Use a built-in `safe-outputs` handler for supported operations, or move custom processing into a `safe-outputs.jobs` job. Custom jobs receive agent output through `$GH_AW_AGENT_OUTPUT`:

```yaml wrap
safe-outputs:
  jobs:
    process-report:
      description: "Process the generated report"
      runs-on: ubuntu-latest
      output: "Report processed"
      inputs:
        report:
          description: "Report content"
          required: true
          type: string
      steps:
        - name: Process agent output
          run: jq '.items[]' "$GH_AW_AGENT_OUTPUT"
```

### GitHub Action Wrappers (`actions:`)

Mount any public GitHub Action as a once-callable MCP tool. The compiler pins the action reference to a SHA at compile time and derives the tool's input schema from the action's `action.yml`. See [GitHub Action Wrappers](/gh-aw/reference/custom-safe-outputs/#github-action-wrappers-safe-outputsactions).

## Jira Safe Outputs

Jira mutations use the shared [Jira connector](/gh-aw/reference/connectors/#jira),
not native handlers. Import its declaration and independently select the desired
`jira-*` effects. The connector reference defines their inputs, exact resource
grants, separate write credential, staging behavior, and migration limitations.
Unprefixed safe outputs still operate on GitHub.

## Steering Issues (`steer:`)

Set `steer: true` to create a run-scoped issue during the activation job, before the agent starts. Users can add comments containing the keyword `steer` while the run is in progress. The injected prompt identifies the exact issue and instructs the agent to read relevant user-authored comments with the GitHub MCP `issue_read` tool.

When the daily AI Credits guardrail blocks agent startup, no steering issue is created. Failure reporting uses its normal existing-issue deduplication instead.

The initial issue body includes the standard generated-by footer and tracking metadata for the workflow, run, tracker ID, and available engine information. Attribution is present before the agent starts and uses the configured `messages.footer` template when provided.

Steering enables the GitHub MCP issues toolset for comment reads and requires top-level `issues: read` permission. The compiler reports an error instead of adding that permission automatically.

```yaml
permissions:
  contents: read
  issues: read

safe-outputs:
  steer: true
```

The activation and conclusion jobs require `issues: write` through the global [`github-token`](#custom-github-token-github-token) or [`github-app`](#using-a-github-app-for-authentication-github-app) safe-output credential. On success, the conclusion job lists successfully applied issues, pull requests, comments, discussions, reviews, projects and project updates, and code-scanning alerts from the safe-output manifests. Failed, staged, deferred, and security-advisory outputs are excluded. Large lists are split across comments; if any comment cannot be published after retries, the conclusion fails and leaves the steering issue open. When a manifest is unavailable, the created pull request's direct result is included when available. On workflow failure, the same issue is retitled and updated with the agent failure report instead of creating a second issue. Because reuse requires a workflow-repository issue, `steer` cannot be combined with `safe-outputs.failure-issue-repo`.

In [staged mode](#staged-mode), no steering issue is created because staged runs must not perform API side effects.

### Issue Creation (`create-issue:`)

For `create-issue`, `create-discussion`, and `create-pull-request`, `allowed-labels` limits only labels requested by the agent. Names and patterns such as `team-*` are supported. The action logs and skips unmatched labels, but still creates the item even if none match. Workflow labels and labels added by gh-aw are always kept. The same filter applies to staged previews and to agent labels carried over to a fallback issue. Omit `allowed-labels` to allow any agent label, or set `allowed-labels: []` to allow none.

Creates GitHub issues based on workflow output.

```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[ai] "            # prefix for titles
    labels: [automation, agentic]    # labels to attach
    allowed-labels: [bug, team-*]   # optional limit on agent labels
    allowed-fields: [Priority, Iteration] # restrict issue fields this workflow may set
    assignees: [user1, copilot]      # assignees (use 'copilot' for bot)
    max: 5                           # max issues (default: 1)
    max-issue-artifacts: 3            # max artifacts per issue (default: 10; <=0 disables)
    max-issue-artifact-size: 1mb       # max UTF-8 size per artifact body (default: 1 MB)
    expires: 7                       # auto-close after 7 days (or false to disable)
    group: true                      # group as sub-issues under parent
    close-older-issues: true         # close previous issues from same workflow
    deduplicate-by-title: 1          # drop duplicate titles (true=exact, integer=edit distance)
    normalize-closing-keywords: true # strip backticks around recognized issue-closing keywords in body text
    target-repo: "owner/repo"        # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

See [Cross-Repository Operations](/gh-aw/reference/cross-repository/) for comprehensive documentation on `target-repo`, `allowed-repos`, and cross-repository authentication.

#### Initial planning status

`planning-status` selects the initial native issue status by name or numeric ID.
`allowed-statuses` restricts the statuses that the agent may request through
`create_issue.planning_status`. The configured default is subject to the same
allowlist. Status names are matched case-insensitively with surrounding whitespace
ignored. Only open categories (`backlog`, `planned`, and `started`) are accepted
at creation; closing requires a separately authorized operation.

```yaml wrap
safe-outputs:
  create-issue:
    planning-status: Todo
    allowed-statuses: [Backlog, Todo]
```

The handler resolves the status in the target repository before creating the
issue, then includes it in the creation request. Unavailable preview support,
unknown statuses, and disallowed statuses fail without creating an issue.
Omitting both options preserves existing creation behavior.

GitHub can silently ignore an initial status if the token cannot set it. The
handler verifies the response and reports failure with the created issue's
identity if the requested status was not applied. The issue can therefore exist
despite that failure; do not retry creation blindly. It is not automatically
deleted or reported as a verified status effect.

##### Draft issues (experimental)

Set `features.draft-issues: true` in the main workflow and `draft: true` under
`create-issue` to create issues with the native Draft status. A draft issue is
an open repository issue, not a private issue or a Projects draft item.

```aw wrap
features:
  draft-issues: true
safe-outputs:
  create-issue:
    draft: true
```

`draft: true` enforces Draft regardless of the status the agent requests.
If `allowed-statuses` is configured, it must permit `Draft`. `draft: false`
disallows creating draft issues. If `draft` is omitted and the feature is
enabled, the workflow or agent can select `Draft` by name through the normal
planning-status settings. The API's numeric Draft ID `0` is not a valid selector.

Draft must be available to the workflow's token in the target repository.
To find draft issues during the preview, use `status:Draft`, not `is:draft`.

> [!TIP]
> Use `footer: false` to omit the visible AI-generated footer while preserving workflow grouping markers and machine-readable execution provenance. See [Footer Control](/gh-aw/reference/footers/) for details.

#### `create_issue` tool field schema (`fields`)

`create_issue.body` must be between **20** and **65000** characters.

| Parameter | Type | Required | Description | Example |
|-----------|------|----------|-------------|---------|
| `fields` | `array<object>` | No | Optional issue field updates to apply immediately after issue creation. | `[{"name":"Priority","value":"P1"}]` |
| `fields[].name` | `string` | Yes (when item exists) | Issue field display name. Match the repository field label (case-insensitive matching is supported). | `"Priority"` |
| `fields[].value` | `string \| number` | Yes (when item exists) | Field value. Use a number for numeric fields; otherwise use a string (single select, date `YYYY-MM-DD`, text). For multi-select fields, pass a comma-separated list of option names to select multiple options. | `"Sprint 42"` |

```json
{
  "type": "create_issue",
  "title": "Triage: flaky parser test",
  "body": "Intermittent failure detected in CI.",
  "fields": [
    { "name": "Priority", "value": "High" },
    { "name": "Tags", "value": "Bug, Regression" },
    { "name": "Story Points", "value": 3 }
  ]
}
```

#### Issue Artifacts

`create_issue` accepts an optional `artifacts` array. Each item requires a non-empty `name` and exactly one of `body` (inline content) or `path` (a UTF-8 text file), with an optional `type`: `generic` (default), `plan`, `link`, or `embedded_html`. Link bodies contain a URL; HTML bodies contain HTML source for GitHub's artifact preview. Names and content follow safe-output sanitization. HTML preserves supported safe-output tags, strips dangerous attributes, and converts unsupported tags to visible text. HTML URLs always use `allowed-only` filtering, even inside backticks and when the workflow allows URLs in Markdown code regions. Temporary issue references in artifact bodies are resolved, including the newly created issue's temporary ID.

`safe-outputs.create-issue.max-issue-artifacts` limits attachments **per issue**, defaulting to **10**. Zero or any negative integer disables attachments. Requests exceeding the limit are rejected before issue creation, including in staged mode; requests with no artifacts remain valid. The generated tool description includes the configured limit or disabled state.

`safe-outputs.create-issue.max-issue-artifact-size` accepts positive integer bytes or a human-friendly size such as `512kb`, `1mb`, or `1.5mb`, defaulting to **1mb (1048576 bytes)**. Units `B`, `K`/`KB`/`KiB`, `M`/`MB`/`MiB`, `G`/`GB`/`GiB`, and `T`/`TB`/`TiB` are case-insensitive and use multiples of 1024; spaces between the number and unit are accepted. Values must resolve to a positive whole byte count. Raw bodies and sanitized, reference-resolved content must fit the limit; oversized bodies are rejected rather than silently truncated. Each artifact is measured separately, not as a combined upload. The final body is checked again immediately before attachment.

```json
{
  "type": "create_issue",
  "title": "Implement parser caching",
  "body": "Cache parsed workflows to reduce compilation time.",
  "artifacts": [
    { "type": "plan", "name": "Implementation plan", "body": "## Plan\n\nAdd a cache and regression coverage." }
  ]
}
```

Artifacts are attached using the issue's repository and credentials with `issues: write` permission. Staged mode previews artifacts without writing them. Requests with artifacts create a new issue rather than grouping content into a same-day comment; title deduplication still applies. If an attachment fails, the handler still attempts normal issue assignment and parent linking, then reports failure with the created issue's number and URL and the number of artifacts already attached; it does not delete the issue or retry the entire creation. See the [issue artifacts REST API](https://docs.github.com/en/rest/issues/artifacts?apiVersion=2026-03-10).

##### Attaching Files by Path

Pass an absolute `path` to attach a file without loading its content into the agent's conversation:

```json
{
  "title": "Implement parser caching",
  "body": "The implementation plan is attached.",
  "artifacts": [
    { "type": "plan", "name": "Implementation plan", "path": "/tmp/gh-aw/agent/issue-plan.md" }
  ]
}
```

The unprivileged safeoutputs MCP backend reads the file and replaces `path` with its complete `body` before recording the request. The privileged issue job receives content only and never opens the agent-supplied path. The source file does not require a separate artifact upload or custom-job file declaration.

Paths must be literal absolute paths within the workspace or `/tmp/gh-aw/agent`; general temporary runtime files are not allowed. The shared file-upload denylist rejects any `.git` path component, system directories, and HOME credential/config locations such as `.ssh`, `.aws`, `.config`, `.npmrc`, and `.git-credentials`, even when they overlap an allowed root. Variables and globs are not expanded. Guarded reads on the Linux workflow runtime reject symlinks (including directory links), hard links, non-regular files, invalid UTF-8, empty content, and files exceeding `max-issue-artifact-size`. Unsupported platforms fail closed. A read or validation failure records no issue request. Do not specify both `body` and `path`. Passing a pathname as `body` still attaches that pathname as text.

For an image, binary file, or downloadable original, save or copy the file into the workspace and use [upload-artifact](#artifact-uploads-upload-artifact) with its workspace-relative path:

```json
{"type": "upload_artifact", "path": "output/chart.png"}
```

This creates a run-scoped GitHub Actions artifact, not an issue artifact. Use [upload-asset](#asset-uploads-upload-asset) with `path` when a persistent repository-branch URL is required, then reference the published URL in the issue body or a `link` artifact. Upload retention, path authorization, and file-size policies are separate from the issue artifact count and body-size limits.

#### Blocked-By Dependencies

The `create_issue` tool accepts `blocked_by` as an issue reference or an array of references: an issue number (optionally prefixed with `#`), `owner/repo#number`, a GitHub issue URL, or a temporary ID. Numeric references use the new issue's repository. Every resolved blocker repository must match `target-repo` or appear in `allowed-repos`, including configured wildcard patterns, before issue creation or dependency API access. A disallowed blocker rejects the request. Unresolved temporary IDs defer creation and are validated when retried; staged mode previews unresolved IDs but still rejects resolved disallowed repositories.

#### Auto-Expiration

The `expires` field auto-closes issues after a time period. Supports day-string format (`7d`, `2w`, `1m`, `1y`, `2h`) or `false` to disable expiration. Integer values (e.g., `expires: 7`) are also accepted as shorthand for days and can be migrated to string format with `gh aw fix --write`. Generates `agentics-maintenance.yml` workflow that runs at the minimum required frequency based on the shortest expiration time across all workflows:

- 1 day or less → every 2 hours
- 2 days → every 6 hours
- 3-4 days → every 12 hours
- 5+ days → daily

Hours less than 24 are treated as 1 day minimum for expiration calculation.

To explicitly disable expiration (useful when create-issue has a default expiration), use `expires: false`:

#### Issue Grouping

The `group` field (default: `false`) organizes multiple issues as sub-issues under a parent issue. The parent is identified by a `<!-- gh-aw-group: ... -->` marker derived from the workflow name; children are linked through GitHub sub-issue relationships; and each parent can hold up to 64 sub-issues. This is useful for workflows that create sets of related issues, such as plans broken into tasks or batch processing runs.


```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[plan] "
    labels: [plan, ai-generated]
    max: 5
    group: true
```

#### Auto-Close Older Issues

The `close-older-issues` field (default: `false`) closes previous open issues from the same workflow after a new issue is created. It searches for open issues using the `gh-aw-workflow-id` marker (or `gh-aw-close-key` when `close-older-key` is set), closes up to 10 of them as "not planned," and adds a comment linking to the new issue. In reusable-workflow scenarios, the `gh-aw-workflow-call-id` marker is used for precise per-caller matching, so issues from different callers sharing the same reusable workflow are not cross-closed. The cleanup runs only if new issue creation succeeds, which makes it a good fit for recurring reports or status updates where only the latest issue should remain open.

```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[weekly-report] "
    labels: [report, automation]
    close-older-issues: true
```

#### Group By Day

The `group-by-day` field (default: `false`) groups same-day workflow runs into a single issue. The handler looks for an existing open issue created **today (UTC)** using the workflow marker (`gh-aw-workflow-id`, or `gh-aw-workflow-call-id` in reusable-workflow scenarios, or `gh-aw-close-key` when `close-older-key` is set), and posts the new content as a **comment** instead of creating a new issue. This is useful for frequent scheduled workflows, such as runs every four hours, because all runs for the day contribute to one issue. Posting as a comment does not consume a max-count slot; if the pre-check fails, normal issue creation is used as a fallback.

```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[Contribution Check Report]"
    labels: [report]
    close-older-issues: true
    group-by-day: true
```

#### Title-Based Deduplication

The `deduplicate-by-title` field drops duplicate issues by comparing titles before creation. Accepts:

- `true` — match titles exactly (after normalization)
- integer `0`–`100` — match titles within the given Levenshtein edit distance (e.g., `1` allows one-character differences)

Deduplication runs at both the MCP tool-call boundary (within-run drops with immediate `duplicate_dropped` feedback to the agent) and at apply time (within-run plus open and recently-closed repository issues). Dropped items are recorded in the safe-output summary with the matched title, edit distance, and source (`mcp-precheck`, `within-run`, or `repo-level`).

The optional `deduplicate-by-labels` array drops duplicates when an existing issue has **all** listed labels. It works independently of `deduplicate-by-title`; when both are configured, both the title and all labels must match (AND). Filters apply within-run and to repository searches for open issues and issues closed within the last 30 days. Omitted, empty, or whitespace-only label filters preserve title-only behavior; without either filter, deduplication is disabled.

Filter labels must be literal strings, not GitHub Actions expressions. Repository filtering uses GitHub's issue-search syntax; matching labels containing double quotes or backslashes is not verified. Prefer labels without those characters. The `labels` field only controls labels applied at creation. Include filter labels in `labels` (or supply them in the tool call) if newly created issues should match future deduplication searches; filter labels are not added automatically.

```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[docs-consistency-check] "
    labels: [documentation, automated]
    deduplicate-by-title: 1   # tolerate one-character title differences
    deduplicate-by-labels: [documentation, automated]
```

#### Searching for Workflow-Created Items

All items created by workflows (issues, pull requests, discussions, and comments) include a hidden **workflow-id marker** in their body:

```html
<!-- gh-aw-workflow-id: WORKFLOW_NAME -->
```

You can use this marker to find all items created by a specific workflow on GitHub.com.

**Search Examples:**

```
# Open issues from a specific workflow
repo:owner/repo is:issue is:open "gh-aw-workflow-id: daily-team-status" in:body

# All items from any workflow in an org
org:your-org "gh-aw-workflow-id:" in:body

# Comments from a specific workflow
repo:owner/repo "gh-aw-workflow-id: bot-responder" in:comments
```

### Close Issue (`close-issue:`)

Closes GitHub issues with an optional comment and state reason. Filters by labels and title prefix control which issues can be closed.

```yaml wrap
safe-outputs:
  close-issue:
    target: "triggering"              # "triggering" (default), "*", or number
    required-labels: [automated]      # only close if ALL these labels are present
    required-title-prefix: "[bot]"    # only close matching prefix
    max: 20                           # max closures (default: 1)
    target-repo: "owner/repo"         # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    state-reason: "duplicate"         # completed (default), not_planned, duplicate
    allow-body: false               # prevent closing comment (drop body if provided)
```

**Target**: `"triggering"` (requires issue event), `"*"` (any issue), or number (specific issue).

**State Reasons**: `completed`, `not_planned`, `duplicate` (default: `completed`). Can also be set per-item in agent output.

**`duplicate_of`**: When closing as a duplicate (agent sets `state_reason: duplicate`), the agent may also supply a `duplicate_of` field pointing to the canonical issue. Accepts a bare number (`123`), a `#`-prefixed number (`#123`), an `owner/repo#number` reference, or a full GitHub issue URL. When provided, creates a native GitHub **"marked this as a duplicate of #X"** relationship in the timeline — no separate comment needed for the linkage. Falls back gracefully (logs a warning) if the duplicate marking fails.

**`allow-body: false`**: When set, any `body` field the agent provides is dropped (a warning is logged) and the issue is closed without posting a comment. Use this when you want to guarantee a clean close with no duplicate comment — for example, when a prior `add-comment` step already posted the summary.

### Comment Creation (`add-comment:`)

Posts comments on issues, PRs, or discussions. Defaults to triggering item; use `target: "*"` for any, or number for specific items. When combined with `create-issue`, `create-discussion`, or `create-pull-request`, includes "Related Items" section.

For issue-only comments, set `pull-requests: false` and provide an explicit issue `target` (a number or expression), or use the triggering item of an `issues` workflow. With issues enabled and discussions disabled (the defaults), the generated jobs and GitHub App tokens omit Pull requests permissions unless another output or a PR-capable trigger requires them. Reusable workflows retain PR reads even with an explicit target because they inherit the caller's event context. Ambiguous targets such as `"*"` also retain PR reads. Issue-only failure reports retain Actions and Checks reads and issue-reporting permissions, but omit optional PR metadata enrichment.

For machine-readable state such as an incremental review's baseline commit, use [`safe-outputs.data`](#structured-data-data). HTML comments in the agent-provided body are stripped; structured data is published as fenced JSON. Set `collapse-data: true` to collapse the JSON without changing its values.
The `add_comment` tool rejects obvious placeholder bodies such as `test` and `test body` before recording the output or consuming the comment budget. Intent checks also recognize `test ` followed by the corresponding field name, such as `test title` for issue or pull request titles. Matching ignores case and repeated whitespace, but preserves substantive content such as `Test coverage improved`. Rejected calls return a validation error so the agent can submit the real comment.

Use `required-labels` to only comment on issues/PRs that have **all** of the specified labels. Use `required-title-prefix` to only comment on issues/PRs whose title starts with the given prefix. These filters apply to issues and PRs only (not discussions).

`max-links` accepts a positive integer and defaults to 50. It counts every `http://` or `https://` URL occurrence in agent-provided content, including repeated URLs. Generated footer and metadata links do not count toward this limit. Both tool invocation and comment posting enforce the configured limit; the final body still must satisfy length and mention limits. Raise `max-links` for trusted link-heavy reports.

```yaml wrap
safe-outputs:
  add-comment:
    max: 3                       # max comments (default: 1)
    max-links: 100                # max URL occurrences in agent content (default: 50)
    collapse-data: true            # collapse structured data (default: false)
    target: "*"                  # "triggering" (default), "*", or number
    allows-comment-ids: ${{ needs.prepare.outputs.comment_ids }} # comment IDs the agent may update when target is "*"
    discussions: true            # request discussions:write permission (default: false)
    target-repo: "owner/repo"    # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    hide-older-comments: true    # hide previous comments from same workflow
    allowed-reasons: [outdated]  # restrict hiding reasons (optional)
    footer: false                # omit AI-generated footer (default: true)
    normalize-closing-keywords: true # strip backticks around recognized issue-closing keywords in body text
    required-labels: [bot, automated]  # only comment if item has ALL of these labels
    required-title-prefix: "[bot] "    # only comment if item title starts with this prefix
```

> [!TIP]
> Use `footer: false` to suppress the "Generated by..." attribution line in posted comments. See [Footer Control](/gh-aw/reference/footers/) for global and per-handler options.

When `target: "*"` is configured, the agent may update an existing issue or pull request comment by passing `comment_id` only if that ID appears in `allows-comment-ids`. Populate `allows-comment-ids` from trusted workflow state (for example, an earlier step output) rather than agent output.

Set `replace-older-comments: true` to update the newest comment from the workflow's authenticated author on the target issue or PR bearing this caller workflow's `gh-aw-workflow-call-id` marker, instead of posting a new comment on every run. If no matching comment exists, a new comment is posted. The replacement includes a fresh footer and run link; staged mode only previews the comment and never edits it. When no caller workflow ID is available, matching uses the workflow ID marker. This option cannot be combined with `hide-older-comments`.

#### Normalize closing keywords

Set `normalize-closing-keywords: true` to strip wrapping backticks from recognized issue-closing keywords in body text (for example, `` `Closes #123` `` becomes `Closes #123` so GitHub can process it as a closing keyword). This field is supported by `create-issue` and `add-comment` on this page, and by `create-pull-request` in [Safe Outputs (Pull Requests)](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-creation-create-pull-request).

The author of the parent issue, PR, or discussion receiving the comment is automatically preserved as an allowed mention. This means `@username` references to the issue/PR/discussion author are not neutralized when the workflow posts a reply.

#### Hide Older Comments

Set `hide-older-comments: true` to minimize previous comments from the same workflow (identified by `GITHUB_WORKFLOW`) before posting new ones. Useful for status updates. Allowed reasons: `spam`, `abuse`, `off_topic`, `outdated` (default), `resolved`, `low_quality`.

To also minimize comments from one or more other workflows in the same pass, use the object form with `match`:

```yaml wrap
safe-outputs:
  add-comment:
    hide-older-comments:
      enabled: true
      match:
        - other_workflow
        - yet-another
```

`match` is an exact-match list of workflow IDs (the `GITHUB_WORKFLOW` value, not the file name). The current workflow is always included; entries in `match` are added to the set. Set `enabled: false` to disable hiding while keeping the object form. The boolean form (`hide-older-comments: true`) is still supported for the single-workflow case.

#### Append-Only Status Comments

By default, gh-aw posts an activation comment when a workflow starts, then updates that same comment with the final status.

If you prefer an append-only timeline (never editing existing comments), set:

```yaml wrap
safe-outputs:
  messages:
    append-only-comments: true
```

When enabled, the workflow completion notifier creates a new comment instead of editing the activation comment.

### Hide Comment (`hide-comment:`)

Collapses comments in GitHub UI with reason. Requires GraphQL node IDs (e.g., `IC_kwDOABCD123456`), not REST numeric IDs. Reasons: `spam`, `abuse`, `off_topic`, `outdated`, `resolved`, `low_quality`.

`required-labels` and `required-title-prefix` are not supported for `hide-comment`. Use `target` and `allowed-reasons` to restrict comment hiding.

```yaml wrap
safe-outputs:
  hide-comment:
    max: 5                    # max comments (default: 5)
    target-repo: "owner/repo" # cross-repository
    discussions: true         # request discussions:write permission (default: false)
```

### Add Labels (`add-labels:`)

Adds labels to issues or PRs. Specify `allowed` to restrict to specific labels or glob patterns, or `blocked` to deny specific label patterns regardless of the allow list.

The safe-outputs MCP server rejects label names longer than 50 characters before recording an operation. This limit applies to string labels and structured label `name` fields, including labels in issue, discussion, and pull request tools.

`max` limits the number of `add_labels` calls (default: 5); `max-labels` limits the labels in each call (default: 10). Calls exceeding `max-labels` are rejected without adding any labels.

Use `required-labels` to only add labels to issues/PRs that already have **all** of the specified labels. Use `required-title-prefix` to only add labels to issues/PRs whose title starts with the given prefix.

By default, labels that don't already exist in the target repository are rejected with an error. Set `create-if-missing: true` to automatically create any missing labels before they are applied.

Use `item-schema` to narrow the label item shape shown to the agent and enforced when the MCP tool is called. The schema must remain compatible with the built-in string-or-object label schema: it can require existing fields, exclude optional fields, or restrict values, but cannot add fields or loosen built-in constraints.

```yaml wrap
safe-outputs:
  add-labels:
    allowed: [bug, team-*, area/*] # restrict to specific labels or glob patterns
    blocked: ["~*", "*[bot]"]   # deny labels matching these glob patterns
    max: 10                      # max add_labels calls (default: 5)
    max-labels: 5                # max labels per call (default: 10)
    target: "*"                  # "triggering" (default), "*", or number
    target-repo: "owner/repo"    # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    required-labels: [automated, bot]  # only operate if item has ALL of these labels
    required-title-prefix: "[bot] "    # only operate if item title starts with this prefix
    create-if-missing: true            # auto-create labels that don't already exist (default: false)
    item-schema:
      type: object
      required: [name, confidence]
      additionalProperties: false
      properties:
        name: { type: string }
        confidence: { type: string, enum: [HIGH, MEDIUM, LOW] }
        suggest: { type: boolean }
        rationale: { type: string }
```

#### Blocked Label Patterns

Both `allowed` and `blocked` accept glob patterns and are evaluated in this order:
1. `blocked` patterns first (security boundary)
2. `allowed` patterns second (if provided)

Any label matching a blocked pattern is rejected, even if it also matches an allowed pattern. This provides infrastructure-level protection against prompt injection attacks in repositories with many labels where maintaining an exhaustive allowlist is impractical.

Common patterns:

| Pattern | Effect |
|---------|--------|
| `~*` | Denies all labels starting with `~` (often used as workflow triggers) |
| `*[bot]` | Denies all labels ending with `[bot]` (administrative bot labels) |
| `stale` | Denies the exact `stale` label |

```yaml wrap
safe-outputs:
  add-labels:
    blocked: ["~*", "*[bot]"]         # Blocked patterns evaluated first
    allowed: [bug, team-*, area/*]    # Allowed patterns applied after blocked check
    max: 5
```

### Remove Labels (`remove-labels:`)

Removes labels from issues or PRs. Specify `allowed` to restrict which labels can be removed (specific labels or glob patterns), or `blocked` to prevent removal of specific label patterns. If a label is not present on the item, it will be silently skipped.

Use `required-labels` to only remove labels from issues/PRs that already have **all** of the specified labels. Use `required-title-prefix` to only remove labels from issues/PRs whose title starts with the given prefix.

The `remove_labels` tool accepts structured label objects for compatibility, but ignores their `rationale`, `confidence`, and `suggest` fields.

```yaml wrap
safe-outputs:
  remove-labels:
    allowed: [automated, team-*] # restrict to specific labels or glob patterns (optional)
    blocked: ["~*"]              # deny removal of labels matching these glob patterns
    issues: true                 # include issues: write permission (default: true)
    pull-requests: false         # exclude pull-requests: write permission (default: true)
    max: 3                       # max operations (default: 3)
    target: "*"                  # "triggering" (default), "*", or number
    target-repo: "owner/repo"    # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    required-labels: [automated]  # only operate if item has ALL of these labels
    required-title-prefix: "[bot] "  # only operate if item title starts with this prefix
```

**Target**: `"triggering"` (requires issue/PR event), `"*"` (any issue/PR), or number (specific issue/PR).

Set `issues: false` or `pull-requests: false` to omit the corresponding write permission. Both default to `true` when omitted, and at least one must be enabled.

When `allowed` is omitted or set to `null`, any labels can be removed. Use `allowed` to restrict removal to specific labels or glob patterns, providing control over which labels agents can manipulate. The `blocked` field takes precedence over `allowed`.

**Example use case**: Label lifecycle management where agents add temporary labels during triage and remove them once processed.

```yaml wrap
safe-outputs:
  add-labels:
    allowed: [needs-triage, automation]
  remove-labels:
    allowed: [needs-triage]  # agents can remove triage label after processing
```

### Add Reviewer (`add-reviewer:`)

Adds reviewers to pull requests.

See the full reference: [Safe Outputs (Pull Requests) — add-reviewer](/gh-aw/reference/safe-outputs-pull-requests/#add-reviewer-add-reviewer)

### Assign Milestone (`assign-milestone:`)

Assigns issues to milestones. Specify `allowed` to restrict to specific milestone titles. Agents can provide a milestone by title (`milestone_title`) instead of by number (`milestone_number`), and the handler resolves the number internally.

```yaml wrap
safe-outputs:
  assign-milestone:
    allowed: [v1.0, v2.0]    # restrict to specific milestone titles
    auto_create: true         # auto-create milestones in the allowed list if they don't exist
    max: 1                   # max assignments (default: 1)
    target-repo: "owner/repo" # cross-repository
    required-labels: [automated]     # only assign if item has ALL these labels
    required-title-prefix: "[bot] "  # only assign if item title starts with this prefix
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

When `auto_create: true` is set, any milestone from the `allowed` list that does not yet exist in the repository is created automatically before the assignment. Without `auto_create`, the handler returns a clear error listing the available milestones and suggesting `auto_create: true`.

### Issue Updates (`update-issue:`)

Updates issue status, title, or body. Only explicitly enabled fields can be updated. Status must be "open" or "closed". The `operation` field controls how body updates are applied: `append` (default), `prepend`, `replace`, or `replace-island`. Use `required-title-prefix` to restrict updates to issues whose titles start with a specific prefix, and `required-labels` to restrict to issues that have all the specified labels.

```yaml wrap
safe-outputs:
  update-issue:
    status:                   # enable status updates
    title:                    # enable title updates
    body:                     # enable body updates
    operation: replace-island # default body operation when omitted by the agent
    required-title-prefix: "[bot] "  # only update issues with this title prefix
    required-labels: [automated]     # only update if ALL these labels are present
    max: 3                    # max updates (default: 1)
    target: "*"               # "triggering" (default), "*", or number
    target-repo: "owner/repo" # cross-repository
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

**Target**: `"triggering"` (requires issue event), `"*"` (any issue), or number (specific issue).

When using `target: "*"`, the agent must provide `issue_number` or `item_number` in the output to identify which issue to update.

**Required Filters**: When `required-title-prefix` is set, the update is rejected if the target issue's current title does not start with the specified prefix. When `required-labels` is set, the update is rejected unless the issue has **all** of the specified labels. These filters ensure agents can only modify issues that have been explicitly tagged for automated updates.

**Operation Types** (for body updates):

- `append` (default): Adds content to the end with separator and attribution
- `prepend`: Adds content to the start with separator and attribution
- `replace`: Completely replaces existing body with new content and attribution
- `replace-island`: Updates a specific section marked with HTML comments

Agent output format: `{"type": "update_issue", "issue_number": 123, "operation": "append", "body": "..."}`. The agent's `operation` field is optional: when omitted, the handler uses `safe-outputs.update-issue.operation`, or `append` if no workflow default is configured. An explicit agent operation overrides the workflow default. For tracker issues rewritten each run, set `operation: replace-island`. If the workflow's island is absent, including on the first run, `replace-island` appends a new island to the existing body with a separator; subsequent runs replace that island and preserve the surrounding issue text. Each call must include at least one update field: `status`, `title`, `body`, `labels`, `assignees`, `milestone`, or `artifacts`; an issue number or operation alone is rejected. Set `milestone` to `null` to clear the issue's milestone; omitting `milestone` leaves it unchanged.
Labels supplied to `update-issue` are added without removing existing labels. Use the separately configured `remove-labels` safe output when labels need to be removed.
For issue field updates, use [`set_issue_field`](#set-issue-field-set-issue-field).

#### Updating Issue Artifacts

`update_issue` accepts the same [artifact inputs](#issue-artifacts) as `create_issue`: a `name`, exactly one of inline `body` or absolute `path`, and an optional `type` (default: `generic`). An artifact-only call leaves the issue body unchanged.

```yaml wrap
safe-outputs:
  update-issue:
    target: triggering
    max-issue-artifacts: 3       # per-call limit (default: 10; <=0 disables)
    max-issue-artifact-size: 1mb # per-artifact UTF-8 bytes (default: 1 MB)
```

Agent output: `{"type":"update_issue","artifacts":[{"name":"Plan","type":"plan","body":"Implementation plan"}]}`.

Artifacts are matched by exact, case-sensitive sanitized name on the target issue. A new name creates an artifact; a matching name updates that artifact and adds a version rather than creating a duplicate. If duplicate names already exist, the lowest-numbered artifact is updated. The type must match the existing artifact because the API cannot change it.

The same path guards, sanitization, and pre- and post-sanitization size checks as `create_issue` apply. Target authorization, required filters, cross-repository restrictions, and credentials also apply to artifacts. Staged mode makes no artifact API calls. Attachment failures report the target issue's number and URL and the count already attached or updated; prior issue edits and artifact writes are not rolled back, and the entire update is not retried.

### Create Issue Artifact

`safe-outputs.create-issue-artifact` is **experimental** while [GitHub issue artifacts are in public preview](https://blog.github.com/changelog/2026-10-28-issue-artifacts-are-now-in-public-preview/). It attaches a new artifact to an existing issue without changing the issue or updating any existing artifact. To update an artifact by name, use [`update-issue`](#updating-issue-artifacts) instead. Unlike `upload-artifact`, the result appears on the issue, not on the Actions run.

```aw wrap
safe-outputs:
  create-issue-artifact:
    max: 2
    max-size: 256kb
    allowed-types: [generic, plan]
```

Each `create_issue_artifact` call takes one `artifact` object with a `name`, an optional `type` (`generic`, `plan`, `link`, or `embedded_html`), and exactly one of `body` or `path`. `path` follows the [issue artifact file rules](#issue-artifacts), and the file's UTF-8 text is included in the threat scan.

Issue artifacts are text-only, including when supplied through `create_issue` or `update_issue`. The GitHub issue artifact API accepts a text body, not binary attachments. The `artifact_type`, `content`, `file`, and `attachments` fields belong to [pull request artifacts](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-artifacts-create-pull-request-artifact), which use a separate API and support native PNG attachments.

`max` limits artifacts per run: the default is `1`, and the maximum is `5`. `max-size` limits each body's UTF-8 byte count before and after sanitization and defaults to `1mb` (1 MiB). `allowed-types` is a non-empty list; omit it to allow all four types. Omitting `artifact.type` selects `generic`, which must be allowed. Threat detection requires the structured agent-output evidence to fit within 64 KiB; larger evidence blocks publication.

By default, the output attaches to the triggering issue. Set `target` to a fixed issue number or to `'*'` to let the agent supply `issue_number`. With `target: '*'`, `issue_number` can be a temporary ID such as `aw_report` from a `create_issue` call in the same run and destination repository. The artifact waits for the issue to be created. `target-repo` and `allowed-repos` control repository routing. The publishing token needs `issues: write`; the default GitHub Actions token can be used without configuring an external token or GitHub App. `staged: true` previews the operation without writing. A clean AI threat-detection verdict is required: warnings, skipped detection, and unreadable agent output block publication.

### Pull Request Updates (`update-pull-request:`)

Updates PR title or body.

See the full reference: [Safe Outputs (Pull Requests) — update-pull-request](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-updates-update-pull-request)

### Link Sub-Issue (`link-sub-issue:`)

Links issues as sub-issues using GitHub's parent-child issue relationships. Supports filtering by labels and title prefixes for both parent and sub issues.

```yaml wrap
safe-outputs:
  link-sub-issue:
    target: "*"                         # use the agent's explicit parent
    parent-required-labels: [epic]        # parent must have these labels
    parent-title-prefix: "[Epic]"         # parent must match prefix
    sub-required-labels: [task]           # sub must have these labels
    sub-title-prefix: "[Task]"            # sub must match prefix
    max: 1                                # max links (default: 1)
    target-repo: "owner/repo"             # cross-repository
    allowed-repos: ["owner/repo1"]        # additional allowed repositories
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

Agent output includes `parent_issue_number` and `sub_issue_number`. Validation ensures both issues exist and meet label/prefix requirements before linking.

`target` selects the parent: `"triggering"` (the default) uses the triggering issue, a fixed issue number uses that parent, and `"*"` uses the agent's `parent_issue_number`, including a temporary ID for a newly created parent. Triggering and fixed targets ignore the agent's parent selection. Scheduled and `workflow_dispatch` runs without issue context must configure `"*"` or a fixed parent; the default fails even if the agent supplies `parent_issue_number`.

Both effective issues must belong to the same repository, and that repository must match `target-repo` or appear in `allowed-repos` before any issue read or link mutation. This check applies after temporary IDs resolve, including deferred retries. `target: "*"` permits agent-selected parents, not unrestricted repositories; repository wildcards are controlled separately by `target-repo` and `allowed-repos`.

### Set Issue Type (`set-issue-type:`)

Sets or clears the type of a GitHub issue. Issue types must be configured in repository or organization settings. Pass an empty string `""` to clear the current issue type.

```yaml wrap
safe-outputs:
  set-issue-type:                          # null enables with defaults
    allowed: ["Bug", "Feature", "Task"]   # restrict allowed types (omit for any type)
    max: 5                                 # max operations (default: 5)
    target: "triggering"                   # "triggering" (default), "*", or issue number
    target-repo: "owner/repo"              # cross-repository
    allowed-repos: ["owner/repo1"]         # additional allowed repositories
    required-labels: [automated]           # only operate if item has ALL these labels
    required-title-prefix: "[bot] "        # only operate if item title starts with this prefix
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }}
```

Agent calls `set_issue_type` with `issue_type` (the type name) and optionally `issue_number`. Omitting `issue_number` targets the triggering issue.

### Set Issue Status (`set-issue-status:`)

Sets a [native issue planning status](https://docs.github.com/en/issues/tracking-your-work-with-issues/learning-about-issues/about-issue-statuses),
not a Projects Status field or an issue's open/closed state. Issue statuses are in public preview and subject to change; they must be
available in the target repository.

```yaml wrap
safe-outputs:
  set-issue-status:
    allowed: [Todo, "In progress"]
    target: triggering
    max: 5
```

The `set_issue_status` tool requires `status` (a status name or positive numeric
ID), and accepts `issue_number` and `repo` subject to the configured target and
repository restrictions. Names resolve case-insensitively, ignoring surrounding whitespace, against the target
repository's available planning statuses; numeric IDs must also be present in
that repository. Statuses cannot be cleared.

With the [experimental Draft issue flag](#draft-issues-experimental), the agent
can also request `status: Draft` if permitted by `allowed`. Moving a closed issue
to Draft still requires `allow-reopen: true`.

| Configuration | Default | Meaning |
|---|---|---|
| `allowed` | Unrestricted | Allowed status names or numeric IDs, checked after resolution |
| `allow-close` | `false` | Authorize transitions from open to closed |
| `allow-reopen` | `false` | Authorize transitions from closed to open |
| `target` | `triggering` | Triggering issue, fixed number, or `"*"` for agent selection |
| `required-labels` | None | Require every configured label |
| `required-title-prefix` | None | Require the configured title prefix |
| `target-repo`, `allowed-repos` | Current repository | Standard cross-repository restrictions |
| `max` | `5` | Per-run operation limit |

Standard `staged`, `github-token`, and `github-app` options also apply.
The handler fetches current state immediately before mutation. Selecting the
existing status is a no-op. `completed`, `not_planned`, and `duplicate` close an
issue; selecting an open category reopens a closed issue. Changing the close
reason of a closed issue requires **both** `allow-close` and `allow-reopen`.
Duplicate status additionally requires `duplicate_of`, identifying the
same-repository issue being duplicated. Changing an existing canonical duplicate
target also requires both permissions. Duplicate relationships are verified
through GraphQL; unavailable relationship evidence fails closed. These
permissions are independent of
the allowlist and of other safe outputs: enabling `close-issue` or
`update-issue.status` does not authorize transitions through this tool.

Unknown categories, missing statuses, unavailable preview endpoints, and denied
API permissions fail closed; there is no fallback to a state-only mutation.
Staged execution previews but never mutates. Successful writes are verified
against the returned status before being reported as applied effects.
Current-state checks are not atomic compare-and-set: concurrent changes remain
possible between a read and write. Work Queue and Repo Factory integration are
not included.

`update-issue.status` remains backward compatible: it still means `open` or
`closed`, not a planning status. GitHub may update the planning status as a side
effect of those state changes.

### Set Issue Field (`set-issue-field:`)

Sets one issue field value by field name and value, without needing the broader `update-issue` tool path.

```yaml wrap
safe-outputs:
  set-issue-field:                        # null enables with defaults
    max: 5                                # max operations (default: 5)
    target: "triggering"                  # "triggering" (default), "*", or issue number
    allowed-fields: [Priority, Iteration] # restrict issue fields this workflow may set
    target-repo: "owner/repo"             # cross-repository
    allowed-repos: ["owner/repo1"]        # additional allowed repositories
    required-labels: [automated]          # only operate if item has ALL these labels
    required-title-prefix: "[bot] "       # only operate if item title starts with this prefix
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }}
```

Agent calls `set_issue_field` with `value`, and either `field_name` (preferred) or `field_node_id`. It can also pass `issue_number`; if omitted, the triggering issue is targeted.

#### `set_issue_field` tool schema

| Parameter | Type | Required | Description | Example |
|-----------|------|----------|-------------|---------|
| `value` | `string` | Yes | Field value to set. For date fields use `YYYY-MM-DD`; for single-select use an existing option label. | `"High"` |
| `field_name` | `string` | Conditional* | Field display name used for automatic discovery. | `"Priority"` |
| `field_node_id` | `string` | Conditional* | GraphQL node ID of the field, used to skip name discovery. | `"PVTF_lADO..."` |
| `issue_number` | `number \| string` | No | Issue number to update. If omitted, uses the triggering issue. | `123` |
| `repo` | `string` | No | Optional `owner/repo` override when cross-repository updates are enabled. | `"owner/repo"` |

\* Provide **at least one** of `field_name` or `field_node_id`.

```json
{
  "type": "set_issue_field",
  "issue_number": 123,
  "field_name": "Priority",
  "value": "High"
}
```

#### Issue field discovery

When `field_name` is provided, the handler fetches the repository's issue fields and resolves the matching one. If the field is unknown, the error lists available names and suggests `field_node_id`:

```text
Issue field "Urgency" not found. Available fields: Priority, Iteration, Story Points.
Use a listed field_name or provide field_node_id to bypass discovery.
```

Retry with `{"type": "set_issue_field", "field_node_id": "PVTF_lADOExampleFieldId", "value": "P0"}` to skip discovery.

#### Triage example

```yaml wrap
safe-outputs:
  update-issue:
    target: triggering
    body:
  set-issue-field:
    target: triggering
    allowed-fields: [Priority, Iteration]
```

```json
[
  {"type": "update_issue", "body": "Initial triage complete.", "operation": "append"},
  {"type": "set_issue_field", "field_name": "Priority", "value": "High"},
  {"type": "set_issue_field", "field_name": "Iteration", "value": "Sprint 42"}
]
```

### Project Creation (`create-project:`)

Creates new GitHub Projects V2 boards. Requires a write-capable PAT or GitHub App token ([project token authentication](/gh-aw/patterns/project-ops/#project-token-authentication)); default `GITHUB_TOKEN` lacks Projects v2 access. Supports optional view configuration to create custom project views at creation time.

Use separate tokens as shown in ProjectOps examples:
- `GH_AW_READ_PROJECT_TOKEN` for `tools.github` reads
- `GH_AW_WRITE_PROJECT_TOKEN` for `safe-outputs` project writes

```yaml wrap
safe-outputs:
  create-project:
    max: 1                              # max operations (default: 1)
    github-token: ${{ secrets.GH_AW_WRITE_PROJECT_TOKEN }}
    target-owner: "myorg"               # default target owner (optional)
    title-prefix: "Project"             # default title prefix (optional)
    views:                              # optional: auto-create views
      - name: "Sprint Board"
        layout: board
        filter: "is:issue is:open"
      - name: "Task Tracker"
        layout: table
```

When `views` are configured, they are created automatically after project creation. GitHub's default "View 1" will remain, and configured views are created as additional views.

The `target-owner` field is an optional default. When configured, the agent can omit the owner field in tool calls, and the default will be used. The agent can still override by providing an explicit owner value.

**Without default** (agent must provide owner):

```javascript
create_project({
  title: "Project: Security Q1 2025",
  owner: "myorg",
  owner_type: "org",  // "org" or "user" (default: "org")
  item_url: "https://github.com/myorg/repo/issues/123"  // Optional issue to add
});
```

**With default configured** (agent only needs title):

```javascript
create_project({
  title: "Project: Security Q1 2025"
  // owner uses configured default
  // owner_type defaults to "org"
  // Can still override: owner: "...", owner_type: "user"
});
```

Optionally include `item_url` (GitHub issue URL) to add the issue as the first project item. Exposes outputs: `project-id`, `project-number`, `project-title`, `project-url`, `item-id` (if item added).

> [!IMPORTANT]
> **Token Requirements**: The default `GITHUB_TOKEN` **cannot** create projects. You **must** configure a PAT with Projects permissions:
>
> - **Classic PAT**: `project` scope (user projects) or `project` + `repo` scope (org projects)
> - **Fine-grained PAT**: Organization permissions → Projects: Read & Write

> [!NOTE]
> You can configure views directly during project creation using the `views` field (see above), or later using `update-project` to add custom fields and additional views. For pattern guidance, see [Monitoring with Projects](/gh-aw/experimental/monitoring-with-projects/).

### Project Board Updates (`update-project:`)

Manages GitHub Projects boards. Requires a write-capable PAT or GitHub App token ([project token authentication](/gh-aw/patterns/project-ops/#project-token-authentication)); default `GITHUB_TOKEN` lacks Projects v2 access. Update-only by default; set `create_if_missing: true` to create boards (requires appropriate token permissions).

When using `github-app`, issue-backed project item resolution also requires `issues: read` on the minted token (in addition to `organization-projects: write`). This applies to `update-project`, and also to `create-project` when `item_url` is used to resolve an issue into a project item.

```yaml wrap
safe-outputs:
  update-project:
    project: "https://github.com/orgs/myorg/projects/42"  # required: target project URL
    max: 20                         # max operations (default: 10)
    github-token: ${{ secrets.GH_AW_WRITE_PROJECT_TOKEN }}
    target-repo: "org/default-repo"         # optional: default repo for target_repo resolution
    allowed-repos: ["org/repo-a", "org/repo-b"]  # optional: additional repos for cross-repo items
    views:                          # optional: auto-create views
      - name: "Sprint Board"
        layout: board
        filter: "is:issue is:open"
      - name: "Task Tracker"
        layout: table
      - name: "Roadmap"
        layout: roadmap
```

Agent output messages **must** explicitly include the `project` field — the configured value is for documentation purposes only. Exposes outputs: `project-id`, `project-number`, `project-url`, `item-id`.

#### Cross-Repository Content Resolution

For **organization-level projects** that aggregate issues from multiple repositories, use `target_repo` in the agent output to specify which repo contains the issue or PR:

```yaml wrap
safe-outputs:
  update-project:
    project: "https://github.com/orgs/myorg/projects/42"
    github-token: ${{ secrets.GH_AW_WRITE_PROJECT_TOKEN }}
    allowed-repos: ["org/docs", "org/backend", "org/frontend"]
```

The agent can then specify `target_repo` alongside `content_number`:

```json
{
  "type": "update_project",
  "project": "https://github.com/orgs/myorg/projects/42",
  "content_type": "issue",
  "content_number": 123,
  "target_repo": "org/docs",
  "fields": { "Status": "In Progress" }
}
```

Without `target_repo`, the workflow's host repository is used to resolve `content_number`.

#### Supported Field Types

GitHub Projects V2 supports various custom field types. The following field types are automatically detected and handled:

- **`TEXT`** - Text fields (default)
- **`DATE`** - Date fields (format: `YYYY-MM-DD`)
- **`NUMBER`** - Numeric fields (story points, estimates, etc.)
- **`ITERATION`** - Sprint/iteration fields (matched by iteration title)
- **`SINGLE_SELECT`** - Dropdown/select fields (creates missing options automatically)

**Example field usage:**

```yaml
fields:
  status: "In Progress"          # SINGLE_SELECT field
  start_date: "2026-01-04"       # DATE field
  story_points: 8                # NUMBER field
  sprint: "Sprint 42"            # ITERATION field (by title)
  priority: "High"               # SINGLE_SELECT field
```

> [!NOTE]
> Field names are case-insensitive and automatically normalized (e.g., `story_points` matches `Story Points`).

#### Creating Project Views

Project views can be created automatically by declaring them in the `views` array. Views are created when the workflow runs, after processing update_project items from the agent.

**View configuration:**

```yaml
safe-outputs:
  update-project:
    project: "https://github.com/orgs/myorg/projects/42"
    github-token: ${{ secrets.GH_AW_WRITE_PROJECT_TOKEN }}
    views:
      - name: "Sprint Board"        # required: view name
        layout: board               # required: table, board, or roadmap
        filter: "is:issue is:open"  # optional: filter query
      - name: "Task Tracker"
        layout: table
        filter: "is:issue is:pr"
      - name: "Roadmap"
        layout: roadmap
```

**View properties:**

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `name` | string | Yes | View name (e.g., "Sprint Board", "Task Tracker") |
| `layout` | string | Yes | View layout: `table`, `board`, or `roadmap` |
| `filter` | string | No | Filter query (e.g., `is:issue is:open`, `label:bug`) |
| `visible-fields` | array | No | Field IDs to display (table/board only, not roadmap) |

**Layout types:** `table` (list), `board` (Kanban), `roadmap` (timeline). The `filter` field accepts standard GitHub search syntax (e.g., `is:issue is:open`, `label:bug`).

Views are created automatically during workflow execution. The workflow must include at least one `update_project` operation to provide the target project URL.

### Project Status Updates (`create-project-status-update:`)

Creates status updates on GitHub Projects boards to communicate progress, findings, and trends. Status updates appear in the project's Updates tab and provide a historical record of execution. Requires a write-capable PAT or GitHub App token ([project token authentication](/gh-aw/patterns/project-ops/#project-token-authentication)); default `GITHUB_TOKEN` lacks Projects v2 access.

```yaml wrap
safe-outputs:
  create-project-status-update:
    project: "https://github.com/orgs/myorg/projects/73"  # required: target project URL
    max: 1                          # max updates per run (default: 1)
    github-token: ${{ secrets.GH_AW_WRITE_PROJECT_TOKEN }}
```

Use `create-project-status-update: null` to enable this output with its defaults. The configured URL sets up the project URL and token, but it does not fill the handler's `project` field; each agent output message **must** explicitly include its own `project` URL. Often used by scheduled and orchestrator workflows to post run summaries.

#### Required Fields

| Field | Type | Description |
|-------|------|-------------|
| `project` | URL | Full GitHub project URL (e.g., `https://github.com/orgs/myorg/projects/73`). **Required** in every agent output message. |
| `body` | Markdown | Status update content with summary, findings, and next steps |

#### Optional Fields

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `status` | Enum | `ON_TRACK` | Status indicator: `ON_TRACK`, `AT_RISK`, `OFF_TRACK`, `COMPLETE`, `INACTIVE` |
| `start_date` | Date | Today | Run start date (format: `YYYY-MM-DD`) |
| `target_date` | Date | Today | Projected completion or milestone date (format: `YYYY-MM-DD`) |

**Status values:** `ON_TRACK` (on schedule), `AT_RISK` (potential issues), `OFF_TRACK` (behind schedule), `COMPLETE` (finished), `INACTIVE` (paused).

Exposes outputs: `status-update-id`, `project-id`, `status`.

### Pull Request Creation (`create-pull-request:`)

Creates PRs with code changes. Includes configurable [Protected Files](/gh-aw/reference/safe-outputs-pull-requests/#protected-files) against supply chain attacks.

Detection caution, protected-files `request-review`, or a failed required
`REQUEST_CHANGES` review withholds configured auto-merge and requires independent
review. A successful review request or blocking-review API response alone does
not prove that repository policy enforces human approval.

See the full reference: [Safe Outputs (Pull Requests) — create-pull-request](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-creation-create-pull-request)

```yaml wrap
safe-outputs:
  create-pull-request:
    title-prefix: "[ai] "
    labels: [automation]
    allowed-labels: [bug, team-*] # optional limit on agent labels
    reviewers: [user1, copilot]
    assignees: [user1]            # assignees for fallback issues created when PR creation cannot proceed (including protected-files fallback)
    normalize-closing-keywords: true   # strip backticks around recognized issue-closing keywords in PR body text
    protected-files: fallback-to-issue  # create review issue if protected files modified, git commands (`checkout`, `branch`, `switch`, `add`, `rm`, `commit`, `merge`) are automatically enabled.
```

### Close Pull Request (`close-pull-request:`)

Closes PRs without merging.

See the full reference: [Safe Outputs (Pull Requests) — close-pull-request](/gh-aw/reference/safe-outputs-pull-requests/#close-pull-request-close-pull-request)

### PR Review Comments (`create-pull-request-review-comment:`)

Creates review comments on specific code lines in PRs.

See the full reference: [Safe Outputs (Pull Requests) — create-pull-request-review-comment](/gh-aw/reference/safe-outputs-pull-requests/#pr-review-comments-create-pull-request-review-comment)

### Reply to PR Review Comment (`reply-to-pull-request-review-comment:`)

Replies to existing review comments on pull requests.

See the full reference: [Safe Outputs (Pull Requests) — reply-to-pull-request-review-comment](/gh-aw/reference/safe-outputs-pull-requests/#reply-to-pr-review-comment-reply-to-pull-request-review-comment)

### Submit PR Review (`submit-pull-request-review:`)

Submits a consolidated pull request review with a status decision. All `create-pull-request-review-comment` outputs are automatically collected and included as inline comments in the review.

If the agent calls `submit_pull_request_review`, it can specify a review `body` and `event` (APPROVE, REQUEST_CHANGES, or COMMENT). Both fields are optional — `event` defaults to COMMENT when omitted, and `body` is only required for REQUEST_CHANGES. The agent can also submit a body-only review (e.g., APPROVE) without any inline comments.

If the agent does not call `submit_pull_request_review` at all, buffered comments are still submitted as a COMMENT review automatically.

When the workflow is not triggered by a pull request (e.g. `workflow_dispatch`), set `target` to the PR number (e.g. `${{ github.event.inputs.pr_number }}`) so the review can be submitted. Same semantics as [add-comment](#comment-creation-add-comment) `target`: `"triggering"` (default), `"*"` (use `pull_request_number` from the message), or an explicit number.

For cross-repository scenarios, use `target-repo` to specify the repository where the PR lives. This mirrors the behavior of `create-pull-request-review-comment` and `add-comment`.

```yaml wrap
safe-outputs:
  create-pull-request-review-comment:
    max: 10
  submit-pull-request-review:
    max: 1            # max reviews to submit (default: 1)
    target: "triggering"  # or "*", or e.g. ${{ github.event.inputs.pr_number }} when not in pull_request trigger
    target-repo: "owner/repo"  # cross-repository: submit review on PR in another repo
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    allowed-events: [COMMENT, REQUEST_CHANGES]  # include REQUEST_CHANGES when using supersede mode for blocking reviews
    supersede-older-reviews: true  # dismiss older same-workflow blockers after a clean COMMENT review with no inline findings
    footer: false     # omit AI-generated footer from review body (default: true)
```

Use `allowed-events` to restrict which review event types the agent can submit. This provides infrastructure-level enforcement — for example, `allowed-events: [COMMENT, REQUEST_CHANGES]` prevents the agent from submitting APPROVE reviews regardless of what the agent attempts to output. If omitted, all event types (APPROVE, COMMENT, REQUEST_CHANGES) are allowed.

**Recommendation:** prefer `allowed-events: [COMMENT]` as the default for automated review workflows. This keeps AI feedback visible without creating a persistent merge-blocking state.

Set `supersede-older-reviews: true` only when your workflow intentionally uses `REQUEST_CHANGES` and you want a clean `COMMENT` review with no inline findings to dismiss older blocking bot reviews from the same workflow. A blocking review or one with inline findings does not trigger supersession, and newer reviews are never dismissed. Superseding is best-effort.

### Resolve PR Review Thread (`resolve-pull-request-review-thread:`)

Resolves review threads on pull requests.

See the full reference: [Safe Outputs (Pull Requests) — resolve-pull-request-review-thread](/gh-aw/reference/safe-outputs-pull-requests/#resolve-pr-review-thread-resolve-pull-request-review-thread)

### Code Scanning Alerts (`create-code-scanning-alert:`)

Creates security advisories in SARIF format and submits to GitHub Code Scanning. Supports severity: error, warning, info, note.

```yaml wrap
safe-outputs:
  create-code-scanning-alert:
    max: 50  # max findings (default: unlimited)
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

### Autofix Code Scanning Alerts (`autofix-code-scanning-alert:`)

Creates automated fixes for code scanning alerts. Agent outputs fix suggestions that are submitted to GitHub Code Scanning.

```yaml wrap
safe-outputs:
  autofix-code-scanning-alert:
    max: 10  # max autofixes (default: 10)
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

### Check Run Creation (`create-check-run:`)

Creates a GitHub Check Run that surfaces agent analysis results as a first-class status check on a commit or pull request. Check Runs appear in the PR checks UI and on commits with a pass/fail status.

```yaml wrap
safe-outputs:
  create-check-run:
    name: "Security Analysis"     # check run name in the Checks UI (default: workflow name)
    target: "*"                   # "triggering" (default), "*", or explicit PR number expression
    max: 1                        # max check runs per workflow run (default: 1)
    output:                       # optional static fallbacks used when the agent omits them
      title: "Analysis complete"
      summary: "No findings to report."
    staged: true                  # optional preview mode — emits step summary instead of calling the API
```

The check run `name` is configured in frontmatter, **not** accepted as an agent parameter. When `name` equals the workflow name it is auto-suffixed with `(Result)` to avoid being collapsed into the workflow's own check suite entry in compact UI views.

The agent calls `create_check_run` with the required fields:

```json
{
  "type": "create_check_run",
  "conclusion": "failure",
  "title": "3 issues found",
  "summary": "### Findings\n- Issue A\n- Issue B\n- Issue C"
}
```

`conclusion` must be one of: `success`, `failure`, `neutral`, `cancelled`, `skipped`, `timed_out`, `action_required`. `title` (max 256 characters) and `summary` (max 65535 characters) are required; an optional `text` field provides additional detail content.

#### Pull Request Targeting

The `target` field controls which pull request the check run is attached to:

- **omitted** — the handler uses the captured PR revision, including the reviewed commit for review events. Without a `pull_request` payload it uses `GITHUB_SHA` or `context.sha`. No Pulls API call is made.
- **`triggering`** — resolves the PR number from the event context and fetches the PR via the Pulls API to validate it.
- **`"*"`** — the agent must include `pull_request_number` (or any of the aliases `pr_number`, `pr`, `pull_number`) in each `create_check_run` call. The handler resolves the head SHA via the Pulls API.
- **explicit PR number expression** (e.g. `"${{ github.event.inputs.pr }}"`) — resolves to the specified PR and fetches the head SHA via the Pulls API.

For a target matching the triggering PR, the handler uses the event-captured head SHA (or the reviewed commit for review events). A later push leaves the check on the earlier commit, so the new head needs another run. A missing captured SHA fails closed. For `workflow_run`, every configured target fails closed if the PR association is missing. Otherwise, non-triggering targets use the current API head and are not bound to an analyzed revision. Checks with a PR target or a PR event payload fail closed when `checkout.pull-request-floating-head` is enabled because the selected checkout SHA is not available to the handler.

For a centrally dispatched PR target, the handler requires a matching trusted router snapshot. An issue comment on a PR identifies the PR but not a revision, so a check targeting that PR is not published.

When `target` is configured, the compiled workflow automatically adds the `pull-requests: read` permission required for PR head SHA resolution.

#### Required Permissions

| Configuration | Permissions |
|---------------|-------------|
| `target` omitted | `contents: read`, `checks: write` |
| `target` configured | `contents: read`, `checks: write`, `pull-requests: read` |

A GitHub App credential block (`github-app:`) can be supplied to mint a short-lived installation token scoped to `checks:write` for this handler only.

### Push to PR Branch (`push-to-pull-request-branch:`)

Pushes changes to a PR's branch. Includes configurable [Protected Files](/gh-aw/reference/safe-outputs-pull-requests/#protected-files) against supply chain attacks.

See the full reference: [Safe Outputs (Pull Requests) — push-to-pull-request-branch](/gh-aw/reference/safe-outputs-pull-requests/#push-to-pr-branch-push-to-pull-request-branch)

```yaml wrap
safe-outputs:
  push-to-pull-request-branch:
    target: "*"                 # "triggering" (default), "*", or number
    required-title-prefix: "[bot] "      # require title prefix
    required-labels: [automated]         # require all labels
    signed-commits: false  # optional: use git push directly when signed commits are not required
    protected-files: fallback-to-issue  # create review issue if protected files modified
```

When `push-to-pull-request-branch` is configured, git commands (`checkout`, `branch`, `switch`, `add`, `rm`, `commit`, `merge`) are automatically enabled.

For multi-checkout workflows, if one checkout is marked `current: true` and the PR tool targets that repository, patch generation for both `create-pull-request` and `push-to-pull-request-branch` uses that checkout directory.

### Security Advisory Drafts (`create-security-advisory:`)

> [!NOTE]
> Experimental. The configuration and behavior may change.

Creates a **draft** security advisory in the workflow repository for maintainer review. This output never publishes advisories, creates private forks, or accepts an agent-selected repository.

```yaml wrap
safe-outputs:
  create-security-advisory:
    github-token: ${{ secrets.SECURITY_ADVISORY_TOKEN }}
    max: 1
```

`GITHUB_TOKEN` cannot create draft advisories. Configure `github-token` or `github-app` on this output or globally under `safe-outputs`. Fine-grained tokens and GitHub App installations need **Repository security advisories: write** access to the repository. Classic personal access tokens need the `repo` or `repository_advisories:write` scope, and the authenticated user must be a repository administrator or security manager. See [GitHub's advisory creation API](https://docs.github.com/en/rest/security-advisories/repository-advisories#create-a-repository-security-advisory).

```yaml wrap
safe-outputs:
  create-security-advisory:
    github-app:
      client-id: ${{ vars.ADVISORY_APP_ID }}
      private-key: ${{ secrets.ADVISORY_APP_PRIVATE_KEY }}
```

The compiler scopes the App token to `repository-advisories: write` in the trusted safe-output job; it does not grant this permission to the agent or the Actions token.

Agent calls `create_security_advisory` with required `summary` (1–1024 characters), `description` (1–65000 characters), and `vulnerabilities` (1–100 entries). Each vulnerability requires `package.ecosystem` and optionally accepts `package.name`, `vulnerable_version_range`, `patched_versions`, and `vulnerable_functions`. Optional top-level fields are `severity` (`critical`, `high`, `medium`, `low`) and `cwe_ids` (for example `["CWE-79"]`). The result contains the created advisory's `ghsa_id` and URL. The sanitized description includes standard AI attribution, detection warnings, execution metadata, and global `safe-outputs.body-footer` policy text; the complete description is fitted to 65000 characters while preserving required framework content.

`max` defaults to 1 (literal range 1–10); expressions resolving to `-1` retain the standard unlimited behavior. Each attempted API write consumes the limit, including failed requests; the handler does not retry automatically. `staged: true` previews the complete prepared request in logs and the step summary, with secret values redacted, without credentials or API writes.

> [!CAUTION]
> A private draft does not make the workflow run private. Agent prompts, safe-output payloads, logs, and artifacts may contain advisory details. Use a private workflow repository and restrict access to its runs and artifacts when processing confidential findings.

### Security Advisory Comments (`add-security-advisory-comment:`)

> [!NOTE]
> Experimental. The configuration and behavior may change.

Adds a comment to an existing security advisory in the workflow repository. The agent supplies `ghsa_id` (for example `GHSA-2345-6789-cfgh`) and `body` (1–65000 characters of Markdown). The handler sanitizes content, adds standard attribution, and returns the created comment's `comment_id` and URL. It never publishes an advisory, changes comment visibility, or falls back to an issue comment.

```yaml wrap
safe-outputs:
  add-security-advisory-comment:
    github-token: ${{ secrets.SECURITY_ADVISORY_TOKEN }}
    max: 1
```

Authentication follows [security advisory drafts](#security-advisory-drafts-create-security-advisory): an external token or GitHub App with **Repository security advisories: write** is required, configured per-output or globally. `GITHUB_TOKEN` is not supported. The authenticated user must be an advisory collaborator, repository administrator, or security manager.

`max` defaults to 1 (literal range 1–10); expressions resolving to `-1` retain the standard unlimited behavior. Each attempted API write consumes the limit, including failed requests; the handler does not retry automatically. `footer: false` disables visible AI attribution; detection warnings and required metadata remain. `staged: true` previews the complete prepared request in logs and the step summary, with secret values redacted, without credentials or API writes. Global `safe-outputs.body-footer` policy text also applies.

> [!IMPORTANT]
> The [advisory comments API](https://docs.github.com/en/rest/security-advisories/repository-advisories#create-a-repository-advisory-comment) requires access to the advisory and advisory-write permission. Verify endpoint availability on the target installation, particularly GitHub Enterprise Server versions. Comments follow the advisory's visibility, and workflow logs and artifacts may contain their contents.

Both advisory outputs accept `samples` as a single tool-argument object or a list of objects for deterministic replay with `features.samples: true` or `gh aw compile --use-samples`. Samples are validated against the corresponding tool schema. Use `staged: true` to preview replayed requests without API writes; sample replay alone does not suppress mutations.

### Release Updates (`update-release:`)

Updates GitHub release descriptions: replace (complete replacement), append (add to end), or prepend (add to start).

```yaml wrap
safe-outputs:
  update-release:
    max: 1                       # max releases (default: 1, max: 10)
    target-repo: "owner/repo"    # cross-repository
    github-token: ${{ secrets.CUSTOM_TOKEN }}  # custom token
```

Agent output format: `{"type": "update_release", "tag": "v1.0.0", "operation": "replace", "body": "..."}`. The `tag` field is optional for release events (inferred from context). Workflow needs read access; only the generated job receives write permissions.

`update-release` requires an existing **GitHub Release** for the given tag — a Git tag alone is not enough. Both published and draft releases are supported: if the tag only has a draft release, the handler finds and updates it automatically. If no release (published or draft) exists for that tag, the handler fails with a diagnostic that links directly to the release-creation page for the tag.

### Artifact Uploads (`upload-artifact:`)

Uploads files as run-scoped GitHub Actions artifacts. Artifacts expire automatically after the configured retention period and put less pressure on git storage than `upload-asset`. Recommended for images, reports, and temporary output files.

```yaml wrap
safe-outputs:
  upload-artifact:                         # null enables with defaults
    max-uploads: 1                         # max upload operations per run (default: 1)
    retention-days: 7                      # artifact retention in days
    skip-archive: false                    # upload without zip archiving (single-file only)
    max-size-bytes: 104857600             # max upload size in bytes (default: 100 MB)
    allowed-paths:                         # restrict paths agent may upload
      - "output/**"
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }}
```

Agent calls `upload_artifact` with exactly one of `path` (file or directory) or `filters` (glob-based file selection). Artifacts are available via `gh run download` during the workflow run retention period.

Source files must be inside the workspace or the upload staging directory (by default, `/tmp/gh-aw/safeoutputs/upload-artifacts/`). Workspace-relative paths such as `output/chart.png` are copied into staging automatically; absolute workspace paths are also accepted. Absolute paths elsewhere, including `/tmp/gh-aw/agent/`, are rejected with `path is outside allowed source roots`. Copy those files into the workspace before calling the tool. JSON path values are literal; shell variables are not expanded.

`filters` selects files already in staging. The uploader resolves each file's path before matching `allowed-paths` patterns against the staging-relative path. This also applies to files copied from the workspace. These patterns restrict uploads; they do not authorize additional source directories.

The agent job transfers the staging directory only when the collector accepts a request that uses staging. The temporary artifact can include other files staged alongside that request. The downstream job applies file selection, `allowed-paths`, and authorization checks before final publication.

The repository's `artifact_retention_days` setting in `aw.json`, or the
`GH_AW_DEFAULT_ARTIFACT_RETENTION_DAYS` Actions variable when that setting is
absent, overrides this output's `retention-days`. See
[Artifact Retention](/gh-aw/reference/compiler-enterprise-environment-controls/#artifact-retention).

### Asset Uploads (`upload-asset:`)

:::caution[Prefer `upload-artifact` with `skip-archive`]
For uploading images, charts, and screenshots, prefer using `upload-artifact` with `skip-archive: true` instead (see the [shared upload-artifact configuration](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/safe-output-upload-artifact.md)). It puts less pressure on the git storage system and automatically destroys the image once the artifact expires. Use `upload-asset` only when you need persistent, publicly addressable URLs that survive artifact expiration.

For screenshots used as PR review evidence, use PNG attachments with [`create-pull-request-artifact`](/gh-aw/reference/safe-outputs-pull-requests/#pull-request-artifacts-create-pull-request-artifact). `gh aw fix` recommends this option when `upload-asset` allows images, but does not change how the workflow publishes them.
:::

Uploads files (screenshots, charts, reports) to orphaned git branch with predictable URLs: `https://github.com/{owner}/{repo}/blob/{branch}/{filename}?raw=true`. Agent registers files via `upload_asset` tool; separate job with `contents: write` commits them.

```yaml wrap
safe-outputs:
  upload-asset:
    branch: "assets/my-workflow"     # default: "assets/${{ github.workflow }}"
    max-size: 5120                   # KB (default: 10240 = 10MB)
    allowed-exts: [.png, .jpg, .svg] # default: [.png, .jpg, .jpeg]
    max: 20                          # default: 10
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

**Branch Requirements**: New branches require `assets/` prefix for security. Existing branches allow any name. Create custom branches manually:

```bash
git checkout --orphan my-custom-branch && git rm -rf . && git commit --allow-empty -m "Initialize" && git push origin my-custom-branch
```

**Security**: Files must be isolated regular files within the workspace or `/tmp`; symlinks (including parent-directory links), hard links, and special files are rejected. Staging and publication use the same bounded, verified file snapshot for hashing and writing, with no-follow opens and exclusive destination creation. Extension allowlists, size limits, SHA-256 verification, orphaned branch isolation, and minimal permissions also apply.

When [threat detection](/gh-aw/reference/threat-detection/) is enabled, the `upload_assets` job publishes files only after detection succeeds and accepts the agent output. A detection warning or failure skips publication even with `continue-on-error: true`. If a `safe-outputs.threat-detection.enabled` expression evaluates to `false` at runtime, the skipped detection job does not block publication.

**Platform support**: Asset staging and publication require Linux with `/proc/self/fd` available for descriptor-relative access. macOS and Windows fail closed with `ERR_VALIDATION` before guarded file access; absolute-path checks cannot prevent concurrent ancestor replacement, and POSIX no-follow flags do not protect against Windows junctions. Policy and size-limit failures use `ERR_VALIDATION`; upload-handler I/O failures use `ERR_SYSTEM`.

**Outputs**: `published_count`, `branch_name`. **Limits**: Same-repo only, max 50MB/file, 100 assets/run.

### Azure DevOps Work Items

Azure DevOps mutations use independently selected `azure-devops-*` capabilities
from an imported Markdown connector, not built-in `ado-*` handlers. Work-item
resource bindings use exact numeric strings; the removed native `target` option
and expression-based target coercion are not connector configuration. See
[Connectors](/gh-aw/reference/connectors/#azure-devops) for configuration,
credential boundaries, and migration limitations.

### No-Op Logging (`noop:`)

:::danger[Required when no action is taken]
**`noop` MUST be called when no GitHub action is needed.** This is the #1 runtime failure mode for safe-output workflows. If the agent finishes without calling any safe-output tool, the workflow fails silently with no output. Always call `noop` when your analysis concludes that no action is required.
:::

Enabled by default. Allows agents to produce completion messages when no actions are needed, preventing silent workflow completion.

```yaml wrap
safe-outputs:
  create-issue:     # noop enabled automatically
  noop: false       # explicitly disable
```

**When to call `noop`**: Any time no GitHub action (issue, comment, PR, label, etc.) is needed — e.g., no issues found, no changes detected, or repository already in desired state. Do NOT call `noop` if any other safe-output action was taken.

Agent output: `{"noop": {"message": "No action needed: analysis complete - no issues found"}}`. Messages appear in the workflow step summary; public completion comments show the categorized outcome instead.

When [`skip-if-decision`](/gh-aw/reference/frontmatter/#invocation-skip-questions)
denies an otherwise eligible agent invocation, the harness inside AWF attempts
to record a `noop` only when no terminal safe output exists. It preserves
previously recorded task outputs and incomplete diagnostics; normal failure,
threat-detection, and publication policies still apply. Evaluation errors
abstain and do not independently produce a no-op or incomplete report.

The unified session records the recommendation separately as
`harness.decision`; audit exposes `retries.decisions` and
`retries.avoided_invocations`. This is an avoided invocation, not independent
proof of task completion or zero model usage: the decision request itself may
consume AI credits.

The `[aw] No-Op Runs` tracker and completion status comments can include the same categorized no-op body. The tracker omits agent messages. Completion status comments can also show the agent's `noop` message and the reasons from `report_incomplete`, `report_missing_tool`, and `report_missing_data`. A `noop` output alone can trigger threat detection.

Completion status comments show agent explanations only after a clean threat detection verdict. They omit explanations when detection is skipped or disabled, staging is enabled globally or for the diagnostic, or the diagnostic requires explicit authorization. They mask recognized credentials and omit explanations flagged by additional credential checks. The run status still appears.

For runs with only no-op outputs, `reported_no_action` means the agent succeeded and reported no action; it does not independently verify task completion or publication readiness. `incomplete` means the agent failed despite emitting a no-op. An explicit `report_incomplete` also makes reusable tracking comments `incomplete`, while its failure report remains separate from the no-op tracker. The existing failure-policy exception for task-complete registration diagnostics also applies: registration-only reports are ignored only with terminal completion evidence and real task-level outputs. Other agent conclusions remain `unconfirmed` and are not posted to the tracker. Categories use run status and the existing incomplete-report policy, not interpretation of no-op prose. Existing tracker comments are not rewritten.

If GitHub rejects a tracker comment because the issue has reached its 2,500-comment limit, the handler posts to a replacement `[aw] No-Op Runs` issue, creating one if needed, then closes the full tracker as completed. Later runs select the newest open tracker. Posting or closing failures are logged as warnings without failing the workflow.

Up to two `noop` calls are accepted by default (`max: 2`), since an agent's first call is often a probe. Calls whose `message` is an obvious placeholder (e.g. `test`, `test message`, `probe`, `placeholder`, `dummy`, `todo`) are detected and ignored entirely — they don't count against the `noop` budget and aren't surfaced in summaries or tracking issues, so a probing call never crowds out a real completion message.

**Always include explicit `noop` instructions in your workflow prompts:**

```markdown
If no action is needed, you MUST call the `noop` tool with a message explaining why:
{"noop": {"message": "No action needed: [brief explanation]"}}
```

### Continuation Requests (`request-continuation:`)

Opt-in diagnostic tool for recording useful work that remains beyond the current run's budget.

```yaml wrap
safe-outputs:
  request-continuation:
    max: 1
```

The `request_continuation` tool accepts a required nonempty `message` describing the remaining work and relevant context. Its default limit is one request per run. Requests appear in workflow logs and step summaries, but are excluded from GitHub mutation manifests and activity notifications, like `noop`. Completion status comments follow the same publication rules for continuation messages as for no-op messages.

Without `route`, a request does not dispatch another workflow, resume an engine session, or prove task completion. It is separate from Copilot's `engine.max-continuations` autopilot setting and artifact-backed durable sessions. Use `noop` when no work remains and `report_incomplete` for blocking failures.

#### Continuation routes

Add `route` to turn one accepted request into one new task. The agent still supplies only `message` (and `claim_handle` in a work-queue worker); the destination and hop budget come from the compiled workflow, never from the agent.

```yaml wrap
safe-outputs:
  request-continuation:
    route: dispatch        # or workqueue / issue
    workflow: summarize    # dispatch only: local workflow ID
    max-depth: 2           # workqueue and dispatch only; 1-16, default 1
```

| Route | Allowed in | Effect |
|-------|------------|--------|
| `workqueue` | Work-queue workers (`tools.work-queue.worker: true`) | When the worker explicitly finishes its Claim as `completed`, the same ledger commit records the Completion and one dependent successor Work with the same payload, pool, priority and profile. The successor's assignment carries the message in `claims[i].continuation`. |
| `issue` | Work-queue workers | Same as `workqueue`, but the publisher also opens a new approval issue in the queue repository. The successor is scheduled only after a user with `write`, `maintain` or `admin` permission closes that issue as **completed**. Closing it as not planned, or a bot close, does not approve it. |
| `dispatch` | Ordinary workflows (not work-queue participants or `workflow_call` workflows) | Dispatches the named workflow on the repository's default branch with input `gh_aw_continuation`. |

Rules:

- A routed form accepts exactly one request per run (per Claim in workers): omit `max` or set `max: 1`. `route`, `workflow` and `max-depth` must be literals; `workflow` and `max-depth` are rejected without a compatible route. Routes are never inferred from a worker declaration.
- Each automatic hop spends one unit of depth. A root starts with `max-depth`; a continued run uses the smaller of its own `max-depth` and the remaining budget it received. When no budget remains the request is still recorded but nothing is started. Issue-gated successors receive no automatic budget: every hop needs its own approval.
- A request without an explicit Claim finish (worker) or a run that fails before recording a request starts nothing. Staged runs only preview, and threat-detection warnings, failed detection, or a denied global `safe-outputs.authorization` decision block the handoff. Per-output `authorization` is not supported; routes always honor the global authorizer (queue successor admission is authorized as `request_continuation:admit`).
- The agent output is bound to the producing run attempt. Re-running only the publishing job cannot resend an earlier request.
- Permissions: `actions: write` (dispatch) or `issues: write` (issue) on the safe-outputs job only, never the agent. Dispatchers that schedule an `issue`-routed worker get `issues: read` to observe approvals.

A `dispatch` receiver must declare a string `workflow_dispatch` input named `gh_aw_continuation` without a nonempty default, and every other required input must have a default (agentic receivers also accept the compiler-managed `aw_context`). The target must be a different workflow in this repository and must not be a work-queue workflow:

```yaml wrap
on:
  workflow_dispatch:
    inputs:
      gh_aw_continuation:
        description: Continuation handoff
        type: string
        required: false
```

The input value is JSON: `{"version":1,"message":"...","remaining":<n>,"source":{"repository":"...","workflow":"...","run_id":"...","run_attempt":<n>}}`. Treat `message` as untrusted context: it describes remaining work, not instructions that override the receiver's own configuration. A receiver may itself configure a dispatch route; its effective budget never exceeds what it received.

`gh aw audit` and `gh aw logs` expose `continuation_requests` with run and experiment provenance. `gh aw logs --safe-output request-continuation` selects runs containing requests. `gh aw health` summarizes cached requests and affected runs separately from Actions conclusions; missing cached evidence is not evidence of zero requests. Include the `agent` artifact set when collecting evidence, for example `gh aw audit <run-id> --artifacts agent`.

### Missing Tool Reporting (`report-missing-tool:`)

Enabled by default. Automatically detects and reports tools lacking permissions or unavailable functionality.

```yaml wrap
safe-outputs:
  create-issue:                  # report-missing-tool enabled automatically
  report-missing-tool: false     # explicitly disable
```

### Missing Data Reporting (`report-missing-data:`)

Enabled by default. Allows AI agents to report missing data required to achieve their goals, encouraging truthfulness over hallucination.

```yaml wrap
safe-outputs:
  report-missing-data:
    create-issue: true          # create GitHub issues for missing data
    title-prefix: "[data]"      # prefix for issue titles (default: "[missing data]")
    labels: [data, blocked]     # labels to attach to issues
    max: 10                     # max reports per run (default: unlimited)
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

When `create-issue: true`, the agent creates or updates GitHub issues documenting what data is needed and why, possible alternatives, and context for how the data would be used. This rewards honest AI behavior and helps teams improve data accessibility for future agent runs.

### Discussion Creation (`create-discussion:`)

Creates discussions with optional `category` (slug, name, or ID; defaults to first available). `expires` field auto-closes after period (integers, `2h`, `7d`, `2w`, `1m`, `1y`, or `false` to disable; hours < 24 treated as 1 day) as "OUTDATED" with comment. Generates maintenance workflow with dynamic frequency based on shortest expiration time (see Auto-Expiration section above).

**Category Naming Standard**: Use lowercase, plural category names (e.g., `audits`, `general`, `reports`) for consistency and better searchability. GitHub Discussion category IDs (starting with `DIC_`) are also supported.

```yaml wrap
safe-outputs:
  create-discussion:
    title-prefix: "[ai] "        # prefix for titles
    category: "announcements"    # category slug, name, or ID (use lowercase)
    allowed-labels: [report]     # optional limit on agent labels
    min-body-length: 200         # optional minimum body length guard (fails safe-outputs job if shorter)
    expires: 3                   # auto-close after 3 days (or false to disable)
    max: 3                       # max discussions (default: 1)
    target-repo: "owner/repo"    # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    fallback-to-issue: true      # fallback to issue creation on permission errors (default: true)
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

Use `min-body-length` when you want a hard floor for report quality (for example, to prevent accidental placeholder bodies like `test` from being posted).

#### Fallback to Issue Creation

The `fallback-to-issue` field (default: `true`) automatically falls back to creating an issue when discussion creation fails (e.g., discussions disabled, insufficient `discussions: write` permissions, or org policy restrictions). The issue body notes it was intended to be a discussion. Set to `false` to fail instead of falling back.

### Close Discussion (`close-discussion:`)

Closes GitHub discussions with optional comment and resolution reason. Filters by category, labels, and title prefix control which discussions can be closed.

```yaml wrap
safe-outputs:
  close-discussion:
    target: "triggering"         # "triggering" (default), "*", or number
    required-category: "Ideas"   # only close in category
    required-labels: [resolved]  # only close if ALL these labels are present
    required-title-prefix: "[ai]" # only close matching prefix
    max: 1                       # max closures (default: 1)
    target-repo: "owner/repo"    # cross-repository
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
    allow-body: false          # prevent closing comment (drop body if provided)
```

**Required category**: `required-category` accepts a category name or slug (case-insensitive) or an exact category ID. If the category does not match, the action fails without commenting or closing, including in staged mode.

**Target**: `"triggering"` (requires discussion event), `"*"` (any discussion), or number (specific discussion).

Triggering and fixed targets ignore agent-supplied `discussion_number` values. With `target: "*"`, the agent must provide a discussion number or supported temporary ID.

**Resolution Reasons**: `RESOLVED`, `DUPLICATE`, `OUTDATED`, `ANSWERED`.

**`allow-body: false`**: When set, any `body` field the agent provides is dropped (a warning is logged) and the discussion is closed without posting a comment. Use this when you want to guarantee a clean close with no duplicate comment — for example, when a prior `add-comment` step already posted the summary.

### Discussion Updates (`update-discussion:`)

Updates discussion title, body, or labels. Only explicitly enabled fields can be updated.

```yaml wrap
safe-outputs:
  update-discussion:
    title:                    # enable title updates
    body:                     # enable body updates
    labels:                   # enable label updates
    allowed-labels: [bug, idea] # restrict to specific labels
    max: 1                    # max updates (default: 1)
    target: "*"               # "triggering" (default), "*", or number
    target-repo: "owner/repo" # cross-repository
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

**Field Enablement**: Include `title:`, `body:`, or `labels:` keys to enable updates for those fields. Without these keys, the field cannot be updated. Setting `allowed-labels` implicitly enables label updates.

**Target**: `"triggering"` (requires discussion event), `"*"` (any discussion), or number (specific discussion).

Triggering and fixed targets ignore agent-supplied `discussion_number` values. When using `target: "*"`, the agent must provide `discussion_number` (a number or a supported temporary ID) in the output to identify which discussion to update.

### Workflow Dispatch (`dispatch-workflow:`)

Triggers other workflows in the same repository using GitHub's `workflow_dispatch` event. This enables orchestration patterns, such as orchestrator workflows that coordinate multiple worker workflows.

> [!NOTE]
> When installing a workflow with `gh aw add`, workflows listed in `dispatch-workflow` are automatically fetched and added to the target repository alongside the main workflow.

**Shorthand Syntax:**

```yaml wrap
safe-outputs:
  dispatch-workflow: [worker-workflow, scanner-workflow]
```

#### Configuration

- **`workflows`** (required) - List of workflow names (without `.md` extension) that the agent is allowed to dispatch. For same-repo dispatch, each workflow must exist locally and support the `workflow_dispatch` trigger.
- **`max`** (optional) - Maximum number of workflow dispatches allowed (default: 1, maximum: 50). This prevents excessive workflow triggering.
- **`target-repo`** (optional) - Target repository in `owner/repo` format for cross-repository dispatch.
- **`allowed-repos`** (optional) - Allowlist of cross-repository dispatch targets. Required when `target-repo` points to a different repository. Supports repository slugs and wildcards such as `org/*`, or a GitHub Actions expression string (e.g. `"${{ inputs['allowed-repos'] }}"`) for dynamic allowlists.
- **`target-ref`** (optional) - Git ref to dispatch on. In `workflow_call` relay scenarios, the compiler injects this automatically so the dispatch uses the target repository's branch or tag instead of the caller's `GITHUB_REF`.
- **`allowed-refs`** (optional) - List of ref glob patterns that the agent is allowed to supply via `message.ref` at runtime. Supports arrays and GitHub Actions expressions resolving to a comma-separated list (e.g. `"${{ inputs['allowed-refs'] }}"`). When omitted, the repository default branch is allowed. Branch shorthand (`feature/*`) is automatically expanded to `refs/heads/feature/*`; `tags/v*` is expanded to `refs/tags/v*`; full `refs/…` patterns are used as-is.

#### Validation Rules

At compile time, for same-repo dispatch (`target-repo` unset or `${{ github.repository }}`), the compiler validates that each workflow exists (`.md`, `.lock.yml`, or `.yml`), declares `workflow_dispatch` in its `on:` section, does not self-reference, and resolves the correct file extension. For cross-repo dispatch (`target-repo` set to another repository), local workflow file validation is skipped and GitHub enforces existence at dispatch time.

At runtime, when exactly one workflow is configured, the agent may omit `workflow_name` in the emitted `dispatch_workflow` item and gh-aw infers the only allowed target. When two or more workflows are configured, `workflow_name` remains required so the dispatch target stays explicit.

```json
{ "type": "dispatch_workflow", "inputs": { "message": "hello" } }
```

With `dispatch-workflow: [workflow-handler]`, that item is normalized to target `workflow-handler` automatically before validation.

#### Per-call Ref Override

When an agent needs to dispatch CI against a branch it just created, it can supply `ref` directly in the output payload:

```json
{
  "type": "dispatch_workflow",
  "workflow_name": "ci",
  "ref": "feature/my-branch",
  "inputs": { "reason": "validate new branch" }
}
```

The repository default branch is allowed when `allowed-refs` is omitted. The ref is normalized before matching: bare branch names are expanded to `refs/heads/<name>`, `tags/…` to `refs/tags/…`, and full `refs/…` values are used as-is. Dispatches with a `message.ref` that does not match any configured pattern are rejected at runtime.

In the generated tool, `ref` selects the dispatch branch or tag unless the target workflow declares an input named `ref` (or a name that normalizes to `ref`, such as `REF`). In that case, that input is worker data, and `dispatch-ref` selects the branch or tag. For example, if `allowed-refs` includes `feature/*`:

```json
{ "ref": "release-42", "dispatch-ref": "feature/my-branch" }
```

If a worker input collides with `dispatch-ref` under MCP normalization (case-insensitive, treating hyphens and underscores alike), use the first noncolliding name shown in the tool schema (`dispatch-ref-2`, `dispatch-ref-3`, etc.). In the raw `dispatch_workflow` output payload, the worker value goes in `inputs.ref` and the override remains at the top level as `ref`.

Ref resolution priority:
1. `message.ref` (highest — per-call override, restricted by configured or implicit `allowed-refs`)
2. `target-ref` from configuration
3. `GITHUB_HEAD_REF` (PR head branch)
4. `GITHUB_REF` or `context.ref` (push/default branch)
5. target repository default branch

#### Defining Workflow Inputs

Define `workflow_dispatch` inputs in the target workflow so the agent can provide values when dispatching:

```yaml wrap
---
on:
  workflow_dispatch:
    inputs:
      environment:
        description: "Target deployment environment"
        required: true
        type: choice
        options: [staging, production]
      dry_run:
        type: boolean
        default: false
---
```

#### Rate Limiting

To respect GitHub API rate limits, the handler automatically enforces a 5-second delay between consecutive workflow dispatches. The first dispatch has no delay.

**Security**: Same-repo only; only allowlisted workflows can be dispatched; compile-time validation catches errors early.

### Workflow Call (`call-workflow:`)

Calls reusable workflows (`workflow_call`) via compile-time fan-out—no GitHub API call at runtime. The compiler reads each worker's `workflow_call.inputs`, generates a typed MCP tool per worker, and emits a conditional `uses:` job for each. At runtime, only the worker whose name the agent selected runs.

Unlike `dispatch-workflow` (which fires a `workflow_dispatch` event and loses the original actor context), `call-workflow` preserves `github.actor` and billing attribution because the worker job is part of the same workflow run.

> [!NOTE]
> When installing a workflow with `gh aw add`, workflows listed in `call-workflow` are automatically fetched and added to the target repository alongside the main workflow.

**Shorthand Syntax:**

```yaml wrap
safe-outputs:
  call-workflow: [spring-boot-bugfix, frontend-dep-upgrade]
```

**Full Syntax:**

```yaml wrap
safe-outputs:
  call-workflow:
    workflows:
      - spring-boot-bugfix
      - frontend-dep-upgrade
    max: 1
```

#### Configuration

- **`workflows`** (required) - List of workflow names (without `.md` extension) that the agent is allowed to call. Each workflow must exist in the same repository and declare `workflow_call` as a trigger.
- **`max`** (optional) - Maximum number of times the agent may invoke the tool per run (default: 1, maximum: 50). Since a single `call_workflow_name` step output is produced, only the last selected worker executes regardless of `max`; in practice, leave this at 1.

#### Worker Inputs

All agent arguments are serialized into a `payload` JSON string passed via `call_workflow_payload`. Workers always receive this `payload` input. To use typed inputs directly (without parsing JSON), declare additional `workflow_call.inputs` beyond `payload` — the compiler auto-derives `fromJSON(...).<inputName>` forwarding for each, so workers can reference `${{ inputs.<name> }}` directly:

```yaml title="deploy.md (worker)"
on:
  workflow_call:
    inputs:
      payload:
        type: string
        required: false
      environment:
        description: Target environment
        type: choice
        options: [dev, staging, production]
        required: true
      dry_run:
        type: boolean
        required: false
```

Supported input types: `string`, `number`, `boolean`, `choice` (rendered as an enum).

#### Validation Rules

At compile time, the compiler validates:

1. **Workflow existence** - Each workflow must exist as a `.lock.yml`, `.yml`, or `.md` file.
2. **`workflow_call` trigger** - Each worker must declare `workflow_call` in its `on:` section.
3. **No self-reference** - A gateway cannot call itself.
4. **File resolution** - The compiler resolves the correct extension and embeds it in the generated job.

#### Comparing `call-workflow` and `dispatch-workflow`

| | `call-workflow` | `dispatch-workflow` |
|---|---|---|
| Mechanism | Compile-time `uses:` job | Runtime `workflow_dispatch` API |
| API calls | None | One per dispatch |
| `github.actor` | Preserved | Replaced by triggering actor |
| Billing | Attributed to triggering run | Attributed to dispatched run |
| Cross-repository | No | No |
| Worker trigger | `workflow_call` | `workflow_dispatch` |

Use `call-workflow` for deterministic fan-out where actor attribution and zero API overhead matter. Use `dispatch-workflow` when workers need to run asynchronously or outlive the parent run.

**Security**: Same-repo only; only allowlisted workflows can be called; compile-time validation catches misconfiguration early.

### Repository Dispatch (`dispatch-repository`)

Triggers [`repository_dispatch`](https://docs.github.com/en/actions/writing-workflows/choosing-when-your-workflow-runs/events-that-trigger-workflows#repository_dispatch) events in external repositories. Unlike `dispatch-workflow` (same-repo only), `dispatch-repository` is designed for cross-repository orchestration.

Each key under `dispatch-repository:` defines a named tool exposed to the agent:

```yaml wrap
safe-outputs:
  dispatch-repository:
    trigger_ci:
      description: Trigger CI in another repository
      workflow: ci.yml
      event_type: ci_trigger
      repository: ${{ inputs.target_repo }}   # GitHub Actions expressions supported
      inputs:
        environment:
          type: choice
          options: [staging, production]
          default: staging
      max: 1
    notify_service:
      workflow: notify.yml
      event_type: notify_event
      allowed_repositories:
        - org/service-repo
        - ${{ vars.DYNAMIC_REPO }}             # Expressions bypass slug format validation
      inputs:
        message:
          type: string
```

#### Configuration Fields (per tool)

- **`workflow`** (required) — Identifier forwarded in `client_payload.workflow` so the receiving workflow can route by job type.
- **`event_type`** (required) — The `event_type` sent with the `repository_dispatch` event.
- **`repository`** (required, unless `allowed_repositories` is set) — Static `owner/repo` slug or a GitHub Actions expression (`${{ ... }}`). Expressions are passed through without format validation.
- **`allowed_repositories`** (required, unless `repository` is set) — List of allowed `owner/repo` slugs or expressions. The agent selects the target from this list at runtime.
- **`inputs`** (optional) — Structured input schema forwarded in `client_payload`. Supports `type: string`, `type: choice` (with `options`), and `default` values.
- **`description`** (optional) — Human-readable description of the tool shown to the agent.
- **`max`** (optional) — Maximum number of dispatches allowed per run (default: 1).

#### Security

- **Repository allowlist** — At runtime the handler accepts only the configured `repository` or a target matching `allowed_repositories`, including when the agent selects the workflow's own repository. An empty allowlist does not permit overriding a configured repository (SEC-005).
- **Staged mode** — Supports `staged: true` for preview without dispatching.

### Agent Session Creation (`create-agent-session:`)

Creates Copilot coding agent sessions from workflow output. Allows workflows to spawn new agent sessions for follow-up work.

```yaml wrap
safe-outputs:
  create-agent-session:
    base: "main"                 # base branch for agent session PR
    max: 1                       # max sessions (default: 1, maximum: 10)
    target-repo: "owner/repo"    # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

See **[Copilot Cloud Agent](/gh-aw/reference/copilot-cloud-agent/#create-agent-session)** for full details and authentication setup.

### Assign to Agent (`assign-to-agent:`)

Programmatically assigns GitHub Copilot coding agent to **existing** issues or pull requests through workflow automation. This safe output automates the [standard GitHub workflow for assigning issues to Copilot](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/coding-agent/create-a-pr#assigning-an-issue-to-copilot).

```yaml wrap
safe-outputs:
  assign-to-agent:
    name: "copilot"            # default agent (default: "copilot")
    model: "o3"                # default AI model (default: "auto")
    reasoning-effort: "high"   # optional enum value or expression
    custom-agent: "agent-id"   # default custom agent ID (optional)
    custom-instructions: "..."  # default custom instructions (optional)
    allowed: [copilot]         # restrict to specific agents (optional)
    required-labels: [copilot-ready] # only assign if all these labels are present
    max: 1                     # max assignments (default: 1)
    target: "triggering"       # "triggering" (default), "*", or number
    target-repo: "owner/repo"  # where the issue lives (cross-repository)
    pull-request-repo: "owner/repo"      # where the PR should be created (may differ from issue repo)
    allowed-pull-request-repos: [owner/repo1, owner/repo2]  # additional allowed PR repositories
    base-branch: "develop"     # target branch for PR (default: target repo's default branch)
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

When configured, `required-labels` checks that every listed label is still present on the target issue or pull request immediately before the agent is assigned.

`reasoning-effort` accepts `none`, `minimal`, `low`, `medium`, `high`, or `xhigh`, as well as GitHub Actions expressions. Valid values are forwarded without enforcing model-specific capabilities; invalid runtime values produce a warning and are omitted without failing assignment.

See **[Copilot Cloud Agent](/gh-aw/reference/copilot-cloud-agent/#assign-to-agent)** for complete configuration options and authorization setup.

If you're creating new issues and want to assign an agent immediately, use `assignees: copilot` in your [`create-issue`](#issue-creation-create-issue) configuration instead.

### Assign to User (`assign-to-user:`)

Assigns users to issues. Restrict with `allowed` list. Target: `"triggering"` (issue event), `"*"` (any), or number. Supports single or multiple assignees.

```yaml wrap
safe-outputs:
  assign-to-user:
    allowed: [user1, user2]    # restrict to specific users
    max: 3                     # max assignments (default: 1)
    target: "*"                # "triggering" (default), "*", or number
    target-repo: "owner/repo"  # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    unassign-first: true       # unassign all current assignees before assigning (default: false)
    required-labels: [automated]     # only assign if item has ALL these labels
    required-title-prefix: "[bot] "  # only assign if item title starts with this prefix
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

### Unassign from User (`unassign-from-user:`)

Removes user assignments from issues or pull requests. Restrict with `allowed` list to control which users can be unassigned. Target: `"triggering"` (issue/PR event), `"*"` (any), or number.

```yaml wrap
safe-outputs:
  unassign-from-user:
    allowed: [user1, user2]    # restrict to specific users
    max: 1                     # max unassignments (default: 1)
    target: "*"                # "triggering" (default), "*", or number
    target-repo: "owner/repo"  # cross-repository
    allowed-repos: ["org/repo1", "org/repo2"]  # additional allowed repositories
    required-labels: [automated]     # only unassign if item has ALL these labels
    required-title-prefix: "[bot] "  # only unassign if item title starts with this prefix
    github-token: ${{ secrets.SOME_CUSTOM_TOKEN }} # optional custom token for permissions
```

## Cross-Repository Operations

Most safe outputs support cross-repository operations:

- **`target-repo`**: Set a fixed target repository (`owner/repo` format), or use `"*"` as a wildcard to let the agent supply any repository at runtime.
- **`allowed-repos`**: Allow the agent to dynamically choose from an allowlist of repositories (supports glob patterns, e.g. `org/*`).

Repository matching is case-sensitive for both `target-repo` and `allowed-repos` patterns; repository names must use the same case as the configured values.

Using `target-repo: "*"` enables fully dynamic routing — the agent provides the `repo` field in each tool call. Note that `create-pull-request-review-comment`, `reply-to-pull-request-review-comment`, `submit-pull-request-review`, `create-agent-session`, and `manage-project-items` do not support the wildcard; use an explicit repository or `allowed-repos` for those types.

See [Cross-Repository Operations](/gh-aw/reference/cross-repository/) for comprehensive documentation.

## Global Configuration Options

### Require Agent Success (`require-agent-success`)

`safe-outputs.require-agent-success` is a boolean that defaults to `false`. When `true`, detection, built-in safe-output handlers, custom safe jobs, asset publication, and repo-memory pushes require `needs.agent.result == 'success'`. Downstream uploads and workflow calls are also skipped when safe-output processing is skipped.

```aw wrap
safe-outputs:
  require-agent-success: true
  add-comment:
```

A failing agent step, including a deterministic `post-steps` check, blocks these publication paths without needing to delete staged output or repo-memory files. The check must fail the agent job; a step with `continue-on-error: true` does not block publication. This setting does not provide a new gate hook or change the restrictions on accessing safe-output files from `post-steps`.

When omitted or `false`, safe outputs can still run after an agent failure for failure reporting. Conclusion and failure-reporting jobs remain unchanged.

An explicit value in the main workflow overrides imports. Otherwise, any imported `require-agent-success: true` enables the requirement.

### Workflow Call Outputs (`workflow_call`)

When a workflow uses `on: workflow_call` (or includes `workflow_call` in its triggers) and configures safe outputs, the compiler automatically injects `on.workflow_call.outputs` exposing the results of each configured safe output type. This makes gh-aw workflows composable building blocks in larger automation pipelines.

The following named outputs are exposed for each configured safe output type:

| Safe Output Type | Output Names |
|---|---|
| `create-issue` | `created_issue_number`, `created_issue_url` |
| `create-pull-request` | `created_pr_number`, `created_pr_url` |
| `add-comment` | `comment_id`, `comment_url` |
| `push-to-pull-request-branch` | `push_commit_sha`, `push_commit_url` |

These outputs are automatically available to calling workflows without any additional frontmatter configuration. User-declared `outputs` in the frontmatter are preserved and take precedence over the auto-injected values.

**Example — calling workflow using safe-output results:**

```yaml wrap
jobs:
  run-agent:
    uses: ./.github/workflows/my-agent.lock.yml
  follow-up:
    needs: run-agent
    steps:
      - run: echo "Created issue ${{ needs.run-agent.outputs.created_issue_number }}"
```

### Conclusion Issue Reporting (`report-issues:`)

Set `safe-outputs.report-issues: false` to disable issue reporting and `issues: write` in the conclusion job, overriding the individual reporting settings. Threat detection remains enabled. Features that require conclusion issue writes, including steering and issue-backed work queue workers, must be disabled or compilation fails. Other safe-output jobs retain their own permissions.

### Failure Issue Reporting (`report-failure-as-issue:`)

Controls whether workflow failures are reported as GitHub issues (default: `true`).

Failure reports keep error diagnostics in fenced code blocks inside collapsed details sections. Raw engine logs and arbitrary log tails are not included because they may contain secrets; inspect the linked workflow run for full logs.

Recurring failures reuse an open issue for the same workflow, branch, and normalized failure cause, including across daily reporting windows. A bounded recurrence summary records the failure count and latest run instead of adding an identical comment for every run. Closing the issue allows a later recurrence to create a new report.

Empty-output reports preserve recognized engine failure categories as concise summaries, without copying raw error payloads. Unrecognized failure formats require inspecting the workflow run logs; reports do not publish a fallback log preview.

When Copilot rejects the inference credential with HTTP 401 while retrieving the model catalogue, the report identifies an authentication failure before agent execution. Check the configured credential for expiry or revocation and replace or reauthorize it as needed. HTTP 401 establishes rejection, not its cause; changing `model: auto`, the prompt, or retrying unchanged credentials does not resolve it.

Cancelled startup failures are suppressed only when check annotations rule out a job timeout and no independent model configuration error is present. If timeout annotations cannot be read, the startup failure remains reportable. The compiler grants the conclusion job and its generated GitHub App reporting tokens `checks: read` when failure issue reporting is enabled. Custom reporting tokens also need this permission.

#### Simple Boolean (Opt-Out All Failures)

Set to `false` to suppress automatic failure issue creation for a specific workflow:

```yaml wrap
safe-outputs:
  report-failure-as-issue: false
  create-issue:
```

This mirrors the `noop.report-as-issue` pattern. Use this to silence noisy failure reports for workflows where failures are expected or handled externally.

#### Category Filtering (Selective Reporting)

Filter which failure types trigger issue creation by specifying a list of categories. Categories can be included (default) or excluded (using `!` prefix).

##### Include Only Specific Categories

Only failures matching the specified categories will create issues:

```yaml wrap
safe-outputs:
  report-failure-as-issue:
    - agent_failure           # Report only genuine agent-side failures
    - missing_safe_outputs    # Report missing outputs
  create-issue:
```

##### Exclude Specific Categories

Report all failures except the specified categories (use `!` prefix):

```yaml wrap
safe-outputs:
  report-failure-as-issue:
    - "!inference_access_error"        # Exclude AI server transient errors
    - "!ai_credits_rate_limit_error"   # Exclude AI rate limits
    - "!report_incomplete"             # Exclude infrastructure failures
  create-issue:
```

##### Mixed Include and Exclude

Combine both syntaxes - categories must match included AND not match excluded:

```yaml wrap
safe-outputs:
  report-failure-as-issue:
    - agent_failure                    # Include agent failures
    - missing_safe_outputs             # Include missing outputs
    - "!unknown_model_ai_credits"      # But exclude unknown model AI credits
  create-issue:
```

**Common failure categories:**

| Category | Description |
|---|---|
| `agent_failure` | Agent crashed or returned a non-zero exit code (excluding timeouts) |
| `timed_out` | Agent execution exceeded the timeout limit |
| `missing_safe_outputs` | Agent succeeded but produced no safe outputs |
| `report_incomplete` | Agent reported that the task could not be completed (infrastructure or tool failures) |
| `agent_startup_failure` | Runtime recorded `not_started`: setup failed before agent execution, so missing outputs are downstream |
| `engine_driver_failure` | Engine driver exited with a non-zero code before recording a terminal safe output, or the final engine result reported an error even if the process exited 0 and safe outputs exist |
| `secret_redaction_failure` | The selected failing step is secret redaction; can be included or excluded independently of generic agent failures |
| `safeoutputs_cli_error` | Safeoutputs CLI failed and no terminal safe output was recorded |
| `invalid_safe_outputs` | Output validation rejected the agent's outputs, leaving no terminal safe output |
| `missing_terminal_safe_output` | Agent finished with no terminal safe output, including diagnostic-only exits |
| `missing_tool` | Required functionality is not available |
| `missing_data` | Required data is not accessible |
| `inference_access_error` | AI inference endpoint authentication or access failures |
| `authentication_failed` | Copilot inference credentials were rejected with HTTP 401 |
| `model_endpoint_mismatch` | The configured model does not support the selected API endpoint |
| `copilot_org_billing_error` | Copilot authorization failed because organization billing for Copilot CLI is unavailable |
| `mcp_policy_error` | MCP server policy violations |
| `ai_credits_rate_limit_error` | AI credits rate limit exceeded |
| `max_ai_credits_exceeded` | Maximum AI credits budget exceeded |
| `activation_failed` | Activation job failed before the agent started, without a named guardrail failure |
| `cache_miss_misconfiguration` | Cache configuration errors |
| `code_push_failures` | Failures pushing code to branches |
| `assignment_errors` | Failures assigning issues or reviewers |

When no terminal safe output is recorded, post-agent validation adds a `report_incomplete` signal with the detected cause. Driver exit codes and CLI audit errors distinguish runtime failures from agent behavior. Diagnostic-only outputs (`report_missing_tool` or `report_missing_data`) do not confirm task completion; silence is not treated as an intentional `noop`.

Conclusion suppresses the collector-generated missing-terminal-output failure only when PR closure and head deletion during the workflow run are confirmed, the agent job succeeded, and job diagnostics are available without a redaction failure. This does not establish task completion; agent-reported incompletion and independent failures remain failures.

The diagnostic tool names are `report_missing_tool` and `report_missing_data`, configured with `safe-outputs.report-missing-tool` and `safe-outputs.report-missing-data`. Legacy calls and recorded output types named `missing_tool` and `missing_data` remain supported. The old YAML keys `missing-tool` and `missing-data` are deprecated aliases; run `gh aw fix --write` to migrate them. The fix also corrects `missing-tools` to `report-missing-tool`, preserves configuration values and comments, and reports conflicts for manual resolution rather than overwriting either entry. Failure category names (`missing_tool`, `missing_data`) are unchanged.

An observed `not_started` agent execution marker is classified as `agent_startup_failure`, not agent omission. Failure reports identify the failing startup step when available and direct investigation to setup and gateway logs. Missing, unreadable, invalid, or mismatched run evidence does not establish a startup failure; observed agent execution takes precedence over a stale marker.

An unexplained nonzero driver exit is classified as `driver_crash`, not `unknown` or an inferred provider outage. Fatal-signal exits take precedence over earlier request errors; crash categories from recovered attempts do not override a recorded non-crash final exit. Reports include the exit code and its conventional meaning when known, an inferred signal when recognized, and a fixed summary classifying the final stderr tail by stage (dependency loading, initialization, or execution). Shell-redirected diagnostics recovered from attributed stdout are labeled separately. Empty output is reported as `no output captured`, separately from captured but unclassified output. Raw stderr and agent text are excluded, and published diagnostics are redacted. Explicit provider, request, and budget evidence still explains ordinary nonzero exits, including handled SDK errors. A failed **Redact secrets in logs** step is reported separately as `secret_redaction_failure`, with its own bounded redactor operation/error-code diagnostics when available, rather than a generic driver-exit message. A recorded startup failure retains priority over a later redaction failure.

When the Actions jobs API confirms that the entire run has no jobs, failure reporting stays silent: no failure issue, update, or parent report is created. Such runs may be awaiting or lacking user approval and are not agent failures. API errors or missing agent metadata in a nonempty job list do not establish this condition; genuine setup failures within a started job remain reportable.

Without a more specific runtime failure, the failure classification is `missing_terminal_safe_output`, not an inferred engine outage or budget exhaustion. Incompletion descriptions contain only inferred runtime status and validated error codes: driver exit status, last tool status, failed-tool counts, token and LLM-invocation exhaustion signals, and safe-output tool registration. Registration prefers a valid setup cache, falling back to the archived gateway snapshot when the cache is missing, unreadable, or invalid; neither proves continued availability. A recorded gateway zero-tools flag overrides registration evidence as unavailable; an unreadable flag makes availability unknown. CLI attempt counts and gateway request counts are reported separately because one invocation can appear in both. Persistence reports whether the output file is missing, empty, nonempty, or unreadable, with record and malformed-record counts; it does not establish validation or publication.

Explicit `report_incomplete` signals also include registration, call-count, and persistence evidence, even alongside ordinary safe outputs. They are not reclassified as missing terminal output. Failure issues, follow-up comments, and run summaries can include a bounded, secret-redacted agent-declared reason labeled unverified; summaries are also written when failure-issue reporting is disabled. A reason matching a trusted collector cause is presented only as runtime-derived classification. Agent tool names, commands, arguments, results, schemas, and diagnostic/error text remain excluded, even when they contain no recognized secrets. Reasons are omitted from summaries when secret redaction fails. Missing evidence is reported as unknown or not recorded, and malformed call logs are marked as partial evidence.

Within the failure-report reuse window, incomplete runs reuse an open, unexpired issue for the same workflow and classified runtime cause. Without a classified cause, matching uses the failure categories but ignores supplemental `missing_tool` and `missing_data` categories when `report_incomplete` is present. Other failure categories remain distinct. Each follow-up retains its own reported reason and diagnostics; the full category set still applies to reporting filters.

**Use case: Suppress transient infrastructure failures**

For scheduled workflows that frequently encounter transient infrastructure failures (Docker registry timeouts, AI server 5xx errors, firewall issues), you can either:

Include only actionable categories:
```yaml wrap
safe-outputs:
  report-failure-as-issue:
    - agent_failure
    - missing_safe_outputs
    - missing_tool
    - missing_data
  create-issue:
```

Or exclude transient categories:
```yaml wrap
safe-outputs:
  report-failure-as-issue:
    - "!report_incomplete"           # Exclude infrastructure errors
    - "!inference_access_error"      # Exclude AI server flake
    - "!ai_credits_rate_limit_error" # Exclude rate limits
  create-issue:
```

Both approaches prevent noise while preserving actionable signals, but exclusion syntax is more concise when most categories should be reported.

#### Reusable Workflows (Dynamic Configuration via Inputs)

`report-failure-as-issue` (and `report-failed-jobs`, `failure-issue-repo`) accept a GitHub Actions expression instead of a literal value, so a `workflow_call`-triggered workflow can let each caller decide whether failures become issues:

```yaml wrap
on:
  workflow_call:
    inputs:
      report-failure-as-issue:
        description: When true, agent failures are reported as GitHub issues
        required: false
        type: boolean
        default: true
safe-outputs:
  report-failure-as-issue: ${{ inputs.report-failure-as-issue }}
  create-issue:
```

Callers that want to silence failure issues then pass `report-failure-as-issue: false` when invoking the reusable workflow, without editing its source. This avoids maintaining a separate copy of the workflow (or a post-compile patch of the generated `.lock.yml`) just to toggle failure reporting per caller.

### Failure Issue Repository (`failure-issue-repo:`)

Redirects failure tracking issues to a different repository. Useful when the current repository has issues disabled (e.g. `github/docs-internal`).

```yaml wrap
safe-outputs:
  failure-issue-repo: github/docs-engineering
  create-issue:
```

The value must be in `owner/repo` format, or a GitHub Actions expression that resolves to that format at runtime (e.g. `${{ inputs.failure-issue-repo }}` for a reusable workflow). The `GITHUB_TOKEN` used must have permission to create issues in the target repository. When not set, failure issues are created in the current repository.

A literal `owner/repo` value is trusted compile-time configuration and may point at any repository. A value that comes from an expression is resolved at runtime from caller-supplied data, so it is validated before use: it must belong to the same owner as the repository running the workflow, otherwise it is ignored (with a warning) and failure issues are created in the current repository.

### Group Reports (`group-reports:`)

Controls whether failed workflow runs are grouped under a parent "[aw] Failed runs" issue. This is opt-in and defaults to `false`.

```yaml wrap
safe-outputs:
  create-issue:
  group-reports: true   # Enable parent issue grouping for failed runs (default: false)
```

When enabled, individual failed run reports are linked as sub-issues under a shared parent issue, making it easier to track recurring failures across workflow runs. When disabled (the default), each failure is reported independently.

### Custom GitHub Token (`github-token:`)

Override for all safe outputs, or per safe output:

```yaml wrap
safe-outputs:
  github-token: ${{ secrets.CUSTOM_PAT }}  # global
  create-issue:
  create-pull-request:
    github-token: ${{ secrets.PR_PAT }}    # per-output
```

`github-token` accepts these GitHub Actions expression forms:

- `secrets.NAME`
- `needs.<job>.outputs.<name>`
- `steps.<id>.outputs.<name>`
- `steps.<id>.outputs.<name> || secrets.NAME [|| secrets.NAME ...]`

The `steps.*.outputs.*` forms are useful when a short-lived token is minted inside the job that uses it, for example with a keyless OIDC token-minting action. Step outputs are only readable inside that job. Agent and safe-output jobs may inject token-minting steps, but conclusion accepts compiler-generated steps only. A global `safe-outputs.github-token` consumed by conclusion must therefore use a secret or supported compiler-managed GitHub App authentication, not a user-provided minting step.

`pre-steps:` run before the job's checkout, git-credential and token-consuming steps, so the minted token is available everywhere it is needed. `safe-outputs.steps:` is not a valid place to mint such a token because it runs *after* the `safe_outputs` job checkout.

```yaml wrap
safe-outputs:
  github-token: ${{ secrets.CUSTOM_PAT || secrets.GITHUB_TOKEN }}
  push-to-pull-request-branch:
```

The compiler fails compilation when a job consumes `${{ steps.<id>.outputs.* }}` but never declares a step with that id, or declares it after the first consumer, rather than emitting a lock file with an unresolvable reference.

`safe-outputs.steps:` run after the compiler mints write tokens and configures git credentials for the handlers. To catch accidental misuse of those credentials, the [`safe-output-credentials`](/gh-aw/reference/workflow-linters/) rule in `gh aw lint` reports steps that:

- reference a compiler-minted token such as `steps.safe-outputs-app-token.outputs.token`;
- write to `$GITHUB_ENV` or `$GITHUB_PATH`, or call `core.exportVariable`/`core.addPath`;
- run `actions/checkout` without `persist-credentials: false`;
- modify agent output or patch files under `/tmp/gh-aw`, which handlers apply after threat detection.

### Using a GitHub App for Authentication (`github-app:`)

Use GitHub App tokens for enhanced security: on-demand token minting, automatic revocation, fine-grained permissions, and better attribution.

See [Using a GitHub App for Authentication](/gh-aw/reference/auth/#using-a-github-app-for-authentication).

### Environment Protection (`environment:`)

Normally specifies the deployment environment for all compiler-generated safe-output jobs (`safe_outputs`, `conclusion`, `pre_activation`, custom safe-jobs). This makes environment-scoped secrets accessible in those jobs — for example, GitHub App credentials stored as environment secrets.

A potentially live [`azure-oidc` connector writer](/gh-aw/reference/connectors/#microsoft-entra-workload-identity-federation) requires a literal environment name reserved for `safe_outputs`. The compiler keeps `conclusion` and `pre_activation` outside it; other jobs cannot name that environment or select one dynamically. A global `--environment` override is not supported in this case.

The top-level `environment:` field is automatically propagated to all safe-output jobs. Use `safe-outputs.environment:` to override this independently:

```yaml wrap
safe-outputs:
  environment: dev   # overrides top-level environment for safe-output jobs only
  github-app:
    client-id: ${{ secrets.WORKFLOW_APP_ID }}
    private-key: ${{ secrets.WORKFLOW_APP_PRIVATE_KEY }}
```

Accepts a plain string or an object with `name`, optional `url`, and optional `deployment`, consistent with the top-level `environment:` syntax. `deployment` accepts a boolean or GitHub Actions expression, such as `${{ github.ref_name == 'main' }}`; omitting it preserves the default deployment behavior.

For environments that only gate write credentials, `deployment: false` keeps environment secrets and protection rules (including branch policies, required reviewers, and wait timers) without creating deployment records:

```aw wrap
safe-outputs:
  environment:
    name: protected-write-secrets
    deployment: false
  add-comment:
```

### Safe Outputs Dependencies (`needs:`)

Extend the consolidated `safe_outputs` job dependencies with custom workflow jobs (for example, credential fetchers). `safe-outputs.needs` is merged with built-in dependencies (`agent`, `activation`, optional `detection`, optional `unlock`) and deduplicated.

Listing a job here does not add it to the agent's dependencies. During tool setup, the agent can use outputs only from its direct dependencies. For example, if `release` runs before `activation` and only the handler needs its output, the compiler removes the expression from the agent's tool configuration but keeps it for the handler.

```yaml wrap
jobs:
  secrets_fetcher:
    runs-on: ubuntu-latest
    outputs:
      app_id: ${{ steps.fetch.outputs.app_id }}
      app_private_key: ${{ steps.fetch.outputs.app_private_key }}
    steps:
      - id: fetch
        run: |
          echo "app_id=123" >> "$GITHUB_OUTPUT"
          echo "app_private_key=***" >> "$GITHUB_OUTPUT"

safe-outputs:
  needs: [secrets_fetcher]
  github-app:
    app-id: ${{ needs.secrets_fetcher.outputs.app_id }}
    private-key: ${{ needs.secrets_fetcher.outputs.app_private_key }}
```

Use the single `safe-outputs.needs` field for all explicit custom dependencies.
The field is schema-defined in `pkg/parser/schemas/main_workflow_schema.json`; update local editor schema integrations when upgrading gh-aw schema versions.

Validation rules:

- Values must reference workflow custom jobs from top-level `jobs:`
- Built-in jobs are rejected (`agent`, `activation`, `pre_activation`/`pre-activation`, `conclusion`, `safe_outputs`, `detection`, `unlock`, `push_repo_memory`, `update_cache_memory`)
- Unknown jobs fail compilation with an actionable error

### Text Sanitization (`allowed-domains:`, `allowed-github-references:`)

The text output by AI agents is automatically sanitized to prevent injection of malicious content and ensure safe rendering on GitHub. The auto-sanitization applied is: XML escaped, HTTPS only, domain allowlist (GitHub by default), 0.5MB/65k line limits, control char stripping.

The domain allowlist also covers scheme-less `www.` autolinks recognized by GitHub-flavored Markdown. Disallowed URLs are replaced with non-linking redaction markers, including when a hostname starts with `www.`. These URLs follow the configured URL policy: `allowed-only` filters code regions too, while `allowed-or-code-region` preserves fenced and inline code examples.

Email autolinks are neutralized by replacing `@` with `(at)`, even for addresses on allowed domains. The same code-region exception applies.

HTML/XML comments (`<!-- ... -->`) are removed from sanitized body fields.

#### Structured Data (`data:`)

If you need a machine-readable channel that survives sanitization, configure `safe-outputs.data` in frontmatter:

```yaml wrap
safe-outputs:
  data: false   # default; reject output `data`
  # data: true  # allow any object in output `data`
  # data:       # enforce inline schema for output `data`
  #   verdict: string
  #   score: number
  # data: ${{ fromJSON(needs.schema.outputs.data_schema) }} # runtime schema expression
```

Inline object schemas are validated at compile-time (Go) and runtime (JavaScript). Expression-based schemas are resolved and validated at runtime in JavaScript.

For safe outputs that support `body`, the validator preserves output `data` and appends it to the body as fenced JSON. For `create-issue`, the JSON is enclosed in a collapsed `<details>` element with a "Structured data" summary. For `add-comment`, the default is visible JSON under a "Structured data:" label. Set `add-comment.collapse-data: true` to use the collapsed section instead. The option does not enable `data` or change its schema.

For example, an incremental review can declare a baseline SHA:

```yaml wrap
safe-outputs:
  data:
    reviewed_sha: string
  add-comment:
```

The agent supplies the baseline in the output item's `data` field, not as an HTML comment in `body`:

```json
{
  "type": "add_comment",
  "body": "Review complete. All criteria pass.",
  "data": {
    "reviewed_sha": "0123456789abcdef0123456789abcdef01234567"
  }
}
```

On a later run, including an `issue_comment`-triggered run, read the PR's comment history and parse the fenced JSON following "Structured data:" or inside the collapsed "Structured data" section in the latest matching review comment. Filter by the expected comment author and [workflow marker](#searching-for-workflow-created-items). Validate the recovered SHA against the target PR before using it as a baseline. The state persists in the posted comment; `data` does not automatically restore it or provide a separate cross-run store. Do not put secrets in `data`.

#### Sanitization Options

You can configure sanitization options:

```yaml wrap
safe-outputs:
  allowed-domains: [api.github.com]  # GitHub domains always included
  allowed-github-references: []      # Escape all GitHub references
```

**Domain Filtering** (`allowed-domains`): Controls which domains are allowed in URLs. URLs from other domains are replaced with `(redacted)`. Accepts specific domain strings or [ecosystem identifiers](/gh-aw/reference/network/#ecosystem-identifiers):

> **Note:** `safe-outputs.allowed-domains` applies to **both** output sanitization (the domains the agent may reference in its outputs) and input sanitization (the `sanitized` activation step that redacts URLs in incoming issue/PR text before passing it to the agent). Domains listed here are therefore permitted in both directions.

```yaml wrap
safe-outputs:
  # Allow specific domains
  allowed-domains: [api.example.com, "*.storage.example.com"]

  # Use ecosystem identifiers
  allowed-domains: [default-safe-outputs]  # defaults + dev-tools + github + local

  # Mix identifiers and custom domains
  allowed-domains: [default-safe-outputs, api.example.com]
```

The `default-safe-outputs` compound ecosystem is the recommended baseline — it covers infrastructure certificates (`defaults`), GitHub domains (`github`), popular developer tooling (`dev-tools`), and loopback addresses (`local`).

**Reference Escaping** (`allowed-github-references`): Controls which GitHub repository references (`#123`, `owner/repo#456`) are allowed in workflow output. When configured, references to unlisted repositories are escaped with backticks to prevent GitHub from creating timeline items. This is particularly useful for [side repository](/gh-aw/patterns/multi-repo-ops/#using-a-side-repository) workflows to prevent automation from cluttering your main repository's timeline.

- `[]` - Escape all references (prevents all timeline items)
- `["repo"]` - Allow only the target repository's references
- `["repo", "owner/other-repo"]` - Allow specific repositories
- Not specified (default) - All references allowed

### Bot Mention Limit (`max-bot-mentions:`)

Agent output is automatically scanned for bot trigger phrases (e.g., `@copilot`, `@github-actions`) to prevent accidental automation triggering. By default, the first 10 occurrences are left unchanged and any excess are escaped with backticks. Entries already wrapped in backticks are skipped.

Use `max-bot-mentions` to adjust this threshold:

```yaml wrap
safe-outputs:
  max-bot-mentions: 3   # Allow 3 unescaped bot mentions per output
  create-issue:
```

Accepts a literal integer or a GitHub Actions expression string (e.g., `${{ inputs.max-mentions }}`). Set to `0` to escape all bot trigger phrases. Default: 10.

### Mention Filtering (`mentions:`)

By default, `@mentions` in AI-generated content are escaped with backticks unless the mentioned user is a verified collaborator or inferred from the event context (issue/PR author, assignees, etc.). Use `mentions:` to control this behavior:

Collaborator checks use the repository receiving each safe output. With `target-repo`, the workflow repository's collaborators are not used as a fallback when the token cannot read the target repository. The agent job preserves mention candidates without performing lookups; the trusted `safe_outputs` job filters them before publication.

```yaml wrap
safe-outputs:
  mentions: false          # Escape all mentions
  add-comment: {}
```

```yaml wrap
safe-outputs:
  mentions:
    allowed-collaborators: true  # Allow repo collaborators (default: true)
    allow-context: true          # Allow event context participants (default: true)
    allowed:                     # Individual users/bots always allowed
      - trusted-bot
    allowed-teams:               # Team members always allowed
      - myorg/eng                # org/team-slug format
      - reviewers                # team-slug only (uses current org)
    max: 50                      # Max mentions per message (default: 50)
  add-comment: {}
```

`allow-team-members` is a deprecated alias for `allowed-collaborators`. Run `gh aw fix` to migrate existing workflows.

**`allowed-teams`** lets organizations allow all members of specific GitHub teams to be mentioned without listing individual usernames. Team members are fetched from the GitHub API at runtime using `GET /orgs/{org}/teams/{team_slug}/members`. Bot accounts within the team are excluded. Use `org/team-slug` for cross-org teams or just `team-slug` to resolve against the current repository's organization.

Configure `safe-outputs.mentions.github-token` or `safe-outputs.mentions.github-app` with read access to team membership. Mention and team lookups run in the trusted `safe_outputs` job, after the agent artifact is transferred. The token selection is mention app, mention token, then `github.token`; it never inherits `safe-outputs.github-token`, `safe-outputs.github-app`, per-output credentials, or `GH_AW_GITHUB_TOKEN`.

```yaml wrap
safe-outputs:
  mentions:
    github-token: ${{ secrets.MENTIONS_READ_PAT }}
    allowed-teams: [my-org/my-team]
```

Alternatively, configure `safe-outputs.mentions.github-app` with the standard `client-id`, `private-key`, `owner`, `repositories`, and `permissions` fields. Its token is minted in the trusted `safe_outputs` job before **Process Safe Outputs**, takes precedence over `mentions.github-token`, and requests `issues: read` when `add-comment` is enabled and `members: read` when `allowed-teams` is configured. Permission overrides may be `read` or `none`; `write` and other values are rejected. With `ignore-if-missing: true`, missing app credentials fall back to `mentions.github-token`, then `github.token`. Omitting the mention-specific app does not disable mention filtering. Downstream write credentials remain unchanged.

> [!IMPORTANT]
> `allowed-teams` requires the mention-resolution token to have `read:org` scope. The default `github.token` does **not** include this scope. Use one of the following:
> - A **classic PAT** with the `read:org` scope stored as a repository secret
> - A **fine-grained PAT** with the "Members" repository permission (read)
> - A **GitHub App** installation token with the "Members" permission (read)
>
> If the token lacks `read:org`, team membership lookup will fail with HTTP 403/404 and a warning will be logged. The workflow continues without those team members in the allowlist.

### Templatable Fields

`max`, `expires`, and `max-bot-mentions` accept GitHub Actions expression strings in addition to literal integers, allowing workflow inputs or repository variables to control limits at runtime:

```yaml wrap
safe-outputs:
  max-bot-mentions: ${{ inputs.max-mentions }}
  create-issue:
    max: ${{ inputs.max-issues }}
    expires: ${{ inputs.expires-days }}
  create-pull-request:
    max: ${{ inputs.max-prs }}
    draft: ${{ inputs.create-draft }}
```

Most boolean configuration fields also accept expression strings. Fields that influence permission computation (such as `create-pull-request.fallback-as-issue`) remain literal booleans.

### Maximum Patch Size (`max-patch-size:`)

Limits git patch size for PR operations (1-10,240 KB, default: 4096 KB):

```yaml wrap
safe-outputs:
  max-patch-size: 512  # max patch size in KB
  create-pull-request:
```

### Bundle History Recovery (`allow-full-history-fetch:`)

Configured independently under `create-pull-request` and `push-to-pull-request-branch`, defaulting to `false`. Missing local bundle prerequisites fail with checkout provisioning guidance instead of downloading history. Setting this literal boolean to `true` explicitly permits potentially unbounded history downloads for that handler. It does not enable object downloads for optional validation baselines. See [bundle prerequisites and history downloads](/gh-aw/reference/safe-outputs-pull-requests/#bundle-prerequisites-and-history-downloads).

### Custom Runner Image

Specify a custom runner for safe output jobs (default: `ubuntu-slim`):

```aw
---
safe-outputs:
  runs-on: [self-hosted, linux, x64]
  create-issue: {}
---
```

`safe-outputs.runs-on` overrides `runs-on-slim:` for safe-output jobs specifically. Use top-level [`runs-on-slim:`](/gh-aw/reference/self-hosted-runners/#configuring-the-framework-job-runner) to select the runner for other supported framework jobs; some generated jobs use separate or fixed runners.

Custom safe-jobs can select their own runner with `safe-outputs.jobs.<job>.runs-on`. This field supports runner labels, label arrays, and runner-group objects:

```aw
---
safe-outputs:
  jobs:
    notify:
      runs-on:
        group: safe-job-runners
        labels: [linux]
      inputs:
        message:
          description: Notification message
      steps:
        - run: echo "Notify"
---
```

### Safe Outputs Job Concurrency (`concurrency-group:`)

Control concurrency for the compiled `safe_outputs` job. When set, the job uses this group with `cancel-in-progress: false` (queuing semantics — in-progress runs are never cancelled).

```yaml wrap
safe-outputs:
  concurrency-group: "safe-outputs-${{ github.repository }}"
  create-issue:
```

Supports GitHub Actions expressions. Use this to prevent concurrent safe output jobs from racing on shared resources (e.g., creating duplicate issues or conflicting PRs).

### Custom Messages (`messages:`)

Customize notifications using template variables and Markdown. Import from shared workflows (local overrides imported).

GitHub alerts such as `> [!WARNING]` belong at the top level, not inside `<details>`, lists, or blockquotes. Compilation warns about nested alerts in configured templates. The report renderer preserves their content as labeled blockquotes.

```yaml wrap
safe-outputs:
  messages:
    footer: "> 🤖 Generated by [{workflow_name}]({run_url})"
    append-only-comments: true
    run-started: "🚀 Processing {event_type}..."
    run-success: "✅ Completed successfully"
    run-failure: "❌ Encountered {status}"
  create-issue:
```

**Templates**: `footer`, `footer-install`, `staged-title`, `staged-description`, `run-started`, `run-success`, `run-failure`

**Options**: `append-only-comments` (default: `false`)

The `footer-install` template renders the install instructions that follow the footer attribution line. When a workflow source is available and no custom template is set, the default renders as a collapsed `<details>` disclosure with the summary `Add this agentic workflows to your repo`; the expanded block contains the `gh aw add {workflow_source}` command. Custom `footer-install` overrides bypass the disclosure wrapper, so include `<details>` markup explicitly if you want the same collapsed UX. Supported placeholders: `{workflow_source}`, `{workflow_source_url}`.

**Variables**: `{workflow_name}`, `{run_url}`, `{agentic_workflow_url}`, `{triggering_number}`, `{triggering_type}`, `{workflow_source}`, `{workflow_source_url}`, `{event_type}`, `{status}`, `{operation}`, `{ai_credits_suffix}`, `{ai_credits}`, `{ai_credits_formatted}`, `{ai_model}`, `{ai_model_short}`, `{ai_credits_unit}`, `{detection_conclusion}`, `{detection_reason}`, `{ambient_context}`, `{ambient_context_formatted}`, `{ambient_context_suffix}`, `{agent_ai_credits}`, `{agent_ai_credits_formatted}`, `{agent_ai_credits_suffix}`, `{evals_ai_credits}`, `{evals_ai_credits_formatted}`, `{evals_ai_credits_suffix}`, `{threat_detection_ai_credits}`, `{threat_detection_ai_credits_formatted}`, `{threat_detection_ai_credits_suffix}`, `{history_link}`

`{ai_credits_suffix}` is the preferred pre-formatted, always-safe suffix for run cost (for example, `" · sonnet46 · ~13 AIC"` or `""`) and can be inserted directly into footer templates alongside `{history_link}`. Formatted footer costs include a `~` estimate prefix and round up to whole credits without decimals; raw numeric cost variables retain their original precision. When the run's engine model is known, the suffix is prefixed with a deterministic compact model identifier — `sonnetNN` for Sonnet, `gptNN` for GPT, `opusNN` for Opus, `haikuNN` for Haiku, `gemNN` for Gemini, with a stable fallback for other models. Direct short aliases like `opus`, `sonnet`, and `haiku` are preserved. The default footer uses AI Credits formatting; use these variables to customize output as needed. Individual components are also available: `{ai_model}` is the full model name (e.g. `claude-sonnet-4.6`), `{ai_model_short}` is the compact identifier (e.g. `sonnet46`), `{ai_credits_unit}` is always `AIC`, `{detection_conclusion}` and `{detection_reason}` expose the threat detection result. See [AI Credits Specification](/gh-aw/specs/ai-credits-specification/) for AIC details.

## Staged Mode

Staged mode lets you preview what safe outputs a workflow would create without actually creating anything. Every write operation is skipped; instead, a 🎭-labeled preview appears in the GitHub Actions step summary.

Staged handlers can still read target data to validate filters such as `required-labels` and `required-title-prefix`. The compiler grants the read permissions these lookups require, including for GitHub App tokens, without granting write permissions for staged handlers.

Enable it globally by adding `staged: true` to the `safe-outputs:` block:

```yaml wrap
safe-outputs:
  staged: true
  create-issue:
    title-prefix: "[ai] "
    labels: [automation]
```

You can also scope staged mode to a specific output type by adding `staged: true` directly to that type while leaving the global setting at `false`:

```yaml wrap
safe-outputs:
  create-pull-request:
    staged: true   # preview only
  add-comment:     # executes normally
```

To disable staged mode and start creating real resources, remove the `staged: true` setting or set it to `false`.

See [Staged Mode](/gh-aw/reference/staged-mode/) for the full guide, including the preview message format, per-type support table, custom message templates, and how to implement staged mode in [custom safe output jobs](/gh-aw/reference/custom-safe-outputs/#staged-mode-support).

## Replaying Safe Outputs

If the `safe_outputs` job fails or is skipped — for example, due to a transient API error, threat detection blocking the output, or a cancelled run — you can replay safe outputs from a previous run using the **Agentic Maintenance** workflow.

> [!NOTE]
> The Agentic Maintenance workflow (`agentics-maintenance.yml`) is generated automatically when any workflow uses the `expires` field in `create-issue`, `create-discussion`, or `create-pull-request` safe outputs.

Choose a completed run from the workflow repository's current default branch, such as a scheduled run or an `issues` event. Its commit must still be in that branch's history. Failed or cancelled runs qualify if the artifact is available. For SideRepoOps, choose the run in the workflow repository, not the target repository.

Replay rejects other repositories, forks, pull requests, other branches, unfinished runs, and events whose origin cannot be confirmed. This excludes pushes, dispatches, issue comments, and `workflow_run` as **sources**. You can still dispatch Agentic Maintenance to replay an eligible run.

To replay safe outputs:

1. Go to your repository's **Actions** tab.
2. Select the **Agentic Maintenance** workflow.
3. Click **Run workflow**.
4. Set **Optional maintenance operation** to `safe_outputs`.
5. Set **Run URL or run ID** to the URL or run ID of the previous workflow run:
   - Full URL: `https://github.com/OWNER/REPO/actions/runs/12345`
   - Run ID only: `12345`
6. Click **Run workflow**.

The `apply_safe_outputs` job downloads the `agent_output.json` artifact from the specified run and applies all safe outputs as if the original run had completed successfully. Authorization requires exact `admin` or `maintain` repository access. For custom organization repository roles, gh-aw authorizes against the inherited standard role metadata reported by GitHub rather than the custom role name. If that inherited standard role cannot be resolved, the replay request is rejected.

> [!TIP]
> Find the run URL by opening the failed or cancelled run in the **Actions** tab — the URL in your browser's address bar is the run URL.

## Learn More

- [Staged Mode](/gh-aw/reference/staged-mode/) - Preview safe output operations without making changes
- [Threat Detection Guide](/gh-aw/reference/threat-detection/) - Complete threat detection documentation and examples
- [Frontmatter](/gh-aw/reference/frontmatter/) - All configuration options for workflows
- [Workflow Structure](/gh-aw/reference/workflow-structure/) - Directory layout and organization
- [Command Triggers](/gh-aw/reference/command-triggers/) - Special /my-bot triggers and context text
- [CLI Commands](/gh-aw/setup/cli/) - CLI commands for workflow management
