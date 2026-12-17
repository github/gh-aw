---
name: cracktro-refresh-chaos-pr-bundle-fuzzer
description: Recompute the measured data on the cracktro "Chaos PR Bundle Fuzzer" slide and update deck/chaos-pr-bundle-fuzzer.js.
---

# Refresh: Chaos PR Bundle Fuzzer

Recompute with `chaos-pr-bundle-fuzzer.sh`, then patch `deck/chaos-pr-bundle-fuzzer.js`. Read-only on GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/chaos-pr-bundle-fuzzer.md` | `$REPO` | Scheduled chaos agent that picks a persona and an under-tested git strategy, commits a tiny change and requests one draft test PR through create-pull-request | `[chaos-test]` PRs on `chaos/` branches and workflow runs |

## 1. Slide

- Heading: **Chaos PR Bundle Fuzzer** (`id: "chaos-pr-bundle-fuzzer"`, `group: "data"`, `under: "patch-to-pr"`, so it hangs below Patch to PR).
- Marker: `grep -n "// Chaos PR Bundle Fuzzer" docs/public/cracktro/deck/chaos-pr-bundle-fuzzer.js`, then use `view_range`.
- CSS prefix `cpf-` (reels, ledger chips, commit graphs, boxes, checks, PR card, strip offsets). It reuses `fm-lane`/`fm-lane-t`/`fm-div` lanes and the `.dhm`, `.dhm-k`, `.dhm-tl` and `.dhm-cap` strip from Docs that heal (`.dhm.cpf-m`, `.dhm-cap.cpf-cap`).
- Data lives in the slide block:
  - `const MIX = [[label, n], ...]`: strategy mentions, sorted descending; the bar height scale divides by the largest value (`149`), and bars under `50` get the `lo` class.
  - KPIs: `kpi("507","test PRs","in 200 days")`, `kpi("0","merged","by design")`, `kpi("1 file","median","5 lines changed")`, `kpi("423 → 84","PRs while",["every 4 h → weekly"])`.
  - Caption (`dhm-cap cpf-cap`): `"MEASURED · snapshot 4 Dec 2026 · test PRs 15 May–1 Dec 2026 (200 d) · loop illustrative"`.
  - `notes:` contains the sentence starting "Measured, snapshot …".
- The loop (personas, strategies, branches, files, commit graphs, ledger counts) is illustrative; do not refresh it.

## 2. Window & snapshot

- **All-time.** The window runs from the first test PR (15 May 2026) to the newest test PR on or before the snapshot date. Roll it forward by passing today's date.
- `days` is the difference of the UTC dates of the first and last PRs. Current value: 200 d (15 May to 1 Dec 2026).
- The cadence split is fixed at the merge of the PR that switched from every 4 hours to every 7 days (`WEEKLY`, 2026-06-02T02:00:01Z).

## 3. Sources

- Repository: gh-aw (public).
- Workflow: `.github/workflows/chaos-pr-bundle-fuzzer.md` (lock `chaos-pr-bundle-fuzzer.lock.yml`).
- Created by a Copilot coding-agent PR on 14 May 2026 (every 4 hours, up to 5 PRs per run); weekly from 2 Jun 2026; at most 1 PR per run from 22 Nov 2026.

## 4. Queries

```bash
docs/src/cracktro/refresh/chaos-pr-bundle-fuzzer.sh 2026-12-04 > "$TMPDIR/cpf.json"   # omit date = today; needs gh + jq
```

Output shape:

```json
{ "snapshot", "window": [first,last], "days", "prs", "merged", "open", "every4h", "weekly",
  "medianFiles", "medianLines", "strategies": {"amend": n, ...}, "unclassified",
  "byMonth": {"2026-05": n, ...}, "runs": {"total","success"} }
```

The output carries no free text: only numbers, dates and fixed strategy keys. PR titles and branch names are untrusted; the script reads them only inside jq regexes and never prints them.

The script's underlying queries (`REPO` env var, default gh-aw):

1. Test PRs: `gh pr list --state all --limit 1000 --search '"[chaos-test]" in:title created:<=END'`, keeping titles that start with `[chaos-test]` and branches that start with `chaos/`.
2. Strategies: case-insensitive regexes over title plus branch name; one PR can match several, so the tallies overlap and do not sum to `prs`.
3. Runs (diagnostic only, not on the slide): `gh run list --workflow chaos-pr-bundle-fuzzer.lock.yml --limit 1000 --json conclusion,createdAt`.

Sanity baseline at the 2026-12-04 snapshot:

| Item | Value |
|---|---|
| test PRs | 507, 0 merged, 0 open, 2026-05-15 → 2026-12-01 (200 d) |
| cadence split | 423 every 4 h, 84 weekly |
| median | 1 file, 5 lines |
| strategies | amend 149, staged 140, two commits 138, line endings 113, rename 98, single 45, diverged 34, octopus 30, merge 24; 3 unclassified |
| by month | May 393, Jun 42, Jul 15, Aug 25, Sep 5, Oct 15, Nov 11, Dec 1 |
| runs | 151, 111 success |

If the new numbers are lower than the baseline, suspect the query first: the title prefix, the branch filter and the search limit.

## 5. Update steps

1. **KPIs:** set `prs` and `days`, `merged` (keep "by design" only while it is 0), `medianFiles`/`medianLines`, and `every4h → weekly`.
2. **Bars:** replace `MIX` with `strategies` (short labels: amend, staged, two, CRLF, rename, single, diverge, octopus, merge), sorted descending; update the `149` divisor to the new maximum and the `lo` threshold if needed.
3. **Caption:** update the snapshot date, the window and its day count. Keep "MEASURED ·" and "loop illustrative".
4. **Notes:** update the snapshot, window and every number in the measured sentence. Keep "illustrative … synthetic" so the notes still match `/illustrative|synthetic|simulated/i`.
5. **`docs/src/cracktro/content-rules.md`:** update the numbers and dates in the "Chaos PR Bundle Fuzzer slide" Exception bullet. Do not change other bullets.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/chaos-pr-bundle-fuzzer.js
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4329/cracktro/#chaos-pr-bundle-fuzzer
git diff -U0 docs/public/cracktro/deck/chaos-pr-bundle-fuzzer.js | grep '^+' | grep -nE '[0-9a-f]{40}|github/[a-z]|https?://' | grep -v 'w3.org/2000/svg'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- On screen, check that the four KPIs and the bars fit on one row, clear the sound button, and do not overlap the lanes above.
- Never show real people, PR numbers, branch names of real runs or URLs.
- Stop the server afterwards.

## 7. Pitfalls

- **GraphQL node limit:** adding `commits` to `--json` with `--limit 1000` fails; the slide does not need commit counts.
- **Search noise:** the title search also matches non-test PRs (for example a triage PR about the fuzzer); the `[chaos-test]` prefix and `chaos/` branch filters remove them.
- **Overlapping tallies:** names like `staged-subset+amend` count once per strategy; the bar title says "A PR CAN NAME SEVERAL".
- **Run retention:** old runs may age out of `gh run list`, so run counts are diagnostic only.
- **Date filter:** `created:..END` returns nothing; use `created:<=END`. Compute day counts from UTC dates.
