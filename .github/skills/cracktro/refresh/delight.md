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
- Markers: `grep -n "// Delight: a daily UX agent" docs/public/cracktro/deck.js`, then use `view_range`. Never read deck.js whole. CSS: `dlt-` rules after `.pol-dot`.
- Data lives in the slide block:
  - `GEN`: one card per template generation: `tag` (generation and date range), `title` (a real issue title of that generation, shortened, two lines of ≤ 32 characters), `labels`, `body` (heading skeleton; lines starting `>` render as footer/meta lines), `scope`, `out` (outcome text) and `ck`: one character per real issue in filing order (`m` = closed by a merged Copilot PR, drawn as a cracked blue cookie; `x` = closed unfixed/expired, dashed orange; `o` = still open, grey outline). More than 7 cookies wrap to two rows.
  - `SLIP`: one entry per gen-3 cookie, same order: `[filed, [PR title line 1, line 2], hours to merge, additions, deletions, files]`; an open cookie has only `[filed, [two explanatory lines]]`; the last step cracks the first one and clicking any gen-3 cookie shows its slip. Open cookies show "expires after 2 days unless a PR merges".
  - `LESSON`: arrow labels between cards (what changed).
  - `STATS`: `[6, "/13", "gen 2 tasks merged"]`, `[21, "", "Oct–Nov reports, no tasks filed"]`, `[4, "/5", "gen 3 merged · 1 still open"]`, `[7, " h", "gen 3 median issue to merge"]`.
  - Caption (`ct-src`): `"measured · gh-aw delight issues Jan–4 Dec 2026, discussions 20 Oct–29 Nov and Copilot PRs · snapshot 5 Dec 2026"`.
  - `evidence:` pins `.github/workflows/delight.md` lines 25–32 (`safe-outputs`: `expires: 2d`, `cookie`, `max: 1`); re-pin with `refresh/evidence.mjs`.
  - `notes:` and the SVG `aria-label` repeat the generations and numbers.

## 2. Generations & snapshot

| Gen | Window | How to recognise it | Baseline (5 Dec 2026) |
|---|---|---|---|
| 1 | Jan 2026 | labels `plan` + `delight`, title `[plan] …`, `## Objective / Context / Approach / Files to Review` | 4 issues, all closed, none by a PR |
| 2 | Mar–Oct 2026 | labels `delight` + `cookie`, sub-issue of a "Delight - Issue Group" parent, `### Current Experience … Success Criteria`, footer with history link | 13 task issues, 6 merged Copilot PRs, 7 expired (not planned); last filed 19 Oct |
| gap | 20 Oct–29 Nov 2026 | `[delight] ` discussions only | 21 discussions, 0 task issues |
| 3 | since 29 Nov 2026 (commit "Publish Delight reports as cookie issues") | title `[delight] …`, labels `delight` + `cookie`, report sections plus `<details>` one-file task checklists, footer with engine, model and AIC | 5 issues, 4 merged Copilot PRs (2–5 files each), median 7 h (3–10 h), 1 open (filed 4 Dec) |

Roll forward by counting new gen-3 issues to today's snapshot. A new generation starts only when `delight.md`'s `safe-outputs` or report template changes (`git log --oneline -- .github/workflows/delight.md`); then add a card and drop the oldest if four would not fit.

## 3. Sources

- Repository: gh-aw (public). Workflow: `.github/workflows/delight.md` and its git history.
- Excluded: "Delight - Issue Group" parent issues (count their sub-issues instead), `[aw] … failed` reports and `[ab-advisor]` issues that mention delight.

## 4. Queries

Gen 3 and the gap come from the shared helper (output shape in `refresh/terminal-stylist.md` step 4): `discussions` is the gap count, `reports`/`fixed`/`medianHoursToMerge` are gen 3.

