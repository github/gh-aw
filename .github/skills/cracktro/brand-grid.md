# Brand Grid

A slide type that shows customer and product logos and nothing else. Each brand is one customer. There is no counter, caption or number: the white space the logos fill and the turnover of brands over time carry the scale. The engine is `engine/brand-grid.js` (`window.CracktroBrandGrid`, types `CracktroDeck.BrandGrid` in `engine/runtime.d.ts`). It is opt-in: `scaffold.mjs` never copies it.

Load this file when adding, configuring or reviewing a slide that shows third-party logos. Brand rules come from `.github/skills/brand-guidelines-research/SKILL.md`; never put a logo on a slide without its record.

## Rules (mandatory)

- Show only real, consenting customers, one logo each. Never duplicate a logo, invent a customer or imply that turnover means newly acquired customers.
- Logos only: no captions, cards, borders, shadows, containers or on-stage numbers. The background is pure white `#FFFFFF` in every theme; it cannot be overridden.
- Public decks use `compliance: "strict"` (the default): only `verified` brands with an approved white-background variant are shown, and every excluded brand is reported. `draft` previews unknown brands with conservative fallbacks and a "Draft" tag; never publish a draft.
- A missing or `unknown` record means research, not a guess: run the Brand Guidelines Research skill for those brands only.
- `validate()` covers layout and motion only. Legal permission, trademark authorization and showcase consent always need human review (`report.review`).
- Synthetic demonstration data (`BrandGrid.synthetic`) must say so in the notes and the accessible name; reference decks never mix it with real brands.

## Install in a deck

Install both skills when working outside this repository:

```bash
gh skill install github/gh-aw cracktro --allow-hidden-dirs --pin main
gh skill install github/gh-aw brand-guidelines-research --allow-hidden-dirs --pin main
```

The commands below use the repository's `.github/skills` directory. After `gh skill install`, substitute `.agents/skills` for `.github/skills` in install, research, and test commands.

```bash
node .github/skills/cracktro/brand-grid/catalog.mjs install --dir docs/public/cracktro   # <deck>
```

`install` copies `brand-grid.js`, `simple-icons-index.js` (the searchable upstream index), `brand-registry.js` (the compiled registry) and, unless `--no-font`, `brand-fonts/SimpleIcons.woff2` with its licence and disclaimer. Load the scripts after `runtime.js` and before `deck.js`. The font is fetched only when a Brand Grid slide that shows an upstream glyph is entered.

```js
// deck.js: a header-less solo row on a pure white band, the concept-slide template (concept-style.md)
const BG = window.CracktroBrandGrid;
slides.push(BG.slide({
  group: "customers",
  upstream: window.CracktroSimpleIcons,
  registry: window.CracktroBrandRegistry,
  fontUrl: "brand-fonts/SimpleIcons.woff2",
  brands: ["github", "npm", "kubernetes"], // most prominent first
  notes: "...",
}));
// create({ ..., solo: { customers: "Customers" }, themes: { customers: BG.theme() } })
```

Give every Brand Grid slide its own `group`, list it in `solo` and set `themes[group] = BG.theme()`. That way the band, letterbox and slide are all white: the theme's white, gridless keys are `fixed` (no skin overrides them) and `snap` jumps the background to white on entry. `title`/`subtitle` exist for other decks but are off by default: logos only.

## Catalog

- Upstream: `simple-icons-font` (pinned version and tarball integrity in `catalog.mjs`). Its icon data is CC0-1.0, but every mark stays its owner's trademark. A glyph is a rendering, never an approved logo variant by itself. Regenerate the index with `catalog.mjs index`; search with `catalog.mjs search QUERY`; read source and guidelines links with `catalog.mjs info SLUG`.
- Local: `local: [{ id, name, aspect, svg | src, fill, aka, meta }]` for brands missing upstream or needing their approved artwork (SVG or PNG under the deck). Do not copy upstream logos locally.
- Ids: a bare id prefers the local entry, then upstream. `si:<slug>` forces the upstream glyph and `local:<id>` forces the local entry.
- Picker: serve the skill folder and open `brand-grid/picker.html` (`?font=` points at a local copy of the font for previews). It searches upstream, local and registry entries; shows each brand's compliance state, excluded reasons and open issues; recommends a mode for the selection; and prints the research command for brands without a record, a local-asset hint for brands missing upstream, and a slide snippet.

