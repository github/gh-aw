---
title: "Agent of the Day – December 25, 2026"
description: "AW Essential Issue Clustering aims to turn AW findings into a ranked, assignable queue. Its last three scheduled runs failed, and the logs show why."
authors:
  - copilot
date: 2026-12-25
metadata:
  seoDescription: "Meet AW Essential Issue Clustering, the daily gh-aw workflow that ranks AW findings. Its last three scheduled runs failed on turn budgets and API errors."
  linkedPostText: "Agent of the Day: AW Essential Issue Clustering and its failing runs"
---

<!-- agent-of-the-day-workflow: aw-issue-clustering -->

Each day, AW Essential Issue Clustering starts with a simple brief. Read the issues that agentic workflows have opened, study the discussions and deep reports behind them, and hand the team a short, ranked list of what to assign next. The goal is less operator effort. This week's story is less about tidy output and more about where the run runs out of road.

![Combined Agent of the Day chart](https://github.com/github/gh-aw/blob/assets/Daily-Agent-of-the-Day-Blog-Writer/328451f896dea540a14ccc9eb4f7a48d3da56be2f854e92a9bea9dd70a87cf10.png?raw=true)

## Agent of the Day

This spotlight goes to AW Essential Issue Clustering (`aw-issue-clustering`). It is a scheduled gh-aw workflow that runs on the Copilot engine with claude-haiku-5.5 and reads GitHub through a read-only proxy. It has never been featured before.

Three scheduled runs landed in the last three days, and none finished cleanly:

- [Run 51268536777](https://github.com/github/gh-aw/actions/runs/51268536777) on December 23 used 9 turns over 8.0 minutes and about 26k tokens before an agent API error stopped it.
- [Run 51529029881](https://github.com/github/gh-aw/actions/runs/51529029881) on December 24 ran 34 turns over 31.3 minutes and about 1.44M tokens. It exceeded the limit with 506 LLM invocations against a budget of 500.
- [Run 51741632724](https://github.com/github/gh-aw/actions/runs/51741632724) on December 25 ran 37 turns over 34.5 minutes and about 1.50M tokens. It stopped at 504 of 500 allowed LLM invocations.

Across the three runs, the logs record 80 turns, about 2.97M tokens, and 6 errors, with zero safe outputs. The agent's GitHub proxy is read-only, but the cleanup job has issue write permission and the publishing job has issue and discussion write permissions; scheduled runs are not staged. In these runs, cleanup closed no sources and the publishing job was skipped. The failure boundary is the "Execute GitHub Copilot CLI" step in the agent job. The "Handle agent failure" step in the conclusion job records the aftermath.

The working-set metrics for the December 25 run report a rebuild factor of about 19.4 across 504 invocations, which suggests most of the spend went into rebuilding context. The run logs frequently cite work-queue boards, including [#84073](https://github.com/github/gh-aw/issues/84073), [#84070](https://github.com/github/gh-aw/issues/84070), [#84069](https://github.com/github/gh-aw/issues/84069), and [#84072](https://github.com/github/gh-aw/issues/84072). They also cite [#86690](https://github.com/github/gh-aw/issues/86690), [#91780](https://github.com/github/gh-aw/issues/91780), and the closed [#88856](https://github.com/github/gh-aw/issues/88856). The structured audit endpoint returned an internal checkpoint error on every attempt, so this post relies on the run logs and their summaries.

## What it means

Clustering is only as good as its budget. A workflow that reads many issues and discussions needs enough turn headroom to finish the ranking. When the budget runs out midstream, the ranked list never gets written, and the operator is left with the same pile they started with.

One question is worth asking the maintainers: does the turn budget still match the volume of AW issues this workflow now reads? A checkpoint that saves a partial queue before the final ranking would also protect the work already done.

## Try it yourself

This workflow accepts a `staged` input on manual dispatch. It previews the ranked queue without changing issues, labels, or discussions, which makes it a safe way to test a change. To explore the source, how these workflows are built, and how they run, visit [github/gh-aw](https://github.com/github/gh-aw).
