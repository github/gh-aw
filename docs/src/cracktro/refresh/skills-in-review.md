---
name: cracktro-refresh-skills-in-review
description: Recompute the measured data on the cracktro "Skills in review" slide and update deck.js.
---

# Refresh "Skills in review"

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck.js` whole; `grep -n`, then `view_range`.

## Workflows mined

| Workflow file | Repo | Role in the slide | Signal mined |
|---|---|---|---|
| `.github/workflows/mattpocock-skills-reviewer.md` | `$REPO` | skills reviewer on ready for review | reviews with footer `🧠 *Reviewed using Matt Pocock`; inline comments tagged `**[/skill]**` |
| same workflow, run artifacts | `$REPO` | footnote + OTel evidence drill-in | `skill.*` events in `usage/aw_session.jsonl` (the unified session that `send_otlp_session_logs.cjs` exports as OTLP logs, attribute `gh-aw.session.event_type`) |

## 1. Slide

- Marker: `// Skills in review:` (`grep -n "// Skills in review:" docs/public/cracktro/deck.js`). CSS prefix `sir-`. Group `engineering`. `#skills-in-review` in `slides.md` (no Notes: fully measured).
- Shape: outcome bars on one scale of all tagged comments, stepped in three presses: every-comment track →
  outcome rows → the union (`any of these`) with a big count-up percentage (the Peak) → the dashed rest and
  the tag-not-telemetry footnote. The title states the union share (`letters("46%", "l-grad")`).
- Data lives inside that block only:
  1. `TOT` (reviews, comments, % of PRs reviewed): kicker and the `tot` evidence drill-in.
  2. `NEXT`: `[label, comments, sub-row]`; rows overlap, the last row is their union (`acted`). Percentages,
     the rest (`N - ANY`) and the title share are computed from it; the title literal `46%` is not.
  3. `OTEL` (event counts, evidence drill-in only) and `SESS` (run sessions) feed `FOOT`.
  4. `CAP`: `MEASURED · gh-aw PRs created 4 May – 15 Nov 2026 (196 days) · snapshot 16 Nov 2026 · ...`.
  5. `notes:` string starting `"What:`: repeats every number and date.
  6. `ROWS` (bar tops/heights) and `EVAT` (evidence button positions) are layout, not data.
- Not on the slide (JSON only, kept for refresh notes): `bySkill`, `weekly`, review states, `monthly`,
  milestones.
- Elsewhere: the `content-rules.md` Exception bullet "the Skills in review slide (`sir-` classes)", the
  `#skills-in-review` heading, Summary and Captions (all name the union share), and the Story block below.

## 2. Window & snapshot

- PRs **created** from 2026-05-04 (workflow added) to yesterday UTC, inclusive; snapshot = run day.
- Baseline: 2026-05-04 → 2026-11-15, snapshot 2026-11-16 (196 days, 29 weeks; the last week is partial).
- OTel footnote and drill-in: the most recent ~10 days of reviewer runs (baseline 6–15 Nov 2026), and only runs after skill events existed (12 Oct 2026) and OTLP session logs (3 Nov 2026).

## 3. Sources

- Comments: review threads whose first comment belongs to a footer review (or a `github-actions` comment with a skill tag). Skill = first `**[/name]**` in the body.
- Outcomes per thread: `isResolved`, `isOutdated` (code changed after), replies (`totalCount > 1`), replies by a login matching `/copilot/i`.
- Milestones (Story `intent.evolution` only): `git log --follow --format='%ad %s' --date=short -- .github/workflows/mattpocock-skills-reviewer.md`, plus gh-aw features (`skills:` front matter 30 Jun, skill events 12 Oct, OTLP session logs 3 Nov, `git log -S`).

## 4. Queries

PRs and comments (read-only, `gh auth status` OK; ~10 min over six months):

```bash
node docs/src/cracktro/refresh/skills-in-review.mjs 2026-05-04 END > /tmp/sir.json
# RAW=/tmp/sir-raw.json also dumps one row per comment {pr, skill, at, resolved, outdated, replies}
```

