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
| same workflow, run artifacts | `$REPO` | OTel panel | `skill.*` events in `usage/aw_session.jsonl` (the unified session that `send_otlp_session_logs.cjs` exports as OTLP logs, attribute `gh-aw.session.event_type`) |

## 1. Slide

- Marker: `// Skills in review:` (`grep -n "// Skills in review:" docs/public/cracktro/deck.js`). CSS prefix `sir-`. Group `engineering`. `#skills-in-review` in `slides.md` (no Notes: fully measured).
- Data lives inside that block only:
  1. `TAGS`: `[tag, colour, comments, retired]`; order is the stacking order of `WEEKS`. Only `TAGS[0]` (top tag) is shown, in the context card.
  2. `WEEKS`: one row per week starting on the window start (Monday 4 May), values in `TAGS` order (`other` = everything else); the context sparkline shows weekly totals.
  3. `N`, `ACTED`, `COPILOT` and `NEXT` (`[label, comments]` for any reply, code changed after, thread resolved): the unit chart and signal bars. Percentages are `Math.round(n / N * 100)`.
  4. `PIN` (pinned-skills milestone, days after 4 May), `TOT` (reviews, reviewed PRs, new PRs), `OTEL` (run sessions, `skill.invoked` count).
  5. The caption `MEASURED · 7,696 inline comments in 3,954 reviews on 3,877 of 11,961 gh-aw PRs created 4 May – 15 Nov 2026 · snapshot 16 Nov 2026`.
  6. `notes:` string starting `"What: Measured outcomes`, the `ARIA` step texts and the `#skills-in-review` Captions/Summary in `slides.md`: repeat the numbers.
- Elsewhere: the `content-rules.md` Exception bullet "the Skills in review slide (`sir-` classes)".

## 2. Window & snapshot

- PRs **created** from 2026-05-04 (workflow added) to yesterday UTC, inclusive; snapshot = run day.
- Baseline: 2026-05-04 → 2026-11-15, snapshot 2026-11-16 (196 days, 29 weeks; the last week is partial).
- OTel panel: the most recent ~10 days of reviewer runs (baseline 6–15 Nov 2026), and only runs after skill events existed (12 Oct 2026) and OTLP session logs (3 Nov 2026).

## 3. Sources

- Comments: review threads whose first comment belongs to a footer review (or a `github-actions` comment with a skill tag). Skill = first `**[/name]**` in the body.
- Outcomes per thread: `isResolved`, `isOutdated` (code changed after), replies (`totalCount > 1`), replies by a login matching `/copilot/i`.
- Milestones: `git log --follow --format='%ad %s' --date=short -- .github/workflows/mattpocock-skills-reviewer.md`, plus gh-aw features (`skills:` front matter 30 Jun, skill events 12 Oct, OTLP session logs 3 Nov, `git log -S`).

## 4. Queries

PRs and comments (read-only, `gh auth status` OK; ~10 min over six months):

```bash
node docs/src/cracktro/refresh/skills-in-review.mjs 2026-05-04 END > /tmp/sir.json
# RAW=/tmp/sir-raw.json also dumps one row per comment {pr, skill, at, resolved, outdated, replies}
```

| JSON | Baseline | Slide |
|---|---|---|
| `prsScanned` / `reviewedPRs` | 11961 / 3877 | `TOT[2]`, `TOT[1]` |
| `reviews.total` (`APPROVED`/`CHANGES_REQUESTED`/`COMMENTED`/`DISMISSED`) | 3954 (847/492/1969/646) | `TOT[0]` (verdict split not shown) |
| `comments` / `medianPerPR` (`commentedPRs`, `maxPerPR`) | 7696 / 2 (2707, 14) | `N` |
| `bySkill` | tdd 3220, codebase-design 1370, diagnosing-bugs 1168, grill-with-docs 694, zoom-out 475, diagnose 458, improve-codebase-architecture 262, rest 49 | `TAGS` |
| `weekly` (per skill, week index from START) | 29 weeks | `WEEKS` (transpose into `TAGS` order) |
| `replied` / `copilotReplied` / `outdated` / `resolved` / `acted` | 2423 / 1956 / 2071 / 1081 / 3540 | `NEXT`, `COPILOT`, `ACTED` (any reply includes Copilot replies) |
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
2. Update `TAGS` counts, `WEEKS` (append weeks; keep `TAGS` order; fold new or rare tags into `other`), `N`, `ACTED`, `COPILOT`, `NEXT`, `TOT` and `OTEL`. If `ACTED / N` leaves 40–55%, reword the heading ("Nearly half").
3. If the window grows past ~30 weeks, the sparkline keeps its width (`STEP` is `CW / WEEKS.length`); add a `MONTHS` entry and check labels still fit.
4. Keep `PIN` as the only milestone unless a dated, verified change explains a visible shift.
5. Update the caption dates, every number in `notes`, `ARIA`, the slides.md Summary and Captions, and the content-rules.md Exception bullet.

