# Story rank

Rank every slide by storytelling quality, then pick the N worst for a remake. The rubric distils `story-review.md`, the `data-stories.md` review checklist and `visual-language.md` into criteria judged from what the audience sees, without a story dossier. Ranking never replaces stage 7 review of a remade slide.

Tools in `story/`: `rank-extract.js` (page-side extractor and capturer, `window.CracktroRank`), `receive.mjs` (loopback receiver saving what the page POSTs) and `rank.mjs` (`signals`, `rank` and `store` CLI; tests in `rank.test.mjs`). `build/rank.js` holds the rubric criteria and the `#### Rank` field parser.

**Child sessions (mandatory)**: the ranking session only ranks, plans the arc and coordinates. Never remake a slide in it: every remake runs in its own child session (`create_session`, one slide per session; see Remaking the selected slides), even for one slide or in autopilot. A remake reads `deck.js` code, research docs, screenshots and voice-build logs; done inline, several remakes bloat the ranking session's context until it is compacted and loses its ranking state. Reviewers are fresh subagents for the same reason.

**Frozen slides**: a `slides.md` section with a `#### Frozen` field (its reason) is locked. Rank it for context if you like, but `rank.mjs` marks it `frozen` and `--worst` skips it; never select it for a remake, edit its code, Captions or voice, or move it in a band arc pass. Only an explicit request naming the slide unlocks it.

**Stored ranks (mandatory)**: judged scores live in each slide's agent-only `#### Rank` field in `slides.md` (never published), so a slide is judged again only when it changed. Its `fingerprint` hashes what the judge relied on that is deterministic: the slide's `deck.js` block (found through its method source, or its kicker text for slides built by a runtime helper such as `aw.concept`) and its Heading, Notes, Summary, Captions and Visualization; never the rendered text, which differs between runs on animated slides. `signals` marks a record `cached` when its stored fingerprint still matches, its `rubric` equals `RUBRIC` in `build/rank.js` and its block resolved, and prints the ids left to judge; `rank` reuses the stored scores of cached slides that `scores.json` omits; `store` writes fresh scores back. Every remake changes its slide's code or fields, so its stored Rank goes stale by itself. Never edit a Rank field by hand: rerun `store`. After changing the rubric (criteria, weights or anchors), bump `RUBRIC` so every older Rank goes stale. Limits: a slide whose methods and kicker match no single block (`deck block not found` in the output) is never cached; shared top-level helpers outside slide blocks (`repoWidget`, `kpi`) are not hashed, so after editing one, judge the slides that call it again (fresh scores replace stored ones).

## Procedure

1. **Extract** what each slide shows at its first and last step. Serve the repository root (so the extractor is fetchable) and open the deck in the browser canvas:

   ```bash
   python3 -m http.server 4329 --bind 127.0.0.1 --directory .                    # run async, attached
   node .github/skills/cracktro/story/receive.mjs --dir "$TMPDIR/rank"           # run async, attached; port 4330
   # open http://127.0.0.1:4329/<deck>/   (gh-aw: /docs/public/cracktro/)
   ```

   In the page (keep each call short; poll, never block):

   ```js
   (0, eval)(await (await fetch("/.github/skills/cracktro/story/rank-extract.js")).text());
   CracktroRank.start();   // options: { settle, step, maxSteps, cap, only: [ids] }
   CracktroRank.state();   // poll until done (about 2 s per slide)
   fetch("http://127.0.0.1:4330/extract.json", { method: "POST", body: JSON.stringify(CracktroRank.result()) });
   ```

   A full deck is a few hundred KB: always POST it to the receiver (`$TMPDIR/rank/extract.json`), never route it through the agent's context.