```bash
node .github/skills/cracktro/refresh/terminal-stylist.mjs 2026-12-05 "[delight] " 2026-11-29 > "$TMPDIR/dl.json"   # END defaults to today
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

1. **GEN and SLIP:** update the gen-3 `ck` string, `out` text and `SLIP` rows (`gh pr view N --json title,files,additions,deletions`); refresh a card's title only with a real issue of that generation.
2. **STATS:** gen-2 merged/total, gap discussions, gen-3 merged/total with the open count (say "all" only when equal), gen-3 median.
3. **Caption, notes and `aria-label`:** update windows, the snapshot date and every number.
4. **`.github/skills/cracktro/slides.md`:** only if the story changes (a new generation); then rebuild the voice (`voice.md`).
5. **`.github/skills/cracktro/content-rules.md`:** update the "Delight slide" Exception bullet only.

## 6. Validation

As in `refresh/terminal-stylist.md` step 6, opening `#delight`; also step through the cards with → and check the final step lights all three, cracks the first gen-3 cookie with its slip, clicking another gen-3 cookie swaps the slip, the cards clear the caption and the legend clears the evidence button; Show evidence opens the `safe-outputs` excerpt.

## 7. Pitfalls

- **Closed ≠ shipped:** gen-1 issues closed as completed without a PR; count only issues closed by a merged PR.
- **Short expiry:** gen-2 and gen-3 issues expire after 2 days; unfixed ones close as not planned.
- **Label drift:** the `cookie` label arrived with gen 2; do not use it alone to find gen-1 issues.
- **Task size ≠ fix size:** gen-3 tasks name one file, but the merged PRs touched 2–5 files; keep that on the slip.
- **Open ≠ failed:** an open cookie is not counted as merged or expired until it closes.

## Story

