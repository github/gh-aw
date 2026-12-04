# .NET fleet deck slide list

The ordered slide list of the .NET fleet deck (`docs/public/cracktro/dotnet/`), in reading order, band headers included. Same format and rules as the main list (`../../slides.md` "Format"); the docs build injects it into the deck page's JSON-LD, agent-guide slide index and `captions.js`. Slide data comes from `fleet-data.js` (`../../refresh/fleet.md`), so summaries state durable takeaways, never counts. This deck has no recorded voice track; the voice button reads captions with the browser's speech synthesis.

## Slides

### Agentic Workflows across .NET {#title}

#### Summary

Title slide: a tour of the agentic workflows that the public .NET repositories run, built from their own workflow files and Actions history.

#### Keywords

dotnet, .NET, gh-aw, GitHub Agentic Workflows, organization, fleet, talk, cover

#### Captions

- Welcome! Today we tour the agentic workflows running across the public .NET repositories.
- Real workflow files, real runs: we will see which jobs these teams hand to agents.

### The fleet in numbers {#fleet-in-numbers}

#### Summary

The scope of the tour: how many public .NET repositories run compiled agentic workflows, how many runs started, and how many actually woke the agent.

#### Keywords

dotnet, .NET, fleet, organization, measured, runs, scope, overview, activation gate, snapshot

#### Captions

- How big is the fleet we are looking at?
- We counted every compiled workflow, every run in a month, and how many of those runs actually woke the agent.

### Where the agents work {#fleet-at-a-glance}

#### Summary

Every compiled agentic workflow across the .NET repositories, grouped by the job it does; fixing CI, triage and review lead because they carry the most repeated toil.

#### Keywords

matrix, heat map, repositories, clusters, jobs, CI, triage, review, inventory

#### Captions

- Where do the agents actually work across .NET?
- Mostly on toil: keeping CI green, triaging issues and reviewing pull requests, with improvements and docs close behind.

### Most runs never wake the agent {#when-they-run}

#### Summary

Workflows listen to busy events, but a cheap activation job filters most runs before any model starts, so the agent wakes only when the event qualifies.

#### Keywords

triggers, schedule, slash command, label, dispatch, activation gate, skipped runs, cost

#### Captions

- These workflows fire on schedules, commands, labels and busy repository events.
- And most runs stop at the activation gate: a cheap check decides before any model is paid for.

### Agents read; safe outputs write {#what-they-may-write}

#### Summary

Each workflow declares the few writes its agent may request; the agent holds a read-only token and a separate job validates and applies its requests, with comments far more common than pull requests.

#### Keywords

safe outputs, permissions, read-only token, add comment, create pull request, labels, least privilege, pipeline

#### Captions

- So what can these agents change?
- Only what each workflow declares: comments lead, pull requests come next, and a separate job applies every write.

### Keep CI green {#keep-ci-green}

#### Summary

Band header (ci): agents read failing builds and propose the smallest fix.

#### Keywords

continuous integration, build failures, flaky tests, CI health, build logs

#### Captions

- First band: keeping CI green.
- Agents read the failing build and propose the smallest fix.

### Hunt untracked CI failures {#sdk-ci-quality-monitor}

#### Summary

A daily SDK workflow investigates public CI failures and files issues only for build and test problems nobody has tracked yet.

#### Keywords

SDK, CI quality monitor, daily schedule, create issue, untracked failures, test quality

#### Captions

- In the SDK repository, a daily agent hunts through CI failures.
- It files an issue only when the failure is new and actionable, so the backlog stays honest.

### Diagnose a red build, propose the fix {#fsharp-build-failure-analysis}

#### Summary

When the F# pull request build fails, an agent downloads the failed jobs' binary logs, diagnoses the cause and proposes a fix on the pull request.

#### Keywords

F#, build failure analysis, binary logs, Azure Pipelines, pull request comment, push to branch, review comment

#### Captions

- In F#, a red pull request build wakes an agent.
- It reads the binary logs, explains the failure and suggests the fix right on the pull request.

