# Storytelling: intent-driven, evidence-backed workflow stories

Load when generating a workflow slide or band (`default-deck.md` phases 1 to 6), reworking a weak workflow
slide, or refreshing a slide whose `refresh/<slug>.md` has a `## Story` block. It orchestrates the stages;
load each stage guide only when you reach it.

Principles: research consistently, tell stories distinctively. Discover the narrative before choosing the
metaphor. The metaphor explains; it never decorates. Evidence is explorable, not merely visible. The audience
discovers something. Never trade empirical accuracy for drama, or for novelty.

Data slides follow the layout's `visualization` preference (`.github/cracktro.md`: `analytical`, `editorial`
by default, or `experimental`; `visual-language.md` §6). It tunes how far concepts reach and how strongly
the inventory penalises repetition; it never relaxes honesty, grounding or accessibility.

Every workflow slide answers, as one story: what the workflow does, why it was created, how it performed
against that intent, what explains the outcome, and why it matters.

## Stages

| # | Stage | Guide | Output (dossier field) |
|---|---|---|---|
| 1 | Recover intent | `story-intent.md` | `intent` |
| 2 | Mine evidence selected by intent | `story-evidence.md` | `evidence[]` |
| 3 | Discover the story; write the thesis | `story-craft.md` §1–2 | `narrative.patterns`, `thesis`, `limits` |
| 4 | Choose structure and devices; plan beats | `story-craft.md` §3–5 | `narrative.structure`, `techniques`, `beats[]` |
| 5 | Explore ≥ 3 creative concepts; select one (data slides: ≥ 3 materially different visualizations) | `story-delight.md`, `visual-language.md` | `concepts[]`, `metaphor`, `visualization` |
| 6 | Produce the slide; classify what shipped | `slide-patterns.md`, `data-stories.md`, `mechanics.md` | `layout`, `interaction`, `deck.js`, `slides.md` Visualization |
| 7 | Editorial review | `story-review.md` | `review` |

Stage order is a dependency order: never pick a metaphor (5) before the thesis (3) exists, and never write
the thesis before evidence (2) is in the ledger. Loop back when a later stage disproves an earlier one (an
evidence gap kills a beat; review fails a metaphor).

For an evidence-supported history or team story, consider the stepped timeline, synchronized activity grid
and crew clusters in `slide-patterns.md` and `story-craft.md` §4. Use them only when they serve the thesis;
record the source for every measured event, count or bubble weight and label synthetic parts illustrative.
Follow the layout's people mode and `content-rules.md`; gh-aw uses mascots, never real identities.

For an adoption story told with customer logos, use Brand Grid (`brand-grid.md`): one verified brand per
customer, scale shown through space and turnover (recognition, expansion, saturation, throughput, final
reveal, departure), never through numbers, duplicated logos or shrinking logos below their minimum.

## Roles (child agent sessions)

Roles are logical, not one session each. For small decks, one session per workflow covers stages 1–5, then a
deck editor. For large decks, separate research from creation so interpretation never leaks into evidence.

| Role | Does | Reads | Writes |
|---|---|---|---|
| Intent researcher | Stage 1 | workflow source, git history, prompt (`workflow-prompts.md`) | `intent` |
| Evidence researcher | Stage 2 | `intent`, refresh skills, `gh aw` reports, GitHub API | `evidence[]`, raw cache |
| Narrative analyst | Stage 3–4 | `intent`, `evidence[]` | `narrative` |
| Creative director | Stage 5 | dossier, deck and visualization inventories, layout `visualization` | `concepts[]`, `metaphor`, `visualization` |
| Slide producer | Stage 6 | dossier, slide guides | `deck.js`, `slides.md` (with Visualization), voice |
| Editor | Stage 7, band and deck coherence | all dossiers, captures | `review`, change requests |

