# Slide patterns: layouts that work

The patterns are generic: they work in any cracktro deck. Load this file before designing a new slide or reworking a weak one: pick the archetype that fits the message, study a reference slide, then reuse the technique, never the content (`SKILL.md` "Talk content to write yourself"). For slides that carry numbers, also load `data-stories.md` (research-backed rules for story arc, encoding, attention, animation, honesty and accessibility, plus data story recipes). For a workflow slide, run `storytelling.md` first: the thesis, beats and selected concept choose the archetype, and the metaphor reshapes it. House styles with full specs live elsewhere: `concept-style.md` (manifesto rows), `guide-style.md` (usage boards), `mechanics.md` (`EDGES`/`SEQ`/`LANE` flows, bands, columns), `brand.md` (colour, type), `perf.md` (animation cost).

## Reference deck: gh-aw

Every reference slide, prefix and helper below comes from the **GitHub Agentic Workflows (gh-aw) talk deck**, not from your deck:

- Watch it: https://github.github.com/gh-aw/cracktro/ ; open a reference as `https://github.github.com/gh-aw/cracktro/#<id>` (→/Space steps through it).
- Read it: `docs/public/cracktro/deck.js` in https://github.com/github/gh-aw (slide list: the `slides` path in its `.github/cracktro.md`). Grep for the `// <Title>:` comment or the anchor in backticks; never read the file whole.
- Runtime vs deck code: `h`, `letters`, `resetIndex`, `font`, `evidence`, `CracktroDeck.now()`, `CracktroDeck.reducedMotion()` and the agentic workflow kit `CracktroDeck.aw` (engines, Octicons, flow nodes, processes, concept slides and the base `fm-`/`cn-` CSS) come from `runtime.js` and exist in every deck. Everything else named here (`octicon`, `polishLoop`, `xSvg`/`xStage`/`xEsc`, `sfx`, the `.slide-head`/`gd-`/`xsv`/`du-grow` CSS) is gh-aw deck code: reimplement the idea in your own `deck.js` under your own prefixes.
- Inside gh-aw, the reference slides are also your local `slides.md` rows; link them as `#<id>`.

## What every strong slide shares

- **One message, one visual.** The heading states the takeaway; one board, diagram or chart proves it. Supporting copy is a single sentence or a short fact list, never a paragraph wall.
- **The artefact is on screen.** Real-looking YAML, Markdown, terminals, PRs, issues and diffs beat boxes labelled "workflow". The audience connects config to consequence.
- **Motion carries meaning.** A moving dot is a hand-off, a lit node is "active now", a dimmed line is "not this step", a strike-out is "rejected". Nothing moves for decoration.
- **Stepped, then looping.** Presenter steps (→/Space) for the argument; an idle loop so a parked slide is still alive. `enter(dir)` resets everything; going back (`dir < 0`) lands on the last step.
- **Honest labels.** A mono caption or tag says `ILLUSTRATIVE · …` or `MEASURED · snapshot …`; a Show evidence button links the real file (`refresh/evidence.md`).
- **Fixed geometry.** Everything is absolutely positioned on the 1920×1080 stage: titles from `left: 110px; top: 80px` (gh-aw `.slide-head`), content between ~`top: 300px` and ~`960px`, captions near `top: 972–1006px`, `110px` side margins.

## Pick an archetype

An archetype is the slide's skeleton and step engine (`layout` in the dossier). Inside a data archetype, choose
the chart technique, composition and animation with `visual-language.md`; the same archetype can host many
materially different visualizations.

