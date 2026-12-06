# Concept slide style

The house style of the two "concept" slides, The factory mindset and Trust the process. Both are built with the runtime's concept helpers (`CracktroDeck.aw.concept`, `conceptTheme`, `tiles`, `race`; types in `runtime.d.ts`), which own the layout, colours, light overrides, motion and the `cn-*` CSS. Load this file to add a concept slide or a new live visual. Also follow `brand.md` (colour, type) and `mechanics.md` (bands, `THEME`, Sound).

A concept slide states one idea of the talk as a manifesto: a light, quiet canvas, a problem line, a green answer line and one live visual metaphor. Use it sparingly, for the talk's turning points, never for product features, data or flows.

## Recipe

```js
// <Title>: <summary>
{
  resetIndex();
  slides.push(
    aw.concept({
      group: "<id>", // own SOLO row + THEME entry + synth music key
      notes: "What: ...\nWhy: ...\nWhen: ...",
      kicker: "<Kicker>",
      problem: "<Problem line>",
      answer: "<Answer line>", // or ["<Line 1>", "<Line 2>"]
      layout: "split", // or "center"
      visual: aw.tiles(), // or aw.race({...}), an element, or { el, reset, tick }
    })
  );
}
```

```js
// THEME (band themes): light, gridless, a small angle so the eased background still moves
"<id>": aw.conceptTheme({ ang: Math.PI / 8, accent: ["#56d364", "#2ea043", "#aff5b4", "#4493f8"], music: "<id>" }),
```

`concept()` returns the slide object: pass the usual `notes`, `group`, `id`, `enter`, `tick`, `onKey` and the rest through; it resets the visual before your `enter(dir)` and ticks it before your `tick(t)`. The first `h2`, the problem line, names the slide and its `#id`.

## Ingredients

1. **Own header-less row.** Give the slide its own `group`, add it to `SOLO` (`// ---------- bands ----------`) and to `slides.md` as a normal slide section (no band header section). No `BANDS` entry.
2. **Light, gridless theme.** `aw.conceptTheme(o)`: `light: true`, `base: [200, 209, 218]` (`#c8d1da`), `pal` all `#000000` (no glows), invisible `grid`, `cell: 32`, `prog: [0]`; override a small `ang` (-π/12, π/8), the `accent` and `music`. `light` sets `body.light`; `go()` stages the light/dark swap for you.
3. **Copy stack.** A `.kicker` naming the idea, the problem line (`h2.cn-stop`, neutral, 76–80px) and the answer line(s) (`h2.cn-go`, green, 100–112px, the largest text on the slide; short imperatives such as "Improve your process."). Mona Sans `"wght" 520–560`, `letter-spacing: -.02em`: this tight tracking is the established exception for these display statements; do not add more. Never `letters()`, `.l-grad` or `slide-head`.
4. **One live metaphor.** One visual that loops forever, built from the deck's vocabulary (code glyphs, `aw.icons` Octicons, pills, tiles):
   - `aw.tiles({ n, glyphs, palette, mix, grey, flips, every, rand })`: an n×n board of green swatches and code glyphs flipping over (The factory mindset). Glyphs that name `aw.icons` render as icons.
   - `aw.race({ slow, fast, max, delay, rest, sep, icon, onSlow, onFast })`: a labelled blue lane and green lane filling side by side, merge marks popping into trays (Trust the process). `onFast(n)`/`onSlow()` sync sound.
   - Your own: an element, or `{ el, reset(), tick(t) }`. Reset all state in `reset`; throttle `tick` (`if (t - last < 110) return;`); use `setTimeout` only for short flip halves. Add a deck class for its look; the split layout sizes and rounds it (`.cn-vis`).
5. **Horizontal split motion.** The runtime moves elements in from the sides and back out the way they came; the slide itself takes no vertical band push or fade.
6. **Own music.** One short synth `music` theme keyed by the theme's `music` that sonifies the metaphor (factory: metallic machinery ticks; trust: one heavy review `bell` against quick merge blips, then a resolving `pad`). Sync per-event `sfx` calls with visual events, sparingly (every 3rd blip).
7. **Notes.** Read the slide aloud as a short manifesto. If the visual implies numbers (durations, counts), say it is illustrative and mark the `slides.md` entry with Notes `illustrative`.

