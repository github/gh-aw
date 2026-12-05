# Storytelling: intent-driven, evidence-backed workflow stories

Load when generating a workflow slide or band (`default-deck.md` phases 1 to 6), reworking a weak workflow
slide, or refreshing a slide whose `refresh/<slug>.md` has a `## Story` block. It orchestrates the stages;
load each stage guide only when you reach it.

Principles: research consistently, tell stories distinctively. Discover the narrative before choosing the
metaphor. The metaphor explains; it never decorates. Evidence is explorable, not merely visible. The audience
discovers something. Never trade empirical accuracy for drama.

Every workflow slide answers, as one story: what the workflow does, why it was created, how it performed
against that intent, what explains the outcome, and why it matters.

## Stages

| # | Stage | Guide | Output (dossier field) |
|---|---|---|---|
| 1 | Recover intent | `story-intent.md` | `intent` |
| 2 | Mine evidence selected by intent | `story-evidence.md` | `evidence[]` |
| 3 | Discover the story; write the thesis | `story-craft.md` §1–2 | `narrative.patterns`, `thesis`, `limits` |
| 4 | Choose structure and devices; plan beats | `story-craft.md` §3–5 | `narrative.structure`, `techniques`, `beats[]` |
| 5 | Explore ≥ 3 creative concepts; select one | `story-delight.md` | `concepts[]`, `metaphor` |
| 6 | Produce the slide | `slide-patterns.md`, `data-stories.md`, `mechanics.md` | `layout`, `interaction`, `deck.js` |
| 7 | Editorial review | `story-review.md` | `review` |

Stage order is a dependency order: never pick a metaphor (5) before the thesis (3) exists, and never write
the thesis before evidence (2) is in the ledger. Loop back when a later stage disproves an earlier one (an
evidence gap kills a beat; review fails a metaphor).

For an evidence-supported history or team story, consider the stepped timeline, synchronized activity grid
and crew clusters in `slide-patterns.md` and `story-craft.md` §4. Use them only when they serve the thesis;
record the source for every measured event, count or bubble weight and label synthetic parts illustrative.
Follow the layout's people mode and `content-rules.md`; gh-aw uses mascots, never real identities.

## Roles (child agent sessions)

Logical responsibilities, not one session each. Small decks: one session per workflow covers 1–5, then a
deck-level editor. Large decks: split research from creation so interpretation never leaks into evidence.

| Role | Does | Reads | Writes |
|---|---|---|---|
| Intent researcher | Stage 1 | workflow source, git history, prompt (`workflow-prompts.md`) | `intent` |
| Evidence researcher | Stage 2 | `intent`, refresh skills, `gh aw` reports, GitHub API | `evidence[]`, raw cache |
| Narrative analyst | Stage 3–4 | `intent`, `evidence[]` | `narrative` |
| Creative director | Stage 5 | dossier, deck inventory | `concepts[]`, `metaphor` |
| Slide producer | Stage 6 | dossier, slide guides | `deck.js`, `slides.md`, voice |
| Editor | Stage 7, band and deck coherence | all dossiers, captures | `review`, change requests |

Give each child agent the dossier path, its stage guide, `content-rules.md` constraints and the stop condition
("write the field, run `story/check.mjs`, stop"). Researchers write raw API output to the shared cache
(`$TMPDIR/cracktro-default/raw/`) and later roles read it; never re-query what the cache holds. If `$TMPDIR` is
unset or not writable, skip caching and put each exact query in the evidence `source` so it can be rerun. The
editor runs in a fresh context that did not create the concept.

## Dossier (one per workflow slide)

JSON, validated by `node .github/skills/cracktro/story/check.mjs <dir-or-file>…`. Examples:
`story/examples/*.json` (field reference by example; read one, not all).

- Default deck: scratch `$TMPDIR/cracktro-default/stories/<slide-id>.json`, plus `deck.json` (deck thesis,
  motifs, bands with arcs and ordered slide ids).
- Persisted: when the slide ships with measured data, copy the dossier into its `refresh/<slug>.md` as a
  `## Story` section holding one fenced block with info string `json story`. The checker scans `refresh/` by
  default, so refreshes inherit the narrative and the deck inventory.

| Field | Holds | Guide |
|---|---|---|
| `id`, `workflows[]`, `status` | slide id, workflow ids, `measured` or `illustrative` | |
| `intent` | `source`, `provenance`, `problem`, `outcome`, `mechanism`, `beneficiaries`, `success[]`, `evolution[]`, `questions[]` | `story-intent.md` |
| `evidence[]` | `{ id, level, claim, source, value?, window?, snapshot?, uncertainty?, attribution?, derived_from? }` | `story-evidence.md` |
| `narrative` | `patterns[]`, `thesis`, `structure`, `techniques[]`, `beats[]`, `limits[]` | `story-craft.md` |
| `concepts[]` | `{ stars, name, metaphor, mechanics, scores, selected?, rationale? }` | `story-delight.md` |
| `metaphor` | `{ world, mapping[], mechanics[] }` | `story-delight.md` |
| `layout`, `interaction` | `"<archetype>: detail"` (`slide-patterns.md` Archetypes, `Concept manifesto`, `Guide board` or `custom`); the optional exploration | `story-craft.md` §4 |
| `band` | `{ id, role }` | `story-craft.md` §6 |
| `review` | `{ stage, reviewer, scores, notes, tests }` | `story-review.md` |
| `reconsider[]` | conditions that reopen the narrative on refresh | Refresh policy |

Dossiers are agent-facing: PR, issue and task numbers may appear in `source`, `provenance` and `attribution`;
slide text still follows `content-rules.md`. Never name people anywhere.

## Deck inventory

The checker prints the inventory (slide, band, patterns, structure, metaphor world, layout, interaction)
with `--inventory`. Read it before stage 5 and at review: it fails on a reused metaphor world and on a missing
band in `deck.json`, and warns when a structure + layout pair repeats more than twice or adjacent slides in a
band share a primary pattern. Repetition is allowed only as a deliberate motif or callback named in `deck.json`.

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