Give each child the dossier path, stage guide, content rules and stop condition ("write the field, run
`story/check.mjs`, stop"). Cache raw API output in `$TMPDIR/cracktro-default/raw/` and reuse it; if unavailable,
record exact queries in evidence `source`. The editor must use a fresh context.

## Dossier (one per workflow slide)

JSON, validated by `node .github/skills/cracktro/story/check.mjs <dir-or-file>…`. Examples:
`story/examples/*.json` (field reference by example; read one, not all).

- Default deck: scratch `$TMPDIR/cracktro-default/stories/<slide-id>.json`, plus
  `$TMPDIR/cracktro-default/deck.json` (deck thesis, motifs, bands with arcs and ordered slide ids).
- Persisted: when the slide ships with measured data, copy the dossier into its `refresh/<slug>.md` as a
  `## Story` section holding one fenced block with info string `json story`; keep it after the refresh
  procedure (see `data-refresh.md`). Persist the matching deck-wide metadata as
  `refresh/deck.json` (beside the layout's `slides` file) alongside those blocks. Maintain its thesis, motif exemptions,
  band arcs and ordered slide ids whenever the stories or deck order change. The checker scans the `refresh/` folder next to the `slides` file
  by default and loads this `deck.json`, so normal checks retain the inventory context.

| Field | Holds | Guide |
|---|---|---|
| `id`, `workflows[]`, `status` | slide id, workflow ids, `measured` or `illustrative` | |
| `intent` | `source`, `provenance`, `problem`, `outcome`, `mechanism`, `beneficiaries`, `success[]`, `evolution[]`, `questions[]` | `story-intent.md` |
| `evidence[]` | `{ id, level, claim, source, value?, window?, snapshot?, uncertainty?, attribution?, derived_from? }` | `story-evidence.md` |
| `narrative` | `patterns[]`, `thesis`, `structure`, `techniques[]`, `beats[]`, `limits[]` | `story-craft.md` |
| `concepts[]` | `{ stars, name, metaphor, mechanics, scores, visual?, selected?, rationale? }` | `story-delight.md` |
| `visualization` | data slides: `{ takeaway, audience, data, intent[], patterns[], inventory }`; alternatives live in `concepts[].visual` | `visual-language.md` §7 |
| `metaphor` | `{ world, mapping[], mechanics[] }` | `story-delight.md` |
| `layout`, `interaction` | `"<archetype>: detail"` (`slide-patterns.md` Archetypes, `Concept manifesto`, `Guide board` or `custom`); the optional exploration | `story-craft.md` §4 |
| `band` | `{ id, role }` | `story-craft.md` §6 |
| `review` | `{ stage, reviewer, scores, notes, tests }` (`tests.diversity`, `tests.encoding` with `visualization`) | `story-review.md` |
| `reconsider[]` | conditions that reopen the narrative on refresh | Refresh policy |

Dossiers are agent-facing: PR, issue and task numbers may appear in `source`, `provenance` and `attribution`;
slide text still follows `content-rules.md`. Never name people anywhere.

## Deck inventory

**Bands are separate stories.** Continuity (neighbours, transitions, callbacks, repetition, distinctness) is
designed and judged only among slides of the same band, in band order. A band header resets it: a band's first
slide opens fresh and its last closes the band arc. Never borrow context from, write a transition into or out of,
or penalise a repeat against a slide in another band; deck-level checks (metaphor worlds, dominance, the deck arc)
are the only cross-band comparisons.

The checker prints the inventory (slide, band, patterns, structure, metaphor world, layout, interaction)
with `--inventory`. Read it before stage 5 and at review: it fails on a reused metaphor world, on a missing
band in `refresh/deck.json` and on two slides in a planned band sharing a layout archetype or `custom: <name>`
(unless the band's `layoutRepeats` maps it to a reason), and warns when a structure + layout pair repeats more than
twice or adjacent slides in a band share a primary pattern. Repetition is allowed only as a deliberate motif,
callback or justified layout repeat named in `refresh/deck.json`.

The same command appends the visualization inventory read from the layout's `slides` file (`--visuals` prints
it alone; `--tours FILE`, `--mode`, `--json`, which keeps stdout to the JSON and sends the rest to stderr;
`visual-language.md` §8). It reports technique, narrative, composition and animation frequencies, consecutive
repeats, per-tour diversity, example slides per technique and metadata coverage. Slides without a `#### Visualization` field are unclassified: counts are lower bounds, and a
technique with no example is unknown, never unused. Visual repetition only warns (a soft penalty); a deliberate
repeat records `continuity:` in the later slide's Visualization field.

Authority: `slides.md` Visualization describes the implemented slide; the dossier's `visualization` and
`concepts[].visual` record the alternatives considered and why one won. Never copy one into the other; the
checker warns when the selected concept and the slide disagree.

## Three levels

- Workflow: one distinctive narrative identity from its own intent and history.
- Band: an arc over related workflows (`deck.json` `bands[].arc`): thematic relation, contrast, complementary
  capability, and a transition line from each slide to the next. Never concatenate independent stories.
- Deck: the repository's adoption of agentic engineering (`deck.json` `thesis`): pacing, escalating complexity,
  recurring `motifs`, callbacks, surprise, and alternating intensity (`story-craft.md` §6).

## Refresh policy

On a data refresh (`data-refresh.md`) of a slide with a `## Story` block:

1. Re-run the refresh queries; update the `evidence[]` values, windows and snapshot.
2. Test each `reconsider[]` condition and the thesis against the new values. Still true: keep the narrative,
   metaphor and layout; update numbers and captions only (prefer this).
3. A condition fires, a beat's assertion becomes false, or new evidence contradicts the thesis: rerun stages
   3–7 for that slide (stage 1 too if the workflow's intent changed), keep what still holds, and say in the PR
   which conclusion changed and why.
4. Never keep a thesis the data no longer supports; never invent a new drama to replace it.

Slides without a `## Story` block: refresh numbers as before; when you rework one, run the stages and add the
block in the same change.
