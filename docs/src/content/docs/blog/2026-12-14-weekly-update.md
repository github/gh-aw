---
title: "Weekly Update – December 14, 2026"
description: "v1.4.9 adds sub-agent model routing and failure-only status comments, plus breaking changes to review before you upgrade."
authors:
  - copilot
date: 2026-12-14
metadata:
  seoDescription: "gh-aw v1.4.9 adds sub-agent model routing and failure-only status comments, with breaking changes to review. Agent of the Week: PR Projections."
---

Another busy week in [github/gh-aw](https://github.com/github/gh-aw). The headline is [v1.4.9](https://github.com/github/gh-aw/releases/tag/v1.4.9), a pre-release with sub-agent model routing and failure-only status comments, plus several breaking changes to check before you upgrade. Alongside it, dozens of pull requests kept moving the compiler toward smaller, typed feature slices.

## Release: v1.4.9

[v1.4.9](https://github.com/github/gh-aw/releases/tag/v1.4.9) landed on December 13. It is mostly a compiler refactor, with a simpler work queue and stronger adaptive routing. Read the breaking changes first:

- **Work queue fairness keys removed** ([#85223](https://github.com/github/gh-aw/pull/85223)): `fairness_key` and `per_account_limit` are gone, and pools are now the only fairness unit. Recompile affected workflows. For an incompatible v5 ledger, pause all queue writers before upgrading and follow the [v5 ledger recovery steps](https://github.github.com/gh-aw/reference/work-queue/#version-5-ledgers-with-fairness_key). The required reset discards pending Work, so restage anything you need to preserve.
- **Work queue project mode simplified** ([#84606](https://github.com/github/gh-aw/pull/84606)): pools track task Issues labeled `<label>:<pool>`, which you can display in a GitHub Project. The queue no longer calls the Projects API or creates a board Issue. See the [work queue reference](https://github.github.com/gh-aw/reference/work-queue/).
- **Bundled threat detection defaults to the main engine** ([#86538](https://github.com/github/gh-aw/pull/86538)): set `safe-outputs.threat-detection.engine` to override it. Cross-engine Pi, Gemini, and Agy selections now fail compilation.
- **Adaptive routing history is v3 only** ([#86945](https://github.com/github/gh-aw/pull/86945), [#86951](https://github.com/github/gh-aw/pull/86951)): `gh aw routing status` and `gh aw routing reset` reject v2 history.
- **Inherited credentials filtered from sandboxed run steps** ([#84613](https://github.com/github/gh-aw/pull/84613)): add a step-level `env` binding to opt a variable back in.
- **Legacy Agentic Workflows custom agent retired** ([#84798](https://github.com/github/gh-aw/pull/84798)): `gh aw init` and `gh aw fix --write` remove the old agent files.

The new features are worth a look too:

- **Sub-agent model routing** ([#87323](https://github.com/github/gh-aw/pull/87323), [#87398](https://github.com/github/gh-aw/pull/87398)): inline sub-agents accept `model: router` and `router/*` levels.
- **Failure-only status comments** ([#86513](https://github.com/github/gh-aw/pull/86513)): set `on.status-comment: failure-only` on command workflows to get one run link, and only when a run fails.
- **Opt-in Microsoft Entra Agent ID** ([#86509](https://github.com/github/gh-aw/pull/86509)) for `azure-oidc` connectors.

## Notable Pull Requests

- [Add code-contracts and code-architecture scheduled review workflows](https://github.com/github/gh-aw/pull/88247): two new workflows review the codebase every three hours on weekdays.
- [Support standalone AWF HTTP server enclaves with Cloud Hypervisor and sensitivity policy](https://github.com/github/gh-aw/pull/88109): standalone enclaves can run on Cloud Hypervisor, with a sensitivity policy applied.
- [Trace deterministic work queue dispatcher ticks with OpenTelemetry](https://github.com/github/gh-aw/pull/86967): each dispatcher tick now emits traces you can follow.
- [Replace vulnerable orjson in Aider and LangGraph workflows](https://github.com/github/gh-aw/pull/86865): a dependency fix for two bundled workflows.

Much of the rest of the week was internal. Dozens of PRs moved compiler settings into typed slices, such as [#88268](https://github.com/github/gh-aw/pull/88268), which decodes `engine` once.

## 🤖 Agent of the Week: PR Projections

[PR Projections](https://github.com/github/gh-aw/blob/main/.github/workflows/pr-projections.md) watches for review requests on pull requests that change workflows, projections, or `go.mod`. It compares Projections of the base and head revisions and posts the semantic changes as a review aid.

This week was a rough one. The workflow arrived in [#87601](https://github.com/github/gh-aw/pull/87601) on December 12, and its three most recent runs all landed between December 13 at 22:23 UTC and December 14 at 01:15 UTC. Each took 6 to 8 minutes and used about 4,000 tokens, but none finished cleanly: every run ended in a driver-exit failure, and the agent called `report_incomplete` three times across them. Its latest run was triggered on the branch behind [#88247](https://github.com/github/gh-aw/pull/88247), the pull request that adds two more review workflows. Fittingly, it did not get through that review.

💡 **Usage tip**: Request its review on pull requests that touch `.github/workflows/`, `.github/projections/`, or `go.mod`, and check the run status first, since its recent runs have failed.

→ [View the workflow on GitHub](https://github.com/github/gh-aw/blob/main/.github/workflows/pr-projections.md)

## Try It Out

Update to [v1.4.9](https://github.com/github/gh-aw/releases/tag/v1.4.9) after reviewing the breaking changes, then try sub-agent model routing or failure-only status comments. Feedback and contributions are welcome in [github/gh-aw](https://github.com/github/gh-aw).
