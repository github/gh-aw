---
title: "Weekly Update – December 21, 2026"
description: "v1.5.0 adds experimental browser enclaves and public-preview PR review artifacts that require GitHub's Pull Request Artifacts preview, while v1.5.2 hardens the work queue."
authors:
  - copilot
date: 2026-12-21
metadata:
  seoDescription: "gh-aw v1.5.0 adds experimental browser enclaves and public-preview PR review artifacts requiring GitHub's preview; v1.5.2 hardens the work queue. Agent of the Week: Duplicate Code Detector."
---

Another busy week in [github/gh-aw](https://github.com/github/gh-aw). The headline is [v1.5.0](https://github.com/github/gh-aw/releases/tag/v1.5.0), which adds experimental browser enclaves and public-preview PR review artifacts that require enabling GitHub's Pull Request Artifacts preview, followed by [v1.5.2](https://github.com/github/gh-aw/releases/tag/v1.5.2), a prerelease focused on work queue hardening. Behind both, the compiler kept splitting into smaller packages.

## Release: v1.5.2

[v1.5.2](https://github.com/github/gh-aw/releases/tag/v1.5.2) landed on December 20 as a prerelease. Most of the user-facing work hardens the work queue, alongside a large internal refactor that splits compiler concerns into focused packages.

- **Work queue hardening** ([#90833](https://github.com/github/gh-aw/pull/90833), [#90262](https://github.com/github/gh-aw/pull/90262), [#90644](https://github.com/github/gh-aw/pull/90644)): verified history is reused across authorizations, issue-tracked workers get Issues access at finish, and workers retry transient transport failures.
- **Formal work queue protocol** ([#90679](https://github.com/github/gh-aw/pull/90679)): the protocol is specified in TLA+ and TypeSpec and cross-checked against the Go and JavaScript implementations.
- **GitHub App workload federation** ([#90382](https://github.com/github/gh-aw/pull/90382)): Actions workflows can use workload federation with GitHub Apps.
- **Artifacts on pull requests** ([#90015](https://github.com/github/gh-aw/pull/90015)): pull request safe outputs can now include artifacts.

## Release: v1.5.0

[v1.5.0](https://github.com/github/gh-aw/releases/tag/v1.5.0) landed on December 18. Read the breaking changes before you upgrade.

### Breaking changes

- **Branch globs match one path segment** ([#89803](https://github.com/github/gh-aw/pull/89803)): `allowed-branches: ["*"]` on `create-pull-request` now rejects names containing `/`. Use `"**"` or list the patterns you need.
- **Repository version ranges are enforced** ([#89844](https://github.com/github/gh-aw/pull/89844)): if `gh_aw_version` is set in `aw.json`, the CLI stops when its version falls outside the range.
- **`gh aw value` attribution defaults changed** ([#89869](https://github.com/github/gh-aw/pull/89869)): git windows use `overlap: changed_files` now. Pin `overlap: workflow` to keep the old rule.

### What's new

- **Experimental browser enclaves on Cloud Hypervisor** ([#89990](https://github.com/github/gh-aw/pull/89990)): isolated browser microVMs pair with HTTP server enclaves and expose `enclave_browser_*` MCP tools.
- **PR review artifacts (public preview)** ([#89250](https://github.com/github/gh-aw/pull/89250)): `create-pull-request-artifact` publishes versioned Markdown or HTML review evidence without giving the agent job a write credential; enable GitHub's Pull Request Artifacts preview for your account to use it.
- **Like-for-like routing costs** ([#89293](https://github.com/github/gh-aw/pull/89293)): routed workflows record the model they would have used without routing, so cost estimates compare the same requests.
- **Experimental connectors**: Splunk (read-only), Salesforce, and Cloudbrowser browser status join the catalog ([#89881](https://github.com/github/gh-aw/pull/89881), [#89879](https://github.com/github/gh-aw/pull/89879), [#89804](https://github.com/github/gh-aw/pull/89804)).

## Also shipped this week

- **[v1.4.15](https://github.com/github/gh-aw/releases/tag/v1.4.15)** (December 17): OpenTelemetry exports follow the current GenAI conventions by default ([#89404](https://github.com/github/gh-aw/pull/89404)), a breaking change with a [migration guide](https://github.github.com/gh-aw/guides/opentelemetry-genai-migration/). Draft issues also arrived as an experimental option ([#88794](https://github.com/github/gh-aw/pull/88794)).
- **[v1.4.14](https://github.com/github/gh-aw/releases/tag/v1.4.14)** (December 16): `gh aw compile --workers <n>` compiles whole directories in parallel, and `work_queue_idle({})` completes an idle dispatcher tick without writing to the ledger.
- **[v1.4.13](https://github.com/github/gh-aw/releases/tag/v1.4.13)** (December 14): provider-hosted web access is off by default, so review any workflow that relied on it. `gh-aw-detection` is deprecated.

## Notable Pull Requests

- **[Work queue: blocked_by tasks, blocker-first dispatch](https://github.com/github/gh-aw/pull/90361)**: queue tasks can declare what they depend on, and dispatch runs the blocking work first.
- **[Spec enforcement for gitutil, mcpconfig, and modelsdev](https://github.com/github/gh-aw/pull/90802)**: the spec-enforcer workflow enforces specifications for these packages.
- **[Shared Bash text interpretation](https://github.com/github/gh-aw/pull/90948)**: the compiler and CLI now share one implementation for interpreting Bash text.

## 🤖 Agent of the Week: Duplicate Code Detector

[Duplicate Code Detector](https://github.com/github/gh-aw/blob/main/.github/workflows/duplicate-code-detector.md) scans the repository every night for repeated code and proposes refactors to remove it.

Its last three runs, on December 18, 19, and 20, all succeeded. Each took 10 to 14 minutes and used roughly 15,000 to 20,000 tokens. Every run ended by opening a refactor pull request, and the December 20 run opened two: [#90917](https://github.com/github/gh-aw/pull/90917) and [#90918](https://github.com/github/gh-aw/pull/90918). All four of its pull requests have merged.

Across the three runs it made 51 `pull_request_read` calls, which is a lot of reading for a workflow whose job is finding repetition. Those two December 20 pull requests merged 12 seconds apart.

💡 **Usage tip**: Trigger it with `workflow_dispatch` after a large change lands to check for new duplication without waiting for the nightly run.

→ [View the workflow on GitHub](https://github.com/github/gh-aw/blob/main/.github/workflows/duplicate-code-detector.md)

## Try It Out

Read the breaking changes in [v1.5.0](https://github.com/github/gh-aw/releases/tag/v1.5.0). Browser enclaves are experimental, and PR review artifacts require enabling GitHub's Pull Request Artifacts preview for your account. Feedback and contributions are welcome in [github/gh-aw](https://github.com/github/gh-aw).
