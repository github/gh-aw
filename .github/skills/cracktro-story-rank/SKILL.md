---
name: cracktro-story-rank
description: Rank every slide of a cracktro deck by storytelling quality with a fixed, research-backed rubric, and pick the worst slides to remake with the cracktro data-story guides.
---

# Cracktro story rank

Rank a cracktro deck's slides by how well each tells its story, then pick the N worst for a remake. Reusable on any deck that uses the cracktro engine; resolve paths from `.github/cracktro.md` (`deck`, `slides`, `serve`) as the `cracktro` skill requires.

The rubric distils `cracktro/story-review.md` (editorial rubric), `cracktro/data-stories.md` (review checklist) and `cracktro/visual-language.md` §9 into criteria that can be judged from what the audience sees, without a story dossier. It ranks; it never replaces stage 7 review of a remade slide.

## Procedure

1. **Extract** what each slide shows at its first and last step. Serve the repository root (so the extractor is fetchable) and open the deck in a browser canvas or any CDP page:

   ```bash
   python3 -m http.server 4329 --bind 127.0.0.1 --directory .   # run async, attached
   # open http://127.0.0.1:4329/<deck>/   (gh-aw: /docs/public/cracktro/)
   ```

   In the page, evaluate (keep each call short; poll, never block):

   ```js
   (0, eval)(await (await fetch("/.github/skills/cracktro-story-rank/extract.js")).text());
   CracktroRank.start();                 // options: { settle, step, maxSteps, cap, only: [ids] }
   CracktroRank.state();                 // poll until done (about 2 s per slide)
   JSON.stringify(CracktroRank.result()); // save as $TMPDIR/rank/extract.json
   ```

   Large results: read `result()` in slices (`.slice(0, 40)`) and concatenate.
2. **Signals**: `node .github/skills/cracktro-story-rank/rank.mjs signals --extract $TMPDIR/rank/extract.json --out $TMPDIR/rank/records.json`. It joins each slide with its `slides.md` Summary, Captions and Visualization and adds deterministic flags (below). Flags direct attention; they never score.
3. **Judge** every `kind: "slide"` record with the rubric. Split records into batches of about 20 by band and give each batch to a fresh reviewer subagent with this file, the batch, its neighbours' headings and the calibration anchors. Each returns a JSON array of `{ id, scores, why, fix }`. One reviewer per batch, never one per criterion.
4. **Rank**: concatenate the arrays into `scores.json` and run `rank.mjs rank --records records.json --scores scores.json [--worst N] [--json out.json]`. It rejects unknown, duplicate or missing ids, out-of-range scores and low scores without a `why`, then sorts worst first.
5. **Confirm** the bottom 1.5×N with `.stage` captures of their last step (`cracktro` Preview loop). Rescore a slide whose capture contradicts its text-only score (a strong chart the text hides, or a slide that reads well but renders broken). Rerun step 4.
6. **Select** the N worst `slide` rows. Band headers and the title slide are excluded (`kind`). Prefer at most three from one band; when a band holds more, keep the three lowest and take the next slide from elsewhere, recording the skipped ids.

Save `records.json`, `scores.json` and the ranked table in the session's files folder, never in the repository.

## Rubric (0–3 each)

| Key | Weight | 3 means | 0 means |
|---|---|---|---|
| `thesis` | 2 | The heading (or the step that lands the message) is an action title stating a finding or point of view, true at the step it appears | A topic label or no discernible message |
| `arc` | 2 | Steps build Establisher → build → one Peak → Release; each step adds one idea in a meaningful order | A static dump or a list whose order carries nothing |
| `focus` | 1.5 | One message, one accent hue, context muted, about four new things per step, narration not printed on the slide | Competing messages, wall of text or every element shouting |
| `encoding` | 2 | The visual carries the meaning: technique fits the analytical intent (position/length before area/angle/colour), animation has a role, the metaphor maps truthfully | Decoration, a misleading encoding or motion without meaning |
| `evidence` | 1.5 | Every number says measured (n, period, source, Show evidence) or illustrative (visible label); baseline or perspective given; limits stated. `null` when the slide makes no factual or numeric claim | Unlabelled or misleading numbers, causal claims without support |
| `voice` | 1 | Captions and Summary agree with the slide, name the Peak, and add perspective instead of reading the slide | Captions contradict, ignore or recite the slide |
| `memorability` | 1 | One unexpected moment of understanding; distinct from its neighbours | Interchangeable with the slides around it |

Total = weighted sum ÷ weighted maximum × 100 (`null` leaves the denominator). Scores of 0 or 1 need a one-line `why`; give every slide a one-line `fix` naming the recipe or pattern to apply (`data-stories.md` §8 recipes, `slide-patterns.md` archetypes, `visual-language.md` techniques).

Judge from the record (`text.first`, `text.last`, `steps`, `marks`, `numbers`, `summary`, `captions`, `visualization`, `flags`) plus captures in step 5. Unknown is not zero: when the record cannot show a criterion (a canvas animation with no text), score from a capture rather than guessing low.

### Calibration anchors

Before scoring a batch, score these gh-aw reference slides (known strong per `data-stories.md`) and expect totals ≥ 80; if not, recalibrate: `#how-prs-land`, `#fuzzy-schedules`, `#week-of-daily-runs`. Other decks: pick three slides the deck's author names as exemplary.

## Flags (`rank.mjs signals`)

| Flag | Meaning |
|---|---|
| `topic-title` | Heading is four words or fewer with no verb: likely a label, not a finding |
| `static` | No in-slide steps and no `tick`: nothing builds |
| `text-heavy` | More than 170 words visible at the last step |
| `bullet-list` | Six or more list items and little drawing |
| `unlabelled-numbers` | Three or more numbers, no Show evidence and no visible illustrative label |
| `illustrative-label-hidden` | Notes say illustrative but no label is visible on the slide |
| `captions-read-slide` | Over 60% of caption vocabulary is printed on the slide |
| `unclassified-visual` | Numbers or a canvas but no `#### Visualization` field |

## Remaking the selected slides

One child session per slide (`create_session`, one slide each, so the remakes stay independent). Each kickoff gives the slide id, its row (scores, why, fix, flags), its neighbours, and the instruction to load the `cracktro` skill and follow, in order: `storytelling.md` (stages 3–7 for workflow slides; keep what is true), `data-stories.md` (recipes, review checklist), `visual-language.md` (≥ 3 materially different concepts, then classify the shipped slide in `#### Visualization`), `slide-patterns.md`, `content-rules.md`. Keep the slide's Id; update its `slides.md` section and voice clip in the same change; never invent data (keep measured numbers measured, label illustrative ones). After the remakes land, rerun steps 1–4 on the changed ids and record the before/after totals.

## Tests

`node --test .github/skills/cracktro-story-rank/rank.test.mjs`
