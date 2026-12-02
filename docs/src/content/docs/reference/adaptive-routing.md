---
title: Routing Learning
description: Record routed workflow outcomes and let opted-in workflows test and switch models using their own history.
sidebar:
  order: 606
---

[Model routing](/gh-aw/reference/model-routing/) chooses a model and reasoning effort for each run from the task in front of it. Set `learning: observe` under `model-routing` to record which model and effort ran, whether the workflow completed its task, and what it cost without changing which model runs. Set `learning: true` to enable live routing learning, letting the firewall keep a reliable incumbent, test promising rivals, suspend failing models, and switch when the workflow's own evidence warrants it.

For example, if the router's pick for an issue triage workflow moves from model B to model A, `learning: observe` keeps running A while recording what live learning would have chosen. With `learning: true`, the firewall keeps serving B while its record is strong, tests cheaper eligible rivals within exposure limits (at most every other eligible run for queued workflows, or quarter-hour test turns for overlapping ones), and switches only when a rival's measured record justifies it.

## Turn it on

Add `learning: observe` (or `learning: true` for live routing learning) to the top-level `model-routing` block of a routed workflow:

```aw wrap
---
on:
  issues:
    types: [opened]
permissions:
  contents: read
  issues: read
engine: copilot
model: router/balanced
model-routing:
  learning: true
safe-outputs:
  add-comment:
---
Read the new issue and post one suggested next step.
```

To turn it on for every eligible workflow in a repository, set the default in `.github/workflows/aw.json` and recompile:

```json title=".github/workflows/aw.json"
{
  "model_routing": { "learning": "observe" }
}
```

Precedence: the workflow's own `learning` value, then the first import that sets it, then the repository default, which is off. Supported values are `observe`, `true`, and `false`. `learning: false` stops learning and recording without disabling routing or deleting history. To roll back from live learning, set `learning: observe` (keeps recording evidence while restoring ordinary routing) or `learning: false`, then recompile.

Live routing learning requires AWF `v0.29.21` or newer (the default pin) and a matching `apiProxy` image. If a workflow explicitly pins an older firewall version or `apiProxy` image, compilation emits a warning, keeps the explicit pin unchanged, runs the workflow in `observe` mode, and omits the pre-run summary file.

Learning does not enable routing or require a shortlist. With `allowed-models`, declare the list once (alongside `learning` or in an import) and use literal router model values.

## Which workflows take part

A workflow takes part when AWF model routing chooses its main agent's model on a Copilot, Claude, or Codex engine: `model: router`, a fixed level such as `router/balanced`, the [default routing](/gh-aw/reference/model-routing/#default-routing-for-workflows-without-a-model) for workflows without a model, or a model expression that resolves to a router value. It must emit a `conclusion` job to publish the unified session, so workflows that use `tools.comment-memory` without `safe-outputs` need a `safe-outputs` block. `tools.repo-memory` is not required. Work-queue workers, reusable workflows (`on: workflow_call`), and [experiments](/gh-aw/reference/experiments/) are excluded. Setting `learning` on an excluded workflow, directly or through an import, fails compilation with the reason; the repository default skips such workflows silently.

gh-aw records only the first attempt of a run that uses the default-branch definition, so re-runs and pull request runs are skipped. Each such attempt is recorded once the agent job has run, whether it succeeded or failed.

## What is recorded

After the run's `conclusion` job publishes its unified session, `push_routing_history` appends one `runs.jsonl` line per run, recording the routing verdict (and why a run did not count), the selected model and effort, and AWF's priced cost:

```json
{"run": "44156334376", "number": 812, "attempt": 1, "at": "2026-11-19T17:02:40Z", "generation": "<definition hash>", "scope": "copilot/cost/shared", "mode": "observe", "role": "observe", "pair": "github-copilot/model-a@high", "outcome": "failure", "credits": 12.0, "counted": true, "note": null}
```

A run counts as a success or failure only when the verdict says its result was about the selected model. Otherwise its line records why it did not count, such as `infrastructure`, `cancelled`, `rate_limited`, or `no_agent` (AWF did not route the run, or the agent made no request). If a run's own save fails, the next save finds it in the workflow's run list and records it as `unsaved`. If a re-run is in progress, the writer checks the first attempt without waiting for the re-run to finish.

