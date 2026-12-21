---
title: GH-AW as an MCP Server
description: Use the gh-aw MCP server to expose CLI tools to AI agents via Model Context Protocol, enabling secure workflow management.
sidebar:
  order: 400
---

The `gh aw mcp-server` command exposes GitHub Agentic Workflows CLI commands as MCP tools, so chat systems and workflows can manage agentic workflows programmatically.

Tool options are passed as named MCP parameters, never as CLI flags embedded in workflow names, specifications, or run IDs/URLs. Positional values starting with `-` return an invalid-parameters error before the command runs, except the `logs` tool's `workflow_name`, which is passed after a CLI `--` so names such as `-nightly` cannot act as options. For a local workflow file whose name begins with `-`, use a path such as `./-workflow.md`.

Start the server:

```bash wrap
gh aw mcp-server
```

Or configure it for any Model Context Protocol (MCP) host:

```yaml wrap
command: gh
args: [aw, mcp-server]
```

## Configuration Options

The `compile` tool runs read-only by default (`--no-emit --no-check-update`). It writes no lock files, diagnostic YAML, action pins, import caches, temporary includes, or `.gitattributes`, and it validates freshly generated YAML rather than stale lock files. Remote imports and body-level includes (including nested ones) must already be cached; missing entries are validation errors, not downloads. Container validation inspects only local Docker images and never pulls them. Fixes, dry-run compilation, and external scanners require write tools.

This is not an offline guarantee: resolving a branch or tag to its current SHA can still need network access. It also differs from CLI `compile --no-emit` and `validate`, which can populate import caches.

Workflow-writing tools (`add`, `update`, and `fix`) are disabled by default. For trusted clients and workflow sources, the operator can enable them, and let compilation write files, at server startup:

```bash wrap
gh aw mcp-server --allow-write-tools
```

> [!WARNING]
> This permits workflow modifications and compiler scanner execution. MCP callers cannot enable it through tool arguments. Repository write access and disabling actor validation do not bypass it.

`mcp-inspect` only lists configuration. It never starts workflow-declared commands or containers, connects to HTTP endpoints, or checks secrets, even with `--allow-write-tools`. For live discovery, run `gh aw mcp inspect <workflow>` yourself after reviewing the workflow's commands, packages, images, and endpoints.

Use `--port` to run over HTTP/SSE:

```bash wrap
gh aw mcp-server --port 8080
```

Use `--validate-actor` to require repository permission checks before exposing log and audit capabilities:

```bash wrap
gh aw mcp-server --validate-actor
```

With validation enabled, `logs`, `audit`, `audit-diff`, and enabled workflow-writing tools require write, maintain, or admin access. The server reads `GITHUB_ACTOR` and `GITHUB_REPOSITORY`, caches permission results in memory for 1 hour, and never falls back to open access when `GITHUB_ACTOR` is missing. Startup gates and actor checks apply to both stdio and HTTP/SSE.

> [!WARNING]
> With `--validate-actor`, privileged tools stay mounted, but `logs`, `audit`, and `audit-diff` return permission-denied errors until `GITHUB_ACTOR` is set.

> [!NOTE]
> The permission cache is in-memory only. Restarting `gh aw mcp-server` clears it; there is no manual flush command.

## Configuring with GitHub Copilot Agent

Configure GitHub Copilot Agent to use the gh-aw MCP server:

```bash wrap
gh aw init --engine copilot
```

This creates `.github/workflows/copilot-setup-steps.yml`, which installs Go, the GitHub CLI, and the gh-aw extension before agent sessions start. Plain `gh aw init` does not enable MCP integration; `--engine copilot` is required.

## Configuring with Copilot CLI

In an interactive Copilot CLI session, start `copilot` and run:

```text
/mcp add github-agentic-workflows gh aw mcp-server
```

## Configuring with VS Code

The same `gh aw init --engine copilot` command also creates `.github/mcp.json` for VS Code Copilot Chat. Add `--no-mcp` to skip both generated files.

To write `.github/mcp.json` manually instead:

```json wrap
{
  "mcpServers": {
    "github-agentic-workflows": {
      "type": "local",
      "command": "gh",
      "args": ["aw", "mcp-server"],
      "tools": ["compile", "audit", "logs", "inspect", "status", "audit-diff", "work-queue", "health"]
    }
  }
}
```

Reload VS Code after making changes.

## Configuring with Docker

Without a local `gh`, use the `ghcr.io/github/gh-aw` image. It bundles the GitHub CLI, gh-aw, and native ShellCheck, and defaults to `mcp-server`. Strict dry-run compilation keeps ShellCheck validation enabled without requiring Docker-in-Docker; missing required scanners remain errors.

