---
name: cracktro-refresh-delight
description: Recompute the measured issue-template generations on the cracktro "Delight" slide and update deck.js.
---

# Refresh: Delight

Re-mine the Delight issues, discussions and closing PRs, then patch `deck.js`. Read-only on GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/delight.md` | `$REPO` | UX reviewer: samples docs, CLI help, messages and validation files; its `safe-outputs` decide the issue template | `delight`-labelled issues, `[delight] ` discussions, the workflow's git history |
| `.github/workflows/issue-monster.md` | `$REPO` | Assigner: hands `cookie`-labelled issues to Copilot | Copilot assignment on the issues |
| Copilot coding agent (not a workflow) | `$REPO` | Ships each task | merged closing PRs, author `app/copilot-swe-agent` or a `copilot/` head branch |

## 1. Slide

- Heading: **Delight** (`group: "process"`, `under: "improvers"`, id `#delight`); not illustrative (no Notes field in `slides.md`).
- Markers: `grep -n "// Delight: how the issue" docs/public/cracktro/deck.js`, then use `view_range`. Never read deck.js whole. CSS: `dlt-` rules after `.pol-dot`.
- Data lives in the slide block:
  - `GEN`: one card per template generation: `tag` (generation and date range), `title` (a real issue title of that generation, shortened, two lines of ≤ 32 characters), `labels`, `body` (heading skeleton; lines starting `>` render as footer/meta lines), `scope`, `out` (outcome text) and `bar: [[merged, total]]` (blue fill = closed by a merged PR, dashed orange = not).
  - `LESSON`: arrow labels between cards (what changed).
  - `STATS`: `[6, "/13", "gen 2 tasks merged"]`, `[21, "", "Oct–Nov reports, no tasks filed"]`, `[4, "/4", "gen 3 issues merged"]`, `[7, " h", "gen 3 median issue to merge"]`.
  - Caption (`ct-src`): `"measured · gh-aw delight issues Jan–Dec 2026, discussions 20 Oct–29 Nov and Copilot PRs · snapshot 4 Dec 2026"`.
  - `notes:` and the SVG `aria-label` repeat the generations and numbers.

## 2. Generations & snapshot

| Gen | Window | How to recognise it | Baseline (4 Dec 2026) |
|---|---|---|---|
| 1 | Jan 2026 | labels `plan` + `delight`, title `[plan] …`, `## Objective / Context / Approach / Files to Review` | 4 issues, all closed, none by a PR |
| 2 | Mar–Oct 2026 | labels `delight` + `cookie`, sub-issue of a "Delight - Issue Group" parent, `### Current Experience … Success Criteria`, footer with history link | 13 task issues, 6 merged Copilot PRs, 7 not planned; last filed 19 Oct |
| gap | 20 Oct–29 Nov 2026 | `[delight] ` discussions only | 21 discussions, 0 task issues |
| 3 | since 29 Nov 2026 (commit "Publish Delight reports as cookie issues") | title `[delight] …`, labels `delight` + `cookie`, report sections plus `<details>` one-file task checklists, footer with engine, model and AIC | 4 issues, 4 merged Copilot PRs, median 7 h (3–10 h) |

Roll forward by counting new gen-3 issues to today's snapshot. A new generation starts only when `delight.md`'s `safe-outputs` or report template changes (`git log --oneline -- .github/workflows/delight.md`); then add a card and drop the oldest if four would not fit.

## 3. Sources

- Repository: gh-aw (public). Workflow: `.github/workflows/delight.md` and its git history.
- Excluded: "Delight - Issue Group" parent issues (count their sub-issues instead), `[aw] … failed` reports and `[ab-advisor]` issues that mention delight.

## 4. Queries

Gen 3 and the gap come from the shared helper (output shape in `refresh/terminal-stylist.md` step 4): `discussions` is the gap count, `reports`/`fixed`/`medianHoursToMerge` are gen 3.

```bash
node .github/skills/cracktro/refresh/terminal-stylist.mjs 2026-12-04 "[delight] " 2026-11-29 > "$TMPDIR/dl.json"   # END defaults to today
```

Gens 1 and 2 are closed windows; re-check them only if a number looks wrong:

```bash
. .github/skills/cracktro/refresh/repo.sh   # sets $REPO from context
gh issue list --repo "$REPO" --label delight --state all --limit 500 \
  --json number,title,labels,createdAt,closedAt,stateReason,closedByPullRequestsReferences > "$TMPDIR/dl-issues.json"
gh pr view N --repo "$REPO" --json author,headRefName,mergedAt   # per closing PR; only merged PRs count
gh api graphql -f q="repo:$REPO in:title \"[delight]\" created:<=2026-12-04" -f query='query($q:String!){search(type:DISCUSSION,query:$q,first:100){nodes{... on Discussion{title createdAt}}}}'
gh issue view N --repo "$REPO" --json body   # one per generation, for the heading skeleton
```

Classify each issue by generation (step 2), filter discussions with `startsWith("[delight] ")`, and compute median hours from issue creation to its first merged closing PR.

## 5. Update steps

1. **GEN:** update the gen-3 `out` text and `bar`; refresh a card's title only with a real issue of that generation.
2. **STATS:** gen-2 merged/total, gap discussions, gen-3 merged/total (say "all" only when equal), gen-3 median.
3. **Caption, notes and `aria-label`:** update windows, the snapshot date and every number.
4. **`.github/skills/cracktro/slides.md`:** only if the story changes (a new generation); then rebuild the voice (`../cracktro-voice/SKILL.md`).
5. **`.github/skills/cracktro/content-rules.md`:** update the "Delight slide" Exception bullet only.

## 6. Validation

As in `refresh/terminal-stylist.md` step 6, opening `#delight`; also step through the cards with → and check the final step lights all three and the cards clear the caption.

## 7. Pitfalls

- **Closed ≠ shipped:** gen-1 issues closed as completed without a PR; count only issues closed by a merged PR.
- **Short expiry:** gen-2 and gen-3 issues expire after 2 days; unfixed ones close as not planned.
- **Label drift:** the `cookie` label arrived with gen 2; do not use it alone to find gen-1 issues.
