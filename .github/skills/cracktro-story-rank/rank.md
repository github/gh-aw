# Rank: rubric, flags and ranking rules

Applied by the reviewer (agent) to each slide record from `extract.js`, joined with the slide's `slides.md` section (Summary, Captions, Visualization) by Id. No script: judge, compute and sort by these rules.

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

Judge what the audience sees and hears at the first and last step (`text`, `steps`, `marks`, `numbers`, Captions), plus `.stage` captures where the record cannot show a criterion (canvas animation, dense SVG). Unknown is not zero. Use the full range: a decent slide is mostly 2s.

## Flags

Check each before scoring; a flag directs attention and never scores by itself. Skip for band headers and the title slide.

| Flag | Raise when |
|---|---|
| `topic-title` | Heading is four words or fewer and states no claim (no verb): a label, not a finding |
| `static` | `steps` is 0 and `animated` is false: nothing builds |
| `text-heavy` | `words.last` > 170 |
| `bullet-list` | `marks.list` ≥ 6 with little drawing (`marks.svg` < 40, no canvas) |
| `unlabelled-numbers` | Three or more `numbers`, no `evidence` and no visible illustrative label |
| `illustrative-label-hidden` | Notes say illustrative but no label is visible on the slide |
| `captions-read-slide` | Most caption content words are printed on the slide at its last step |
| `unclassified-visual` | Numbers or a canvas but no `#### Visualization` field |

## Scores format

One JSON array per batch, one object per slide:

```json
{ "id": "slide-id", "scores": { "thesis": 1, "arc": 2, "focus": 2, "encoding": 1, "evidence": null, "voice": 2, "memorability": 1 },
  "flags": ["topic-title"], "why": "One line: the main storytelling weakness.", "fix": "One line: recipe, archetype or technique, plus a new action title." }
```

Valid when: every id is a `slides.md` Id, scored once; every slide (not band headers or the title) is scored; scores are integers 0–3 (`evidence` may be `null`); any 0 or 1 has a `why`. Give every slide a `fix` naming a `data-stories.md` §8 recipe, `slide-patterns.md` archetype or `visual-language.md` technique.

## Total and order

- Total = Σ(score × weight) ÷ Σ(3 × weight) × 100, one decimal; a `null` criterion leaves both sums.
- Rank ascending by total (worst first). Ties: lower `thesis + arc`, then more flags, then Id.
- Report as a table: `| Rank | Slide | Total | thesis | arc | focus | encoding | evidence | voice | memorability | Flags | Why |`, slides as `` `#id` Heading ``, `–` for `null`, `&#124;` for pipes.

## Calibration anchors

Score these first in every batch; expect totals ≥ 80, else recalibrate. gh-aw: `#how-prs-land`, `#fuzzy-schedules`, `#week-of-daily-runs` (strong per `../cracktro/data-stories.md`). Other decks: three slides the author names as exemplary.