### Every CI workflow {#ci-roster}

#### Summary

Every CI workflow in the fleet, by agent runs; the same build-failure analysis runs in several repositories, one design copied and tuned.

#### Keywords

roster, list, build failure analysis, CI status, failure scan, devops health, postmortem

#### Captions

- Here is every CI workflow, busiest first.
- Notice the repeats: one build-failure analysis design, copied and tuned across repositories.

### Triage the inbox {#triage-the-inbox}

#### Summary

Band header (triage): labels, duplicates and a first answer for every issue.

#### Keywords

issue triage, labeling, duplicates, inbox, first response

#### Captions

- Next band: triaging the inbox.
- Labels, duplicates and a first answer for every issue.

### Label issues on command {#maui-issue-triage}

#### Summary

In MAUI, an authorized maintainer types a triage command and an agent applies evidence-backed labels and explains them in a comment.

#### Keywords

MAUI, slash command, issue triage, add labels, remove labels, maintainer command, roles

#### Captions

- In MAUI, triage starts when a maintainer types a command.
- The agent applies labels backed by evidence and leaves a comment explaining why.

### Triage every new issue {#aspnetcore-issue-triage-agent}

#### Summary

In ASP.NET Core, every newly opened issue gets an area label, an issue type and a duplicate search before a person looks at it.

#### Keywords

ASP.NET Core, new issue, area label, issue type, duplicate detection, event trigger

#### Captions

- ASP.NET Core takes the other route: triage on every new issue.
- The agent sets the area, the type and checks for duplicates before anyone reads it.

### Every triage workflow {#triage-roster}

#### Summary

Every triage workflow in the fleet, by agent runs; triage runs on new issues, on labels, on a schedule or on a maintainer's command.

#### Keywords

roster, list, labeler, duplicate detector, regression triage, flaky tests, issue investigation

#### Captions

- Here is every triage workflow.
- Some wake on each issue, some on a label, a schedule or a maintainer's command.

### Review pull requests {#review-pull-requests}

#### Summary

Band header (review): expert reviewers on request; advisory, never a merge gate.

#### Keywords

code review, pull request review, reviewer, advisory, review comments

#### Captions

- Third band: reviewing pull requests.
- Expert reviewers on request, offering advice rather than gating the merge.

### An expert reviewer on request {#maui-copilot-review-expert}

#### Summary

In MAUI, a comment on an authorized pull request starts a read-only expert reviewer that posts review comments and a review.

#### Keywords

MAUI, expert review, issue comment, submit review, review comment, read-only

#### Captions

- In MAUI, a comment on a pull request summons an expert reviewer.
- It reads the change and answers with review comments; people still decide.

### Advisory review, never a gate {#aspnetcore-pull-request-review}

#### Summary

In ASP.NET Core, a maintainer-invoked review uses the repository's code-review skill and publishes validated findings as one comment-only review.

#### Keywords

ASP.NET Core, code-review skill, maintainer invoked, comment-only review, slash command, advisory

#### Captions

- ASP.NET Core's reviewer runs only when a maintainer asks.
- It posts one comment-only review, so it advises and never blocks the merge.

### Every review workflow {#review-roster}

#### Summary

Every review workflow in the fleet, by agent runs; reviewers run on request or as pull requests open, and answer with comments and reviews.

#### Keywords

roster, list, review on open, docs check, security scan, malicious scan, holistic review

#### Captions

- Here is every review workflow.
- They run on request or as pull requests open, and answer with comments and reviews.

### Improve the code {#improve-the-code}

#### Summary

Band header (improve): agents that open pull requests for people to review.

#### Keywords

code improvement, refactoring, fixes, pull requests, automation

#### Captions

- Fourth band: improving the code.
- These agents open pull requests for people to review.

### Review, fix, repeat {#maui-maui-expert-autopilot}

#### Summary

In MAUI, one maintainer command drives a pull request toward mergeable by looping expert review, fixes and test runs on the same branch until people can decide.

#### Keywords

