---
name: migrate-to-work-queue
description: Migrate an existing agentic workflow onto the native work queue as an in-place scheduled worker or a producer plus worker split. Infers queue options from the frontmatter and asks the user for the rest.
---

# Migrate a workflow to the work queue

Use when asked to move an existing `.github/workflows/<id>.md` onto `tools.work-queue`.
Load `.github/aw/work-queue.md` first: roles, `aw.json` keys, Claim rules.

## Rules

- Stop without editing when the workflow declares `source:` (upstream-managed) or `tools.work-queue`.
- Infer only what step 3 lists under "Infer". Ask the user for everything under "Ask" in one batch, each with a recommended value. Values in the request are answers. If you cannot ask, stop before editing and report the questions.
- Never migrate with a silent behaviour change. For each gap in step 2, ask the user how to extend the work queue to support it: propose one extension and where it is enforced (compiler, `wq-<pool>.yml` JS dispatcher, or worker activation), plus any setting that closes the gap without an extension. Apply the user's choice; never choose for them.
- Never hand-edit `.lock.yml` or `wq-<pool>.yml` files; `make recompile` generates them.

## 1. Choose the shape

| Shape | Use when |
|---|---|
| In-place scheduled worker | One run is one unit of work, and the only triggers are `schedule` and `workflow_dispatch`. |
| Producer + worker split | One run selects several backlog items and acts on each, or the user asks for one Work per item. |

Any other trigger is a gap: a worker fails closed without an assignment.

## 2. Find blockers and gaps

Compile errors on a worker. Remove the cause, or report a gap when removal changes behaviour:

- `run-name`, `status-comment`, `require-assignment: false`, or no `workflow_dispatch`.
- `if:` that mentions `github.event_name` or `github.event.schedule`; an authored `jobs.work_queue_schedule`.
- `tools.repo-memory`, a memory ledger or drive; `model-routing.learning`.
- `safe-outputs` `jobs`, `scripts`, `call-workflow` or `dispatch-repository`; `upload-code-coverage` or `create-code-scanning-alert` without a literal `target-ref`.

Gaps the compiler accepts. Always ask:

- The compiled worker lock contains `id: check_membership` (for example from `skip-if-match`): queue launches by `github-actions[bot]` are denied.
- `max-daily-ai-credits`: not enforced on queued runs.
- `workflow_dispatch.inputs`: queued runs cannot set them.
- Custom `jobs:` that gate the agent: a scheduled worker enqueues without evaluating them.
- `concurrency.cancel-in-progress: true`: can cancel a queued run.
- `safe-outputs.staged: true`: a staged Claim cannot perform effects.
- Throughput: one pool tick launches at most `concurrency` workers. A producer run that admits more Work than that, or a pool `frequency` slower than the workflow ran, handles less than before.
- Per-run totals (a safe-output `max` across items, a summary report) no longer span items after a split.
- Split worker writes outside its item (new pull request, issue-intent labels): item `targets` refuse them.

Update any test that pins the workflow ID's frontmatter or prompt in the same change.

## 3. Infer, then ask

Infer from the frontmatter:

- Schedule of the worker or producer: `on.schedule`, unchanged.
- `frequency` of a new pool: the `on.schedule` value.
- Engine, model, permissions, network, imports, `timeout-minutes`, `strict`, `features`: copied.
- Split batch (the most Work the producer leaves pending): the lowest `max` among the item-level write safe outputs, at most `work_queue.pending_limit`. The worker's item-level safe outputs get `max: 1` and `target: "*"`.
- Split names: rename the original file to `<id>-producer.md`; the worker is `<id>-worker.md`; the dedicated pool is `<id>`. Update every reference to the old workflow ID.

Ask:

- In-place pool: an existing `work_queue.pools` entry in `.github/workflows/aw.json`, or a new pool name.
- Each new pool: `concurrency`, `retry.max_attempts`, `mode` (`issue` or `project`) and `deadline`. For a split, recommend `concurrency` equal to the batch so one tick launches it.
- Worker `allow-submit`. Recommend `false`: a migrated workflow submits no child Work.
- `backoff-size` and `backoff-step`. Recommend none.
- Any "Infer" item the frontmatter does not determine, such as a batch without a `max`.

## 4. Apply: in-place scheduled worker

1. Add `workflow_dispatch:` under `on:` when missing.
2. Add under `tools:`, with the answered `allow-submit` and backoff keys:

   ```yaml
   work-queue:
     worker: true
     require-assignment: true
     schedule-pool: <pool>   # omit for the default pool
   ```

3. Add a new pool to `work_queue.pools` in `aw.json`. Write only keys that differ from the repository defaults.
4. Leave the prompt unchanged: the runtime adds the Claim and finish instructions.

## 5. Apply: producer + worker split

Model every file on the stale PR cleanup port: `actions/setup/js/stale_pr_cleanup_portfolio.cjs`, `.github/workflows/stale-pr-cleanup-producer.md` and `.github/workflows/stale-pr-cleanup-worker.md`.

1. Planner `actions/setup/js/<id_snake>_portfolio.cjs` with a Vitest file:
   - a search function holding the workflow's deterministic selection rules;
   - a plan builder returning `{version: 1, …, nodes}`: one node per item, its `node_key` a digest of the item's earlier terminal Work IDs, its `payload` carrying `title`, `plan`, the item, `resource_scope` and an `effect_contract` with `targets` pinning writes to the item. It skips items held by live Work, stops at the batch, re-stages live stored definitions when nothing is new, and throws when it has no node;
   - a selection function that re-checks the item for the worker.
2. Producer `<id>-producer.md`: keep the original triggers. Add a pre-activation search step and an `if:` on its output. Import `shared/work-queue-staged-plan.md`. Set `tools.work-queue: true`. Allowlist the worker in `safe-outputs.dispatch-workflow` (`target-ref` the default branch, `max: 1`). Add a `steps:` entry that builds the plan and calls `stagePlan` from `actions/setup/js/work_queue_scripts.cjs`. Remove item-level tools and safe outputs. The prompt only explains the staged plan.
3. Worker `<id>-worker.md`: `on: workflow_dispatch`; `concurrency.job-discriminator: ${{ github.run_id }}`; worker `tools.work-queue`; a `pre-agent-steps` entry that writes the selection file; the item-level safe outputs; a prompt with the original per-item rules for exactly one item. It finishes the Claim `completed` when the action was requested or none is needed, `failed` when the item could not be evaluated.
4. Add the pool to `aw.json`.

## 6. Verify and report

1. `make build && make recompile` succeeds.
2. Every worker lock has the `work_queue_assignment` input and no `id: check_membership`. An in-place worker lock has the `work_queue_schedule` job. `.github/workflows/wq-<pool>.yml` exists for each new pool.
3. Compare the compiled producer cron with the `wq-<pool>.yml` cron: renaming re-scatters a fuzzy schedule, and a tick just before the producer delays its Work by a full `frequency`. Report that as a throughput gap.
4. For a split, `cd actions/setup/js && npx vitest run <id_snake>_portfolio.test.cjs` passes.
5. Report the shape, inferred values, answers, and each gap with the user's decision. A manual worker run now needs `gh aw work-queue submit-work --file work.json --worker-profile <worker> --pool <pool>`.
