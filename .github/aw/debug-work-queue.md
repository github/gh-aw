---
description: Diagnose Git-backed work queue health, backlog, and stuck or failing Work from the ledger and existing runs, read-only.
disable-model-invocation: true
---

# Work Queue Debug Playbook

Use for "is the work queue healthy?", backlog, stuck pools, failing Claims and
`[WorkQueue Health]` alerts. Run the steps in order; do not explore first.
Read-only: never `clear`, `release`, `cancel-work`, `compact`, reset the branch,
dispatch, or close/comment on tracker Issues (closing cancels Work, comments
steer it) unless the user asks. Protocol: [work-queue.md](work-queue.md);
error codes: [debug playbook](debug-playbook.md#work-queue-codes).

Report two verdicts. **Mechanics**: ledger readable, writers running, nothing
stuck in flight. **Outcomes**: Claims completing. Mechanics can be healthy while
every worker fails.

## 1. Snapshot the ledger

```bash
REPO="${REPO:-$(gh repo view --json nameWithOwner -q .nameWithOwner)}"
D="${TMPDIR:-/tmp}/wq-debug"; mkdir -p "$D"
gh aw work-queue --repo "$REPO" stats --json > "$D/stats.json"
gh aw work-queue --repo "$REPO" replay --json > "$D/replay.json"
gh api "repos/$REPO/commits?sha=work-queue&per_page=5" \
  --jq '.[]|[.commit.committer.date,(.commit.message|split("\n")[0])]|@tsv' \
  || echo "no work-queue branch"
```

No `work-queue` branch means an empty queue: `stats` reports zero Work and the
first submission creates the branch. Report it and check producers (step 4).
Use the installed `gh aw`. On `unsupported_protocol`, read the ledger version
(`gh api "repos/$REPO/contents/work-queue.jsonl?ref=work-queue" -H "Accept:
application/vnd.github.raw" | head -1 | jq .version`): `6` means the CLI is
stale (in a gh-aw checkout, `go build -o "$D/gh-aw" ./cmd/gh-aw`); below `6`
is an [older ledger](../../docs/src/content/docs/reference/work-queue.md#older-ledgers):
report it, never reset unasked. `gh aw health` adds a work-queue section when an
active workflow uses `work-queue`; the ledger here is the same evidence.
Pool limits live in `.github/workflows/aw.json` `work_queue`.

`replay.projection.{works,claims,dispatches}` are maps keyed by ID (`works`,
not `work`). Work: `pool`, `state`, `attempts`, `admitted_at` (ms), `deadline`
(minutes), `worker_profile`. Claim: `state`, `cancellation_reason`,
`dispatch_id`. Dispatch: `pool`, `worker_profile`, `state`, `launch.run_id`.
Records carry no times; run IDs increase, so order by `launch.run_id`.

## 2. Backlog per pool, outcomes per worker

```bash
jq -r --argjson now "$(date +%s)" '.projection as $p | ($now*1000) as $ms
 | ([$p.works[]|select(.state=="available")]|group_by(.pool)[]
   |["backlog",.[0].pool,length,"oldest_h=\(($ms-(map(.admitted_at)|min))/3600000|floor)",
     "attempts=\(group_by(.attempts)|map("\(.[0].attempts):\(length)")|join(","))",
     "overdue=\(map(select(.deadline and ($ms-.admitted_at)/60000>.deadline))|length)"]|@tsv),
   ([$p.claims[] as $c|$p.dispatches[$c.dispatch_id] as $d
     |{pool:($d.pool//"?"),wp:($d.worker_profile//"?"),r:($c.cancellation_reason//$c.state),run:($d.launch.run_id//"")}]
   |group_by(.wp)[]|["worker",.[0].pool,.[0].wp,(group_by(.r)|map("\(.[0].r)=\(length)")|join(",")),
     "last_failed_run=\(map(select(.r!="completed" and .r!="open").run|tonumber? // empty)|max // "")"]|@tsv),
   ($p.dispatches[]|select(.state!="closed")|["inflight",.pool,.state,.launch.run_id]|@tsv)' "$D/replay.json"
```

Counts cover the retained ledger only: checkpoints drop finished history.

## 3. Interpret

| Signal | Meaning | Next |
| --- | --- | --- |
| Pool has eligible Work, last tick logged `0 dispatches` | Dispatcher not taking Work | Step 4 dispatcher log |
| Old backlog, every tick dispatches | Throughput: `concurrency` × `frequency` below intake plus retries | Fix failing workers first |
| Pool has eligible Work, no ledger write within its `frequency` | Writers stopped (idle pools write nothing) | Step 4 |
| `inflight` row whose run completed | Maintenance not releasing | Step 4 maintenance job |
| `overdue` > 0 | Next dispatcher `gc` cancels it `deadline_exceeded` | Report |
| `attempts` at `max_attempts` − 1 | One more failure cancels it `attempts_exhausted` | Report |
| `worker_failed` dominant, 0 `completed` | Worker problem, not queue | Step 5 |
| `worker_terminated` | Run ended with an open Claim: crash, cancel or timeout | Step 5; first check the run log for a `cas_exhausted` publication error (many workers writing at once) → lower pool `concurrency` |
| `launch_failed` | Dispatch request rejected (allowlist, disabled workflow) | Step 4 dispatcher log |
| `run_terminal`, `run_missing` | Maintenance released a finished or missing run | Normal |
| Backlog near `pending_limit` | Producers soon fail `work_queue_pending_limit` | Report |

Never propose raising limits or deadlines to hide failing Work.

## 4. Check the writers

Queue writers are generated `wq-<pool>.yml` dispatchers,
`agentics-maintenance.yml` and `agentic-workqueue.yml` (tracker Issue events;
`skipped` is normal). Agentic `*-dispatcher` and `*-producer` workflows are producers: they only
submit Work, so their failures cut intake, not scheduling.

```bash
gh workflow list --repo "$REPO" --all --limit 1000 --json path,state \
  --jq '.[]|select(.path|test("/wq-[^/]*[.]yml$"))|[.state,.path]|@tsv'
WF=wq-POOL.yml   # or agentics-maintenance.yml
gh run list --repo "$REPO" --workflow "$WF" --limit 5 \
  --json createdAt,conclusion,databaseId --jq '.[]|[.createdAt,.conclusion,.databaseId]|@tsv'
RUN=$(gh run list --repo "$REPO" --workflow "$WF" --limit 1 --json databaseId --jq '.[0].databaseId')
J=$(gh api "repos/$REPO/actions/runs/$RUN/jobs?per_page=100" \
  --jq '.jobs[]|select(.name|test("Dispatch work queue|Reconcile and checkpoint work queue"))|.id')
gh api "repos/$REPO/actions/jobs/$J/logs" | grep -E 'Work queue|##\[(error|warning)\]'
```

Read job logs with `gh api …/jobs/ID/logs`; `gh run view --log` can return
empty. A dispatcher tick ends with `pool P …; collected N expired, M
unreachable; K dispatches`. For maintenance judge only the job `Reconcile and
checkpoint work queue`: run-level `cancelled`/`failure` usually comes from
`Compile workflows` or `Plan/Apply ledger compaction` (repo-memory
`ledgers/*` branches, not the work queue).

## 5. Explain failing Claims

Actions `success` does not mean the Claim completed. Audit `last_failed_run`
per failing profile, zero-completion profiles first, in parallel:

```bash
RUNS="RUN_ID RUN_ID"   # last_failed_run values from step 2
printf '%s\n' $RUNS | xargs -P 4 -n 1 sh -c 'gh aw audit "$2" --repo "$0" --no-baseline \
  --output "$1/audit" --json > "$1/audit-$2.json" 2> "$1/audit-$2.err"' "$REPO" "$D"
for RUN in $RUNS; do
  A="$D/audit/run-$RUN"; echo "== $RUN"; cat "$A/work-queue.finish.jsonl"
  jq -c '.items[]|{type,message}' "$A/agent_output.json"
  grep -m5 -E '^\[ERROR\]|Fatal error' "$A/agent-stdio.log" | cut -c1-300
done
```

<!-- instruction-prefix-end -->

`work-queue.finish.jsonl` holds the outcome; the agent's `noop`/`missing_tool`
message usually names the cause (denied tool, missing permission, filtered
data). No finish record means the agent never finished (missing outcome counts
as failed): read `agent-stdio.log`, `agent-errors.jsonl` and the audit
`key_findings`, then the [debug playbook](debug-playbook.md). Many profiles
failing in the same time window share a cause (engine, model routing such as
`provider_unavailable`, outage): audit one, report the window, and expect
recovery on retry. Worker runs that fail before `agent` (activation, memory or
setup steps): read that job's log.

## 6. Alerts and reports

- `gh issue list --repo "$REPO" --state open --search '"[WorkQueue Health]" in:title'`:
  smoke admission/completion alerts from `smoke-work-queue-dispatcher`. An alert
  is stale when a later smoke run succeeded (`gh run list --repo "$REPO" --workflow
  smoke-work-queue-dispatcher.lock.yml`). Audit the failed `agent` job;
  `verify_smoke_*` failures are consequences.
- Daily `[work-queues]` report Issues from `daily-work-queues-report`.

## Report

- **Mechanics**: ledger version, last write, dispatcher and maintenance runs,
  in-flight Dispatches.
- **Outcomes**: completed vs `worker_failed` per worker profile; backlog,
  oldest age, attempts and overdue per pool; pools near `pending_limit`.
- **Causes**: per failing worker, run URL and the stated or logged reason.
- **Next actions**: fix workers or configuration. Mark inferences.