| Message | Archetype | gh-aw references (`#id` · prefix) |
|---|---|---|
| "This config causes that behaviour" | Code ↔ consequence split | `#actions-basics` `gha`, `#anatomy-of-a-workflow` `an`, `#reuse-your-ci` `cwa`, `#sandboxed-steps` `sbx`, `#github-native-governance` `gng` (lock lines stepped through the gates they meet) |
| "Input is transformed into output" | Transform pipeline | `#turn-intent-to-workflow` `pfx`, `#compiler-normalization` `nz`, `#safe-outputs` `so`, `#supply-chain-hardening` `ch` (authored lines wired to the hardened jobs they compile into) |
| "One entry point picks the right path" | Router / hub fan-out | `#agentic-workflows-router` `gdr`, `#model-routing` `mr`, `#adaptive-routing` `ar` |
| "Agents and people hand work to each other" | Swimlane hand-off loop | `#event-driven-hand-offs`, `#daily-improvers`, `#terminal-stylist`, `#delight` (`polishLoop`) |
| "Data crosses a trust boundary only here" | Boundary map with travelling packets | `#safety-and-control` `sec`, `#memory-with-a-history` `mhl`, `#distributed-tracing` `dtr`, `#github-app-permissions` |
| "An attack is tried and stopped" | Scenario console | `#agentic-attacks` `atk`, `#integrity-filtering` `igf` |
| "Layers protect a core" | Physical metaphor on canvas | No current reference slide |
| "This line triggers this rule and this fix" | Trace across panels | `#actions-linting` `awl` |
| "Outcomes improve together over time" | Animated dashboard | `#turn-workflow-to-value` `tv` |
| "Here is what the data shows" | Measured chart that animates into evidence | `#fuzzy-schedules` `fzs`, `#week-of-daily-runs` `fzw`, `#continuous-web-accessibility` `a11y`, `#how-prs-land` |
| "The old way vs the new way" | Side-by-side race / strike-out | `#merge-fast-unslop-daily`, `#its-ok-to-noop` `nop`, Trust the process `tp` |
| "This scales to a fleet" | Dense canvas grid | `#hyperscale-agentics` `hyp`, `#aw-maintenance` `mnt` |
| "Grade the process, not just the output" | Drillable unit chart by question | `#the-grader-catalog` `gcat` |
| "Explore it yourself" | Clickable explorer | `#for-pms` `pm`, `#continuous-web-accessibility`, `#work-queue-modeled` |
| "Related facets" | Static figure + fact list series | `ops-visuals.js` panels on the docs landing page (no deck slide uses it now) |
| "Config scope, step by step" | Boundary map with streaming packets | `#opentelemetry` `otx` |
| "A turning-point idea" | Concept manifesto | `concept-style.md` |
| "How to use a tool" | Guide board | `guide-style.md` |
| "Who uses it" (customer logos) | Brand Grid | `brand-grid.md` |

## Archetypes

### Code ↔ consequence split

- **Layout:** file panel left (tab with filename, numbered lines, syntax spans), resulting run/diagram right; optional footer strip (`gha-foot`) tying it to gh-aw.
- **Mechanics:** tag each code line *and* each diagram part with `data-s="<stages>"` (space-separated, so one line can light several stages). One `show(s)` toggles `.focus` on the slide and `.hl` on matching parts; CSS dims everything else.
- **Why:** the eye jumps between cause and effect with no narration needed.

```js
const parts = [...el.querySelectorAll("[data-s]")];
const show = s => { stage = s; el.classList.toggle("focus", s > 0);
  for (const p of parts) p.classList.toggle("hl", p.dataset.s.split(" ").includes(String(s))); };
// enter(dir) { show(dir < 0 ? LAST : 0); }  onNext: if (stage >= LAST) return false; show(stage + 1); return true;
```
```css
.x.focus :is(.x-ln, .x-box) { opacity: .35; }  .x.focus :is(.x-ln.hl, .x-box.hl) { opacity: 1; }
```

### Transform pipeline

- **Layout:** 3–4 stages left → right (prompt → Markdown → lock file → result) or authored vs compiled files side by side (`nz`), with chips naming each fix.
- **Mechanics:** a fix table (`FIXES`: source line, output line, chip) drives synchronized highlights; typed text for the input stage; a phase table for timing.
- **Why:** shows the compiler or agent as a visible transformation, not a black box.

### Router / hub fan-out

- **Layout:** request bubble left, hub with numbered steps centre, stacked destination rows right, curved SVG wires between.
- **Mechanics:** a loop types a request, advances `stage`, lights one route (`.gd-wire.on`: blue flowing dash). Adaptive variants add one column per run and update per-model success counts.
- **Why:** turns "it picks the right X" into a spatial choice the audience watches happen.

### Swimlane hand-off loop

- **Layout:** 2–3 labelled lanes (schedule · agents · people), octicon nodes and pills, a measured stats strip or before/after card beside it. 1800×600 SVG.
- **Mechanics:** `aw.lanes`, `aw.edges` and `aw.process` (see `mechanics.md`); the token travels each edge, arriving lights the node and lane. Use `aw.cues` when the cycle branches (a gate rejects, a candidate dies). gh-aw factors the card variant into `polishLoop(cfg)` (grep `const polishLoop`); build an equivalent builder when the story is "agent files issue → Copilot fixes → a card row flips before → after": config supplies lanes, labels, rows, chips and stats; it returns `{ svg, stats, enter, tick }`.
- **Why:** asynchronous collaboration becomes a visible relay; the flipping card ties the loop to one shipped change.

### Boundary map with travelling packets

