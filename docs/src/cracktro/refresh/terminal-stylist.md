---
name: cracktro-refresh-terminal-stylist
description: Recompute the measured data on the cracktro "Terminal Stylist" slide and update deck/terminal-stylist.js.
---

# Refresh: Terminal Stylist

Recompute with `terminal-stylist.mjs`, then patch `deck/terminal-stylist.js`. Read-only on GitHub; edit only the files listed in step 5. The helper takes a title prefix, so it can mine other daily-improver workflows too.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/terminal-stylist.md` | `$REPO` | Stylist: audits `pkg/` console output and files one checklist issue | `[terminal-stylist] ` discussions (before the switch) and issues; their closing PRs |
| Copilot coding agent (not a workflow) | `$REPO` | Fixes each checklist issue | merged closing PRs, author `app/copilot-swe-agent` or a `copilot/` head branch |

## 1. Slide

- Heading: **Terminal Stylist** (`group: "process"`, `under: "improvers"`, id `#terminal-stylist`).
- Markers: `grep -n "// Polish loop\|// Terminal Stylist" docs/public/cracktro/deck/terminal-stylist.js`, then use `view_range`
- CSS: `pol-` (loop builder `polishLoop`, marker `// Polish loop:`) and the `tst` section class; the strip reuses `.ct-stats`, `.ct-stat`, `.ct-num`, `.ct-lab` and `.ct-src`.
- Data lives in the slide block's `polishLoop({...})` call:
  - `term: 1` draws the card as a terminal (three dots, title `card`).
  - `rows: [[before, after, shortened PR title, additions, deletions], ...]`: one row per checklist issue, newest last. `before` is the plain console line the issue flagged (struck through once fixed); `after` is its styled replacement as segments `[[text, cls], ...]`, where `cls` mimics the `pkg/console` formatters: `ok` (✓ success, green), `wn` (⚠ warning, yellow), `li` (`  • ` list item, purple), `hd` (underlined bold header), none for plain text. Keep each line ≤ 28 characters; the PR fields come from the merged closing PR.
  - `still`: the row shown when animations are off.
  - `stats`: `[45, "", "daily audits as discussions"]`, `[4, "", "issues, all fixed by Copilot"]`, `[1093, "", "lines changed (+877 −216)"]`, `[5.6, " h", "median issue to merge", 1]` (the last field is decimals).
  - Caption (`ct-src`): `"measured · gh-aw discussions 12 Oct–28 Nov, issues 29 Nov–2 Dec 2026 and their Copilot PRs · snapshot 4 Dec 2026 · loop illustrative"`.
  - `notes:` sentence starting "Measured on gh-aw, snapshot …".

## 2. Window & snapshot

- Discussions: all `[terminal-stylist] ` discussions up to the switch (12 Oct to 28 Nov 2026). The workflow stopped posting them when it began filing issues, so this window is closed.
- Issues: from the switch (`SINCE` = 2026-11-28, commit "Create actionable terminal stylist issues") to the snapshot. Roll forward by passing today's date as `END`.

## 3. Sources

- Repository: gh-aw (public). Workflow: `.github/workflows/terminal-stylist.md`.
- Failure reports (`[aw] Terminal Stylist failed`) do not start with the prefix and are excluded.

## 4. Queries

```bash
node docs/src/cracktro/refresh/terminal-stylist.mjs 2026-12-04 > "$TMPDIR/ts.json"   # END defaults to today; PREFIX "[terminal-stylist] "; SINCE 2026-11-28
```

Output shape:

```json
{ "snapshot", "prefix", "since", "discussions", "discussionWindow": [first,last], "window": [first,last], "days",
  "reports", "copilotAssigned", "fixed", "noMergedPr", "notPlanned", "open", "mergedPrs", "copilotPrs",
  "additions", "deletions", "filesTouched", "medianHoursToMerge", "REPORTS", "detail": [[k,"f|x|open",issue,state,["pr author +a-d Nf title"]]] }
```

Underlying queries (`REPO` env var, default gh-aw):

1. Issues, keeping titles that start with the prefix and were created on or after `SINCE`: `gh issue list --state all --limit 1000 --search '"[terminal-stylist]" in:title created:<=END' --json number,title,createdAt,closedAt,state,stateReason,assignees,closedByPullRequestsReferences`.
2. For each closing PR: `gh pr view N --json number,author,headRefName,mergedAt,title,additions,deletions,changedFiles`. Only merged PRs count.
3. Discussions: GraphQL `search(type: DISCUSSION)` for `repo:<REPO> in:title "[terminal-stylist]" created:<=END`, paginated, filtered on the title prefix.
4. Median hours from issue creation to the first merged closing PR.

Sanity baseline at the 2026-12-04 snapshot:

| Item | Value |
|---|---|
| discussions | 45, 2026-10-12 → 2026-11-28 |
| issues | 4, 2026-11-29 → 2026-12-02, 0 open, all assigned to Copilot |
| fixed by a merged PR / by Copilot | 4 / 4 |
| lines / file touches | +877 −216 / 85 |
| median issue → merge | 5.6 h |

## 5. Update steps

1. **Rows:** for each new issue, read its checklist (`gh issue view N --json body`), pick one finding with a short before/after console line, encode the after line as styled segments, and add a row with the merged PR's shortened title and line counts. Keep at most four rows; drop the oldest.
2. **Stats:** discussions, `fixed` (say "all" only when `fixed == reports`), `additions + deletions` with the split in the label, and `medianHoursToMerge`.
3. **Caption:** update the issue window end and the snapshot date. Keep "measured ·" and "loop illustrative".
4. **Notes:** update the snapshot, windows and every number. Keep "The loop is illustrative" so the notes match `/illustrative|synthetic|simulated/i`.
5. **`docs/src/cracktro/content-rules.md`:** update the numbers and dates in the "Terminal Stylist slide" Exception bullet only.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/terminal-stylist.js
python3 -m http.server 4339 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4339/cracktro/#terminal-stylist
git diff -U0 docs/public/cracktro/deck/terminal-stylist.js | grep '^+' | grep -nE '[0-9a-f]{40}|github/[a-z]|https?://|who:'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- On screen, check that card lines fit the card, the ship title ends inside the stage, and the caption clears the sound button.
- Use agent and role names only; never show people, issue or PR numbers, or URLs on the slide.

## 7. Pitfalls

- **Title search is fuzzy:** it matches bodies, `[ab-advisor]` titles and `[aw] … failed` reports; always filter with `startsWith(PREFIX)`.
- **Copilot authorship:** recent Copilot coding-agent PRs are authored by the gh-aw bot on a `copilot/` head branch; count both.
- **Before the switch:** audits were discussions, so issue counts before 28 Nov 2026 are not comparable; do not move `SINCE` earlier.
- **Date filter:** `created:..END` returns nothing; use `created:<=END`.
