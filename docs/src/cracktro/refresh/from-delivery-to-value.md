---
name: cracktro-refresh-from-delivery-to-value
description: Recompute the measured data on the cracktro "From Delivery to Value" slide and update deck/from-delivery-to-value.js.
---

# Refresh "From Delivery to Value"

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck/from-delivery-to-value.js` whole; `grep -n`, then `view_range`. The same helper output feeds Deliver · Accept · Attribute (`refresh/deliver-accept-attribute.md`); refresh both together.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/schema-feature-coverage.md` | `$REPO` | every lane: outcome line, opened and merged pull requests, windows | its `[schema-coverage]` pull requests whose body carries the producer footer `workflow_id: schema-feature-coverage`; its own textual check replayed on first-parent main |

## 1. Slide

- Marker: `// From Delivery to Value:`. CSS prefix `dtv-`. Group `engineering`, `under: "value"`: the full record, after Deliver · Accept · Attribute in the column under Turn Intent into Value.
- Data lives inside that block only:
  1. `COVER` (`[covered, total]` every Sunday 12:00 UTC from 22 Mar 2026) and `LAST` (final cutoff date).
  2. `OUT` (`[delivered, merged or null]`, UTC minutes) and `WIN` (inspected windows: `[label, merged PRs, first merge, last merge, gaps closed, fields retired, before, after-window end, 7 + 7 samples, credited]`). `credited` is the window's `gh aw value` credit (sum of its PRs' `attributed_value`, `0` when none).
  3. `CREDITED` (merges credited) and `EXCERPT` (the Sep 28 window, a person's merge, outlined as Deliver · Accept · Attribute's excerpt). Tile 4 shows the credit total and `CREDITED` of all merges.
  4. Tiles, per-day counts, the start and end labels and the `+N` labels are computed; each credited window gets a gold dot and signed `+N` on the coverage line at its merge; window rows keep their blue gap labels. The kicker (`the full record, Mar – Nov 2026`), the `.dtv-cap` caption and the `notes:` string (cohort, gap totals, credit by acceptance kind, every date) are text.
- Elsewhere: the `content-rules.md` Exception bullet "the From Delivery to Value slide (`dtv-` classes)".

## 2. Window & snapshot

- Weekly: every Sunday 12:00 UTC from 22 Mar 2026 (fixed start) to END, plus END (baseline END 17 Nov 2026, 36 snapshots). The replay date is the snapshot.
- Windows: same-day merge batches up to EARLY_END (baseline 30 Jun 2026) plus the named witnesses (baseline 53325, 63949, 70183, 72028, 74061): `[first merge − 7 d, first merge)` and `[last merge, last merge + 7 d)`, daily, no lag.

## 3. Sources

