# ADR-90361: Work queue `blocked_by` tasks, blocker-first dispatch, and native Issue blocked-by

- **Status:** Accepted
- **Deciders:** elefthei (PR author)
- **Date:** 2026-12-19
- **PR:** [#90361](https://github.com/github/gh-aw/pull/90361)

### Context

Work queue ordering dependencies were expressible only as explicit `depends_on` edges. Producers that wanted "run X after Y" had to build raw edge objects, and a staged submission could not name its predecessors directly.

Dispatch ordering was priority-then-FIFO over *ready* Work only. A Work waiting on an unfinished predecessor was skipped, so the predecessor was ordered only by its own priority. A high-priority dependent therefore could not pull its low-priority blocker forward, and the blocker could wait behind unrelated higher-priority Work.

The ledger protocol and its TLA+ model are the source of truth for scheduling. Any new persisted field or edge kind would change that protocol. GitHub's native "blocked by" relationship is optional: the REST dependency API may be unavailable to the token (403, 404, or 410).

### Decision

1. **`blocked_by` is submit sugar, not stored state.** A staged node may list up to 64 Work IDs. The publisher appends one `{"kind":"work","work_id":…}` edge per entry to `depends_on` and never stores `blocked_by`. The CLI exposes the same field as `gh aw work-queue submit-work --blocked-by`. The ledger records are unchanged; the operator request is the `NewWorkRequest` model of `specs/work-queue/protocol.tsp`, from which the Go and JavaScript declarations are generated.
2. **Placement is inherited from the first blocker.** A node that omits `graph_id` and whose first blocker is already in the ledger joins that blocker's graph. An omitted `pool` takes the blocker's pool, and an omitted `node_key` takes the canonical payload digest. A node with an explicit `graph_id` inherits nothing, through the CLI and staged submissions alike. The CLI rejects an unknown first blocker with `dependency_invalid` and publishes nothing. A staged node whose first blocker is unknown keeps its ordinary defaults, so admission rejects its edge to another graph with `dependency_invalid`.
3. **Blocker-first dispatch by turn.** Each `available` Work has a key (`priority`, then FIFO `position`). Its *turn* is the smallest key among itself and every `available` Work that reaches it through a chain of `available` Work edges. A blocked Work hands its turn to its available predecessors. Eligible Work is ordered by turn, then by its own key. The dispatcher therefore claims a blocker in place of its waiting dependent. `WorkQueueV6.tla` defines the order (`Turn`, `DispatchOrder`) and TLC checks it; Go and JavaScript implement it identically and the shared selection fixtures pin both.
4. **Native blocked-by is best-effort and additive.** Where an Issue returns `issue_dependencies_summary`, the projector marks each open task Issue it created as blocked by the task Issues, in the queue's repository, of its Work's unfinished Work predecessors. Predecessor Issues are matched by repository ID, and a link is written only under the ID GitHub returns for the tracker's Issue number when it equals the ledger's `resource_id`, so a staged tracker cannot point a link at another Issue. It writes only while the Issue's open `blocked_by` count is below the number of such predecessors. Hand-filed tracking Issues are never marked, though they can be blockers. It never removes a link, is not recorded in the ledger, and stops for the run on 403, 404, or 410. Task Issue bodies list each Work predecessor as `pending`, `done`, or `cancelled or removed`.

### Alternatives Considered

#### A. Persist `blocked_by` as a new Work field or edge kind

Storing the list on Work, or adding an edge kind, would make the blocker set explicit in the ledger. Rejected: that changes the ledger records and the replay code. Compiling `blocked_by` to the existing Work edges reaches the same dispatch behaviour without a ledger change.

#### B. Keep priority-only ordering and rely on producers to set priorities

Producers could give a blocker a better priority so it runs earlier. Rejected: Work is immutable, so a blocker's priority cannot be raised once a more urgent dependent arrives. It would have to be guessed when the blocker is submitted, and every link of a chain would need the same guess.

#### C. Use GitHub's native blocked-by relationship as the source of truth

Dispatch could read the Issue relationship instead of the ledger. Rejected: the API is optional and may be unavailable to the token, and relationships can be edited outside the queue. Scheduling must depend only on ledger state.

### Consequences

#### Positive

- Producers express a wait with one field and no raw edge objects.
- A chain of blocked Work reaches its blocker sooner, because the blocker takes the dependent's place in the order.
- Observation refreshes read external gates in the same turn order, so a blocker's gate is read before its dependent's place in line is spent on other Work.
- The ledger format and replay are unchanged, so existing ledgers replay as before; only the dispatch order of the TLA+ model and the implementations changes.
- Task Issues show each predecessor and its state, and GitHub's native "blocked by" is set where the API is available.

#### Negative

- A high-priority dependent now moves its low-priority blocker ahead of unrelated Work of intermediate priority. This is intended, but it changes the effective priority of blockers.
- Omitting `graph_id` silently joins the first blocker's graph and pool. Producers who expect an independent graph must set `graph_id` explicitly.
- Every computation of the dispatch order now also assigns turns. Each available Work and each of its edges is visited once, so the cost is linear in the pool's available Work, which the pending limit bounds.
- Native dependency links are added but never removed and are not recorded in the ledger. They can drift from the queue, and a link added on GitHub never changes a Work's dependencies.