- **Layout:** one SVG (`viewBox 0 0 1700 700`) with zones (VM, host, firewall, destinations) as rounded regions; wires cross boundaries only at gates.
- **Mechanics:** gh-aw's enterprise helpers (grep `const xStage`) are the model; port the idea: parts carry `data-s` (step lit) and optional `data-e` (step it goes dark); `<path data-p="k">` spawns a packet that travels to arrive at step `k`. `xStage(svg, n, every, hold, onStep)` returns `{ enter, tick }`; escape text with `xEsc`. `.xsv [data-s]` rests at `.2` opacity, `.on` is 1, `.on.now` gets a soft glow in `--hc`.
- **Why:** where data may and may not flow is the whole security argument; showing it moving makes it stick.

### Scenario console

- **Layout:** scenario strip (selectable), a terminal (`header` with three dots + title), a defence-layer list that stamps BLOCKED/CAUGHT, standards chips (OWASP).
- **Mechanics:** a per-scenario event plan (`in` untrusted input, `cmd` typed command, `blk` block at a layer). Typing is driven from `tick` using `CracktroDeck.now()`; delayed callbacks capture a generation counter so a scenario switch or tour jump cannot land stale effects:

```js
const g = gen; setTimeout(() => { if (g !== gen) return; /* stamp the layer */ }, PK);
```
- **Why:** attacker intent and the exact layer that stops it appear in one frame.

### Physical metaphor on canvas

- **Layout:** a protected core centre, one visible shape per defence layer around it, attacks flying in and stopping at the layer that catches them; label each layer on the picture, not in a legend. Prefer gates in series (Transform pipeline) when the layers are sequential pass/fail checks rather than nested protection.
- **Mechanics:** canvas redrawn in `tick`; **bake static glows into offscreen sprites once** (`bake(w, h, paint)`), never `shadowBlur` per frame (`perf.md`). Use `font(role)` for canvas text.
- **Why:** "defence in depth" becomes a memorable picture rather than a list.

### Trace across panels

- **Layout:** two source files left and right with findings panels below them, a rule card centre; the peak bridges matching findings with one fix label each.
- **Mechanics:** a stage-sized SVG overlay (`viewBox 0 0 1920 1080`) draws wires from each flagged source line through its rule to its finding; `tick` fires the rules in turn, `onNext` skips to the finished cascade, and `still()` draws the peak.
- **Why:** static analysis reads as a traceable path from code to fix.

### Animated dashboard

- **Layout:** 4 KPI tiles over 3 aligned chart panels sharing one time axis, a week counter, a caption.
- **Mechanics:** **one progress variable** drives clip widths, cursor dots, guide lines, KPI numbers and the counter; `onNext` skips to the end if the presenter is ahead; `.done` lands at the finish with one `sfx` cue.

```js
const p = clamp(((t - t0) / 1000 - START) / DUR), w = (1 - (1 - p) ** 2) * (N - 1), x = xs(w);
clips.forEach(r => r.setAttribute("width", x + 12));
onNext() { if (!t0 || done) return false; t0 = Math.min(t0, now - (START + DUR) * 1000); return true; }
```
- **Why:** several outcomes advancing in lockstep read as one story.

### Measured chart that animates into evidence

- **Patterns:** a hypothetical state morphs into measured data (`fzs`: every workflow at `0 0 * * *` spikes, then eases to its real hashed time); a heat map with an hour playhead revealing columns and summing totals (`fzw`); bars that grow with a stagger; a timeline whose dots are buttons (`a11y`).
- **Mechanics:** custom SVG on a wide `viewBox`, `ease = u => u < .5 ? 2*u*u : 1 - (-2*u + 2) ** 2 / 2`; CSS bar growth:

```css
.x-b { transform-box: fill-box; transform-origin: bottom; transform: scaleY(0); }
.active .x-b { animation: du-grow .6s cubic-bezier(.3,1.3,.4,1) forwards; animation-delay: calc(.6s + var(--i) * 60ms); }
```
- **Rules:** label measured vs illustrative parts separately; add a `content-rules.md` Exception and a `refresh/<slug>.md` (`data-refresh.md`); tabular figures for numbers; regressions get a dashed orange outline, not colour alone.
- **Story:** choose the idiom, step order and annotations with `data-stories.md` (task-to-idiom table, layer order data → reference → statistic → highlight → annotation, recipes).

### Stepped timeline and crew clusters