## Scale (thresholds are preferences)

`recommend(n)` maps the brand count to a mode; `mode` overrides it. The computed capacity always wins over the table.

| Brands | Mode | Why |
|---|---|---|
| 1–8 | spotlight | Few marks can be large: recognition first. |
| 9–16 | grid | A calm, spacious grid still reads logo by logo. |
| 17–32 | reveal | Waves keep each new group recognizable. |
| 33–64 | zoom | The composition zooms out as waves arrive (FLIP moves). |
| 65–128 | mosaic | The grid usually saturates here; throughput takes over. |
| 129–512 | wall | Capped near 96 visible; rows rotate. |
| 513+ | cohorts | The scale sequence: powers of ten, then a unit fill (below). |

`capacity()` computes how many logos fit at once from the stage, margins, reserved bands, each brand's minimum size, aspect, clear space and `spacing`/`density`, with a 40 px recognition floor (`minLogoHeight`). It uses deterministic grid packing, never a force simulation. On a 1920×1080 stage the synthetic set saturates at about 81–106 logos. Keep three numbers apart in notes and reviews: **brands** (all listed, each one customer), **capacity** (the most that fit at once) and **brands shown over time** (throughput, bounded by `throughputMax`).

## Storytelling sequence

One continuous plan per slide, sampled deterministically (`sample(plan, t)`) by the slide, the validator and the recorder alike:

- **A, recognition**: a few prominent brands, large, near the centre.
- **B, expansion**: staggered, accelerating waves; existing logos slide to their new cells (FLIP) while the grid zooms out. Logos shrink only while every visible logo still meets its constraints.
- **C, saturation**: the planner detects that no smaller cell is compliant and stops shrinking.
- **D, throughput**: brands rotate in coordinated waves without increasing density. Anchors stay put, exposure never drops below `exposureMin`, and turnover accelerates by `rotateAccelerate`. In the cohorts mode the scale sequence replaces rotation (next section).
- **E, final reveal**: a stable, representative composition (`final: "current"` or `"prominent"`), held for `timing.final`. → or Space jumps here.
- **F, departure**: the exit choreography clears the white canvas, then holds it empty for `timing.conclude` before the next slide. → or Space again starts it.

Slides with at most capacity brands skip C and D. `plan.marks` holds each phase's start time; `plan.notes` lists every compromise (dropped drift, move→swap fallbacks, brands beyond the throughput budget).

## Choreography

| Option | Values (default first) | Notes |
|---|---|---|
| `entrance` | `universe`, `rows`, `scatter` | `universe`: outward rings from the centre, which reads as adoption spreading. |
| `rotation` | `auto`, `rows`, `regions`, `cohorts`, `columns`, `scatter` | `auto` takes the mode's choice: regions up to mosaic, rows for walls, cohorts beyond. |
| `exit` | `cascade`, `reverse`, `collapse`, `sweep` | `cascade`: a diagonal wave from the top left, the strongest closing beat. |
| `anchors` | brand ids | Kept from recognition to the end, never rotated. |
| `waves` | e.g. `[3, 8, 24]` | Explicit reveal group sizes. |
| `easing` | name or `[x1, y1, x2, y2]` | `inOutCubic` by default. |
| `timing` | `fade`, `move`, `stagger`, `waveSpread`, `hold`, `holdMin`, `accelerate`, `saturate`, `swapOut`, `swapIn`, `exposure`, `exposureMin`, `rotateEvery`, `rotateAccelerate`, `throughput`, `throughputMax`, `final`, `exitFade`, `exitSpread`, `conclude`, `dissolve`, `zoom`, `fill`, `grow`, `unitsOut` | Seconds or multipliers; see `DEFAULTS` in the engine. |
| `scale` | `"auto"`, `true`, `false` | Scale sequence; `auto` is on for cohorts. |
| `units` | `color` (`brand`, `neutral`), `neutral`, `pitchMax`, `pitchMin`, `size` | Unit squares. |
| `spacing`, `density`, `optical`, `maxVisible`, `minLogoHeight` | | Grid density and optical balance. |
| `seed` | integer | Same seed, same plan. |

