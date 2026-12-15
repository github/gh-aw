---
name: cracktro-refresh-docs-that-heal
description: Recompute the measured data on the cracktro "Docs that heal" slide and update deck/docs-that-heal.js.
---

# Refresh: Docs that heal

Recompute with `docs-that-heal.mjs`, then patch `deck/docs-that-heal.js`. Read-only on GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/daily-doc-updater.md` | `$REPO` | Updater: edits docs to match code | `[docs]` PRs attributed by `gh-aw-workflow-id` marker or footer |
| `.github/workflows/unbloat-docs.md` | `$REPO` | Unbloater | `[docs]` PRs attributed as above; net lines |
| `.github/workflows/glossary-maintainer.md` | `$REPO` | Glossary | `[docs]` PRs attributed as above |
| `.github/workflows/daily-doc-healer.md` | `$REPO` | Healer: fixes the updater's prompt | `[doc-healer]` issues and `[docs]` PRs; closing PRs that change `daily-doc-updater.md` |

## 1. Slide

- Heading: **Docs that heal** (`group: "process"`, `key: "docs"`, Human agent processes band).
- Marker: `grep -n "// Docs that heal" docs/public/cracktro/deck/docs-that-heal.js`, then use `view_range`.
- CSS prefixes: `dh-` (the illustrative loop, plus slide-only `.dh-m` and `.dh-tl` overrides of the strip) and `dhm-` (the measured strip: `.dhm`, `.dhm-k`, `.dhm-tl`, `.dhm-cap`, shared with other slides; never restyle them for this slide).
- Data lives in the slide block:
  - `const RULES = [[day, "u"|"h"|"e"|"c"], ...]`: one entry per `[doc-healer]` issue. `day` is days since the first issue; `u` means a merged PR changed the updater prompt, `h` merged elsewhere, `e` closed NOT_PLANNED by the bot at the issue's 3-day expiry (drawn as a dashed orange bar below the axis), `c` any other unmerged issue (grey stub).
  - `TX = d => 10 + (d * (TW - 20)) / 250`: `250` is the axis span in days. Set it to `max(day) + ~4`.
  - Month ticks: `[[3,"Mar"],[64,"May"],[125,"Jul"],[187,"Sep"],[248,"Nov"]]`, as day offsets from the first issue.
  - Timeline title: `"29 HEALER RULES · ▲ 13 MERGED · ▼ 15 EXPIRED"`; phase labels `FEB–MAY · 10 of 11 merged` and `JUN–OCT · 3 merged · 15 lapsed at 3 days`, split by the dashed divider at `DV = TX(103)`; the SVG `aria-label` repeats them. The kicker states the thesis ("nine rules by June", "3-day expiry").
  - KPIs: `kpi("197","daily-doc-updater",…)`, `kpi("269","unbloat-docs",…"−23,313 net lines")`, `kpi("148","glossary-maintainer",…)`, `kpi("64","daily-doc-healer",…,"g")`.
  - Caption (`dhm-cap`): `"MEASURED · snapshot 5 Dec 2026 · PRs 10 Oct 2025–5 Dec 2026 (421 d) · healer issues 26 Feb–30 Oct 2026 (246 d) · loop illustrative"`.
  - `notes:` contains the measured sentences starting "Measured, snapshot …", including the phase split and the expiry caveat.

## 2. Window & snapshot

- **PR KPIs are all-time.** The window runs from the first agent PR (unbloat, 10 Oct 2025) to the snapshot date. Roll it forward by setting END to today; START stays fixed.
- **The healer timeline is all-time.** It runs from the first `[doc-healer]` issue (26 Feb 2026) to the latest one (currently 30 Oct 2026); the window end is the newest issue, not the snapshot date.
- Day counts are inclusive-exclusive differences. Current values: 421 d and 246 d.

## 3. Sources

- Repository: gh-aw (public).
- Workflows: `.github/workflows/daily-doc-updater.md`, `unbloat-docs.md`, `glossary-maintainer.md`, `daily-doc-healer.md`.
- The noob tester and multi-device tester are excluded: they post discussions that expire after 1 day, and their older issues have no consistent prefix.

## 4. Queries

Run all of them at once:

```bash
node docs/src/cracktro/refresh/docs-that-heal.mjs 2026-12-05 > "$TMPDIR/dh.json"   # omit date = today; ~1–2 min
```

Output shape:

```json
{ "snapshot": "YYYY-MM-DD",
  "prs": { "total": 954, "window": [start,end],
           "agents": { "<updater|unbloat|glossary|healer|consolidator|other|unknown>":
                       { "opened", "merged", "additions", "deletions", "net", "first" } } },
  "healer": { "issues", "open", "window": [first,last], "merged", "expired", "inUpdaterPrompt",
              "RULES": [[day,"u|h|e|c"]...], "detail": [[day,s,number,stateReason]...] } }