`state.json` keeps each model and effort's recent outcomes with their credits and token counts, plus average cost, current streak, and a success-rate summary. It also tracks verified coverage (`reconciled_through` and `unresolved_runs`) independently of the 500-line `runs.jsonl` window and `last_run`. An aged-out run is never charged twice, and a failed run-list lookup never advances coverage past a gap. A run number missing from an unfiltered page stays in `unresolved_runs` unless a single page brackets both sides of the gap and shows the higher listed neighbor is older than 5 minutes. A gap that straddles the page 1 / page 2 boundary stays unresolved.

Providers report input counts with or without cached tokens. When AWF's record does not say which, Anthropic counts are treated as excluding cached tokens, OpenAI counts as including them, and for other providers (including Copilot) a count below the cached count is taken to exclude them, and any other count to include them. Copilot token counts are therefore approximate; its credits are what AWF priced.

Editing the workflow starts a new generation: earlier failures are forgiven, successes are kept, and a late-finishing run of the older definition does not count. Reconciliation continues from the previous verified floor, so a failed first save under the new definition is not dropped. Records are shared across routing levels unless the workflow chooses its level at run time, in which case each level keeps its own.

`last_run` is the highest recorded run number, not proof that every earlier result was saved. For example, if run 12 saves while run 11 is still active, coverage can reach 12 with 11 in `unresolved_runs`. A missing Actions listing entry does not prove that 11 saved; only the writer settles that obligation. Histories without `reconciled_through` do not yet report verified coverage.

On an empty history, the first save records its own run, sets `reconciled_through` to that number with `unresolved_runs: []`, makes zero Actions run-list calls, and skips pre-opt-in history. `prepare_routing_history` denies live exploration whenever `run_number <= reconciled_through` unless `run_number` is listed in `unresolved_runs`, so an out-of-order earlier run cannot test after a higher-numbered first writer has set coverage. On healthy sequential runs (`run_number <= reconciled_through + 1`, empty `unresolved_runs`), `push_routing_history` makes zero listing calls.

When reconciliation is needed, `push_routing_history` fetches at most 2 newest unfiltered pages (200 runs) per save, including push-conflict retries, and checks jobs only for eligible non-success runs. If that budget runs out, the writer saves its own observation without advancing `reconciled_through` and defers reconciliation. If the gap from `reconciled_through` exceeds 200 runs, the writer saves without advancing it. If an `unresolved_runs` entry ages past 200 runs, `reconciled_through` can still advance for newer runs, but that entry stays pending. In the last two cases, live exploration stays paused until an operator runs `gh aw routing reset <workflow>`. Histories with legacy pre-first-write coverage (`reconciled_through: 0` or a `first_write_run` field) should also be reset. Reset does not recover missing observations.

## The branch

Each workflow's history lives on its own branch, `memory/adaptive-routing/<workflow>`, named after the lock file without `.lock.yml`, so renaming the workflow file starts a new history. The first save creates the branch from its own root commit, and every commit is made through the GitHub API, which signs it. gh-aw never force-pushes or deletes the branch.

The agent never sees or writes the history: the branch is not checked out for it, is not in its prompt, and no repo-memory entry may use a branch under `memory/adaptive-routing/`, directly or through a run-time expression.

## The added job and permission

Opting in adds one job, `push_routing_history`, which runs after `conclusion` whenever the agent job ran, with `contents: write` to save and `actions: read` to list runs. It has no concurrency group. Each save commits only on the branch head it read; if another run saved first, it re-reads and reapplies its run, so every run lands once. If the save still cannot land, the job fails and the run shows it. Dry-run compilations (`--dry-run`) omit the job, so dry runs are neither recorded nor charged as `unsaved`.