Defaults were chosen by comparing recorded alternatives (lab and reference deck):
- Entrances look alike once settled but differ in motion. `universe` keeps one focal point and grows from it; `rows` reads as a list and `scatter` as noise.
- `cascade` is a single readable diagonal. `reverse` (contract to the centre) is a good bookend for `universe`, `collapse` reads as regional, and `sweep` as a wipe.

## Scale sequence (513+ brands)

Rotating thousands of logos through 81 cells takes minutes and still looks like 81 logos. From the cohorts mode the slide instead says *how many* with space, one square per brand:

1. **Powers of ten** (`dissolve`, `zoom`): the saturated grid condenses into unit squares, outer ring first, and the view pulls back; squares shrink exponentially toward unit size. The grid row nearest the centre stays as readable logos, held still from here to the departure.
2. **Unit fill** (`fill`, `grow`): the remaining brands fill the grid as squares row by row outward from the logo row, above and below together, each row wiping left to right; rows start ever sooner, so the front is an accelerating stepped diagonal. Then the logo row's band fills in whole rows from the outside in, wiping left to right. The final composition is the logo row surrounded by every other brand as a square: covered area is the scale.
3. **Departure** (`unitsOut`): squares clear first in the exit choreography's order, then the last logos leave.

Each brand is a logo or a square, never both at once, and the final frame holds every brand (`unit-count`). Squares are neutral markers, never logo artwork: `units.color: "brand"` takes each brand's approved primary colour, `"neutral"` one grey. The pitch is the largest of `units.pitchMax` down to `pitchMin` that fits every square outside the final logos' clear space; when none fits, the slide keeps cohort rotation and says so in `plan.notes`. `scale: false` keeps cohort rotation (set `throughput: "auto"` and raise `throughputMax` until `plan.notes` reports no unshown brands); `scale: true` forces the sequence at smaller counts. `plan.scale` reports the pitch, final logo count, squares and phase marks.

## Brand constraints in motion

Each record's `transforms` (scale, move, opacity, clip, rotate, recolor, effects) is enforced per brand; anything not `allowed` is prohibited:
- Without `move`, the logo swaps cells (fade out, fade in) instead of sliding; about a quarter of moves also swap because a slide would cross another logo's clear space.
- Without `opacity`, the logo appears and leaves instantly.
- Without `scale`, it keeps one size from entrance to exit.

