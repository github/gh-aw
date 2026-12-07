# Brand Grid

A slide type for customer and product logos. By default, the space the logos fill and their turnover carry the scale, without captions or numbers. The engine is `engine/brand-grid.js` (`window.CracktroBrandGrid`, types `CracktroDeck.BrandGrid` in `engine/runtime.d.ts`). It is opt-in: `scaffold.mjs` never copies it.

Load this file when adding, configuring or reviewing a slide that shows third-party logos. Brand rules come from `.github/skills/brand-guidelines-research/SKILL.md`; never put a logo on a slide without its record.

## Rules (mandatory)

- Show only real, consenting customers, one logo each. Never duplicate a logo, invent a customer or imply that turnover means newly acquired customers.
- Keep the logo field free of captions, cards, borders and shadows. If you opt into a centre overlay, keep it inside `reserve` and label what it measures. The background is pure white `#FFFFFF` in every theme; it cannot be overridden.
- Public decks use `compliance: "strict"` (the default): only `verified` brands with an approved white-background variant are shown, and every excluded brand is reported. `draft` previews unknown brands with conservative fallbacks and a "Draft" tag; never publish a draft.
- A missing or `unknown` record means research, not a guess: run the Brand Guidelines Research skill for those brands only.
- `validate()` covers layout and motion only. Legal permission, trademark authorization and showcase consent always need human review (`report.review`).
- Synthetic demonstration data (`BrandGrid.synthetic`) must say so in the notes and the accessible name; reference decks never mix it with real brands.

## Install in a deck

Paths name gh-aw's layout: elsewhere, replace `.github/skills/` with the installed skill directory (`.agents/skills/` after `gh skill install`), here and in the research skill's commands. Brand research is a separate skill: `gh skill install github/gh-aw brand-guidelines-research --allow-hidden-dirs --pin main`.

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

Give every Brand Grid slide its own `group`, list it in `solo` and set `themes[group] = BG.theme()`. That way the band, letterbox and slide are all white. `title`/`subtitle` exist for other decks but are off by default: logos only.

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
| `timing` | `fade`, `move`, `stagger`, `waveSpread`, `hold`, `holdMin`, `accelerate`, `saturate`, `swapOut`, `swapIn`, `exposure`, `exposureMin`, `rotateEvery`, `overlap`, `rotateAccelerate`, `throughput`, `throughputMax`, `final`, `exitFade`, `exitSpread`, `conclude`, `dissolve`, `zoom`, `fill`, `grow`, `unitsOut` | See `DEFAULTS` in the engine. Set `overlap: true` (default `false`) to start the next group while earlier swaps are fading. The interval starts at `rotateEvery` when set, with a floor of 0.05 s before and after acceleration. A group still waits for its own logos to meet their exposure. |
| `scale` | `"auto"`, `true`, `false` | Scale sequence; `auto` is on for cohorts. |
| `units` | `color` (`brand`, `neutral`), `neutral`, `pitchMax`, `pitchMin`, `size` | Unit squares. |
| `spacing`, `density`, `optical`, `maxVisible`, `minLogoHeight` | | Grid density and optical balance. |
| `reserve` | `null` or `{ w, h }` | Overlay dimensions in stage px. Omitted or `null` turns it off; anything else must have positive finite numeric `w` and `h`, or `plan()`/`capacity()` throw. Centred in the content rect, clear of cells, logos and squares. Capacity excludes any tight-grid cell that touches it before applying `density`. |
| `seed` | integer | Same seed, same plan. |

Defaults were chosen by comparing recorded alternatives (lab and reference deck):
- Entrances look alike once settled but differ in motion. `universe` keeps one focal point and grows from it; `rows` reads as a list and `scatter` as noise.
- `cascade` is a single readable diagonal. `reverse` (contract to the centre) is a good bookend for `universe`, `collapse` reads as regional, and `sweep` as a wipe.

## Centre counter example