```

The script's underlying queries (`REPO` env var, default gh-aw):

1. PRs, one search per calendar month, keeping only titles that start with `[docs]`:
   `gh pr list --state all --limit 1000 --search "in:title docs author:app/github-actions created:A..B" --json number,title,body,state,mergedAt,createdAt,additions,deletions`
2. Attribute each PR to an agent:
   1. The body marker `gh-aw-workflow-id: <id>`.
   2. Otherwise the footer name ("Documentation Unbloat", "Daily Documentation Updater", "Glossary Maintainer", "Documentation Healer").
   3. Otherwise a title regex.
3. Healer issues, keeping only titles that start with `[doc-healer]`:
   `gh issue list --state all --limit 500 --search '"[doc-healer]" in:title' --json number,title,createdAt,closedAt,state,stateReason,closedByPullRequestsReferences`
4. For each closing PR: `gh pr view N --json files,mergedAt`. The class is `u` if it was merged and changed `.github/workflows/daily-doc-updater.md`, `h` if merged otherwise. Unmerged issues are `e` when closed NOT_PLANNED 70–76 h after creation (the healer's `create-issue: expires: 3d`; the closing comment says it expired), else `c`.

Sanity baseline at the 2026-12-05 snapshot:

| Item | Value |
|---|---|
| `[docs]` PRs | 995 |
| updater merged | 197 (217 opened) |
| unbloat merged | 269 (325 opened, net −23,313 lines) |
| glossary merged | 148 |
| healer merged | 64 (77 opened) |
| consolidator merged (not shown) | 106 |
| unknown | 6 |
| healer issues | 29, 0 open, 2026-02-26 → 2026-10-30 |
| healer issues merged | 13 (9 `u`) |
| healer issues not merged | 16: 15 `e` (bot-closed at 3-day expiry, all from 18 Jun on), 1 `c` (completed without a PR) |
| healer phases | days 0–93: 10 of 11 merged; days 112–246: 3 of 18 merged |

If the new numbers are lower than the baseline, suspect the query, not the data: check pagination and title-format changes first.

## 5. Update steps

1. **KPIs:** set the four `kpi()` numbers to `agents.{updater,unbloat,glossary,healer}.merged`. Set unbloat's `em` to `−` plus `abs(agents.unbloat.net)`, with a comma separator and a Unicode minus.
2. **Timeline:** replace `RULES` with `healer.RULES`, update the `250` axis span in `TX`, and recompute the month ticks as day offsets of the 1st of each month from `healer.window[0]` (keep about 5 labels). Update the title counts from `issues`, `merged` and `inUpdaterPrompt`.
3. **Caption:** update the snapshot date, the PR window end and its day count, and the healer window and its day count. Keep "MEASURED ·" and "loop illustrative". Keep the caption ending left of the sound button (about x=1700 at 1920 wide); shorten it before you shrink the font.
4. **Notes:** update the snapshot date, the windows and every number in the measured sentences, including the phase split and the not-merged breakdown, which you get from `detail` plus reading the issue titles. Never call expired issues "declined" or "rejected": the bot closed them at expiry. A later PR that mentions an expired issue is not proof of a fix. Keep "…illustrative, simplified example…" so the notes still match `/illustrative|synthetic|simulated/i`.
5. **`docs/src/cracktro/content-rules.md`:** update the numbers and dates in the "Docs that heal slide" Exception bullet. Do not change other bullets.
6. **Story:** recheck the `## Story` dossier below against its `reconsider` conditions; update evidence values and snapshots, and rework the thesis if one fires.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/docs-that-heal.js
python3 -m http.server 4339 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4339/cracktro/#docs-that-heal in the browser canvas
node .github/scripts/prepare_cracktro.mjs --tool story docs/src/cracktro/refresh/docs-that-heal.md
git diff -U0 docs/public/cracktro/deck/docs-that-heal.js | grep '^+' | grep -nE '[0-9a-f]{40}|github/[a-z]|https?://|who:'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- Link the slide by its stable id `#docs-that-heal`.
- On screen, check that the strip clears the left nav-dot minimap (left ≥ 470px) and the sound button, and that the timeline bars do not overflow `TW`.
- Use agent and role names only; never show people, issue or PR numbers, or URLs on the slide.
- Stop the server afterwards.

