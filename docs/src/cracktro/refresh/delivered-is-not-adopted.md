---
name: cracktro-refresh-delivered-is-not-adopted
description: Recompute the measured fleet-wide delivery and adoption data on the cracktro "Delivered is not adopted" slide and update deck/delivered-is-not-adopted.js.
---

# Refresh "Delivered is not adopted"

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck/delivered-is-not-adopted.js` whole; `grep -n`, then `view_range`.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/metrics-collector.md` | `$REPO` | writes the ledger every node and ribbon is drawn from | pre-agent step `actions/setup/js/collect_lifecycle.cjs`: `metrics/lifecycle.json` (fleet totals) and `lifecycle.jsonl` (one record per retained delivery) |

Every other gh-aw workflow that delivers safe outputs is counted, not mined individually.

## 1. Slide

- Marker: `// Delivered is not adopted:` (`grep -n "// Delivered is not adopted" docs/public/cracktro/deck/delivered-is-not-adopted.js`). CSS prefix `dna-`. Group `engineering`, main line, pinned `id: "delivered-is-not-adopted"`, between `#the-grader-catalog` and `#turn-intent-into-value`.
- Data lives in that block only:
  1. `DELIVERED` and `PR` (`[merged by a person, pull requests delivered]`).
  2. `ROWS`: `[key, count, kind, step, label, note]` for human, bot (automation + legacy lifecycle), delivery (fallback), na, pending, unknown, rejected. Callout totals and percentages derive from `ROWS`.
  3. `.dna-foot`: window, snapshot and unavailable runs.
  4. `notes:` string: window, snapshot, every bucket and the coverage caveat.
- Elsewhere: the `content-rules.md` Exception bullet "the Delivered is not adopted slide (`dna-` classes)". Captions in `slides.md` avoid exact counts and dates on purpose; touch them only if a ratio changes ("about three in a hundred", "more than five thousand").

## 2. Window & snapshot

- Window: the ledger's retained deliveries, earliest to latest `delivery.at`. Snapshot: `fleet.generated_at` (or the collector run date).
- Baseline: 5,250 deliveries, 17 Nov 2026 02:58 to 3 Dec 2026 02:41 UTC; snapshot 7 Dec 2026 02:33 UTC.
- Roll forward: rerun the helper; replace the whole window, never mix two snapshots.

## 3. Sources

- `metrics/lifecycle.json` on branch `memory/meta-orchestrators`: `totals`, `coverage`, `unavailable_runs`, `deferred`, `errors`.
- `lifecycle.jsonl` on branch `memory/output-lifecycle`: per-item `lifecycle.delivery` and `lifecycle.adoption` (`state`, `acceptance_kind`, `human_verified`, `coverage`). The helper buckets each record like the collector's `countRecord` (`actions/setup/js/collect_lifecycle.cjs`): coverage first (not `available` is unknown, even if `state` says accepted), then verified acceptance.
- Semantics: `docs/src/content/docs/reference/delivery-adoption.md` (the Show evidence excerpt, lines 92-97: policy v1 counts only `explicit_human`; v2 also counts accepted automation and exact-time merge records; delivery fallbacks never count).

## 4. Queries

```bash
node docs/src/cracktro/refresh/delivered-is-not-adopted.mjs > "$TMPDIR/dna.json"; echo "exit=$?"
```

Read-only (`gh api` raw contents; needs `gh auth login`). Output: `snapshot`, `coverage`, `unavailable_runs`, `deferred`, `errors`, `window`, `totals`, `slide` (the `ROWS` buckets), `pull_requests`, `issues`. It warns on stderr when the per-item recount differs from the fleet totals.

Baseline (7 Dec 2026 snapshot):

| Bucket | Count | Slide row |
|---|---|---|
| delivered | 5,250 | `DELIVERED` |
| accepted_human | 164 (3.1%) | human |
| accepted_automation + lifecycle (legacy) | 3 + 8 | bot |
| accepted_delivery_fallback | 2,972 | delivery |
| not_applicable | 842 | na |
| pending | 65 | pending |
| unknown | 717 | unknown |
| rejected | 479 | rejected |
| pull requests merged by a person | 103 of 142 | `PR` |

Coverage `partial`, 841 unavailable runs, 3,749 deferred.

## 5. Update steps

1. Copy `slide` counts into `ROWS` and `DELIVERED`, `pull_requests` into `PR`.
2. Update the footer (window, snapshot, unavailable runs) and the window, snapshot and counts in `notes:`.
3. Update the `content-rules.md` Exception bullet and this plan's baseline.
4. If a ratio quoted in the Captions changes, edit them and rebuild the voice (`voice.md`).
5. If a new bucket appears in `totals`, map it to a row (or add one, keeping blue only for the human row) before shipping.

## 6. Validation

- Helper prints no warning; buckets sum to `delivered`.
- `node --check docs/public/cracktro/deck/delivered-is-not-adopted.js`.
- Preview `#delivered-is-not-adopted` per SKILL.md Preview loop; check the labels do not overlap at every step and capture the last step (`.stage`).
- `node .github/scripts/prepare_cracktro.mjs --tool evidence` (Show evidence pin) and the content rules.

## 7. Pitfalls

- Coverage is partial: say so in the footer; unknown is never zero and never folded into rejected.
- `accepted_delivery_fallback` and `accepted_automation` are not human adoption: never add them to the blue row.
- Totals change daily; quote one snapshot only.
- The ledger keeps at most 20,000 identities; older deliveries drop out, so the window moves rather than grows.
- A collection error (`errors`) does not invalidate retained records, but report it in the notes if coverage drops further.