2. **Signals**: `node .github/skills/cracktro/story/rank.mjs signals --extract $TMPDIR/rank/extract.json --out $TMPDIR/rank/records.json [--fresh]`. It joins each slide with its `slides.md` Summary, Captions, Visualization and stored Rank, marks band headers and the title slide (`kind`), fingerprints each slide, sets `cached` where the stored Rank is current (never with `--fresh`, which ignores stored ranks), adds deterministic flags (below) and prints `judge: <ids>`, the slides to judge. Flags direct attention; they never score.
3. **Judge** every `kind: "slide"` record the `judge:` line lists (all of them with `--fresh`, used when asked to rerank); skip cached ones and give their stored scores to the reviewer only as band context. Use the rubric. Bands are separate (`storytelling.md` "Deck inventory"): batch by band, one band (all its slides, in band order, with each slide's heading and Summary) per fresh reviewer subagent, splitting only bands above about 25 slides, never mixing bands. Give each reviewer this file and the calibration anchors. Each returns a JSON array of `{ id, scores, why, fix }`. One reviewer per batch, never one per criterion.
4. **Rank**: concatenate the arrays into `scores.json` and run `rank.mjs rank --records records.json --scores scores.json [--worst N] [--json out.json]` (omit `--scores` when every slide is cached). It adds the stored scores of cached slides (`Stored` column: their `ranked` date), rejects unknown, duplicate or missing ids, out-of-range scores and low scores without a `why`, then sorts worst first.
5. **Confirm** the bottom 1.5×N (and the anchors) with captures of their last step. Use `CracktroRank.shoot([ids])` (poll `state()`), not canvas screenshots: it renders each slide's DOM with the deck's own PDF engine (`CracktroPdf.picture`, lazy-loaded from `pdf.js` beside `runtime.js`) after stepping to the end, calling `still()` and finishing finite animations, and POSTs a 1920×1080 JPEG to the receiver (`$TMPDIR/rank/<id>.jpg`, about 1 s per slide; no repaint waits, stale or mid-transition frames). Then view the files. Pictures omit the deck background and grid; a `tick`-built slide without `still()` may render mid-build, so check it in the canvas. Rescore a slide whose capture contradicts its text-only score (a strong chart the text hides, or a slide that reads well but renders broken), then rerun step 4.
6. **Select** the N worst `slide` rows. Take at most three from one band; when a band holds more, keep its three lowest, take the next slide from elsewhere and record the skipped ids.
7. **Store**: `rank.mjs store --records records.json --scores scores.json` writes a `#### Rank` field (last in the section) for every freshly scored slide and revalidates `slides.md`. Commit it with the change that ranked or remade the slides; a Rank-only diff needs no voice rebuild (Captions are untouched).

Keep records, scores and the ranked table in the session's files folder, never in the repository; `slides.md` keeps only the Rank fields.

### `#### Rank` field

Written by `store`, one `key: value` line each, in this order:

```markdown
#### Rank

total: 71.2
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 1, voice 2, memorability 2
fingerprint: 3f9c0a1b2d4e
rubric: 1
ranked: 2026-12-06
why: One-line reason for the weakest criterion.
fix: Recipe, archetype or technique to apply, plus a new action title.
```

`scores` lists every criterion (`evidence -` when null); `total` is informational (`rank` recomputes it); `rubric` is the rubric version the scores were judged under; `why` and `fix` are optional. `build/slides.js` rejects unknown keys or criteria, scores outside 0–3, a malformed fingerprint, rubric or date, and a Rank that is not the section's last field.

## Rubric (0–3 each)

| Key | Weight | 3 means | 0 means |
|---|---|---|---|
| `thesis` | 2 | The heading (or the step that lands the message) is an action title stating a finding or point of view, true at the step it appears | A topic label or no discernible message |
| `arc` | 2 | Steps build Establisher → build → one Peak → Release; each step adds one idea in a meaningful order | A static dump or a list whose order carries nothing |
| `focus` | 1.5 | One message, one accent hue, context muted, about four new things per step, narration not printed on the slide | Competing messages, wall of text or every element shouting |
| `encoding` | 2 | The visual carries the meaning: technique fits the analytical intent (position/length before area/angle/colour), animation has a role, the metaphor maps truthfully | Decoration, a misleading encoding or motion without meaning |
| `evidence` | 1.5 | Every number says measured (n, period, source, Show evidence) or illustrative (visible label); baseline or perspective given; limits stated. `null` when the slide makes no factual or numeric claim | Unlabelled or misleading numbers, causal claims without support |
| `voice` | 1 | Captions and Summary agree with the slide, name the Peak, and add perspective instead of reading the slide | Captions contradict, ignore or recite the slide |
| `memorability` | 1 | One unexpected moment of understanding; distinct from the other slides in its band | Interchangeable with its band neighbours |

Total = weighted sum ÷ weighted maximum × 100 (`null` leaves the denominator). Ties: lower `thesis + arc`, then more flags, then id. Scores of 0 or 1 need a one-line `why`; give every slide a one-line `fix` naming the `data-stories.md` §8 recipe, `slide-patterns.md` archetype or `visual-language.md` technique to apply, plus a new action title.

Judge from the record (`text.first`, `text.last`, `steps`, `marks`, `numbers`, `summary`, `captions`, `visualization`, `flags`) plus step 5 captures. Unknown is not zero: when the record cannot show a criterion (a canvas animation with no text), score from a capture rather than guessing low. Use the full range; a decent slide is mostly 2s.

**Calibration anchors**: score `#how-prs-land`, `#fuzzy-schedules` and `#week-of-daily-runs` (strong per `data-stories.md`) before each batch and expect totals ≥ 80; otherwise recalibrate. Other decks: three slides the author names as exemplary.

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

## Band arc pass

When the request names a band (rank one band, make it coherent), also judge the band as one story before any remake. Step 6's three-per-band cap does not apply; select within that band.

1. **Thesis**: the band header's Summary is the band's claim; every main-line slide must advance it.
2. **Roles**: give each main-line slide one role in order: Establisher (the stakes or problem), build (each adds one new idea), one Peak (the strongest proof or surprise), Release (what it means). Examples under a column head elaborate their head and take no role of their own.
3. **Order and redundancy**: reorder the main line (and move examples between columns) so causes come before effects and each slide answers a question the previous one raised; merge or demote slides that repeat a neighbour's message (two overviews of the same layers, two lists of the same controls). Change order by moving whole slide blocks in `deck.js` (main line and columns follow source order within a group; `under`/`key` set columns) and the matching `slides.md` sections; update `mechanics.md` when a documented column changes.
4. **Transitions**: write one transition question per main-line slide that its next neighbour answers, and open each slide's first caption turn from that question instead of "next up" or "continuing" filler. The first slide opens fresh after the header; the last closes the band and asks nothing of the next band.
5. **Kickoffs**: give every remake session the band thesis, the new order with each slide's role, and its incoming and outgoing transition questions.

Record the arc (thesis, roles, transitions) with the ranked table in the session's files folder.

## Remaking the selected slides

One child session per slide (`create_session`, one slide each, so the remakes stay independent and each slide's code, research and logs stay out of the ranking session's context; never remake inline, never batch slides into one session). The ranking session reads back only each child's summary (changed ids, Visualization, before and after notes), not its transcript. Run at most two child sessions at a time: each loads the ~2 MB deck, a browser and the voice model, and more exhaust the machine's memory. Start the next session only when one finishes, and merge each finished remake before starting one whose slide neighbours it. Each kickoff gives the slide id, its row (scores, why, fix, flags) and, for continuity, the other slides of its band in band order (id, heading, Summary, Visualization; never slides from another band), and tells the session to follow, in order: `storytelling.md` (stages 3–7 for workflow slides; keep what is true), `data-stories.md` (recipes, review checklist), `visual-language.md` (≥ 3 materially different concepts, then classify the shipped slide in `#### Visualization`), `slide-patterns.md`, `content-rules.md`. Keep the slide's id; update its `slides.md` section and voice clip in the same change; never invent data (keep measured numbers measured, label illustrative ones). After the remakes land, rerun steps 1–4 (`signals` lists exactly the changed ids) and step 7, and record the before and after totals.