## 6. Validation

```bash
node --check docs/public/cracktro/deck.js
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # async
# browser canvas: http://127.0.0.1:4329/cracktro/#skills-in-review, wait ~5 s for the sweep, screenshot .sir-svg
grep -nE '\b[0-9a-f]{40}\b|https?://' docs/public/cracktro/deck.js | grep -v 'introduction/overview\|agentics-beyond-code\|api.github.com/repositories/\|www.w3.org/2000/svg'   # must be empty
cd docs && npx playwright test tests/talk.spec.ts                       # if node_modules exists
```

- In the canvas, step through all four steps and check every `.sir-svg text` bbox stays inside its `.sir-card` (8 px margin).
- No PR numbers, logins or URLs on the slide or in notes. Stop the preview server afterwards.

## 7. Pitfalls

- Safe outputs escape brackets: tags appear as `**\[/tdd\]**`; the script's regex accepts both forms.
- Skill names changed on 29–30 Jun (`diagnose` → `diagnosing-bugs`, `zoom-out` → `codebase-design`); keep retired tags dimmed, don't merge them.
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
    "source": "prompt",
    "provenance": [
      ".github/workflows/mattpocock-skills-reviewer.md prompt: tag each inline comment with its skill and end with '@copilot please address this.'"
    ],
    "problem": "Pull requests marked ready for review need targeted engineering feedback that someone then acts on.",
    "outcome": "Skill-tagged review comments lead to replies, code changes or resolved threads.",
    "mechanism": "On ready for review, the agent applies pinned engineering skills and posts up to 10 inline comments, each prefixed with its skill tag and asking @copilot to address it, plus one overall review.",
    "beneficiaries": "Pull request authors and maintainers of gh-aw.",
    "success": [
      "A large share of comments get a visible follow-up (implicit)",
      "Comments are attributable to the skill that produced them (implicit)"
    ],
    "questions": [
      "Did those skill comments matter?",
      "Which follow-up signals appear, and how often?"
    ],
    "evolution": [
      {
        "when": "2026-06-30",
        "change": "skills pinned in skills: front matter; upstream skills renamed"
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Every inline comment starts with its skill tag and asks @copilot to address it.",
      "source": ".github/workflows/mattpocock-skills-reviewer.md lines 252-258"
    },
    {
      "id": "e2",
      "level": "activity",
      "claim": "7,696 skill-tagged inline comments in 3,954 reviews on 3,877 of 11,961 gh-aw PRs.",
      "value": "7,696",
      "source": "docs/src/cracktro/refresh/skills-in-review.mjs over GitHub review threads",
      "window": "PRs created 4 May – 15 Nov 2026",
      "snapshot": "16 Nov 2026"
    },
    {
      "id": "e3",
      "level": "outcome",
      "claim": "31% of comments got any reply (2,423); 25% had a Copilot reply (1,956); code changed after 27% (2,071); 14% resolved (1,081).",
      "value": "31/25/27/14%",
      "source": "review thread isResolved, isOutdated and comment totalCount",
      "window": "PRs created 4 May – 15 Nov 2026",
      "snapshot": "16 Nov 2026",
      "uncertainty": "Copilot-reply check sees only the first four replies; outdated means the line changed after, not that the comment caused it"
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "46% of comments (3,540 of 7,696) got at least one follow-up: a reply, a code change after, or a resolved thread.",
      "value": "46%",
      "source": "union of e3 signals per thread",
      "window": "PRs created 4 May – 15 Nov 2026",
      "snapshot": "16 Nov 2026",
      "uncertainty": "signals overlap; no attribution of code changes to comments"
    },
    {
      "id": "e5",
      "level": "context",
      "claim": "skill.invoked fired in 1 of 419 reviewer run sessions because the agent reads skill files with bash; the comment tag is the usage signal. /tdd leads with 3,220 comments.",
      "value": "1/419",
      "source": "usage/aw_session.jsonl in run artifacts; refresh script bySkill",
      "window": "runs 6–15 Nov 2026; comments 4 May – 15 Nov 2026",
      "snapshot": "16 Nov 2026"
    }
  ],
  "narrative": {
    "patterns": [
      "discovery",
      "trade-off"
    ],
    "thesis": "Nearly half (46%) of the skills reviewer's 7,696 skill-tagged comments got a reply, a code change after or a resolved thread; most replies are Copilot answering the comment's own request.",
    "structure": "recognition",
    "techniques": [
      "specificity",
      "juxtaposition"
    ],
    "beats": [
      {
        "assertion": "The reviewer left 7,696 skill-tagged comments: did they matter?",
        "evidence": [
          "e1",
          "e2"
        ],
        "visual": "100 neutral squares, one per percent of comments"
      },
      {
        "assertion": "Three overlapping signals: 31% replied (25% Copilot), 27% code changed after, 14% resolved.",
        "evidence": [
          "e3"
        ],
        "visual": "three aligned bars on one 0–100% scale with a Copilot inner segment"
      },
      {
        "assertion": "Peak: 46% got at least one follow-up.",
        "evidence": [
          "e4"
        ],
        "visual": "46 squares light up; accent union bar"
      },
      {
        "assertion": "Each comment carries its skill tag; skill.invoked fired in only 1 of 419 runs.",
        "evidence": [
          "e5"
        ],
        "visual": "muted weekly sparkline with the pin milestone and the 1 of 419 note"
      }
    ],
    "limits": [
      "code changed after is not proof the comment caused it",
      "most replies come from Copilot, which every comment invites",
      "no quality judgement of the follow-ups"
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Signal bars",
      "metaphor": "none",
      "mechanics": "aligned bars for each signal and the union, revealed one by one",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 1,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "visual": {
        "techniques": [
          "bar-chart"
        ],
        "composition": "single",
        "animation": "progressive-reveal",
        "scores": {
          "perception": 3,
          "accuracy": 3,
          "memorability": 1,
          "accessibility": 3,
          "originality": 1,
          "performance": 3
        }
      }
    },
    {
      "stars": 7,
      "name": "Hundred squares",
      "metaphor": "none",
      "mechanics": "a 100-square unit chart of comments beside aligned signal bars; at the Peak 46 squares light up, then muted weekly context",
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
          "unit-chart",
          "bar-chart",
          "sparkline"
        ],
        "composition": "sequential",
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
      "rationale": "Countable squares make 'nearly half' tangible while the bars keep exact, overlapping shares honest; the plain bars are clearer but forgettable."
    },
    {
      "stars": 9,
      "name": "Comment funnel",
      "metaphor": "none",
      "mechanics": "a funnel from comments to replied to code changed to resolved",
      "scores": {
        "intent": 2,
        "mapping": 1,
        "evidence": 1,
        "surprise": 2,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 3
      },
      "visual": {
        "techniques": [
          "funnel"
        ],
        "composition": "single",
        "animation": "staged-transition",
        "scores": {
          "perception": 2,
          "accuracy": 1,
          "memorability": 2,
          "accessibility": 2,
          "originality": 2,
          "performance": 3
        }
      }
    }
  ],
  "metaphor": {
    "world": "none",
    "mapping": [],
    "mechanics": []
  },
  "layout": "Drillable unit chart by question",
  "interaction": "Next reveals signals, the Peak and context; Show evidence chips open the reviewer prompt, trigger, footer and telemetry sources",
  "band": {
    "id": "engineering",
    "role": "Outcome after #skills: did the skill-tagged comments matter, before #instructions-janitor"
  },
  "visualization": {
    "takeaway": "46% of skill-tagged review comments got at least one follow-up.",
    "audience": "Developers, maintainers and engineering leads new to agentic workflows.",
    "data": "7,696 comment threads with reply, outdated and resolved flags; 29 weekly totals; one telemetry count.",
    "intent": [
      "part-to-whole"
    ],
    "patterns": [
      "reveal"
    ],
    "inventory": "Funnel rejected: the signals overlap rather than nest, so a funnel would misstate them; unit chart plus aligned bars chosen."
  },
  "review": {
    "stage": "plan",
    "reviewer": "self",
    "scores": {
      "intent": 3,
      "mechanism": 3,
      "grounding": 3,
      "significance": 2,
      "metaphor": 2,
      "delight": 2,
      "visual": 3,
      "originality": 2,
      "honesty": 3,
      "coherence": 3
    },
    "notes": "Every number reuses the committed refresh baseline; nothing rounded differently.",
    "tests": {
      "removal": "Without the squares the bars still carry every share.",
      "substitution": "A funnel would imply nesting the data does not have.",
      "causality": "No causal claim: code changed after is reported as a signal, not as caused by the comment.",
      "diversity": "Concepts differ: bar chart single, unit chart plus bars sequential, funnel staged.",
      "encoding": "One square per percent and bar length on one shared 0–100% scale."
    }
  },
  "reconsider": [
    "a refresh moves the union share away from about half",
    "human versus Copilot replies get measured separately"
  ]
}
```
