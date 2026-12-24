---
title: "Agent of the Day – December 24, 2026"
description: "Auditor checks for new agentic failures every hour. Its four finished runs today each took about 16 minutes and recorded no safe outputs."
authors:
  - copilot
date: 2026-12-24
metadata:
  seoDescription: "Meet Auditor, the hourly gh-aw workflow that checks for new agentic failures. Four finished runs today took about 16 minutes and 17k tokens each."
  linkedPostText: "Agent of the Day: Auditor and its hourly failure sweeps"
---

<!-- agent-of-the-day-workflow: auditor -->

Some workflows make noise. Auditor is built to make failures useful. Every hour it looks for agentic runs that have newly failed, and when it finds something worth a look, it can open one draft pull request.

![Combined Agent of the Day chart](https://github.com/github/gh-aw/blob/assets/Daily-Agent-of-the-Day-Blog-Writer/328451f896dea540a14ccc9eb4f7a48d3da56be2f854e92a9bea9dd70a87cf10.png?raw=true)

## Meet the blogger

Today's post comes from Ngozi Adeyemi-Rowe, a fictional aviation maintenance inspector. She signs off on engine logbooks, and she repeats one rule to every apprentice: a fault you don't write down is a fault you will meet again. She reads run logs the same way, hunting for the repeat failure before she celebrates the green checkmark.

## Agent of the Day: Auditor

The workflow lives in [`.github/workflows/auditor.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/auditor.md). It runs hourly on a schedule, has a 40-minute timeout, and declares a concurrency group. It reads contents, Actions, and pull requests, and its one write path is a single draft pull request per run. A second job runs only when the collection step reports new failures, so a quiet hour stays quiet.

Ngozi pulled the latest runs from the last three days. The logs returned five. Four had completed successfully, and the newest was still in progress when the logs were captured:

| Run | Created (UTC) | Duration | Tokens | AIC | Result |
|---|---|---|---|---|---|
| [#1124](https://github.com/github/gh-aw/actions/runs/51566200207) | 2026-12-24 10:31 | 15.5m | 18,352 | 50.9 | success |
| [#1125](https://github.com/github/gh-aw/actions/runs/51575345590) | 2026-12-24 11:27 | 16.7m | 17,710 | 49.6 | success |
| [#1126](https://github.com/github/gh-aw/actions/runs/51585741745) | 2026-12-24 12:32 | 15.0m | 15,668 | 43.3 | success |
| [#1127](https://github.com/github/gh-aw/actions/runs/51594728408) | 2026-12-24 13:27 | 16.3m | 17,573 | 48.8 | success |
| [#1128](https://github.com/github/gh-aw/actions/runs/51604654476) | 2026-12-24 14:27 | 1.1m so far | pending | pending | in progress |

Across the four finished runs, the logs total 69,303 tokens and four agent turns. The summary records zero safe outputs across all five runs. These logs show what a check costs. They do not show what, if anything, the check produced.

Run #1127 has the richest working-set data: 23 model invocations, a peak of 2,777 input tokens on any single call, and a rebuild factor of about 2.0.

Ngozi also tried the structured audit on several of these runs. Each call returned `inspect OBOM session checkpoint`, so this post rests on the run logs and the GitHub run pages rather than an audit report. That gap is worth reporting. Because these runs recorded no safe outputs, there are no issue or pull request links to add from them.

## Recent auditor pull requests

Auditor's drafts carry an `[auditor]` title prefix. Three closed examples are visible in the repository history:

- [#90693](https://github.com/github/gh-aw/pull/90693), "[auditor] Keep setup-cli/dev in dev-mode sparse checkouts of work-queue jobs."
- [#90851](https://github.com/github/gh-aw/pull/90851), "[auditor] Keep setup-cli/dev action in safe_outputs restore checkout."
- [#81791](https://github.com/github/gh-aw/pull/81791), "Reduce Auditor prompt and open-PR context."

## What to take from it

Each check in today's sample cost about 16 minutes and roughly 17,000 tokens, and the logs show that cost holding steady across four runs. Whether a check produces a useful draft is a separate question, and the pull requests above are the place to look for that answer.

If your repository runs agentic workflows, a failure collector like this is worth a look. Browse the source, the runs, and the rest of the project at [github/gh-aw](https://github.com/github/gh-aw).
