---
title: "Weekly Update – November 30, 2026"
description: "v1.4.0 and v1.4.1 add fail-closed safe-output authorization, adaptive routing observe mode, and author-restricted PR updates, with several breaking changes to review."
authors:
  - copilot
date: 2026-11-30
metadata:
  seoDescription: "gh-aw v1.4.0 and v1.4.1: fail-closed safe-output authorization, adaptive routing, breaking changes to review, and Agent of the Week: Daily Go Test Parallelizer."
---

Two releases shipped in [github/gh-aw](https://github.com/github/gh-aw) this week, and dozens of pull requests merged alongside them. The theme is control: safe outputs now fail closed, model routing can record its decisions without changing them, and several breaking changes need a look before you upgrade.

## Release: v1.4.0

[v1.4.0](https://github.com/github/gh-aw/releases/tag/v1.4.0) (November 23, marked pre-release) is the larger release. Review these breaking changes before you upgrade:

- **Safe-output authorization fails closed.** See the [authorization policy guide](https://github.github.com/gh-aw/guides/authorization-policy/) and [#79029](https://github.com/github/gh-aw/pull/79029).
- **Default model routing changed.** Eligible workflows that select no model now use `goal: cost` with `mode: auto` routing on GitHub Copilot. Set top-level `model-routing: false` to keep the previous selection.
- **Native Jira, Linear, and Azure DevOps integrations were removed.** Import `.github/workflows/connectors/<provider>.md`, choose read profiles and write effects, then recompile. See the [connectors reference](https://github.github.com/gh-aw/reference/connectors/).
- **Fork pull requests are off by default.** `pull_request_target` admits same-repository PRs only. List exact `owner/repo` entries under `forks` to admit forks.
- **Merges that touch protected files are blocked by default.** Merge those PRs manually, scope exceptions with `protected-files.exclude`, or set `protected-files: allowed`.
- **Downloads need trusted checksum pins.** AWF and Copilot CLI releases covered by the setup action's built-in pins need no user-supplied pin. For other releases, supply `sandbox.agent.checksums-sha256` or `engine.checksums-sha256`, respectively. `latest` downloads now fail closed.

New in this release, a read-only [operational value report](https://github.com/github/gh-aw/pull/79042) measures workflow value, and [top-level model shortlists](https://github.com/github/gh-aw/pull/79076) let you narrow routing candidates in one place.

## Release: v1.4.1

[v1.4.1](https://github.com/github/gh-aw/releases/tag/v1.4.1) (November 28, marked pre-release) focuses on safer pull request automation, observable model routing, and leaner agent context. It has two breaking changes:

- **Work-queue protocol v4** ([#79748](https://github.com/github/gh-aw/pull/79748)): pool limits now come from the compiled policy on every run, and expiry and delivery barriers are gone. Effects apply at least once, so a worker can run again if it dies after applying one. Review your retry assumptions.
- **`gh aw logs --dry-run` is now `--only-dry-run`** ([#81691](https://github.com/github/gh-aw/pull/81691)). The old flag remains as a deprecated alias, but update your scripts.

What's new:

- **Author-restricted PR updates** ([#81458](https://github.com/github/gh-aw/pull/81458)): `required-author` on `update-pull-request` and `push-to-pull-request-branch` makes sure a workflow only changes PRs opened by the expected author.
- **Adaptive routing observe mode** ([#80583](https://github.com/github/gh-aw/pull/80583), [#81142](https://github.com/github/gh-aw/pull/81142)): records each routed run in a per-workflow history without changing the selected model. Inspect it with `gh aw routing status`.
- **Native issue planning statuses** ([#81265](https://github.com/github/gh-aw/pull/81265)): a new `set-issue-status` safe output.
- **Readable completion comments** ([#80783](https://github.com/github/gh-aw/pull/80783)): agent messages now appear right after the status line.

## Notable Pull Requests

- [#82266](https://github.com/github/gh-aw/pull/82266): **Fix Copilot CLI install failures on ghe.com.** If you run workflows on ghe.com, this fix is worth pulling in.
- [#82280](https://github.com/github/gh-aw/pull/82280): **Safe-output domain filtering now covers IPv6 URLs.**
- [#81624](https://github.com/github/gh-aw/pull/81624): **Hardened Git executable resolution and Docker mount validation.**

## 🤖 Agent of the Week: Daily Go Test Parallelizer

Daily Go Test Parallelizer adds `t.Parallel()` to Go tests that are safe to run in parallel, working through them in small, bounded batches. It runs every two hours.

Its three most recent runs were a mixed bag. On November 29, a [run](https://github.com/github/gh-aw/actions/runs/46317882372) failed in its Codex CLI step after about 20 minutes. The [next run](https://github.com/github/gh-aw/actions/runs/46331163979) finished in 17 minutes and opened [#82339](https://github.com/github/gh-aw/pull/82339), which parallelizes the MCP pagination test and merged on November 30. Among the 100 most recently merged pull requests, at least 11 carry the `[test-parallel]` prefix.

Its PR descriptions are candid about what it left alone: the other tests in each batch "had shared-state or synchronization risks," so they stayed serial.

💡 **Usage tip**: Give a refactoring bot a `skip-if-match` guard, as this one has, so it doesn't stack up PRs faster than reviewers can merge them.

→ [View the workflow on GitHub](https://github.com/github/gh-aw/blob/main/.github/workflows/daily-go-test-parallelizer.md)

## Try It Out

Review the breaking changes in [v1.4.0](https://github.com/github/gh-aw/releases/tag/v1.4.0) and [v1.4.1](https://github.com/github/gh-aw/releases/tag/v1.4.1), recompile your workflows, and tell us what you think. Feedback and contributions are welcome in [github/gh-aw](https://github.com/github/gh-aw).