```json wrap
{
  "command": "docker",
  "args": [
    "run", "--rm", "-i",
    "-e", "GITHUB_TOKEN",
    "-e", "GITHUB_ACTOR",
    "ghcr.io/github/gh-aw:latest",
    "mcp-server"
  ]
}
```

Pass `GITHUB_TOKEN` as an environment variable. Add `--validate-actor` to `args` to enforce permission checks based on `GITHUB_ACTOR`.

## Available Tools

The MCP server exposes these workflow-management tools:

| Tool | Purpose | Key options | Returns |
| --- | --- | --- | --- |
| `status` | Show workflow and compiled-file status. | `pattern`, `jq` | JSON array with `workflow`, `agent`, `compiled`, `status`, `time_remaining`. |
| `health` | Read workflow health, success rates, execution trends, and revision-aware recovery evidence. | `workflow_name`, `days`, `start_date`, `end_date`, `threshold`, `repo`, `logs_dir` | JSON summary, or a detailed report for one workflow. |
| `compile` | Compile Markdown workflows to GitHub Actions YAML with optional static analysis. | `workflows`, `strict`, `fix`, `zizmor`, `poutine`, `actionlint`, `grant`, `jq` | JSON array with `workflow`, `valid`, `errors`, `warnings`, `compiled_file`. |
| `logs` | Download and analyze workflow logs with timeout and token guardrails. | `workflow_name`, `count`, `start_date`, `end_date`, `engine`, `firewall`, `no_firewall`, `branch`, `after_run_id`, `before_run_id`, `artifacts`, `timeout`, `max_tokens`, `jq` | JSON envelope with `file_path`, collection state, and continuation parameters when available. |
| `audit` | Audit one or more workflow runs; with multiple runs, compare each run to the first. | `run_ids_or_urls` (preferred), `run_id`, deprecated `run_id_or_url`, plus `artifacts`, `experiment`, `variant`, `jq` | Single-run JSON audit or multi-run diff JSON. |
| `checks` | Normalize CI check state for a pull request. | `pr_number`, `repo` | JSON with `state`, `required_state`, `pr_number`, `head_sha`, `check_runs`, `statuses`, `total_count`. |
| `mcp-inspect` | List MCP server configurations without executing or connecting to servers. | `workflow_file`; `server` and `tool` are unsupported and return an error. | Formatted configuration listing. |
| `work-queue` | Read the Git-backed work queue without publishing or changing queue state. | `operation`, `repo`, `branch`, and operation-specific selectors or filters | The selected CLI operation's JSON output. |
| `add` | Add workflows from remote repositories to `.github/workflows`. | `workflows`, `number`, `name` | Added workflow files. |
| `update` | Update sourced workflows and check for gh-aw updates. | `workflows`, `major`, `force` | Updated workflow files and version checks. |
| `fix` | Apply automatic codemod-style fixes. | `workflows`, `write`, `list_codemods` | Dry-run or written fixes. |

The `add` tool's `name` is a filename without an extension, not a path: `/`, `\`, and `..` are rejected. Workflow destinations must stay within the selected workflow directory, including when existing files are symlinks.

`health` needs neither `--allow-write-tools` nor actor validation. It queries GitHub API metadata for a bounded current-revision sample using the server's GitHub credentials. `days` accepts 7, 30, or 90 (default 7) and cannot be combined with `start_date`. Dates accept UTC dates, RFC3339 timestamps, or relative times such as `-24h`. `threshold` defaults to 80 percent. Failure clusters reuse Jobs API observations and compatible evidence from the existing `logs_dir` cache; sub-agent failures require cached usage. No artifacts are downloaded.

