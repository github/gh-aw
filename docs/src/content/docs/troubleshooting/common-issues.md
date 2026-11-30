---
title: Common Issues
description: Frequently encountered issues when working with GitHub Agentic Workflows and their solutions.
sidebar:
  order: 200
---

Frequently encountered issues, organized by workflow stage and component.

## Installation Issues

### Extension Installation Fails

If `gh extension install github/gh-aw` fails, use the standalone installer (works in Codespaces and restricted networks). Pass a tag as the second argument to pin a version ([releases](https://github.com/github/gh-aw/releases)). Verify with `gh extension list`.

```bash wrap
curl -sL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh | bash
curl -sL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh | bash -s -- v0.40.0
```

## Organization Policy Issues

### Custom Actions Not Allowed in Enterprise Organizations

**Error:** `The action github/gh-aw/actions/setup@... is not allowed in {ORG} because all actions must be from a repository owned by your enterprise, created by GitHub, or verified in the GitHub Marketplace.`

**Cause:** Enterprise policies restrict which GitHub Actions can be used.

**Solution:** An admin must add `github/gh-aw@*` to the organization's allowed actions, either through Settings → Actions → Policies → "Allow select actions and reusable workflows" ([docs](https://docs.github.com/en/organizations/managing-organization-settings/disabling-or-limiting-github-actions-for-your-organization#allowing-select-actions-and-reusable-workflows-to-run)), or by editing a centralized `policies/actions.yml`:

```yaml
allowed_actions:
  - "actions/*"
  - "github/gh-aw@*"
```

Wait a few minutes for policy propagation, then re-run.

> [!TIP]
> The gh-aw actions are open source at [github.com/github/gh-aw/tree/main/actions](https://github.com/github/gh-aw/tree/main/actions) and pinned to specific SHAs.

## Repository Configuration Issues

### Actions Restrictions Reported During Init

The CLI validates three permission layers in Repository Settings → Actions → General: enable Actions, switch from local-only restrictions to allowing GitHub-created or all actions, and, if you're using a selective allowlist, enable GitHub-created actions as well. See the [repository Actions settings docs](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository) and [allowlist details](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository#allowing-select-actions-and-reusable-workflows-to-run).

> [!NOTE]
> Organization policies override repository settings. Contact admins if settings are grayed out.

### Copilot Pull Request Workflows Require Approval

**Symptom:** Runs on a Copilot branch conclude with `action_required` without starting any jobs. This is an approval gate, not a test failure.

**Solution:** Review the proposed changes, especially workflow changes, then select **Approve and run workflows** in the pull request's merge box. Changing a job's `if:` condition, adding `trusted-users`, or granting token permissions cannot bypass this pre-execution gate.

To reduce repeated approvals, a repository administrator can disable **Require approval for workflow runs** under **Settings → Copilot → Cloud agent → Policies**. This is a repository setting, not gh-aw frontmatter or an actor allowlist. See [configuring automatic workflow runs](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/cloud-agent/configuring-agent-settings#allowing-github-actions-workflows-to-run-automatically-when-copilot-pushes).

> [!WARNING]
> Automatic runs can give unreviewed Copilot code access to workflow secrets and write permissions. Review the repository's CI and agentic workflow permissions before changing this policy. Keep approval enabled where those privileges require human review.

## Workflow Compilation Issues

### Frontmatter Field Not Taking Effect

If a frontmatter setting appears to be silently ignored, the field name may be misspelled. The compiler does not warn about unknown field names — they are silently discarded.

> [!WARNING]
> Common frontmatter field name mistakes:
>
> | Wrong | Correct |
> |-------|---------|
> | `agent:` | `engine:` |
> | `mcp-servers:` | `tools:` (under which MCP servers are configured) |
> | `tool-sets:` | `toolsets:` (under `tools.github:`) |
> | `allowed_repos:` | `allowed-repos:` (under `tools.github:`) |
> | `timeout:` | `timeout-minutes:` |
>
> Run `gh aw compile --verbose` to confirm which settings were parsed. If your setting is missing from the output, check the [Frontmatter Reference](/gh-aw/reference/frontmatter/) for the correct field name.

### Compilation Failures

Validate YAML syntax (especially indentation and `key: value` spacing), confirm required fields such as `on:`, and check types against the schema with `gh aw compile --verbose`.

If no lock file is generated, fix the reported errors, confirm `.github/workflows/` is writable, and remove stale `.lock.yml` files with `gh aw compile --purge` after deleting a workflow `.md`.

> [!TIP]
> After upgrading, Copilot web-tool errors or a missing `tools.bash` setting with `tools.github.min-integrity: none` can be fixed with `gh aw fix --write`, followed by `gh aw compile`. Review the [common compatibility fixes](/gh-aw/reference/releases/#common-compatibility-fixes-after-upgrading) for tool alternatives and explicit shell-access choices.

## Import and Include Issues

Import paths are relative to the repository root, for example `.github/workflows/shared/tools.md`; verify the expected files with `git status`. A workflow can import only one file from `.github/agents/`. If compilation hangs, check for circular imports and remove the cycle.

## Runner Docker and Proxy Startup Failures

If AWF, the CLI proxy, or the MCP gateway fails to start on a self-hosted Linux runner, first inspect the agent execution step log. For ARC DinD, also check `$RUNNER_TEMP/gh-aw/sandbox/firewall/logs/awf-startup-error.json` for AWF startup details, when generated. A `cli-proxy.log` file is not guaranteed; see [Finding AWF logs](/gh-aw/reference/arc-dind-copilot-agent/#finding-awf-logs).

For each symptom, check the [runner Docker requirements](/gh-aw/reference/self-hosted-runners/#docker) and [runner HTTP proxy settings](/gh-aw/reference/self-hosted-runners/#runner-http-proxy-settings):

| Startup symptom | First check and corrective action |
| --- | --- |
| AWF or Docker daemon fails to start | Run `docker info` and `docker compose version` on the runner; ensure the daemon is running and accessible to the runner user. |
| CLI proxy cannot connect to its upstream proxy or GitHub API | Check the step log for DNS or connection errors, and configure the runner's proxy settings and network access before startup. |
| MCP gateway reports `Docker daemon is not accessible` | Check that the gateway can access the Docker Unix socket and that the runner has the socket's owning-group access. For ARC DinD, the runner typically uses a TCP `DOCKER_HOST`; share the DinD socket with the runner and set `GH_AW_DOCKER_SOCK_PATH` and `GH_AW_DOCKER_SOCK_GID` at the runner level. See [Docker socket override](/gh-aw/reference/self-hosted-runners/#docker-socket-override-for-split-daemon-topologies). |

For `runner.topology: arc-dind`, follow the detailed ARC guidance for [CLI proxy connection failures](/gh-aw/reference/arc-dind-copilot-agent/#awf-cli-proxy-could-not-connect-to-the-external-difc-proxy) and [MCP gateway Docker socket failures](/gh-aw/reference/arc-dind-copilot-agent/#docker-daemon-is-not-accessible-in-mcp-gateway).

## Tool Configuration Issues

### GitHub Tools Not Available

Configure GitHub access with `toolsets:` ([tools reference](/gh-aw/reference/github-tools/)). If a tool is still missing, combine toolsets such as `toolsets: [default, actions]` or inspect the resolved toolset with `gh aw mcp inspect <workflow>`.

```yaml wrap
tools:
  github:
    toolsets: [repos, issues]
```

### MCP Server Connection Failures

Verify package installation, command syntax, and required environment variables:

```yaml
mcp-servers:
  my-server:
    command: "npx"
    args: ["@myorg/mcp-server"]
    env:
      API_KEY: "${{ secrets.MCP_API_KEY }}"
```

### OpenCode MCP Tools Not Being Called

OpenCode-compatible engines do not auto-discover MCP servers, so declare them in an explicit `opencode.jsonc`. `MCP_GATEWAY_PORT` and `MCP_GATEWAY_AGENT_ID` are expanded from workflow env at runtime; substitute concrete values outside a workflow:

```json
{
  "provider": {
    "copilot-proxy": {
      "api": "http://host.docker.internal:10004",
      "options": {
        "apiKey": "awf-copilot-proxy"
      },
      "models": {
        "gpt-4.1": {},
        "claude-sonnet-4-6": {}
      }
    }
  },
  "model": "copilot-proxy/claude-sonnet-4-6",
  "mcp": {
    "safeoutputs": {
      "type": "http",
      "url": "http://host.docker.internal:${MCP_GATEWAY_PORT}/mcp/safeoutputs",
      "headers": { "Authorization": "${MCP_GATEWAY_AGENT_ID}" },
      "disabled": false,
      "timeout": 30000
    }
  },
  "agent": {
    "build": {
      "permission": {
        "bash": "allow", "edit": "allow", "read": "allow",
        "glob": "allow", "grep": "allow", "write": "allow",
        "external_directory": "allow"
      }
    }
  }
}
```

Route MCP servers through URLs such as `http://host.docker.internal:${MCP_GATEWAY_PORT}/mcp/<server-name>`. Use `agent.build.permission` (singular, not `permissions`). Set `external_directory: allow` only when access outside the workspace is needed; the default `ask` acts as a deny in non-interactive runs.

Do **not** append `/v1` to direct Copilot endpoints (`api.githubcopilot.com`). For other OpenAI-compatible providers, use the documented base path so `/chat/completions` is appended correctly. With `--enable-api-proxy`, pass `COPILOT_GITHUB_TOKEN` in the execute step's `env:`:

```yaml wrap
- name: Execute
  env:
    COPILOT_GITHUB_TOKEN: ${{ steps.copilot-token.outputs.token }}
  run: |
    awf --enable-api-proxy <workflow-args> -- opencode run "<prompt>"
```

### Playwright Network Access Denied

Add domains to `network.allowed`:

```yaml wrap
network:
  allowed:
    - github.com
    - "*.github.io"
```

### Cannot Find Module 'playwright'

`Error: Cannot find module 'playwright'` — the built-in tool installs `@playwright/cli`, not the Playwright JavaScript library. Use `playwright-cli` commands instead of `require('playwright')`:

```bash
playwright-cli goto "https://example.com"
playwright-cli snapshot
```

See the [Playwright reference](/gh-aw/reference/playwright/) for CLI commands and MCP migration guidance.

## Permission Issues

### Write Operations Fail

All writes (issues, comments, PR updates) must go through the `safe-outputs` system — declare the types your workflow needs in frontmatter:

```yaml wrap
safe-outputs:
  create-issue:
    title-prefix: "[bot] "
    labels: [automation]
  add-comment:      # no configuration required; uses defaults
  update-issue:     # no configuration required; uses defaults
```

If an operation isn't in the [Safe Outputs reference](/gh-aw/reference/safe-outputs/), it may not be supported; see the [Safe Outputs Specification](/gh-aw/specs/safe-outputs-specification/).

### Safe Outputs Not Creating Issues

Disable staged mode:

```yaml wrap
safe-outputs:
  staged: false
  create-issue:
    title-prefix: "[bot] "
    labels: [automation]
```

### Project Field Type Errors

GitHub Projects reserves field names like `REPOSITORY`. Use alternatives (`repo`, `source_repository`, `linked_repo`):

```yaml wrap
# ❌ Wrong: repository
# ✅ Correct: repo
safe-outputs:
  update-project:
    fields:
      repo: "myorg/myrepo"
```

Delete conflicting fields in Projects UI and recreate.

## Engine-Specific Issues

If the Copilot CLI is missing, first verify compilation succeeded because compiled workflows install it automatically. If a model is unavailable, fall back to the default (`engine: copilot`) or choose one your environment exposes, such as `engine: {id: copilot, model: gpt-4}`.

### Copilot License or Inference Access Issues

For `403 Resource not accessible by personal access token` at the Copilot inference step, replace `COPILOT_GITHUB_TOKEN` with a fine-grained PAT owned by a personal account, not an organization, and grant it **Account permissions → Copilot Requests: Read**. See [Troubleshooting auth errors](/gh-aw/reference/auth/#troubleshooting-auth-errors) for details.

For `403 "unauthorized: not licensed to use Copilot"`, the PAT owner may lack a valid Copilot license or inference access. Test locally with the [Copilot CLI](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/use-copilot-cli):

```bash
export COPILOT_GITHUB_TOKEN="<your-github-pat>"
copilot -p "write a haiku"
```

If the not-licensed error persists, contact your organization administrator to enable Copilot for the token owner.

> [!NOTE]
> `COPILOT_GITHUB_TOKEN` must belong to a user account with an active Copilot subscription. Org-managed licenses may impose additional restrictions on programmatic API access.

### GitHub Inference Cybersecurity Policy Rejections

The provider error `422 This content was flagged for possible cybersecurity risk.` is a terminal policy rejection. For Copilot, Claude, and Codex using GitHub inference, the harness recognizes this prefix in supported top-level error events, classifies the failure as `content_filter`, and stops automatic retries. Quoted error text, unrelated HTTP 422 errors, and sub-agent errors do not trigger this classification.

The run remains failed even if the agent previously emitted `noop`. Inspect the provider diagnostic with `gh aw audit <run-id>` and contact the organization administrator or provider support if access needs review.

## GitHub Enterprise Server Issues

> [!IMPORTANT]
> **Troubleshooting a compatibility path does not establish product availability.** GHES, GHEC with data residency, and ARC/DinD are different deployment/topology dimensions. End-to-end combinations without owner confirmation remain unconfirmed. Start with the [deployment and runner applicability summary](/gh-aw/reference/enterprise-configuration/#deployment-and-runner-applicability), [AWF applicability](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#environment-and-runner-applicability), and [AWF enterprise routing](https://github.com/github/gh-aw-firewall/blob/main/docs/enterprise-configuration.md).

> [!TIP]
> For a complete walkthrough of setting up and debugging workflows on **GHE Cloud with data residency** (`*.ghe.com`), see [Debugging GHE Cloud with Data Residency](/gh-aw/troubleshooting/debug-ghe/).

### Copilot Engine Prerequisites on GHES

For a GHES compatibility investigation, first have the enterprise administrator confirm that the selected Copilot product, model, and authentication path are available under the applicable license and policies. A GHES repository token or ARC registration credential does not grant cloud Copilot inference access. For the PAT path, the `COPILOT_GITHUB_TOKEN` owner needs an active Copilot entitlement and the required account permission; organization-billed `copilot-requests: write` must be separately available on the target deployment. See [authentication requirements](/gh-aw/reference/auth/).

Verify outbound HTTPS from the runner and proxy containers to the confirmed inference endpoint, GitHub API, and required image/download hosts. GitHub Connect alone does not establish Copilot CLI or Agentic Workflows availability; any Connect requirement must come from the selected product's versioned documentation and enterprise configuration, not from the firewall example.

The following demonstrates enterprise Copilot endpoint routing **only if that endpoint is available for your account and deployment**; it is not a GHES support promise:

```aw wrap
engine:
  id: copilot
  api-target: api.enterprise.githubcopilot.com
network:
  allowed:
    - defaults
    - api.enterprise.githubcopilot.com
```

See [Enterprise API Endpoint](/gh-aw/reference/engines/#enterprise-api-endpoint-api-target) for GHEC/GHES `api-target` values.

### Copilot GHES: Common Error Messages

| Error | Cause | Fix |
|-------|-------|-----|
| `Error loading models: 400 Bad Request` | Possible endpoint, account, model, or policy mismatch; this error alone does not prove a GitHub Connect issue | Verify product availability, endpoint selection, and account policy with the enterprise administrator |
| `403 "unauthorized: not licensed to use Copilot"` | Inference identity lacks an applicable Copilot entitlement | Enterprise or org administrator verifies licensing, assigns the required entitlement, and checks policy |
| `403 "Resource not accessible by personal access token"` | Wrong token type or missing permissions | Use a fine-grained PAT with **Copilot Requests: Read**; classic PATs are rejected — see [`COPILOT_GITHUB_TOKEN`](/gh-aw/reference/auth/#copilot_github_token) |
| `Could not resolve to a Repository` | `GH_HOST` not set in custom jobs | Recompile (`gh aw compile`), or set `GH_HOST=github.company.com` explicitly for local CLI commands |
| Firewall blocking `api.<ghes-host>` | Domain not in allowed list | Add to `network.allowed` (see below) |
| `gh aw add-wizard` creates PR on github.com | Not inside a GHES repo clone | Run from within GHES repo, or use `gh aw add` + `gh pr create` |

For firewall issues, add the actual GHES repository hostname to your workflow's allowed list. If the GHES API is served from a separate hostname, allow that hostname too. Do not substitute a `*.ghe.com` data-residency example for a GHES host or assume that the repository API is the Copilot inference endpoint:

```aw wrap
network:
  allowed:
    - defaults
    - github.company.com
    - api.github.company.com
```

## Context Expression Issues

Use only [allowed expressions](/gh-aw/reference/templating/) such as `github.event.issue.number`, `github.repository`, and `steps.sanitized.outputs.text`; `secrets.*` and `env.*` are disallowed. If `steps.sanitized.outputs.text` is empty, confirm the workflow runs on issue, PR, or comment events rather than `push:`.

## Build, Network, and Cache Issues

If the docs build fails, do a clean install (`cd docs && rm -rf node_modules package-lock.json && npm install && npm run build`) and check for malformed frontmatter, MDX syntax errors, or broken links. If tests fail after changes, run `make fmt && make lint && make test-unit` before iterating.

For package registries, add ecosystem identifiers from the [Network Configuration Guide](/gh-aw/guides/network-configuration/):

```yaml wrap
network:
  allowed:
    - defaults    # Infrastructure
    - python      # PyPI
    - node        # npm
    - containers  # Docker
    - go          # Go modules
```

If URLs appear as `(redacted)`, add the relevant domains to the allowed list ([Network Permissions](/gh-aw/reference/network/)), for example `allowed: [defaults, "api.example.com"]`. If remote imports fail, verify network access and authentication. For MCP server timeouts, prefer local servers such as `command: "node"` with `args: ["./server.js"]`.

If a cache is not restoring, confirm the key pattern matches; caches expire after 7 days, for example `cache: { key: deps-${{ hashFiles('package-lock.json') }}, restore-keys: deps- }`. If cache memory is not persisting, configure the cache-memory MCP server with a key such as `tools.cache-memory.key: memory-${{ github.workflow }}-${{ github.run_id }}`.

## Integrity Filtering Blocking Expected Content

On public repositories, `min-integrity: approved` is applied automatically — restricting agent visibility to content from owners, members, and collaborators. As a result, workflows can't see issues, PRs, or comments from external contributors, and triage workflows don't process community contributions.

To allow all contributors (only safe when the workflow validates input and uses restrictive safe outputs):

```yaml wrap
tools:
  github:
    min-integrity: none
```

Use `min-integrity: unapproved` as a middle ground for community triage workflows. See [Integrity Filtering](/gh-aw/reference/integrity/) for details.

## Workflow Failures and Debugging

### Codex Setup Crashes Before Agent Execution

If `Configure Codex` exits with code 139 and logs a Node.js segmentation fault while converting the bundled model catalog, inspect the setup failure before changing terminal safe-output instructions. `missing_terminal_safe_output` can be a downstream symptom because the agent never started.

Node.js v24.21.0 and v26.8.0 through v26.10.0 have a [short-read buffer overflow in UTF-8 pipe reads](https://github.com/nodejs/node/issues/66341). The gh-aw Codex and MCP gateway setup scripts avoid this path by reading stdin as a Buffer and then decoding it with `.toString("utf8")`. Ensure the action scripts used by the compiled workflow include this workaround.

### Timeout Errors

GitHub Actions marks the run as `timed_out` when the job exceeds `timeout-minutes` (default: 20 min). Use the table below to map common engine error patterns to the correct fix, then recompile with `gh aw compile`. See [Long Build Times](/gh-aw/reference/sandbox/#long-build-times) for caching strategies and self-hosted runner recommendations.

| Engine | Error Pattern | Fix Setting |
|--------|--------------|-------------|
| All | `The job has exceeded the maximum execution time of N minutes` | `timeout-minutes: N` in frontmatter |
| Claude | `Bash tool timed out after 60 seconds` | `tools: timeout: N` (default: 60s) |
| Claude | `Reached maximum number of turns (N). Stopping.` | `max-turns: N` |
| Codex | `Tool call timed out after 120 seconds` | `tools: timeout: N` (default: 120s) |
| Copilot | *(task incomplete, workflow succeeds)* | `max-continuations: N` |
| Any | `Failed to register tools error="initialize: timeout"` | `tools: startup-timeout: N` |
| Copilot/Codex | Harness log says `post-result watchdog terminating idle process` after a comment, label, PR, push, or `noop` output | Increase `engine.harness.watchdog-timeout` (seconds) or `GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS` (milliseconds) |

```yaml wrap
timeout-minutes: 60      # job-level limit
tools:
  timeout: 600           # per-tool-call limit (seconds)
  startup-timeout: 300   # MCP server startup limit (seconds)
max-turns: 30            # Claude: max turns
max-continuations: 5     # Copilot: autopilot continuations
```

The post-result watchdog starts only after a terminal safe output is written. It cleans up child processes but can terminate silent long-running commands that write no stdout or stderr. For quiet monorepo scans or builds, increase the window:

```yaml wrap
engine:
  id: copilot
  harness:
    watchdog-timeout: 600  # seconds
```

See [Harness Settings and Runtime Tuning Variables](/gh-aw/reference/environment-variables/#harness-settings-and-runtime-tuning-variables) for the raw `GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS` environment variable, default, range, and clamping behavior.

### Why Did My Workflow Fail?

Common causes: missing tokens, permission mismatches, network restrictions, disabled tools, and rate limits. Usually the quickest path is giving an agent the run URL to inspect logs.

Using Copilot Chat (requires [agentic authoring setup](/gh-aw/setup/working-with-workflows/#configuring-your-repository-for-agentic-authoring)):

```text wrap
agentic-workflows debug https://github.com/OWNER/REPO/actions/runs/RUN_ID
```

Using any coding agent (no setup required):

```text wrap
Debug this workflow run using https://raw.githubusercontent.com/github/gh-aw/main/debug.md
The failed workflow run is at https://github.com/OWNER/REPO/actions/runs/RUN_ID
```

For manual investigation, use `gh aw audit <run-id>` and `gh aw logs`, then inspect the generated `.lock.yml`. See the [Debugging Workflows](/gh-aw/troubleshooting/debugging/) guide for a full walkthrough.

If the failure annotation names `report_incomplete`, the conclusion did not treat the task as complete, even if the agent job succeeded. The annotation distinguishes an explicit agent report from a collector classification (for example, `missing_terminal_safe_output`) without logging agent-provided reasons or details. Check the conclusion job summary for runtime evidence and, if detection approved it, the agent-declared reason. Treat that reason as a lead, not a confirmed cause. If the summary is unavailable or secret redaction suppressed it, check `agent_output.json` in the `agent` artifact, if available. Use `gh aw audit <run-id>` to compare the report with runtime evidence.

### Enable Debug Logging

Use `--verbose`, set `ACTIONS_STEP_DEBUG = true`, or inspect MCP config with `gh aw mcp inspect`. The `DEBUG` environment variable enables internal logging for any `gh aw` command (to `stderr`, showing namespace, message, and elapsed time). Common namespaces: `cli:compile_command`, `workflow:compiler`, `workflow:expression_extraction`, `parser:frontmatter`; wildcards match any suffix.

```bash
DEBUG=* gh aw compile                              # all logs
DEBUG=workflow:* gh aw compile my-workflow         # specific package
DEBUG=workflow:*,cli:* gh aw compile my-workflow   # multiple packages
DEBUG=*,-workflow:test gh aw compile my-workflow   # exclude a logger
DEBUG_COLORS=0 DEBUG=* gh aw compile 2>&1 | tee debug.log  # capture to file
```

## Operational Runbooks

For a step-by-step diagnostic checklist, see the [Workflow Health Monitoring Runbook](https://github.com/github/gh-aw/blob/main/.github/aw/runbooks/workflow-health.md).

## Getting Help

Start with the [reference docs](/gh-aw/reference/workflow-structure/), [Error Reference](/gh-aw/troubleshooting/errors/), and [Frontmatter Reference](/gh-aw/reference/frontmatter/). If that does not resolve the issue, search [existing issues](https://github.com/github/gh-aw/issues) or open a new one.
