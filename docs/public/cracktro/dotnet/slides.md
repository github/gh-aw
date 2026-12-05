# Cracktro slide list

Ordered slides of this deck, linked by stable Id (`#<id>`), never by position. Format: one `###` section
`<Heading> {#<id>}` per slide, then `####` fields Notes (optional: `illustrative`), Summary, Keywords, Captions.
Band headers are generated from `BANDS` in deck.js; list them too, with a Summary starting `Band header (<band>):`.

### Agents on .NET {#title}

#### Summary

Standalone title band: agents keep the busiest public .NET repositories triaged, reviewed and green while maintainers keep the decisions.

#### Keywords

dotnet, .NET, agentic workflows, gh-aw, Copilot, fleet, title, solo band

#### Captions

- Agents on dot NET.
- They triage, review and keep builds green; maintainers keep the decisions.

### A fleet, not a pilot {#fleet}

#### Summary

Measured fleet size across public dotnet repositories: workflow and repository counts, monthly runs as a capped floor, and the trigger mix led by manual dispatch and schedules.

#### Keywords

fleet, inventory, KPI, runs, triggers, workflow_dispatch, schedule, slash command, Copilot engine

#### Captions

- Dozens of agentic workflows run across public dot NET repositories.
- Almost every one keeps a manual trigger.

### Five jobs, 96 workflows {#inventory}

#### Summary

Every workflow as a tile, grouped into five jobs: triage, review, CI failures, fixers and upkeep; steps isolate dormant and busiest workflows.

#### Keywords

inventory, clusters, triage, review, CI, fixers, upkeep, dormant, heat map

#### Captions

- Five jobs, evenly spread.
- Some workflows are dormant; a few run thousands of times.

### Half the runs never wake the agent {#activation-gate}

#### Summary

In a sample of completed runs, about half are skipped by the activation gate before any agent starts; the rest mostly succeed.

#### Keywords

activation gate, pre-activation, skipped runs, slash command, check_run, cost, tokens

#### Captions

- About half of all runs stop at the gate.
- No agent, no tokens, when there is nothing to do.

### Triage {#triage}

#### Summary

Band header (Triage): labels, issue types and duplicates proposed by agents from a maintainer's slash command.

#### Keywords

triage, labels, issue type, duplicates, band

#### Captions

- Triage: labels from a slash command.
- Agents propose; maintainers decide.

### Labels in, guesswork out {#triage-hero}

#### Summary

dotnet/maui issue-triage: a maintainer's /issue comment wakes an agent that proposes at most ten labels from an allowlist; the roster shows every triage workflow in the fleet.

#### Keywords

issue-triage, add-labels, allowlist, slash_command, pat_pool, maui, aspnetcore, sdk, wpf, SqlClient

#### Captions

- A maintainer types slash issue.
- The agent proposes labels from an allowlist; the maintainer keeps the call.

### Review {#review}

#### Summary

Band header (Review): a read-only second reader on pull requests that comments but never merges.

#### Keywords

review, pull request, code review, band

#### Captions

- Review: a second reader on every pull request.
- The agent reads; a human merges.

### A second reader, never a merger {#review-hero}

#### Summary

dotnet/aspnetcore pull-request-review: /review pins the PR head, an agent reviews read-only and the output job posts at most one comment.

#### Keywords

pull-request-review, reviewer, add-comment, max 1, freeze head, read-only, aspnetcore, macios, android, msbuild

#### Captions

- Slash review on a pull request.
- One comment, no write access for the agent, and a human merges.

### CI failures {#ci-failures}

#### Summary

Band header (CI failures): agents explain red builds on the pull request where authors already look.

#### Keywords

CI, build failure, check run, band

#### Captions

- CI failures: explain red builds where authors look.
- A build log in, a diagnosis out.

### Red builds explain themselves {#ci-hero}

#### Summary

build-failure-analysis, shared across fsharp, roslyn, sdk and arcade: a completed check run fetches the MSBuild binlog and only then asks the agent to explain the failure.

#### Keywords

build-failure-analysis, check_run, binlog, MSBuild, Azure DevOps, ci-failure-scan, Known Build Error, shared workflow, dotnet/skills

#### Captions

- A check run finishes.
- If a build log exists, the agent explains the failure on the pull request.

### Fixers {#fixers}

#### Summary

Band header (Fixers): one workflow finds a problem, another turns it into a fix pull request.

#### Keywords

fixers, detector, fixer, hand-off, band

#### Captions

- Fixers: find with one workflow, fix with another.
- An issue sits between the two.

### Hunt, file, then fix {#fix-hero}

#### Summary

dotnet/maui daily-leak-hunter files issues only for proven memory leaks; leak-fixer turns the oldest into a pull request, with an issue as the auditable hand-off.

#### Keywords

daily-leak-hunter, leak-fixer, memory leak, create-issue, create-pull-request, flaky-test-fixer, issue-monster, nightly-fix-finder, schedule

#### Captions

- Every twelve hours, hunt for proven leaks.
- A second workflow drafts the fix; a maintainer reviews it.

### Upkeep {#upkeep}

#### Summary

Band header (Upkeep): weekly chores that usually end in noop.

#### Keywords

upkeep, maintenance, dependencies, band

#### Captions

- Upkeep: weekly chores that usually do nothing.
- And when there is work, one issue says so.

### Boring on purpose {#upkeep-hero}

#### Summary

dotnet/maui aw-version-update checks weekly for a gh-aw upgrade, ends in noop by default and files at most one tracking issue for a maintainer.

#### Keywords

aw-version-update, noop, create-issue, weekly, dependency update, dependabot bundler, version maintenance

#### Captions

- Once a week, check for an upgrade.
- Usually nothing; otherwise one issue for a maintainer.

### Outcomes {#outcomes}

#### Summary

Band header (Outcomes): what agents may write through safe outputs, and the footprints they left on pull requests and issues.

#### Keywords

outcomes, results, safe outputs, band

#### Captions

- Outcomes: what agents may write, and what they wrote.
- Permissions first, then the footprints.

### Comment often, merge almost never {#guardrails}

#### Summary

Safe outputs declared across the fleet: comments, pull requests, issues and labels dominate, and merging is declared by a single workflow.

#### Keywords

safe outputs, guardrails, add-comment, create-pull-request, merge-pull-request, permissions, least privilege

#### Captions

- Agents never write directly.
- They comment often and almost never merge.

### Merged PRs an agent touched {#results}

#### Summary

Pull requests and issues carrying an agentic workflow footer per repository, including human pull requests an agent commented on.

#### Keywords

results, footprints, pull requests, merged, issues, footer, gh-aw-workflow-id, traceability

#### Captions

- Agent footprints on pull requests and issues, repository by repository.
- Footers make every agent contribution traceable.

### Copy the pattern {#finale}

#### Summary

The reusable pattern: narrow trigger, cheap gate, read-only agent, one or two safe outputs and a human decision; with dormant workflows and where to start.

#### Keywords

pattern, finale, dormant, reuse, getting started, docs

#### Captions

- Narrow trigger, cheap gate, read-only agent, small outputs, human decision.
- Start with the docs, and reuse before you write.