## 7. Pitfalls

- **Search cap:** GitHub search returns at most 1000 results per query, so keep the per-month windows. If a single month approaches 1000, split it.
- **Shared prefix:** `[docs]` is shared by about 7 agents (consolidator, dictation, spellcheck, Astro updates). Never count by prefix alone; always attribute.
- **Overwritten bodies:** the PR Description Updater overwrites some bodies, which removes the marker and the footer. The title regex is the fallback. Watch the `unknown` count, and add rules if it grows beyond about 1%.
- **Search matches loosely:** the `"[doc-healer]" in:title` search also matches bodies and tokenises the brackets, so filter on `title.startsWith("[doc-healer]")`. The raw search returns 32; the filtered count is 29.
- **Squash merges:** `closedByPullRequestsReferences` lists only linked PRs. An issue closed as completed with no PR (for example a manual close) counts as `c`. Copilot PRs are authored by `app/copilot-swe-agent`, not github-actions, so they are not in the PR query.
- **Renamed workflows:** if a workflow ID changes, add it to `IDS` in the script.
- **Rate limits:** the run makes about 14 searches plus about 15 `pr view` calls. On a 403, wait and re-run; the script holds no state.
- **Day offsets:** compute them from UTC dates. Local time zones shift entries by one day.

## Story

Story dossier (`storytelling.md`), validated by `story/check.mjs`.

