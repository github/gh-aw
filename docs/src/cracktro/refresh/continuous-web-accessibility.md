---
name: cracktro-refresh-continuous-web-accessibility
description: Recompute the measured data on the cracktro "Continuous Web Accessibility" slide and update deck/continuous-web-accessibility.js.
---

# Refresh: Continuous Web Accessibility

Recompute with `continuous-web-accessibility.mjs`, curate the candidates by hand, then patch `deck/continuous-web-accessibility.js`. Read-only on GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/daily-multi-device-docs-tester.md` | `$REPO` | Inspect, detect and prioritize: Playwright on 10 viewports, one report issue with Accessibility Findings | `🔍 Multi-Device Doc…` issues; the latest report's overview and accessibility section |
| Copilot coding agent (not a workflow) | `$REPO` | Fix, validate and open the PR with before → after | Merged PRs that close a report, change the docs site and fix an accessibility finding |

## 1. Slide

- Heading: **Continuous Web Accessibility** (`group: "process"`, `under: "improvers"`, after Go Fan).
- Marker: `grep -n "// Continuous Web Accessibility" docs/public/cracktro/deck/continuous-web-accessibility.js`, then use `view_range`.
- CSS prefix: `a11y-` (block headed `/* --- Continuous Web Accessibility (a11y-)`).
- Data lives in the slide block:
  - `const FIX = [[merged, PR, lane, fix, before, after, criteria, re], ...]`: one row per curated PR, sorted by merge date. `lane` indexes `LANES`; `re` = 1 marks a re-fix after a regression.
  - `const LANES = [[category, criteria, levels], ...]`: six categories; per-lane counts are computed.
  - `PICK = { 5: 9, 6: 9, 7: 11, 8: 16 }`: `FIX` indexes shown in the detail card at each step (before/after example, regression, latest fix). Re-index after inserting rows.
  - Tier text `"10 criteria: 6 A · 3 AA · 1 AAA, mapped from PR text"`.
  - Latest card: `"LATEST AUTOMATED CHECK · 3 DEC 2026"`, `"10 / 10 "`, `"0 critical · 1 warning: multiple <h1>"`, `"fixed the same day in PR #83759"`.
  - Axis `Y0`/`YD` (calendar year 2026) and the timeline title `"… ACCESSIBILITY FIXES MERGED · 2026"`.
  - Caption (`a11y-src`): `"MEASURED · … · 13 Jan–3 Dec 2026 · snapshot 4 Dec 2026 · loop illustrative · .github/workflows/daily-multi-device-docs-tester.md"`.
  - `notes:` measured sentence ("17 merged accessibility fixes …, 13 Jan to 3 Dec 2026") and the latest report sentence.

## 2. Window & snapshot

- All-time: from the first accessibility fix (13 Jan 2026) to the newest one; snapshot = refresh date (current: 4 Dec 2026).
- The axis covers one calendar year. When fixes cross into 2027, widen `YD` to the new span, regenerate the month labels and change "2026" in the title.

## 3. Sources

- Repository: gh-aw (public). Report issues and their closing PRs (`closedByPullRequestsReferences`).
- Before → after text, category and WCAG mapping come from each PR description (the mapping is editorial; say so in notes).
- Reusable templates mentioned in notes only: the Agentics `accessibility-review` sample workflow and the gh-aw workshop's `workshop-playwright-qa.md`.

## 4. Queries

```bash
node docs/src/cracktro/refresh/continuous-web-accessibility.mjs 2026-12-04 > "$TMPDIR/a11y.json"   # omit date = today; ~2 min
jq '{reports, curatedFound, curatedMissing, candidates: [.candidates[] | [.merged, .pr, .term, .title]], latest: .latest | {issue, created, closedBy, overview}}' "$TMPDIR/a11y.json"
```

Output shape:

```json
{ "snapshot", "reports", "reportWindow": [first,last], "curatedFound", "curatedMissing": [pr...],
  "candidates": [{merged, pr, issue, author, title, term, curated}], "fixes": [...],
  "latest": { "issue", "created", "state", "closedBy", "overview": [...], "accessibility": "…" } }
```

Underlying queries (`REPO` env var, default gh-aw):

1. `gh issue list --state all --limit 1000 --search '"Multi-Device" in:title created:<=END' --json number,title,createdAt,state,closedByPullRequestsReferences`, keeping titles matching `/^🔍 Multi-Device Doc/`.
2. Each closing PR: `gh pr view N --json number,author,mergedAt,title,body,files`; keep merged PRs touching `^docs/(src|public)/` or `^docs/astro.config` whose title or body matches the `A11Y` term regex.
3. The newest report's body: overview lines and the `Accessibility` section.

Baseline at the 2026-12-04 snapshot:

| Item | Value |
|---|---|
| reports | 63, 2025-12-07 → 2026-12-03 |
| curated fixes found / missing | 17 / none |
| lanes | touch 3 · skip & landmarks 4 · headings 3 · names 4 · media 2 · contrast 1 |
| re-fixes | 45224, 78010, 83759 |
| criteria | 10: 6 A · 3 AA · 1 AAA |
| uncurated candidates | 8288, 21513, 23355, 28476, 51026 (overflow, nav, font size, healer batch: excluded) |
| latest report | 83715, 3 Dec 2026: passed 10 devices, 1 warning (multiple h1), 0 critical; closed by 83759 |

## 5. Update steps

1. **Curate:** read each new `candidates` PR. Add it to `FIX` (and `CURATED` in the `.mjs`) only if its main change fixes an accessibility finding; take before → after from its description and map the WCAG criterion and level. Remove `curatedMissing` rows only after checking why they vanished.
2. **Counts:** recount lanes, distinct criteria and levels; update the tier text and the timeline title.
3. **Latest card:** update the date, viewports, critical and warning counts, and the closing PR from `latest`.
4. **Caption and notes:** update the window end and snapshot; keep "MEASURED ·", "loop illustrative" and the word "illustrative" in the notes.
5. **`docs/src/cracktro/content-rules.md`:** update the "Continuous Web Accessibility slide" Exception bullet. Do not change other bullets. Update this plan's baseline.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/continuous-web-accessibility.js
python3 -m http.server 4338 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4338/cracktro/#continuous-web-accessibility
git diff -U0 docs/public/cracktro/deck/continuous-web-accessibility.js | grep '^+' | grep -nE '[0-9a-f]{40}|(^|[^.])github/[a-z]|https://|who:'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- Step through all 9 steps (→); click and Tab to timeline dots; the detail card must update. Check the caption clears the dock.
- No people or handles; PR numbers as plain text only.

## 7. Pitfalls

- **Not a score:** reports mix units ("Passed" counts devices in some reports and checks in others) and mix layout with accessibility. Never chart them as a compliance trend; the line is a cumulative fix count.
- **Keyword noise:** "Accessibility" appears in every report template, so PR bodies quoting the report match. Curate by the PR's main change.
- **Other workflows:** heading fixes from other agents (for example a planner's Quick Start heading change) close no report and are out of the cohort.
- **Regressions:** the same finding can return (skip link, multiple h1); mark the later PR `re`, do not drop it.
- **Search:** filter on the title prefix; `created:..END` returns nothing, use `created:<=END`.