| JSON | Baseline | Slide |
|---|---|---|
| `prsScanned` / `reviewedPRs` | 11961 / 3877 | `TOT[2]` 32%, label `of 11,961` |
| `reviews.total` (`APPROVED`/`CHANGES_REQUESTED`/`COMMENTED`/`DISMISSED`) | 3954 (847/492/1969/646) | `TOT[0]`; states not on slide |
| `comments` / `medianPerPR` (`commentedPRs`, `maxPerPR`) | 7696 / 2 (2707, 14) | `TOT[1]`, scale `N` |
| `bySkill` | tdd 3220, codebase-design 1370, diagnosing-bugs 1168, grill-with-docs 694, zoom-out 475, diagnose 458, improve-codebase-architecture 262, rest 49 | not on slide (`tag` drill-in lists the tags) |
| `weekly` (per skill, week index from START) | 29 weeks | not on slide |
| `replied` / `copilotReplied` / `outdated` / `resolved` / `acted` | 2423 / 1956 / 2071 / 1081 / 3540 (46% of 7,696) | `NEXT`; title `46%` |
| `monthly` | Sep 306 comments (trough) | notes only |

OTel skill events (downloads artifacts; stops at the local storage limit, ~430 runs):

```bash
. docs/src/cracktro/refresh/repo.sh   # sets $REPO from context
gh aw logs mattpocock-skills-reviewer --repo "$REPO" --start-date S --end-date E -c 600 --json -o /tmp/sirlogs/out > /tmp/sirlogs/runs.json
cd /tmp/sirlogs/out
ls -d run-*/usage/aw_session.jsonl | wc -l                                   # run sessions (419)
grep -l '"type":"skill.inventory"' run-*/usage/aw_session.jsonl | wc -l     # 418
grep -h '"type":"skill.conflict"' run-*/usage/aw_session.jsonl | wc -l      # 2 (reporting, scope_collision)
grep -h '"type":"skill.invoked"' run-*/usage/aw_session.jsonl | wc -l       # 1
```

Use the actual run dates (`run.json` `createdAt`) for the window text, not the requested range.

## 5. Update steps

1. Run both queries; keep `/tmp/sir.json` and the grep counts.
2. Update `TOT`, `NEXT`, `OTEL`, `SESS` and the OTel window in the `otel` evidence config.
3. Recompute the union share `round(acted / comments × 100)`; update the title literal, the slides.md heading,
   Summary and Captions, and the Story block's thesis and `e4`. If any single outcome row overtakes the union
   or the share moves by more than 5 points, reopen the narrative (Story `reconsider`).
4. Update `CAP` dates and day count, every number in `notes` and `SAY`, and the content-rules.md Exception bullet.

## 6. Validation

```bash
node --check docs/public/cracktro/deck.js
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # async
# browser canvas: http://127.0.0.1:4329/cracktro/?motion=1#skills-in-review, press → three times, screenshot each step
grep -nE '\b[0-9a-f]{40}\b|https?://' docs/public/cracktro/deck.js | grep -v 'introduction/overview\|agentics-beyond-code\|api.github.com/repositories/\|www.w3.org/2000/svg'   # must be empty
cd docs && npx playwright test tests/talk.spec.ts                       # if node_modules exists
```

- In the canvas, check every `.sir-svg text` bbox stays inside the 1700×680 SVG, row labels do not overlap
  the bars' value labels, and the big number and the evidence buttons do not cover a bar label.
- No PR numbers, logins or URLs on the slide or in notes. Stop the preview server afterwards.

## 7. Pitfalls

- Safe outputs escape brackets: tags appear as `**\[/tdd\]**`; the script's regex accepts both forms.
- Outcome rows overlap (a thread can be replied, outdated and resolved); only `acted` is a share of the whole. Never draw them as a funnel or stack them.
- `replied` counts any reply, Copilot included; never label it "author replied". An outdated thread means the code changed after the comment, not that the comment was fixed: say "saw", never "led to".
- Skill names changed on 29–30 Jun (`diagnose` → `diagnosing-bugs`, `zoom-out` → `codebase-design`); in `bySkill`, keep retired tags separate, don't merge them.
- `skill.invoked` and the usage-activity skill counts only fire for the CLI `skill` tool; this agent mostly reads `SKILL.md` with bash, so the comment tag is the usage signal. Don't present `skill.invoked` as usage.
- The September trough (16–91 comments/week, 31 Aug–27 Sep) has no workflow commit that explains it; don't invent a cause.
- Search caps at 1,000 results per query; the script searches 3-day windows (max ~250 PRs each). If a window nears 1,000, shrink it.
- Threads fetch the first 5 comments; `totalCount` still counts all replies, but the Copilot-reply check only sees the first four replies.
- The reviewer can post more than one review per PR (re-review on ready for review); reviews > PRs is expected.
- Link the slide by its stable id `#skills-in-review` and find it in `deck.js` by its marker.

