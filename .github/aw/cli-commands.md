---
description: Complete reference for gh aw CLI commands and their MCP tool equivalents for restricted environments
---

# gh aw CLI Commands Reference

## CLI vs MCP Tool — When to Use Each

| Environment | Use |
|---|---|
| **Terminal with usable `gh` access** | `gh aw <command>` CLI |
| **Client exposing authorized gh-aw MCP tools** | Discover their schemas and use the supported operation |
| **GitHub Actions workflow step** | `gh aw <command>` after installing `github/gh-aw/actions/setup-cli` |
| **No CLI or authorized MCP access** | Cached evidence or static source; report unavailable collection |

> [!NOTE]
> **agentic-workflows MCP tool availability**
>
> Workflow configuration can expose gh-aw MCP tools through `agentic-workflows:`.
> Copilot client configuration and grants vary: do not assume MCP availability
> from the client name or treat it as a substitute for missing authentication.
> During debugging, use already-authorized tools only; adding configuration or
> starting a server requires the shared review gates.
>
> In a GitHub Actions workflow step, install the CLI first:
> ```yaml
> - uses: github/gh-aw/actions/setup-cli@<version>
> - run: gh aw compile
> ```

## Install the gh-aw Extension

Run `gh aw version` first. If the required extension is missing and installation
is allowed, use the Bash installer. In Codespaces, a SAML-scoped token can cause
`gh extension install github/gh-aw` to return HTTP 403. Use the script directly:
it downloads the public release without using the token or changing `gh` auth.

With `gh`, Bash, `curl`, and `sha256sum` or `shasum` installed, run:

```bash
(
  set -e
  installer="$(mktemp -t gh-aw-install.XXXXXX)"
  trap 'rm -f -- "$installer"' EXIT
  curl -fsSL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh -o "$installer"
  GH_TOKEN= bash "$installer"
  gh aw version
)
```

The script verifies the release checksum and installs the extension under
`~/.local/share/gh/extensions/gh-aw/`. To pin a release, pass its tag after
`"$installer"`. Do not pass `--gh-install` or `--skip-checksum` for this path.
If installation fails, report the error; don't bypass sandbox restrictions.
This only installs the extension. Repository operations still need authorization.

## MCP Tool ↔ CLI Quick Reference

| CLI command | MCP tool |
|---|---|
| `gh aw status` | `status` |
| `gh aw compile` | `compile` |
| `gh aw logs` | `logs` |
| `gh aw audit` | `audit` |
| `gh aw audit <id1> <id2>` | `audit-diff` |
| `gh aw checks` | `checks` |
| `gh aw mcp inspect` | `mcp-inspect` |
| `gh aw add` | `add` |
| `gh aw update` | `update` |
| `gh aw fix` | `fix` |
| `gh aw upgrade` | `upgrade` |

Local only (no MCP tool): `skill`, `init`, `doctor`, `experiments`, `format`, `deploy`, `env`, `json-schema`. `gh aw run` has no MCP tool and no API/MCP/manual-dispatch substitution.

For read-only health and checkpoint guidance, see [Check Current Workflow Health](debug-workflow-health.md). Discover the MCP `health` schema before use.
`init` updates use the `upgrade` tool. `audit` covers single runs; BM25
`audit --search` is CLI-only. Inside a workflow step, install
`github/gh-aw/actions/setup-cli` to run local-only commands such as `deploy`.

## Mandatory Rules

### `gh aw run` rules

> [!IMPORTANT]
> **When dispatch is permitted and human-validated, prefer `gh aw run` over `gh workflow run <file>.lock.yml`** — it handles workflow resolution, input validation, and run-tracking. This preference grants no authorization.

Troubleshooting: first follow the shared [strategy](debug-agentic-workflow.md). Respect explicit no-dispatch contexts. On `403 Forbidden` from a permitted run attempt, stop live debugging and return to diagnosis/patching; never retry unchanged or bypass the denial. `--dry-run` is a compilation profile, not run access or authorization. Modified workflow dispatched from a published branch: follow the [branch-dispatch security gate](debug-security-review.md), including its session-authorization rules. That gate does not apply to ordinary editing, compilation, local reproduction, or unmodified default-branch dispatch; other dispatches use the applicable live authorization rules.

