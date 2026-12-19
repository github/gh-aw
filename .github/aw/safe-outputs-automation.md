---
description: Safe-output reference for workflow dispatch, code scanning, checks, agent sessions, and assignment operations.
---

# Safe Outputs: Automation and Orchestration

Configure automation safe outputs using the [shared rules](safe-outputs.md#shared-rules)
and [runtime controls](safe-outputs-runtime.md). Before configuring an operation,
read its complete entry below for permissions, limits, authorization, and
failure behavior. For native issue statuses, the mandatory contract is
[Native issue statuses](#native-issue-statuses). Keep the agent read-only and
never treat staged or failed outputs as applied effects.

<!-- instruction-prefix-end -->

## Native issue statuses

Use `set-issue-status` with `allowed` status names or numeric IDs, `target`,
`required-labels`, `required-title-prefix`, `target-repo`, `allowed-repos`, and
`max` (default 5), following the issue-type target restrictions. The agent calls
`set_issue_status` with `status`, optional `issue_number`, and optional `repo`.
GitHub's issue-status preview must be available in the destination repository.

`allow-close` and `allow-reopen` default to false and are independent of every
other output's permissions. Closed categories are `completed`, `not_planned`,
and `duplicate`; open categories are `backlog`, `planned`, and `started`.
Changing a closed issue's close reason requires both permissions. Duplicate
also requires a same-repository `duplicate_of` issue number. Verify the canonical
duplicate through GraphQL; changing a duplicate target
requires both lifecycle flags. Fail closed if relationship evidence is missing.
Resolve statuses at runtime, re-read current issue state, skip an identical status, and fail
closed for unavailable, ambiguous, or unknown statuses/categories. Never clear
statuses or fall back to a state-only write. Staged mode performs no mutation.
`update-issue.status` remains open/closed.

For initial statuses use `create-issue.planning-status` and `allowed-statuses`;
creation accepts only open categories. MCP issue reads and `status:` searches
can expose status ID/name/category; preserve these fields and distinguish null
or unavailable status from Backlog. See the
[reference](https://github.github.com/gh-aw/reference/safe-outputs/#set-issue-status-set-issue-status).

- `update-discussion:` - Update discussion title, body, or labels

  ```yaml
  safe-outputs:
    update-discussion:
      title: true                     # Optional: enable title updates
      body: true                      # Optional: enable body updates
      labels: true                    # Optional: enable label updates
      allowed-labels: [status, type]  # Optional: restrict to specific labels
      max: 1                          # Optional: max updates (default: 1)
      target: "*"                     # Optional: "triggering" (default), "*", or number
      target-repo: "owner/repo"       # Optional: cross-repository
  ```

- `create-security-advisory:` - Experimental. Create draft security advisories in the workflow repository. Requires an external `github-token` or `github-app` (per-output or global) with Repository security advisories write permission; `GITHUB_TOKEN` is not supported. The agent supplies `summary`, `description`, and `vulnerabilities`, plus optional `severity` and `cwe_ids`. Descriptions include standard attribution, detection warnings, execution metadata, and global body-footer policy within the 65000-character limit. Never publishes or creates private forks. Use a private workflow repository for confidential findings because payloads may appear in run logs and artifacts.
- `add-security-advisory-comment:` - Experimental. Comment on an existing advisory in the workflow repository using `ghsa_id` and `body`. Requires an external token or GitHub App with Repository security advisories write permission. Supports `max`, `footer`, and `staged`; never publishes or falls back to a public issue comment. Verify endpoint availability on the target installation; comments follow advisory visibility.

  Both advisory outputs preview complete prepared requests in staged-mode logs and step summaries, with secret values redacted and no credentials or API writes. Their `max` defaults to 1 (literal range 1–10); expressions resolving to `-1` remain unlimited. Failed API attempts consume the limit and are not retried automatically.

  Both accept `samples` as a tool-argument object or list for deterministic replay via `features.samples: true` or `gh aw compile --use-samples`. Use `staged: true` to suppress replayed API writes.

- `update-release:` - Update GitHub release descriptions. Agent-generated release notes and release-description changes must use this safe output; never perform those mutations directly with `gh`, the GitHub API, or a GitHub write tool.

  ```yaml
  safe-outputs:
    update-release:
      max: 1                          # Optional: max releases (default: 1, max: 10)
      target-repo: "owner/repo"       # Optional: cross-repository
      github-token: ${{ secrets.GH_AW_UPDATE_RELEASE_TOKEN }}  # Optional: custom token
  ```

  Operation types: `replace`, `append`, `prepend`.
- `upload-asset:` - Publish files to orphaned git branch (recommended for images/charts/screenshots)

  ```yaml
  safe-outputs:
    upload-asset:
      branch: "assets/${{ github.workflow }}"  # Optional: branch name
      max-size: 10240                 # Optional: max file size in KB (default: 10MB)
      allowed-exts: [.png, .jpg, .pdf] # Optional: allowed file extensions
      max: 10                         # Optional: max assets (default: 10)
  ```

  Default allowed extensions are common non-executable types; default max file size is 10MB (10240 KB), configurable via `max-size`. **Use this for images, charts, and screenshots that need embeddable URLs in issues/PRs/discussions.**
- `upload-artifact:` - Upload files as run-scoped GitHub Actions artifacts (recommended for temporary run artifacts and attachment-style outputs)

  ```yaml
  safe-outputs:
    upload-artifact:
      max-uploads: 5                  # Optional: max upload_artifact tool calls (default: 1, max: 20)
      retention-days: 7               # Optional: fixed retention period in days (agent cannot override; 1-90; templatable expression supported)
      skip-archive: false             # Optional: fixed skip-archive flag (templatable expression supported); single-file only
      max-size-bytes: 104857600       # Optional: max bytes per upload (default: 100 MB)
      allowed-paths:                  # Optional: glob patterns restricting uploadable paths
        - "reports/**"
        - "*.json"
      filters:                        # Optional: default include/exclude glob filters
        include: ["*.json", "*.csv"]
        exclude: ["*secret*"]
      defaults:                       # Optional: default values injected when agent omits a field
        if-no-files: "ignore"         # "error" or "ignore" when no files match (default: "error")
  ```

  Artifacts are run-scoped and auto-cleaned when they expire. Agents call `upload_artifact` with a `name` and `path`. `retention-days` and `skip-archive` are fixed at the workflow level (templatable via expressions); the agent cannot override them. **Use this for temporary downloadable artifacts and attachment-style arbitrary data** (e.g. a comment/issue linking to a generated file bundle). Set `skip-archive: true` to serve downloads as direct files without uncompressing. Use `upload-asset` instead when you need stable embeddable URLs (images/charts in GitHub content).
- `upload-code-coverage:` - Publish a Cobertura XML report via `actions/upload-code-coverage`

  ```yaml
  safe-outputs:
    upload-code-coverage:
      fail-on-error: true             # Optional: fixed; fail the upload job on error (default: true; agent cannot override)
      wait-for-processing-timeout: 160 # Optional: fixed seconds to wait for processing (default: 160)
      target-ref: refs/heads/main     # Work-queue delivery only: literal refs/heads/ or refs/tags/ target
      max: 1                          # Optional: max reports (default: 1)
  ```

  The agent stages the report under `$RUNNER_TEMP/gh-aw/safeoutputs/upload-code-coverage/` and calls `upload_code_coverage` with `file`, `language` (Linguist name) and `label`. The compiler grants the dedicated `code-quality: write` permission. The effect is delegated, so it never satisfies a `depends-on` prerequisite. `target-ref` is required for trusted per-Claim work-queue delivery; it does not retarget ordinary uploads, which use the event context. See [test-coverage.md](test-coverage.md).
- `dispatch-workflow:` - Trigger other workflows with inputs

  ```yaml
  safe-outputs:
    dispatch-workflow:
      workflows: [workflow-name]          # Required: list of workflow names to allow
      max: 3                              # Optional: max dispatches (default: 1, max: 50)
      target-repo: org/other-repo         # Optional: cross-repo dispatch target (owner/repo or expression)
      allowed-repos: [org/*]              # Optional: allowlist for cross-repo dispatch targets
      target-ref: main                    # Optional: ref to dispatch against (overrides caller's GITHUB_REF)
      allowed-refs: ["release/*"]         # Optional: glob allowlist for agent-provided per-call ref overrides (default: caller's ref only)
  ```

  Triggers other agentic workflows using workflow_dispatch. Agent output includes `workflow_name` (without .md extension) and optional `inputs` (key-value pairs). Cross-repo dispatch is supported via `target-repo` plus an `allowed-repos` allowlist; cross-repo targets require a token with `actions: write` on the target repository. For queue workers, load [work-queue.md](work-queue.md) and use `work_queue_dispatch_next` to request a bounded pool prefix. Trusted processing selects Work and the compiled worker profile; do not select `work_id` through `dispatch_workflow` or declare reserved assignment/caller inputs.

  The generated tool exposes a per-call dispatch ref override only when `allowed-refs` is configured. The override is named `ref` unless the target workflow declares an input named `ref` (or one normalizing to it, such as `REF`). That input is always worker data; when overrides are enabled, the override is named `dispatch-ref` (`dispatch-ref-2`, `dispatch-ref-3` on collisions; use the name in the tool schema). In the raw `dispatch_workflow` payload, worker data goes under `inputs` using the target input name; an allowed override goes in top-level `ref`.
- `dispatch-repository:` - Dispatch `repository_dispatch` events to external repositories

  ```yaml
  safe-outputs:
    dispatch-repository:
      trigger_ci:                              # Tool name (normalized to MCP tool: trigger_ci)
        description: "Trigger CI in target repo"
        workflow: ci.yml                       # Required: target workflow name (for traceability)
        event_type: ci_trigger                 # Required: repository_dispatch event_type
        repository: org/target-repo           # Required: target repo (or use allowed_repositories)
        # allowed_repositories:               # Alternative: allow multiple target repos
        #   - org/repo1
        #   - org/repo2
        inputs:                               # Optional: input schema for agent
          environment:
            type: string
            description: "Deployment environment"
            required: true
        max: 1                                # Optional: max dispatches (templatable)
        github-token: ${{ secrets.MY_PAT }}   # Optional: override token
        staged: false                         # Optional: preview-only mode
  ```

  Accepts both `dispatch-repository` (dash, canonical) and `dispatch_repository` (underscore, deprecated alias). Each key in the config defines a named MCP tool. Requires a token with `repo` scope since `GITHUB_TOKEN` cannot trigger `repository_dispatch` in external repositories. Use `github-token` or set a PAT as `GH_AW_SAFE_OUTPUTS_TOKEN`.

- `call-workflow:` - Call reusable workflows via workflow_call fan-out (orchestrator pattern)

  ```yaml
  safe-outputs:
    call-workflow:
      workflows: [worker-a, worker-b]     # Required: workflow names (without .md) with workflow_call trigger
      max: 1                              # Optional: max calls per run (default: 1, max: 50)
      github-token: ${{ secrets.TOKEN }}  # Optional: token passed to called workflows
  ```

  Array shorthand: `call-workflow: [worker-a, worker-b]`

  Unlike `dispatch-workflow` (which uses the GitHub Actions API at runtime), `call-workflow` generates static conditional `uses:` jobs at compile time. The agent selects which worker to activate; the compiler validates and wires up all fan-out jobs. Each listed workflow must exist in `.github/workflows/` and declare a `workflow_call` trigger. Use this for orchestrator/dispatcher patterns within the same repository.
- `create-code-scanning-alert:` - Generate SARIF security advisories

  ```yaml
  safe-outputs:
    create-code-scanning-alert:
      max: 50                         # Optional: max findings (default: 40 when unset)
      driver: "Custom Scanner"        # Optional: SARIF tool.driver.name (default: "GitHub Agentic Workflows Security Scanner")
      github-token: ${{ secrets.MY_TOKEN }}  # Optional: override token for security-events:write
      target-repo: "owner/repo"       # Optional: cross-repository
      allowed-repos: [owner/other]    # Optional: additional repos the agent may target via `repo` field
  ```

  Severity levels: error, warning, info, note.
- `autofix-code-scanning-alert:` - Add autofixes to code scanning alerts

  ```yaml
  safe-outputs:
    autofix-code-scanning-alert:
      max: 10                         # Optional: max autofixes (default: 10)
  ```

  Provides automated fixes for code scanning alerts.
- `create-check-run:` - Create GitHub Check Runs to surface agent analysis results in the PR Checks UI

  ```yaml
  safe-outputs:
    create-check-run:
      name: "Security Analysis"       # Optional: check run name (defaults to workflow name)
      target: "triggering"            # Optional: "triggering" (default), "*" (any PR), or explicit PR number
      max: 1                          # Optional: max check runs per workflow run (default: 1)
      output:                         # Optional: static fallback values used when the agent omits the field
        title: "Pending analysis"     # Fallback title (max 256 chars)
        summary: "Awaiting agent output"  # Fallback summary (max 65535 chars)
  ```

  Requires `checks: write` (added automatically). Agents call `create_check_run` with `conclusion` (e.g., `success`, `failure`, `neutral`), `title`, `summary`, and optional `annotations`. Reports structured results (security findings, code quality, test outcomes) directly on commits and PRs.

- `create-agent-session:` - Create GitHub Copilot coding agent sessions

  ```yaml
  safe-outputs:
    create-agent-session:
      base: main                      # Optional: base branch (defaults to current)
      target-repo: "owner/repo"       # Optional: cross-repository
  ```

  Requires PAT as `COPILOT_GITHUB_TOKEN`.

  `create-agent-task` is a deprecated alias of this key; use `create-agent-session` in new workflows.
- `assign-to-agent:` - Assign Copilot coding agent to issues

  ```yaml
  safe-outputs:
    assign-to-agent:
      name: "copilot"                 # Optional: agent name
      model: "claude-sonnet-4-5"      # Optional: model override
      reasoning-effort: "high"        # Optional: none/minimal/low/medium/high/xhigh, forwarded without model-capability checks
      custom-agent: "agent-id"        # Optional: custom agent ID
      custom-instructions: "..."      # Optional: additional instructions for the agent
      allowed: [copilot]              # Optional: restrict to specific agent names
      required-labels: [copilot-ready] # Optional: ALL of these labels must be present on the issue/PR for assignment to run
      max: 1                          # Optional: max assignments (default: 1)
      target: "*"                     # Optional: "triggering" (default), "*", or number
      target-repo: "owner/repo"       # Optional: where the issue lives (cross-repository)
      pull-request-repo: "owner/repo" # Optional: where PR should be created (if different)
      allowed-pull-request-repos: [owner/repo1]  # Optional: additional repos for PR creation
      base-branch: "develop"          # Optional: target branch for PR (default: repo default)
      ignore-if-error: true           # Optional: continue workflow on assignment error (default: false)
  ```

  Requires PAT with elevated permissions as `GH_AW_AGENT_TOKEN`.
- `assign-to-user:` - Assign users to issues or pull requests

  ```yaml
  safe-outputs:
    assign-to-user:
      allowed: [user1, user2]         # Optional: restrict to specific users
      blocked: [copilot, "*[bot]"]    # Optional: deny specific users or glob patterns
      max: 1                          # Optional: max assignments (default: 1)
      target: "*"                     # Optional: "triggering" (default), "*", or number
      target-repo: "owner/repo"       # Optional: cross-repository
      unassign-first: true            # Optional: unassign all current assignees first (default: false)
  ```

- `unassign-from-user:` - Remove user assignments from issues or PRs

  ```yaml
  safe-outputs:
    unassign-from-user:
      allowed: [user1, user2]         # Optional: restrict to specific users
      blocked: [copilot, "*[bot]"]    # Optional: deny specific users or glob patterns
      max: 1                          # Optional: max unassignments (default: 1)
      target: "*"                     # Optional: "triggering" (default), "*", or number
      target-repo: "owner/repo"       # Optional: cross-repository
  ```

- `hide-comment:` - Hide comments on issues, PRs, or discussions

  ```yaml
  safe-outputs:
    hide-comment:
      max: 5                          # Optional: max comments to hide (default: 5)
      allowed-reasons:                 # Optional: restrict hide reasons
        - spam
        - outdated
        - resolved
      target-repo: "owner/repo"       # Optional: cross-repository
      discussions: true               # Optional: opt-in to discussions:write permission for hiding discussion comments (default: false)
  ```

  Allowed reasons: `spam`, `abuse`, `off_topic`, `outdated`, `resolved`, `low_quality`.
- `set-issue-type:` - Set the type of an issue (requires organization-defined issue types)

  ```yaml
  safe-outputs:
    set-issue-type:
      allowed: [Bug, Feature, Enhancement]  # Optional: restrict to specific issue type names
      target: "triggering"                  # Optional: "triggering" (default), "*", or number
      max: 5                                # Optional: max operations (default: 5)
      target-repo: "owner/repo"             # Optional: cross-repository
  ```

  Set `allowed` to an empty string `""` to allow clearing the issue type. When `allowed` is omitted, any type name is accepted.
- `set-issue-field:` - Set a single issue field value by name/value (avoids the broader update-issue path)

  ```yaml
  safe-outputs:
    set-issue-field:
      allowed-fields: [Priority, Iteration]  # Optional: restrict which issue fields the agent may set (omit/empty = any field; ["*"] explicitly allows all)
      target: "triggering"                    # Optional: "triggering" (default), "*", or number
      max: 5                                  # Optional: max operations (default: 5)
      target-repo: "owner/repo"               # Optional: cross-repository
      allowed-repos: [owner/other]            # Optional: additional repos agent can target
  ```

  Agent calls `set_issue_field` with `value` plus either `field_name` (preferred) or `field_node_id`. `issue_number` is optional and defaults to the triggering issue.
- `approve-workflow-run:` - Approve a pending workflow run in the "action required" state

  ```yaml
  safe-outputs:
    approve-workflow-run:
      allowed-workflows: [ci.yml]     # Required: workflow filenames eligible for approval (no paths)
      allowed-repos: [org/fork]       # Optional: fork repositories allowed for approval (default: current repository only)
      allowed-pull-requests: ["123"]  # Optional: restrict to specific PR numbers
      protected-files: { exclude: [] }  # Optional: object form only; retain the default protected set
      github-token: ${{ secrets.APPROVE_WORKFLOW_RUN_TOKEN }}  # Required: external token/app (github.token cannot approve runs requiring approval)
  ```

  Nonempty `protected-files.exclude` entries are an explicit security opt-out: matching files no longer block approval when changed. Keep exclusions empty to retain protection for agent instructions such as `AGENTS.md`.

  Requires `actions: write` (added automatically) plus an external `github-token` or `github-app` — the default `github.token` is not permitted to approve workflow runs requiring approval.
- `noop:` - Log completion message for transparency (auto-enabled)

  ```yaml
  safe-outputs:
    noop:
      max: 2                          # Optional: max noop messages (default: 2)
      report-as-issue: false          # Optional: report noop as issue (default: true)
  ```

  Fallback ensuring workflows never complete silently. Agents emit human-visible messages even when no other action is required (e.g., "Analysis complete - no issues found").
- `report-missing-tool:` - Report missing tools or functionality (auto-enabled; `missing-tool:` is a deprecated alias — run `gh aw fix` to migrate)

  ```yaml
  safe-outputs:
    report-missing-tool:
      create-issue: true              # Optional: create issues for missing tools (default: false when this block is set; auto-enabled as true only when `report-missing-tool` is omitted)
      report-as-failure: true         # Optional: classify the run as an agent failure (default: true)
      title-prefix: "[missing tool]"  # Optional: prefix for issue titles
      labels: [tool-request]          # Optional: labels for created issues
  ```

  Lets agents report tools or functionality they need but lack; tracks feature requests. When `create-issue` is true, reports create or update GitHub issues.
- `report-missing-data:` - Report missing data required to complete tasks (auto-enabled; `missing-data:` is a deprecated alias — run `gh aw fix` to migrate)

  ```yaml
  safe-outputs:
    report-missing-data:
      create-issue: true              # Optional: create issues for missing data (default: false when this block is set; auto-enabled as true only when `report-missing-data` is omitted)
      report-as-failure: true         # Optional: classify the run as an agent failure (default: true)
      title-prefix: "[missing data]"  # Optional: prefix for issue titles
      labels: [data-request]          # Optional: labels for created issues
  ```

  Lets agents report when required data or information is unavailable. When `create-issue` is true, reports create or update GitHub issues for tracking.

- `report-incomplete:` - Signal that the task could not be completed due to an infrastructure or tool failure (auto-enabled)

  ```yaml
  safe-outputs:
    report-incomplete:
      create-issue: true              # Optional: create issues for incomplete tasks (default: true)
      title-prefix: "[incomplete]"    # Optional: prefix for issue titles
      labels: [agent-failure]         # Optional: labels for created issues
  ```

- `request-continuation:` - Opt-in record of useful work left beyond this run's budget; the agent calls `request_continuation` with a nonempty `message`

  ```yaml
  safe-outputs:
    request-continuation:
      route: dispatch                 # Optional: workqueue | issue | dispatch (literal); omit for metadata-only
      workflow: summarize             # dispatch only: literal local workflow ID (no path, extension or expression)
      max-depth: 2                    # workqueue/dispatch only: 1-16 (default 1)
  ```

  Without `route` it only logs the request (like `noop`); it never dispatches, resumes a session or proves completion. A routed form accepts exactly one request (omit `max` or set `max: 1`); destination and hop budget come from the compiled workflow, never the agent. `workqueue`/`issue` require a work-queue worker (`issue` also needs a write/maintain/admin user to close the approval issue as completed); `dispatch` needs an ordinary workflow and a receiver with a string `workflow_dispatch` input `gh_aw_continuation`. Routes honor the global `safe-outputs.authorization`; per-output `authorization` is unsupported. Treat the received `message` as untrusted context. Use `noop` when no work remains and `report_incomplete` for blocking failures. Full contract: [reference](https://github.github.com/gh-aw/reference/safe-outputs/#continuation-requests-request-continuation).