```json story
{
  "id": "docs-that-heal",
  "workflows": [
    "daily-doc-updater",
    "unbloat-docs",
    "glossary-maintainer",
    "daily-doc-healer"
  ],
  "status": "measured",
  "intent": {
    "source": "frontmatter",
    "provenance": [
      ".github/workflows/daily-doc-healer.md description and prompt (find documentation issues the updater missed in the last 7 days, fix them as draft [docs] PRs, propose rule improvements to daily-doc-updater.md, treat closed-unmerged updater PRs as rejection signals)",
      ".github/workflows/daily-doc-healer.md safe-outputs: create-issue assignees copilot, expires 3d, prefix [doc-healer]; create-pull-request expires 3d, draft",
      ".github/workflows/daily-doc-updater.md (daily, documents PRs merged in the last 24 h); unbloat-docs.md; glossary-maintainer.md",
      "Healer created 2026-02-25 (PR #18375); 54 commits touch the workflow file"
    ],
    "problem": "Docs drift behind fast-moving code; an updater that only reads the last day's merged PRs repeats the same misses.",
    "outcome": "Documentation stays correct for newcomers, and each miss becomes a durable rule in the updater's prompt so it does not recur.",
    "mechanism": "Daily agents write ([docs] updater), trim (unbloat) and sync terms (glossary); the healer finds doc issues the updater missed, fixes them in draft PRs and files [doc-healer] issues assigned to Copilot that propose updater rules; those issues expire after 3 days.",
    "beneficiaries": "Newcomers reading the docs, maintainers reviewing doc PRs, and the updater agent whose prompt gains rules.",
    "success": [
      "Healer rules land as merged changes to the updater's prompt (explicit)",
      "Unbloat shrinks pages (explicit)",
      "Repeated misses stop recurring (implicit)"
    ],
    "questions": [
      "How many docs PRs does each agent land?",
      "How many healer rules merge, and how many change the updater's prompt?",
      "What happens to healer issues that are not merged: rejected by maintainers, or something else?",
      "Did the healer's hit rate change over time, and why might it have?"
    ],
    "evolution": [
      {
        "when": "2026-02-25",
        "change": "Created as the updater's self-healing companion (#18375)."
      },
      {
        "when": "2026-02..2026-05",
        "change": "First 11 rules: 10 merged, 7 into the updater's prompt."
      },
      {
        "when": "2026-06..2026-10",
        "change": "Rules turn to hard cases (maintainer-declined fixes, an engine page drifting for a month, integrity-filtered issue reads); 15 of 18 close at 3-day expiry; no new issue since 2026-10-30."
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Healer issues are assigned to Copilot and expire after 3 days; the bot then closes them as not planned with an 'expired' comment.",
      "source": ".github/workflows/daily-doc-healer.md safe-outputs create-issue expires: 3d (Show evidence at c7f629ec, lines 24-34); closing comments on the 15 NOT_PLANNED issues"
    },
    {
      "id": "e2",
      "level": "activity",
      "claim": "Merged [docs] PRs by agent: 197 updater, 269 unbloat (net −23,313 lines), 148 glossary, 64 healer, of 995 [docs] PRs.",
      "value": "197/269/148/64",
      "source": "refresh/docs-that-heal.mjs 2026-12-05 (attribution by workflow marker, footer, title)",
      "window": "2025-10-10..2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "6 PRs unattributed; Copilot coding-agent PRs are outside the github-actions query."
    },
    {
      "id": "e3",
      "level": "outcome",
      "claim": "29 [doc-healer] issues: 13 closed by merged PRs, 9 of those changing daily-doc-updater.md.",
      "value": "13/29; 9",
      "source": "refresh/docs-that-heal.mjs healer.merged, inUpdaterPrompt (closedByPullRequestsReferences + gh pr view files)",
      "window": "2026-02-26..2026-10-30",
      "snapshot": "2026-12-05",
      "uncertainty": "Only linked closing PRs count; a fix that never linked its issue is missed."
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "Two phases: days 0–93 (to 30 May) 10 of 11 merged; days 112–246 (18 Jun–30 Oct) 3 of 18 merged.",
      "value": "10/11 vs 3/18",
      "source": "refresh/docs-that-heal.mjs healer.detail",
      "window": "2026-02-26..2026-10-30",
      "snapshot": "2026-12-05",
      "uncertainty": "n = 29; a before/after split, not a cause."
    },
    {
      "id": "e5",
      "level": "activity",
      "claim": "All 15 NOT_PLANNED healer issues were closed by the bot exactly 3 days after creation with an expiry comment; none by a maintainer. The one other unmerged issue was closed as completed by a person without a PR.",
      "value": "15",
      "source": "gh issue view per issue --json closedAt,createdAt,stateReason,timelineItems (closer type Bot); docs-that-heal.mjs class e",
      "window": "2026-06-18..2026-11-02",
      "snapshot": "2026-12-05",
      "uncertainty": "Some expired issues were later mentioned by merged PRs (#39941, #42150, #42590); a mention is not proof of a fix."
    },
    {
      "id": "e6",
      "level": "context",
      "claim": "Expired issue topics: fixes a maintainer had declined, an engine-doc drift re-filed many times in July before a merged consistency fix (#49227), integrity-filtered issue reads, out-of-scope paths; two (#40700, #40907) asked the healer to tell bot expiry from maintainer rejection, and both expired.",
      "source": "Issue titles of the 15 e-class issues (#39930, #40536, #40700, #40907, #42149, #42847, #45017, #46688, #47159, #47875, #59821, #62496, #72529, #72768, #73314)",
      "uncertainty": "Themes come from titles and bodies, not maintainer statements."
    },
    {
      "id": "e7",
      "level": "activity",
      "claim": "The healer still runs daily (34 runs since 1 Nov: 21 success, 13 failure) but filed no issue after 30 Oct.",
      "value": "34 runs; 0 issues",
      "source": "gh run list --workflow daily-doc-healer.lock.yml; [doc-healer] issue search",
      "window": "2026-11-01..2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "Failures not classified; quiet may mean nothing to fix or failed runs."
    }
  ],
  "narrative": {
    "patterns": [
      "evolution",
      "irony",
      "unfinished"
    ],
    "thesis": "The healer taught the updater fast: 10 of its first 11 rules merged by June. Then it hit calls it could not settle alone, and 15 of the next 18 lapsed at their 3-day expiry.",
    "structure": "reversal",
    "techniques": [
      "juxtaposition",
      "irony",
      "specificity"
    ],
    "limits": [
      "Expired is not rejected: the bot closed them, and some were later mentioned by merged PRs (e5).",
      "n = 29 and the phase split is before/after, not causal (e4).",
      "Copilot PRs and unlinked fixes are outside the query (e2, e3).",
      "Recent quiet mixes healthy no-ops with 13 failed runs (e7).",
      "The loop, page and tester report on screen are illustrative."
    ],
    "beats": [
      {
        "assertion": "Agents write, trim and sync the docs daily, and a healer turns each miss into a rule for the writer.",
        "evidence": [
          "e1",
          "e2"
        ],
        "visual": "Illustrative loop: Doc Updater → Unbloat·Glossary → Noob Tester, Doc Healer feeding back; KPI tiles 197/269/148/64."
      },
      {
        "assertion": "Early on it worked: 10 of the first 11 rules merged, most into the updater's own prompt.",
        "evidence": [
          "e3",
          "e4"
        ],
        "visual": "Left phase of the timeline: tall green bars above the axis."
      },
      {
        "assertion": "From June the rules got harder, and 15 of 18 lapsed at the 3-day expiry instead of merging, including two asking to tell expiry from rejection.",
        "evidence": [
          "e4",
          "e5",
          "e6"
        ],
        "visual": "Right phase: dashed orange bars below the axis, labelled 'lapsed at 3 days'; Show evidence opens expires: 3d."
      },
      {
        "assertion": "The healer still runs but has filed nothing since October: the loop is unfinished.",
        "evidence": [
          "e7"
        ],
        "visual": "Timeline ends at Oct; notes carry the caveat."
      }
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Two-phase annotated timeline",
      "metaphor": "none",
      "mechanics": "Keep the loop; redraw the healer timeline as merged-up / expired-down bars split at June with phase labels, thesis kicker, expiry evidence.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 3,
        "surprise": 2,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "selected": true,
      "rationale": "Corrects the slide's key error (expired drawn as declined) with the smallest change to a stable, auto-looping slide; the up/down split carries the reversal without a step engine. The history/activity/crew visuals would need steps and add little to 29 sparse events."
    },
    {
      "stars": 7,
      "name": "Prescription pad",
      "metaphor": "doctor's prescriptions with expiry dates",
      "mechanics": "Each healer rule is a prescription slip; filled ones are stapled into the updater's chart, unfilled ones yellow and expire after 3 days.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 2,
        "surprise": 2,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 2
      },
      "selected": false
    },
    {
      "stars": 9,
      "name": "Healer history",
      "metaphor": "stepped project diary",
      "mechanics": "aw.history stepped timeline of the 29 rules with crew clusters of agents per phase; interaction-led.",
      "scores": {
        "intent": 2,
        "mapping": 2,
        "evidence": 3,
        "surprise": 2,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 1
      },
      "selected": false
    }
  ],
  "metaphor": {
    "world": "none"
  },
  "layout": "Swimlane hand-off loop: illustrative write–simplify–test–heal loop above a measured KPI strip and two-phase healer timeline",
  "interaction": "None beyond the auto loop; Show evidence opens the healer's create-issue expires: 3d config.",
  "band": {
    "id": "process",
    "role": "The docs worked example of the human agent processes band: a self-correcting loop, with an honest account of where it needs a human."
  },
  "review": {
    "stage": "slide",
    "reviewer": "self",
    "scores": {
      "intent": 3,
      "mechanism": 3,
      "grounding": 3,
      "significance": 3,
      "metaphor": 2,
      "delight": 2,
      "visual": 2,
      "originality": 2,
      "honesty": 3,
      "coherence": 2
    },
    "notes": "Reviewed on a .stage capture at the end of the loop (5 Dec 2026 data). The previous slide labelled the 15 expired issues as declined; the new encoding and notes fix that. Visual 2: the strip is dense at the bottom and expired bars are small. Metaphor 2: plain assertion-evidence with the existing illustrative loop.",
    "tests": {
      "removal": "Without the loop the strip still tells the reversal (10/11 then 3/18, 15 expired). Pass.",
      "substitution": "For a generic doc bot the 3-day expiry, the updater-prompt rules and the two lapsed meta-issues would be false. Pass.",
      "causality": "Thesis uses 'then', no causal words; notes say the phases are before/after and that a mention is not a fix. Pass."
    }
  },
  "reconsider": [
    "A new [doc-healer] issue is filed, or one merges after 30 Oct 2026.",
    "The create-issue expiry or assignee changes in daily-doc-healer.md.",
    "Any healer issue is closed NOT_PLANNED by a person (a real rejection).",
    "The merged share of the latest 10 rules rises above half."
  ]
}
```