- Outcome (all authors): keys of `.properties` in `pkg/parser/schemas/main_workflow_schema.json`; a field is covered when a `.md` file under `.github/workflows` or `schema-demos` (any depth) has a line starting `<field>:` (the workflow's check; it also matches code blocks). Commit = `git rev-list --first-parent -1 --before=<cutoff> origin/main`.
- Delivery: GitHub search `repo:$REPO is:pr author:app/github-actions "workflow_id: schema-feature-coverage" in:body`, footer and bot author checked. Search is not native lifecycle history.
- Acceptance: native records from `gh aw logs --adoption` for the eight producer runs (25306570368, 26020449863, 27533982121, 32002557657, 36389625388, 39213431751, 40283474974, 41401517986). The last four give `explicit_human`; the first four have expired artifacts, so policy v2 uses `merge_record` (GitHub merge metadata at the exact merge time, producer pinned by the recipe's `author_login`).
- Credit: `gh aw value schema-feature-coverage` with `.github/aw/value/schema-feature-coverage.slides.json` (policy v2, `changed_files` overlap), passed to the helper as its fifth argument.
- Merge witness: each merge commit against its actual first parent (`sha^1`); a batch uses the first member's parent and the last member's merge.
- Survival (single merges with a complete window): first-parent main commits in `(merge, merge + 7 d]` that touch any file the merge changed (helper `survival`); attribution needs 0. See `refresh/deliver-accept-attribute.md`.

## 4. Queries

Read-only, about 20 s (git plus about 20 gh API calls):

```bash
git fetch origin main
RUNS="25306570368 26020449863 27533982121 32002557657 36389625388 39213431751 40283474974 41401517986"
printf '%s\n' $RUNS | gh aw logs --stdin --repo github/gh-aw --adoption --output "$TMPDIR/dtv-logs" --json > /dev/null
gh aw value schema-feature-coverage --recipe .github/aw/value/schema-feature-coverage.slides.json \
  --logs-dir "$TMPDIR/dtv-logs" --ref "$(git rev-parse origin/main)" --json > "$TMPDIR/value.json"
node docs/src/cracktro/refresh/from-delivery-to-value.mjs 2026-11-17 origin/main 53325,63949,70183,72028,74061 2026-06-30 "$TMPDIR/value.json" > "$TMPDIR/dtv.json"
jq -c '.window, .first, .last, .cohort, {delivered: .outputs.delivered, merged: .outputs.merged}' "$TMPDIR/dtv.json"
jq -c '.windows[] | {label, prs: (.prs | length), gaps, removed, before, end}' "$TMPDIR/dtv.json"
jq -c '.attributed' "$TMPDIR/dtv.json"
jq -c '.windows[] | {label, credited, credit}' "$TMPDIR/dtv.json"
jq -c '.merges[] | select(.inspected | not) | {pr, merged, before, after, closed}' "$TMPDIR/dtv.json"
# deck literals
jq -c '.weekly' "$TMPDIR/dtv.json"; jq -c '.outputs.items' "$TMPDIR/dtv.json"
jq -c '.windows[] | [.label, (.prs | length), .first[0:16], .last[0:16], .gaps, (.removed | length), .before, .end, .samples, .credited]' "$TMPDIR/dtv.json"
```

| Field | Baseline (17 Nov 2026) | Slide |
|---|---|---|
| `weekly` | 36 rows, `32/45` (71.1%) → `75/75` | `COVER`, tile 3, line |
| `cohort` | 39 fields: 30 → 39 covered | notes |
| `outputs` | 44 delivered, 19 merged; per day 10, 9, 10, 5, 1, 4, 1, 1, 1, 1, 1 opened | `OUT`, tiles 1–2, OPENED and MERGED lanes |
| `windows` | May 4 (2 PRs, +2), May 18 (8 PRs, +7, `dependencies` retired), Jun 15 (4 PRs, +4), Aug 17 (+1), Sep 28 (+5), Oct 19 (+1), Oct 26 (+1), Nov 2 (+1); 8 × 14 samples | `WIN`, WINDOWS lane |
| `attributed` | +15 fields, 11 of 19 merges, policy 2: May 4 +2, Jun 15 +4, Aug 17 +1 (`merge_record`); Sep 28 +5, Oct 19 +1, Oct 26 +1, Nov 2 +1 (`explicit_human`); May 18 0 (7 `overlap_evidence_missing`, 1 `whole_pr_boundary_unverified`) | `WIN` credited, `CREDITED`, tile 4, gold line labels |

At ref 30aaa011200b522ca1ffce0c8aed019048aac096 the helper reproduces the original value audit's weekly values, endpoints, members and the 44 outputs, and the six original windows' samples exactly.

## 5. Update steps

1. Run the queries. Replace `COVER`, `OUT` and `WIN` with the printed literals (splice with a node script, never retype); set `LAST`.
2. Take credit only from `gh aw value`; never compute it on the slide. Keep `EXCERPT` on a window with an `explicit_human` acceptance that passes every gate in `refresh/deliver-accept-attribute.md`.
3. Update `CREDITED`, tile 4, the kicker dates, the caption, the notes (cohort, gap totals, credit by acceptance kind) and the Exception bullet.
4. Add a witness only when its merge keeps the schema population (`before.total == after.total`) and closes gaps. Each window adds a 14 px row to the WINDOWS lane; check it stays above OPENED.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/from-delivery-to-value.js
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # async
# browser canvas: http://127.0.0.1:4329/cracktro/#from-delivery-to-value, press → to finish, screenshot .stage
cd docs && npx playwright test tests/talk.spec.ts                       # if node_modules exists
```

- Check the four tiles and the caption each stay on one line, per-day counts do not collide, every credited merge has a gold `+N` on the line clear of steps and the excerpt border, uncredited May 18 has none, and the dashed outline wraps only the excerpt window. No PR numbers, logins or URLs on the slide or in notes.

## 7. Pitfalls

- The helper throws when search results are incomplete, a footer or bot author is missing, or a witness changes the schema population. Fix the input; never relax the check.
- Eight windows cover every merge that changed coverage; the helper throws when the value report lacks a window's pull request.
- Batch windows report `batch_not_attributed`; their members are credited individually. Delivery fallbacks never count, and `merge_record` needs the recipe's pinned `author_login`. A per-day count is separate pull requests from one run, not runs or units of value.
- Coverage dips when the schema gains fields (April, August): denominator growth. The cohort line separates churn from real gains.
- The check is textual presence, not compilation, correctness, fewer defects or saved hours.
- Samples after the run time are `null` (pending); a pending window must stay visibly pending.
