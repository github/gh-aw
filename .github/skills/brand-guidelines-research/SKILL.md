---
name: brand-guidelines-research
description: Research, record and revalidate third-party brand compliance metadata (logo variants, minimum size, clear space, colours, transforms, usage permission) for slides that show logos.
---

# Brand guidelines research

Research and maintain machine-readable brand compliance records for any Cracktro slide that shows third-party logos (Brand Grid first). Records live in `.github/skills/brand-guidelines-research/registry/<id>.json` and follow `.github/skills/brand-guidelines-research/schema.json`. Automated checks cover layout only; legal permission and trademark authorization always need human review.

## Rules (mandatory)

- Never invent a requirement, value or permission. Record `unknown` with an `issues` entry instead.
- Never assume unrestricted use. A rule the guidelines do not address is `unknown`; the validator treats it as prohibited.
- A simple-icons glyph is a catalog rendering, not an approved logo variant. Approve it (`approved: verified`) only when an official source shows the same artwork, and cite that source in `approvedEvidence`. A glyph that differs from the official mark (for example a symbol standing in for a wordmark) stays `unknown`.
- Use only official sources for verified values: the owner's brand portal, guidelines PDF, trademark policy, press kit or asset repository. Third-party catalogs (simple-icons, Wikipedia, logo sites) may locate assets but never verify a rule (`official: false`).
- Quote or closely paraphrase the source for every verified value (`evidence`, `approvedEvidence`, `backgroundEvidence`: source index + quote). Each verified value needs at least one citation of an `official: true` source; an official source cited elsewhere in the record does not count. No official evidence, no `verified`.
- Record conflicts (`conflicting`), unclear wording (`ambiguous`) and gaps (`missing`) as issues. Surface them to the author; never resolve them by guessing.
- Record no personal contact data. `usage.permission` names a team or a process, not a person or address.

## When to run

- A deck names a brand with no record: `node .github/skills/brand-guidelines-research/registry.mjs missing --brands a,b,c`.
- A record is due for revalidation: `node .github/skills/brand-guidelines-research/registry.mjs stale`.
- Brand Grid reports `unresolved` or `excluded` brands (strict compliance) and the author wants them shown.
- Before a public showcase: every shown brand must be `verified` with an approved white-background variant, and its usage restrictions reviewed by a human.

Research incrementally: only the brands the deck needs, reusing existing records. Never research the whole upstream catalog.

## Procedure (per brand)

1. Locate the authoritative guidelines. Search the brand portal (often `brand.<domain>`, `<domain>/brand`, `/press`, `/media-kit`, `/trademark`), the guidelines PDF and the trademark policy. When a portal is a JavaScript app that cannot be read, record a `missing` issue; do not fall back to memory.
2. Identify the logo variants approved for white (#FFFFFF) backgrounds: symbol, wordmark, lockup, colour or monochrome. One `variants[]` entry each; the first approved one is the default. Cite the approval of the artwork in `approvedEvidence` and its approval on white in `backgroundEvidence`. `asset.kind` is `simple-icons` (the upstream glyph for the id) or `local` (an SVG or PNG under the deck, for brands missing upstream or needing a specific approved artwork).
3. Extract, per variant, each with evidence:
   - `minSize`: digital px (`widthPx`/`heightPx`) and print mm.
   - `clearSpace`: the proportional formula as `ratio` × `basis` (height, width, min-side, max-side), `minPx` if stated, and the brand's own reference measurement in `reference` (for example "the height of the G").
   - `colors.fills`: approved hex fills on white (uppercase `#RRGGBB`); empty for full-colour artwork that must not be recoloured.
   - `aspect` (width / height) when stated or measurable from the approved artwork.
   - `transforms`: scale, move, opacity, clip, rotate, recolor, effects as `allowed`, `prohibited` or `unknown`. "Do not alter the logo" prohibits recolor and effects; it does not by itself permit or forbid animation.
4. Research usage: commercial use, showing the logo as a customer or user of another product (`customerShowcase`), implied endorsement, and who grants permission. Permission for a brand's own users to mention it is not a customer-showcase allowance; leave `customerShowcase` `unknown` unless a source addresses that use. Any "permission required" makes `usage.status` `restricted`.
5. Set states: block `status` is `verified` only when every value it carries is sourced; a block with any `unknown` rule is `unknown`. The record `status` is:
   - `verified`: one variant has approval, background, minSize, clearSpace, colors and transforms all verified, and usage is not restricted;
   - `restricted`: a source prohibits or conditions this use (add an issue of kind `restricted`); required whenever `usage.status` is `restricted`, so the brand is excluded in every compliance mode;
   - `unknown`: anything else (list the gaps in `issues`).
6. Set `verified` to today's date and `revalidateDays` (180 by default; shorter for brands that rebrand often).
7. Validate and compile:

```bash
node .github/skills/brand-guidelines-research/registry.mjs validate
node .github/skills/brand-guidelines-research/registry.mjs compile   # writes registry.js next to registry.mjs
```

8. Report to the author: the brands still unknown or restricted, each open issue, and that permission to show a logo as a customer is a human decision.

## Enforceable vs human review

| Mechanically enforced (Brand Grid validator) | Human review |
|---|---|
| Minimum size, clear space, aspect, white-background approval, approved fills and contrast, permitted transforms during every animation frame | Customer relationship is real, permission to show the logo, endorsement wording, trademark notices, regional restrictions |

## Revalidation

`registry.mjs stale [--today YYYY-MM-DD]` lists records past `verified + revalidateDays`. Re-fetch every source, update changed values and evidence, set `verified`, re-run validate and compile. A source that disappeared becomes a `missing` issue and its values drop to `unknown`.

## Other slide types

Any slide that shows third-party logos uses the same records: load the compiled registry (`window.CracktroBrandRegistry` or `import` in Node) and `CracktroBrandGrid.resolve(ids, catalog, { compliance })` for the enforceable constraints. See the [Cracktro Brand Grid guide](https://github.com/githubnext/cracktro/blob/v0.1.0/skills/cracktro/brand-grid.md).
