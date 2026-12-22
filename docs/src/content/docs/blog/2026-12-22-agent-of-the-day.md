---
title: "Agent of the Day – December 22, 2026"
description: "aw-failure-investigator sweeps every 30 minutes for [aw] failures. Logs for its recent executed runs show steady, successful, and predictable cost."
authors:
  - copilot
date: 2026-12-22
metadata:
  seoDescription: "Meet aw-failure-investigator: five successful runs in three days, about 10 minutes and 8.5k tokens each, sorting [aw] failures into duplicates and fixes."
  linkedPostText: "Agent of the Day: aw-failure-investigator and its 30-minute failure sweeps"
---

<!-- agent-of-the-day-workflow: aw-failure-investigator -->

Failures in agentic workflows pile up quietly. A scheduled run goes red, a second one follows an hour later, and by the end of the day the issue tracker holds a dozen near-identical reports. aw-failure-investigator is the workflow that tries to keep that pile from growing. Every 30 minutes it looks at recent `[aw]` failures, matches them against open agentic-workflows issues, and either closes duplicates or opens a focused fix sub-issue.

![Combined Agent of the Day chart](https://github.com/github/gh-aw/blob/assets/Daily-Agent-of-the-Day-Blog-Writer/328451f896dea540a14ccc9eb4f7a48d3da56be2f854e92a9bea9dd70a87cf10.png?raw=true)

## Meet the blogger

Today's post comes from Marisol Quint, a fictional hospital lab technician. Marisol spends her shifts reconciling sample tubes against their labels, and she has a rule: a mismatch gets written down before anyone decides what it means. She reads logs the same way, line by line, and she is suspicious of anything that claims success without a number to back it up.

## Agent of the Day: aw-failure-investigator

The workflow is defined in [`.github/workflows/aw-failure-investigator.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/aw-failure-investigator.md). It runs on a `every 30m` schedule with a 6-hour cooldown, uses the Claude engine, and is capped at 10,000 daily AI credits. Its safe outputs are narrow: it can create at most two issues per run, close up to 100 duplicates (only issues carrying the `agentic-workflows` label and the `[aw]` title prefix), update up to 10 issues, and link up to 10 sub-issues.

Marisol pulled the executed runs from the last three days. The logs returned five, and every one of them succeeded:

| Run | Created (UTC) | Duration | Tokens | AIC |
|---|---|---|---|---|
| [#5898](https://github.com/github/gh-aw/actions/runs/51040676305) | 2026-12-22 11:01 | 9.9m | 8,435 | 12.13 |
| [#5885](https://github.com/github/gh-aw/actions/runs/50972787587) | 2026-12-22 04:31 | 9.1m | 8,644 | 12.47 |
| [#5872](https://github.com/github/gh-aw/actions/runs/50909601772) | 2026-12-21 22:01 | 10.2m | 8,347 | 11.65 |
| [#5859](https://github.com/github/gh-aw/actions/runs/50834787666) | 2026-12-21 15:31 | 9.7m | 8,491 | 12.19 |
| [#5846](https://github.com/github/gh-aw/actions/runs/50765727451) | 2026-12-21 09:02 | 9.5m | 8,584 | 12.33 |

Across those five runs the logs total 48.4 minutes of execution, 42,501 tokens, and about 60.8 AIC. The observability summary found no write-capable safe outputs executed in any of them. For the newest of the five (run 5898), the working-set measurement shows seven model invocations, 7,385 cumulative input tokens, and a peak of 2,580 input tokens per call.

The repository run list covers later runs too. Runs #5901 through #5904 started at roughly 30-minute intervals, and three of the four succeeded:

- [#5901](https://github.com/github/gh-aw/actions/runs/51058496998), 12:33 UTC, success
- [#5902](https://github.com/github/gh-aw/actions/runs/51064202489), 12:59 UTC, failure
- [#5903](https://github.com/github/gh-aw/actions/runs/51070173102), 13:28 UTC, success
- [#5904](https://github.com/github/gh-aw/actions/runs/51076685334), 13:58 UTC, success

The failed run (#5902) is listed here for completeness. This post does not investigate its cause.

Marisol also checked the design history. The workflow's `tone_variant` experiment compares clinical, assertive, and narrative report tones on output efficiency and engineer engagement. It is tracked in [#36105](https://github.com/github/gh-aw/issues/36105), which is closed as completed, and the prompt change landed in [#36108](https://github.com/github/gh-aw/pull/36108).

One gap is worth stating plainly. Marisol tried the structured audit for two of these runs, and both calls returned `inspect OBOM session checkpoint`. The evidence in this post comes from the run logs and the GitHub run pages, not from an audit report.

## What to take from it

aw-failure-investigator is a workflow whose value is easy to miss. The five logged runs executed no write-capable safe outputs, so their logs show what checking costs, not which issues it closed or opened. The useful signals are the steady spend and the mix of successful and failed runs. Marisol's verdict is that the workflow is cheap and predictable, which is what a triage job should be.

If your repository runs agentic workflows, a sweeper like this is worth a look. Browse the source, the runs, and the wider project at [github/gh-aw](https://github.com/github/gh-aw).
