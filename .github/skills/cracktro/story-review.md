# Story stage 7: editorial review

Load from `storytelling.md` stage 7, and for every refresh that reran stages 3–6. Run in a fresh context that
did not create the concept (Editor role). Inputs: the dossier, the deck inventory
(`story/check.mjs --inventory`), `deck.json`, and a `.stage` capture of every step (`SKILL.md` Preview loop).
Output: the dossier `review` object and concrete change requests.

`review.stage`: `plan` when reviewing the dossier before production (score `visual` on the planned motion,
at most 2), `slide` once reviewed on captures; a persisted `## Story` block needs `slide`. `review.reviewer`:
`editor` for a fresh context, `self` otherwise (the checker warns on persisted self-reviews). Without a
`deck.json`, score `coherence` against `band.role` and say so in `notes`.

## Rubric

Score each criterion 0–3 in `review.scores` and justify low scores in `review.notes`. Any 0 blocks
publication; `honesty` and `grounding` need at least 2. The checker enforces these thresholds.

| Key | Criterion | 3 means |
|---|---|---|
| `intent` | Intent fidelity | The story is about the workflow's original purpose and its success criteria |
| `mechanism` | Mechanism clarity | A newcomer can say what triggers it, what it does and what it writes |
| `grounding` | Empirical grounding | Every factual assertion traces to a ledger id with source and window |
| `significance` | Narrative significance | There is a thesis worth hearing, not a list of facts |
| `metaphor` | Metaphorical coherence | The metaphor clarifies the mechanism and outcomes; no false mapping |
| `delight` | Delight | One unexpected, memorable moment of understanding |
| `visual` | Visual semantics | Every animation and encoding carries information (`data-stories.md`) |
| `originality` | Originality | Distinct from the rest of the deck inventory |
| `honesty` | Intellectual honesty | Failures, limits, uncertainty and contradicting evidence are on the slide or in its notes |
| `coherence` | Deck coherence | It advances its band arc and connects to its neighbours |

## Tests

- **Metaphor removal**: strip the metaphor. Is the remaining story still interesting and supported by the
  ledger? If not, the metaphor is hiding a weak thesis: return to stage 3.
- **Metaphor substitution**: could this metaphor be applied unchanged to an unrelated workflow? If yes, it is
  not specific: return to stage 5. When a sibling workflow shares the mechanism (same issue format, same
  labels), the metaphor must hinge on what differs, or become a deliberate band motif in `deck.json`.
- **Causality**: every "because", "led to", "prevented" or "saved" has an `impact` ledger entry with
  `attribution`; otherwise rewrite as "after" or remove. The checker catches common causal verbs; read for
  implied causality too ("so", "as", "since", "once").
- **Level check**: no activity number is presented as an outcome, no outcome as impact.
- **Representativeness**: a single artifact (metonymy) is labelled as latest, typical or exceptional, with the
  selection rule in the notes.
- **Silent read**: with sound off and no interaction, the stepped slide alone states the thesis; the optional
  exploration only deepens it.

Record the test results in `review.tests` as `{ removal, substitution, causality }` strings (what you checked
and the verdict).

## Deck pass

After all slides: read the inventory and `deck.json` in order. Flag repeated metaphor worlds, three structure +
layout repeats in a row, a band whose slides could be reordered without loss (no arc), motifs that recur
without new meaning, and a deck arc that only ever succeeds. Request the smallest change that fixes each.
