---
title: CLI Commands
description: Complete guide to all available CLI commands for managing agentic workflows with the GitHub CLI extension, including installation, compilation, and execution.
sidebar:
  order: 200
---

The `gh aw` CLI extension enables developers to create, manage, and execute AI-powered workflows directly from the command line. It transforms natural language Markdown files into GitHub Actions.

## Day-one commands

| Command | Description | When to use |
|---------|-------------|-------------|
| [`gh aw init`](#init) | Set up your repository for agentic workflows | Install the dispatcher skill and configure `.gitattributes` |
| [`gh aw doctor`](#doctor) | Run repository and authentication diagnostics | Verifying `gh` auth, repo ownership, or local checkout state before setup work |
| [`gh aw add-wizard`](#add-wizard) | Add workflows with interactive guided setup | Adding a community workflow and want guided prompts for secrets and auth |
| [`gh aw add`](#add) | Add workflows from other repositories (non-interactive) | Scripted or CI-based workflow installation without interactive prompts |
| [`gh aw new`](#new) | Create a new workflow from scratch | Building a custom workflow when no existing template fits |
| [`gh aw compile`](#compile) | Convert markdown to GitHub Actions YAML | After editing a workflow `.md` file to regenerate the `.lock.yml` |
| [`gh aw list`](#list) | Quick listing of all workflows | Checking which workflows are installed in the current repository |
| [`gh aw run`](#run) | Execute workflows immediately in GitHub Actions | Triggering a workflow run from the command line without opening GitHub |
| [`gh aw status`](#status) | Check current state of all workflows | Verifying workflows are enabled and seeing their last run result |
| [`gh aw logs`](#logs) | Download and analyze agentic workflow logs and artifacts | Debugging a past run by inspecting output, tokens used, and artifacts |
| [`gh aw audit`](#audit) | Audit and compare workflow runs | Investigating cost, tool usage, or comparing two runs side-by-side |

> [!TIP]
> New to `gh aw`? Start with the [day-one commands](#day-one-commands). The advanced and enterprise setup is further down the page and can be skipped for most users.

### Timeout flag formats

The `--timeout` flag accepts integer minutes or a Go duration. Bare integers with leading zeros are decimal. Limits and precision depend on the command:

| Command | Accepted value | Default | Example | Meaning of `0` |
|---------|----------------|---------|---------|----------------|
| `audit` | Integer minutes or Go duration | `0` | `--timeout 5m` | No additional deadline |
| `health` | Integer minutes or Go duration | `2m` | `--timeout 5m` | Disables its collection deadline |
| `value` | Positive integer minutes or Go duration | `5m` | `--timeout 10m` | Rejected |
| `connector test` | Integer minutes or Go duration greater than zero and at most `20s` | `20s` | `--timeout 10s` | Rejected |
| `logs episode` | Integer minutes or Go duration | `5m` | `--timeout 10` or `--timeout 10m` | Rejected |
| `logs`, `forecast` | Integer minutes or whole-minute duration | `0` | `--timeout 5` or `--timeout 5m` | No timeout |
| `trial` | Integer minutes or whole-minute duration | `30` | `--timeout 10` or `--timeout 10m` | No timeout |

### Dry-run flag meanings

`--dry-run` is command-specific, not a universal no-write guarantee:

| Command | Behavior |
|---------|----------|
| `compile` | Emits specially configured lock files for development testing; does not dispatch them. |
| `edit` | Validates and prints changed workflow content without writing or compiling. |
| `env otel` | Validates inputs and checks GitHub access without contacting the exporter or changing settings. |
| `fix` | Previews codemods without writing files, even when combined with `--write`. |
| `run` | Previews dispatch without triggering a run; preparation can still compile, enable, or push workflows. |
| `logs` (`--only-dry-run`) | Filters for dry-run workflow runs; does not preview log collection. |

Other commands describe their own preview behavior in their help.

> [!WARNING]
> With `run --dry-run --enable-if-needed`, a disabled workflow is enabled on GitHub even though no run is dispatched. Restoration is attempted after preparation succeeds; an error during preparation can leave it enabled.

## Utility and advanced commands

| Command | Description | When to use |
|---------|-------------|-------------|
| [`gh aw skill`](#skill) | Print the bundled agentic-workflows skill | Loading instructions into an agent without adding repository files |
| [`gh aw parse`](#parse) | Return parsed workflow frontmatter as JSON | Reading authored configuration from a file or stdin without compiling |
| [`gh aw work-queue`](#work-queue) | Experimental Git-backed priority-FIFO work queue with dependencies | Inspecting queue state and operator recovery |

## Installation

Install the GitHub CLI extension:

```bash wrap
gh extension install github/gh-aw
```

### Pinning to a Specific Version

Pin a version for production environments, team consistency, or to avoid breaking changes:

```bash wrap
gh extension install github/gh-aw@v0.1.0          # Pin to release tag
gh extension install github/gh-aw@abc123def456    # Pin to commit SHA
gh aw version                                         # Check current version

# Upgrade pinned version
gh extension remove gh-aw
gh extension install github/gh-aw@v0.2.0
```

### Alternative: Standalone Installer

If extension installation fails, use the standalone installer instead:

```bash wrap
curl -sL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh | bash                # Latest
curl -sL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh | bash -s v0.1.0      # Pinned
```

```powershell wrap
Invoke-WebRequest https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.ps1 -OutFile install-gh-aw.ps1; pwsh -File ./install-gh-aw.ps1          # Latest
Invoke-WebRequest https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.ps1 -OutFile install-gh-aw.ps1; pwsh -File ./install-gh-aw.ps1 v0.1.0  # Pinned
```

This installs to `~/.local/share/gh/extensions/gh-aw/gh-aw` and supports Linux, macOS, FreeBSD, Windows, and Android (Termux), including environments behind corporate firewalls.

The Bash installer requires `sha256sum` or `shasum` and verifies the downloaded binary against the release's `checksums.txt` before executing or installing it. Unavailable, missing, malformed, duplicate, or mismatched checksums abort installation and leave any existing binary unchanged. The explicit `--skip-checksum` option disables this protection; it is never enabled automatically.

> [!WARNING]
> This breaks compatibility with pinned older releases that do not publish `checksums.txt`. Update the pin to a release with checksums. If an older pin is unavoidable, explicitly pass `--skip-checksum`; this disables integrity verification and may allow a corrupted or tampered binary to be executed and installed.

### GitHub Actions Setup Action

In GitHub Actions, use the `setup-cli` action for platform detection and checksum verification:

```yaml wrap
- name: Install gh-aw CLI
  uses: github/gh-aw/actions/setup-cli@main
  with:
    version: v0.37.18
```

See the [setup-cli action README](https://github.com/github/gh-aw/blob/main/actions/setup-cli/README.md) for full details.

## Global Options

| Flag | Description |
|------|-------------|
| `-h`, `--help` | Show help (`gh aw help [command]` for command-specific help) |
| `-v`, `--verbose` | Enable verbose output showing detailed information |
| `--banner` | Display ASCII logo banner with purple GitHub color theme |
| `--version` | Print the current version |
| `--ignore-gh-aw-version` | Skip the `gh_aw_version` compatibility check for this invocation |
| `--update-gh-aw-version[=range]` | Set `gh_aw_version` in `aw.json` to the running version (`current`) or a compatible range supplied with `=` |

For invalid nested command paths, `gh aw` now fails explicitly instead of falling back to parent help output. For example, `gh aw secrets gh --help` returns an unknown-command error rather than reprinting `gh aw secrets` help.

### The `--push` Flag

`gh aw run --push` stages workflow files (including transitive imports), commits them, and pushes before dispatching the workflow. It refuses to proceed when unrelated files are already staged. When changes need committing, `--ref` must match the checked-out branch; `--push` does not switch branches.

For `init`, `update`, and `upgrade`, use `--create-pull-request` instead.

Commands that create pull requests print the full pull request URL to stderr immediately after creation, including in non-verbose and quiet modes, so terminals can display it as a clickable link. The URL remains visible if subsequent local branch cleanup fails.

### Pull request descriptions

`init`, `add`, `add-wizard`, `update`, `upgrade`, `deploy`, and `pr transfer` include a structured summary and a `Generated by gh aw v...` footer in created pull requests. Update and upgrade titles include the gh-aw version used. Their descriptions show the changed-file count, tool version, and matching gh-aw release link up front. Expand the relevant sections to see affected files, source references, dependency pins, compiler versions, and release highlights when available. Upgrade also lists the codemods actually applied.

Release highlights are fenced and labeled as untrusted reference data, not instructions; this boundary is defense in depth, not guaranteed prompt-injection protection. If highlights would exceed GitHub's description limit, including custom messages, rollout markers, and the footer, only the release link is retained. Development builds do not link to a release or fetch highlights. Org and enterprise PR rollouts share one release lookup across worker processes for that run. If release lookup fails, the command warns once per rollout and retains the release link.

Use `--pr-message` to append a custom Markdown message without replacing the generated description. The message appears before the version footer and is passed to each created pull request in `--repo` and `--org` modes. This option does not enable PR creation by itself.

Large summaries group compiler updates and applied codemods, and show up to 50 changed file paths; the full pin-change list is retained. Descriptions that still exceed GitHub's 65,536-character limit are rejected before committing or pushing the PR branch.

```bash wrap
gh aw update --create-pull-request --pr-message "Part of the quarterly automation refresh."
gh aw upgrade --org my-org --create-pull-request --yes --pr-message "Tracking issue: #123."
```

### Pull request auto-merge

`--auto-merge` enables GitHub-native auto-merge on the created pull request. Without this flag, command behavior is unchanged.

| Commands | Options |
|----------|---------|
| `init`, `add`, `update`, `upgrade` | `--auto-merge` requires `--create-pull-request` |
| `add-wizard` | `--create-pull-request` forces pull request delivery instead of asking for confirmation; `--auto-merge` requires this flag |
| `deploy`, `pr transfer` | Always create a pull request, but `--auto-merge` still requires `--create-pull-request` |

`--pr` is a hidden compatibility alias for `--create-pull-request`; use `--create-pull-request` in new commands.

The repository must allow auto-merge and at least one merge method, and the authenticated token must have permission to enable it through the GitHub API. The CLI uses the GraphQL `enablePullRequestAutoMerge` mutation, choosing the repository's `viewerDefaultMergeMethod` when allowed, otherwise an allowed merge method. It does not immediately merge through `gh pr merge`, force a merge, or bypass required checks or reviews.

If auto-merge is disabled, no merge method is allowed, API permissions are insufficient, or GitHub otherwise rejects the request, the command reports the error and pull request URL; the created pull request remains open. In organization mode, `update`, `upgrade`, and `deploy` enable auto-merge independently for each repository and report per-repository failures without preventing attempts for other repositories.

## Commands

Commands are organized by workflow lifecycle: creating, building, testing, monitoring, and managing workflows.

To choose between the setup commands: [`add-wizard`](#add-wizard) is guided and interactive (prompts for engine auth and secrets), [`add`](#add) installs a local, remote, or packaged workflow non-interactively, and [`new`](#new) scaffolds a new workflow template.

### Getting Workflows

#### `skill`

Print the bundled `/agentic-workflows` `SKILL.md` content to standard output without initializing a repository or creating files:

```bash wrap
gh aw skill
```

The command works outside a Git repository, requires no authentication or network access, and uses the file list bundled with the installed CLI version. The skill includes public raw-URL fallback instructions for GitHub API downloads blocked by HTTP 403 or cross-organization SAML authorization.

#### `init`

Initialize a repository for agentic workflows. Configures `.gitattributes` unless `--no-gitattributes` is set, and creates the dispatcher skill at `.github/skills/agentic-workflows/SKILL.md` unless `--no-skill` is set. It removes the legacy `.github/agents/agentic-workflows.md` and `.github/agents/agentic-workflows.agent.md` files for every engine, including when `--no-skill` is set, unless a workflow still references the agent. With `--engine copilot`, it also enables MCP server integration unless `--no-mcp` is set. See [Initializing for non-Copilot engines](#initializing-for-non-copilot-engines).

The deprecated `--no-agent` flag remains accepted but does not prevent legacy agent cleanup.

Initialization can use a token SAML-authorized for a different organization: if the public skill file-list API returns HTTP 403, `init` fetches the list from `raw.githubusercontent.com` without authentication. If that also fails, it warns and uses the bundled list. Creating a pull request still requires authorization for the target repository.

```bash wrap
gh aw init                              # Initialize repository with defaults (non-interactive)
gh aw init --engine claude              # Skip Copilot-specific artifacts
gh aw init --engine copilot --no-mcp    # Skip MCP server integration
gh aw init --no-skill                   # Skip dispatcher skill creation
gh aw init --no-gitattributes           # Skip .gitattributes configuration
gh aw init --codespaces                 # Configure Codespaces for current repo only
gh aw init --codespaces=repo1,repo2     # Configure Codespaces with additional repos
gh aw init --completions                # Install shell completions
gh aw init --create-pull-request        # Initialize and open a pull request
gh aw init --create-pull-request --auto-merge  # Initialize, open a PR, and enable auto-merge
```

**Options:** `--engine/-e`, `--no-mcp`, `--no-skill`, `--no-gitattributes`, `--codespaces`, `--completions`, `--create-pull-request`, `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge))

##### Initializing for non-Copilot engines

With `--engine claude`, `--engine codex`, `--engine gemini`, `--engine pi`, or `--engine agy` (experimental), `init` still performs the engine-independent setup and only skips the Copilot-specific artifacts:

| Artifact | Explicit `--engine copilot` | Default or other engines | Notes |
|---|:---:|:---:|---|
| `.gitattributes` entries for compiled `.lock.yml` files | ✅ | ✅ | Created for every engine unless `--no-gitattributes` is set |
| Dispatcher skill `.github/skills/agentic-workflows/SKILL.md` | ✅ | ✅ | See [using the dispatcher skill](/gh-aw/reference/custom-agent-for-aw/) |
| Legacy Agentic Workflows custom agent | Removed | Removed | Use the dispatcher skill |
| MCP wiring: `.github/mcp.json` and `.github/workflows/copilot-setup-steps.yml` | ✅ | ❌ | Use `--no-mcp` to skip or [configure the MCP server manually](/gh-aw/reference/gh-aw-as-mcp-server/) |

After `init`, the remaining steps are the same for every engine: pick the engine in workflow frontmatter (`engine: claude`, `engine: codex`, `engine: gemini`, `engine: pi`, `engine: agy`) and configure that engine's authentication secret. See [AI Engines](/gh-aw/reference/engines/) and [Authentication](/gh-aw/reference/auth/).

The engine chosen at `init` time does not restrict workflows: every workflow selects its own engine in frontmatter, and example workflows written for one engine can be adapted to another by changing `engine:` and its authentication secret.

#### `add-wizard`

Add a workflow with interactive guided setup. Checks requirements, adds the markdown file, and generates the compiled YAML. Prompts for missing API keys and secrets. For remote workflows, this command follows frontmatter [`redirect`](/gh-aw/reference/frontmatter/#redirect-redirect) declarations before installation.

Before the final pull request confirmation, the wizard optionally offers to add repository support files for using coding agents to author, debug, update, and audit agentic workflows. The prompt is skipped when those support files are already configured. Declining adds only the selected workflow files.

`--create-pull-request` forces pull request delivery but does not make the wizard non-interactive. With `--auto-merge`, GitHub-native auto-merge is enabled; the wizard's review and merge-confirmation loop still runs before post-merge secret setup, bootstrap, and status steps.

```bash wrap
gh aw add-wizard githubnext/agentics/ci-doctor           # Interactive setup
gh aw add-wizard https://github.com/org/repo/blob/main/workflows/my-workflow.md
gh aw add-wizard https://example.com/workflows/my-workflow.json   # Arbitrary URL (JSON workflow)
gh aw add-wizard githubnext/agentics/ci-doctor --no-secret  # Skip secret prompt
gh aw add-wizard githubnext/agentics/ci-doctor --create-pull-request --auto-merge  # Force PR delivery and enable auto-merge
```

**Options:** `--no-secret`, `--dir/-d`, `--engine/-e`, `--gh-aw-ref`, `--no-gitattributes`, `--no-stop-after`, `--stop-after`, `--append`, `--no-security-scanner`, `--no-config`, `--create-pull-request` (force PR delivery), `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge))

When the Copilot engine is selected, the wizard prompts the user to choose an authentication method: organization billing via [`permissions.copilot-requests: write`](/gh-aw/reference/auth/#copilot-requests-write-permission) (no PAT required), or a [`COPILOT_GITHUB_TOKEN`](/gh-aw/reference/auth/#copilot_github_token) personal access token (a separate token from the default `GITHUB_TOKEN`, because the agent needs elevated Copilot API access that the ephemeral workflow token does not carry). When `COPILOT_GITHUB_TOKEN` already exists, using it is the default; because GitHub does not expose stored secret values, the user asserts that it is a suitable fine-grained PAT with Copilot Requests permission. The alternative replacement path opens a preconfigured fine-grained PAT creation page, validates the pasted token, and updates the repository secret.

When the Claude engine is selected, the wizard configures [`ANTHROPIC_API_KEY`](/gh-aw/reference/auth/#anthropic_api_key) on the pull request path: it reuses an available repository or organization secret, uploads a key from the local environment, or prompts for a key from Anthropic Console and stores it as a repository secret. Secret setup requires repository write access and is skipped with `--no-secret`. For keyless authentication, configure [Anthropic Workload Identity Federation (WIF)](/gh-aw/reference/auth/#anthropic-workload-identity-federation-wif) separately in `engine.auth`, grant `permissions.id-token: write`, and use `--no-secret` to skip the API-key prompt. `CLAUDE_CODE_OAUTH_TOKEN`, including a token from `claude login`, is not supported; when no API key is available and this environment variable is set, the wizard fails with an error directing the user to `ANTHROPIC_API_KEY` or Anthropic WIF.

#### `add`

Add workflows from the Agentics collection or other repositories to `.github/workflows`. For remote workflows, this command follows frontmatter [`redirect`](/gh-aw/reference/frontmatter/#redirect-redirect) declarations before installation.

```bash wrap
gh aw add githubnext/agentics/ci-doctor           # Add single workflow
gh aw add githubnext/agentics/ci-doctor@v1.0.0   # Add specific version
gh aw add ./my-workflow.md                       # Add a local workflow file
gh aw add ./*.md                                 # Add multiple local workflow files
gh aw add githubnext/agentics/ci-doctor --dir .github/workflows/shared  # Organize in subdirectory
gh aw add githubnext/agentics/ci-doctor --create-pull-request        # Create PR instead of commit
gh aw add githubnext/agentics/ci-doctor --create-pull-request --auto-merge  # Create PR and enable auto-merge
gh aw add https://example.com/workflows/my-workflow.md               # Arbitrary HTTPS URL (markdown)
gh aw add https://example.com/workflows/my-workflow.json             # Arbitrary HTTPS URL (JSON workflow definition)
```

**Options:** `--dir/-d`, `--create-pull-request`, `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge)), `--no-gitattributes`, `--append`, `--no-security-scanner`, `--engine/-e`, `--force/-f`, `--gh-aw-ref`, `--name/-n`, `--no-stop-after`, `--stop-after`

For local workflows, copied `@include` paths must stay within the destination workflow directory. The `--dir` destination must stay within the repository.

Repository-level packages can declare an [`aw.yml` manifest](/gh-aw/reference/aw-yml-package-manifest/) at the repository root or in a nested package folder to define installable files, package `README.md`, schema compatibility, and minimum supported CLI versions.

`add` and `add-wizard` also accept arbitrary `http(s)://` URLs. The fetched response is dispatched by `Content-Type`: `text/markdown` (and `text/x-markdown`) is installed as a raw gh-aw workflow, and `application/json` (or any `*+json` suffix) is converted to a workflow markdown file before installation. Unknown content types produce an actionable error listing the detected type. For non-GitHub hosts, no include/dispatch-workflow dependency resolution is performed, and no GitHub authentication token is sent to the remote server.

##### JSON Workflow Field Mapping

When importing a JSON workflow definition (for example, a payload from the Copilot automation API), the importer translates JSON fields into gh-aw frontmatter and workflow body:

| JSON field | Mapped to | Notes |
|------------|-----------|-------|
| `triggers.interval` | `on:` (fuzzy schedule) | `hourly` → `every 1h`, `daily` → `daily`, `weekly` → `weekly`. A single interval trigger emits the inline shorthand (`on: daily`); the compiler randomizes cron at compile time. |
| `triggers.issues` | `on.issues.types` | A `query` filter has no gh-aw equivalent and emits a per-field warning. |
| `triggers.workflow_run` | `on.workflow_run` (`workflows`, `types`) | A `conclusions` filter emits a per-field warning. |
| `tools` | `tools:` | A 40-entry lookup maps GitHub tool IDs to gh-aw toolsets (`issues`, `pull-requests`, `repos`, etc.). `execute` maps to `bash: "*"` (with a review warning); `web_search` maps to `web-search:`. Built-in read/edit/search tools are silently skipped. Unrecognized tools emit a per-tool warning. |
| `permissions` | `permissions:` | Passed through unchanged. |
| `prompt` | Workflow body | Used when an `instructions` field is absent. |

Unrecognized fields are preserved as commented hints in the generated workflow.

#### `new`

Create a workflow template in `.github/workflows/`, or launch the interactive wizard when no workflow name is provided.

```bash wrap
gh aw new                              # Interactive mode
gh aw new my-custom-workflow           # Create template (.md extension optional)
gh aw new my-workflow --force          # Overwrite if exists
gh aw new my-workflow --engine claude  # Inject engine into frontmatter
```

**Options:** `--force/-f`, `--engine/-e`, `--interactive/-i`

When `--engine` is specified, the engine is injected into the generated frontmatter template:

```yaml wrap
---
permissions:
  contents: read
engine: claude
network: defaults
...
```

#### `secrets`

Manage GitHub Actions secrets and tokens.

##### `secrets set`

Create or update a repository secret (from stdin, flag, or environment variable).

```bash wrap
gh aw secrets set MY_SECRET                                    # From stdin (current repo)
gh aw secrets set MY_SECRET --repo myorg/myrepo                # Specify target repo
gh aw secrets set MY_SECRET --value-from-env MY_TOKEN          # From env var
```

Avoid passing secret values with `--value`: command-line arguments can appear in shell history and process listings. Omit the flag to prompt securely or read from stdin.

**Options:** `--repo/-r`, `--value`, `--value-from-env`, `--api-url`

For Claude workflows, set `ANTHROPIC_API_KEY` or configure [Anthropic WIF](/gh-aw/reference/auth/#anthropic-workload-identity-federation-wif). `CLAUDE_CODE_OAUTH_TOKEN`, including a token from `claude login`, is not supported; the CLI rejects it with an error naming `CLAUDE_CODE_OAUTH_TOKEN` and pointing to these alternatives.

##### `secrets bootstrap`

Analyze workflows to determine required secrets and interactively prompt for missing ones. Auto-detects engines in use and checks which required secrets are already configured.

```bash wrap
gh aw secrets bootstrap                                  # Analyze all workflows and prompt for missing secrets
gh aw secrets bootstrap --engine copilot                 # Check only Copilot secrets
gh aw secrets bootstrap --non-interactive                # Display missing secrets without prompting
```

**Options:** `--engine/-e` (copilot, claude, codex, gemini, pi, agy (experimental)), `--non-interactive`, `--repo/-r`

See [Authentication](/gh-aw/reference/auth/) for details.

#### `doctor`

Run diagnostics to verify CLI authentication and repository setup.

When running inside a GitHub Enterprise checkout and `GH_HOST` is unset, `doctor` auto-detects the host from the git remote. Outside a checkout, run `gh auth login --hostname <host>` to authenticate and set `GH_HOST=<host>` so repository diagnostics target the correct host.

```bash wrap
gh aw doctor
gh aw doctor --json
gh aw doctor --repo github/gh-aw
gh aw doctor --repo github/gh-aw --dir ./gh-aw --require-owner-type org
```

**Options:** `--repo/-r`, `--dir/-d`, `--require-owner-type`, `--json/-j`

Use `--repo` to verify a specific repository exists and inspect the local checkout that should correspond to it. `--require-owner-type` accepts `any`, `user`, or `org` and defaults to `any`; `--dir` and `--require-owner-type` require `--repo`.

Doctor queries the latest stable gh-aw release on GitHub.com with a 15-second timeout and compares semantic versions with the running CLI. `--json` includes a `release` check. Older versions produce upgrade guidance; development builds and failed lookups are reported explicitly. Doctor never upgrades automatically.

Inside a checkout, `compiled_workflows` checks each runnable workflow's lock-file header without reading the full generated YAML. It reports missing locks, older compiler versions, and source/import hash drift separately. Full stale-check also compares prompt body hashes. Missing or malformed metadata, unrecognized compiler versions, and inaccessible imports leave freshness or version **unknown**. Stale, missing, outdated, or unknown results return a nonzero exit status. Update gh-aw before recompiling outdated workflows with `gh aw compile`; intentionally newer or prerelease versions are not automatically downgraded.

Inside a checkout, `doctor` also inspects local workflows, their imports, and Markdown `@include` directives for `safe-outputs.assign-to-agent`. It checks repository secrets and organization secrets available to organization-owned repositories; the organization-secret lookup is skipped for personal-account repositories. It also checks secrets in the workflow's effective environment (`safe-outputs.environment`, or top-level `environment` when no override is set). The configured assignment token is checked, or `GH_AW_AGENT_TOKEN` / `GH_AW_GITHUB_TOKEN` by default. Missing credentials produce a prefilled PAT creation link and a repository secret setup link. GitHub App installation tokens and the default `GITHUB_TOKEN` cannot perform Copilot assignment; creating an App does not resolve this requirement.

Secret presence does not verify its value, token type, expiry, permissions, repository access, organization approval/SSO, or Copilot availability. Known repository secrets remain usable when organization metadata is inaccessible, unless an earlier fallback secret has unknown availability. Dynamic credential expressions, dynamic environments, and inaccessible environment secret metadata are reported as unknown, not as configured: environment secrets can override repository and organization secrets. Missing or unknown credentials return a nonzero exit status; `--json` includes the checks and setup links in `agent_assignments`. Outside a checkout, or when the requested repository has no attached local checkout, workflow credential checks are skipped.

For each assignment workflow, `doctor` also samples up to five completed runs created in the past seven days. It inspects the latest run attempt's assignment handler job logs for reported assignments, already-assigned targets, credential-like diagnostics, and other assignment failures. Credential-like log diagnostics are **unknown**, not proof of invalid credentials: workflow code can emit matching text, and a failed run conclusion does not corroborate credential validity. A successful run conclusion or zero exported errors does not establish assignment success: `ignore-if-error` can suppress authentication failures. Detected assignment failures and unknown evidence return a nonzero exit status and include run links and credential setup guidance, even when the secret exists.

Run evidence is historical and does not prove that the current credential still works or is still broken. No-op, staged, skipped, and filtered operations are not counted as new assignments. Unavailable logs, unsupported log formats, incomplete metadata, and API errors are reported as unknown or inconclusive rather than success. Inspection is bounded to 40 API requests and 90 seconds across all assignment workflows. `--json` exposes the sample window, limits, per-run evidence, and coverage errors in each workflow's `recent_runs`; raw logs are never included.

Doctor also uses the AW/Actions expression ASTs to discover custom token secret references in workflow configuration and resolved imports. This includes `github-token` fields, token/PAT environment bindings and named token secrets, all named alternatives in fallback expressions, and the default assignment token references. Quoted reference-like text, YAML comments, and the runner-provided `GITHUB_TOKEN` are excluded.

For example, moving a plugin's `github-token` into an imported plugin declaration keeps the same secret name in the report. Doctor lists each name once per workflow. Static discovery identifies references, not which credential a plugin checkout will use or whether it works.

`--json` adds a `token_validations` list with discovered names, repository/organization/environment secret availability, and bounded existing-run credential evidence. A secret available in one environment is not necessarily available in every consuming job. Missing fallback alternatives do not necessarily mean a required credential is missing. Dynamic secret names cannot be enumerated.

Custom-token run inspection has its own shared 40-request and 90-second budget, with a streamed 1 MiB log limit per run across all inspected jobs; truncated inspection is **unknown**. Failed jobs take priority over successful jobs, with known assignment handlers first among otherwise equal jobs. It reuses health's failure inventory parsing and failure-first prioritization, listing at most two pages of failed runs from the past seven days and inspecting one representative per workflow. Workflows without listed failures still sample their latest completed run, so suppressed credential-like diagnostics in green runs can be detected. Available custom credentials take precedence over optional built-in fallbacks among otherwise equal candidates. Assignment diagnostics are reused when available, without promoting them to credential errors. All log-based credential diagnostics are reported as **unknown**, since workflow code can emit matching log text; raw logs and token values are never included. Historical failures do not identify every listed token as invalid, and absent failure evidence leaves validity **unverified**. Incomplete metadata, failure inventory, or run coverage is **unknown** and returns a nonzero exit status. Partial-coverage warnings do not hide already collected run evidence, including weak credential diagnostics found before later job logs exhaust the byte limit.

**User action is required to repair credentials.** An agent must elicit the user to create or replace the implicated token through GitHub's secure Actions secrets UI, with the necessary repository access, permissions, and organization approval/SSO. Never ask for token values in chat or retrieve stored secret values. **Never use the `gh auth login` OAuth token as a workflow credential, run `gh auth token`, or copy CLI credentials into Actions secrets or variables.** Normal CLI authentication can still authorize doctor's metadata and log reads; it is not the credential being validated or stored.

The Go secret-upload and Actions-variable storage paths enforce this separation at runtime: values containing the GitHub OAuth token prefix `gho_` are rejected before encryption or upload, including values from flags, environment variables, stdin, interactive setup, and repository bootstrap. The rejection never includes the token value. This checks supplied plaintext values; it cannot inspect credentials already stored on GitHub.

`doctor --repo` currently accepts `owner/repo` only. To target GitHub Enterprise Server, select the host via `GH_HOST` rather than prefixing the repository with `[HOST/]`.

### Building

#### `fix`

Auto-fix deprecated workflow fields using codemods. Runs in dry-run mode by default; use `--write` to apply changes. `--dry-run` overrides `--write`, and `--dry-run=false` alone does not enable writes.

```bash wrap
gh aw fix                              # Check all workflows (dry-run)
gh aw fix --write                      # Fix all workflows
gh aw fix my-workflow --write          # Fix specific workflow
gh aw fix --list-codemods              # List available codemods
```

**Options:** `--dir/-d`, `--disable-codemod`, `--list-codemods`, `--write`, `--dry-run`

Without `--write`, no files are modified. With `--write`, `fix` writes the updated
workflow files, deletes the deprecated `.github/aw/schemas/agentic-workflow.json` and
obsolete template files under `pkg/cli/templates/` when present, and removes known
legacy agent files and `.github/aw/upgrade-agentic-workflow.md`. It removes
`.github/agents/agentic-workflows.md` and `.github/agents/agentic-workflows.agent.md`
even if the repository has no workflows, unless a workflow still references the agent. Remove
`engine.agent: agentic-workflows` and legacy agent imports, use the dispatcher skill, and recompile workflows before
retrying cleanup. It also refreshes
`.github/skills/agentic-workflows/SKILL.md` when it differs from the bundled
template. The cleanup and skill refresh are skipped when instruction-file updates
are disabled.

Use `--disable-codemod` (repeatable) to skip specific codemod IDs by name. Unlike the `--no-X` flags used elsewhere in the CLI (which toggle boolean options), `--disable-codemod` takes a codemod ID as its value and can be specified multiple times, so the `--no-codemod` pattern does not apply here.

Available codemods include:

- `expires-integer-to-string` — converts bare integer `expires` values (e.g., `expires: 7`) to the preferred day-string format (e.g., `expires: 7d`) in all `safe-outputs` blocks.
- `steps-run-secrets-to-env` — rewrites **all** `${{ ... }}` expressions in step `run:` commands to `$VARNAME` references (or `$env:VARNAME` for PowerShell steps) and adds step-level `env` bindings. Secrets, `env.*`, and `github.token` use stable legacy names; all other expressions receive `EXPR_*` names. Required for strict-mode compliance.
- `engine-env-secrets-to-engine-config` — removes secret-bearing entries from `engine.env` that are unsafe under strict mode, preserving required engine credential keys.
- `pull-request-target-restrict-roles` — removes `read` and `all` from `on.roles` for strict `pull_request_target` workflows. Other listed roles are retained; when none remain, the codemod uses `[admin, maintainer, write]`.
- `pull-request-target-guided-error` — reports remaining unsafe checkouts or admission roles after automatic fixes. The existing `pull-request-target-checkout-false` codemod still disables checkout only in eligible workflows without configured checkout mappings/lists or detected checkout commands.

Remaining `pull_request_target` risks require a manual choice: switch to `pull_request` after reviewing permission and secret requirements, disable unnecessary checkout, configure a trusted checkout, or restrict admission roles. `on.pull_request_target.acknowledge-risk: true` suppresses only the trigger-risk warning; it does not bypass checkout or role restrictions and is never added automatically. A guided error prevents all edits to that workflow from being written, even with `--write`; resolve its manual blockers and rerun `fix`. These checks inspect authored configuration; run `gh aw compile --strict` to validate the resolved workflow, including imports.

Run `gh aw fix --list-codemods` to see all available codemods.

#### `format`

Apply all available codemods and normalize YAML frontmatter. Formatting uses two-space indentation and deterministic field ordering while retaining comments and Markdown content. If no workflow is specified, all Markdown files in `.github/workflows` are formatted. Changes are written in place by default and may scaffold a shared Serena workflow. Use `--dry-run` to list affected files and codemods without writing files; it does not show a diff.

```bash wrap
gh aw format                           # Format all workflows
gh aw format my-workflow               # Format specific workflow
gh aw format --dry-run                 # Preview affected files and codemods
gh aw format --dir custom/workflows    # Format a different directory
```

**Options:** `--dir/-d`, `--dry-run`

#### `edit`

Edit schema-validated workflow frontmatter and recompile the generated file. Changes are validated before writing.

This command is experimental. Frontmatter is re-serialized whenever it changes, so YAML comments, key ordering, and quoting styles are not preserved. Edits that change nothing leave the workflow untouched.

```bash wrap
gh aw edit repo-assist "max-turns: 20"
gh aw edit repo-assist --schedule "every 6h"
gh aw edit repo-assist --set model=small --unset engine.model
gh aw edit repo-assist --add-import shared/common.md
gh aw edit repo-assist --add-skill shared/review
```

The workflow argument accepts a workflow name, a Markdown filename, or a path. Workflows managed by a `source:` declaration can be edited locally, and future updates merge in those local changes by default.

**Options:** `--set`, `--unset`, `--add`, `--remove`, `--add-import`, `--remove-import`, `--add-skill`, `--remove-skill`, `--schedule`, `--dry-run`, `--dir/-d`

The optional positional assignment uses `path: value`. The repeatable `--set`, `--add`, and `--remove` flags use `path=value`, such as `--set engine.model=small`; `--unset` takes a path without a value. Use `--schedule off` to remove an existing schedule.

#### `compile`

Compile Markdown workflows to GitHub Actions YAML. Remote imports cached in `.github/aw/imports/`.

```bash wrap
gh aw compile                              # Compile all workflows
gh aw compile my-workflow                  # Compile specific workflow
gh aw compile --watch                      # Auto-recompile on changes
gh aw compile --validate --strict          # Schema + strict mode validation
gh aw compile --fix                        # Run fix before compilation
gh aw compile --zizmor                     # Security scan (warnings)
gh aw compile --strict --zizmor            # Security scan (fails on findings)
gh aw compile --grant                      # License scan container images
gh aw compile --yamllint                   # Lint generated YAML output
gh aw compile --dependabot                 # Generate dependency manifests
gh aw compile --actions-lock               # Update the standard Actions dependency lockfile
gh aw compile --sbom                       # Emit a CycloneDX workflow inventory
gh aw compile --purge                      # Remove orphaned .lock.yml files
```

Scanners use pinned Docker images by default. To explicitly trust compatible local binaries on `PATH`, set `GH_AW_TRUST_LOCAL_SCANNERS=true` in the environment running `gh aw compile`. For `--zizmor` and `--poutine`, versions are checked with `zizmor --version` or `poutine version --disable-version-check`; a missing, outdated, or unrecognized binary falls back to the pinned Docker image. Other Docker-based checks still require Docker.

If the repository root contains an [`aw.yml` manifest](/gh-aw/reference/aw-yml-package-manifest/), `gh aw compile` validates it before compiling workflows.

Unlike `gh aw upgrade`, `gh aw compile` does not run codemods unless you pass `--fix`.

**Options:** `--action-mode`, `--action-tag`, `--actionlint`, `--actions-lock`, `--actions-repo`, `--allow-action-refs`, `--allow-experimental`, `--approve`, `--dependabot`, `--dry-run`, `--dir/-d`, `--engine/-e`, `--environment`, `--fail-fast`, `--fix`, `--force/-f`, `--force-refresh-action-pins`, `--force-refresh-container-pins`, `--gh-aw-ref`, `--ghes`, `--grant`, `--grype`, `--json/-j`, `--logical-repo/-l`, `--models`, `--no-check-update`, `--no-emit`, `--no-lint`, `--no-logo`, `--poutine`, `--purge`, `--refresh-stop-time`, `--require-self-hosted-runners`, `--runner-guard`, `--sbom`, `--schedule-seed`, `--shellcheck`, `--show-all`, `--staged`, `--stats`, `--strict`, `--syft`, `--trial`, `--validate`, `--validate-images`, `--watch/-w`, `--workers`, `--yamllint`, `--zizmor`

**`--workers <n>` flag:** `gh aw compile` and `gh aw compile --dir <path>` compile workflows in parallel by default. Omit the flag or use `0` to use Go's `GOMAXPROCS`. Use `--workers 4` to compile at most four files at once or `--workers 1` for sequential compilation. Negative values are invalid. Explicit file arguments, single files, watch mode, MCP progress reporting, and `--force-refresh-action-pins` stay sequential.

**`--actions-lock` flag:** After successful compilation and companion workflow generation, run `gh actions-lock --no-narrow` from the repository root to update `.github/workflows/actions.lock`. The extension scans all workflows in its default directory, even when compiling specific files or using `--dir`. `--no-narrow` preserves SHA-pinned action references. Install the extension separately with `gh extension install github/gh-actions-lock`; compilation never installs it. Extension failures fail the command without rolling back compiled files. Extension output goes to stderr, preserving `--json` output on stdout. Cannot be combined with `--no-emit`, `--read-only` (a supported flag hidden from help), `--watch`, or `--dry-run`: the extension performs repository-wide post-processing beyond emitted compiler files. This integration does not replace `.github/aw/actions-lock.json` or change existing pin resolution.

The extension inherits the environment through the standard GitHub CLI helper, including `GH_HOST`, `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `GH_ACTIONS_LOCK_GITHUB_COM_TOKEN`, `GH_CONFIG_DIR`, and certificate settings. When `GH_HOST` is unset, the host detected from the origin remote is forwarded. Existing `GH_TOKEN` precedence and `GITHUB_TOKEN` fallback are preserved. Host support depends on the installed extension.

**`--no-lint` flag:** Disable default built-in Actions/AW AST linting. By default, compilation checks the generated execution graph and authored source before emitting a lock file, including with `--no-emit`, and fails on lint errors. This flag does not disable existing compiler validation or opt-in external scanners and cannot be combined with `--dry-run`. The compile MCP input is `skip_lint`. Native Actions YAML and downstream dispatch targets require a separate `gh aw lint` invocation.

`add`, `update`, and `validate` also run built-in lint whenever they recompile workflows. Only `compile` exposes `--no-lint`; fix the reported findings before using other recompiling commands.

To migrate existing workflows, run `gh aw compile --no-emit`, fix findings in the authored source, then rerun the original command. `--no-lint` is a per-compilation escape hatch, not a persistent setting for other commands.

Compile-time lint is Actions/AW AST-only and does not require a native JavaScript parser. Run standalone `gh aw lint --javascript-module <module-path>` for deeper authored JavaScript driver and custom-grader checks. Missing-parser coverage warnings remain advisory and do not block compiler dry-run; successful compilation does not establish complete JavaScript analysis.

**`--no-logo` flag:** Omit the ASCII logo from generated workflow headers without removing metadata or regeneration instructions. To persist this setting for all compiles, including upgrades, set [`"lock_file_logo": false` in `.github/workflows/aw.json`](/gh-aw/reference/compilation-process/#repository-configuration-awjson). Either opt-out disables the logo; `--banner` only controls terminal output.

**`--dry-run` flag:** Compile with strict source validation, staged safe outputs, shellcheck, and model checks. Existing and added medium-or-higher or unclassified scanner findings fail; baseline counts remain available for comparison. Low-severity findings and zizmor's `secrets-outside-env` rule do not fail the gate. Docker-based image validation and scanners are opt-in; native shellcheck provides required run-step linting without Docker. Missing required checks or model inventory block compilation. Compiler-managed GitHub mutations and authored custom jobs are disabled. Custom jobs and custom safe-output jobs become credential-free placeholders, including reusable calls with inherited secrets. Workflow `steps` and `post-steps` are accepted but their code and credentials are omitted from the emitted lock, so they cannot execute when that lock is separately dispatched. Omitted setup and cleanup reduce live-test coverage; dry-run locks still execute the agent and compiler-owned steps when dispatched under separate authorization. `pre-steps`, `pre-agent-steps`, `on.steps`, custom MCP servers, `mcp-scripts`, custom safe-output scripts, and authored OIDC permissions are rejected, including imported declarations. Remove unsupported declarations in a separate diagnostic workflow. Emitted locks remove telemetry environment variables and automatic OTLP authentication. Agent shell commands, custom engine execution, custom credentials, and hosted identities still require review; dry-run is not a hosted sandbox. Explicitly disabling a required check is rejected; `--no-emit`, `--watch`, `--approve`, and `--allow-action-refs` are incompatible. This flag does not upload or execute workflows and is distinct from `--action-mode dev`. The compile MCP input is `dry_run`; `validate_images: true` opts into required image validation. See [Development Testing Mode](/gh-aw/reference/compilation-process/#development-testing-mode).

Dry-run locks also omit daily credit accounting, retain existing per-run caps or promote configured/imported daily limits, and add manual dispatch restricted to maintainer/admin actors without bot exemptions. `DEBUG=workflow:compiler_development,cli:compile_development` reports mutations without configuration values.

**`--environment NAME` flag:** Replace the environment on every compiled job, including approval and custom jobs. The name must be literal, non-blank, at most 255 characters, and contain no control characters or GitHub Actions expressions. Reusable-workflow caller jobs cause an error because GitHub Actions forbids an environment on them. Environment overrides do not isolate authorized repository/organization/enterprise secrets or grant execution permission; review replacement approval protections before testing.

**`--gh-aw-ref` flag:** Convenience alias for `--action-mode release --action-tag <ref>`. Accepts a branch name, tag, or commit SHA targeting the `github/gh-aw` repository. Branch and tag names are resolved to their full commit SHA at compile time, so the baked-in reference is immutable and reproducible. Useful for E2E-testing workflows compiled against a specific gh-aw revision.

**`--models` flag:** Refreshes the observed model inventory using the same data sources as `gh aw models`, then warns when `models.allowed`, `models.blocked`, or `engine.models` references an unknown model. Built-in and workflow model aliases are accepted. If no observed model data is available, the check is skipped.

**`--approve` flag:** When compiling a workflow that already has a lock file, the compiler enforces *safe update mode* — any newly added secrets or custom actions not present in the previous manifest require explicit approval. Pass `--approve` to accept these changes and regenerate the manifest baseline. On first compile (no existing lock file), enforcement is skipped automatically and `--approve` is not needed.

**Error Reporting:** Displays detailed error messages with file paths, line numbers, column positions, and contextual code snippets.

**JSON Output (`--json`):** Emits an array of `ValidationResult` objects. Each result includes a `labels` field listing all repository labels referenced in safe-outputs (`create-issue.labels`, `create-discussion.labels`, `create-pull-request.labels`, `add-labels.allowed`). Use `--json --no-emit` to collect label references without writing compiled files.

With `--dry-run`, actionable workflow warnings invalidate only the affected workflow. Low-severity and built-in experimental-feature notices are nonblocking and remain visible; `--allow-experimental` additionally records explicit acknowledgement in `accepted_experimental_warnings`. Validation errors, unclassified compiler warnings, and scanner execution/parsing failures remain fatal. The JSON summary reports each scanner's baseline, existing, added, and ignored finding counts. Compiler/scanner diagnostics that cannot be attributed to one workflow appear as separate results with `scope: "batch"`; their `workflow` field identifies the diagnostic source rather than a workflow path. Any invalid result fails development compilation, even when individual workflows remain valid.

**Dependabot Integration (`--dependabot`):** Generates dependency manifests and `.github/dependabot.yml` by analyzing runtime tools across all workflows. See [Dependabot Support reference](/gh-aw/reference/dependabot/).

**CycloneDX inventory (`--sbom`):** Emits a deterministic `.lock.cdx.json` companion
for each compiled workflow, bound to its lock-file SHA-256 and workflow body hash.
No companion is emitted by default or with `--no-emit`. See
[workflow inventories](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories)
for dependency coverage, unresolved entries, and validation behavior. This is
separate from `--syft`, which scans container contents.

**Strict Mode (`--strict`):** Enforces security best practices: no write permissions (use [safe-outputs](/gh-aw/reference/safe-outputs/)), explicit `network` config, no wildcard domains, pinned actions, no deprecated fields. See [Strict Mode reference](/gh-aw/reference/frontmatter/#strict-mode-strict).

**Security and Compliance Scanners:**
- **`--syft`:** Generates a Software Bill of Materials (SBOM) for container images referenced in compiled workflows using the Syft scanner.
- **`--grype`:** Scans container images referenced in compiled workflows for known vulnerabilities using the Grype vulnerability scanner. When a `.grype.yaml` file exists at the repository root it is mounted into the scanner and passed to grype via `--config`, so repository-level ignore rules (documented risk acceptances for findings with no upstream fix) are applied.
- **`--runner-guard`:** Runs taint analysis on compiled workflows to detect unsafe data flows from untrusted inputs to sensitive runner operations.

Grype reports each image as planned, then completed with a finding count or failed, using the pinned image reference when available. A completed scan with zero findings confirms that the image was scanned; a failed or missing completion leaves coverage incomplete. Empty or malformed JSON and missing or null `matches` arrays are scan failures, not zero-finding results. Scan failures produce warnings in normal compilation and errors with `--strict`; development compilation with `--dry-run` also treats scanner execution or parsing failures as fatal.

**Shared Workflows:** Workflows without an `on` field are detected as shared components. Validated with relaxed schema and skip compilation. See [Imports reference](/gh-aw/reference/imports/).

#### `validate`

Validate agentic workflows by running the compiler with all linters enabled, without generating lock files. Equivalent to `gh aw compile --validate --no-emit --zizmor --actionlint --poutine`.

```bash wrap
gh aw validate                              # Validate all workflows
gh aw validate my-workflow                  # Validate specific workflow
gh aw validate my-workflow daily            # Validate multiple workflows
gh aw validate --json                       # Output results in JSON format
gh aw validate --strict                     # Enforce strict mode validation
gh aw validate --fail-fast                  # Stop at the first error
gh aw validate --dir custom/workflows       # Validate from custom directory
gh aw validate --engine copilot             # Override AI engine
```

**Options:** `--allow-action-refs`, `--authorization-actions-workflow`, `--authorization-commit`, `--authorization-policy`, `--authorization-policy-sha256`, `--authorization-repository`, `--authorization-repository-id`, `--dir/-d`, `--engine/-e`, `--fail-fast`, `--json/-j`, `--no-check-update`, `--stats`, `--strict`, `--validate-images`

In ordinary validation, built-in Actions/AW AST lint, external linters (`zizmor`, `actionlint`, `poutine`), `--validate`, and `--no-emit` are always-on defaults and cannot be disabled. Accepts the same workflow ID format as `compile`.

With `--authorization-policy PATH`, the command instead checks the complete immutable candidate snapshot against an externally protected authorization baseline. It resolves eligible output routes and regenerates locks in memory for byte-for-byte comparison, without executing candidate code, contacting an authority, or emitting lock files. This mode requires the complete `.github/workflows` inventory; workflow IDs and compilation or scope overrides are rejected.

| Authorization option | Meaning |
|---|---|
| `--authorization-policy PATH` | Select the protected baseline file and authorization verification mode. |
| `--authorization-policy-sha256 DIGEST` | Check the baseline against a SHA-256 digest pinned by the trusted checker. |
| `--authorization-repository-id ID` | Required platform repository ID verified by the trusted checker; must match the baseline. |
| `--authorization-repository OWNER/REPO` | Supply verified repository context for reproducible repository-scattered schedules. |
| `--authorization-commit SHA` | Select a full immutable candidate commit ID; defaults to `HEAD`. |
| `--authorization-actions-workflow PATH` | Approve a handwritten Actions workflow path outside gh-aw authorization coverage; repeat for additional paths. |

`--json` returns a versioned report with status `compliant`, `violations`, or `incomplete`; only `compliant` exits zero. A passing result establishes declared baseline compliance and source-to-lock integrity for the inspected snapshot. Deployment requires independently protected checker inputs and configuration. See [Validate an authorization baseline](/gh-aw/guides/authorization-policy/) for the baseline format, supported dependencies, invocation examples, and enforcement limits.

#### `lint`

Lint AW `.md` or Actions `.yml`/`.yaml` files, including compiled `.lock.yml` files. Rules consume parsed ASTs only; file discovery and parsing belong to the CLI adapter. The command never recompiles workflows. Actionlint runs alongside the built-in rules on YAML inputs only. Use `--rules` to select AST rules and skip actionlint. Neither mode runs `zizmor` or `poutine`.

```bash wrap
gh aw lint                                          # Lint workflows in .github/workflows
gh aw lint .github/workflows/foo.lock.yml           # Lint a specific lock file
gh aw lint .github/workflows/foo.md                 # Check the authored AW AST without compiling
gh aw lint .github/workflows/ci.yml                 # Check a native Actions AST
gh aw lint --dir .github/workflows                  # Lint workflows in a directory
gh aw lint --shellcheck --pyflakes                  # Enable actionlint script integrations
gh aw lint --list-rules                             # List built-in AST rules
gh aw lint --rules secret-leak                      # Check existing workflows for secret disclosures
gh aw lint --rules secret-leak --json               # Emit structured diagnostics
gh aw lint --rules secret-leak --debug --json       # Include incomplete-analysis warnings
gh aw lint --advisories                             # Also check actions against GitHub Security Advisories
```

**Options:** `--dir/-d`, `--shellcheck`, `--pyflakes`, `--rules`, `--list-rules`, `--json/-j`, `--debug`, `--advisories`, `--javascript-module`, `--javascript-mode`, `--javascript-root`, `--javascript-runtime-path`

`--advisories` enables the online [`known-vulnerable-actions`](/gh-aw/reference/workflow-linters/#known-vulnerable-actions) rule, which uses `gh` authentication to query GitHub Security Advisories on github.com. On GHE.com and GitHub Enterprise Server, set `GH_AW_GITHUB_COM_TOKEN` to a github.com token or run `gh auth login --hostname github.com`; `GH_TOKEN` and `GITHUB_TOKEN` hold enterprise credentials there and are not sent to github.com, and these credentials also authenticate action pin resolution. See [GHE.com and GHES credentials](/gh-aw/reference/workflow-linters/#github-enterprise-cloud-with-data-residency-and-github-enterprise-server). `gh aw compile --validate` enables the same check. Lookup failures print a warning and skip the check.

By default, shellcheck and pyflakes integrations are disabled to reduce noise for generated `run:` scripts. Built-in actionlint ignore patterns cover gh-aw-specific extensions such as `job.workflow_*` context properties and the `copilot-requests` permission scope.

`--rules` accepts comma-separated rule IDs; `--rules=` selects all registered rules without actionlint. Unknown IDs fail explicitly. `--json` requires `--rules` and supports the `-j` shorthand; `--shellcheck` and `--pyflakes` apply only to actionlint. In the default mode, both linters run even if one reports errors, and either linter's failure produces a nonzero exit status.

Secret-leak coverage warnings are hidden by default in text and JSON output, unless JavaScript analysis is explicitly enabled. Use `--debug` to include them otherwise. Error findings, analysis failures, and other linters' warnings remain visible. This is a presentation setting: the AST runner retains all coverage diagnostics, and an empty CLI result is not proof of complete analysis.

Directory scans are nonrecursive and prefer an existing `.lock.yml` over its paired `.md` to avoid duplicate diagnostics. They include uncompiled Markdown with frontmatter and native Actions YAML, but skip plain Markdown documentation without frontmatter. Explicit Markdown paths are always accepted. `--list-rules` lists each rule's ID, default severity, supported ASTs, description, and known compiler threat ID (`CTR-*`).

**Migration from actionlint-only linting:** the default now also enforces registered AST rules and may fail on findings that actionlint did not report. Review those findings, or run `actionlint` directly on the generated `.lock.yml` files to retain actionlint-only behavior. `--rules` selects AST rules and skips actionlint; it does not provide an actionlint-only mode.

See [Workflow Linters](/gh-aw/reference/workflow-linters/) for the rule catalog and compiler threat IDs, severity policy, analysis boundaries, optional JavaScript configuration, and performance diagnostics.

### Testing

#### `trial`

Test workflows in private repositories or run directly in a specified repository (`--host-repo`). Results are saved to `trials/`.

```bash wrap
gh aw trial githubnext/agentics/ci-doctor          # Test remote workflow
gh aw trial ./workflow.md --logical-repo owner/repo # Act as different repo
gh aw trial ./workflow.md --host-repo owner/repo   # Run directly in repository
gh aw trial ./workflow.md --dry-run                # Preview without executing
```

**Options:** `--engine/-e`, `--repeat`, `--delete-host-repo-after`, `--logical-repo/-l`, `--clone-repo`, `--trigger-context`, `--host-repo`, `--dry-run`, `--append`, `--auto-merge-prs`, `--no-security-scanner`, `--delete-host-repo-before`, `--json/-j`, `--timeout`, `--yes/-y`

Unlike `run --repo/-r`, `trial` has no `--repo/-r`: `--logical-repo/-l` sets the simulated `github.repository` context, while `--host-repo` selects where the trial actually runs. `--json/-j` is available for trial output.

`--auto-merge-prs` enables auto-merge for pull requests created by the trial workflow. It differs from `--auto-merge`, which applies to a pull request created by commands such as `update`.

`--timeout` sets the execution timeout in minutes (default: `30`; `0` disables the timeout). Both `--timeout 10` and `--timeout 10m` are accepted. Durations must resolve to whole minutes; sub-minute values such as `30s` are rejected.

By default, the host repository is retained after the trial. Specify
`--delete-host-repo-after` to delete it when the trial completes, including an existing
repository supplied with `--host-repo`.

**Secret Handling:** API keys required for the selected engine are automatically checked. If missing from the target repository, they are prompted for interactively and uploaded.

#### `run`

Execute workflows immediately in GitHub Actions. Displays workflow URL for tracking.

```bash wrap
gh aw run workflow                          # Run workflow
gh aw run workflow1 workflow2               # Run multiple workflows
gh aw run workflow --repeat 3               # Run 4 times total (1 initial + 3 repeats)
gh aw run workflow --push                   # Commit, push, and dispatch the workflow
gh aw run workflow --push --ref main        # Commit, push, and dispatch from checked-out main
gh aw run workflow --ref feature/my-change  # Run the branch's compiled workflow content
gh aw run workflow --dry-run                # Preview without triggering workflow runs
gh aw run workflow --json                   # Output triggered workflow results as JSON
```

**Options:** `--repeat`, `--push` (see [--push flag](#the---push-flag)), `--ref`, `--enable-if-needed`, `--json/-j`, `--auto-merge-prs`, `--dry-run`, `--engine/-e`, `--raw-field`, `--repo/-r`, `--approve`

When `--json` is set, a JSON array of triggered workflow results is written to stdout.
`--auto-merge-prs` applies to pull requests created by the workflow, not to a pull request created by the CLI itself.
Each result includes `run_identity`, which is `known` when the dispatch returns a run URL and `unknown` otherwise. For a known identity, `run_id` and `run_url` identify that dispatch; for an unknown identity, those fields are omitted. An unknown identity does not mean dispatch failed. Dry runs and errors also report an unknown identity unless a run was already dispatched. JSON mode does not infer an identity from the latest workflow run; if the identity is unknown, it cannot wait for that run or auto-merge its pull requests. A batch error retains the existing behavior of marking every result as `error`, including any run dispatched before the error. With `--repeat`, each iteration writes a separate JSON array to stdout.

In JSON repeat mode, an error stops further iterations. If a dispatch succeeds but its identity is unknown, the command reports an error and stops rather than starting another iteration without waiting for the dispatched run.

When `--push` is used, automatically recompiles outdated `.lock.yml` files, stages all transitive imports, and triggers workflow run after successful push. Without `--push`, warnings are displayed for missing or outdated lock files.
`--approve` applies to safe-update checks during compilation with `--push`; it has no effect without `--push`. `--dry-run` skips dispatch, but preparation may still compile, enable, or push workflows.

> [!NOTE]
> Codespaces Permissions
> Requires `workflows:write` permission. In Codespaces, either configure custom permissions in `devcontainer.json` ([docs](https://docs.github.com/en/codespaces/managing-your-codespaces/managing-repository-access-for-your-codespaces)) or authenticate manually: `unset GH_TOKEN && gh auth login`

##### Run from a feature branch

`gh aw run workflow --ref feature/my-change` executes the compiled `.github/workflows/workflow.lock.yml` **from the selected branch**, not the default branch's version. The branch or tag must already be pushed and its lock file must declare `workflow_dispatch`. Without `--ref`, local runs use the current branch; `--repo owner/repo` runs use that repository's default branch.

GitHub [requires the workflow file to exist on the default branch](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow) before manual dispatch. `--ref` selects workflow content, not registration. Neither `run` nor `trial --host-repo` provides ephemeral registration, changes the default branch, or bypasses this platform requirement.

For an already registered workflow, compile and push the candidate source, lock file, and dependencies to the feature branch, then select that ref:

```bash
gh aw compile workflow --validate --strict
gh aw run workflow --dry-run --ref feature/my-change  # Preview the dispatch
gh aw run workflow --ref feature/my-change
# From another checkout:
gh aw run workflow --repo owner/repo --ref feature/my-change
```

Compilation alone does not publish files. Local uncommitted changes are not executed. Use `gh aw run --dry-run` to preview the dispatch command before a live test; it does not dispatch, execute the candidate, or make the compiled workflow safe to execute. For a live test with compiler-managed mutations suppressed, compile with `gh aw compile workflow --dry-run`, review and publish that source/lock revision, then dispatch it. This does not suppress arbitrary script effects or credential use.

For a **new workflow**, a maintainer can first merge a reviewed, inert registration file at the **exact same lock-file path** the candidate will use. For example, this is a plain GitHub Actions bootstrap file, not compiler output:

```yaml title=".github/workflows/workflow.lock.yml"
name: Workflow registration only
on:
  workflow_dispatch:
permissions: {}
jobs:
  registration:
    if: ${{ false }}
    runs-on: ubuntu-latest
    steps:
      - run: echo "Registration only"
```

The bootstrap has no automatic trigger, requests no token permissions, references no secrets, and skips its only job. It registers the filename without merging candidate production logic. Keep this bootstrap unchanged on the default branch while the feature branch replaces the same path with its compiled workflow. Dispatch the feature branch explicitly; dispatching the default branch only skips the bootstrap job. Review the candidate before dispatch, retain environment approval and branch protection rules, and grant only the secrets and permissions needed for the test. Registration does not make candidate code trusted.

If even an inert bootstrap cannot be merged, use an isolated trial repository with its own default-branch workflow and test credentials. That does not validate the production repository's secrets, environments, or trigger policy. There is no supported zero-default-branch-change registration mode.

> [!CAUTION]
> A manual run is a `workflow_dispatch` event, not `pull_request_target` (including `closed`). It has no real pull request payload and does not exercise PR-specific conditions or fork trust rules. Guard trigger-specific fields when supporting both events. `--ref` cannot redirect a real `pull_request_target` event to the PR's workflow version. Do not work around this by executing an untrusted PR ref with elevated credentials. Validate event-specific behavior separately in a controlled repository with trusted code and test credentials; full production-trigger validation remains subject to GitHub's platform constraints.

### Monitoring

#### `list`

List workflows with basic information (name, engine, compilation status) without checking GitHub Actions state.

```bash wrap
gh aw list                                  # List all workflows
gh aw list ci-                              # Filter by pattern (case-insensitive)
gh aw list --json                           # Output in JSON format
gh aw list --stale                          # List workflows with stale or missing lock files
gh aw list --label automation               # Filter by label
gh aw list --dir custom/workflows           # List from a local custom directory
gh aw list --repo owner/repo --path .github/workflows  # List from a remote repository
```

**Options:** `--json/-j`, `--label`, `--stale`, `--dir/-d`, `--path`, `--repo/-r`

`--dir` (`-d`) overrides the local workflow directory and applies only when `--repo` is not set. `--path` specifies the workflow directory in a remote repository and is used with `--repo`.

Without `--repo`, `list` enumerates workflows from the local checkout without GitHub API
queries. With `--repo`, it lists workflows from that remote repository; `--path` selects
the remote workflows directory (default: `$GH_AW_WORKFLOWS_DIR` or `.github/workflows`).
The `--stale` filter is local-only. For enabled/disabled state and run information, use
`status` instead.

For local workflows, `compiled` is `Yes` when the source frontmatter matches the generated `.lock.yml`, `No` when the hashes differ, and `N/A` when the lock file is missing. JSON output is a top-level array with one object per workflow and the same values in each object's `compiled` field.

Local JSON entries also include `source` when the workflow declares a nonempty string [`source:` field](/gh-aw/reference/frontmatter/#source-tracking-source). The value preserves the declared upstream path and ref. Missing, empty, or non-string values omit the key. Remote listings do not include source metadata.

Use `--stale` to inspect only stale or missing lock files:

```bash
gh aw list --stale
```

For CI, fail when any lock file is stale or missing:

```bash
gh aw list --json | jq -e 'all(.[]; .compiled == "Yes")'
```

Run the check from the repository root. If it reports workflows, run `gh aw compile <workflow-id>` for each one and commit the regenerated `.lock.yml` files with their sources.

#### `status`

List workflows with state, enabled/disabled status, and labels. With `--ref`, includes latest run status. Use `--json` to inspect the raw `on` data, including schedules.

```bash wrap
gh aw status                                # All workflows
gh aw status --ref main                     # With run info for main branch
gh aw status --label automation             # Filter by label
gh aw status --repo owner/other-repo        # Check different repository
```

**Options:** `--ref`, `--label`, `--json/-j`, `--repo/-r`

#### `logs`

Download and analyze workflow logs and artifacts. By default, only the compact usage
artifact (token usage and run metadata) is downloaded. `--artifacts` replaces this default:
`--artifacts agent` downloads only agent data, and `--artifacts firewall` downloads only
firewall and network data. Use `--artifacts usage,agent` to download both compact usage
and agent data. Results are cached for 10-100x speedup on subsequent runs.

In `--json` output, `runs[].aic` is `null` when AI credit cost is unknown and a
number when recorded, including zero. `runs[].aic_coverage` is `available` or
`unavailable` accordingly. `summary.total_aic` is `null` unless every returned
run has a recorded cost. `summary.aic_coverage` is `available` when all costs
are recorded, `partial` when only some are recorded, and `unavailable` when none
are recorded, including when there are no runs.

```bash wrap
gh aw logs workflow                        # Download logs for workflow
gh aw logs workflow --artifacts agent     # Download only detailed agent data
gh aw logs workflow --artifacts firewall  # Download only firewall and network data
gh aw logs workflow --artifacts usage,agent # Download usage and agent data
gh aw logs -c 10 --start-date -1w         # Filter by count and date
gh aw logs --ref main --parse --json      # With markdown/JSON output for branch
```

With `--json`, the output also includes deterministic lineage data under `.episodes[]` and `.edges[]`. Use these fields to group orchestrated runs into execution episodes instead of reconstructing relationships from `.runs[]` alone.

Episode grouping requires a nonempty `context.episode_id`; runs without it remain in `.runs[]` and overall totals but have no episode rollup or edges. There is no call-ID or metadata-based lineage inference. Episode totals cover selected canonical members only. `recorded_roots[]` preserves recorded root identities, while `representative_run_id` and `representative_workflow` name the selected-data representative. The episode-level `root_run_id` and `primary_workflow` fields are removed; migrate to the representative fields for selected-data identity or `recorded_roots[]` for canonical identity. `coverage` reports `scope: selected_runs`, `status: unknown` or `partial`, reason codes, missing recorded parent run IDs, and collection truncation independently of lineage confidence. No logs selection establishes complete episode coverage. Both compact and verbose JSON retain all canonical episodes. See [episode-level usage](/gh-aw/reference/cost-management/#interpret-episode-level-usage) for field semantics.

`--count` defaults to 10, including with `--start-date` or `--end-date`. A larger date range does not remove that cap. `.continuation` and `.continuations[]` provide continuation parameters when collection is truncated; their absence does not prove that an episode has no unselected ancestors or descendants.

> [!NOTE]
> A downstream warning that a workflow file returned HTTP 404 does not mean `gh aw logs` failed to download the run. The command downloads run artifacts by run ID; workflow source lookup is a separate operation performed by the consumer. GitHub's workflows API can retain entries for deleted or renamed files. Live-inventory consumers should ignore non-active workflows and paths absent from the repository contents listing. Historical consumers should use each JSON run's `repository`, `workflow_path`, and `sha` fields instead of the current default branch, and treat missing source as unavailable metadata rather than a failed log download.

With `--repo [HOST/]OWNER/REPO`, `gh aw logs` looks up jobs and pull requests
in the selected repository, even outside a Git checkout. The selection takes
precedence over `GH_REPO` and the current checkout.

Logs preserve each run's raw GitHub conclusion. `job_count: 0` means the Jobs API
confirmed no jobs for that attempt; an absent `job_count` means unavailable evidence.
Confirmed jobless failures remain visible as `confirmed_no_jobs` clusters, but
are not runtime-audit candidates. They can represent validation failures or
platform-side lifecycle invalidation; missing artifacts alone establishes neither.

An originally queued `pull_request` run is classified with
`exclusion_reason: obsolete_pr` only when its exact attempt has no jobs and the
uniquely associated PR closed after the attempt was queued but before GitHub
finalized it as failed or cancelled. `obsolete_pr` retains the PR number,
closure time, and attempt as evidence. Such runs remain in the raw run list and
`summary.obsolete_pr_runs`, but are excluded from actionable failure clusters
and investigations. Explicit startup-validation conclusions, observed failure
signals, job-backed failures, unavailable API evidence, and closed-event runs
are not classified as obsolete. Association is resolved from the run's exact
commit, even if that PR's head advanced before closure; ambiguous associations
remain unknown.

`summary.executed_runs` and `summary.executed_success_runs` count only completed
runs with confirmed jobs. Use these for executed-run success rates rather than
the raw `total_runs`; unknown evidence and jobless runs are not successes.
`summary.non_execution_runs` counts confirmed jobless runs. No in-job guard can
change GitHub's platform-side conclusion for a run whose jobs never started.

To diagnose an actual download failure, enable the logs API and download debug namespaces:

```bash wrap
DEBUG=cli:logs_github_api,cli:logs_download gh aw logs --verbose --json
```

`logs` accepts both workflow IDs (kebab-case filename without `.md`, for example `ci-failure-doctor`) and display names from frontmatter (for example `CI Failure Doctor`); matching is case-insensitive.

```bash wrap
gh aw logs ci-failure-doctor               # Workflow ID
gh aw logs "ci failure doctor"             # Display name (case-insensitive)
```

`--cache-before` deletes cached `run-{ID}` folders older than a cutoff before downloading. It accepts the same relative and absolute date formats as `--start-date` and `--end-date`; the deprecated hidden alias `--after` still works. The command reads the run creation time from `run_summary.json` when present, otherwise it falls back to the directory modification time.

```bash wrap
gh aw logs --cache-before -1w                        # Evict cache older than 1 week, then download as normal
gh aw logs --cache-before 2024-01-01                 # Evict cache entries before a specific date
gh aw logs my-workflow --cache-before -1mo -c 20     # Evict, then download 20 runs of one workflow
```

`--train` writes `drain3_weights.json` to the logs output directory using downloaded runs. Those weights improve anomaly detection in later `gh aw audit` and `gh aw logs` runs. To embed them as defaults, copy the file to `pkg/agentdrain/data/default_weights.json` and rebuild.

```bash wrap
gh aw logs --train                    # Train on last 10 runs
gh aw logs my-workflow --train -c 50  # Train on up to 50 runs of a specific workflow
```

`--stdin` reads run IDs or URLs from standard input, one per line, instead of discovering runs from the GitHub API. It cannot be combined with a workflow-name positional argument. Date, count, and workflow-name filters are ignored in this mode, but content filters such as `--engine`, `--firewall`, and `--safe-output` still apply. Blank lines and `#` comments are ignored. Bare numeric IDs require `--repo owner/repo`; full run URLs do not.

```bash wrap
echo "1234567890" | gh aw logs --stdin --engine claude
cat run-ids.txt | gh aw logs --stdin --repo owner/repo   # required for bare numeric IDs
gh aw logs --runtime cloud-hypervisor                    # Filter to runs using a specific sandbox agent runtime
```

**Options:** `--additional-grader`, `--after-run-id`, `--artifacts`, `--audit`, `--before-run-id`, `--cache-before`, `--cached-jsonl`, `--count/-c`, `--delivery`, `--drain3-weights`, `--only-dry-run`, `--end-date`, `--engine/-e`, `--episodes`, `--evals`, `--exclude-staged`, `--filtered-integrity`, `--firewall`, `--format`, `--graders`, `--harbor`, `--ignore-workflow-runs`, `--json/-j`, `--last`, `--max-github-api-rate-limit`, `--max-storage`, `--no-dry-run`, `--no-firewall`, `--adoption`, `--adoption-dir`, `--output/-o`, `--parse`, `--prune-older-runs`, `--ref`, `--report-file`, `--repo/-r`, `--retained`, `--runtime`, `--safe-output`, `--start-date`, `--stdin`, `--summary-file`, `--timeout`, `--tool-graph`, `--train`

`logs` defaults `--artifacts` to `usage` for faster, compact downloads. When usage lacks `aw_info.json`, metadata is fetched from the compact `info` artifact before falling back to legacy activation artifacts. The `--last` flag is an alias for `--count/-c`.
`--only-dry-run` selects only dry-run runs; `--no-dry-run` excludes them. These filters are mutually exclusive and work with workflow targets or `--stdin`. The old `--dry-run` name remains available as a deprecated alias for `--only-dry-run`. Older valid metadata without `dry_run` counts as a normal run; missing or malformed `aw_info.json` is excluded when either filter is active. Unified sessions preserve the flag as `workflow.info.data.dryRun`, and audit engine configuration exposes `dry_run`.
When multiple targets run concurrently, `--count` limits the combined number of workflow runs and `--timeout` limits the total wall-clock download time across all targets. `--timeout` accepts integer minutes or whole-minute durations (for example, `--timeout 10` or `--timeout 10m`); the default `0` disables the timeout.
`--retained` refreshes due retained deliveries without discovering or downloading runs. It requires `--adoption` and `--repo`; `--count` limits delivery checks.

`--evals` and `--graders` each pull in a matching artifact set automatically: `--evals` includes results from `evals.jsonl`, `--graders` includes deterministic grader results and their artifacts. `--audit` generates `audit.json` in each downloaded run's cache directory (comparisons use only the runs downloaded in that invocation). `--ignore-workflow-runs` excludes specific run IDs (or `slug/ID` values, where the slug is informational and matching uses the numeric ID) from an otherwise matching set.

When a selected run has `aw_session.jsonl`, `logs` automatically adds a sibling
`aw_session.atif` containing [ATIF-v1.8](https://docs.harborframework.com/agents/atif)
JSON, retaining the original session and reports. This also applies to cached
runs and `--stdin`. Missing sessions are skipped without extra downloads or
ATIF-specific reconstruction; cached summaries alone are not trajectories.
Invalid sessions and export failures return errors.

`--harbor` additionally exports the selected runs as a portable
[Harbor](https://harborframework.com/) evaluation job, using the same ATIF
converter. It requests session, experiment, and recorded grader artifacts without
requiring every run to have grading results. Existing run filters, `--stdin`,
and multi-workflow selection still apply.

```bash wrap
gh aw logs --harbor --output ./harbor-eval
```

The export preserves recorded metadata and grading evidence; by default it does
not execute graders. It never reruns agents, infers task success from GitHub
conclusions, or creates missing rewards. Keep exports private: trajectories and source sessions can
contain prompts, reasoning, and tool payloads. Compatibility is tested against
Harbor **0.25.0** using its native models, CLI, and viewer.

`--additional-grader WORKFLOW:GRADER` selects an enabled built-in or isolated
JavaScript grader from a local workflow. Repeat the flag or separate selectors
with commas. With `--harbor`, additional graders run over the downloaded unified
sessions before serialization. Original scores retain `gh-aw.<id>` reward keys;
additional numeric pass/fail results use `gh-aw.regraded.<id>`. Conflicting keys
are rejected, not overwritten. Each trial's `gh-aw/regrading.json` retains
additional results, failure states, and provenance separately from the original
evidence. Missing evidence never becomes a zero or a successful reward.

The `graders` artifact set includes conclusion's built-in results in `usage`
and the optional combined `graders` artifact from the separate custom-grader job,
with workflow-call-prefixed and historical agent artifacts supported.

`--max-storage` bounds total logs cache size in MB after pruning non-essential data. It defaults to 1024 MB (1 GB); `--max-storage 0` disables the limit. Concurrent in-flight downloads can temporarily exceed this soft budget. `--prune-older-runs` additionally removes the oldest completed runs when that pruning alone can't satisfy `--max-storage`. `--max-github-api-rate-limit` pauses (single target) or stops (multiple targets) further downloads once the given number of core API requests have been used — pass a positive value for an absolute budget or a negative value to reserve that many requests from the current rate limit. `--drain3-weights` points `--train` at an existing `drain3_weights.json` to seed pattern training instead of starting from scratch.

`--format jsonl` streams newline-delimited JSON to stdout for discovery, multiple workflow targets, and `--stdin`. Each line is a complete JSON object with a `type` discriminator:

| `type` | Payload |
|---|---|
| `progress` | `stage`: `started`, `fetching`, `discovered`, `downloaded`, `skipped`, or `failed`. Available context includes `repository`, `workflow`, `run_id`, `cached`, `count` (runs in this discovery batch), and `message`. |
| `run` | `run`: a processed run in the same shape as an entry in `--json`'s `runs` array, including cache hits. Emitted during collection, before the batch finishes. |
| `warning` | `message`: a workflow target failed while other targets could still be collected. |
| `summary` | `data`: the final `--json` report, including runs, aggregates, delivery, adoption, warnings, and continuation cursors. This is the authoritative report; streamed run records do not yet include cross-run analysis or live adoption. |
| `complete` | Collection and finalization succeeded. The summary can still describe partial collection due to count, timeout, or resource limits. |
| `error` | `message`: collection or finalization failed; the command exits unsuccessfully. |

Events are written without output buffering. Concurrent targets can interleave events; within each target, accepted runs preserve discovery order. Human diagnostics remain on stderr, so consumers should parse stdout without merging streams. Successful collections with empty results still emit a summary and `complete` event. Failed collections emit an `error` event and may omit the summary, including when every workflow target fails. Use `-v` for full run/report fields, as with `--json`. `--format jsonl` cannot be combined with `--json` or `--report-file`. Argument-validation errors occur before streaming starts; interrupted processes or broken output pipes may not emit a terminal event.

```bash
gh aw logs --format jsonl | jq --unbuffered 'select(.type == "run") | .run'
```

`--cached-jsonl` is independent of streaming stdout: it reuses compatible, schema-versioned run records and workflow-run discovery responses. It writes exactly one JSON value per line, appending every complete `gh run list` payload before downloading artifacts and available GitHub API rate-limit reports after collection. Each enriched `run` record includes job execution data, sanitized MCP tool-call metadata, and available engine, model, runtime, and component versions for downstream dashboards. Raw tool errors, arguments, responses, and artifact bodies are excluded. Discovered runs therefore remain available when a timeout or API limit interrupts processing. Records from incompatible schema versions are ignored. Use `gh aw json-schema logs-jsonl` to generate the schema for newly written cached JSON Lines items (not the stdout event stream). Existing caches may also contain compatible older-version items.

Each safe-output entity recorded for a run (the same provider-neutral records surfaced in `usage/activity/summary.json`) is also appended as its own `safe_output_item` line immediately after the `run` record, carrying a `run_id` correlating it back to the run plus the entity's type, provider, durable ID, human-readable identifier, URL, and target/state metadata. These per-entity lines are informational projections of the `run` record's `safe_outputs` array and are ignored by the in-memory run cache used to skip already-downloaded runs.

Pass a trailing wildcard prefix such as `--cached-jsonl 'logs-*'` to load all matching `logs-*.jsonl` files as the starting cache and write newly downloaded data to a unique `logs-<unix-time>-<random>.jsonl` file. With `--start-date` or `--end-date`, wildcard cache files containing exclusively dated run records outside the requested range are deleted.

##### `logs episode <run-id-or-url>`

Retrieve a canonical episode starting from a recorded run. The command visits
recorded parents and roots, then scans the allowed repositories for runs sharing
the seed's `context.episode_id`. It does not infer membership from workflow names,
revisions, or event types.

```bash wrap
gh aw logs episode 1234567890 --repo owner/repo \
  --allow-repo owner/downstream --start-date -2d \
  --max-runs 100 --max-api-requests 500 --timeout 5m --json > episode.json
```

| Option | Default | Bound |
|--------|---------|-------|
| `--repo/-r` | Repository in the seed URL | Required for numeric run IDs; accepts `[HOST/]owner/repo`. |
| `--allow-repo` | None | Additional `owner/repo` repositories on the seed host; repeatable. Recorded metadata cannot expand this allowlist. |
| `--start-date`, `--end-date` | Seven days ago, now | Candidate creation-time window, including explicitly recorded parents and roots. Accepts dates, RFC3339 timestamps, and relative dates. |
| `--max-runs` | `100` | Distinct candidates examined, including the seed, nonmembers, and failed lookups. |
| `--max-api-requests` | `500` | REST requests initiated by the collector, including metadata, discovery pages, artifact inventories, and archive downloads. Artifact-storage redirect transfers are excluded. |
| `--timeout` | `5m` | Positive collection deadline in integer minutes or as a Go duration. |
| `--output/-o` | `.github/aw/logs` | Compact artifacts, isolated by host, repository, run, attempt, and immutable artifact ID. |
| `--json/-j` | Disabled | Standard logs JSON plus `episode_retrieval` bounds, counters, stop reasons, and evidence gaps. |
| `--delivery` | Disabled | Report safe-output delivery for episode members. |
| `--adoption` | Disabled | Refresh adoption for episode members within the remaining retrieval bounds. |
| `--adoption-dir` | None | Write outcome JSONL observations to this directory. Requires `--adoption`. |
| `--view` | `summary` | Display `summary` or recorded `hops`; JSON includes both views' data. |
| `--refresh` | Disabled | Recollect instead of reading the cached episode snapshot; immutable artifact downloads are still reused. |

Run, request, and timeout bounds must be positive. This subcommand downloads only
compact `info` and `usage` artifacts, with a 64 MiB limit on each archive and its
total extracted contents. Missing seed identity is an error; unavailable
related runs, conflicting identity, excluded repositories, expired artifacts, and
truncated discovery qualify the returned episode coverage. Coverage remains
`selected_runs` with status `unknown` or `partial`, never complete, even after all
pages in the bounded window are exhausted.

The command automatically caches a snapshot for the seed, host, repository
allowlist, dates, and collection bounds beneath `--output`. Repeating the same
query or switching `--view` reads that snapshot without GitHub requests, even
offline. Snapshots remain unchanged until `--refresh`; relative dates such as
`-7d` retain the original snapshot window until refreshed. Changing bounds
collects a separate snapshot. `episode_retrieval.collected_at` records collection
time and `cached` marks reuse; REST counters describe the original collection.

Use `--refresh` to rescan with the same bounds. A larger-bound query also reuses
downloaded immutable artifacts; discovery rescans rather than resuming an
unstable page cursor. GitHub's 1,000-result
limit on filtered run discovery is reported as a gap; narrow the time window
when reached. Unlike `logs --max-github-api-rate-limit`, the request cap applies
to this retrieval, not the account's previously consumed quota.

Each collection records its own artifact inventory and `logs_path`. Later
collections do not delete cached evidence referenced by earlier reports, and
completed local downloads remain usable after remote expiration.

The MCP `logs` tool exposes the same operation through `episode_run`,
`episode_repository`, `allow_repositories`, `max_api_requests`, and `refresh`; `count`
becomes the candidate cap. Workflow-discovery filters cannot be combined with
episode retrieval.

To retrieve an ordinary workflow named `episode`, use `gh aw logs -- episode`.

Use `--view hops` on the same episode command to inspect recorded invocations:

```bash wrap
gh aw logs episode 1234567890 --repo owner/repo --view hops
```

No separate explanation command or JSON input file is needed. The first query
collects and caches the episode; subsequent queries with the same collection
options reuse it. `--json` always returns the standard logs report, described by
`gh aw json-schema logs`, regardless of the selected display view.

The view shows recorded hop IDs, parent-hop and run edges, reusable-workflow
hops sharing one run ID, and missing or conflicting evidence. Costs appear
once per selected run in `run_costs`, not on hops. Missing hop IDs remain
missing; the view does not reconstruct them or claim complete membership.
Logs JSON includes the same data under `episodes[].explanation`, including in
compact and MCP reports.

#### `audit`

Analyze workflow runs with detailed reports. The `audit` command has two modes: a single-run audit (default) and a multi-run analysis.

##### `audit <run-id>`

Analyze a single run with a multi-section report. Accepts run IDs and workflow run, job, or step URLs. Auto-detects Copilot coding agent runs. Job URLs extract that job's logs; step URLs extract that step, otherwise the first failing step.

```bash wrap
gh aw audit 12345678                                   # By run ID in the current repository
gh aw audit https://github.com/owner/repo/actions/runs/123 # By workflow run URL
gh aw audit https://github.com/owner/repo/actions/runs/123/job/456 # By job URL (extracts first failing step)
gh aw audit https://github.com/owner/repo/actions/runs/123/job/456#step:7:1 # By step URL (extracts specific step)
gh aw audit 12345678 --repo owner/repo --parse           # Parse logs to markdown
gh aw audit 12345678 --repo owner/repo                    # Specify repository for bare run ID
gh aw audit 12345678 --repo owner/repo --models           # Detailed same-run model information
```

**`--stdin` flag:** Reads run IDs or URLs from stdin (one per line) instead of positional arguments (mutually exclusive). Blank and `#`-prefixed lines are ignored. Bare numeric IDs use the current repository unless `--repo owner/repo` is provided; full URLs carry their own repository context. If the current repository cannot be detected, provide `--repo` or a run URL.

```bash wrap
echo -e "1234567890\n9876543210" | gh aw audit --stdin # diff mode in the current repository: first is base
cat run-ids.txt | gh aw audit --stdin --repo owner/repo
gh aw audit 1234567890 --repo owner/repo --runtime cloud-hypervisor # Skip run unless sandbox agent runtime matches
```

**Options:** `--adoption`, `--artifacts`, `--delivery`, `--evals`, `--experiment`, `--format`, `--group`, `--json/-j`, `--models`, `--no-baseline`, `--output/-o`, `--parse`, `--repo/-r`, `--runtime`, `--search`, `--search-limit`, `--stdin`, `--timeout`, `--variant`

`--models` adds the run's advertised model catalog, discovery completeness, and supported API endpoints alongside the recorded model selection, routing, and usage. With `--json`, the catalog is in `model_catalog`. Missing, invalid, or incomplete inventory is reported explicitly and does not establish model absence. The flag automatically includes the `agent`, `usage`, and `info` artifact sets when `--artifacts` is narrowed. It requires a single run and cannot be combined with `--group` or job/step URLs.

Single-run audits automatically classify supported dependency-failure signatures, including job- or step-scoped URLs. Group, diff, and detector audits do not collect this evidence. It does not query trackers or package registries; see the [audit reference](/gh-aw/reference/audit/#dependency-failure-evidence) for identity, privacy, and independent tracker-investigation guidance.

`--delivery` adds recorded safe-output delivery evidence; `--adoption` also refreshes supported GitHub decisions. Both require a single full run, not group, diff, job, or step mode. To export JSONL observations, use `gh aw logs --adoption --adoption-dir DIR`. See [Delivery and adoption](/gh-aw/reference/delivery-adoption/) for rules, coverage, and retention.

`--search "query"` retrieves evidence from the run's redacted unified session using local BM25 ranking, without changing audit findings. `--search-limit` bounds returned evidence groups (default: `5`, range: `1–20`). Search requires a single run and cannot be combined with `--group` or job/step URLs. See [Searching session evidence](/gh-aw/reference/audit/#searching-session-evidence) for input limits and automatic repetition grouping.

The `--timeout` flag sets a duration such as `50s` or `5m` (default: `0`, no additional deadline). Timed-out single-run JSON audits exit unsuccessfully and return available metadata or collected analysis with `partial: true`, `complete: false`, and the interrupted `stage`. Incomplete reports are not persisted as complete audit caches.

Bare numeric run IDs use the current repository. The `--repo` flag accepts `owner/repo` to select another repository. Outside a repository, provide `--repo` or a run URL.

The `--artifacts` flag selects which artifact sets to download (default: `all`, unlike `gh aw logs`, which defaults to `usage`). Valid sets include `activation`, `agent`, `all`, `detection`, `evals`, `experiment`, `firewall`, `github-api`, `graders`, `info`, `mcp`, `delivery`, `usage`, and `work-queue`. The `work-queue` set downloads queue snapshots, worker finish intents, and workflow logs for coordinator operation reporting. The `--experiment` flag filters to runs that include the named experiment; `--variant` restricts to a variant value and requires `--experiment`. The `--output/-o` flag overrides the output directory.

Logs are saved to `.github/aw/logs/run-{id}/` with filenames indicating the extraction level. Pre-agent failures (integrity filtering, missing secrets, binary install) surface the actual error in `failure_analysis.error_summary`. Invalid run IDs return a human-readable error.

**Report sections:**

| Section | Description |
|---------|-------------|
| **Overview** | Run status, duration, trigger event, repository |
| **Engine Configuration** | Engine ID, model, CLI version, firewall version, MCP servers configured |
| **Prompt Analysis** | Prompt size and source file |
| **Session & Agent Performance** | Wall time, turn count, average turn duration, tokens per minute, timeout detection, agent active ratio |
| **MCP Server Health** | Per-server request counts, error rates, average latency, health status, and slowest tool calls |
| **Safe Output Summary** | Total safe output items broken down by type (comments, PRs, issues, etc.) |
| **Metrics** | Tool usage, token consumption, cost |
| **MCP Failures** | Failed MCP tool calls with error details |
| **Firewall Analysis** | Network requests blocked or allowed by the firewall |
| **Jobs** | Status of each GitHub Actions job in the run |
| **Artifacts** | Downloaded artifacts and their contents |

##### Multi-run diff mode

Compare two or more runs to detect policy regressions, new unauthorized domains, and behavioral drift. Pass multiple run IDs directly to `audit` — the first is the base, the rest are comparisons:

```bash wrap
gh aw audit 12345 12346 --repo owner/repo                     # Compare two runs
gh aw audit 12345 12346 12347 12348 --repo owner/repo         # Compare base against 3 runs
gh aw audit 12345 12346 --repo owner/repo --format markdown   # Markdown for PR comments (or --json for CI)
```

The diff shows new or removed network domains, status changes (allowed ↔ denied), volume changes (>100%), MCP tool invocation changes, run metrics (tokens, duration, turns, tokens per turn), and per-tool and per-bash-command call breakdowns.

**Options:** `--artifacts`, `--format` (pretty, markdown; default: pretty), `--json/-j`, `--output/-o`, `--repo/-r`

`audit` automatically writes a sibling `aw_session.atif` when a selected run has
`aw_session.jsonl`, retaining the original session and audit reports. This also
applies to single-run, grouped, and cached audits. Missing sessions are skipped
without extra downloads or ATIF-specific reconstruction; invalid sessions and
export failures return errors.

#### `sessions`

Experimental: download a unified agent session for an existing workflow run. The command writes
`usage/aw_session.jsonl` to standard output without changing its contents. If that
file is absent, it reconstructs the session from the agent artifact using the same
engine parsers as `audit`, including available MCP and firewall evidence.
Reconstruction does not fetch missing downstream artifacts; the collection record
identifies absent components and source warnings.
Runs from older `gh-aw` versions are parsed into the current unified format from native Copilot events, Pi streams, raw engine logs, legacy `agent-artifacts`, or `agent-stdio-log`/`agent-stdio.log` artifacts, along with `aw-info`/`aw_info` or activation metadata.

```bash wrap
gh aw sessions download 1234567890 --repo owner/repo
gh aw sessions download https://github.com/owner/repo/actions/runs/1234567890 --format markdown
gh aw sessions download 1234567890 -o session.jsonl
gh aw sessions download 1234567890 --atif -o session.atif
```

**Options:** `--atif` (ATIF-v1.8 JSON instead of JSONL), `--format` (`jsonl` or `markdown`; default: `jsonl`),
`--output/-o` (output file), `--repo/-r` (`[HOST/]owner/repo`; defaults to the
current repository).

JSONL preserves the complete unified session payload. Markdown uses the shared,
bounded summary renderer, omits user prompts and private tool payloads, and
reports display truncation. Node.js is required for reconstruction and Markdown
rendering, but not for downloading an existing unified JSONL file. Missing
artifacts, download failures, and invalid session files return errors.
`--atif` replaces the session output format on stdout or at the exact `--output`
path; it cannot be combined with `--format markdown`. The export preserves source
evidence in schema-approved extensions, including unmatched tools and subagent
observations. Missing metadata and uncertain accounting are not fabricated.
ATIF includes private prompts and tool payloads, unlike the bounded Markdown
summary. Conversion requires no Python/Harbor installation.
The command and its output formats may change.

#### `value`

Read native delivery, adoption, recorded grades and independently measured outcomes.

```bash wrap
gh aw value weekly-research --repo owner/repo --json
```

**Options:** `--start-date`, `--end-date` (snapshot dates at 12:00 UTC; `--start` and `--end` remain aliases), `--daily` (daily measurements), `--ref` (local history ref), `--timeout` (collection deadline), `--recipe` (report recipe), `--evidence` (typed observations), `--value-function` (value evaluator definition), `--logs-dir` (native lifecycle records), `--repo/-r`, `--json/-j`.

See [Value report](/gh-aw/reference/value/) for collection, options and attribution limits.

#### `graders`

Run one enabled built-in, custom JavaScript, or operational-value grader against
a unified session from a saved run's `usage` artifact or standard input. Input
accepts unified-session JSONL or a JSON event array. Reserved
`graders.operational-value.script` uses the restricted JavaScript worker and
returns ordered metrics whose first value is primary. Custom JavaScript uses a separate restricted worker.

Pure built-in/JavaScript replay requires Node.js 20+ with the permission model. The CLI picks
`--permission` or `--experimental-permission` as supported, restricts reads to
the staged runtime modules, and passes the session in memory to the grader.

```bash wrap
gh aw graders run weekly-research loops 123456789
cat aw_session.jsonl | gh aw graders run weekly-research loops
cat aw_session.jsonl | gh aw graders run weekly-research operational-value
```

Regrade a downloaded logs collection without network access:

```bash wrap
gh aw graders run weekly-research loops --logs-dir ./my-logs
gh aw graders run --logs-dir ./my-logs --additional-grader weekly-research:loops,weekly-research:goal-directness
```

Collection mode emits a JSON report, preserves original grader artifacts without
rewriting them, and records the selected definitions, implementation identities,
and session digests separately from historical scores. It uses only GH-AW logs
and unified sessions, never Harbor bundles. Missing sessions and grader errors
are explicit per-run results. Collection mode and `logs --harbor` additional grading support in-memory
built-ins, isolated custom JavaScript, and operational-value JavaScript, not
Bash. Single-session legacy Bash replay remains available with a warning.

**Options:** `--additional-grader`, `--logs-dir`, `--repo/-r`

#### `logs --detector` and `audit --detector`

Replay a native threshold detector over recorded numerical grader values:

```bash
gh aw logs weekly-research --count 200 --detector detector.json
gh aw audit 12345 12346 12347 --detector detector.json
```

`logs` selects completed runs for one workflow; `audit` takes IDs or URLs from
one workflow (or `--stdin`). Both commands emit a dedicated JSON report and
do not rerun graders. See the
[detector configuration and cohort rules](/gh-aw/specs/graders-specification/#historical-replay).
Replay downloads and extracts only the grader-results and unified-session
files it needs, with a 64 MiB per-run limit. `logs --detector` also accepts
`--max-storage` to lower that limit; setting it to `0` leaves the hard limit
in place.

#### `logs --delivery` and `logs --adoption`

Report applied effects with `--delivery`. Add live, rule-based adoption observations
with `--adoption`, which includes delivery and makes additional API requests.

```bash wrap
gh aw logs weekly-research --adoption --json
gh aw logs weekly-research --delivery --json
gh aw logs weekly-research --episodes --adoption --json
printf '%s\n' 1234567890 | gh aw logs --stdin --repo owner/repo --adoption --json
gh aw logs episode 1234567890 --repo owner/repo --adoption
gh aw logs --adoption --adoption-dir ./otlp
```

**Options:** `--json/-j`, `--repo/-r`, `--output/-o`, `--episodes`, `--delivery`, `--adoption`, `--adoption-dir`

The flag applies to selected runs in discovery, multi-workflow, stdin, and
episode collection. JSON includes `.delivery[]` with applied effects, `.adoption[]`
with decision observations, and `.episode_adoption` with selected-episode summaries.
Runs whose execution evidence is malformed or unreadable are listed in
`.adoption_errors[]` and kept with `unavailable` coverage instead of aborting the batch.
Adoption checks are live
and require additional API requests even when execution artifacts are cached.
`--adoption-dir` requires `--adoption` and writes JSONL observations.
Single-run `gh aw audit RUN --delivery` and `--adoption` expose the same evidence.

`--episodes` adds recorded episode membership and hops to text reports. Combine
`--episodes --adoption` to perform the episode-adoption join in the same
invocation, using collected membership, live observations, and downloaded
usage. No separate command or JSONL export is needed.
Standard logs JSON retains episode membership and adoption summaries with or
without the explicit `--episodes` flag. Membership is limited to selected runs; this flag
does not expand discovery to all episode members.

Reports are scoped to selected runs and qualify missing membership, observations,
and cost. See [Delivery and adoption](/gh-aw/reference/delivery-adoption/)
for the JSON contract and unavailable-cost semantics.

#### `models`

List AWF models advertised by configured endpoints in recent workflow runs, built-in aliases, and models observed in local automation artifacts.

```bash wrap
gh aw models                              # Catalog, aliases, and observed models
gh aw models --json                       # JSON output, including recent AWF model inventories
gh aw models --logs-dir .github/aw/logs   # Read observed models from another logs directory
gh aw models --refresh-count 50           # Inspect more recent runs when refreshing
gh aw models --refresh-observed=false     # Use already-downloaded artifacts
```

Observed models are aggregated from `summary.json` token usage, per-run token usage artifacts, and `awf-reflect.json` endpoint model lists. By default the command first refreshes those artifacts from recent runs; the refresh writes no report of its own, so `--json` output stays a single JSON document.

`catalog` contains the provider/model pairs advertised by AWF in the downloaded `awf-reflect.json` files; it is a union of recent runtime inventories, not a global catalog or pricing source. `catalog_complete` reports whether model fetching completed in every collected AWF inventory (`false` when absent or incomplete, omitted when no AWF inventory was found). `observed[].in_catalog` indicates whether the observed provider/model pair appeared in those inventories.

**Options:** `--json/-j`, `--logs-dir`, `--refresh-observed`, `--refresh-count`, `--repo/-r`

#### `health`

Display workflow health metrics and success rates.

```bash wrap
gh aw health                       # Default-branch fleet report (last 7 days)
gh aw health issue-monster         # Detailed metrics for specific workflow
gh aw health --days 30             # Summary for last 30 days
gh aw health --threshold 90        # Warn if below 90% success rate
gh aw health --json                # Output in JSON format
gh aw health --start-date -24h      # Evidence from the last 24 hours
gh aw health --timeout 30s --json   # Return available evidence within a 30-second collection budget
gh aw health --start-date=-24h --timeout 30s --checkpoint ./health-checkpoint.json --json
gh aw health --checkpoint ./health-checkpoint.json --timeout 2m --json
gh aw health --start-date 2026-10-14T04:49:11Z  # Evidence since a release timestamp
gh aw health --start-date 2026-10-14 --end-date 2026-10-15  # Bounded window
gh aw health issue-monster --days 90  # 90-day metrics for workflow
```

**Options:** `--days`, `--start-date`, `--end-date`, `--logs-dir`, `--timeout`, `--threshold`, `--repo/-r`, `--json/-j`, `--checkpoint`, `--full`, `--feature`

Without a workflow name, `health` returns a compact report for active agentic workflows on the default branch, excluding pull request events. It inventories historical Actions conclusions first, including skipped runs, then checks sampled runs against the pinned workflow revision. Historical outcomes and current-revision verdicts are separate. Coverage reports which phases finished, what remains, and why collection stopped. `not_collected` means verification did not finish; it does not imply the workflow is healthy or that no matching run exists. If GitHub's search cap cannot be resolved even for a one-second window, coverage remains partial.

`--checkpoint` creates a private local file or resumes from an existing one. Use the same path and repository on resume and omit date flags: the checkpoint preserves the original UTC window, default-branch commit, logs directory, completed inventory pages, and verification evidence. Omit `--logs-dir` on resume to reuse the saved directory, or specify the same directory. Use a new path to start a fresh scan. Keep checkpoint files private; they contain run evidence. Run conclusions can change while a scan is in progress, so its inventory reflects the results observed as pages were collected.

Fleet JSON returns `scope`, `coverage`, `status_counts`, historical outcomes, top failures and clusters, and a typed `next_action` when available. `--full` adds per-workflow and complete cluster details, including per-run cache diagnostics in `details.cache_evidence`. Registry drift or a revision boundary that exceeds the bounded probe limit leaves coverage partial. The MCP `health` tool returns structured fleet results when `workflow_name` is omitted. Pass `full: true` for details or a returned `next_action.checkpoint` as `resume` in the same session. MCP checkpoints expire 30 minutes after creation and do not survive server restarts.

For registry drift, `coverage.registry_issues` maps each unresolved lock path to `missing_registry_entry` (present at the pinned revision but absent from Actions) or `active_registry_only` (active in Actions but absent at the pin). An active registry-only entry is excluded if pinned history confirms its deletion before the scan window, or if pinned path history is empty and Actions reports no runs for that workflow on the default branch. Both cases require the observed default-branch head to match the pin. Use a new checkpoint path to refresh discovery after investigating a mismatch.

`--feature NAME[=VALUE]` limits the fleet report to workflows whose default-branch Markdown source declares `features.NAME` (optionally with `VALUE`), for example `gh aw health --feature system-prompt=lazy`. Repeat it to require several features. Imported features are not considered. Fleet JSON reports `feature_filter` and `feature_excluded_workflows`; a checkpoint keeps its filter, so omit `--feature` on resume or pass the same values. The MCP `health` tool accepts the same values as `features`.

`--checkpoint`, `--full`, and `--feature` apply only to the fleet report. Fleet JSON consumers should read `coverage` for completeness and `details.workflows` for per-workflow evidence. `details.failure_representatives` lists at most one job-backed Actions `failure` from each verified current-revision branch/event sample. It is not an exhaustive failure list. Use a named check for branch/event revision evidence or `gh aw logs` for broader run history.

The `--days` flag accepts only 7, 30, or 90 (default: 7). Other values produce an error.

`--timeout` bounds evidence collection (default: `2m`; `0` disables the deadline). On expiry, fleet reports mark `coverage.partial` and named reports mark `collection.partial`, with reason `time_budget`. Partial results do not establish fleet health. Resume from a checkpoint, increase the budget, or narrow the scope. `DEBUG=cli:health` logs request progress and elapsed times to stderr without logging response bodies.

`--start-date` and `--end-date` filter run creation times inclusively. Both accept `YYYY-MM-DD` dates, RFC3339 timestamps with time zones, and relative times such as `-24h`, `-1d`, or `-1w`. Dates use UTC; an end date includes that entire day. The end defaults to the current time. Without an explicit start, `--days` counts backward from the end. An explicit start replaces the default seven-day horizon and cannot be combined with an explicit `--days`.

For release-scoped evidence, pass the release's publication timestamp as `--start-date`; this filters by time, not compiler version. Fleet JSON shows the resolved UTC window under `scope`; named JSON shows it under `collection`. A narrow window can leave insufficient evidence.

##### Named workflow evidence

Named checks exclude `skipped` and `action_required` runs from metrics, revision evidence, and failure clusters. Waiting and failed runs are also excluded when the Jobs API confirms their attempt had no jobs. Job-backed waiting runs remain pending evidence. Successful presence lookups are reused per run ID and attempt. An unavailable or malformed Jobs API response is not evidence that no jobs ran.

For confirmed jobless failures, health checks the attempt-specific GitHub run page for the annotation `This workflow run required approval but was not approved before it expired.` Confirmed approval expiries are also removed from `failure_candidates` and `potential_issues`, without counting as successes. JSON `collection.approval_expiry_evidence` and text `[health_approval_expiry]` entries retain the run URL, attempt, classification, and reason; JSON also retains the matched message and update time. Missing annotations, inaccessible pages, or unrecognized messages never establish approval expiry. These optional page requests use the configured host and repository, share the collection's request budget, and are capped at 20 per collection (`approval_requests`). Results are reused only for the same run attempt and update time. Other jobless failures remain approximate potential issues.

PR-review cancellations are also excluded when an unambiguous PR associated with the run's exact head commit and branch was merged, closed, or had its head deleted during that attempt. Complete Jobs API evidence must show no genuine failed jobs or steps. A closed PR today or a missing branch today does not explain an earlier cancellation. Open PRs, unrelated cancellations, and genuine job failures remain failure evidence.

For runs marked `failure`, health requires the failed agent step to be `Checkout PR branch`, the exact `PR #... closed before its head could be fetched. Stopping rather than running on the previous checkout.` job-log diagnostic for that PR, and a matching closure/merge timestamp no later than the failed checkout. Only a subsequent conclusion job's `Handle agent failure` step is accepted as downstream aftermath; other failures are retained.

Ignored runs do not count as successes or consume the minimum sample. They are excluded from rates, durations, token averages, revision/recovery evidence, failure candidates, clusters, and investigation targets. JSON `collection.pr_lifecycle_evidence` and text `[health_pr_lifecycle]` entries report `ignored`, `retained`, or `unknown` classifications and reasons. Missing, ambiguous, incomplete, or unavailable evidence leaves a run unfiltered by this check. Lifecycle API responses (including errors and targeted checkout-job logs) are cached within the collection, use the configured repository and host, and share its API budget. `collection.lifecycle_requests` is capped at 40 additional requests; branch-event listings are limited to two pages. Health downloads no artifacts.

Filtered runs do not consume the minimum sample. Health searches backward for five completed first-attempt runs per current-revision scope, stopping at the requested time boundary or API budget rather than a fixed page count. It narrows the search window to continue beyond GitHub's 1,000-run search limit, overlapping boundary timestamps and deduplicating runs. If timestamp ties prevent further progress, the report explicitly marks collection as partial.

Collection resolves the repository's default branch from GitHub and scans its non-PR runs before reviewing PR and other branch runs. PR events always use the later pass, even when the source branch has the default branch's name. PR failures may reflect unmerged broken code rather than a default-branch regression; they remain evidence, but do not displace the initial default-branch sample. The later pass fetches at least one chronological page per workflow and reuses that workflow's default-branch evidence for its stopping check, avoiding a second exhaustive scan of default-only history. Known other-branch failure scopes still require their own chronological evidence; default runs cannot satisfy them. JSON reports expose `collection.default_branch` and `default_branch_pass_complete`; budget interruptions and unadvanceable chronological pagination preserve collected runs and leave the default pass incomplete.

Within each branch pass, collection prioritizes early detection over exhaustive verification. It inventories registered AW `failure` conclusions using run-list payloads alone, then checks jobs and revisions for one job-backed representative per branch/event. The inventory retains at most five candidates per workflow across both passes, giving default-branch candidates priority, and stops when all registered workflows reach that count or after ten pages shared across both passes. Confirmed approval expiries free candidate slots: backfill first reuses overflow retained from fetched pages, then requests older pages if needed, within the same ten-page listing and shared request budgets. Confirmed expiries therefore do not consume the five-retained-candidate limit; the 20-request annotation cap still applies. Hitting the page limit marks collection partial with `failure_listing_limit`; chronological sampling continues. A named-workflow check scopes that inventory to the selected workflow rather than scanning unrelated repository runs. Each chronological sample adds successful, pending, and other failed conclusions, visiting recently failing workflows first and deduplicating runs across passes. `collection.failure_listing_complete` covers both bounded inventories; `failure_pass_complete` covers representative verification in both passes.

`collection.failure_candidates`, `failure_candidate_workflows`, and `potential_issues` retain approximate signals even when verification exhausts the budget. Potential issues include a representative run URL and `run_list_only` evidence; these counts may include jobless, historical, or superseded failures. `representative_status` distinguishes unverified, jobless, superseded, revision-unknown, and revision-checked representatives. These signals do not establish a current issue, recovery, or a fleet failure rate. Confirmed current-revision clusters remain separate.

Job-presence checks inspect only the jobs array, without decoding job/step fields. Current failure-first representatives separately fetch typed jobs in at most three 100-job pages per run attempt, without downloading artifacts. Only complete live inventories contribute job/step failure signals; incomplete runs remain metadata-only unless compatible cached evidence is available. Shared failed steps cluster across workflow names; conclusion-job aftermath remains separate from the original failure boundary. `collection.job_evidence` reports each representative's source, fetched job count, attempt, update time, and completeness. Failed or capped optional enrichment marks collection partial with a warning and preserves collected runs while sampling continues; primary inventory and presence errors remain errors, and quota or request-budget limits still stop collection. `job_requests` counts actual Jobs API requests within `api_requests`.

JSON `collection.producer_version`, `report_schema_version`, `capabilities`, and `observed_at` identify the producer and supported evidence. The creation-time bounds do not make the API responses an atomic snapshot. Investigation representatives include branch, event, head SHA, attempt, and update time when known. An above-threshold rate alone does not establish health.

For events whose head SHA identifies the executing workflow, health also compares the workflow's Markdown source at that SHA with the pushed source on the run's branch. Source blob SHAs are included as `revisions[].current.source_sha` and `previous.source_sha`. A source change stops older evidence collection for that branch/event and excludes superseded failures from current failure clusters and investigation targets, even if the lock file is unchanged. A pushed source with no matching runs has `no_current_revision_runs`, not a healthy or fixed status. Unrelated repository commits do not stop collection. Unavailable source revisions produce a warning and unknown revision evidence rather than proof of recovery.

Revision reads prefer committed Git objects in the current checkout when its origin matches the target repository and host. Dirty files, local-only branch tips, and stale remote-tracking refs are not source evidence. The pushed branch head is resolved once, then local objects are reused; missing history or blobs fall back to GitHub without fetching or deepening the checkout. Fleet fallback shares workflow-directory snapshots across workflows at each ref and lock metadata across identical blob SHAs. `collection.local_revision_reads` reports successful local reads; `revision_lookups` counts remote file and directory requests. Workflow-registry timestamps are not used as source-change evidence. Actions run discovery remains REST-based because the GraphQL repository schema does not expose a workflow-run connection.

Shows success/failure rates, trend indicators (↑ improving, → stable, ↓ degrading), execution duration, token usage, costs, and warnings when success rate drops below threshold.

When a selected workflow's published default-branch lock file enables work-queue, health also reads and validates the repository's current `work-queue` ledger once. This includes workflows without recent runs. Text `[health_work_queue]` and JSON `collection.work_queue` report the detected workflows and `gh aw work-queue stats` counts: Work, Claims, and dispatches by state, cancellation reasons, and per-pool eligible, blocked, and next eligible Work. Work cancelled with `attempts_exhausted` produces `attention_required`; an otherwise readable ledger is `observed`, not proof of live worker health. Missing or invalid definitions, ledger, or credentials remain explicit, privacy-safe warnings rather than healthy results. Queue diagnostics are current ledger evidence independent of `--days` or date bounds, do not download artifacts, and do not mutate the queue or launch workers. Optional workflow detection runs after primary Actions collection and uses its remaining API budget. The ledger uses the authenticated, isolated Git transport without fetching into the checkout. Actions rates and fleet workflow counts remain unchanged.

Health also reads matching `run_summary.json` files from `--logs-dir` (default: `.github/aw/logs`) for failed sub-agent invocations, including workflows whose Actions conclusion is `success`. An affected current revision can have status `subagent_failures_observed`; its Actions counts and rate remain unchanged. Workflow evidence includes `subagent_failure_count` (invocations), `subagent_failure_runs` (distinct runs), and `subagent_failures` with run URLs, agent names, and requested models.

Threat-detection failures, warnings, and detected threats can produce `detection_failures_observed`. Workflow JSON includes `detection_failure_runs` and `detection_failures` with run URLs and findings; named text reports include `[detection_failures]`. Actions success rates remain unchanged. Detection engine errors such as `parse_error` are tooling failures, not security findings. When older usage artifacts omit the outcome, audit and health can recover it from cached conclusion-job environment logs.

This check does not download artifacts. Populate the cache with `gh aw logs --artifacts usage` or `gh aw audit <run-id>` before checking health. `collection.cache_evidence` reports per-run `compatible`, `missing`, `unreadable`, `invalid`, `stale`, or `version_mismatch_raw_jobs_only` status, with the cached producer version when readable. A producer-version mismatch permits reuse of raw Jobs API observations only, after checking run identity, repository URL, attempt, head SHA, workflow, status, conclusion, and update time. Derived usage, classification, and sub-agent metrics still require the current CLI version; cached producer metadata is never rewritten. Missing or rejected derived evidence does not establish failure-free delegation. Historical-revision failures do not degrade the current revision.

Runs that never dispatched a job are excluded from these metrics: `skipped` runs (the activation condition evaluated to false, for example a comment that does not contain the workflow's command) and `action_required` runs (created by GitHub but held for manual approval, for example comment events authored by a bot actor). Including them would report command workflows as near-0% success even when every dispatched run succeeded.

#### `checks`

Classify CI check state for a pull request and emit a normalized result.

```bash wrap
gh aw checks 42                              # Classify checks for PR #42
gh aw checks 42 --repo owner/repo           # Specify repository
gh aw checks 42 --json                      # Output in JSON format
gh aw checks 42 --head-sha <sha>            # Skip the PR head SHA lookup (use pre-resolved SHA)
```

**Options:** `--repo/-r`, `--json/-j`, `--head-sha`

Maps PR check rollups to one of the following normalized states: `success`, `failed`, `pending`, `no_checks`, `policy_blocked`. JSON output includes two state fields: `state` (aggregate across all checks) and `required_state` (derived from required checks only, ignoring optional third-party statuses like deployment integrations).

`--head-sha` accepts a pre-resolved commit SHA (e.g. from `gh pr list --json headRefOid`) and skips the REST call that would otherwise fetch it from the PR. Use this flag when the SHA is already available to reduce API consumption.

#### `forecast`

Forecast AI Credit (AIC) usage for agentic workflows using recent run history and statistical simulation. All forecasts are estimates derived from historical samples and may be inaccurate.

```bash wrap
gh aw forecast                              # Forecast all workflows (monthly)
gh aw forecast ci-doctor                    # Forecast a specific workflow
gh aw forecast ci-doctor daily-news         # Compare two workflows
gh aw forecast --period week                # Weekly projections
gh aw forecast --days 7                     # Use 7-day history window
gh aw forecast --sample 50                  # Sample up to 50 runs per workflow
gh aw forecast --json                       # Machine-readable JSON output
gh aw forecast --repo owner/repo            # Forecast in another repository
gh aw forecast --eval                       # Backtest forecast quality against past data
```

**Options:** `--concurrency`, `--days`, `--period`, `--sample`, `--eval`, `--timeout`, `--repo/-r`, `--json/-j`

The `--days` flag accepts only `7` or `30` (default: `30`). Other values produce an error.

`--timeout` gracefully stops computation after the specified number of minutes or whole-minute duration (for example, `--timeout 10` or `--timeout 10m`). The default `0` disables the timeout.

#### `experiments`

Inspect experiment state tracked in `experiments/*` branches. The default command behavior matches `experiments list`; use `experiments analyze` for per-workflow statistics.

```bash wrap
gh aw experiments                          # List experiment workflow branches
gh aw experiments list --json             # List all experiments in JSON format
gh aw experiments analyze my-workflow     # Analyze one experiment workflow
gh aw experiments analyze my-workflow --json  # Analyze one experiment workflow as JSON
gh aw experiments analyze my-workflow --repo owner/repo  # Analyze experiments in another repository
```

**Options:** all `experiments` commands accept `--repo/-r`, `--json/-j`. `experiments analyze` also accepts `--adoption` to evaluate live adoption-backed metrics using additional GitHub API requests.

#### `routing`

Show or reset what [adaptive routing](/gh-aw/reference/adaptive-routing/) has recorded on `memory/adaptive-routing/*` branches. `routing status` lists every routing history, or shows one workflow's evidence: for each model and effort, its runs, expected and hopeful success rates, newest counted outcome (`Last OK`), average credits, bills, and tests, and why recent runs did not count. With `--json`, it also exports structured learning mode (`mode`), pause booleans (`unexplained_paused`, `save_coverage_pending`), `latest_selection_reason`, and a `window` summary of effective verdicts (`win`, `loss`, `excused_environment`, `other_uncounted`), per-pair tallies, and complete run records for the current generation above `reset_after_run`. Pass `--since <RFC3339>` to coarsely filter the window to runs recorded at or after that timestamp (history timestamps reflect save time, so callers needing strict executing-revision isolation after a tier-only edit should still verify run revisions separately). `routing reset` starts a workflow's history afresh in one commit that lands only if no run saved in the meantime; it keeps `runs.jsonl`, never deletes the branch, and needs write access.

```bash wrap
gh aw routing status                                             # List routing histories
gh aw routing status issue-triage --json                         # Show one workflow's evidence as JSON
gh aw routing status issue-triage --json --since 2026-12-01T00:00:00Z  # Filter window runs by save timestamp
gh aw routing reset issue-triage                                 # Start that workflow's history afresh
```

**Options:** `routing status` accepts `--repo/-r`, `--json/-j`, and `--since` (with a workflow argument); `routing reset` accepts `--repo/-r`

### Management

#### `enable`

Enable one or more workflows by ID, or all workflows if no IDs provided.

With `--repo [HOST/]owner/repo`, selection uses registered `.lock.yml` workflows in that exact repository and requires no local checkout. Omitting workflow IDs selects all registered agentic workflows, not ordinary Actions YAML files. IDs match exactly; `.md` and `.lock.yml` suffixes are accepted. These operations do not prompt.

```bash wrap
gh aw enable                                # Enable all workflows
gh aw enable ci-doctor                      # Enable specific workflow
gh aw enable ci-doctor daily                # Enable multiple workflows
gh aw enable ci-doctor --repo owner/repo    # Enable in specific repository
```

**Options:** `--repo/-r`

#### `disable`

Disable one or more workflows and cancel any in-progress runs.

Repository and workflow selection follow `enable`. All pages of targeted in-progress runs are fetched, and each cancellation must succeed before that workflow is disabled. Already-disabled workflows are checked for remaining runs too. Listing, cancellation, and disable failures return a nonzero exit status; a cancellation failure prevents the disable step for that workflow. Cancellation requests are acknowledged by GitHub, not polled until completion. Queued runs and runs started after discovery are not covered by this in-progress snapshot.

```bash wrap
gh aw disable                               # Disable all workflows
gh aw disable ci-doctor                     # Disable specific workflow
gh aw disable ci-doctor daily               # Disable multiple workflows
gh aw disable ci-doctor --repo owner/repo   # Disable in specific repository
```

**Options:** `--repo/-r`

#### Maintenance subprocess contracts

| Operation | Noninteractive selection | Additional options |
|---|---|---|
| `update` | `--repo [HOST/]owner/repo`, optional exact workflow IDs or installed package URLs | `--yes`, `--create-pull-request` |
| `upgrade` | `--repo [HOST/]owner/repo`; upgrades the repository's workflow directory | `--yes`, `--create-pull-request`, `--pre-releases` |
| `enable`, `disable` | `--repo [HOST/]owner/repo`, optional exact workflow IDs | No confirmation flags needed |

Update and upgrade already expose repository targeting and pull request creation; upgrade's prerelease option selects extension releases, not workflow source releases. Upgrade does not support selecting individual workflows or sources, and remote upgrade uses `.github/workflows` rather than a caller-local `--dir`. Remote update and upgrade require authenticated `gh` and `git`, a writable checkout workspace, and permissions to push and create pull requests when requested. Without `--create-pull-request`, remote changes remain in the maintenance checkout rather than being published.

Update and upgrade propagate operation errors and prevent pull request creation after failure; upgrade no longer reports completion after failed codemods, action updates, compilation, artifact updates, or pin-file writes. Optional extension-release discovery and registry digest resolution remain best effort; update's rate-limit-only source skips are also non-fatal. A zero exit status therefore does not guarantee that every release, source, or digest refreshed. Digest and source skips appear in diagnostics or `--jsonl` events; extension-release lookup failures require `DEBUG=cli:update_extension_check`.

Subprocess callers must consume stdout and stderr while the command runs, inspect the exit status, and propagate interruption or termination signals. Output already emitted and changes already applied are not rolled back on failure or cancellation. CAO remains responsible for its authorization, confirmation, and subprocess lifecycle checks; its `dashboard_actions.go` implementation is not part of this repository, so these contracts verify the available CLI and Go entry points rather than a pinned CAO revision.

#### `remove`

Remove workflows (both `.md` and `.lock.yml`). Accepts a workflow ID (basename without `.md`) or a substring pattern matching multiple workflows. By default, also removes orphaned include files no longer referenced by any workflow.

```bash wrap
gh aw remove my-workflow                        # Remove specific workflow
gh aw remove test-                              # Remove all workflows containing 'test-' in their name
gh aw remove my-workflow --no-remove-orphans    # Remove but keep orphaned include files
```

**Options:** `--dir/-d`, `--no-remove-orphans`

#### `update`

Update workflows based on `source` field (`owner/repo/path@ref`). By default, performs a 3-way merge to preserve local changes; use `--no-merge` to override with upstream. Semantic versions update within same major version.

Merge conflicts leave the existing workflow and lock file unchanged by default. With `--no-compile`, conflicted merges are written with conflict markers for manual resolution. Conflicts and other workflow update failures produce a nonzero exit status and prevent pull request creation even when other workflows update successfully; rate-limit-only failures remain non-fatal.

Before updating action, skill, and plugin pins, `update` scans workflow Markdown files for conflict markers. A missing workflow directory is treated as empty. Other scan errors, including unreadable files or broken symlinks inside an existing directory, fail the command and skip these pin updates because the absence of conflict markers cannot be verified.

By default, `update` also force-updates all GitHub Actions referenced in your workflows (both in `actions-lock.json` and workflow files) to their latest major version. Use `--no-release-bump` to restrict force-updates to core `actions/*` actions only. The `github/gh-aw-actions/setup` runtime action is always pinned to the installed gh-aw version, not the latest release.

Container digest pins are refreshed on a best-effort basis using Docker Buildx or `crane`. Built-in containers (firewall, MCP gateway, router, `gh-aw-node`, GitHub MCP server) use the digests bundled with the installed gh-aw version instead of the registry. If a lookup fails, `update` prints one short informational message with the reason and preserves existing pins. Set `DEBUG=cli:update_container_pins` for per-image diagnostics.

If no workflows in the repository contain a `source` field, the command exits gracefully with an informational message rather than an error. This is expected behavior for repositories that have not yet added updatable workflows.

```bash wrap
gh aw update                              # Update all with source field
gh aw update ci-doctor                    # Update specific workflow (3-way merge)
gh aw update ci-doctor --no-merge         # Override local changes with upstream
gh aw update ci-doctor --major --force    # Allow major version updates
gh aw update --no-release-bump            # Update workflows; only force-update core actions/*
gh aw update --repo owner/repo            # Update workflows in another repository
gh aw update --create-pull-request        # Update and open a pull request
gh aw update --jsonl                      # Emit machine-readable update messages
gh aw update --json                       # Emit update messages as a JSON array
gh aw update --create-pull-request --auto-merge  # Update, open a PR, and enable auto-merge
gh aw update --org my-org --create-pull-request --auto-merge --yes  # Enable auto-merge per repository
gh aw update --org my-org --create-issue --yes  # Auto-accept per-repo confirmations (required in CI)
```

**Options:** `--dir/-d`, `--no-merge`, `--major`, `--force/-f`, `--engine/-e`, `--no-stop-after`, `--stop-after`, `--no-release-bump`, `--no-security-scanner`, `--approve`, `--create-pull-request`, `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge)), `--create-issue`, `--org`, `--enterprise`, `--repos`, `--interactive/-i`, `--dry-run`, `--concurrency`, `--replace-existing`, `--yes/-y`, `--no-compile`, `--no-redirect`, `--cool-down`, `--repo/-r`, `--json/-j`, `--jsonl`

`--jsonl` streams structured messages to standard output while `--json` writes the same messages as a single JSON array after the command completes. Both keep human-readable diagnostics on standard error and cannot be combined. See the [Update and Upgrade JSONL Specification](/gh-aw/specs/update-upgrade-jsonl-specification/) for the message contract.

Org mode (`--org`) previews or creates workflow update pull requests across every repository in an organization. Use `--repos` to limit matches, `--create-issue` to open an issue in each repository with pending updates, and `--yes/-y` to auto-accept per-repository confirmations in CI.

##### Organization and enterprise rollouts

Both `update` and `upgrade` accept `--org ORGANIZATION` or `--enterprise ENTERPRISE`, together with `--repos` glob filters. Enterprise discovery includes accessible organizations and requires permission to view the enterprise's organization inventory. Run from a Git checkout and authenticate `gh` for the target host. Workers use the checkout's origin host only for `github.com` by default; for GitHub Enterprise Server, set `GH_HOST` explicitly or opt in to using the origin host with `GH_AW_ALLOW_UNTRUSTED_GH_HOST=1`. See [GitHub Enterprise Server CLI Setup](/gh-aw/reference/enterprise-configuration/#github-enterprise-server-cli-setup) for GHES host configuration.

```bash wrap
gh aw update ci-doctor --org my-org --dry-run
gh aw upgrade --org my-org --interactive --dry-run
gh aw upgrade --enterprise my-enterprise --repos '*-service' --interactive --create-pull-request
gh aw update --org my-org --create-pull-request --yes --concurrency 3
gh aw upgrade --org my-org --create-pull-request --yes --replace-existing
```

Without a creation flag, org and enterprise modes preview pending work. `--dry-run` also overrides creation flags: it never creates or closes PRs or issues, updates the CLI extension, or commits or pushes changes. Previews use local shallow sparse checkouts under `.github/aw/updates`; they are not full compilation or mergeability checks.

`--interactive` opens a repository picker before checking out repositories. Use arrow keys to navigate, **Space** to select, **a** to toggle filtered repositories, **/** to filter, and **Enter** to run the selection. Only selected repositories are processed, including selections hidden by the filter. The live view displays each worker's status and resulting PR URL. Press **q** or **Ctrl+C** to cancel pending and active workers; completed PRs are not rolled back. Interactive mode requires terminal input and output and is not supported with `--create-issue`.

Without the repository picker, each per-repository PR confirmation is preceded by a dry-run preview showing the workflow changes or compiler versions to be approved.

Open PRs carrying the command's `gh-aw-update` or `gh-aw-upgrade` body marker are detected in batches and skipped by default, including drafts and older versions. Earlier PRs with the generated title and branch prefix are also recognized. `--replace-existing`, or **o** in the picker followed by selecting an existing-PR row, allows a replacement. The old PR stays open unless a new PR is successfully created; unchanged repositories and failed replacements leave it untouched. Workers recheck open PRs before applying changes. Separate, simultaneous CLI invocations are not an atomic distributed lock.

`--concurrency` bounds isolated repository workers (default **3**, range **1–10**). Starts are spaced by at least one second, core API budget checks are reused for 30 seconds, and existing-PR discovery fetches up to 20 repositories per GraphQL request rather than polling every repository. Workers share a temporary, five-minute native API cache for dependency reads; open-PR checks and mutations are never cached. The shared cache is removed when the rollout exits. Discovery falls back to paginated repository inventory when GitHub code search reaches its 1,000-file ceiling or reports incomplete results. That fallback may inspect repositories without workflows; those repositories are left unchanged. API and authentication failures are reported without credential retries, and budget failures stop scheduling additional work. Partial failures produce a nonzero exit status while other selected repositories can finish.

`--no-redirect` makes `update` fail when the source workflow has a [`redirect`](/gh-aw/reference/frontmatter/) field instead of following it. `--repo/-r` runs the update against a different repository by checking out an isolated shallow clone under `.github/aw/updates/<sanitized-repo-id>`; with `--create-pull-request`, the PR targets that repository instead of the current one.

#### `deploy`

Roll out one or more workflows to a target repository through a pull request. The command clones the target repository into an isolated shallow checkout, refreshes existing sourced workflows, adds the requested workflows, recompiles lock files with purge enabled, and opens a pull request against the target repository.

```bash wrap
gh aw deploy githubnext/agentics/ci-doctor --repo owner/repo
gh aw deploy githubnext/agentics/ci-doctor --repo team/app --repo 'team/service-*' --json
gh aw deploy githubnext/agentics/repo-assist githubnext/agentics/ci-doctor --repo owner/repo --force
gh aw deploy ./my-workflow.md --repo owner/repo
gh aw deploy ./my-workflow.md --repo owner/repo --create-pull-request --auto-merge  # Enable auto-merge on the deployment PR
gh aw deploy githubnext/agentics/ci-doctor --org my-org --repos '*-service' --yes  # Deploy across an org
gh aw deploy ./my-workflow.md --org my-org --create-pull-request --auto-merge --yes  # Enable auto-merge per repository
```

**Options:** `--repo/-r` (required unless `--org`), `--name/-n`, `--engine/-e`, `--force/-f`, `--append`, `--no-gitattributes`, `--dir/-d`, `--no-stop-after`, `--stop-after`, `--no-security-scanner`, `--cool-down`, `--org`, `--repos`, `--yes/-y`, `--create-pull-request` (only needed with `--auto-merge`; deploy always opens a pull request), `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge)), `--json/-j`, `--jsonl`, `--split-events`, `--split-ref`

Repeat `--repo` to target multiple repositories. Quote patterns such as `'team/service-*'` to match active repositories in an organization. Patterns apply to repository names, not owners; use `GH_HOST` to select a host for patterns. Overlapping matches are deduplicated. Deployment continues after a repository fails and exits nonzero if any failed.

Use `--json` for a JSON array of events or `--jsonl` to stream them. To extract only newly created PR URLs, pipe `--json` output to `jq -r '.[] | select(.event == "pull_request" and .status == "created") | .url'`. A matching open split deployment is reported as `compatible_open_pr`, not `created`.

Org mode (`--org`) deploys workflows across an organization instead of using `--repo` targets. Use `--repos` to limit org mode to repositories matching one or more glob patterns, and `--yes/-y` to auto-accept org-mode deploy confirmations (required in CI).

The `--repo` flag accepts `[HOST/]owner/repo` form and is required unless `--org` is provided. The repository argument is passed to `gh repo clone`. The target repository is checked out under `.github/aw/updates/<sanitized-repo-id>` inside the current working tree, so the command must be run from inside a git repository. Workflows already present in the target with a `source` frontmatter field are refreshed through the update phase and skipped by the add phase to avoid duplicate-add errors. The pull request commit title is `chore: deploy agentic workflows`. The default `--cool-down` value is `7d`.

##### Split deployment

Set `split: true` in the workflow frontmatter to compile a reusable lock with inlined imports. Split compilation generates its own `workflow_call` entry point, so it rejects workflows that already declare `workflow_call`, even alongside other triggers. Review and publish the Markdown and lock together before deploying callers. Use a release build with remote setup actions.

```bash wrap
gh aw compile triage
# After publishing the central lock on the protected stable branch:
gh aw deploy platform/ops/.github/workflows/triage.md@stable --repo team/app --split-events issues
gh aw deploy --split-ref main platform/ops/.github/workflows/triage.md platform/ops/.github/workflows/review.md --repo 'team/service-*' --json
gh aw deploy platform/ops/.github/workflows/triage.md@stable --org team --repos '*-service' --yes
```

`split: true` generates `on.workflow_call` automatically. Do not declare it in the source. For centralized slash commands, the caller listens for native comment events and the reusable workflow checks command names and access without a separate router.

Split compilation keeps skills, custom jobs and steps in the reusable workflow. Local skills and Copilot SDK agent files come from the caller's repository. Use pinned remote skills to share them across callers. The compiler warns about custom steps because they can run outside the agent sandbox with the caller's job credentials. Check that they work with the caller's checkout and do not execute untrusted code. Local actions and nested workflow calls remain unsupported.

Recompiling a central workflow preserves split mode while `split: true` remains in its frontmatter. Remove that field and recompile to restore ordinary triggers. Migrate callers first: the ordinary lock no longer exposes `workflow_call`.

Split mode does not support `--ghes`, adaptive routing, or `request-continuation` with `route: dispatch`. Gateway dispatch requires the caller to keep the central workflow's filename.

Split workflow sources use the current Git branch to fetch the published reusable lock and set the caller's `uses:` ref. Set `--split-ref` to choose a different branch, tag or commit SHA. An individual source's `@ref` takes precedence. Outside a checkout or with a detached HEAD, specify the ref explicitly.

Each source needs a distinct caller filename. Deployment groups changed caller locks into one PR per repository and adds the `agentic-workflows` label to new PRs and compatible open PRs missing it. `--name` requires a single source. `--split-events` selects a comma-separated subset of compiled GitHub events supported by every source (default: all events for each source). Wildcards and organization mode include active repositories without existing workflows and exclude the source repositories.

If an unrelated workflow already occupies the caller path, choose another filename with `--name`. Use `--force` only to intentionally replace a lock without local Markdown. Deployment can repair an identifiable split caller without `--force`.

Rerunning the command skips unchanged callers, including comment-only changes. Before opening a PR, the CLI checks open deployment PRs targeting the same branch. It uses an XML comment in the PR description to locate candidates and verifies the caller at each PR's head commit. Keep the marker when editing the description so retries can find the PR.

Protect mutable refs: advancing one changes the code that receives consumer permissions and secrets. Promote reviewed commits, keep a rollback SHA, and publish breaking contracts on a separate channel. Redeploy callers when their triggers or contract change. Pinning a SHA instead requires a consumer PR to change implementations.

The CLI needs source read and target workflow and PR write access. Deployment stops if it cannot read the source visibility or, for nonpublic sources, the sharing level or target visibility. Check any unverified Actions policies before merging; a PAT cannot override them. Configure the forwarded secrets in each consumer. See the [split specification](https://github.com/github/gh-aw/blob/main/specs/split-compilation.md) for supported configurations and compatibility diagnostics.

From the gh-aw source checkout, `make deploy-split-workflow-health SPLIT_HEALTH_REF=<published-commit-sha>` opens a PR in `githubnext/gh-aw-test` for the daily health check. The target receives only the scheduled caller; the prompt and jobs stay in the reusable workflow in `github/gh-aw`. The target does not merge the PR or dispatch the workflow.

Run `make deploy-split-reviewers SPLIT_REVIEWERS_REF=<published-commit-sha>` to deploy the Matt Pocock Skills Reviewer, Design Decision Gate, and Test Quality Sentinel callers to `github/agentic-workflows`. The specified commit in `github/gh-aw` must contain all three published split reusable locks.

#### `upgrade`

Refresh repository setup and apply codemods to all workflows.

```bash wrap
gh aw upgrade                              # Refresh repository setup and upgrade workflows
gh aw upgrade --no-fix                     # Refresh repository setup (skip codemods, actions, and compilation)
gh aw upgrade --create-pull-request        # Upgrade and open a pull request
gh aw upgrade --jsonl                     # Emit machine-readable upgrade messages
gh aw upgrade --create-pull-request --auto-merge  # Upgrade, open a PR, and enable auto-merge
gh aw upgrade --org my-org --create-pull-request --auto-merge --yes  # Enable auto-merge per repository
gh aw upgrade --engine claude              # Override AI engine for compilation
gh aw upgrade --repo owner/repo            # Upgrade workflows in another repository
gh aw upgrade --audit                      # Run dependency health audit
gh aw upgrade --audit --json               # Dependency audit in JSON format
gh aw upgrade --org my-org --create-issue --yes  # Auto-accept per-repo confirmations (required in CI)
```

**Options:** `--dir/-d`, `--engine/-e`, `--repo/-r`, `--no-fix`, `--no-actions`, `--no-compile`, `--no-mcp`, `--no-skill`, `--disable-codemod`, `--create-pull-request`, `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge)), `--create-issue`, `--org`, `--enterprise`, `--repos`, `--interactive/-i`, `--dry-run`, `--concurrency`, `--replace-existing`, `--yes/-y`, `--audit`, `--json/-j`, `--jsonl`, `--approve`, `--pre-releases`

`--jsonl` uses the same [structured message contract](/gh-aw/specs/update-upgrade-jsonl-specification/) as `update`; it is separate from the dependency audit's `--json` format.

The dispatcher skill is updated by default. Legacy agent cleanup runs when a workflow uses Copilot (including when the engine is omitted) or `.github/agents/agentic-workflows.md` exists. The Copilot setup-steps workflow is created when a workflow uses Copilot, or updated if it already exists. An explicit `--engine` overrides workflow engine detection. Use `--no-mcp` or `--no-skill` to skip the corresponding file. The deprecated `--no-agent` flag remains accepted and skips legacy agent cleanup.

Org mode (`--org`) previews or creates upgrade pull requests across every repository in an organization. Use `--repos` to limit org mode to repositories matching one or more glob patterns, `--create-issue` to open an issue in each org repository with agentic workflows (requires `--org`), and `--yes/-y` to auto-accept org-mode upgrade confirmations (required in CI).

Upgrade also supports `--enterprise`, `--interactive`, `--dry-run`, `--concurrency`, and `--replace-existing`; see [organization and enterprise rollouts](#organization-and-enterprise-rollouts). Rollout workers use the currently running CLI version consistently across repositories; update the CLI before starting the rollout to target a newer compiler.

Upgrade rollouts scan every `.lock.yml` comment header in each selected repository's `.github/workflows` directory and read `compiler_version` from `gh-aw-metadata` before making changes. Reports show the sorted, distinct compiler versions per repository and across the rollout, including mixed-version repositories. Lock files without compiler metadata are reported as unknown; unreadable files or invalid metadata fail that repository's scan. The scan reads headers from the existing shallow sparse checkout, so it adds no per-lock-file GitHub API requests and does not read generated workflow bodies. Interactive results also display the detected versions as workers complete.

Org and enterprise upgrades skip repositories when every workflow has a lock file, every lock file has a known compiler version, and all versions match the running CLI's target version (with or without the `v` prefix). Dry-run reports and the live TUI show `skipped: compiler version matches`. Skipped repositories do not run the upgrade pipeline or create or replace PRs or issues, even with `--replace-existing`. Mixed versions, missing metadata, and uncompiled workflows remain eligible for upgrade; this check adds no GitHub API calls.

Repositories without `.github/workflows/*.md` files are also skipped before scanning lock-file metadata or running upgrades. Missing or empty workflow directories, YAML-only directories, and directories containing only `README.md` are reported as `skipped: no workflow Markdown files`.

Use `--disable-codemod` (repeatable) to skip specific codemod IDs during the embedded fix step. This flag is ignored when `--no-fix` is set.

Unlike `gh aw compile --fix`, `gh aw upgrade` runs codemods, action version updates, and workflow compilation by default and uses `--no-fix` to skip all three steps.

#### `env`

Manage compiler defaults as GitHub variables at repository, organization, or enterprise scope, and configure default OpenTelemetry export with `env otel`.

##### `env get [file]`

Download default compiler variables into a YAML file (`file.yml` by default).

```bash wrap
gh aw env get
gh aw env get defaults.yml --scope repo
gh aw env get org-defaults.yml --scope org --org my-org
gh aw env get ent-defaults.yml --scope ent --enterprise my-enterprise
```

**Options:** `--scope`, `--repo/-r`, `--org`, `--enterprise`

For repository scope, `--repo` currently accepts `owner/repo` only. To target GitHub Enterprise Server, select the host via `GH_HOST` rather than prefixing the repository with `[HOST/]`.

##### `env update [file]`

Upload default compiler variables from a YAML file (`file.yml` by default). Use `null` (or omit a field) to delete that variable in the selected scope.

```bash wrap
gh aw env update defaults.yml --scope repo
gh aw env update defaults.yml --scope org --org my-org --dry-run
gh aw env update defaults.yml --scope ent --enterprise my-enterprise --yes
```

**Options:** `--scope` (required), `--repo/-r`, `--org`, `--enterprise`, `--visibility`, `--yes/-y`, `--dry-run`

The `--visibility` flag sets access for newly created org or ent variables (`all`, `private`, or `selected`; default: `all`). Existing variables keep their current visibility. The flag is rejected with `--scope repo`.

For repository scope, `--repo` currently accepts `owner/repo` only. To target GitHub Enterprise Server, select the host via `GH_HOST` rather than prefixing the repository with `[HOST/]`.

##### `env otel`

Test an authenticated empty OTLP traces export, then configure the `GH_AW_DEFAULT_OTLP_ENDPOINT` and `GH_AW_DEFAULT_OTLP_HEADERS` Actions secrets and the `OTEL_EXPORTER_OTLP_PROTOCOL` and `GH_AW_OTEL_METRICS` Actions variables. This command changes GitHub settings without editing or compiling workflows.

```bash wrap
gh aw env otel
gh aw env otel --repo my-org/my-repo \
  --endpoint https://collector.example.com \
  --protocol http/protobuf --headers-stdin --yes < otlp-headers.txt
```

**Options:** `--scope`, `--repo/-r`, `--org`, `--enterprise`, `--endpoint`, `--protocol`, `--metrics`, `--headers-stdin`, `--yes/-y`, `--dry-run`, `--visibility`, `--selected`

Without target flags, the command uses the current repository. Repeat `--repo`, `--org`, or `--enterprise` for multiple targets; enterprise targets expand to visible organizations. `--visibility` defaults to `private` for this command, which configures secrets as well as variables, and is invalid for repository targets. In contrast, `env update` defaults to `all` for newly created variables. With `selected` visibility, repeat `--selected owner/repo` for an organization or `--selected org` for an enterprise.

Interactive header input is hidden. Noninteractive use requires `--endpoint`, `--headers-stdin`, and `--yes`; keep header credentials out of command arguments. `--protocol` defaults to `http/json`, and metrics are enabled unless `--metrics=false` is set.

With `--dry-run`, the command validates inputs and preflights GitHub access without probing the exporter or changing settings. It does not require `--yes`; noninteractive use still requires `--endpoint` and `--headers-stdin`.

The probe verifies route and credential acceptance, not span ingestion or connectivity from GitHub runners. Settings updates are not transactional: a failed write can leave export disabled until the command is rerun. See [Configure defaults in one command](/gh-aw/reference/open-telemetry/#configure-defaults-in-one-command) for endpoint constraints, access requirements, override checks, and recovery.

### Advanced

#### `connector`

Configure or test an experimental declarative connector using `gh aw connector <id> setup` or `gh aw connector <id> test`. Declarations are discovered at `.github/workflows/connectors/<id>.md`; `--file` selects a repository-owned declaration or import wrapper. There is no built-in provider catalog or fallback.

```bash wrap
gh aw connector linear setup
gh aw connector linear setup --repo owner/repo --phase agent
gh aw connector linear setup --input 'reader-secret="LINEAR_DEV_READ_KEY"'
```

`setup` displays binding types, endpoints, credential names, scopes, and provisioning guidance without reading or writing secret values. It is offline by default. Connector setup's `--repo/-r owner/repo` is a read-only check of repository secret and variable names and does not accept a host prefix; it prints suggested provisioning commands but does not run them. Missing settings are informational, while an inventory failure returns an error. Setup does not select capabilities or establish provider authorization.

`test` requires `--phase` and `--capability`. Agent/context read tests contact the declared provider with that phase's configured credentials. Safe-output tests always stage without credentials or provider requests. Trigger tests project native fixture JSON offline without deploying or enrolling a receiver. Test arguments must satisfy the declaration's types and exact resource grants.

**Binding options:** `--root` (default: detected Git root, otherwise current directory), `--file`, repeatable `--input name=JSON`, repeatable `--resource-grant resource=JSON-array`. Each `--resource-grant` replaces that resource's declared allowlist. The former `--grant` spelling is deprecated; use `--resource-grant` instead.

**Setup options:** `--repo` (setup only), `--phase` (optional credential-phase filter: `agent`, `context`, `safe-output`, or `inference`). The `inference` phase prints provisioning metadata; it is not supported by `test`.

**Test options:** `--phase` (`agent`, `context`, `safe-output`, or `trigger`), `--capability`, `--args` (JSON object; default `{}`), `--remote-tool` (exact hosted MCP method), `--native-event` (trigger discriminator), `--node-runtime` (trusted matching shared Node runtime; required for annotated safe-output content), `--timeout` (duration greater than zero and at most `20s`; default `20s`).

See [Local setup and conformance](/gh-aw/reference/connectors/#local-setup-and-conformance) for complete test examples and provisioning limits. The separate plural `gh aw connectors` command validates and inspects raw connector definitions and runs compiler-frozen plans in trusted hosts; use `gh aw connectors --help` and subcommand help for those low-level options.

#### `connectors`

Inspect experimental raw connector documents or run compiler-frozen plans in trusted hosts:

| Command | Behavior |
|---------|----------|
| `connectors validate <file>...` | Validate local connector definitions; `--json/-j` emits results as JSON. |
| `connectors schema <kind>` | Print the structural schema for `ConnectorSpec`, `ConnectorConnection`, or `ConnectorBinding`. |
| `connectors plan <binding>` | Validate a binding and print its frozen plan digest; `--root` sets the repository root for definition and connection paths (default: current directory). |
| `connectors serve` | Serve a compiler-frozen read-only connector over stdio MCP. |
| `connectors invoke <context\|safe-output> <operation>` | Execute a compiler-frozen operation with JSON arguments on stdin. |

Unlike `connector` setup and test, `connectors plan` defaults `--root` to the current directory even inside a Git repository. Set `--root` explicitly when running it from a subdirectory.

`invoke --allow-writes` authorizes a safe-output effect in the trusted host. `invoke --stage` validates and returns a safe-output intent without resolving credentials or making requests; it requires the `safe-output` phase and cannot be combined with `--allow-writes`. Serving and invocation require a compiler-frozen plan and appropriate host configuration.

#### `mcp`

Manage MCP (Model Context Protocol) servers in workflows. `mcp inspect` auto-detects mcp-scripts.

For HTTP servers, `mcp inspect` sends workflow headers only when the scheme, host, and port match the configured URL. It follows redirects to other destinations without those headers. If a server has moved and requires authentication, update its URL in the workflow.

```bash wrap
gh aw mcp list workflow                    # List servers for workflow
gh aw mcp list-tools --server github           # Find workflows that use the github MCP server
gh aw mcp list-tools workflow --server github  # List tools for a server in a specific workflow
gh aw mcp inspect                          # List workflows with MCP servers
gh aw mcp inspect workflow                 # Inspect and test servers
gh aw mcp inspect workflow --server github  # Inspect only one server
gh aw mcp inspect workflow --server github --tool create_issue  # Show one tool in detail
gh aw mcp inspect workflow --inspector      # Launch the MCP inspector
gh aw mcp inspect workflow --check-secrets  # Check required GitHub Actions secrets
gh aw mcp add                              # List available MCP servers from the registry
gh aw mcp add workflow server              # Add an MCP server to a workflow
gh aw mcp add workflow server --transport stdio   # Prefer stdio transport
gh aw mcp add workflow server --registry https://custom.registry.com/v1  # Use custom registry
gh aw mcp add workflow server --tool-id my-server  # Override the tool ID
```

**`mcp list-tools` options:** `--server` (required)

**`mcp inspect` options:** `--check-secrets`, `--inspector`, `--server`, `--tool`

**`mcp add` options:** `--transport`, `--registry`, `--tool-id`

See [MCPs Guide](/gh-aw/guides/mcps/).

#### `pr`

Pull request utilities. The `transfer` subcommand transfers a pull request between repositories. Running `gh aw pr` displays the group help.

##### `pr transfer`

Transfer pull request to another repository, preserving changes, title, and description.

```bash wrap
gh aw pr transfer <pr-url> --repo target-owner/target-repo
gh aw pr transfer <pr-url> --repo target-owner/target-repo --create-pull-request --auto-merge
```

**Options:** `--repo/-r`, `--create-pull-request` (only needed with `--auto-merge`; transfer always opens a pull request), `--pr-message` (see [pull request descriptions](#pull-request-descriptions)), `--auto-merge` (requires `--create-pull-request`; see [auto-merge requirements](#pull-request-auto-merge))

#### `mcp-server`

Run MCP server exposing gh-aw commands as tools. Spawns subprocesses to isolate GitHub tokens.

```bash wrap
gh aw mcp-server                      # stdio transport
gh aw mcp-server --port 8080          # HTTP server with SSE
gh aw mcp-server --validate-actor     # Enable actor validation
```

**Options:** `--port/-p` (HTTP server port), `--cmd` (custom subprocess command), `--allow-write-tools` (enable workflow-writing tools for trusted clients), `--validate-actor` (enforce actor validation for logs, audit, audit-diff, and enabled workflow-writing tools)

**Available Tools:** status, health, compile, logs, audit, audit-diff, checks, work-queue (read-only), mcp-inspect, add, update, fix

The `compile` tool uses a dedicated read-only mode with `--no-emit` by default; remote imports and nested body-level includes must already be cached, and container validation never pulls Docker images. Ordinary CLI `compile --no-emit` and `validate` retain import-cache population. Workflow-writing tools (`add`, `update`, and `fix`), emitted compilation, dry-run compilation, and external scanners require `--allow-write-tools`. Enable writes only for trusted MCP clients and workflow sources.

When `--validate-actor` is enabled, logs, audit, and audit-diff tools require write+ repository access via GitHub API (permissions cached for 1 hour). See [MCP Server Guide](/gh-aw/reference/gh-aw-as-mcp-server/).

#### `domains`

List network domains configured in agentic workflows.

```bash wrap
gh aw domains                           # List all workflows with domain counts
gh aw domains weekly-research           # List domains for specific workflow
gh aw domains --json                    # Output summary in JSON format
gh aw domains weekly-research --json    # Output workflow domains in JSON format
```

**Options:** `--json/-j`

When no workflow is specified, lists all workflows with a summary of allowed and blocked domain counts. When a workflow is specified, lists the main agent firewall's allowed and blocked domains, including domains expanded from named domain sets (e.g., `node`, `python`, `github`, `copilot`). These are static firewall rules, not a guarantee that the firewall is enabled. Caller-supplied `network_allowed` inputs may add runtime domains; threat detection uses a separate firewall policy.

### Utility Commands

#### `work-queue`

This experimental command inspects and operates the [Git-backed work queue](/gh-aw/reference/work-queue/). The alias `work` accepts the same subcommands and flags. Dispatchers claim and launch Work; workers bind and finish their own Claims. Operator commands publish as the repository administrator.

```bash wrap
gh aw work-queue state --repo owner/repo --json
gh aw work-queue inspect --repo owner/repo --work-id <work-id>
gh aw work-queue stats --repo owner/repo
```

**Persistent options:** `--repo/-r` (`owner/repo`; defaults to the current repository), `--branch` (queue branch, default `work-queue`), `--json/-j`.

**Subcommands:** `replay`, `stats`, `state`, `inspect`, `tui`, `submit-work`, `submit-graph`, `cancel-work`, `release`, `clear`, `compact`, `dispatch`, `graph`. Use `gh aw work-queue <subcommand> --help` for all subcommand-specific options.

| Subcommand | Options and behavior |
| --- | --- |
| `replay` (`read`) | Validates the ledger and lists Work states. `--sha` replays the ledger at a queue-branch commit (read only). `--run-id` or `--file` replays a captured activation snapshot (read only). `--pool` adds a scheduling prediction; `--max-claims` (default: 1), `--max-dispatches` (default: 1), and `--concurrency` (default: 1) bound it. |
| `stats` | Counts Work, Claims, and dispatches per pool. |
| `state` | `--graph`, `--pool`, `--state`, and `--search` filter rows; `--offset` (default: 0) and `--limit` (1–256, default: 80) paginate the result. |
| `inspect` | Exactly one of `--work-id` or `--claim-id` selects the Work or Claim; shows metadata, dependencies, dispatch, run, and effects. |
| `tui` (`interactive`) | Keyboard-driven Work/Claim browser with checked operator actions. |
| `submit-work` | `--file` reads the JSON payload object (`-` for stdin); `--worker-profile` (required) names the worker workflow. `--graph-id` sets the graph namespace (default: canonical payload SHA-256), `--node-key` the node identity (default: `root`), `--pool` the pool (default: `default`), and `--priority` 1–5 (default: 3; 1 is dispatched first). `--blocked-by` lists up to 64 Work IDs this Work waits for (comma-separated or repeated). |
| `submit-graph` | `--file` reads a JSON array of 1–256 complete `Work` operations, admitted atomically. |
| `cancel-work` | `--work-id` selects available Work (comma-separated or repeated, maximum 256); `--reason` defaults to `operator`. Claimed Work must be released first. |
| `release` | `--dispatch-id` selects a dispatch; `--reason` defaults to `operator`. Its open Claims' Work returns to the pool, or is cancelled after `max_attempts`. |
| `clear` | Releases every non-closed dispatch and cancels all available Work with reason `operator`. `--dry-run` previews without publishing. Refuses CI, including previews; mutations require interactive confirmation. |
| `compact` | Replaces the ledger with one Checkpoint commit; Git history keeps the prior log. `--min-lines` (default: 1) checkpoints only longer ledgers. |
| `dispatch <dispatcher>` | Runs a dispatcher workflow to claim and launch the next Work. `--dry-run` previews without launching; `--wait` waits for the dispatcher run, not for workers. |
| `graph` | `--pool` selects the pool (default: `default`). `--file` renders a local `work-queue.jsonl` (`-` for stdin) and needs no repository. |

`clear` does not stop running workflows: a late worker finds its Claims closed and cannot complete them. Completed Work and ledger history are retained. See [clearing unfinished Work](/gh-aw/reference/work-queue/#clear-unfinished-work) for operator procedures.

#### `version`

Print the current version and build information for the gh aw CLI extension.

```bash wrap
gh aw version
```

#### `completion`

Generate and manage shell completion scripts for tab completion.

```bash wrap
gh aw completion install              # Auto-detect and install
gh aw completion uninstall            # Remove completions
gh aw completion bash                 # Generate bash script
gh aw completion zsh                  # Generate zsh script
gh aw completion fish                 # Generate fish script
gh aw completion powershell           # Generate powershell script
```

**Shell arguments:** `bash`, `zsh`, `fish`, `powershell` — **Subcommands:** `install`, `uninstall`. See [Shell Completions](#shell-completions).

#### `project`

Create and manage GitHub Projects V2 boards.

##### `project new`

Create a new GitHub Project V2 owned by a user or organization with optional repository linking.

```bash wrap
gh aw project new "My Project" --owner @me                      # Create user project
gh aw project new "Team Board" --owner myorg                    # Create org project
gh aw project new "Bugs" --owner myorg --link myorg/myrepo     # Create and link to repo
gh aw project new "Project Q1" --owner myorg --with-project-setup # Create with standard views and fields
```

**Options:**
- `--owner` (required): Project owner - use `@me` for current user or specify organization name
- `--link`: Repository to link project to (format: `owner/repo`)
- `--with-project-setup`: Create standard project views and custom fields

**Token Requirements:**

> [!IMPORTANT]
> The default `GITHUB_TOKEN` cannot create projects. Use a Personal Access Token (PAT) with Projects permissions:
>
> - **Classic PAT**: `project` scope (user projects) or `project` + `repo` (org projects)
> - **Fine-grained PAT**: Organization permissions → Projects: Read & Write
>
> Configure via `GH_AW_PROJECT_GITHUB_TOKEN` environment variable or `gh auth login`. See [Authentication](/gh-aw/reference/auth/).

#### `hash-frontmatter`

Compute a deterministic SHA-256 hash of workflow frontmatter for detecting configuration changes.

```bash wrap
gh aw hash-frontmatter my-workflow.md
gh aw hash-frontmatter .github/workflows/audit-workflows.md
```

Includes all frontmatter fields, imported workflow frontmatter (BFS traversal), template expressions containing `env.` or `vars.`, and version information (gh-aw, awf, agents).

#### `parse`

`gh aw parse <file|->` accepts one local Markdown file path, or `-` to read exact Markdown content from stdin. File paths are used literally; workflow names are not resolved.

```bash wrap
gh aw parse /path/to/repo/.github/workflows/example.md
gh aw parse - < /path/to/repo/.github/workflows/example.md
git -C /path/to/repo show <commit>:.github/workflows/example.md | gh aw parse -
git -C /path/to/repo show <commit>:.github/workflows/example.md | gh aw parse - --base-dir /path/to/repo/.github/workflows
gh aw parse /path/to/repo/.github/workflows/example.md --resolve-repositories
```

On success, stdout contains one JSON object followed by a newline: the existing Markdown parser's frontmatter, without an envelope or Markdown body. Nested objects and arrays, including `if`, `imports`, and `on.workflow_dispatch.inputs`, are preserved. When `imports` is present, `resolved-imports` is an array of the transitive workflow import paths in dependency-first order, with duplicates removed. By default, it is empty when there are no workflow imports. Strings, booleans, numbers, and null remain their corresponding JSON scalar types; quoted YAML strings remain strings. Object key order is not part of the contract.

Missing fields remain absent. Missing or empty frontmatter returns `{}`. Top-level null frontmatter, malformed YAML, unclosed frontmatter, unreadable input, unresolved imports, import cycles, a conflicting `resolved-imports` field, and JSON output errors exit nonzero, with diagnostics on stderr. Parse, input, and import errors produce no JSON on stdout.

Imports use the compiler's resolver, including remote fetches, import-input substitution, and import processing rules. Remote workflow references must resolve to a commit and are cached temporarily for this invocation. Repository-only imports remain in `imports` but by default are not fetched or included in `resolved-imports`; the workflow checks them out at runtime. With `--resolve-repositories`, their refs are resolved to commit SHAs using the same resolver as workflow imports, and deduplicated `owner/repo@<sha>` references are appended to `resolved-imports` after workflow imports. An omitted ref defaults to `main`; an empty or unresolvable ref is an error. This resolves refs only, not repository files, and does not verify an already full-length SHA exists. Local imports are resolved relative to the file's directory, or the current directory for stdin; `--base-dir` overrides this base. Stdin supplies only the root content: local imports come from the current filesystem, not the supplied Git revision. The command does not validate the workflow schema, load project configuration, compile lock files, install, or execute workflows. Unknown frontmatter fields are retained.

#### `json-schema`

Print the JSON Schema for structured command output.

```bash wrap
gh aw json-schema audit        # Schema for gh aw audit --json
gh aw json-schema uas-dtw      # Schema for UAS DTW audit output
gh aw json-schema logs         # Schema for gh aw logs --json
gh aw json-schema logs-jsonl   # Schema for each gh aw logs --cached-jsonl line
```

**Schema arguments:** `audit`, `uas-dtw`, `logs`, `logs-jsonl`. The schema is written to stdout. See [JSON output schemas](/gh-aw/reference/audit/#json-output-schemas).

## Shell Completions

Enable tab completion for workflow names, engines, and paths. After running `gh aw completion install`, restart your shell or source your configuration file.

### Manual Installation

```bash wrap
# Bash
gh aw completion bash > ~/.bash_completion.d/gh-aw && source ~/.bash_completion.d/gh-aw

# Zsh
gh aw completion zsh > "${fpath[1]}/_gh-aw" && compinit

# Fish
gh aw completion fish > ~/.config/fish/completions/gh-aw.fish

# PowerShell
gh aw completion powershell | Out-String | Invoke-Expression
```

## Advanced and enterprise setup

<details>
<summary><strong>GitHub Enterprise Server support</strong></summary>

### GitHub Enterprise Server support

For GitHub Enterprise Server deployments:

```bash wrap
export GH_HOST="github.enterprise.com"                           # Set hostname
gh auth login --hostname github.enterprise.com                   # Authenticate
gh aw logs workflow --repo github.enterprise.com/owner/repo      # Use with commands
```

For GHE Cloud with data residency (`*.ghe.com`), see the dedicated [Debugging GHE Cloud guide](/gh-aw/troubleshooting/debug-ghe/).

Repository-scope `gh aw add` and `gh aw init` detect the enterprise host from the git remote when creating pull requests. This does not apply to org and enterprise `gh aw update` or `gh aw upgrade` rollouts: on GHES, set `GH_HOST` explicitly or opt in to using the checkout's origin host with `GH_AW_ALLOW_UNTRUSTED_GH_HOST=1`. See [Organization and enterprise rollouts](#organization-and-enterprise-rollouts) for details.

`gh aw audit` and `gh aw add-wizard` also detect the enterprise host from the git remote, so running them inside a GHES repository usually does not require setting `GH_HOST` manually.

#### Configuring `gh` CLI on GHES

The compiled agent job automatically runs `configure_gh_for_ghe.sh` before the agent starts. The script reads `GITHUB_SERVER_URL` and configures `gh` for that host, so the agent can use `gh` commands on GHES without extra setup.

Custom workflow jobs and the safe-outputs job also derive `GH_HOST` from `GITHUB_SERVER_URL` at startup. On github.com this is a no-op; on GHES or GHEC it ensures `gh` targets the correct instance automatically.

For custom `steps:` that need to configure `gh`, run the setup action earlier in the same job, then use the helper script:

```yaml wrap
steps:
  - name: Configure gh for GHE
    env:
      GH_TOKEN: ${{ github.token }}
    run: source "${RUNNER_TEMP}/gh-aw/actions/configure_gh_for_ghe.sh"

  - name: Fetch repository data
    env:
      GH_TOKEN: ${{ github.token }}
    run: |
      gh issue list --state open --limit 500 --json number,labels
      gh pr list --state open --limit 200 --json number,title
```

By default, the setup action copies the script to `${RUNNER_TEMP}/gh-aw/actions/`. On enterprise hosts, the script requires `GH_TOKEN` and exports `GH_HOST`.

> [!NOTE]
> Custom steps run outside the agent firewall sandbox and have access to standard GitHub Actions environment variables including `GITHUB_SERVER_URL`, `GITHUB_TOKEN`, and `GH_TOKEN`.
</details>

## Debug Logging

Enable detailed debugging with namespace, message, and time diffs:

```bash wrap
DEBUG=* gh aw compile                # All logs
DEBUG=cli:* gh aw compile            # CLI only
DEBUG=*,-tests gh aw compile         # All except tests
```

Use `--verbose` for user-facing detail.

## Smart Features

### Fuzzy Workflow Name Matching

Typos in workflow names trigger suggestions based on Levenshtein distance.

```bash wrap
gh aw compile audti-workflows
# ✗ workflow file not found
# Did you mean: audit-workflows?
```

Supported in `compile`, `enable`, `disable`, `logs`, and `mcp` commands.

## Troubleshooting

| Issue | Solution |
|-------|----------|
| `command not found: gh` | Install from [cli.github.com](https://cli.github.com/) |
| `extension not found: aw` | Run `gh extension install github/gh-aw` |
| Compilation fails with YAML errors | Check indentation, colons, and array syntax in frontmatter |
| Workflow not found | Check typo suggestions or run `gh aw status` to list available workflows |
| Permission denied | Check file permissions or repository access |
| Trial creation fails | Check GitHub rate limits and authentication |

See [Common Issues](/gh-aw/troubleshooting/common-issues/) and [Error Reference](/gh-aw/troubleshooting/errors/) for detailed troubleshooting.

## Learn More

- [Quick Start](/gh-aw/setup/quick-start/) for your first workflow
- [Frontmatter](/gh-aw/reference/frontmatter/) for configuration options
- [Adding Existing Workflows](/gh-aw/setup/working-with-workflows/#adding-existing-workflows) for installing workflows from other repositories
- [Security Guide](/gh-aw/introduction/architecture/) for security best practices
- [MCP Server Guide](/gh-aw/reference/gh-aw-as-mcp-server/) for MCP server configuration
- [Agent Factory](/gh-aw/agent-factory-status/) for agent factory status