```json story
{
  "id": "delight",
  "workflows": [
    "delight"
  ],
  "status": "measured",
  "intent": {
    "source": "inferred",
    "provenance": [
      ".github/workflows/delight.md front matter: description, schedule, safe-outputs create-issue (title-prefix \"[delight] \", labels delight + cookie, max 1, expires 2d), evals",
      ".github/workflows/delight.md body: Mission (single-file improvements), Step 5 (1-2 one-file tasks), Step 6 (one issue with report and tasks)",
      ".github/skills/cracktro/refresh/delight.md §2 generation table, including the commit subject \"Publish Delight reports as cookie issues\" (29 Nov 2026)",
      ".github/skills/cracktro/slides.md #delight Summary and Captions",
      "No intent: front matter; creating PR and original prompt not recovered (shallow clone, history query not permitted in this session)"
    ],
    "problem": "(inferred) User-facing text in gh-aw, from docs and CLI help to workflow messages and validation errors, drifts in clarity and tone with no routine review.",
    "outcome": "(inferred) Small, reviewable single-file fixes to user-facing text land in the repository for enterprise users of gh-aw.",
    "mechanism": "A daily Claude run reads pre-sampled docs, workflow messages, one validation file and prebuilt CLI help, then files at most one [delight] issue labelled delight and cookie, expiring in 2 days, which Issue Monster hands to the Copilot coding agent.",
    "beneficiaries": "Enterprise users reading gh-aw docs, help and errors; maintainers, who review small coding-agent pull requests.",
    "success": [
      "Each run identifies specific, actionable UX findings (evals ux-issues-identified, actionable-findings)",
      "Each task changes exactly one file, at most two tasks per run (prompt rule)",
      "Filed tasks are fixed by merged pull requests before they expire (implicit)"
    ],
    "questions": [
      "Do filed tasks get merged rather than expire?",
      "How did the merge rate change across the issue formats Delight used?",
      "How fast do fixes land after the issue is filed?",
      "Do merged fixes stay as small as the one-file rule asks?"
    ],
    "evolution": [
      {
        "when": "2026-01",
        "change": "Broad [plan] issues labelled plan + delight with Objective / Context / Approach / Files to Review sections."
      },
      {
        "when": "2026-03..2026-10",
        "change": "One-file task sub-issues labelled delight + cookie under a Delight issue-group parent, report kept outside the task."
      },
      {
        "when": "2026-10-20..2026-11-29",
        "change": "Reports published as [delight] discussions only; no task issues filed."
      },
      {
        "when": "2026-11-29",
        "change": "One [delight] cookie issue carries the report plus 1-2 one-file task checklists and an engine, model and AIC footer."
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Delight may file at most one [delight] issue per run, labelled delight and cookie, that expires after 2 days.",
      "source": ".github/workflows/delight.md safe-outputs.create-issue"
    },
    {
      "id": "e2",
      "level": "mechanism",
      "claim": "Pre-agent steps randomly sample 2 docs, 2 workflows with messages and 1 validation file; the prompt limits each run to 1-2 tasks that each change one file.",
      "source": ".github/workflows/delight.md pre-agent-steps (shuf) and Step 5"
    },
    {
      "id": "e3",
      "level": "outcome",
      "claim": "Generation 1 broad plan issues all closed, none by a pull request.",
      "value": "0/4",
      "source": "refresh/delight.md §2 baseline (gh issue list --label delight, classified by generation)",
      "window": "2026-01",
      "snapshot": "2026-12-04",
      "uncertainty": "small n; closed as completed without a PR, so a fix made elsewhere is unknown, not excluded"
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "Generation 2 one-file task issues closed by merged Copilot pull requests.",
      "value": "6/13",
      "source": "refresh/delight.md §2 baseline (gh issue list --label delight; gh pr view per closing PR, merged only)",
      "window": "2026-03..2026-10-19",
      "snapshot": "2026-12-04",
      "uncertainty": "small n; sub-issues counted, Delight issue-group parents excluded"
    },
    {
      "id": "e5",
      "level": "outcome",
      "claim": "Generation 2 task issues closed as not planned, without a merged fix.",
      "value": "7/13",
      "source": "refresh/delight.md §2 baseline and §7 Pitfalls (short expiry)",
      "window": "2026-03..2026-10-19",
      "snapshot": "2026-12-04",
      "uncertainty": "the 2-day expiry closes unfixed issues regardless of merit; not planned is not the same as rejected"
    },
    {
      "id": "e6",
      "level": "activity",
      "claim": "Between generations 2 and 3, Delight published discussion reports and filed no task issues.",
      "value": "21 discussions, 0 task issues",
      "source": "node .github/skills/cracktro/refresh/terminal-stylist.mjs 2026-12-05 \"[delight] \" 2026-11-29 (.discussions, .discussionWindow); matches refresh/delight.md §2",
      "window": "2026-10-20..2026-11-29",
      "snapshot": "2026-12-05",
      "uncertainty": "discussion search capped at 100 results; title-prefix filter"
    },
    {
      "id": "e7",
      "level": "outcome",
      "claim": "Generation 3 cookie issues: every closed one was closed by a merged Copilot pull request; one, filed on the window's last day, is still open.",
      "value": "4 of 5 merged, 0 not planned, 1 open",
      "source": "node .github/skills/cracktro/refresh/terminal-stylist.mjs 2026-12-05 \"[delight] \" 2026-11-29 (.reports, .fixed, .notPlanned, .open; issues #82530, #82936, #83404, #83925 fixed, #84360 open)",
      "window": "2026-11-30..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "small n over 5 days; the open issue can still expire unfixed"
    },
    {
      "id": "e8",
      "level": "outcome",
      "claim": "Median time from a generation 3 issue to its merged fix.",
      "value": "7 h (range 3-10 h)",
      "source": "terminal-stylist.mjs .medianHoursToMerge (2026-12-05 run); range from refresh/delight.md §2",
      "window": "2026-11-30..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "n = 4"
    },
    {
      "id": "e9",
      "level": "activity",
      "claim": "The merged generation 3 pull requests each changed 2-5 files, 14 files and +114/-18 lines in total, and two titles bundle two fixes.",
      "value": "2-5 files per PR; 14 files; +114/-18",
      "source": "terminal-stylist.mjs .detail, .filesTouched, .additions, .deletions (2026-12-05 run; PRs #82614, #82937, #83482, #83945)",
      "window": "2026-11-30..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "file counts may include tests or generated files; the one-file rule constrains tasks, not pull requests"
    },
    {
      "id": "e10",
      "level": "activity",
      "claim": "Generation 3 issues assigned to the Copilot coding agent.",
      "value": "4 of 5",
      "source": "terminal-stylist.mjs .copilotAssigned (2026-12-05 run)",
      "window": "2026-11-30..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "the unassigned one is the open issue filed on 2026-12-04"
    }
  ],
  "narrative": {
    "patterns": [
      "evolution",
      "struggle",
      "irony",
      "unfinished"
    ],
    "thesis": "Delight's small, self-contained issue format coincided with the highest observed merge rate: broad plans had 0/4, one-file tasks 6/13 and report-plus-task issues 4/4 closed merged; the windows are not controlled.",
    "structure": "reversal",
    "techniques": [
      "extended-metaphor",
      "juxtaposition",
      "metonymy",
      "specificity"
    ],
    "limits": [
      "Generation 3 is 5 issues over 5 days; one is still open and may expire.",
      "Generation windows differ in length (one month, seven months, five days), so rates are not a controlled comparison.",
      "The 2-day expiry closes unfixed issues as not planned; that is not a maintainer rejection.",
      "Generation 1 issues closed without a PR; whether the problems were fixed elsewhere is unknown.",
      "Tasks are one file, but the merged generation 3 PRs changed 2-5 files each.",
      "No measure of user-facing clarity itself and no run-health data (gh aw extension not installed), so there is no impact entry.",
      "Intent is inferred; the creating prompt and the commit history were not recovered in this session."
    ],
    "beats": [
      {
        "assertion": "Every day a UX reviewer samples a handful of docs, messages, errors and help texts and may file one cookie issue that expires in two days.",
        "evidence": [
          "e1",
          "e2"
        ],
        "visual": "One oven, one tray, one cookie per day; a two-day stale timer ticks beside it."
      },
      {
        "assertion": "Its first issues were broad plans, and none of the 4 closed through a pull request.",
        "evidence": [
          "e3"
        ],
        "visual": "Batch 1: a cookie with an oversized slip spilling out; 0/4 bar in dashed orange, labelled 'closed, no PR'."
      },
      {
        "assertion": "Split into one-file tasks with the report kept elsewhere, 6 of 13 merged and 7 went stale; then 21 reports passed with no tasks at all.",
        "evidence": [
          "e4",
          "e5",
          "e6"
        ],
        "visual": "Batch 2: bare slips without shells beside a separate report; 6 eaten (blue), 7 stale (dashed orange, 'not planned'); then an empty tray marked 21 reports, 0 tasks."
      },
      {
        "assertion": "Since 29 Nov one cookie issue carries the report and its tasks: all 4 closed so far merged, median 7 h, and one is still open.",
        "evidence": [
          "e7",
          "e8",
          "e10"
        ],
        "visual": "Batch 3: whole cookies, the report as the shell and one-file slips inside; 4 blue, 1 outlined 'open'; a 7 h tick on the 48 h stale timer."
      },
      {
        "assertion": "Why it matters: the issues the coding agent finished were small and self-contained, though their merged fixes still touched 2 to 5 files each.",
        "evidence": [
          "e7",
          "e9"
        ],
        "visual": "Cracked batch 3 cookies show the one-file slip next to the real PR file count, an honest footnote to the one-file rule."
      }
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Three generations, three bars",
      "metaphor": "none",
      "mechanics": "Assertion-evidence slide: three issue-template cards (real title, heading skeleton) with merged/total bars, stepped left to right.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 1,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "selected": false
    },
    {
      "stars": 7,
      "name": "Species of the issue",
      "metaphor": "natural selection of issue templates",
      "mechanics": "Templates drawn as species on a phylogeny; the 2-day expiry is the selection pressure and merged PRs are surviving offspring.",
      "scores": {
        "intent": 2,
        "mapping": 1,
        "evidence": 2,
        "surprise": 2,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 3
      },
      "selected": false
    },
    {
      "stars": 9,
      "name": "Three batches of fortune cookies",
      "metaphor": "fortune cookie bakery",
      "mechanics": "A daily oven bakes one cookie per run; each batch is an issue generation; a slip is a task, the shell is the report, a cookie eaten is a merged fix, a stale cookie is an expired issue; the last step lets the audience crack any cookie to read its real slip.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 3,
        "surprise": 3,
        "comprehension": 2,
        "originality": 3,
        "feasibility": 3
      },
      "selected": true,
      "rationale": "It beats the 5-star cards (runner-up) on surprise and originality while keeping the same bars inside the cookies, and it maps Delight's own cookie label, one-per-day cap, 2-day staleness and the slip-inside-shell format; natural selection implied an unproven causal pressure."
    },
    {
      "stars": 11,
      "name": "Blind tasting panel",
      "metaphor": "blind tasting panel",
      "mechanics": "An exhibit where visitors read anonymised issue bodies from each generation, predict which got merged, then see the real outcomes and their own hit rate.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 2,
        "surprise": 3,
        "comprehension": 2,
        "originality": 3,
        "feasibility": 1
      },
      "selected": false
    }
  ],
  "metaphor": {
    "world": "fortune cookie bakery",
    "mapping": [
      {
        "source": "daily schedule and create-issue max 1",
        "target": "one cookie baked per day"
      },
      {
        "source": "random file sampling (shuf) before the agent runs",
        "target": "the baker picks a few ingredients at random for each batch"
      },
      {
        "source": "a one-file task",
        "target": "the fortune slip"
      },
      {
        "source": "the UX report",
        "target": "the shell; in generation 2 slips were sold without shells, in generation 3 the shell holds them"
      },
      {
        "source": "cookie label and Issue Monster assignment to Copilot",
        "target": "the cookie handed to the customer who cracks it"
      },
      {
        "source": "issue closed by a merged PR",
        "target": "a cookie eaten: the slip was acted on"
      },
      {
        "source": "2-day expiry closing the issue as not planned",
        "target": "a stale cookie thrown out unopened"
      }
    ],
    "mechanics": [
      "composition: three trays left to right, one per generation, each tray's cookies are its real issues",
      "visualization: each cookie is one issue; solid blue = closed by a merged PR, dashed orange = closed without one, outline = still open, so tray counts are the merged/total bars",
      "revelation: each step bakes the next batch and its stale timer runs out, revealing which cookies went stale",
      "interaction: after the last step, clicking a cookie cracks it to show its real title, heading skeleton and PR file count",
      "evidence: the Show evidence button opens the safe-outputs block (cookie label, max 1, expires 2d)"
    ]
  },
  "layout": "Side-by-side race / strike-out: before/after small multiples, three generation trays stepped left to right with a closing footnote",
  "interaction": "Crack any cookie to read its real issue title, heading skeleton and outcome; Show evidence opens delight.md safe-outputs.",
  "band": {
    "id": "continuous-improvement",
    "role": "The improver whose lesson is about the hand-off itself: how small and self-contained a filed task must be before a coding agent finishes it."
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
      "delight": 3,
      "visual": 3,
      "originality": 2,
      "honesty": 3,
      "coherence": 2
    },
    "notes": "Reviewed on .stage captures of the shipped slide (5 Dec snapshot). Mechanism 3: the legend names the hand-off (1 cookie a day, Issue Monster hands it to Copilot) and the Show evidence panel shows expires: 2d, cookie and max: 1. Grounding 3: one cookie per real issue (4, 13, 5) with the open fifth issue drawn as an uncracked outline; stats read 6/13, 21, 4/5 and 7 h. Delight and visual 3: cookies crack after each batch lands; the last step cracks the first gen-3 cookie and its paper slip shows the real PR title, hours to merge and +/- lines; any gen-3 cookie is clickable; blue cracked vs dashed orange vs grey outline gives a non-colour cue. Honesty 3: caption gives windows and snapshot; slips say task: one file but fix: N files; notes keep small n, expiry is not rejection, and that sequence is not causation. Metaphor 2: slips stay literal so fortunes do not imply vagueness. Originality 2: Terminal Stylist shares the generation 3 cookie shape. Coherence 2: no deck.json to check the band arc. History, activity and crew helpers considered and rejected: issue-level cookies already carry the counts, and daily run data for an activity grid is not in the ledger.",
    "tests": {
      "removal": "Without cookies the story stays: 0/4, 6/13 and 4 of 4 closed (1 still open) merged across three dated issue formats, with expiry and small-n caveats. Pass.",
      "substitution": "Partial: the cookie world fits any cookie-labelled workflow (Terminal Stylist shares the generation 3 format), but the three batches, slips without shells in generation 2 and the 2-day staleness are Delight's own history. Pass with that caveat; drop the concept if Terminal Stylist adopts it.",
      "causality": "Thesis and beats use 'as', 'since' and 'after' for sequence only; no because, led to, prevented or saved; the ledger has no impact entry, so no causal claim is made. Pass."
    }
  },
  "reconsider": [
    "A generation 3 issue closes as not planned or without a merged PR.",
    "Generation 3 median issue-to-merge exceeds 48 h, the expiry window.",
    "delight.md safe-outputs or its report template changes (a new generation starts).",
    "Generation 3 reaches 13 closed issues with fewer than 7 merged, at or below generation 2's rate."
  ]
}
```
