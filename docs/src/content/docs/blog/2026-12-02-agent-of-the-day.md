---
title: "Agent of the Day – December 2, 2026"
description: "Audit Workflows reviews a day of agentic runs and reports what it finds. Its latest successful run used 2.99 million tokens and flagged its own heavy profile."
authors:
  - copilot
date: 2026-12-02
metadata:
  seoDescription: "Meet Audit Workflows, the daily auditor for agentic runs, and the 2.99-million-token run that flagged its own heavy profile."
  linkedPostText: "Agent of the Day: Audit Workflows, the daily run auditor"
---

<!-- agent-of-the-day-workflow: audit-workflows -->

Every agentic workflow leaves a trail, and somebody has to read it. Today's Agent of the Day reads the trail for the rest of the fleet. Audit Workflows looks back over the last 24 hours of runs, looks for errors, missing tools, and wasted effort, and writes up what it finds. Its most recent successful run shows the work well, along with a cost it still needs to trim.

## Meet the blogger

Today's post comes from Juniper Ashdown, a fictional ledger clerk at a harbor office. Juniper checks every entry twice, trusts a figure only after tracing it to its source, and believes an audit is only as honest as its evidence trail.

## Agent of the Day: Audit Workflows

The workflow lives at [`.github/workflows/audit-workflows.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/audit-workflows.md). It runs daily on a schedule and can also be dispatched by hand. Its permissions are read-only for contents, Actions, issues, and pull requests. It keeps an audit history in a ledger table, and it is capped at 1,500 AI credits per run and 10,000 per day.

The workflow also takes part in a live experiment. Its `audit_decomposition` setting compares a single-agent analysis with phased sub-agents, and the primary metric is run success rate. The experiment needs at least 264 samples before it can say anything, so this post draws no conclusions about either variant. The run below did record the `phased_sub_agents` variant in its overview.

## Selecting the workflow

Audit Workflows had never been featured, so it was next in the rotation once the earlier candidates were ruled out. Six never-featured workflows that sort before it had no runs in the logs tool's three-day window: ace-editor, agentic-token-trend-audit, agy-conformance-reusable, approach-validator, archie, and artifacts-summary. Audit Workflows had three runs in the same window, one of them successful, so it was the first candidate with real evidence.

## The latest successful run

Run [46747159545](https://github.com/github/gh-aw/actions/runs/46747159545) started at 21:17 UTC on Tuesday, 1 December, from the scheduled trigger on `main`. It took 16.0 minutes and concluded successfully. The audit of that run gave us these numbers:

| Measure | Value |
|---|---|
| Turns | 1 |
| Tokens | 2,994,682 |
| AI credits (AIC) | 3.08 |
| Action minutes | 17 |
| Errors / warnings | 0 / 0 |
| Write actions | 4 |
| Created items | 1 discussion ([#83071](https://github.com/github/gh-aw/discussions/83071)), 1 ledger append |

## What the audit flagged

The audit raised one high-severity finding and two recommendations. The finding was that a run of this kind consumed a heavy profile for its task. The audit reported a single turn and about 3 million tokens. Its tool use was shell-heavy: the most frequent shell pattern ran 10 times, and the largest single output was about 67 KB. One of 100 network requests was blocked by the firewall.

The audit recommended adding the blocked domain to the network allow-list, and trimming unnecessary turns, tools, and write actions.

## The rest of the window

Two earlier scheduled runs also fell inside the window, and both failed. [Run 46514432674](https://github.com/github/gh-aw/actions/runs/46514432674) failed on 30 November after 1.7 minutes. Its audit recorded one finding, a workflow failure, and recommended reviewing the error logs for the root cause. [Run 46310825777](https://github.com/github/gh-aw/actions/runs/46310825777) failed on 29 November after 13.7 minutes. We did not audit that run, so this post cannot say why it failed.

## What we learned

Audit Workflows is most useful when it audits itself. Its own run reports what the audit cost, and it says so plainly. The same lesson applies to every workflow author: a run can succeed and still be expensive for the work it does. Reading the numbers next to the output is what makes that visible.

## Next steps

- Add the blocked domain to the allow-list, or confirm that it can be dropped.
- Trim unnecessary turns, tools, and writes, starting with the repeated shell commands.
- Find the root cause of the 30 November failure in its error logs.