- **Timeline:** `aw.history({ events, width, height, onEvent, onProgress })` (runtime) lays dated events on a horizontally scrolling rail with month and year ticks, alternating cards, a big flipping month date and compressed gaps; wire `enter: d => hist.reset(d)`, `tick`, `onNext: () => hist.next()`, `onPrev`, `onKey: e => hist.key(e)` (A plays, `.` finishes; P, Home and End stay deck keys); `big: true` marks announcements (`#road-to-ga`).
- **Activity grid:** `aw.activity({ start, counts, caption, unit })` (runtime) draws a GitHub Insights-style contribution card, one square per day in quartile greens with a running total; drive it from the timeline with `onProgress: (u, date) => act.show(date)` so squares fill and the newest glow as the date moves (`#road-to-ga`, measured commits per day).
- **Crew (teams):** `aw.crew({ groups: [{ name, color, host, hostLabel, cols, members: [{ login, mascot, role, engine, weight, colors }] }], layout, stack, legend })` draws teams as floating bubbles with spring physics and pointer repulsion; people resolve through `aw.who`, so the layout's `people` mode decides mascots or GitHub avatars (starter deck `#feature-crew`).
  - Clusters (default `layout: "clusters"`): one tinted box per group, name in the group colour and a member count pill; `weight` sizes bubbles. `stack: true` stacks consecutive one-member groups two per column to save width. A group's `cols` sets its bubble columns (default half its members, at most 4); one row (`cols` = member count) frees height for larger cells.
  - Rows (`layout: "rows"`): one labelled row per group (tag, count, host) with members spread in a gentle zigzag, e.g. an established crew above its newcomers.
  - Hosts: a group's `host` (an `aw.who` person or engine) shows as a chip under its name, labelled `hostLabel` (default "Hosted by"), for a lead, sponsor or owning org.
  - Rings: each bubble spins a glowing comet ring in its group colour; a member's `colors` (up to 8) splits it into a multi-hue ring, keyed by `legend: [{ label, color }]` (top right), e.g. which repositories a person contributes to.
  - Motion: boxes, tags and bubbles pop in staggered when the slide becomes active; reduced motion keeps everything still. Call `reset()` in `enter` and `tick(t)` in `tick`. Long group names ellipsize in narrow boxes.
- **Rules:** a timeline of measured dates needs a `content-rules.md` Exception and a refresh plan; a crew slide is illustrative unless its sizes are measured.

### Side-by-side race / strike-out

- **Layout:** two lanes (slow/old vs fast/new) on one cycle (`CYC`), each with its own timing constants; or four cases where the invented output is struck out and the honest alternative lit (`nop`).
- **Mechanics:** one cycle clock, per-lane offsets; rejected items get `text-decoration: line-through` + muted or orange colour + a text label.
- **Why:** contrast persuades faster than a list of benefits. Pair blue vs orange (or blue vs green with labels), never red vs green.

### Dense canvas grid

- **Layout:** a central field of small cells (repos), telemetry sinks and outcome cards around it, a return lane closing the loop, a scale ruler stating what one cell stands for.
- **Mechanics:** per-cell state in typed arrays (`Uint8Array(MAX * MAX)`), waves sweep cells per phase, particles report to sinks, counters accumulate.
- **Why:** fleet scale is felt spatially; the ruler keeps it honest.

### Drillable unit chart by question

- **Layout:** a schematic record strip (the thing being measured) above one cell per measurement (a `<button>`) in a single block, which morphs into one column per question over a shared baseline; direct labels under each column give count, the question in plain words, and what it reads; clicking a cell opens its detail card.
- **Mechanics:** cells keep identity (`transform: translate()` with a per-cell `--d` delay) so the sort is visible; `section.dataset.step` drives a lit-all peak callout, then a dim-the-rest defaults ring, purely in CSS; counts are computed from the data array, never typed; a Show evidence excerpt pins the scope of the record.
- **Why:** a large reference becomes one claim about the record (everything here reads it, and how) while every item stays one click away.

### Clickable explorer

- **Mechanics:** real `<button type="button">`s built with `h()` (`onclick` attr or `addEventListener`), `aria-pressed` kept in sync, keyboard equivalent through `onNext`/`onKey` (Space/Backspace switch tabs) so presenters never need the mouse; also react on `focus`.
- **Why:** invites the audience to explore after the talk without breaking the presenter flow.

### Static figure + fact list series

- **Layout:** SVG figure one side, kicker, heading, tag, 3–5 staggered fact rows (`--i`) and one operator note; several slides share the frame and a data object (`window.AW_OPS_VISUALS` from `ops-visuals.js`, also used on the docs landing page).
- **Why:** comparable facets read as a set; no animation needed when the diagram already explains.

