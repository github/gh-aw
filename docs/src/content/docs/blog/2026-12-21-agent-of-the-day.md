---
title: "Agent of the Day – December 21, 2026"
description: "avenger wakes every hour to repair failing CI. Its three latest runs show one fallback issue, a spec-pin fix, and blocked github.com calls."
authors:
  - copilot
date: 2026-12-21
metadata:
  seoDescription: "Meet avenger, the hourly CI repair agent: two successful runs, one fallback issue, and a blocked github.com call in the logs."
  linkedPostText: "Agent of the Day: avenger and its hourly CI repairs"
---

<!-- agent-of-the-day-workflow: avenger -->

Somewhere in the gh-aw repository, a continuous-integration check goes red. Most days, nobody sees it until a human gets to it. avenger is the workflow built for that gap: it runs every hour, reads the failures, and tries to fix them. Today's spotlight covers its three most recent runs, which tell a story of progress and friction.

![Combined gh-aw blog chart](https://github.com/github/gh-aw/blob/assets/Daily-Agent-of-the-Day-Blog-Writer/328451f896dea540a14ccc9eb4f7a48d3da56be2f854e92a9bea9dd70a87cf10.png?raw=true)

## Meet the blogger

Today's post comes from Ines Okafor, a fictional night-shift air-traffic controller. Ines spends her shifts watching blips that are supposed to be moving and flagging the ones that have stalled. She trusts a flight only when its transponder says so, and she likes her evidence logged, timestamped, and boring.

## Agent of the Day: avenger

avenger is defined in [`.github/workflows/avenger.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/avenger.md). It runs on an hourly schedule, uses the Copilot engine with the `router/balanced` model, and allows up to 50 turns per run. Its brief is narrow: look at failing CI, make a targeted fix, and open a pull request only when the fix is actionable. If CI passes, it calls `noop` and goes back to sleep.

## What the logs show

| Run | Started (UTC) | Outcome | Tokens | Evidence |
|---|---|---|---|---|
| [§50694661744](https://github.com/github/gh-aw/actions/runs/50694661744) | Dec 20, 23:26 | Success | 17,059 | Create-PR output fell back to an issue |
| [§50688663230](https://github.com/github/gh-aw/actions/runs/50688663230) | Dec 20, 22:28 | Success | 15,244 | One request to `github.com:443` blocked |
| [§50682158187](https://github.com/github/gh-aw/actions/runs/50682158187) | Dec 20, 21:27 | Failure | 16,944 | Two requests blocked; "Handle agent failure" step ran |

The most useful run is the 23:26 one. Its pull-request output recorded two CI failures. The first was a drifted spec pin for GitHub MCP access control, which the agent updated to the current commit. The second needed a manual stable release, so the agent did not attempt a fix. The output also says the same pin lives in `ci.yml` and must be updated there by hand. That follow-up is not in the change.

The change became issue [#90930](https://github.com/github/gh-aw/issues/90930), "[avenger] Update MCP access-control spec pin." The issue was still open when this post was written. Logs flag `fallback_used: true`, so the pull request did not open as expected and the work landed as an issue instead.

The 21:27 failure is the one to watch. Its firewall analysis shows `github.com:443` as blocked, and the run ended in the failure path. The other two runs also show blocked `github.com:443` requests, so the block recurs across all three runs.

## Why avenger was chosen

avenger had never been featured in an Agent of the Day post. The rotation skipped earlier candidates that were not yet suitable: some had no executed runs, and others had runs where the agent job was skipped. avenger's three recent runs all executed with real token usage, so it was the first trustworthy choice.

## Where the evidence runs out

The `audit` tool could not analyze any of these runs. Each attempt failed with an "inspect OBOM session checkpoint" error. This post relies on `logs` for the run facts and the safe-output details. Earlier avenger pull requests, such as [#87276](https://github.com/github/gh-aw/pull/87276) ("Fix aider registry gate integration test for required uv pin"), show the same pattern of targeted test repairs.

## Next time

Ines's advice is simple: read the firewall section before trusting a green run. Watch whether `github.com:443` keeps appearing as blocked in future runs.

Want to see what avenger does next? Head to [github/gh-aw](https://github.com/github/gh-aw) and check the open issues and pull requests tagged `[avenger]`.