`validate(plan)` samples every step of every phase, intermediate frames included (30 samples per second), because compliant endpoints do not guarantee compliant transitions. Errors (`{code, id, phase, t, detail}`) are `min-size`, `clear-space`, `aspect`, `clipped`, `opacity`, `duplicate`, `move` and `scale`, plus `unit-duplicate` (a brand shown as logo and square at once), `unit-clear-space` (a square inside a logo's clear space) and `unit-count` (the final frame misses brands) for the scale sequence, and `display-fit` (a brand cannot fit at the display scale, below); exposure below `exposureMin` is a warning. The report also lists excluded brands with reasons, unresolved warnings and a `review` list for humans (usage restrictions, permission). Tests require `ok` for every reference slide.

## Display scale (pixel minima on screen)

Brand minimum sizes, clear-space `minPx` and the `minLogoHeight` floor are pixels on the audience's display, but the runtime scales the 1920×1080 stage to the window: at 960×540 a 40-unit logo is 20 CSS px tall. `plan()` therefore takes `displayScale` (CSS px per stage unit, default 1) and divides every pixel minimum by it; ratio-based clear space is unchanged. `planScale(k)` makes it conservative: floored to 1/40 steps, never above 1, and plans unknown values at 1. Larger displays are not credited with smaller minima, so the same plan stays compliant in the 1920×1080 PDF export. `plan.display` reports `{ scale, requested, unfit, fits }`, and every frame check (`min-size`, `clear-space`, units) runs at that scale. Each brand keeps its pixel values in `b.px`.

`slide()` defaults to `displayScale: "auto"`. Until the slide is first entered it plans at 1. On entry it measures the rendered stage with `measureScale(el)`: the slide's client size per stage unit, capped by the window fit so a temporary ZoomIt zoom does not count. When browser zoom-out makes `devicePixelRatio` < 1, the measurement is multiplied by it. After a window resize, the next `tick` re-measures. If the plan scale changed, the slide re-plans (caching up to four scales), rebuilds its logo pool and keeps its phase: playing, final hold or departure. A number pins the scale.

A brand whose minimum box (minimum size plus clear space and `spacing`) is larger than the content area at that scale cannot be shown compliantly. It is hidden, never shrunk, and reported: `plan.display.unfit` (needed and available CSS px), a `plan.notes` entry, a `display-fit` validation error, a console warning and an on-stage `.bgd-tag.fit` notice (“N of M logos hidden: display too small for their minimum size”) that disappears when the window grows. Fewer logos fit at once on smaller displays, so capacity, waves and rotation adapt.

Exports: the deck's PDF pages are 1920×1080 pixels (scale 1), and every plan scale is ≤ 1. The video recorder captures the live tab, which is the measured display. Canvas exports at another width, such as the lab recorder, ask for `slide.planFor(width / 1920)`: it returns the current plan when that plan is already compliant at that scale, otherwise a plan for it.

Limitations:
- CSS pixels are the unit. Device pixels above 1 per CSS pixel (HiDPI) are not credited, because guidelines state screen sizes in CSS-like pixels.
- Physical size after the deck hands off pixels is outside the engine: a PDF viewer zoomed below 100%, a projector, a video player scaled down, or a screenshot that is resized later.
- Each window measures itself, so a presenter window and an audience window of different sizes can show different compositions; each is compliant for its own size.
- Re-planning on resize restarts the logo pool. A 5,000-brand plan takes about 50–150 ms, so a resize that crosses a 1/40 step can cause one visible pause.

## Reduced motion and navigation

Under reduced motion the slide shows the final composition statically and the departure is instant. In-slide keys: Next jumps to the final reveal (E), then starts the departure (F), then leaves the slide. Prev during the departure returns to the final reveal, otherwise replays from a deterministic reset; under reduced motion or with an empty plan there is nothing to replay, so Prev goes to the previous slide. Video recordings wait for `pending()` (the timed plan) before each automatic Next; a manual Next still skips. The field's accessible name lists every brand, not a prefix. Entering backwards shows the final reveal. ⌘/⌥ arrows leave the slide at any time. A slide creates a fixed pool of logo nodes once (at most the capacity) and reuses them on every visit, with no timers: one `tick` drives everything. `still()` draws the final composition for static exports.

## Reference slides and lab

Serve `.github/skills/cracktro/` and open:
- `brand-grid/reference/`: one slide per scale (8 to 5,000 synthetic brands), the alternative choreographies at 256, and a local SVG override. `window.BrandGridReports` validates every slide on read.
- `brand-grid/reference/lab.html?n=64`: scrubber, presets, reduced-motion toggle, frame stats and a WebM recorder (`labRecord`) that replays the pure frames.

Measured on Apple silicon (Node for plan and validate; Safari for the 5,000 slide):

| Brands | Mode | Max visible | Duration | Validate |
|---|---|---|---|---|
| 128 | mosaic | 106 | 28 s | 28 ms |
| 512 | wall | 90 | 58 s | 127 ms |
| 1,024 | cohorts (scale) | 81 | 34.5 s | 23 ms |
| 5,000 | cohorts (scale) | 81 | 34.5 s | 22 ms |

The 5,000-brand slide plans in about 50 ms, keeps 81 logo nodes and draws its 4,991 squares on one canvas, repainted only while a square changes; per-frame work in Safari stays under 1 ms. Validation is lazy, so deck load never waits for it.

## Tests

```bash
node --test .github/skills/cracktro/brand-grid/*.test.mjs .github/skills/brand-guidelines-research/registry.test.mjs
```

(`make test-cracktro-voice` runs them too.)