## Technique cookbook

- **Build DOM** with `h(tag, attrs, ...kids)`; set CSS variables through attrs (`{ "--i": 3 }`) for staggers.
- **Build SVG** as a markup string assigned to `svg.innerHTML` (`h()` creates HTML only), then query nodes by id. Prefix ids per slide (`${P}Lane0`) so several instances can coexist. Escape text (`xEsc`).
- **Icons:** `aw.icon(name, x, y, size, fill)` (runtime) emits `<g transform="translate(...) scale(size / grid)">` from `aw.icons` (Octicons plus engine marks; add paths there when a slide needs another); gh-aw slides alias it as `ico` and its table as `OCTI`. Canvases use the deck code `octicon(ctx, "repo-16", …)`.
- **Agents** (runtime `aw`): draw one engine per slide from `aw.pickEngine()` (gh-aw: `pickAgent()`), calling it with the workflow's declared engine (`pick(row.engine)`): the default layout `engines: workflow` returns that engine, `engines: random` (gh-aw) a seeded draw for engine diversity; as `aw.agent({ id, x, y, w, label, engine })` (a bare disc and mark, or disc plus icon, via `aw.badge`); nodes for the Copilot coding agent itself (assignee, PR author) keep `engine: "copilot"`. **People:** `aw.developer`/`aw.maintainer`/`aw.contributor` draw only the mascots `assets/avatars/{mona,ducky}.jpg`, clipped to a circle (pass `clip` to share one `aw.avatarClip(id)`); output boxes `aw.box`, edges `aw.wire` with `aw.arrows(prefix)` markers (a single custom marker: `aw.arrow(id, fill, size)`).
- **Travelling dot:** cache `len ||= path.getTotalLength()`, then `getPointAtLength(u * len)` each tick.
- **Timing:** drive everything from `tick(t)` (slide clock; paused outside the slide and during tour parks). Throttle discrete changes (`if (t - last < 110) return;`). Phase tables (`PH`, `SEQ`, `STEPS`) beat nested timeouts; if you must `setTimeout`, guard with a generation counter.
- **Typing effect:** store `{ el, text, start, n }`, and in `tick` reveal `text.slice(0, (now - start) / msPerChar)`.
- **Restart a CSS animation:** remove the class, read `offsetWidth`, add it back.
- **Sound:** one `sfx` cue per meaningful event (`sfx.pop(i)` on reveal, `sfx.block`, `sfx.review` at completion); skip sounds when the slide is not `.active`.
- **Reduced motion:** check `CracktroDeck.reducedMotion()` and render the finished state (`still()`), never `matchMedia` directly.
- **Accessibility:** composite visuals get `role="img"` and a full `aria-label` sentence; decorative line numbers and arrows `aria-hidden`; interactive parts are real buttons.
- **Shared vocabularies:** build one class family per recurring element and reuse it before inventing another. gh-aw's: `.slide-head` + `.kicker` (title block), `gd-*` (guide boards, wires, ✓/✗), `fm-*` (runtime base: lanes, wires, tasks, pills, outputs, dots) / `mra-*`, `xsv` / `xcap` (staged enterprise SVG and caption), `cn-l`/`cn-r`/`cn-lo`/`cn-ro` (runtime horizontal enter/exit keyframes), `du-grow` (bar growth).

## Anti-patterns

- Bullet lists or paragraphs as the main visual; more than one idea per slide.
- Multiple accent hues, rainbow gradients, red/green opposites (`brand.md`).
- Looping `box-shadow`/`filter` animations, per-frame canvas `shadowBlur`, per-frame layout changes, unbounded timers (`perf.md`).
- Numbers without an `ILLUSTRATIVE`/`MEASURED` label, or measured data without a refresh path.
- Real people, handles or avatars; copying another slide's content instead of its technique.
- Hard-coded stage positions computed from `getBoundingClientRect` without converting from the scaled stage (draw overlays in a `viewBox 0 0 1920 1080` SVG instead).

## From pattern to slide

1. Choose the archetype; watch its gh-aw reference, then read the slide block and its CSS in gh-aw's `deck.js` (grep the prefix in the `styles` section).
2. Pick an unused CSS prefix; write the `// <Title>: <summary>` comment, `resetIndex()`, the slide object (`group`, `id`, `notes`, `el`, `enter`, `tick`, `onNext`/`onPrev`).
3. Add the `slides.md` section, voice clip and notes per `SKILL.md`; `node --check`, preview the `.stage` at the step carrying the message, run the tests and, for animated slides, the `perf.md` guard.
