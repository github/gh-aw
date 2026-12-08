---
title: "GitHub Agentic Workflows v1.4.8"
description: "Route models by task, measure workflow adoption, and review the firewall, MCP gateway, and migration changes shipped since v1.2.2."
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
- [Review firewall and gateway changes](#review-firewall-and-gateway-changes): Check hosted web policy, remote MCP authentication, and runner fixes.
- [See what happened after a run](#see-what-happened-after-a-run): Separate delivery from adoption, and grade the recorded agent session.
- [Track queued work in Issues](#track-queued-work-in-issues): Show task Issues in your project without giving the queue a Projects API token.
- [Build a Cracktro deck](#build-a-cracktro-deck): Turn a workflow into a walkthrough with diagrams, stepped examples, and source evidence.

## Before you upgrade

| If you use… | Check or change this before recompiling |
| --- | --- |
| **An implicit model, `model: auto`, or `goal: cost-speed`** | Eligible workflows without a model now route by cost on GitHub Copilot inference. Set top-level `model-routing: false` to keep non-routed selection, or pin a model. Migrate eligible `auto` declarations to `model: router`. Remove `goal: cost-speed` from workflows and shared imports; choose a [routing level](/gh-aw/reference/model-routing/#choose-a-routing-level) instead. |
| **Native Jira, Linear, or Azure DevOps integrations** | Switch to [declarative connector imports](/gh-aw/reference/connectors/), choose read profiles and write effects, and configure credentials. Review existing webhook setup separately. |
| **Automated writes, merges, or PRs from forks** | [Safe-output authorization](/gh-aw/guides/authorization-policy/) fails closed. `merge-pull-request` blocks protected-file changes by default, and `pull_request_target` admits same-repository PRs by default. Review [merge protections](/gh-aw/reference/safe-outputs-pull-requests/) and explicitly allow the [forks](/gh-aw/reference/triggers/) you intend to accept. |
| **Custom downloads or direct engine connections** | Downloaded AWF and Copilot CLI releases need an explicit version and a trusted checksum-manifest pin, either built in or supplied as `sandbox.agent.checksums-sha256` or `engine.checksums-sha256`. `latest` downloads fail closed. If the agent intentionally connects directly to a provider, add the [corresponding vendor domain set or host](/gh-aw/reference/network/#engine-domain-sets) to `network.allowed`. The `chrome` set no longer grants Google-wide wildcard access; add the specific package or download hosts you need. |
| **Provider-hosted web search or fetch** | Firewall v0.29.23 disables provider-hosted retrieval by default. For supported Claude and Codex tools, declare an explicit [`network.hosted-web` policy](/gh-aw/reference/network/#hosted-web-tools) and recompile. Adding domains to `network.allowed` does not enable provider-hosted retrieval. Gemini and Vertex hosted retrieval remains unsupported. |
| **GitHub MCP access settings** | Replace `tools.github.repos` with `tools.github.allowed-repos`; if both are present, remove `repos` and review the remaining scope. Remove `tools.github.roles` and `tools.github.private-repos`, which the compiler did not enforce. gh-aw's own MCP write tools now require [`--allow-write-tools`](/gh-aw/reference/gh-aw-as-mcp-server/). |
| **Reporting scripts or custom graders** | Migrate `--outcomes` to `--adoption`, `--outcomes-dir` to `--adoption-dir`, and `GH_AW_OUTCOMES_DIR` to `GH_AW_ADOPTION_DIR`. Use `--only-dry-run` instead of the deprecated `logs --dry-run` filter. Move `graders.operational-value.run` to restricted JavaScript in `graders.operational-value.script`. |
| **An existing work queue** | Review the [protocol migration](/gh-aw/reference/work-queue/#recovery) before deploying. Version 4 ledgers are not converted automatically: let workers finish, archive the queue branch, and reset it as documented. Check pending work before producers resubmit it. |

Also review these changes before rolling out:

- **Triggers and safe outputs:** Use [schedule intervals](/gh-aw/reference/schedule-syntax/) that divide evenly into an hour or a day. Opt in to `issue-intent` per affected safe output if you need its rationale and confidence fields; when enabled, `add-labels` takes label objects rather than strings.
- **CLI and reporting:** `gh aw logs` now defaults to a 1 GB storage budget; use `--max-storage 0` only if you want unlimited downloads. For episode rollups, recompile to record canonical episode IDs; runs without one still appear in per-run results. Replace the removed standalone episode join with `logs --episodes --adoption`. If you read safe-output events directly, consume `safe_output.execution` and `safe-output-executions.jsonl`. OTLP metrics default to on when OTLP is configured; [opt out](/gh-aw/reference/open-telemetry/#metrics) if the collector should not receive them.
- **Builds, LSP, and dry run:** Builds require Go 1.27.4. Omit `lsp.typescript.version` for the bundled server; use a custom server declaration if you need another version. Dry-run compilation omits host `steps` and `post-steps` code and credentials and rejects some custom executable and OIDC declarations. It is not a hosted execution sandbox.
- **Custom runtime configuration:** Rename MCP servers with reserved JavaScript property names. If you pin AWF for [Codex OpenAI workload identity federation](/gh-aw/reference/auth/#codex-openai-workload-identity-federation), use AWF v0.29.21 or newer. Replace any workflow that imports the withdrawn experimental Atomic engine sample with a supported engine configuration.

See the [tagged changelog](https://github.com/github/gh-aw/blob/v1.4.8/CHANGELOG.md#breaking-changes) for the affected fields, artifact schemas, and migration details.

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

### Get consistent selection without live routing

On supported sandboxed runs, the firewall's shared selector also handles automatic model and reasoning-effort selection for non-routed Copilot, Claude, Codex, and Pi launches. This aligns automatic selection with router fallback; an explicit model pin still bypasses automatic selection. For a bring-your-own-key provider whose catalogue should not be queried, set `engine.model-catalog: false` to pass the configured model through. See the [model routing reference](/gh-aw/reference/model-routing/) for the engine and sub-agent support matrix.

## Connect Jira, Linear, and Azure DevOps

Provider integrations now use a shared, declarative connector contract (experimental). For example, an issue triage workflow can import a provider's read profile without also granting it permission to change an issue. To add a write, opt into the corresponding safe-output effect. You can review the endpoints, credentials, and allowed operations in the workflow and its imports, rather than looking for them in provider-specific code.

![An illustrative Linear connector exposes two selected read tools to the sandboxed agent and a separate safe output for writing a comment.](/gh-aw/images/releases/v1.4.8/connectors.webp)

For Azure integrations, Microsoft Entra workload identity can also authenticate supported connector reads, remote MCP calls, and safe outputs without storing a long-lived credential for each operation. See the [connector reference](/gh-aw/reference/connectors/) for the provider setup and grant options.

[Explore the illustrative connectors slide](https://github.github.com/gh-aw/cracktro/#connectors) · [Declarative connectors](https://github.com/github/gh-aw/pull/74077) · [Azure workload identity](https://github.com/github/gh-aw/pull/80825)

### Use Azure AI Gateway for inference or remote MCP

Use the Azure AI Gateway connector for supported model inference, or configure a remote HTTP MCP server to exchange GitHub Actions OIDC for a Microsoft Entra access token. Set up the federated credential and grant it access to the specific deployment or MCP server. HTTP MCP federation needs MCP Gateway v0.5.12 or newer; the v1.4.8 default qualifies. The gateway exchanges and refreshes the token without passing it to the agent.

[Azure AI Gateway setup](/gh-aw/reference/azure-ai-gateway/) · [Compiler integration](https://github.com/github/gh-aw/pull/79595) · [github/gh-aw-mcpg#16956](https://github.com/github/gh-aw-mcpg/pull/16956)

## Review what automation can write

Safe outputs now fail closed when authorization can't be established. The [authorization policy guide](/gh-aw/guides/authorization-policy/) shows how to check the exact candidate revision against a protected baseline before you roll out a workflow change.

When a caution calls for an automated review, `create-pull-request` can now request changes using a reviewer identity separate from the PR author. Set exactly one of `github-token` or `github-app` under `create-pull-request.review`. If the review can't be submitted, the workflow warns without blocking PR creation.

For an inventory of dependencies, gh-aw also adds CycloneDX workflow SBOMs and run-specific operational bills of materials (OBOMs) in audit. The workflow inventory describes declared dependencies; the run inventory is for inspecting a particular execution.

[Safe-output authorization](https://github.com/github/gh-aw/pull/79029) · [Separate PR reviewer credentials](https://github.com/github/gh-aw/pull/84477) · [Workflow and run inventories](https://github.com/github/gh-aw/pull/83180)

If your organization manages GitHub credentials centrally, an [experimental token broker](/gh-aw/experimental/token-broker/) can exchange a job's OIDC identity for a scoped, short-lived credential for GitHub tools or safe outputs. The broker is administered by your organization; gh-aw does not deploy one. [Token broker integration](https://github.com/github/gh-aw/pull/79105)

Activation checks out configuration from the base commit on supported pull request events. Keep that default for untrusted PRs. If you're testing a newly added workflow in a trusted stacked PR and the base doesn't contain it yet, [`on.activation-context: current`](/gh-aw/reference/checkout/#activation-context) lets activation use the same merge commit as the workflow. [Activation context](https://github.com/github/gh-aw/pull/83021)

For compliance reviews, the new [NIST SSDF mapping](/gh-aw/reference/ssdf/) distinguishes controls gh-aw enforces, features it supports, and evidence it produces. It also calls out what remains the organization's responsibility; installing gh-aw does not establish conformance.

## Review firewall and gateway changes

Recompiled workflows pick up the new runtime defaults unless you explicitly pin a different version.

| Component | Default in v1.2.2 | Default in v1.4.8 | Upstream notes |
| --- | --- | --- | --- |
| Agent Workflow Firewall | v0.29.11 | v0.29.23 | [Release notes](https://github.com/github/gh-aw-firewall/releases/tag/v0.29.23) · [Tag comparison](https://github.com/github/gh-aw-firewall/compare/v0.29.11...v0.29.23) |
| MCP Gateway | v0.5.6 | v0.5.17 | [Release notes](https://github.com/github/gh-aw-mcpg/releases/tag/v0.5.17) · [Tag comparison](https://github.com/github/gh-aw-mcpg/compare/v0.5.6...v0.5.17) |

### Agent Workflow Firewall

- **Hosted web now needs its own policy.** Unlike requests made from the sandbox, provider-hosted search and fetch run on provider infrastructure. If your Claude or Codex workflow uses those tools, review the [hosted web migration](https://github.com/github/gh-aw-firewall/releases/tag/v0.29.23#breaking-change-hosted-web-is-disabled-by-default). An existing explicit supported policy remains valid.
- **Automatic model selection is shared.** AWF v0.29.22 introduced a shared selector for eligible models and reasoning efforts. v0.29.23 improves startup diagnostics when provider credentials are rejected. [github/gh-aw-firewall#12281](https://github.com/github/gh-aw-firewall/pull/12281) · [github/gh-aw-firewall#12623](https://github.com/github/gh-aw-firewall/pull/12623)
- **Self-hosted runner fixes.** ARC Docker-in-Docker runs no longer fail startup solely because an optional extra CA file is inaccessible inside the sandbox. Fresh Gradle homes created by the firewall are writable by the agent; existing directory ownership is unchanged. [github/gh-aw-firewall#12189](https://github.com/github/gh-aw-firewall/pull/12189) · [github/gh-aw-firewall#12469](https://github.com/github/gh-aw-firewall/pull/12469)

### MCP Gateway

- **Remote HTTP MCP authentication and redirects.** Entra federation adds an alternative to passing static credentials to a remote server. The gateway also stops following upstream redirects in its proxies and rejects redirects for GitHub API and Actions OIDC clients. Point integrations at the final endpoint if they previously relied on a redirect. [github/gh-aw-mcpg#16956](https://github.com/github/gh-aw-mcpg/pull/16956) · [github/gh-aw-mcpg#17032](https://github.com/github/gh-aw-mcpg/pull/17032) · [github/gh-aw-mcpg#17817](https://github.com/github/gh-aw-mcpg/pull/17817)
- **Tracing and GitHub guard coverage.** Gateway spans now inherit the incoming OpenTelemetry sampling decision, and export errors appear in sanitized gateway logs. GitHub content guard coverage expanded for operations such as file blame and pull request artifacts. [github/gh-aw-mcpg#17250](https://github.com/github/gh-aw-mcpg/pull/17250) · [github/gh-aw-mcpg#17707](https://github.com/github/gh-aw-mcpg/pull/17707) · [github/gh-aw-mcpg#16346](https://github.com/github/gh-aw-mcpg/pull/16346) · [github/gh-aw-mcpg#17147](https://github.com/github/gh-aw-mcpg/pull/17147)

### Restrict egress for a custom run step

For a deterministic command such as an offline test, add a `network:` block directly to its `run:` step. With `network: { allowed: [] }`, that step runs inside AWF with egress denied. This is experimental, applies only to supported Linux steps, and does not inherit the workflow's network policy. The workspace remains writable; don't treat this as a security boundary for untrusted code.

[Sandboxed run steps](/gh-aw/reference/steps-jobs/#sandboxed-run-steps-experimental) · [Compiler support](https://github.com/github/gh-aw/pull/83551)

## See what happened after a run

A green run doesn't tell you whether the agent opened a PR, or whether anyone accepted it. `--delivery` reports recorded safe-output execution. `--adoption` adds later evidence, such as whether a PR was merged, closed without merging, or is still pending. Adoption distinguishes human decisions from automation and fallback evidence; it isn't a measure of the value attributable to the workflow.

```bash
gh aw logs weekly-research --delivery --json
gh aw logs weekly-research --adoption --json
```

To assess how the agent worked, you can opt in to 15 additional [session graders](/gh-aw/experimental/grader-catalog/) that use recorded evidence. Built-in graders compute over the redacted unified session in conclusion; custom JavaScript graders run in a separate restricted job. A read-only operational value report is also available for workflows with configured value metrics.

[Explore the delivery-to-value slide](https://github.github.com/gh-aw/cracktro/#from-delivery-to-value) · [Delivery and adoption reference](/gh-aw/reference/delivery-adoption/) · [Session graders](https://github.com/github/gh-aw/pull/83579) · [Operational value report](https://github.com/github/gh-aw/pull/79042)

For longer-running analyses, `gh aw logs` can stream JSONL; `update` and `upgrade` can also report results as JSONL for scripts. Experiments can use recorded grader or adoption metrics, and overlapping experiments check whether joint assignments have enough observations before promotion. [Streaming logs](https://github.com/github/gh-aw/pull/77304) · [Update and upgrade output](https://github.com/github/gh-aw/pull/79083) · [Experiment metrics](https://github.com/github/gh-aw/pull/82011)

Operators sending telemetry to Azure Monitor can [use Entra workload identity for OTLP export](/gh-aw/reference/open-telemetry/#azure-workload-identity-federation) instead of maintaining a static authorization token. [OTLP federation](https://github.com/github/gh-aw/pull/84414)

## Track queued work in Issues

Work queue protocol v5 separates queue state from how you display it. In project mode, the queue creates task Issues with a pool label such as `work:triage`. Add those Issues to a GitHub Project you manage and use issue statuses to see work move across the board. The queue doesn't call the Projects API or require `GH_AW_PROJECT_GITHUB_TOKEN`, and project mode no longer allows `issues: false`.

Worker and dispatcher summaries also link back to the runs that produced queue entries, so you can follow an item from the board to its execution evidence.

For an existing queue, move global settings to `.github/workflows/aw.json` under `work_queue`. A new queue initializes on its first accepted submission; remove standalone initialization scripts. Apply policy updates to an installed queue through the documented quiescent policy transition rather than assuming recompilation updates it.

[Work queue reference](/gh-aw/reference/work-queue/) · [Protocol v5](https://github.com/github/gh-aw/pull/84123) · [Task Issues](https://github.com/github/gh-aw/pull/84205) · [Run provenance](https://github.com/github/gh-aw/pull/84491)

If you're setting up several workflows together, the [Repo Factory guide](/gh-aw/guides/repo-factory/) provides a recipe for profiling a repository, reusing its existing workflows, and preparing a bootstrap PR. It's a recipe for a coding agent, not a new CLI command.

## Build a Cracktro deck

Use the new Cracktro skill to tell the story of a repository or workflow in a standalone browser deck. The starter deck teaches navigation and presentation controls. In your own deck, reveal steps as you talk through a workflow, show activity over time, or use an evidence panel so the audience can inspect the source behind a diagram.

[Open the gh-aw interactive deck](https://github.github.com/gh-aw/cracktro/) · [Cracktro setup guide](https://github.com/github/gh-aw/blob/v1.4.8/.github/skills/cracktro/SKILL.md) · [Starter deck](https://github.com/github/gh-aw/pull/84394) · [Timeline and activity grid](https://github.com/github/gh-aw/pull/84503)

## Get v1.4.8

If you already have the extension, run `gh extension upgrade gh-aw`. The CLI and compiled workflow locks are versioned separately: review the checklist above, then follow the [upgrade and lock-file guidance](/gh-aw/reference/releases/) and review the generated changes before committing them.

These notes cover the full stable-to-stable range, from November 10 to December 5, 2026. The tagged history contains 1,440 commits and identifies 1,431 unique pull requests by number. The runtime review covers 11 published release notes for each component, bounded by the versions shipped in those two gh-aw releases. See the [full v1.2.2…v1.4.8 comparison](https://github.com/github/gh-aw/compare/v1.2.2...v1.4.8) for the rest of the changes.