`slide(config)` accepts `onRender(t, plan)`, called before drawing each distinct rendered timeline time in seconds, including seeks and still frames. Use the timeline, not a wall clock or a running count, so replaying or seeking backwards resets the overlay correctly. The engine reserves the space but does not draw or validate the overlay itself.

```js
const counter = document.createElement("div");
counter.className = "bg-counter";
const slide = BG.slide({
  brands, catalog,
  reserve: { w: 420, h: 170 },
  timing: { rotateEvery: 0.2, overlap: true },
  onRender(t, plan) {
    counter.textContent = `${firstEnters.filter(start => start <= t).length} brands shown`;
    counter.style.visibility = t >= (plan.marks.conclude ?? plan.marks.end) ? "hidden" : "visible";
  },
});
const firstEnter = new Map();
for (const step of slide.plan.steps)
  for (const [id, item] of step.items)
    if (item.kind === "enter" && !firstEnter.has(id)) firstEnter.set(id, step.t0 + item.delay);
const firstEnters = [...firstEnter.values()];
const { x, y, w, h } = slide.plan.frame.obstacles.find(ob => ob.kind === "reserve");
Object.assign(counter.style, {
  position: "absolute", left: `${x}px`, top: `${y}px`, width: `${w}px`, height: `${h}px`,
  display: "flex", alignItems: "center", justifyContent: "center",
});
slide.el.appendChild(counter);
```

Leaving before the departure ends keeps the outgoing slide visible without further renders, so hide the counter during the transition; `!important` overrides the inline visibility:

```css
.slide.bgd:is(.fadeout, .leaving) .bg-counter { visibility: hidden !important; }
```

The counter measures distinct brands whose logos have started entering, not new customer acquisitions. Use it with a rotating grid; it does not count brands shown only as unit squares.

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

`validate(plan)` samples every step of every phase, intermediate frames included (30 samples per second), because compliant endpoints do not guarantee compliant transitions. Errors (`{code, id, phase, t, detail}`) are `min-size`, `clear-space`, `aspect`, `clipped`, `opacity`, `duplicate`, `move` and `scale`, plus `unit-duplicate` (a brand shown as logo and square at once), `unit-clear-space` (a square inside a logo's clear space), `unit-reserve` (a square touches the reserve) and `unit-count` (the final frame misses brands) for the scale sequence; exposure below `exposureMin` is a warning. The report also lists excluded brands with reasons, unresolved warnings and a `review` list for humans (usage restrictions, permission). Tests require `ok` for every reference slide.

Minimum sizes and clear space are checked in stage pixels (`stage`, 1920×1080 by default). A brand minimum always wins over the optional `maxLogoHeight`/`maxLogoWidth` caps. The runtime scales the stage to fit the window, so a 40 px logo at 960×540 is only 20 CSS px tall. `report.minDisplayScale` is the smallest stage scale that keeps every logo at its minimum. Pass `validate(plan, resolved, { displayScale })` to get a warning when a given window or export size is too small. Present and record at that scale or above. The plan does not re-plan on resize.

## Reduced motion and navigation

Under reduced motion the slide shows the final composition statically and the departure is instant. In-slide keys: Next jumps to the final reveal (E), then starts the departure (F), then leaves the slide. Prev during the departure returns to the final reveal, otherwise replays from a deterministic reset. Entering backwards shows the final reveal. ⌘/⌥ arrows leave the slide at any time. A slide creates a fixed pool of logo nodes once (at most the capacity) and reuses them on every visit, with no timers: one `tick` drives everything. `still()` draws the final composition for static exports.

## Reference slides and lab

Serve `.github/skills/cracktro/` and open:
- `brand-grid/reference/`: one slide per scale (8 to 5,000 synthetic brands), the alternative choreographies at 256, a local SVG override, and a centre counter with overlapping rotation. `window.BrandGridReports` validates every slide on read.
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
node --test .github/skills/cracktro/brand-grid/brand-grid.test.mjs .github/skills/brand-guidelines-research/registry.test.mjs
```

(`make test-cracktro-voice` runs them too.)