## Story

```json story
{
  "id": "skills-in-review",
  "workflows": [
    "mattpocock-skills-reviewer"
  ],
  "status": "measured",
  "intent": {
    "source": "inferred",
    "provenance": [
      ".github/workflows/mattpocock-skills-reviewer.md front matter, footer and inline-comment rules (lines 60-66, 252-258)",
      "docs/src/cracktro/refresh/skills-in-review.md baseline (window 2026-05-04..2026-11-15, snapshot 2026-11-16)",
      "Coordinator brief for the Story Rank remake (incoming question from #skills)"
    ],
    "problem": "Inferred: pull requests need targeted engineering review, and a reviewer driven by installed skills is only trustworthy if its comments can be traced to the guidance that produced them and followed to what happened next.",
    "outcome": "Each skill-tagged inline comment draws a visible response on the thread: a reply, a code change or a resolved thread.",
    "mechanism": "On ready for review, the agent loads pinned engineering skills, submits one review with a footer, and leaves inline comments that start with a [/skill] tag and end with '@copilot please address this.'",
    "beneficiaries": "Pull-request authors, maintainers who merge, and the Copilot coding agent that receives the ask.",
    "success": [
      "Comments are traceable to the skill that produced them (explicit: tag rule)",
      "Comments draw a reply or change on the thread (implicit: '@copilot please address this.')"
    ],
    "questions": [
      "What share of skill-tagged comments saw any visible response?",
      "Which kind of response: reply, Copilot reply, code change, resolve?",
      "Can session telemetry replace the tag as the usage signal?"
    ],
    "evolution": [
      {
        "when": "2026-05-04",
        "change": "Workflow added."
      },
      {
        "when": "2026-06-29..2026-06-30",
        "change": "Skills renamed upstream and pinned through skills: front matter."
      },
      {
        "when": "2026-10-12..2026-11-03",
        "change": "Skill events and OTLP session logs exported for every run."
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Each inline comment starts with its skill tag and ends by asking @copilot to address it; each review carries the footer used to count reviews.",
      "source": ".github/workflows/mattpocock-skills-reviewer.md lines 60-66 and 252-258"
    },
    {
      "id": "e2",
      "level": "activity",
      "claim": "3,954 reviews on 3,877 pull requests (32% of 11,961 new ones) left 7,696 skill-tagged inline comments.",
      "value": "7696",
      "source": "node docs/src/cracktro/refresh/skills-in-review.mjs 2026-05-04 2026-11-15 (prsScanned, reviewedPRs, reviews.total, comments)",
      "window": "2026-05-04..2026-11-15",
      "snapshot": "2026-11-16"
    },
    {
      "id": "e3",
      "level": "outcome",
      "claim": "Of 7,696 comments: 2,423 (31%) got a reply, 1,956 (25%) a reply from Copilot, 2,071 (27%) saw the code change after (thread outdated), 1,081 (14%) were resolved.",
      "value": "31% / 25% / 27% / 14%",
      "source": "skills-in-review.mjs replied, copilotReplied, outdated, resolved",
      "window": "2026-05-04..2026-11-15",
      "snapshot": "2026-11-16",
      "uncertainty": "Categories overlap. 'Replied' is any reply (Copilot included); the Copilot check matches /copilot/i in the first four replies only. An outdated thread means the code changed under the comment, not that the comment was fixed."
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "3,540 of 7,696 comments (46%) saw at least one of reply, code change or resolve; 4,156 (54%) show nothing visible on the thread.",
      "value": "46%",
      "source": "skills-in-review.mjs acted (isResolved || isOutdated || totalCount > 1); 7,696 - 3,540",
      "window": "2026-05-04..2026-11-15",
      "snapshot": "2026-11-16",
      "uncertainty": "No visible response is not proof the comment was ignored: authors can act elsewhere in the PR or close it.",
      "derived_from": [
        "e3"
      ]
    },
    {
      "id": "e5",
      "level": "activity",
      "claim": "In 419 reviewer run sessions, skill.inventory was logged 418 times, skill.conflict 2 and skill.invoked once: the agent reads skill files with bash, so the comment tag, not telemetry, is the usage signal.",
      "value": "1 of 419",
      "source": "gh aw logs mattpocock-skills-reviewer, usage/aw_session.jsonl greps (refresh md §4)",
      "window": "2026-11-06..2026-11-15",
      "snapshot": "2026-11-16"
    }
  ],
  "narrative": {
    "patterns": [
      "accumulation",
      "unfinished"
    ],
    "thesis": "46% of the reviewer's 7,696 skill-tagged comments saw a reply, a code change or a resolve; the tag is what makes that countable.",
    "structure": "tension",
    "techniques": [
      "specificity",
      "juxtaposition"
    ],
    "limits": [
      "Outcome rows overlap; only the union (46%) is a share of the whole (e3, e4).",
      "Code changed after a comment is not proof it fixed the comment (e3).",
      "Silence on the thread is not proof the comment was ignored (e4).",
      "Telemetry under-counts skill use: skill.invoked fired once in 419 sessions (e5)."
    ],
    "beats": [
      {
        "assertion": "Every comment names its skill and asks @copilot to address it, so 7,696 comments sit on one scale.",
        "evidence": [
          "e1",
          "e2"
        ],
        "visual": "Full grey track labelled 7,696 · 100% beside a sample comment chip; a dashed half line."
      },
      {
        "assertion": "Replies, code changes and resolves each reach a minority of comments.",
        "evidence": [
          "e3"
        ],
        "visual": "Four grey outcome bars grow on the same scale with direct labels 31%, 25%, 27%, 14%."
      },
      {
        "assertion": "Together 46% saw at least one visible response.",
        "evidence": [
          "e4"
        ],
        "visual": "Peak: the purple union bar and a big 46% count-up; the earlier rows dim; an overlap note."
      },
      {
        "assertion": "The other 54% show nothing visible, and the tag, not telemetry, is the signal.",
        "evidence": [
          "e4",
          "e5"
        ],
        "visual": "Release: a dashed outline fills the rest of the peak row (54% · 4,156); footnote: skill.invoked fired in 1 of 419 run sessions."
      }
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Outcome bars to the union",
      "metaphor": "none",
      "mechanics": "Bars on one 7,696-comment scale: each outcome, then the purple union and a big 46%, then the dashed 54% rest.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 2,
        "comprehension": 3,
        "originality": 2,
        "feasibility": 3
      },
      "visual": {
        "techniques": [
          "bar-chart",
          "big-number"
        ],
        "composition": "single",
        "animation": "progressive-reveal",
        "scores": {
          "perception": 3,
          "accuracy": 3,
          "memorability": 2,
          "accessibility": 3,
          "originality": 2,
          "performance": 3
        }
      },
      "selected": true,
      "rationale": "Length on a shared zero-based scale fits part-to-whole and comparison, keeps the overlapping rows honest, and lands one Peak (the union). It beat the waffle, which can show only the union, and the funnel, which would falsely nest overlapping outcomes."
    },
    {
      "stars": 7,
      "name": "Hundred-comment waffle",
      "metaphor": "tally board",
      "mechanics": "100 squares, each 1% of comments; 46 fill purple, 54 stay hollow.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 2,
        "surprise": 2,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "visual": {
        "techniques": [
          "unit-chart"
        ],
        "composition": "single",
        "animation": "progressive-reveal",
        "scores": {
          "perception": 2,
          "accuracy": 2,
          "memorability": 2,
          "accessibility": 2,
          "originality": 1,
          "performance": 3
        }
      },
      "selected": false
    },
    {
      "stars": 7,
      "name": "Outcome funnel",
      "metaphor": "sieve",
      "mechanics": "comments → replied → code changed → resolved as narrowing stages.",
      "scores": {
        "intent": 2,
        "mapping": 0,
        "evidence": 2,
        "surprise": 1,
        "comprehension": 3,
        "originality": 2,
        "feasibility": 3
      },
      "visual": {
        "techniques": [
          "funnel"
        ],
        "composition": "sequential",
        "animation": "staged-transition",
        "scores": {
          "perception": 2,
          "accuracy": 0,
          "memorability": 2,
          "accessibility": 2,
          "originality": 2,
          "performance": 3
        }
      },
      "selected": false
    },
    {
      "stars": 9,
      "name": "Guess the skill",
      "metaphor": "prediction game",
      "mechanics": "Small multiples of a dot plot: outcome share per skill tag; the audience predicts which skill draws most responses before the reveal.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 0,
        "surprise": 3,
        "comprehension": 2,
        "originality": 3,
        "feasibility": 2
      },
      "visual": {
        "techniques": [
          "dot-plot",
          "small-multiples"
        ],
        "composition": "juxtaposed",
        "animation": "staged-transition",
        "scores": {
          "perception": 3,
          "accuracy": 1,
          "memorability": 3,
          "accessibility": 2,
          "originality": 3,
          "performance": 3
        }
      },
      "selected": false
    }
  ],
  "visualization": {
    "takeaway": "46% of 7,696 skill-tagged review comments saw a reply, a code change or a resolve.",
    "audience": "developers new to agentic workflows who know pull requests",
    "data": "one count (7,696 comments) and five overlapping outcome counts, one window; the union is the only part-to-whole share",
    "intent": [
      "part-to-whole",
      "comparison"
    ],
    "patterns": [
      "reveal",
      "accumulation"
    ],
    "inventory": "#skills uses a timeline plus trace wire, #delivered-is-not-adopted a sankey, #instructions-janitor a threshold chart, #the-grader-catalog a unit-chart; bar-chart and big-number appear in #index-and-search but not adjacent in the band. Continuity: picks up the skill-tagged comment from #skills."
  },
  "metaphor": {
    "world": "none",
    "mapping": [],
    "mechanics": []
  },
  "layout": "Measured chart that animates into evidence: finding title over one bar chart on a shared 7,696-comment scale, a big 46% at the Peak and a sample comment chip",
  "interaction": "None beyond three in-slide steps; Show evidence buttons open the comment count, the skill tag rule, the outcome GraphQL fields and the OTel event counts.",
  "band": {
    "id": "agentic-engineering",
    "role": "Measured payoff after #skills: the skill tag makes the reviewer countable where work is judged; hands off to keeping the files agents read readable (#instructions-janitor)."
  },
  "reconsider": [
    "The union share moves by more than 5 points on refresh, or any outcome row overtakes the union.",
    "Per-skill outcome counts become available in the snapshot (would enable the prediction concept).",
    "skill.invoked becomes a reliable usage signal (agent switches to the skill tool)."
  ],
  "review": {
    "stage": "plan",
    "reviewer": "self",
    "scores": {
      "intent": 3,
      "mechanism": 2,
      "grounding": 3,
      "significance": 2,
      "metaphor": 2,
      "delight": 2,
      "visual": 2,
      "originality": 2,
      "honesty": 3,
      "coherence": 2
    },
    "notes": "Plan-stage self-review by the producing session. Mechanism 2: the trigger (ready for review) lives on #skills; this slide shows the comment shape and outputs. Metaphor 2: plain assertion-evidence slide by design. Visual capped at 2 at plan stage. Coherence scored against band.role (no deck.json). Audience fit: plain words, one chart, no unexplained jargon beyond 'resolve' and 'thread'.",
    "tests": {
      "removal": "No metaphor; the measured bars carry the thesis alone. Pass.",
      "substitution": "The comment chip, the @copilot ask and the tag-over-telemetry footnote are specific to this reviewer. Pass.",
      "causality": "Title and captions say 'saw' and 'after', not 'led to' or 'fixed'; notes state code changed is not proof of a fix and silence is not proof of being ignored. Pass.",
      "diversity": "Neighbours use a timeline plus trace wire (#skills) and a threshold chart (#instructions-janitor); a bar chart with big number is not repeated next door. The funnel suggestion was rejected because the outcomes overlap. Pass.",
      "encoding": "Length from a common zero baseline on one 7,696 scale; n, window and snapshot in the caption; overlap labelled; one accent hue on the Peak only; animation reveals rows in story order and ends on a readable still. Pass."
    }
  }
}
```
