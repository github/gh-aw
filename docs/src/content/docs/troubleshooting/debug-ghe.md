---
title: Debugging GHE Cloud with Data Residency
description: Step-by-step guide for setting up and debugging agentic workflows on GitHub Enterprise Cloud with data residency (*.ghe.com).
sidebar:
  order: 300
---

This guide walks you through setting up and running agentic workflows on **GitHub Enterprise Cloud with data residency** (`*.ghe.com`). It reflects the configuration needed as of `gh aw` **v0.61.1+** for enterprises using data residency in the EU or other regions.

For an existing failed run, start with the [debugging bootstrap](https://github.com/github/gh-aw/blob/main/.github/aw/debug-bootstrap.md)
and [shared debugging strategy](https://github.com/github/gh-aw/blob/main/.github/aw/debug-agentic-workflow.md),
using the full `https://yourorg.ghe.com/OWNER/REPO/actions/runs/RUN_ID` URL.
Those instructions own setup, evidence collection, review, and live-execution
gates; this page adds enterprise-specific configuration, not a separate debug loop.
The v0.61.1 references describe historical support, not a recommended current version.

> [!TIP]
> For data residency, set `engine.api-target` to `copilot-api.yourorg.ghe.com` (recommended), or set `GITHUB_COPILOT_BASE_URL` in `engine.env`. For the AWF api-proxy target, the compiler prefers `api-target`, then `GITHUB_COPILOT_BASE_URL`, then a literal BYOK `COPILOT_PROVIDER_BASE_URL`.

Based on the debugging discussion in [github/gh-aw#18480](https://github.com/github/gh-aw/issues/18480).

## Prerequisites

For new-repository setup, use a supported `gh aw` version following the
[bootstrap's CLI checks](https://github.com/github/gh-aw/blob/main/.github/aw/debug-bootstrap.md#2-check-the-cli-and-run-identity).
You need a repository on your GHE Cloud data residency instance (for example,
`yourorg.ghe.com`), Copilot enabled for your enterprise, and `gh` authenticated
against your GHE host:

```bash
gh auth login --hostname yourorg.ghe.com
```

## Setup

These steps create a new workflow. For an existing failure, skip initialization
and creation and continue with [Troubleshooting](#troubleshooting).

### Step 1: Initialize Your Repository

```bash
GH_HOST=yourorg.ghe.com gh aw init
```

### Step 2: Add a Workflow

```bash
GH_HOST=yourorg.ghe.com gh aw add-wizard githubnext/agentics/repo-assist
```

Follow the prompts to configure the workflow for your repository.

### Step 3: Configure the Engine for GHE (Critical)

Open the generated workflow `.md` file (e.g., `.github/workflows/repo-assist.md`) and set the recommended `engine.api-target` in the YAML frontmatter to your enterprise's Copilot API subdomain:

```aw
engine:
  id: "copilot"
  api-target: "copilot-api.yourorg.ghe.com"
```

Alternatively, set `GITHUB_COPILOT_BASE_URL` in `engine.env`:

```aw
engine:
  id: "copilot"
  env:
    GITHUB_COPILOT_BASE_URL: "https://copilot-api.yourorg.ghe.com"
```

Replace `yourorg` with your enterprise's slug — the subdomain portion of `yourorg.ghe.com`. For the AWF api-proxy target, the compiler prefers `api-target`, then `GITHUB_COPILOT_BASE_URL`, then a literal BYOK `COPILOT_PROVIDER_BASE_URL`. If both data-residency settings are present, `api-target` determines the proxy target; keep their hosts consistent.

On GHE Cloud with data residency, Copilot inference runs on a dedicated subdomain (`copilot-api.yourorg.ghe.com`) rather than the default `api.githubcopilot.com`. In a non-BYOK configuration, without either data-residency setting, the AWF api-proxy routes requests to the wrong host, resulting in authentication failures.

See [Enterprise API Endpoint](/gh-aw/reference/engines/#enterprise-api-endpoint-api-target) for full `api-target` documentation.

### Step 4: Compile

```bash
GH_HOST=yourorg.ghe.com gh aw compile repo-assist
```

The compiler (v0.61.1+) automatically adds your GHE domains (`api.yourorg.ghe.com`, `copilot-api.yourorg.ghe.com`) to the firewall allow-list, sets `--copilot-api-target` for the AWF api-proxy, and configures `GH_HOST` so the `gh` CLI targets the correct host.

### Step 5: Publish and Test Within the Shared Gates

Follow the shared [branch-testing path](https://github.com/github/gh-aw/blob/main/.github/aw/debug-agentic-workflow.md#test-workflow-changes-from-a-branch).
For debugging, first use `gh aw compile repo-assist --dry-run` under the
[compilation guide](https://github.com/github/gh-aw/blob/main/.github/aw/debug-compilation.md).
Review the resulting source and diagnostic lock together before any permitted
live dry-run test, then publish that exact pair to the authorized feature branch.
The dispatch command selects a ref; it does not enable dry-run protections:

```bash
GH_HOST=yourorg.ghe.com gh aw run repo-assist --ref REVIEWED_BRANCH
```

Compilation alone does not authorize execution. A general debugging request does
not authorize this command, and explicit no-dispatch rules take precedence.

## Troubleshooting

Use your existing coding-agent session and the shared debugging route; a local
Copilot CLI is optional assistant setup, not a required diagnostic or a test of
the workflow's engine. Only if starting a new local assistant, check host
authentication metadata and launch Copilot:

```bash
GH_HOST=yourorg.ghe.com gh auth status
GH_HOST=yourorg.ghe.com copilot
```

Invoke the `agentic-workflows` skill and provide the existing failed run, for example:

```text
Debug this workflow run using https://raw.githubusercontent.com/github/gh-aw/main/debug.md

Run URL: https://yourorg.ghe.com/OWNER/REPO/actions/runs/RUN_ID
```

Copilot can inspect your workflow files, existing run logs, and `gh aw audit`
output without dispatching another run. Never send enterprise credentials to
the public raw-content host used for gh-aw guidance.

### Common Errors

#### "Authentication failed"

```
Error: Authentication failed
Your GitHub token may be invalid, expired, or lacking the required permissions.
```

**Possible cause**: Missing or incorrect endpoint settings route inference to the
wrong endpoint. Check `api-target` and `GITHUB_COPILOT_BASE_URL` using the precedence in Step 3. Compare the failed revision and existing api-proxy/authentication
logs before attributing the error; token-source and permission failures can
produce similar symptoms.

**Fix when confirmed**: Configure the correct endpoint using one of the settings in Step 3. For example:

```aw
engine:
  id: "copilot"
  api-target: "copilot-api.yourorg.ghe.com"
```

Test the source change first with
`GH_HOST=yourorg.ghe.com gh aw compile WORKFLOW --dry-run`
under the shared compilation and review gates.

#### "none of the git remotes point to a known GitHub host"

**Cause**: `GH_HOST` is not set. The `gh` CLI doesn't recognize your GHE instance as a GitHub host.

**Fix**: Use the supplied enterprise host for CLI evidence reads and inspect the
failed revision's generated `GH_HOST` configuration. Follow the bootstrap's
version checks; do not upgrade an intentional pin based on this symptom alone.

#### "Not Found" during checkout steps

**Cause**: The lock file is trying to access `github.com` repositories with your GHE-scoped token. This can happen with local builds of the compiler that use `actions/checkout` instead of the published `github/gh-aw-actions` action reference.

**Fix when confirmed**: Inspect the checkout action reference in the failed lock
and compiler provenance. Test the source with a trusted installed compiler rather
than executing an unreviewed local build:

```bash
GH_HOST=yourorg.ghe.com gh aw compile <workflow-name> --dry-run
```

See also [Copilot GHES: Common Error Messages](/gh-aw/troubleshooting/common-issues/#copilot-ghes-common-error-messages) for additional error patterns.

### Advanced: Testing Copilot on the Runner Directly

First compare existing installation, authentication, firewall, and api-proxy
logs to identify the failing boundary. Do not hand-edit generated locks or run
Copilot outside AWF to bypass isolation. If component reproduction is necessary,
use the shared strategy's reviewed, isolated test bindings and fixtures; leave
hosted credentials and runner behavior unverified until an authorized live test.

### Advanced: Capturing HTTP Traffic

Prefer existing firewall and api-proxy artifacts. If additional HTTP diagnostics
are necessary, review a separate diagnostic source change under the shared
strategy before executing or publishing it. Do not hand-edit the Execute step.
Copilot's Node.js runtime supports these diagnostic environment variables:

```yaml
env:
  NODE_DEBUG: fetch,undici
  UNDICI_DEBUG: full
```

> [!IMPORTANT]
> The Copilot CLI uses Node.js `fetch()`/`undici` internally, not the built-in `http`/`https` modules. Setting `NODE_DEBUG=http,https` will capture nothing. You must use `UNDICI_DEBUG=full`.

Treat captured headers, bodies, and authorization URLs as sensitive; keep raw
captures private and redact before reuse. Traffic may include these domains on
data residency:

| Domain | Purpose |
|--------|---------|
| `api.yourorg.ghe.com` | REST API, Copilot auth (`/copilot_internal/user`) |
| `copilot-api.yourorg.ghe.com` | Inference, model listing, MCP |
| `copilot-telemetry-service.yourorg.ghe.com` | Telemetry |
| `api.githubcopilot.com` | Shared Copilot services |

### Advanced: Checking Firewall Logs

Download the workflow run artifacts and inspect `sandbox/firewall/logs/squid-logs/access.log`, or `sandbox/firewall/logs/access.log` when AWF writes directly to the configured proxy logs directory (including ARC DinD with the pinned AWF version). Each line shows whether a domain was allowed (`TCP_TUNNEL` or `TCP_MISS`) or blocked (`TCP_DENIED`). Verify that your `yourorg.ghe.com` domains appear as allowed.

## Required Domains Reference

For GHE Cloud with data residency, this table covers agent-firewall hosts reachable from inside the AWF sandbox only. The compiler adds most of these automatically when the endpoint is configured as in Step 3. Runner egress is separate; see the [self-hosted runner network requirements](/gh-aw/reference/self-hosted-runners/#network) or [ARC DinD network requirements](/gh-aw/reference/arc-dind-copilot-agent/#network-requirements).

| Domain | Auto-added by compiler? | Required for |
|--------|:-----------------------:|-------------|
| `yourorg.ghe.com` | ✅ | Git, web UI |
| `api.yourorg.ghe.com` | ✅ | REST API, Copilot auth |
| `copilot-api.yourorg.ghe.com` | ✅ | Inference, models, MCP |
| `copilot-telemetry-service.yourorg.ghe.com` | ❌ (add manually if needed) | Telemetry |

To add the telemetry domain manually:

```aw
network:
  allowed:
    - defaults
    - copilot-telemetry-service.yourorg.ghe.com
```
