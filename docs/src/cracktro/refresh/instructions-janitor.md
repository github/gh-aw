---
name: cracktro-refresh-instructions-janitor
description: Recompute the measured data on the cracktro "Instructions Janitor" slide and update deck/instructions-janitor.js.
---

# Refresh: Instructions Janitor

Recompute with `instructions-janitor.sh` (gh and jq) plus the latest janitor pull request body, then patch `deck/instructions-janitor.js`. Read-only against GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/instructions-janitor.md` | `$REPO` | the whole slide: daily run, pull request, merge | pull requests titled `[instructions] …` by `app/github-actions` (state, dates, additions, deletions); the latest merged one's body table of contract-end bytes |

## 1. Slide

- Heading: **Instructions Janitor** (`group: "engineering"`, main line after the Skills column). Id `instructions-janitor`.
- Marker: `grep -n "// Instructions Janitor:" docs/public/cracktro/deck/instructions-janitor.js`, then `view_range`
- CSS prefix `ij-`. The six `STEPS` of the "EVERY DAY" card are illustrative; everything else is measured.
- Data lives in the slide block:
  - `const FILES = [[file, before, after]]`: bytes where each file's contract ended before and after the latest run. Keep the eight largest `before` values.
  - `const RUN = [[value, suffix, label]]`: files past 7,500 bytes, files over 400 lines, files passing the prefix check.
  - `const MONTH = [...]`: merged pull requests per month from the first month; `MS` marks milestones by month index.
  - `const TOT = [[value, label]]`: opened, merged and closed, merged lines, median lines.
  - Caption (`.ij-cap`): `MEASURED · workflow PRs <start> – <end> · bytes from the <latest> run · snapshot <date> · daily loop illustrative`.
  - `notes:` the same numbers and dates.

## 2. Window & snapshot

- Window: the first to the last janitor pull request created (`window` in the output). Snapshot: the day you run the helper.
- Roll forward by rerunning with a new `END`. Add a `MONTH` value per new month; keep the axis labels on the first and last month.

## 3. Sources

- Repository: gh-aw (public) pull requests, via `gh pr list --search`.
- Latest run: the body of the latest merged janitor pull request (`latest.number`) has a per-file table of contract-end bytes before and after, and the counts of files past the budget and over 400 lines.
- Prefix check: `scripts/check-instruction-prefixes.py` (the contract ends at `<!-- instruction-prefix-end -->`, budget 7,500 bytes of the 8,000 Copilot CLI may read).
- Milestones: `git log --follow --format='%as %s' -- .github/workflows/instructions-janitor.md` (split into topic files: May 2026; byte contract: Nov 2026).

## 4. Queries

```bash
. docs/src/cracktro/refresh/repo.sh   # sets $REPO from context
docs/src/cracktro/refresh/instructions-janitor.sh 2026-12-03 > "$TMPDIR/ij.json"
gh pr view "$(jq .latest.number "$TMPDIR/ij.json")" -R "$REPO" --json body --jq .body   # read the before → after table
python3 scripts/check-instruction-prefixes.py .github/aw/*.md; ls .github/aw/*.md | wc -l     # exit 0 = all files pass
```

Output shape:

```json
{ "window": {"start","end"}, "end", "snapshot", "opened", "merged", "closed", "open",
  "additions", "deletions", "median_lines", "merged_per_month": {"YYYY-MM": n}, "latest": {"number","title","mergedAt","additions","deletions"} }
```

Baseline (end 2026-12-03, snapshot 3 Dec 2026):

| Item | Value |
|---|---|
| window | 24 Oct 2025 – 30 Nov 2026 |
| opened / merged / closed / open | 238 / 227 / 11 / 0 |
| merged lines | +5,133 −2,794, median 12 per PR |
| merged per month, Oct 2025 – Nov 2026 | 2, 7, 20, 9, 15, 22, 21, 22, 20, 24, 19, 12, 24, 10 |
| latest run | 30 Nov 2026: 27 files past 7,500 bytes → 0, 2 files over 400 lines split |
| prefix check | 106 of 106 `.github/aw/*.md` files pass |

## 5. Update steps

1. **Data:** set `FILES`, `RUN`, `MONTH`, `MS` and `TOT`. Format numbers with commas.
2. **Caption and notes:** update the window, latest run date, snapshot and numbers. Keep "daily loop illustrative" in the caption and "illustrative" in the notes so they still match `/illustrative|synthetic|simulated/i`.
3. **`docs/src/cracktro/content-rules.md`:** update the numbers and dates in the "Instructions Janitor slide" Exception bullet. Do not change other bullets.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/instructions-janitor.js
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4329/cracktro/#instructions-janitor
git diff -U0 docs/public/cracktro/deck/instructions-janitor.js | grep '^+' | grep -nE '[0-9a-f]{40}|(^|[^.[:alnum:]_])github/[a-z]|https?://|who:' | grep -v 'w3.org/2000/svg'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- Screenshot the stage after about 8 s, once the bars turn solid and the lower cards show.
- No pull request numbers, logins or URLs on the slide.
- Stop the server afterwards.

## 7. Pitfalls

- `in:title` search is fuzzy and matches unrelated "instructions" titles: keep the `startswith("[instructions] ")` and author filters.
- `gh pr list` stops at 1,000 results; split the window if `opened` nears it.
- A janitor pull request authored by the Copilot coding agent is not a workflow run; the author filter drops it.
- Before 13 Nov 2026 there was no byte contract, so earlier runs have no before → after table.
