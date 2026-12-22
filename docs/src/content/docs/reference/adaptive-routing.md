---
title: Adaptive Routing
description: Use a routed workflow's recorded outcomes and costs to test and switch models.
sidebar:
  order: 606
---

[Model routing](/gh-aw/reference/model-routing/) chooses a model and reasoning effort for each run from the task in front of it. Adaptive routing also uses the workflow's own outcomes and costs to keep a reliable incumbent, test promising alternatives, and switch when the evidence warrants it.

For example, if an issue triage workflow has a reliable incumbent, the firewall keeps using it while testing cheaper eligible models within a 20-test budget. A challenger takes over only when its measured record meets the success requirement and its latest counted run succeeded. Overlapping workflows use quarter-hour test turns with at most one active test.

## Turn it on

Add `adaptive: true` to the top-level `model-routing` block of a routed workflow:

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
  adaptive: true
safe-outputs:
  add-comment:
---
Read the new issue and post one suggested next step.
```

To turn it on for every eligible workflow in a repository, set the default in `.github/workflows/aw.json` and recompile:

```json title=".github/workflows/aw.json"
{
  "model_routing": { "adaptive": true }
}
```

A workflow's own boolean `adaptive` value wins, then the first import that sets it, then the repository default. The default is off. Set `adaptive: false` and recompile to stop adapting and recording without disabling ordinary model routing or deleting history.

Adaptive routing requires AWF `v0.29.24` or newer and a compatible `apiProxy` image. See [Enterprise Configuration](/gh-aw/reference/enterprise-configuration/#component-versions-and-validation-evidence) for the default pin. An explicit `adaptive: true` in a workflow or import fails compilation with an older pin. The repository default skips that workflow without changing its pin or ordinary routing.

Adaptive routing does not enable model routing or require a shortlist. If you use `allowed-models`, declare the list once, alongside `adaptive` or in a separate import, and use a literal router model value as usual.

When migrating existing workflows or imports, replace `learning: true` or `learning: observe` with `adaptive: true`, and replace `learning: false` with `adaptive: false`. Make the same replacement under `model_routing` in `aw.json`. The old key is rejected at compile time. This rename preserves the existing history and generation.

## Which workflows take part

A workflow takes part when its main agent's model is chosen by AWF model routing on a Copilot, Claude, Codex, or Pi engine: `model: router`, a fixed level such as `router/balanced`, the [default routing](/gh-aw/reference/model-routing/#default-routing-for-workflows-without-a-model) for workflows without a model, or a model expression that resolves to a router value. It does not require `tools.repo-memory`, but it must emit a `conclusion` job to publish the unified session. Workflows using `tools.comment-memory` without `safe-outputs` omit `conclusion`.

Work-queue workers, reusable workflows (`on: workflow_call`), workflows running [experiments](/gh-aw/reference/experiments/), and workflows triggered only by `pull_request_review` or `pull_request_review_comment` are ineligible. An explicit `adaptive: true` fails compilation with the reason if the workflow cannot take part. The repository default skips it silently. `pull_request` and `pull_request_target` are eligible. Explicit opt-in on a workflow with both eligible triggers and `pull_request_review` or `pull_request_review_comment` warns that the latter runs will not be recorded.

Model expressions are supported for adaptive routing on Copilot, Claude, and Codex, but not on Pi.

At run time, gh-aw records first attempts whose workflow definition comes from the default branch, as well as trusted `pull_request` first attempts: same-repository, non-bot pull requests targeting the repository's default branch whose executing compiled lockfile matches the current default-branch lockfile. Fork pull requests, bot-triggered or bot-authored pull requests, pull requests targeting non-default branches, and `pull_request` re-runs skip the pre-run prepare step, judge-only evaluation runs, and the `push_routing_history` job through workflow conditions and run ordinary routing cleanly. For same-repository default-base first-attempt `pull_request` runs, both pre-run preparation and `push_routing_history` (before downloading artifacts and before each push attempt) verify that the executing lockfile matches the current default-branch lockfile; any mismatch, mid-run default-branch update, or verification error falls back to ordinary routing and exits the writer cleanly without writing history or resetting generations, and the writer never records a run whose prepare step denied or omitted trust. If an unexpected read-only `GITHUB_TOKEN` context blocks writing on a `pull_request` run (`Resource not accessible by integration`), `push_routing_history` warns and skips writing history cleanly without failing the run. Re-runs, `pull_request_review`, and `pull_request_review_comment` runs are never recorded. Every eligible first attempt is recorded once the agent job has run, whether the run succeeded or failed.

`pull_request` runs using `on.activation-context: current` also skip adaptive routing. An unchanged lockfile does not protect the prompts, imports, skills, or agent configuration loaded from the PR commit. Other triggers in the same workflow are unaffected.

## What is recorded

After the run's `conclusion` job has published its unified session, the `push_routing_history` job reads three things from it: the routing verdict (whether the run's result counts as evidence about the model and effort AWF selected, and if not, why), the model and effort AWF selected, and the run's cost as AWF priced it. It appends one line per run to `runs.jsonl`:

```json
{"run": "44156334376", "number": 812, "attempt": 1, "at": "2026-11-19T17:02:40Z", "generation": "<definition hash>", "scope": "copilot/cost/shared", "mode": "live", "role": "serve", "pair": "github-copilot/model-a@high", "outcome": "failure", "credits": 12.0, "counted": true, "unexplained": false, "note": null}
```

Successful agent output does not count as a win if the `safe_outputs` job fails. A pull request rejected because it edits files outside `allowed-files` counts as a failure when that rejection is confirmed and all other job-fatal item failures are also confirmed contract rejections. An attributed confirmed threat-detection finding counts as a failure even if `safe_outputs` was skipped or failed or a passing agent phase recovered from earlier upstream 5xx or 429 errors, while preserving cancellation skips, failed-agent platform and rate-limit skips, and pair attribution. An inconclusive threat-detection verdict (such as a detector crash, parse error, API quota error, or warning/failed/cancelled detection job) does not block an otherwise passing agent phase with valid terminal safe outputs, which proceeds through normal `safe_outputs` checks and routing quality judging without charging the unexplained-run window. A failed routed run with confirmed agent time-budget expiry, recorded either by the final harness attempt (`agent_time_limit_exceeded` in `harness_retry.json`) or by AWF's protected host-owned runtime outcome (`firewall.agent_runtime_outcome` with `outcome: "timed_out"` from AWF's agent-masked firewall directories), also counts as a failure (with or without terminal output) and disambiguates a harness `cancelled_or_timed_out` result, including markerless host timeouts where no harness attempt record was written, unless an explicit cancellation, rate limit, or genuine platform failure (such as an SDK idle timeout, watchdog kill, startup failure, crash signal, provider 5xx outage, or authentication, policy, proxy-guard, or transient platform error) is also present. A host-confirmed `cancelled` outcome skips as `cancelled`. Runs from older AWF versions without the host outcome file, legacy or uncorroborated timeouts with only `agentic_engine_timeout`, outages, permission errors, and unclassified or mixed failures skip as `infrastructure`. That skip reason does not charge the exploration pause budget. Explicit cancellation skips as `cancelled`.

A run counts as a success or a failure only when the verdict says its result was about the selected model. Otherwise its line explains why it did not count, for example `infrastructure`, `cancelled` or `rate_limited`, or `no_agent` when AWF did not route the run or its agent made no request. Each new first-attempt line also identifies its workflow definition (when known) and explicitly records `unexplained: true` or `false` to show whether it charged the unexplained-run budget. A live `no_agent` run does not count toward the unexplained-run exploration pause if the protected firewall logs show a failure before model selection and the collector reports no gaps in that routing evidence. If a run's own save fails, the next save finds the run in the workflow's run list and records it as `unsaved`. If a re-run is already in progress, the writer checks the first attempt without waiting for the re-run to finish.

A workflow can learn from runs where its main agent and a declared sub-agent use the same selected model and effort. For example, if `router/economy` selects `claude-haiku-5.5@xhigh` and a sub-agent declares `small`, clean `as_selected` records still count. A deviation matching that same declaration leaves the run with `unknown_evidence`, even if the request used a different Haiku model. When a declared sub-agent is dynamically bound at launch and backed by a protected proxy-written `subagent_selection` record in the firewall routing audit log, both collection-time attribution and routing history push replace that child's compile-time model and glob patterns with its resolved provider and concrete wire model (so a distinct-model child never triggers `pair_mismatch`, and a stale compile-time glob never makes the main agent look ambiguous); uncorroborated agent-writable launch records alone never alter attribution. Total run credits include all agent requests except the routing classifier, while the selected model's credits and tokens include all `as_selected` requests and exclude distinct-model sub-agent requests. That gives an upper-bound estimate for pricing untried challengers without attributing shared requests to the main agent for baseline repricing. Missing usage for any completed agent request leaves total credits unknown; missing usage for a completed selected request also leaves the selected token counts unknown. Conflicting routing, `provider` mismatch, or per-request `model_fallback` evidence leaves selected-pair costs unknown, even when total spend is known. The routing verdict and receipt trust AWF's structured evidence and do not compare the requested model name with the name echoed by the provider. The receipt summary shows the selected pair as `actual` only when matching, non-conflicting usage shows it was served.

`state.json` (format `v: 3`) keeps, for each scope, its incumbent, counted-outcome sequence number, and per-model records: recent outcomes with their credits and token counts, average cost, test count, and a summary of its success rate and newest counted outcome (`last_ok`). Outcomes in a scope decay by `0.98` raised to the number of counted outcomes recorded anywhere in that scope since that entry, unaffected by uncounted runs or other scopes, while keeping the 50-outcome, 60-day retention, and 20-test limits. Neither AWF nor the history writer installs a model as incumbent or resets its test budget when its newest retained counted outcome is a failure (`last_ok: false`), rechecking against current scope history including the current run's own counted outcome and after any push-conflict retry. `state.json` also tracks verified reconciliation coverage (`reconciled_through` and `unresolved_runs`) and a bounded 10-run sliding unexplained-run window (`unexplained_window`) independently of `runs.jsonl`'s 500-line retention window and `last_run`, so an older run that ages out of `runs.jsonl` is never charged twice and an incomplete or failed run-list lookup never advances coverage past a gap. Exploration pauses when 2 or more unexplained charges (unsaved runs, live runs with missing or mismatched receipts, or live runs skipping with `unknown_evidence` or `pair_mismatch`) fall among the newest 10 distinct eligible first-attempt runs above the reset boundary (ordered by workflow run number), and resumes automatically once newer eligible runs displace older charges so fewer than 2 remain, without discarding learned model history. Live `unknown_evidence` and `pair_mismatch` skips charge the 10-run window even when their selection receipt is bound or exploration is already paused (while challenger test attempts still count toward the 20-test cap, other skip reasons add no new strikes, and observe-mode runs remain uncharged), so persistent telemetry failures cannot burn a challenger's test budget or age out their own pause. All eligible first-attempt runs above the reset boundary advance and age the 10-run window uniformly, including across workflow edits and `pull_request_target` runs, without fetching historical workflow files; reconciled unsaved runs whose agent ran charge directly as `unsaved` in the window. When a run number is absent from an unfiltered page, it is kept in `unresolved_runs` unless a single unfiltered page brackets both sides of the gap and confirms that the higher listed neighbor is older than 5 minutes (treating it as deleted rather than persisting in `unresolved_runs`); a gap straddling the page 1 / page 2 boundary is kept unresolved rather than assumed deleted. Providers report a request's input count either with or without its cached tokens. When AWF's record does not say which, Anthropic counts are treated as excluding cached tokens, OpenAI counts as including them, and for Copilot (or other providers) an input count smaller than the cached count is taken to exclude it and any other to include it, so a Copilot run's token counts are close but not always exact, while its credits are what AWF priced.

Task-defining edits start a new generation: for the incumbent and any challenger whose newest retained counted outcome succeeded, earlier failures are forgiven and successes and cost estimates are kept; for any non-incumbent whose newest retained counted outcome failed, its win/loss record is cleared so it enters the new definition untried and must pass a gated test before taking over; test budgets reset, active unexplained charges remain in the 10-run window (clearing automatically after 10 newer eligible runs or immediately via `gh aw routing reset`), a late-arriving own save from an older definition stays out of model scoring while recording that its save arrived (without overriding separate receipt or attribution-loss checks), and reconciliation continues from the previous verified floor so a failed save on the first run of a new definition is not dropped.

Changing only the routing tier, goal, or `model-routing.adaptive` keeps the same generation, failure history, and test budgets. Edits to instructions, tools, permissions, safe outputs, engine, imports, or model allow/block lists (`model-routing.allowed-models`, `models.allowed`, `models.blocked`) still start a new generation. `gh aw routing reset <workflow>` starts a clean slate. Records are shared across routing levels unless the workflow chooses its level at run time, in which case each level keeps its own.

When overlapping runs save after an edit, a stale serve receipt cannot promote an untried challenger or substitute a serve success for a gated test. The ordinary pick can still recover a scope without an incumbent by recording a counted success on the new definition.

`last_run` is the highest recorded run number, not proof that every preceding result was saved. For example, in an established history, if run 12 saves while run 11 is still active, coverage can reach 12 with 11 listed in `unresolved_runs`. A missing entry in an Actions listing is not proof that 11 saved. Only the writer settles that obligation. Older histories without `reconciled_through` establish verified coverage only through bounded reconciliation (never assuming `last_run` or trimmed log lines prove earlier runs saved); if bounded reconciliation cannot cover the gap, live exploration stays paused until an operator runs `gh aw routing reset <workflow>`.

On an empty history, the first save records its own run and sets `reconciled_through` to its own run number with `unresolved_runs: []`, making zero Actions run-list calls and skipping pre-opt-in history. To prevent an out-of-order earlier run from running a live test after a higher-numbered first writer has already established coverage, `prepare_routing_history` denies live exploration whenever `run_number <= reconciled_through` unless `run_number` is explicitly listed in `unresolved_runs`. On subsequent healthy sequential runs (`run_number <= reconciled_through + 1` with empty `unresolved_runs`), `push_routing_history` likewise makes zero Actions listing calls.

When earlier runs or tracked `unresolved_runs` do need reconciliation, `push_routing_history` fetches at most 2 newest unfiltered pages (200 runs) per save invocation, including push-conflict retries, and checks jobs only for eligible non-success runs. If a push-conflict retry exhausts the 2-call listing budget, the writer saves its own observation without advancing `reconciled_through` and defers reconciliation to a later save (which gets a fresh 2-call budget). If the gap from `reconciled_through` exceeds 200 runs, the writer saves its own observation without advancing `reconciled_through`; if an entry in `unresolved_runs` ages past 200 runs, `reconciled_through` may still advance for newer runs, but the aged entry remains pending in `unresolved_runs`. In either case, live exploration stays paused until an operator runs `gh aw routing reset <workflow>`. Existing histories left with unfinished pre-first-write coverage (`reconciled_through: 0`) should also run `gh aw routing reset <workflow>` to start fresh. This reset deliberately discards learned evidence through the reset point; it does not recover missing observations.

Clearing the unexplained-run pause does not clear the separate save-coverage guard. If verified coverage is behind the last recorded run, even a complete short Actions listing does not clear the guard. The writer must catch up or an operator must reset the history.

Each save recomputes the unexplained count from the runs charged in the 10-run window. Histories saved before the window shrank from 50 runs may hold up to 50 entries; preparation, saving, and `gh aw routing status` still validate and read them, count only charges among the newest 10 runs, and the next save trims them to 10. A clean or no-agent `pull_request_target` run without its own save advances the window only when the run listing confirms it targeted the default branch. If the persisted charge window is malformed, preparation omits the summary and the writer leaves the branch unchanged, even after a push conflict. Windows that still carry the retired `unverified` key also fail closed. Older `v: 3` states without a window can still be saved; the writer initializes the missing window. The CLI rejects malformed charge windows instead of reporting a pause from invalid run numbers.

### History format and recovery

Persisted routing history requires format `v: 3`. At run time, `prepare_routing_history`, `push_routing_history`, and the routing environment judge reject non-`v: 3` state files: pre-run preparation omits the summary file (serving ordinary routing without live exploration), the environment judge treats comparison history as empty, and the post-run save fails without updating the branch. `gh aw routing status` and `gh aw routing reset` also require `v: 3` and return an error on other versions. Unsupported versions direct you to inspect the history branch or update `gh aw`. If you deliberately delete an obsolete pre-`v: 3` history branch to start over, drain all active and queued runs using the old format first so they cannot recreate it. If a `v: 3` state is malformed, inspect the branch or restore known-good state rather than resetting it.

## What the judge asks

After the agent starts on a learning run, the evals job asks one grading question and nine diagnostic questions in the same request. On Copilot workflows, the routing judge prefers `microsoft-decision-1-1` via `/v1/systemone`. It falls back once to the workflow's configured `/v1/decisions` model on HTTP 403 or 404, or on HTTP 400 or 422 with a recognized model-unavailable or unsupported-model error code. Other errors, including rate limits, server errors, and network failures, do not switch models. When the judge records a failure status, it names System One if no fallback was attempted, or the configured model if the fallback was attempted. The System One request keeps the judge instructions and untrusted run evidence in separate, labeled messages within its state string. OpenAI-configured evals continue calling `/v1/decisions` directly, and workflow-defined evals keep using the workflow's configured model. The grading question depends on the run's result:

- **Quality, for passing runs:** Did the visible output genuinely complete the task or validly report that no action was needed? The judge checks the instructions and proposed safe outputs for clear fake passes, such as refusals or TODO placeholders. It does not review patches, verify unseen tests, or read routing history. The judge does not see the selected model's name or model names found in the local AWF catalog when available.
- **Environment, for failing or incomplete runs:** Was the cause outside the model's control? The judge sees the instructions, detected error categories, any incomplete reports or output validation errors, and the last 15 non-reasoning events from the redacted `agent-session.jsonl`. It falls back to the agent log when there are no usable session events. It also reads up to 20 recent routing history entries from the same workflow definition. When AWF records a host-confirmed `cancelled` outcome for the current invocation, the routing judge skips requesting Decisions because the run is skipped as `cancelled`. On confirmed agent time-budget expiry runs (either harness `agent_time_limit_exceeded` or AWF's protected host-owned `timed_out` outcome bound to the current invocation) with no genuine outage signal, any derived empty-output `engine_outage` label is omitted from the judge's evidence and `agent_time_limit_exceeded` is included in `error_categories` so the derived outage label does not bias the verdict. Hitting a call, turn, invocation, credit, or time limit is treated symmetrically as a model limitation (`NO`) for whichever model hit it unless the logs show an external blocker (such as a hung or unreachable external service). Counted mechanical passes graded quality `NO` are shown as failures rather than successes in that history. Uncounted and excused runs keep their original outcomes. Model names are replaced with labels like `Model A`.

### Reading the observations

The evals step summary, redacted `evals.jsonl` and [unified session](/gh-aw/specs/unified-agent-session-specification/) show these observations alongside the verdict. They use the same evidence as the grading question and describe only the current run. They add question text, which can increase cost, but no extra request or run content.

| Observation | What `YES` means |
| --- | --- |
| `access` | A permission check denied an operation or a filter withheld data. |
| `prereq` | A required input, tool or service was missing or faulty, even if later repaired. |
| `policy` | The assistant cited a rule as a reason not to take a step. |
| `delivery` | A write to deliver work failed without a later success for that write. |
| `recovered` | A retry, correction or workaround succeeded on the same step. |
| `gap` | A requested step, check or result remains missing or incomplete. |
| `progress` | The run produced a concrete result, even if partial. |
| `limit` | The agent exhausted its time, turns, calls or credits. |
| `noop` | The run explicitly found no action was needed. |

`NO` means **not shown**, not proof that something did not happen. `UNKNOWN` means the evidence was unreadable or contradictory for that observation. `UNAVAILABLE` means the judge refused that question. A refusal on the grading question still gives `UNKNOWN`. An incomplete batch records neither verdict nor observations and does not trigger a retry.

Observations are not grades. They do not affect eval totals, failure notes, future judge inputs or model selection. For example, `access: YES` can accompany a successful review if an optional check was denied. A pass graded `quality: NO` still counts as a loss even with `progress: YES`. Skipped and older runs have no observations.

### Evidence and grading

A generic `infrastructure_error` report does not make an otherwise passing run incomplete. When a run does need an environment diagnosis, the judge receives a bounded list of report details without that generic reason. If the run reports that secret redaction failed, no evidence is sent to the judge.

For both questions, the judge identifies the main agent's model from AWF's protected routing logs, checking the proxy log before the audit log. A failure during execution does not discard an earlier selection. The judge hides sub-agent model names but grades only the main agent. If the logs contain sub-agent entries without a main selection, or a checked log is malformed, the judge skips the run. Otherwise, the judge consults the container's routing outcome only if neither protected log records a selection or a pre-selection failure. The quality question also requires the original task instructions.

The routing history keeps the quality answer for a pass, the environment answer and error categories for a failure, and neither answer for a skipped run. Check the routing history step summary or `gh aw routing status` to see the answers. When the judge grades a passing run `NO`, that run counts as a failure in the model's success rate and sets its newest outcome (`last_ok`) to `false`, blocking incumbent promotion. When the judge grades a failing run `environment: YES`, the run is recorded as `not counted (environment_failure)` so it does not lower the model's success rate, change `last_ok`, or advance per-scope decay, unless threat detection confirmed a threat on that run (confirmed threat findings are never excused by the environment judge and count as model losses on eligible bound runs), while `NO`, `UNKNOWN`, or missing answers still count as failures. A `YES` or `UNKNOWN` quality answer or no quality answer does not change how a passing run counts. The evidence sent to the judge is not added to the evals artifact or routing history. The built-in judge skips runs if the workflow's own evals could not be evaluated or the current model identity is unavailable for anonymization.

A live failure already graded `environment: YES` does not charge the unexplained-run window when the selected model is missing from history, unless threat detection confirmed a threat (in which case missing model attribution degrades to `unknown_evidence` and charges the window without attributing a loss to any model). An attributed confirmed threat finding emits a routing `failure` and counts as a model loss on eligible bound runs without charging the unexplained-run window, while an inconclusive threat-detection verdict lets an otherwise passing agent run proceed normally through safe-outputs validation and quality judging without charging the window.

The judge records its usage with `purpose: "routing_judge"`, keeping it separate from workflow-defined `evals` usage even when both use the same Decisions model. While Decisions usage is [unpriced](https://github.com/github/gh-aw/issues/82243), the daily credit guard's artifact backend can estimate the whole run at its configured per-run credit limit. The judge does not add a dependency to the repo-memory ledger, which continues to stage evals usage only for workflows with their own evals questions.

## The branch

Each workflow's history lives on its own branch, `memory/adaptive-routing/<workflow>`, named after the lock file without `.lock.yml`, so renaming the workflow file starts a new history. The first save creates the branch from its own root commit, and every commit is made through the GitHub API, which signs it. gh-aw never force-pushes or deletes the branch.

The agent never sees or writes the history. The branch is not checked out for the agent and is not in its prompt, and no repo-memory entry may use a branch under `memory/adaptive-routing/`, whether it names one directly or through an expression that resolves to one at run time, so the agent's own memory can never reach it.

## The added job and permission

Opting in adds the `push_routing_history` job and enables the built-in judge in the `evals` job. The history writer runs after `conclusion` whenever the agent job ran, with `contents: write` to save the history and `actions: read` to list the workflow's runs. It has no concurrency group. When several runs finish together, each save is committed only on the branch head it read; if another run saved first, the save reads the newer files and applies its run again, so every run lands once. If the save still cannot land, the job fails and the run shows the failure. Dry-run compilations (`--dry-run`) omit the judge and history writer, so dry-run executions are neither recorded nor charged as `unsaved`.

Opting in also adds a trusted `prepare_routing_history` step in the `agent` job that needs `contents: read` and `actions: read`. The compiler never widens explicit denials such as `permissions: {}`, `contents: none`, or `actions: none`. The agent's prompt is unchanged.

The agent job uploads the small `agent-output-fallback` artifact even when the workflow declares no explicit `safe-outputs:` (or relies on auto-injected issue creation), gated on the same secret redaction and recovery-envelope validation steps. Alongside safe outputs, usage totals, and classified execution error categories (`agent-errors.jsonl`), that fallback artifact preserves `token-usage.jsonl`, `model-routing.jsonl`, and `adaptive-selection.jsonl` (when present) across AWF's firewall log layouts, AWF's protected host-owned runtime outcome (`agent-runtime/host-outcome.json` from `sandbox/firewall/logs/` and `sandbox/firewall/audit/` only), an allowlisted upstream-error status file (`agent/upstream-errors-fallback.jsonl`, containing only the event discriminator, `request_id`, and HTTP `status` without headers or response bodies), and a content-free main-agent refusal indicator (`agent/routing-refusal.json`). If the large `agent` artifact upload times out, `conclusion` recovers the same `routing.observation` verdict and selection receipt from `agent-output-fallback` alone, without altering the full `agent` artifact when both are present.

## Branch rulesets

Commits to the history are signed, so they satisfy rulesets on `memory/**` that require signed commits. The job saves with the workflow's `GITHUB_TOKEN`, so a ruleset that restricts who can update `memory/**` must allow GitHub Actions to update `memory/adaptive-routing/**`; otherwise the save fails and the run reports it.

## Retention

The history keeps the model and effort, the verdict, the credits and the token counts of each run, and never prompts or agent output. In `state.json`, each model and effort keeps its newest 50 outcomes within 60 days; `runs.jsonl` keeps the last 500 runs. Every earlier version of both files remains in the branch's Git history. To remove the history entirely, delete the branch by hand; the next run starts a new one.

## Status and reset

`gh aw routing status` lists the routing histories in the repository. Give it a workflow to see that workflow's evidence: for each scope, the incumbent, next intended action, and every model and effort with its runs, expected and hopeful success rates as of the last save, newest counted outcome (`Last OK`), average credits, bills, and tests. It also shows the unexplained-run count within the 10-run sliding window (noting automatic recovery when exploration is paused), `no_turn` skip counts with capacities used, and the reasons recent runs did not count. Add `--json` for machine-readable output, and optionally `--since <RFC3339>` to filter the reported window.

```bash
gh aw routing status issue-triage
gh aw routing status issue-triage --json --since 2026-12-01T00:00:00Z
```

The routing history step summary and `runs.jsonl` show the nine observations alongside the run's quality or environment answer when available. For example, an outage can leave both `progress: YES` and `gap: YES` on a run excused by `environment: YES`. Neither observation changes the verdict.

Text status counts each recorded answer in the last 20 runs. For example, `progress YES 2, NO 1` means three runs reported progress answers. The other 17 have no answer, not `NO`. An explicit `UNKNOWN` or `UNAVAILABLE` counts separately. JSON includes the optional `observations` map on both `recent.lines` and `window.records`. `--since` filters the window, not the recent counts.

In `--json` output, `gh aw routing status <workflow> --json` exports top-level `mode` (`live`, `observe`, or empty), `unexplained_paused`, `save_coverage_pending`, `latest_selection_reason`, and a `window` object covering the current generation above `reset_after_run` (or runs recorded at or after `--since` when specified). Because history timestamps reflect save time on the history branch, `--since` is a coarse filter; callers that need strict executing-revision isolation after a tier-only edit still verify each run's revision separately.

If a run in the current generation above `reset_after_run` has an invalid or missing save timestamp, `--since` reports an error rather than returning incomplete totals. Omit `--since` to inspect the unfiltered history.

Inside `window`, every matching run is returned in `records` (without the 20-line truncation applied to `recent.lines`), including `attempt`, `reason`, and `effective_verdict`, alongside window-level and per-pair (`pairs`) totals (`runs`, `counted`, `wins`, `losses`, `effective_success_rate`, `excused_environment`, and `other_uncounted`). Counted passes not overridden by `quality: "NO"` classify as `win`; counted failures and counted passes graded `quality: "NO"` classify as `loss`; runs recorded by the history reducer with `note: "environment_failure"` classify as `excused_environment`; and all other uncounted runs (including receipt or attribution skips even when a raw `environment: "YES"` grade is present) classify as `other_uncounted`.

With v3 routing history, `gh aw routing status <workflow> --json` no longer returns `last_role` or `last_reason` for a scope, or `streak` or `suspended` for a model and effort. Remove dependencies on those keys from scripts. Use `last_ok` to check the most recent counted outcome; it is `null` when there is no counted outcome. There is no replacement for suspension or streak tracking.

`gh aw routing reset <workflow>` starts a history afresh. It reads the workflow's latest run number and, in one commit that lands only if no run saved in the meantime, stops every run up to it from counting, empties the recorded evidence, and clears reconciliation obligations at or below the reset point while preserving any obligations above it. It keeps `runs.jsonl`, never deletes the branch, and needs write access to the repository.

## Failure issue notes

When the agent job fails with adaptive routing enabled and the routing judge answers `YES` or `NO` to its environment-failure question, the failure issue adds one fixed sentence in a note block:

- `YES`: "The routing judge thinks this failure was outside the model's control, so the workflow itself probably needs a fix." The run is not counted against the model, and the failure likely comes from the workflow, repository, permissions, or an external outage rather than model quality.
- `NO`: "The routing judge thinks this failure came from the model, not the workflow." The run counts against the model as a normal failure.

An `UNKNOWN` answer, no answer, or a failure after a succeeding agent job adds nothing to the failure issue, and the judge's own words are never copied into the issue.

## Verify an adaptive routing rollout

For an unreleased build, record the full gh-aw commit SHA. Build the compiler from that commit, pass the same SHA to `compile --gh-aw-ref`, and check that the workflow lock uses `github/gh-aw/actions/setup@<SHA>` before running it. The flag pins the runtime actions; it does not change the compiler you invoked.

Record the first opted-in Actions run ID, not the first successful save. For an [eligible workflow](#which-workflows-take-part), an observation is due when the first attempt runs on an eligible trigger (a default-branch run, `pull_request_target`, or a trusted same-repository `pull_request` targeting the default branch with an unchanged lockfile), runs the agent, and is not a dry run. Check that its `push_routing_history` job succeeded and its `run` ID appears once in `runs.jsonl`. If the opening run owed no save (for example, a fork or lockfile-editing `pull_request` run), record why and check the first eligible attempt without moving the pilot boundary.

Record the history branch head when the last pilot writer finishes. Compare the eligible first attempts from Actions with the rows at that revision by run ID, checking for missing or duplicate rows. Use the writer result from attempt 1 even if the run was later re-run. If the snapshot does not cover the entire pilot, use [earlier branch revisions](#retention) to recover rows that rolled off, counting each appended row only once.

A row with `note: "unsaved"` accounts for a failed save; it does not recover the observation. If two eligible writers failed before the first successful save and history shows neither ID, report both missing IDs. Zero `unsaved` rows in history does not prove that every observation was saved.

## Limits

- Historical observe-mode rows remain readable. They recorded evidence without changing model selection.
- A history belongs to one workflow file in one repository; renaming the file starts a new history. Reusable workflows (`on: workflow_call`) cannot take part, because each caller numbers its own runs.
- A run that ends before the agent job starts, or whose usage artifact was never published, is not recorded by its own save.
- A failed or cancelled run whose agent ran and whose `push_routing_history` job did not succeed (whether it failed, was cancelled, timed out, or was skipped on non-`pull_request` triggers) is charged as `unsaved` by a later save once history is established. Save coverage and bounded two-page reconciliation exclude fork and bot `pull_request` runs (and `pull_request` runs whose run-list metadata confirms a non-default base branch), and reconciliation treats a skipped `push_routing_history` job on a `pull_request` run as settled alongside a succeeded one. If a same-repository `pull_request` both edits the workflow lockfile and fails an unrelated job, live exploration may pause briefly until the next normal save settles that run. Both `prepare_routing_history` and `push_routing_history` read at most 2 newest unfiltered pages (200 runs) per invocation, covering default-branch, `pull_request_target`, `pull_request`, and ineligible runs together. When counting `in_flight` runs, `prepare_routing_history` derives active runs from those same 1 to 2 unfiltered pages (without separate per-status queries) and ignores expired non-completed runs: pre-start runs (`requested`, `pending`, `queued`) older than 30 minutes in overlapping mode (where `stale_run` rejects them if they later start) and any non-completed run (including `waiting` or `in_progress`) older than `max(24 hours, 30 min + max_run_time)` in either mode.
- If a workflow falls more than 200 runs behind `reconciled_through`, the writer saves its own observation without advancing `reconciled_through`. If an entry in `unresolved_runs` ages past 200 runs, `reconciled_through` may still advance for newer runs while that aged entry stays pending in `unresolved_runs`. In both cases, live exploration stays paused until an operator runs `gh aw routing reset <workflow>`.