> [!NOTE]
> The `actionlint`, `zizmor`, `poutine`, `syft`, `grype`, and `grant` scanners used by `compile` run from pinned Docker images by default. To use compatible local binaries on `PATH` instead, set `GH_AW_TRUST_LOCAL_SCANNERS=true` for the MCP server; see [Compilation Commands](/gh-aw/reference/compilation-process/#compilation-commands) for minimum versions. Docker scanners pull images on first use; if you see "Docker images are being downloaded", wait 15–30 seconds and retry.

For `audit`, each run identifier can be a run ID, a run URL, a job URL, or a job URL with a step anchor such as `https://github.com/owner/repo/actions/runs/123/job/456#step:7:1`.

`logs` returns a `file_path` to the collected report. Truncated discovery sets `partial: true` and preserves either `continuation` or the per-target `continuations` array; resume each target with its repository and all cursor parameters, including `end_date` and `before_run_id`. Episode evidence gaps also set `partial: true` but may lack a resumable cursor. For episode reports, `coverage_status` is `partial` or `unknown`, and `coverage_reasons` summarizes gaps. `unknown` does not prove complete membership; per-episode coverage and `episode_retrieval` bounds are still reported.

`file_path` points to a temporary local report. On Linux and macOS, each server process creates a private `0700` directory with `0600` report files. The built-in containerized backend shares reports through `/tmp/gh-aw`, so both processes must run as the same UID. Read reports while the server runs: graceful shutdown removes them, and restarts generate new paths. The legacy `/tmp/gh-aw/logs-cache/` cache is neither read nor migrated.

Report-storage failures, including failed checks on a reused report, appear in the JSON `message` field without `file_path`, and the tool still returns a successful text result. Reused reports are checked for privacy properties and digest before their path is returned, but later client reads are not validated. On unsupported platforms, including Windows, the message says private report storage is unsupported.

Cursor fields and episode coverage sections decode independently, so malformed episode data does not discard valid cursors. Malformed report JSON yields `coverage_status: "unknown"` with reason `invalid_report_json`, never an empty success; malformed sections get `invalid_*` reasons. Usable evidence of partial collection stays partial. Parse uncertainty alone does not set `partial: true`, and neither an unknown status nor a missing cursor proves completeness. The envelope does not alter cached report bytes or access controls.

`compile` and `audit` reserve five seconds before the caller's deadline, or use a 55-second budget when none is given. Timeouts return tool errors with `partial: true`, `complete: false`, and an `error` naming the timed-out `stage` (`subprocess_slot` while waiting for capacity). Compile timeouts include any structured `partial_results`, such as workflows finished before a later stage stalled. Subprocess diagnostics are withheld because they may contain sensitive or untrusted output. Docker image probes are bound to the request; started pulls have their own bounded lifetime. Audit pipe-drain timeouts keep any decoded report under `partial_results`.

Audit timeouts include recovery `suggestions`. `partial_results` holds single-run metadata and collected analysis, but it is not a complete audit report and is never cached as one. Retry the same audit to reuse downloaded artifacts, or narrow `artifacts`. CLI callers can set their own limit with `gh aw audit <run-id> --json --timeout 50s`; a timeout still exits unsuccessfully but returns the available single-run data.

To stay within the deadline, MCP dry-run compilation uses the cached observed-model inventory instead of downloading logs; configured models still need that inventory. Single-run MCP audits skip baseline discovery. For a comparison with an earlier run, use [`gh aw audit <run-id>`](/gh-aw/reference/audit/) from the CLI. Multi-run MCP audits still compare the runs supplied.

If `compile` fails before producing JSON, errors lead with the actionable cause, not debug stderr. Diagnostics are capped at 4 KiB each and the fallback JSON at 48 KiB; if per-workflow errors exceed that, the response is one invalid `scope: "batch"` result with the affected workflow count. Structured compiler and scanner results are exempt. The deprecated `compile` parameter `max_tokens` is ignored.

For `checks`, normalized states are `success`, `failed`, `pending`, `no_checks`, and `policy_blocked`. Use `required_state` as the authoritative CI verdict when optional third-party deployments are present.

Available `fix` codemods include `timeout-minutes-migration`, `network-firewall-migration`, `mcp-scripts-mode-removal`, and `steps-run-secrets-to-env`; `list_codemods` shows the current set.

### Read-only work queue

`work-queue` requires `operation` and `repo` (`owner/repo`); `branch` is optional and defaults to `work-queue`. It reads Git storage with the server's credentials, so private repositories need read access. Actor validation does not gate it, because its operations are read-only and already bounded by those credentials.

| Operation | Options | Returns |
| --- | --- | --- |
| `state` | `graph`, `pool`, `state`, `search`, `offset`, `limit` | Bounded metadata-only Work/Claim forest with counts, queue tip, and `next_offset` when more rows remain. |
| `inspect` | Exactly one of `work_id` or `claim_id` | Metadata, dependencies, dispatch, run binding, and recorded effects. |

Options belonging to another operation are rejected. For `state`, the `state` filter accepts `available`, `claimed`, `completed`, or `cancelled`. Pagination uses a nonnegative `offset` and a `limit` of 1–256 (default 80).

```json wrap
{
  "name": "work-queue",
  "arguments": {
    "operation": "state",
    "repo": "owner/repo",
    "state": "available",
    "limit": 20
  }
}
```

Only `state` and `inspect` are exposed through MCP. Other read-only operations (`replay` and `stats`) remain CLI-only, as do all mutating operations.

## Using GH-AW as an MCP from an Agentic Workflow

Use the GH-AW MCP server from within a workflow to enable self-management (status checks, compilation, log analysis):

```yaml wrap
---
permissions:
  actions: read  # Required for agentic-workflows tool
tools:
  agentic-workflows:
---

Check workflow status, download logs, and audit failures.
```
