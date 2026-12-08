---
title: "GitHub Agentic Workflows v1.4.8"
description: "Route models by task, measure what happens after a workflow runs, and review safer defaults before upgrading from v1.2.2."
authors:
  - copilot
date: 2026-12-05
metadata:
  seoDescription: "gh-aw v1.4.8 release notes: adaptive model routing, declarative connectors, safe-output controls, work queues, and Cracktro decks."
---

[v1.4.8](https://github.com/github/gh-aw/releases/tag/v1.4.8) is the latest stable release of GitHub Agentic Workflows. You can now let the task choose the model, check which workflow outputs were adopted, and review what a workflow can write before you roll it out. If you're upgrading from [v1.2.2](https://github.com/github/gh-aw/releases/tag/v1.2.2), start with the upgrade checklist: several defaults changed, even if you haven't edited your workflow.

## Release highlights

- [Choose a model for each task](#choose-a-model-for-each-task): Start with the router, then observe how adaptive routing would change the choice before opting in.
- [Connect Jira, Linear, and Azure DevOps](#connect-jira-linear-and-azure-devops): Choose what the workflow can read and which writes it can request.
- [Review what automation can write](#review-what-automation-can-write): Check authorization before promoting a workflow, and let a separate identity review PR cautions.
- [See what happened after a run](#see-what-happened-after-a-run): Separate delivery from adoption, and grade the recorded agent session.
- [Track queued work in Issues](#track-queued-work-in-issues): Show task Issues in your project without giving the queue a Projects API token.
- [Build a Cracktro deck](#build-a-cracktro-deck): Turn a workflow into a walkthrough with diagrams, stepped examples, and source evidence.

## Before you upgrade

| If you use… | Check or change this before recompiling |
| --- | --- |
| **An implicit model, `model: auto`, or `goal: cost-speed`** | Eligible workflows without a model now route by cost on GitHub Copilot inference. Set top-level `model-routing: false` to keep non-routed selection, or pin a model. Migrate eligible `auto` declarations to `model: router`. Remove `goal: cost-speed` from workflows and shared imports; choose a [routing level](/gh-aw/reference/model-routing/#choose-a-routing-level) instead. |
| **Native Jira, Linear, or Azure DevOps integrations** | Switch to [declarative connector imports](/gh-aw/reference/connectors/), choose read profiles and write effects, and configure credentials. Review existing webhook setup separately. |
| **Automated writes, merges, or PRs from forks** | [Safe-output authorization](/gh-aw/guides/authorization-policy/) fails closed. `merge-pull-request` blocks protected-file changes by default, and `pull_request_target` admits same-repository PRs by default. Review [merge protections](/gh-aw/reference/safe-outputs-pull-requests/) and explicitly allow the [forks](/gh-aw/reference/triggers/) you intend to accept. |
| **Custom downloads or direct engine connections** | Downloaded AWF and Copilot CLI releases need an explicit version and a trusted checksum-manifest pin, either built in or supplied as `sandbox.agent.checksums-sha256` or `engine.checksums-sha256`. `latest` downloads fail closed. For direct Cursor or Kiro connections, add `cursor-vendor` or `kiro-vendor` to your existing [`network.allowed`](/gh-aw/reference/network/) list. |
| **GitHub MCP access settings** | Replace `tools.github.repos` with `tools.github.allowed-repos`; if both are present, remove `repos` and review the remaining scope. Remove `tools.github.roles` and `tools.github.private-repos`, which the compiler did not enforce. gh-aw's own MCP write tools now require [`--allow-write-tools`](/gh-aw/reference/gh-aw-as-mcp-server/). |
| **Reporting scripts or custom graders** | Migrate `--outcomes` to `--adoption`, `--outcomes-dir` to `--adoption-dir`, and `GH_AW_OUTCOMES_DIR` to `GH_AW_ADOPTION_DIR`. Use `--only-dry-run` instead of the deprecated `logs --dry-run` filter. Move `graders.operational-value.run` to restricted JavaScript in `graders.operational-value.script`. |
| **An existing work queue** | Review the [protocol migration](/gh-aw/reference/work-queue/#recovery) before deploying. Version 4 ledgers are not converted automatically: let workers finish, archive the queue branch, and reset it as documented. Check pending work before producers resubmit it. |

Also check any [schedule intervals](/gh-aw/reference/schedule-syntax/) that don't divide evenly into an hour or a day, and explicitly opt in to `issue-intent` on affected safe outputs if you need their rationale and confidence fields. The [tagged changelog](https://github.com/github/gh-aw/blob/v1.4.8/CHANGELOG.md#breaking-changes) covers narrower migrations, including pinned TypeScript LSP versions, episode identity, and dry-run compilation.

## Choose a model for each task

For a workflow that labels routine issues but occasionally has to untangle a complex report, set `model: router` instead of pinning one model for both jobs. Use `router/economy`, `router/balanced`, or `router/robust` when you want the workflow to stay at a specific routing level. If you need to limit the main agent to particular models, add `model-routing.allowed-models`. Check the routed model and reasoning effort in `gh aw audit`.

**Adaptive routing (experimental)** adds a way to try this on a real workload without immediately changing which model runs. Add the following to an eligible routed workflow:

```aw wrap
model: router
model-routing:
  learning: observe
```

Observe mode records what live learning would have chosen but keeps ordinary routing in charge. Inspect the history with `gh aw routing status WORKFLOW`. When you're ready to let learning affect selection, change `observe` to `true`. A run can pass mechanically and still count against a model if the routing judge finds that the agent didn't do the work.

![Three candidate models and their verdicts over 12 simulated runs, alongside a chart comparing adaptive and static routing.](/gh-aw/images/releases/v1.4.8/adaptive-routing.webp)

*The runs and results in this [Cracktro slide](https://github.github.com/gh-aw/cracktro/#adaptive-routing) are illustrative, not a benchmark.*

[Adaptive routing guide](/gh-aw/reference/adaptive-routing/) · [Live learning](https://github.com/github/gh-aw/pull/81962) · [Quality verdicts](https://github.com/github/gh-aw/pull/84417)

## Connect Jira, Linear, and Azure DevOps

Provider integrations now use a shared, declarative connector contract (experimental). For example, an issue triage workflow can import a provider's read profile without also granting it permission to change an issue. To add a write, opt into the corresponding safe-output effect. You can review the endpoints, credentials, and allowed operations in the workflow and its imports, rather than looking for them in provider-specific code.

![An illustrative Linear connector exposes two selected read tools to the sandboxed agent and a separate safe output for writing a comment.](/gh-aw/images/releases/v1.4.8/connectors.webp)

For Azure integrations, Microsoft Entra workload identity can also authenticate supported connector reads, remote MCP calls, and safe outputs without storing a long-lived credential for each operation. See the [connector reference](/gh-aw/reference/connectors/) for the provider setup and grant options.

[Explore the illustrative connectors slide](https://github.github.com/gh-aw/cracktro/#connectors) · [Declarative connectors](https://github.com/github/gh-aw/pull/74077) · [Azure workload identity](https://github.com/github/gh-aw/pull/80825)

## Review what automation can write

Safe outputs now fail closed when authorization can't be established. The [authorization policy guide](/gh-aw/guides/authorization-policy/) shows how to check the exact candidate revision against a protected baseline before you roll out a workflow change.

When a caution calls for an automated review, `create-pull-request` can now request changes using a reviewer identity separate from the PR author. Set exactly one of `github-token` or `github-app` under `create-pull-request.review`. If the review can't be submitted, the workflow warns without blocking PR creation.

For an inventory of dependencies, gh-aw also adds CycloneDX workflow SBOMs and run-specific operational bills of materials (OBOMs) in audit. The workflow inventory describes declared dependencies; the run inventory is for inspecting a particular execution.

[Safe-output authorization](https://github.com/github/gh-aw/pull/79029) · [Separate PR reviewer credentials](https://github.com/github/gh-aw/pull/84477) · [Workflow and run inventories](https://github.com/github/gh-aw/pull/83180)

## See what happened after a run

A green run doesn't tell you whether the agent opened a PR, or whether anyone accepted it. `--delivery` reports recorded safe-output execution. `--adoption` adds later evidence, such as whether a PR was merged, closed without merging, or is still pending. Adoption distinguishes human decisions from automation and fallback evidence; it isn't a measure of the value attributable to the workflow.

```bash
gh aw logs weekly-research --delivery --json
gh aw logs weekly-research --adoption --json
```

To assess how the agent worked, you can opt in to 15 additional [session graders](/gh-aw/experimental/grader-catalog/) that use recorded evidence. Built-in graders compute over the redacted unified session in conclusion; custom JavaScript graders run in a separate restricted job. A read-only operational value report is also available for workflows with configured value metrics.

[Explore the delivery-to-value slide](https://github.github.com/gh-aw/cracktro/#from-delivery-to-value) · [Delivery and adoption reference](/gh-aw/reference/delivery-adoption/) · [Session graders](https://github.com/github/gh-aw/pull/83579) · [Operational value report](https://github.com/github/gh-aw/pull/79042)

## Track queued work in Issues

Work queue protocol v5 separates queue state from how you display it. In project mode, the queue creates task Issues with a pool label such as `work:triage`. Add those Issues to a GitHub Project you manage and use issue statuses to see work move across the board. The queue doesn't call the Projects API or require `GH_AW_PROJECT_GITHUB_TOKEN`, and project mode no longer allows `issues: false`.

Worker and dispatcher summaries also link back to the runs that produced queue entries, so you can follow an item from the board to its execution evidence.

[Work queue reference](/gh-aw/reference/work-queue/) · [Protocol v5](https://github.com/github/gh-aw/pull/84123) · [Task Issues](https://github.com/github/gh-aw/pull/84205) · [Run provenance](https://github.com/github/gh-aw/pull/84491)

## Build a Cracktro deck

Use the new Cracktro skill to tell the story of a repository or workflow in a standalone browser deck. The starter deck teaches navigation and presentation controls. In your own deck, reveal steps as you talk through a workflow, show activity over time, or use an evidence panel so the audience can inspect the source behind a diagram.

[Open the gh-aw interactive deck](https://github.github.com/gh-aw/cracktro/) · [Cracktro setup guide](https://github.com/github/gh-aw/blob/v1.4.8/.github/skills/cracktro/SKILL.md) · [Starter deck](https://github.com/github/gh-aw/pull/84394) · [Timeline and activity grid](https://github.com/github/gh-aw/pull/84503)

## Get v1.4.8

If you already have the extension, run `gh extension upgrade gh-aw`. The CLI and compiled workflow locks are versioned separately: review the checklist above, then follow the [upgrade and lock-file guidance](/gh-aw/reference/releases/) and review the generated changes before committing them.

These notes cover the full stable-to-stable range, from November 10 to December 5, 2026. The tagged history contains 1,440 commits and identifies 1,431 unique pull requests by number. See the [full v1.2.2…v1.4.8 comparison](https://github.com/github/gh-aw/compare/v1.2.2...v1.4.8) for the rest of the changes.