MAUI, autopilot, expert review, push to pull request branch, resolve review thread, slash command, loop

#### Captions

- In MAUI, one command puts a pull request on autopilot.
- The agent reviews, fixes, runs the tests and repeats until the change is ready for a person.

### Find and fix memory leaks {#maui-leak-fixer}

#### Summary

In MAUI, a scheduled agent turns one open leak-scan issue into a validated draft pull request with the fix.

#### Keywords

MAUI, memory leaks, leak hunter, draft pull request, schedule, issue to pull request

#### Captions

- MAUI pairs a leak hunter with a leak fixer.
- The fixer takes one reported leak and opens a draft pull request with a validated fix.

### Every improvement workflow {#improve-roster}

#### Summary

Every improvement workflow in the fleet, by agent runs; improvers open pull requests for people to review, and most run on a schedule.

#### Keywords

roster, list, repo assist, issue monster, test quarantine, dreaming, refactoring, scheduled

#### Captions

- Here is every improvement workflow.
- Most run on a schedule, and their work arrives as pull requests to review.

### Upkeep {#upkeep}

#### Summary

Band header (upkeep): dependencies, labels and release chores.

#### Keywords

maintenance, dependencies, chores, housekeeping, versions

#### Captions

- Fifth band: upkeep.
- Dependencies, labels and release chores.

### Every upkeep workflow {#upkeep-roster}

#### Summary

Every upkeep workflow in the fleet, by agent runs; upkeep agents run on a schedule for dependency bumps, version updates and stale pull requests.

#### Keywords

roster, list, dependency updates, version maintenance, stale pull requests, workflow updates, Dependabot bundler

#### Captions

- Here is every upkeep workflow.
- They run on a schedule: dependency bumps, version updates and stale pull requests.

### Docs and reports {#docs-and-reports}

#### Summary

Band header (docs): drafts and status reports that maintainers publish.

#### Keywords

documentation, reports, release notes, status, drafts

#### Captions

- Last band: docs and reports.
- Agents draft; maintainers publish.

### Draft the breaking change doc {#runtime-breaking-change-doc}

#### Summary

In the .NET runtime, labeling a merged pull request as needing breaking change docs starts an agent that drafts the documentation for people to file.

#### Keywords

runtime, breaking change, documentation, label trigger, draft, merged pull request

#### Captions

- In the runtime repository, one label asks for breaking change docs.
- The agent drafts them from the merged pull request, and people take it from there.

### A daily status report {#maui-daily-repo-status}

#### Summary

In MAUI, a daily agent gathers recent issues, pull requests and releases and files a repository status report as an issue.

#### Keywords

MAUI, daily status, report, create issue, schedule, repository activity

#### Captions

- MAUI also gets a daily status report.
- An agent gathers the day's activity and files it as an issue.

### Every docs and report workflow {#docs-roster}

#### Summary

Every docs and report workflow in the fleet, by agent runs; docs agents draft and maintainers publish.

#### Keywords

roster, list, release notes, API diff, docs from code, markdown lint, eval insights

#### Captions

- Here is every docs and report workflow.
- Docs agents draft; maintainers publish.

### Good workflows spread {#patterns-that-repeat}

#### Summary

The same workflow files appear in several .NET repositories: issue triage and build-failure analysis spread because a working design is easy to copy and tune.

#### Keywords

reuse, patterns, shared workflows, copy, issue triage, build failure analysis, review on open

#### Captions

- Some workflow files show up again and again across repositories.
- Issue triage and build-failure analysis spread because a design that works is easy to copy.

### Gate early, read only, decide {#finale}

#### Summary

Finale: gate early, keep agents read-only, and leave the decision with maintainers; these habits let the .NET repositories run agents in public while people keep the final say.

#### Keywords

takeaways, conclusion, activation gate, safe outputs, human review, getting started

#### Captions

- Three habits stand out across .NET: gate early, keep agents read-only, and let people decide.
- That is how a big open-source organization runs agents in public, and you can start with one workflow.