Follow the [live-outcome table](debug-live-testing.md#live-debug-loop) for unknown dispatch results, moved refs, run-SHA mismatches and audit/log denial. `--repeat` requires an approved matching run-count budget; examples below do not grant approval. Codespaces may still return SAML-related 403 responses — check the active token source and SSO authorization using the shared credential triage (environment tokens override stored CLI credentials); do not automatically replace tokens or retry a denied run.

Copilot cloud agents must not substitute an API/MCP dispatch or request manual
dispatch as a workaround.

### `gh aw compile` rules

For debugging, follow the [compilation guide](debug-compilation.md) for required
checks, optional Docker scanners, warning severity, and diagnostic preservation.
Low-severity/informational notices are not blanket failures; validation errors,
unclassified compiler warnings, model-inventory failures, built-in AST lint findings,
and scanner execution/parsing failures remain fatal to the dry-run gate.
`validate` uses `--no-emit` and skips zizmor, actionlint and poutine; a successful
`validate` does not establish scanner coverage. MCP `validate_images: true` opts
into `--validate-images` (works with `dry_run: true`) and fails when Docker is
unavailable. Built-in Actions/AW AST lint runs by default, including under
`--no-emit`/`validate`, and fails on findings; `--no-lint` (MCP `skip_lint: true`)
opts out but is rejected with `--dry-run`. `add`/`update`/`validate` lint too
without exposing `--no-lint`; for JS driver/grader checks use
`gh aw lint --javascript-module <path>`.

Load only the matching [command section](#command-reference) below. Examples grant no authorization.

<!-- instruction-prefix-end -->

---

## Command Reference

### `gh aw skill`

Print the bundled `/agentic-workflows` `SKILL.md` content to standard output without adding files to the repository:

```bash
gh aw skill
```

Works outside a Git repository with no authentication or network access. Uses the file list bundled with the installed CLI version.

---
### `gh aw init`

Initialize a repository for agentic workflows.

```bash
gh aw init                              # Initialize with defaults (non-interactive)
gh aw init --engine claude              # Skip Copilot-specific artifacts
gh aw init --engine copilot --no-mcp    # Skip MCP server integration
gh aw init --no-skill                   # Skip dispatcher skill creation
```

Creates `.github/skills/agentic-workflows/SKILL.md` unless `--no-skill` is set, and removes both legacy Agentic Workflows agent filenames for every engine. The deprecated `--no-agent` flag does not prevent cleanup. With `--engine copilot`, it also enables MCP server integration unless `--no-mcp` is set.

---
### `gh aw doctor`

Diagnose CLI authentication and repository setup.

```bash
gh aw doctor [--repo owner/repo]  # Check gh CLI auth; with --repo also verify repo access and checkout state
```

In a local checkout, also inspects workflows using `safe-outputs.assign-to-agent` for an available PAT secret and samples recent runs for credential-failure evidence. Does not verify stored secret values, expiry, or permissions.

---
### `gh aw compile`

Compile workflow `.md` files into GitHub Actions `.lock.yml` files.

```bash
gh aw compile                     # Compile all workflows
gh aw compile <workflow-name>     # Compile a specific workflow
gh aw compile <workflow-name> --dry-run  # Emit a diagnostic lock; does not execute it
gh aw compile <workflow-name> --dry-run --environment gh-aw-debug  # Optional all-job environment override
gh aw compile <workflow-name> --dry-run --zizmor --actionlint --poutine  # Optional Docker-based scanners
gh aw compile --strict            # Compile with strict mode validation
gh aw compile --validate          # Enable workflow, image, and action SHA validation
gh aw compile --fail-fast         # Stop at first error
gh aw compile --purge             # Remove orphaned .lock.yml files
gh aw compile --approve           # Approve new secrets / action changes
gh aw compile --no-lint           # Disable default built-in AST lint (rejected with --dry-run)
gh aw compile --actions-lock      # Run `gh actions-lock --no-narrow` after a successful compile (rejected with --dry-run)
gh aw compile --no-emit           # Validate without generating lock files
gh aw compile --schedule-seed github/gh-aw  # Seed fuzzy schedules with owner/repo; bypasses git remote detection
```

See the [`compile` rules](#gh-aw-compile-rules).

---
### `gh aw run`

Trigger a workflow on demand using `workflow_dispatch`. Follow the [`run` rules](#gh-aw-run-rules) first.

```bash
gh aw run                           # Interactive mode — pick workflow and fill inputs
gh aw run <workflow-name>           # Run by short name
gh aw run <workflow-name>.md        # Alternative: explicit .md extension
gh aw run <workflow-name> --ref REVIEWED_REF      # Exact reviewed remote ref
gh aw run <workflow-name> --repeat 3              # Run 4 times total (1 + 3 repeats)
gh aw run <workflow-name> --raw-field key=value   # Pass a specific input
```

---
### `gh aw logs`

Download and analyze workflow execution logs.

```bash
gh aw logs                          # Logs for all agentic workflows
gh aw logs <workflow-name>          # Logs for a specific workflow
gh aw logs <workflow-name> --json   # JSON output for programmatic use
gh aw logs --engine copilot         # Filter by engine
gh aw logs -c 10                    # Last 10 runs
gh aw logs --start-date -1w         # Last week's runs
gh aw logs --start-date 2024-01-01 --end-date 2024-01-31
gh aw logs -o ./workflow-logs       # Save to directory
gh aw logs --repo owner/repo        # Query logs in another repository
gh aw logs --ignore-workflow-runs 123,456  # Exclude specific run IDs from results
```

For failure triage methodology, see [analyzing-runs.md](analyzing-runs.md#select).

---
### `gh aw audit`

Investigate a specific workflow run in detail (missing tools, safe outputs, metrics).

```bash
gh aw audit <run-id>                # Audit a single run
gh aw audit <run-id> --json         # JSON output
gh aw audit <base-id> <compare-id>  # Diff two runs (regression detection)
gh aw audit <id1> <id2> <id3> --json  # Multi-run diff
gh aw audit <id1> <id2> --group     # Grouped findings: one entry per [run, code] with occurrence counts
gh aw audit <id1> <id2> <id3> --group --json  # Per-run finding codes for recurrence checks
gh aw audit <run-id> --search "ERR_AUTH_401 api.example.com" --json  # BM25 evidence with automatic repetition grouping
gh aw audit <run-id> --search "github.issue_read timeout" --search-limit 3
gh aw audit <run-id> --models        # Report the run's model catalog, discovery status, and supported endpoints
```

For audit triage methodology, including `--search` BM25/Drain3 grouping semantics,
see [analyzing-runs.md](analyzing-runs.md#audit). `--models` and `--search` are both
single-run only: neither combines with `--group` or job/step URLs.

---
### `gh aw status`

Show the status of all agentic workflows in the repository.

```bash
gh aw status
gh aw status --repo owner/repo    # Query status in another repository
```

---
### `gh aw checks`

Show check run results for a workflow run.

```bash
gh aw checks <run-id>
```

---
### `gh aw health`

Display workflow health metrics, success rates, and revision-aware failure clusters.

Omit the workflow name for a compact default-branch fleet report. In MCP `health`,
omit `workflow_name` for the same scope; pass `next_action.checkpoint` as `resume`
in the same session when `next_action.type` is `resume`. Use `--feature NAME[=VALUE]`
(repeatable, all must match; for example `--feature system-prompt=lazy`) to limit the
fleet to workflows whose source declares `features.NAME`. `--feature`, `--checkpoint`,
and `--full` require omitting the workflow name.

```bash
gh aw health                                 # Default-branch fleet report
gh aw health <workflow-name>                 # Detailed metrics for a specific workflow
gh aw health --days 30 --threshold 90        # Bound lookback; warn below 90% success
gh aw health --json                          # JSON output for programmatic use
gh aw health <workflow-name> --start-date -24h --logs-dir ./workflow-logs  # Reuse cached logs
```

Reports a bounded current-revision sample: compares `gh-aw-metadata` hashes across
`workflows[].revisions` for `recovery_observed`, and surfaces `failure_clusters`/
`failure_investigation` alongside success/failure counts and trend. See [analyzing-runs.md](analyzing-runs.md) for interpreting the JSON output.

---
### `gh aw experiments`

Inspect experiment state tracked in `experiments/*` branches. Default behavior matches `experiments list`; use `experiments analyze` for per-workflow statistics. All subcommands accept `--repo/-r` and `--json/-j`.

```bash
gh aw experiments                             # List experiment workflow branches
gh aw experiments list --json                 # List all experiments as JSON
gh aw experiments analyze <workflow>          # Analyze one experiment workflow
gh aw experiments analyze <workflow> --repo owner/repo  # Analyze in another repository
```

---
### `gh aw fix`

Preview or apply automatic codemods to fix deprecated fields in workflow files.
Writing can also refresh dispatcher instructions and remove legacy agent files;
see [upgrade-playbook.md](upgrade-playbook.md) before applying changes.

```bash
gh aw fix                   # Preview changes (dry run)
gh aw fix --write           # Apply changes
```

---
### `gh aw format`

Apply all available codemods and normalize workflow frontmatter (two-space indentation, deterministic field ordering, comments and Markdown body preserved).

```bash
gh aw format                        # Format all workflows in .github/workflows
gh aw format <workflow-name>        # Format a specific workflow
gh aw format --dir custom/workflows # Format workflows in a custom directory
```

---
### `gh aw upgrade`

Upgrade the repository's agentic workflows configuration to the latest gh-aw version.

```bash
gh aw upgrade               # Refresh repository setup + codemods + compile
gh aw upgrade -v            # Verbose output
gh aw upgrade --no-fix      # Skip codemods and compilation
gh aw upgrade --create-pull-request         # Open a PR with the upgrade changes (alias: --pr)
gh aw upgrade --org my-org                  # Preview upgrade PRs across an organization
gh aw upgrade --org my-org --repos '*-service'  # Limit org mode to matching repos
gh aw upgrade --org my-org --create-issue   # Open issues in org repos with agentic workflows (requires --org)
```

---
### `gh aw add`

Add a new shared workflow component as an import.

```bash
gh aw add <workflow-url>
```

---
### `gh aw update`

Update source-managed workflows or installed packages from their upstream sources.

```bash
gh aw update                                # Update all workflows from source
gh aw update <workflow-name>                # Update a specific workflow
gh aw update <package-url-or-name>          # Update all workflows installed from a package
gh aw update --major                        # Allow major version updates
gh aw update --create-pull-request          # Update and open a PR (alias: --pr)
gh aw update --repo owner/repo              # Update workflows in another repository (isolated shallow checkout)
gh aw update --cool-down 3d                 # Custom cooldown before applying pending releases
```

---
### `gh aw deploy`

Deploy workflows to a target repository (chains update, add, compile --purge, opens a PR). `--repo` is required.

```bash
gh aw deploy <workflow>... --repo owner/repo            # Deploy listed workflows
gh aw deploy githubnext/agentics/ci-doctor --repo o/r   # Deploy a shared workflow
gh aw deploy ./local-workflow.md --repo owner/repo      # Deploy a local workflow
gh aw deploy <workflow> --repo owner/repo --force       # Overwrite without confirmation
```

---
### `gh aw env`

Manage compiler default variables (`GH_AW_DEFAULT_*`) as repo/org/enterprise GitHub Actions variables. YAML file uses lowercase `default_*` keys. `null` deletes the variable; any non-null string sets it (`""` = set-to-empty, not delete).

```bash
gh aw env get [file]                          # Download defaults to file.yml (default name)
gh aw env get --scope org --org myorg         # Org-scope export
gh aw env update file.yml --scope repo        # Apply with interactive confirmation
gh aw env update file.yml --scope ent --enterprise myent --yes  # Skip confirmation
gh aw env update file.yml --scope repo --dry-run  # Preview without applying
```

Example file:

```yaml
default_max_ai_credits: "1000"
default_max_turn_cache_misses: "5"
default_detection_max_ai_credits: "400"
default_max_turns: "12"
default_model_copilot: "gpt-5-mini"
default_model_codex: null   # delete this variable
```

Recognized keys include `default_max_ai_credits`, `default_max_turn_cache_misses`, `default_detection_max_ai_credits`, `default_max_daily_ai_credits`, `default_timeout_minutes`, `default_agent_job_timeout_minutes`, `default_detection_job_timeout_minutes`, `default_max_turns`, `default_detection_model`, `default_utc`, `default_model_copilot`, `default_model_claude`, `default_model_codex`. The compiler resolves model selection as `GH_AW_MODEL_*` → `GH_AW_DEFAULT_MODEL_*` → built-in engine fallback.

---
### `gh aw mcp inspect`

Inspect and analyze MCP server configurations in workflows.

```bash
gh aw mcp inspect <workflow-name>
gh aw mcp inspect <workflow-name> --inspector   # Launch web-based inspector UI
gh aw mcp list                                   # List workflows with MCP servers
```

---
### `gh aw json-schema`

Generate the JSON Schema for `audit`, `logs` JSON output, or cached logs JSONL items.

```bash
gh aw json-schema audit
gh aw json-schema logs
gh aw json-schema logs-jsonl
```

---
