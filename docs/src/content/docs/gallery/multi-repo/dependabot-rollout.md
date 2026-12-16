---
title: 'Automated Dependabot Rollout'
description: Roll out a customized Dependabot configuration across many repositories using an orchestrator and worker workflow pair from a central control repository.
sidebar:
  badge: { text: 'Multi-Repo', variant: 'note' }
---

This example uses the [central control plane pattern](/gh-aw/patterns/central-repo-ops/#using-a-central-control-repository) to roll out Dependabot across 100 repositories. An **orchestrator** filters and prioritizes target repositories, then dispatches a **worker** that analyzes each repo and creates a customized pull request. Both workflows live in one private control repository.

## How It Works

```mermaid
flowchart LR
    subgraph central["Central control repo"]
        WeeklySchedule([Weekly schedule]) --> Orchestrator[Orchestrator\nfilter & prioritize]
    end
    Orchestrator -->|dispatch_workflow| WorkerRepoA[Worker: Repo A\ncreate PR]
    Orchestrator -->|dispatch_workflow| WorkerRepoB[Worker: Repo B\ncreate PR]
    Orchestrator -->|dispatch_workflow| WorkerRepoN[Worker: Repo N\ncreate PR]
```

## Setup

### 1. Create the Orchestrator

In your central control repository, create `.github/workflows/dependabot-rollout-orchestrator.md`:

```aw wrap
---
on:
  schedule: weekly on monday

tools:
  github:
    github-token: ${{ secrets.GH_AW_READ_ORG_TOKEN }}
    toolsets: [repos]

safe-outputs:
  dispatch-workflow:
    workflows: [dependabot-rollout]
    max: 5
---

# Dependabot Rollout Orchestrator

Categorize and orchestrate Dependabot rollout across repositories.

**Target repos**: All repos in the organization

## Task

1. **Filter** - Parse repos (from input or variable), check each for existing `.github/dependabot.yml`, keep only repos without it

2. **Categorize** - Read repo contents to assess complexity:
   - Simple: Single package.json, <50 dependencies, standard structure
   - Complex: Multiple package.json files, >100 deps, or multiple ecosystems
   - Conflicting: Has Renovate config or custom update scripts
   - Security: Open security alerts or public with dependencies

3. **Prioritize** - Order repos by rollout preference: simple → security → complex → conflicting

4. **Dispatch** - Dispatch `dependabot-rollout` worker for every prioritized repository

5. **Summarize** - Report total candidates, categorization breakdown, selected repos with rationale
```

### 2. Create the Worker

Create `.github/workflows/dependabot-rollout.md` in the same repository. It checks out each target repo with `checkout:` and creates a customized PR (or issue) through cross-repo safe outputs:

````aw wrap
---
on:
  workflow_dispatch:
    inputs:
      target_repo:
        description: 'Target repository (owner/repo format)'
        required: true
        type: string

run-name: Dependabot rollout for ${{ github.event.inputs.target_repo }}

concurrency:
  group: gh-aw-${{ github.workflow }}-${{ github.event.inputs.target_repo }}

engine:
  concurrency:
    group: gh-aw-copilot-${{ github.workflow }}-${{ github.event.inputs.target_repo }}

checkout:
  repository: ${{ github.event.inputs.target_repo }}
  github-token: ${{ secrets.ORG_REPO_CHECKOUT_TOKEN }}
  current: true

permissions:
  contents: read
  issues: read
  pull-requests: read

tools:
  github:
    github-token: ${{ secrets.GH_AW_READ_ORG_TOKEN }}
    toolsets: [repos]

safe-outputs:
  github-token: ${{ secrets.GH_AW_CROSS_REPO_PAT }}
  create-pull-request:
    target-repo: ${{ github.event.inputs.target_repo }}
    title-prefix: '[dependabot] '
    max: 1
  create-issue:
    target-repo: ${{ github.event.inputs.target_repo }}
    title-prefix: '[dependabot-config] '
    max: 1
---

# Intelligent Dependabot Configuration

You are creating a **customized** Dependabot configuration for this repository, not a generic template.

**Target Repository**: ${{ github.event.inputs.target_repo }}

## Step 1: Analyze Repository

**Check for conflicts:**

- Does `.github/dependabot.yml` already exist? → Stop, create issue explaining it exists
- Does `.github/renovate.json` or `renovate.json` exist? → Create issue about migrating from Renovate
- Are there custom dependency update scripts? → Create issue suggesting Dependabot alternative

**Analyze package manager complexity:**

For **npm** (if package.json exists):

- Count total dependencies (dependencies + devDependencies)
- Check for monorepo: Are there multiple package.json files in subdirectories?
- Simple: <20 dependencies, single package.json
- Complex: >100 dependencies OR monorepo structure

For **Python** (requirements.txt, setup.py, pyproject.toml), count dependencies and check for multiple requirement files. For **Go** (go.mod), note its presence. For **GitHub Actions** (.github/workflows/*.yml), count workflow files.

**Security context:** use GitHub tools to check for open security alerts. If critical alerts exist, prioritize security updates.

## Step 2: Create Customized Configuration

Create a config that matches your analysis:

### Simple Repository (<20 npm deps, no monorepo)

```yaml
version: 2
updates:
  - package-ecosystem: "npm"
    directory: "/"
    schedule:
      interval: "daily"  # Low complexity = more frequent
  - package-ecosystem: "github-actions"
    directory: "/"
    schedule:
      interval: "weekly"
```

### Complex Repository (>100 deps OR security alerts)

```yaml
version: 2
updates:
  - package-ecosystem: "npm"
    directory: "/"
    schedule:
      interval: "weekly"  # High complexity = less frequent
    groups:
      production:
        patterns: ["*"]
        exclude-patterns: ["@types/*", "@jest/*"]
      dev-dependencies:
        patterns: ["@types/*", "@jest/*", "eslint*"]
```

### Monorepo (multiple package.json)

```yaml
version: 2
updates:
  - package-ecosystem: "npm"
    directory: "/packages/frontend"
    schedule:
      interval: "weekly"
  - package-ecosystem: "npm"
    directory: "/packages/backend"
    schedule:
      interval: "weekly"
```

## Step 3: Deliver Configuration

**If config is straightforward (no Renovate conflict):**

- Create `.github/dependabot.yml` with your customized config
- Create pull request with:
  - Title: "[dependabot] Add customized Dependabot configuration"
  - Body explaining: dependency count, why weekly vs daily, grouping strategy, etc.

**If Renovate detected:**

- Create issue explaining migration benefits and including the proposed config

**If no package managers found:**

- Create issue: "No supported package managers detected"

## Explain Your Reasoning

In the PR or issue body, explain **why** you chose this configuration.
````

Compile both workflows with `gh aw compile`, then create the secrets below.

### 3. Create Secrets

Create these fine-grained PATs, scoped to the target repositories (see [Authentication](/gh-aw/reference/auth/) for full setup):

| Secret | Permissions | Purpose |
|--------|-------------|---------|
| `ORG_REPO_CHECKOUT_TOKEN` | `Contents: Read & write`, `Actions: Read & write` | Checkout target repos |
| `GH_AW_CROSS_REPO_PAT` | `Contents: Write`, `Issues: Write`, `Pull Requests: Write` | Create PRs and issues |
| `GH_AW_READ_ORG_TOKEN` | `Contents: Read-only` | Read org repos in orchestrator and worker |

## Running the Rollout

The orchestrator runs every Monday and dispatches up to 5 workers per run. To trigger it manually:

```bash
gh workflow run dependabot-rollout-orchestrator.lock.yml
```

Monitor progress in Actions and in the PRs or issues created in each target repository.

## Best Practices

During the initial rollout, keep `max: 5`, use the `[dependabot]` title prefix so PRs are easy to filter, rely on `concurrency` groups to prevent duplicate worker runs, and review a few worker PRs before expanding.

## Learn More

See [MultiRepoOps](/gh-aw/patterns/multi-repo-ops/) (other control-plane topologies), [Feature Synchronization](/gh-aw/gallery/multi-repo/feature-sync/) (upstream-to-downstream sync), [Cross-Repository Issue Tracking](/gh-aw/gallery/multi-repo/issue-tracking/) (hub-and-spoke), [Cross-Repository Operations](/gh-aw/reference/cross-repository/) (checkout and `target-repo`), [Authentication](/gh-aw/reference/auth/) (PATs and GitHub Apps), and [Safe Outputs](/gh-aw/reference/safe-outputs/).