Opting in also adds a trusted `prepare_routing_history` step to the `agent` job (AWF `v0.29.21+`), which needs `contents: read`, plus `actions: read` for live or overlapping workflows. Explicit denials such as `permissions: {}` or `contents: none` / `actions: none` are never widened. The prompt and non-learning behavior are unchanged. The agent job also uploads an `agent-output-fallback` artifact, even without explicit `safe-outputs:`, gated on the same secret redaction and envelope validation steps. It carries safe outputs, usage totals, error categories (`agent-errors.jsonl`), routing files (`token-usage.jsonl`, `model-routing.jsonl`, `adaptive-selection.jsonl`), and two allowlisted, content-free files: `agent/upstream-errors-fallback.jsonl` (event discriminator, `request_id`, and HTTP `status` only, with no headers or bodies) and `agent/routing-refusal.json`. If the large `agent` upload times out, `conclusion` recovers the `routing.observation` verdict and selection receipt from this fallback alone.

## Branch rulesets

Commits to the history are signed, so they satisfy rulesets on `memory/**` that require signed commits. The job saves with the workflow's `GITHUB_TOKEN`, so a ruleset that restricts who can update `memory/**` must allow GitHub Actions to update `memory/adaptive-routing/**`; otherwise the save fails and the run reports it.

## Retention

The history keeps each run's model, effort, verdict, credits, and token counts, never prompts or agent output. In `state.json`, each model and effort keeps its newest 50 outcomes within 60 days; `runs.jsonl` keeps the last 500 runs. Every earlier version of both files remains in the branch's Git history. To remove the history entirely, delete the branch by hand; the next run starts a new one.

## Status and reset

`gh aw routing status` lists the repository's routing histories. Pass a workflow to see per-scope evidence: the incumbent, next action, `all_suspended`, and each model and effort's runs, expected and hopeful success rates (as of the last save), average credits, streak, tests, suspension, and `no_turn` skip counts with capacities. Add `--json` for machine-readable output.

```bash
gh aw routing status issue-triage
```

`gh aw routing reset <workflow>` starts a history afresh. In one commit that lands only if no run saved in the meantime, it stops every run up to the latest run number from counting, empties the evidence, and clears reconciliation obligations at or below the reset point (higher obligations are kept). It keeps `runs.jsonl`, never deletes the branch, needs write access, and discards learned evidence through the reset point without recovering missing observations.

## Verify an observe pilot

For an unreleased build, record the full gh-aw commit SHA, build the compiler from it, pass the same SHA to `compile --gh-aw-ref`, and confirm the lock uses `github/gh-aw/actions/setup@<SHA>`. The flag pins runtime actions only. The [reviewed observe baseline](https://github.com/github/gh-aw/commit/7154b590ec1dda07344713fccefc8e2a4e2a3866) includes `model-routing.learning` and the writer fixes for pagination, deleted runs, and active re-runs.

Record the first opted-in run ID, not the first successful save. For an [eligible workflow](#which-workflows-take-part), each first attempt on the default-branch definition that runs the agent and is not a dry run owes an observation. Check that its `push_routing_history` job succeeded and its `run` ID appears once in `runs.jsonl`. If the opening run owed no save (for example, a `pull_request` run), record why and check the first eligible attempt instead.

When the last pilot writer finishes, record the history branch head and compare the eligible first attempts with that revision's rows by run ID, checking for missing or duplicate rows. Use attempt 1's writer result even if the run was re-run. If rows rolled off, use [earlier branch revisions](#retention) and count each appended row once.

A row with `note: "unsaved"` records a failed save but does not recover the observation. If two eligible writers failed before the first successful save and history shows neither ID, report both. Zero `unsaved` rows does not prove that every observation was saved.

## Limits

- Observe mode only records evidence; it never changes which model runs and makes no recommendation.
- A history belongs to one workflow file. Reusable workflows cannot take part, because each caller numbers its own runs.
- A run that ends before the agent job starts, or whose usage artifact was never published, is not recorded by its own save.
- A failed, cancelled, timed-out, or skipped `push_routing_history` after an agent run is charged as `unsaved` by a later save once history exists. Both prepare and push read at most 2 newest unfiltered pages (200 runs), across default-branch, `pull_request_target`, and ineligible runs. `prepare_routing_history` derives `in_flight` runs from those pages and ignores expired non-completed runs: pre-start runs (`requested`, `pending`, `queued`) older than 30 minutes in overlapping mode (`stale_run` rejects them if they later start), and any non-completed run (including `waiting` or `in_progress`) older than `max(24 hours, 30 min + max_run_time)` in either mode.