## Layouts

| `layout` | Reference | Geometry (1920×1080 stage) |
|---|---|---|
| `split` (default) | The factory mindset | Copy column `left: 110px; top: 150px; width: 860px`. Visual square `left: 1050px; top: 110px; 770×770`, `border-radius: 36px`, `overflow: hidden`. |
| `center` | Trust the process | Copy `left/right: 160px; top: 150px; text-align: center`. Problem line, then the visual (`margin: 64px 0 60px`; a race row has a mono `VS` separator), then answer lines. |

Keep generous empty canvas: nothing above `top: 110px`, nothing in the bottom ~150px except a mascot.

## Colour

Neutral canvas and text, one green accent, a second hue only to encode a comparison. The runtime writes both the dark rules and the `body.light` overrides; a custom visual must too.

| Role | Dark | Light (`body.light`) |
|---|---|---|
| Problem line | `#f0f6fc` | `#1f2328` |
| Answer line | `#3fb950` | `#116329` |
| Comparison "slow/old" (`.cn-slow`) | `#4493f8` | `#0550ae` |
| Comparison "fast/new" (`.cn-fast`) | `#3fb950` | `#116329` |
| Muted / `VS` | `#8b949e` | `#424a53` |
| Visual shadow | `0 30px 120px #0008, 0 0 0 1px #ffffff14` | `0 30px 90px #1f232826, 0 0 0 1px #1f23281f` |

- Comparisons pair blue with green and carry a text label in each pill ("1h review", "30sec skim"); never red/green, never colour alone.
- Tiles and fills use one green ramp (`#aff5b4 #7ee787 #3fb950 #2ea043 #238636`) plus neutrals (`#f6f8fa #d0d7de #30363d #161b22 #0d1117`); glyphs in `#0d1117`, Monaspace 700.
- Pills: 2px `var(--c)` border, fully rounded, Monaspace 500 uppercase with `.06em` tracking, progress fill `var(--c)` at opacity `.22` (`.14` light).

## Motion

The runtime defines the shared keyframes; reuse them in deck CSS (guide slides do), never redefine: `cn-l`/`cn-r` (in from ±1500px), `cn-lo`/`cn-ro` (out), `cn-vs`/`cn-vso` (scale pop), `cn-pop` (small item pop), `cn-bob` (idle float), `cn-tile` (tile pop).

- Enter: `.9s cubic-bezier(.2,.9,.25,1) both`. Split: copy from the left (staggered `.12s`), the visual from the right (`.1s`). Centre: children alternate sides (odd from the left, even from the right; a race's first lane left, last right), the visual at `.45s`, the separator pops at `1.05s`, answer lines at `.8s`/`.95s`.
- Exit: `.55s cubic-bezier(.6,0,.85,.3) both` on `:is(.fadeout, .leaving)`, each element back to the side it came from.
- Overshoot pops for small items: `cubic-bezier(.3,1.6,.4,1)` (tiles `.3,1.5,.4,1` with a `calc(var(--i) * 45ms + 300ms)` diagonal stagger).

## Mascot

Optional and at most one per concept slide: `mascot: "<path>"` (or `{ href, width, height, rotate }`) leans a full-body image in from the bottom left (`.cn-mascot`), entering with `cn-l` and idling with `cn-bob`. Trust the process passes the only full-body asset, `assets/avatars/mona-full.png`; `content-rules.md` restricts that file to that slide, so other concept slides use no mascot. Never on serious topics.

## Checklist

- `aw.concept` slide, `SOLO`, `aw.conceptTheme` `THEME` entry, the synth `music` entry and the `slides.md` section added together.
- One accent (green); a second hue only for a labelled comparison.
- Answer line is the largest text; no `letters()`, gradients or glows.
- A custom visual resets in `reset`, loops in `tick`, and has `body.light` rules; `node --check docs/public/cracktro/deck.js`.
- Preview the `.stage` mid-loop and after the last entry (SKILL.md Preview loop).

Brand Grid slides (`brand-grid.md`) reuse this template, a header-less solo row on a light, gridless band, but pure white via `CracktroBrandGrid.theme()` and logos only.
