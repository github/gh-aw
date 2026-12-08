---
name: cracktro
description: Edit, preview, and verify a standalone interactive cracktro talk deck (slides, SVG diagrams, transitions, WebAudio sound, skins, voice track, speaker notes); on first use in a repository, discover its docs layout and can generate a default deck of its agentic workflows.
---

# Cracktro talk deck

Use Claude Opus 5.5 (`claude-opus-5.5`) for deck work, including subagents.

A deck of horizontal bands, published at the layout's `url`. The engine now lives in [Cracktro](https://github.com/githubnext/cracktro); for other repositories, see Install in another repository.

## Deck layout (mandatory, first)

- Read `.github/cracktro.md` at the repository root: front matter `deck` (deck folder), `slides` (slide list), `serve` (preview root), `url` (published deck), then docs system, deployment, preview, integrations and publishing steps.
- Missing: this is the first run here. Follow `setup.md` to explore the docs system and deployment and write it (confirm with the user) before any other step; never assume a layout.
- Talk sources live wherever the layout's `slides` names; never assume a folder. `slides.md` in these skills means that file and `refresh/<slug>.*` the `refresh/` folder beside it (shared helpers `refresh/{repo,brand,evidence,outcomes}.*` stay in the skill).
- Deck paths in these skills are gh-aw's layout (`deck` = `docs/public/cracktro`, `serve` = `docs/public`, Astro docs in `docs/`); substitute yours. Skip steps for integrations the layout marks unavailable.

## Repository context (mandatory)

- Never hard-code the repository slug, owner, Pages URL or base path in commands, scripts or skill text; resolve them from context.
- Repository: shell `. .github/skills/cracktro/refresh/repo.sh`, per-slide Node helpers `import { repo } from "<path from helper to skill>/refresh/repo.mjs"` then `repo()` where the slug is needed (order: `$REPO`, `$GH_REPO`, `$GITHUB_REPOSITORY`, `gh repo view`, `origin` remote). Write `-R "$REPO"`, `repos/$REPO/...`, `repo:$REPO`.
- Skill paths: `.github/skills/<skill>/` means that skill's directory (`.agents/skills/<skill>/` after `gh skill install`); run scripts from your checkout root, which they resolve with `git`.
- Published URL: the layout's `url` (gh-aw: `site` + `base` in `docs/astro.config.mjs`, from which the docs integration builds absolute slide URLs).
- Name another repository's slug only when a slide measures or credits that repository (Scan · Fix · Learn: `dotnet/runtime`; wizard: `githubnext/gh-aw-wizard`).

## Agent navigation and maintenance (mandatory)

- A `#### Frozen` field (front matter, first; its reason) locks a slide: automatic passes (ranking, remakes, reorders, regularization) never edit, move or remake it; only an explicit request naming it does.
- A `#### Rank` field (last; agent-only, never published) stores a slide's story-rank scores and a fingerprint of its code and fields: read it instead of re-judging; only `story/rank.mjs store` writes it, and a changed slide's Rank goes stale by itself (`story-rank.md`).
- Find slides in `slides.md` by Id; link them as `#<id>` (stable; never `#N`, the layout is two-dimensional). Read the Summary before opening `deck.js`.
- When you add, remove, move, rename a slide or change its message, update its `slides.md` section (Summary, Keywords, Captions and any Visualization) in the same change. Summaries are public, durable takeaways without aging counts or dates; band headers start `Band header (<band>):`. Keywords are required, comma-separated, accurate search terms (synonyms, acronyms, option and pattern names); JSON-LD publishes them and the deck's `/` search matches them.
- Adding a slide or changing its Captions requires its recorded voice in the same change (test-enforced): follow `voice.md` "When slides or captions change" (`voice.mjs build --python "${VOICE_VENV:?set VOICE_VENV to the existing trusted venv}/bin/python" --slides <id>`; see [venv setup](voice.md#setup-once-per-machine); `check` must print "voice track in sync") and commit `voice/<id>.webm` with `voice/index.js`. Removing or renaming a slide removes or renames its clip. Only if the build is blocked, say so in the PR.
- Never copy slide lists, numbers or summaries elsewhere (`index.html` included): the docs build and dev server inject every row into JSON-LD `hasPart` and the head `AGENT GUIDE` slide index (`@slide-index-begin`/`-end`); an invalid row fails the build.
- For speaker notes, load `speaker-notes.md` (concise, research-informed What/Why/When cues for technical newcomers; keep evidence caveats).
- Before public content, read `content-rules.md` and People and mascots; verify via Preview loop and Tests; publish per Pull requests (slide screenshots).

## Files

gh-aw's layout shown; substitute your `deck` and `slides`.

- `docs/public/cracktro/index.html`: loads `ops-visuals.js`, `runtime.js`, `deck.js` (classic `defer` scripts; `file://` works); paints the inline loader `#cracktro-loader` before scripts run (HTML/CSS only; `--ld-*` per `theme.md`; `create({ loader })`; matches `scaffold.mjs`, test-enforced); holds SEO/Open Graph/Twitter meta (absolute published-deck URLs) and an `AGENT GUIDE` head comment (grid, `#<id>`, DOM, keys, generated slide index; never the literal JSON-LD script tag): update it when navigation changes.
- `docs/public/cracktro/og-image.png`: 1200x630 title-slide social card, UI hidden; keep it outside `assets/` (avatars only).
- `docs/public/cracktro/runtime.js`: `window.CracktroDeck` from the pinned release (`engine.mjs`). Run `make prepare-cracktro`; do not edit generated files.
- `docs/public/cracktro/deck.js`: about 950 KB: deck CSS, slides, prompts, themes, bands, synth. **Never read it whole.** `grep -n` `// ---------- <section> ----------` and `// <Slide title>` markers, then `view_range`.
- `docs/public/cracktro/assets/avatars/{mona,ducky}.jpg` and `mona-full.png` (full-body Mona): the only assets a test allows. Diagrams are inline SVG in `deck.js`.
- The layout's `slides` file: ordered slides: Heading, optional Frozen (lock reason), Notes (`illustrative` or empty), Summary, Keywords, Captions, optional agent-only Visualization and Rank (stored story rank); band headers included.

Optional tail: `## More files` (fonts, tests, parser, README), `## Layout` (`deck.js` markers, helpers, `create` options), `## Slide object` (fields, hooks; test-enforced `experimental` labels).

## Verify and publish

Use the layout's Preview and Integrations entries. In gh-aw, run `make prepare-cracktro` before a static preview and `node --check` on edited deck scripts. Validate the deck with `docs/tests/talk.spec.ts`. See [Preview loop](#preview-loop) for navigation checks and stage captures, [Tests](#tests) for build and browser requirements, and [Pull requests](#pull-requests) for changed-slide screenshots. For runtime upgrades or new motion, follow [perf.md](perf.md).

Keep private data and real people's identities out of public slides, notes and comments. Follow [People and mascots](#people-and-mascots) and the task-specific [reference files](#reference-files-load-only-what-the-task-needs) before editing.

<!-- instruction-prefix-end -->

## Reference files (load only what the task needs)

| File | Load when |
|---|---|
| `setup.md` | First run in a repository (no `.github/cracktro.md`), or the docs system or deployment changed: discover and write the deck layout. |
| `default-deck.md` | No talk yet (scaffold starter only) or asked for the default deck: research the repository, inventory and cluster its agentic workflows and Actions, mine data and evidence, design skin and synth, tell the story. |
| `storytelling.md` | Generating, reworking or refreshing a workflow slide or band: intent, evidence, narrative discovery, creative concepts and editorial review stages (`story-*.md`, loaded per stage), dossiers validated by `story/check.mjs`. |
| `mechanics.md` | Changing bands, slide order, `group`, navigation, transitions, backgrounds, audio or SVG process flows (`aw.lanes`/`aw.edges`/`aw.process`/`aw.cues`). |
| `content-rules.md` | Adding public text, data, avatars or images; per-slide Exception bullets for measured data. |
| `workflow-prompts.md` | Adding or refreshing a slide's `/agentic-workflows` prompt (`PROMPTS`, phone dialog); prompt mining and PR/task/session references. |
| `data-refresh.md` | Adding, changing or refreshing a data slide; refresh mini-skills and the slide→`refresh/<slug>.md` index. |
| `refresh/evidence.md` | Adding (encouraged), checking, re-pinning or mining a Show evidence excerpt (workflow source, or a generated item with its outcome); regenerate with `refresh/evidence.mjs`. |
| `brand.md` | Any colour, gradient, glow, title or font change; brand/Primer palette, semantic hues, regularization pass. |
| `concept-style.md` | Adding or restyling a concept slide like The factory mindset or Trust the process (`aw.concept`, `aw.conceptTheme`, `aw.tiles`, `aw.race`: light header-less row, problem/answer statements, one live metaphor, horizontal split motion). |
| `brand-grid.md` | Showing customer or product logos (`CracktroBrandGrid`): logos only on pure white, one brand per customer, scale-adaptive layout and choreography; brand rules via the `brand-guidelines-research` skill. |
| `guide-style.md` | Adding or restyling a guide slide like the `/agentic-workflows` router, authoring loop or persona optimization (column under Turn Intent to Workflows, title block, one looping board, blue accent). |
| `slide-patterns.md` | Designing a new slide or reworking a weak one: generic layout archetypes, step engines and visual techniques, each illustrated by a slide in the gh-aw reference deck (https://github.github.com/gh-aw/cracktro/). |
| `data-stories.md` | Designing or reviewing a slide that carries numbers (chart, heat map, funnel, dashboard): research-backed rules for story arc, encoding, attention, animation, honesty, colour and accessibility, data story recipes and a review checklist. |
| `visual-language.md` | Choosing or reviewing a data slide's visualization: analytical intents, visual narrative patterns, techniques, composition, animation, the layout `visualization` preference, the `#### Visualization` slide field and the visualization inventory (`story/check.mjs --visuals`). |
| `story-rank.md` | Ranking slides by storytelling quality (`story/rank-extract.js`, `story/rank.mjs`, weighted rubric; scores stored per slide in `#### Rank`, judged again only when a slide changed) to pick the weakest for a remake, always one child session per slide, never inline (keeps context small; at most two at a time); band arc pass to make one band a coherent story. |
| `asset-generator.md` | Setting up or using the `asset-generator` MCP (og/social cards, wallpapers, charts, `create_slide_deck`); where outputs may live. |
| `voice.md` | Adding, removing or renaming a slide, changing Captions or voices (mandatory); rebuild the voice track. |
| `theme.md` | Adding or changing a skin (T looks) or fonts (`TYPE`). |
| `perf.md` | Upgrading the runtime or adding animations, timers or `tick` work; run the performance guard before and after. |

## People and mascots

- Never use a real GitHub user's avatar, handle or name for a person in slides, notes or comments; never fetch `github.com/<login>.png`.
- Layout `people` (`.github/cracktro.md`, mirrored by `scaffold.mjs` into `<meta name="cracktro-people">`): `mascots` (default; gh-aw) draws every person passed to `aw.who`/`aw.crew` as Mona or Ducky and ignores logins; `github` (opt-in, only with consent) shows `@login` and its GitHub avatar. Slide text never names people either way.
- People are only the fake users (GitHub mascots) `mona` (maintainer) and `ducky` (external community contributor), from `assets/avatars/`. A `Developer` is either: mix them across slides; use both for two developers.
- Follow https://brand.github.com/graphic-elements/mascots: mascots sparingly, never as logos or on serious topics (security, enterprise, money); use role icons there.
- Never generate or redraw mascots. Avatars are 160x160 clips of brand.github.com 3D art (`mona.jpg`: dark-mode purple Mona, `mona-2026-versions.png`; `ducky.jpg`: middle Ducky, `mascots-03.png`), background `#0d1117`, never white.

Core rules (`content-rules.md`): everything is public; no real people; no 40-hex SHAs (except evidence permalinks) or private repos; the only URLs are `https://github.github.com/gh-aw/introduction/overview/`, the For PMs source link `https://github.com/chrizbo/agentics-beyond-code`, the Go Fan example link `https://github.com/github/gh-aw/pull/42945`, Show evidence permalinks (`content-rules.md`) and the repo-widget star endpoint `https://api.github.com/repositories/` (https pages only), plus the BYOK slide's fictitious `myrouter.example.com` base URL as code text and the runtime's `people: github` avatar base `https://github.com/` (unused here); speaker notes of illustrative slides must match `/illustrative|synthetic|simulated/i`.

Brand (`brand.md`): neutral canvas and text with one accent hue per slide; titles solid `#f0f6fc` or a single-hue gradient, never rainbow; Mona Sans at `"wdth" 100`, Monaspace for code and labels.

Colour accessibility: never use red/green alone for opposing states (pass/fail, allowed/blocked): colour-blind viewers confuse them. Use blue (`#4493f8`/`#79c0ff`) vs orange (`#db6d28`/`#ffa657`) and add a non-colour cue (label, icon, dash or strike).

## Preview loop

No build step (no injected JSON-LD or slide index). Serve the layout's `serve` folder, then open the deck in the browser canvas:

```bash
make prepare-cracktro   # gh-aw; the docs build and dev server do this automatically
python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public   # <serve>; run async + detached
# open http://127.0.0.1:4329/cracktro/#security   (/<deck relative to serve>/#<id>, id = slides.md Id)
```

After each edit:

1. `node --check` each edited `docs/public/cracktro/*.js`.
2. `location.reload()`, wait, screenshot.
3. Jump: click `[aria-label="Slide N"]` or set the hash.
4. Keys: dispatch on `window`: `dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',metaKey:true}))` (or `altKey:true`) changes slide; `key:'ArrowRight'` or `key:' '` (Space) runs in-slide steps.
5. Transitions: read `getComputedStyle(el).transform` ~200 ms after a move.

Screenshots are always 16:9; never capture the whole page (the canvas panel has any shape, fixed size). Capture the stage: `screenshot_page` with `selector: ".stage"` and `scroll_into_view_if_needed: false` (scaled 1920x1080 frame, no chrome). Check chrome (buttons, dots, minimap) in a separate full-page capture.

## Tests

Use the layout's Integrations entry; without tests there, report them as not run. gh-aw: run from `docs/` after `npm ci`: `npx playwright test tests/talk.spec.ts`. The config builds and previews (`npm run build && npm run preview`, `localhost:4321`, `<base>cracktro/`, Chromium `/usr/bin/chromium-browser`) and covers built JSON-LD; under `npm run dev`, check `curl -s "localhost:4321${BASE}cracktro/" | grep hasPart` (`BASE` = astro `base`, e.g. `/gh-aw/`). If `node_modules` is missing, report the tests as not run. The slide performance guard (`perf.md`) needs only Node and Chrome.

## Pull requests

A PR that adds or changes a slide must show it: upload a 16:9 `.stage` capture (Preview loop) of each changed slide, at the step carrying its message (often the last), into the PR description so it renders inline. Never commit screenshots. If you cannot upload images, say so there and ask the author to attach one.

## More files

- `docs/public/cracktro/fonts/`: Monaspace Neon plus its OFL licence. Mona Sans comes from `docs/public/fonts/`.
- `docs/public/cracktro/wizard.js`: `window.CracktroWizard`, a choose-your-own-adventure dialog replaying githubnext/gh-aw-wizard (W, dock button via `create({ wizard })`), loaded with `wizard-data.js` before `deck.js`. `wizard-data.js` is generated by `refresh/wizard.mjs` (`refresh/wizard.md`); never edit it by hand.
- `cracktro/captions.js`: kiosk closed captions (C), also read aloud by the voice (V: the recorded per-slide track in `cracktro/voice/`, else browser `speechSynthesis`; button disabled where unsupported), generated by the docs build and dev server (`build/`) from the `slides.md` Captions fields; not in `docs/public/`.
- `docs/public/cracktro/voice/`: generated kiosk voice track (`<id>.webm` per slide, `index.js` caption-hash table); maintain with `voice.md`, never by hand.
- `.github/skills/cracktro/tts/`: the voice generator (`voice.mjs`, `voice.py`, `voice.json`, `personas.md`, `voices/` reference clips); see `voice.md`.
- `docs/tests/talk.spec.ts`: Playwright tests of the deck, runtime, parser and built JSON-LD against `slides.md`.
- Skill folder, everything `gh skill install` ships (run from the checkout root; paths resolve from `.github/cracktro.md` via `build/layout.js`):
  - `engine.mjs`: verifies and stages the pinned v0.0.3 runtime, types, PDF writer, fonts and mascot avatars into an immutable `.engine-releases/<revision>/`, then updates the local `engine` link. `engine`, `.engine-releases/` and the generated files in the deck are not tracked. Mona Sans for the gh-aw talk still comes from `docs/public/fonts/`.
  - `build/`: `layout.js` reads the layout; `slides.js` parses `slides.md` and renders JSON-LD, captions and the agent-guide slide index; `integration.js` (Astro) applies them; `voiceFingerprint.js` stamps the voice track. gh-aw's `docs/astro.config.mjs` and `talk.spec.ts` import them from here.
  - `tts/`: voice generator; `perf/`: slide performance guard (`perf.md`); `refresh/`: shared data and evidence helpers (per-slide plans live beside the layout's `slides`); `story/`: story dossier checker and examples (`storytelling.md`); `starter/`: starter talk.
- `docs/README.md` "Interactive talk": user-facing description (keys, public-content rules).
- `linkedin/`: `editorial.mjs` helper (concept selection, conceptual deduplication against a `tools.ledger` table, deterministic view deep links) behind `.github/workflows/linkedin-editorial-agent.md`, which proposes LinkedIn carousel posts for human review; `README.md` holds its editorial policy and publishing evidence.

## Preview tips

- Canvas `evaluate_javascript` calls run one at a time; keep each under about 2.5 s (step with short waits) and never overlap them.
- Screenshots can catch a transition frame: wait about 1 s after the last step, re-capture until two match, and check the hash still names the slide (an extra Space past the last step moves to the next slide).
- Reaching a slide from a later one (`#finale` then `#<id>`) runs `enter(-1)`, which shows its last step: a quick way to check the message step. Reload to start at step 0.
- Helpers installed with `evaluate_javascript` (error collectors, jump functions) are lost on every reload; reinstall them.

## Install in another repository

Install the upstream skill into your repository (`.agents/skills/`). Themes, voice and speaker notes are reference guides inside it (`theme.md`, `voice.md`, `speaker-notes.md`):

```bash
gh skill install githubnext/cracktro cracktro --pin v0.0.3
```

Then, from the repository root:

1. Discover the layout: follow `setup.md` (docs system, static folder, Pages deployment, preview, integrations) and write `.github/cracktro.md`.
2. Scaffold: `node .agents/skills/cracktro/scaffold.mjs [--title TEXT]`. It copies the engine from the installed skill's `engine/` (`runtime.js`, `runtime.d.ts`, Monaspace and Mona Sans fonts, the mascot avatars; no network) into `deck`, and writes a starter `index.html`, `deck.js` and `slides` file only when missing, titled with your repository name. The starter (`starter/`) is a cracktro about cracktro: a tutorial on navigation, kiosk, drawing, prompting this skill, the voice, themes (`theme.md`), declarative sound and publishing; replace its slides with your talk. Rerun it after `gh skill update` to update the engine. Without a layout it stops; `--dir DIR` bypasses it.
3. Default deck (optional): follow `default-deck.md` to generate a talk about this repository's agentic workflows.
4. Preview per the layout's Preview entry; publish per its Before publishing entry.

Captions, JSON-LD and the agent-guide slide index come from `build/integration.js`: with Astro, add `import cracktroMetadata from "../.agents/skills/cracktro/build/integration.js"` and `integrations: [cracktroMetadata()]` (`serve` must be Astro's `publicDir`); other generators can call `build/slides.js` (`loadSlides`, `injectSlideMetadata`, `renderCaptions`) from their build. Without either, the layout marks them unavailable. The voice track (`tts/voice.mjs`) and performance guard (`perf/perf.mjs`) read the layout and run in place; `talk.spec.ts` is gh-aw's and must be written per repository. The shared helpers `refresh/repo.sh`, `refresh/repo.mjs`, `refresh/evidence.mjs` and `refresh/brand.mjs` (landing-page brand sniffer) name no repository.

Talk content to write yourself (never copy gh-aw's): `deck.js` slides, `ops-visuals.js`, `wizard-data.js`, `PROMPTS`, `TOURS`, the slide list, `voice/`, `og-image.png`, `content-rules.md` URL allowlist and per-slide Exceptions, `workflow-prompts.md` references, `refresh/<slug>.*` mini-skills and test evidence allowlists. Resolve the repository from context (Repository context) and set the canonical, Open Graph and Twitter URLs in `index.html` to the layout's `url`. Data slides: one `refresh/<slug>.md` per slide per `data-refresh.md`, mining your own workflows with `$REPO`.

## Layout (search for these markers)

| Marker | Contents |
|---|---|
| `---------- styles ----------` | Deck CSS string. Slide classes use prefixes (`atk-`, `mra-`, `eph-`, `bh-` band headers, ...); check a new prefix is unused. |
| `---------- helpers ----------` | From the runtime: `h(tag, attrs, ...kids)` DOM; `letters(text, cls)` per-letter headings (`l-grad`, `l-out`); `resetIndex()`; `font(role)` resolved `sans`/`display`/`mono` family for canvas text; `aw` (below). gh-aw aliases `pickAgent = aw.pickEngine()` (layout `engines: random`), `agDisc`/`agFg`/`agBrand`/`agAvatar` and `OCTI = aw.icons`, plus the shared `kpi(value, name, what, cls)` stat tile. |
| `---------- slides ----------` | One `{ ... slides.push({...}) }` block per slide after a `// Title: summary` comment. |
| runtime.js `agentic workflows` | `CracktroDeck.aw` (types `AW` in runtime.d.ts), for drawing workflows in every deck: `engines`/`brand`/`disc`/`fg`/`mark`/`name`, `pickEngine()` (a picker called with the workflow's declared engine: layout `engines: workflow`, the default, returns it; `engines: random` draws a seeded engine; mirrored by `scaffold.mjs` into `<meta name="cracktro-engines">`, read by `enginesMode()`); Octicons and engine marks (`icons`, `icon(name,x,y,size,fill)`; `fill` `null` inherits, `iconSvg`); SVG builders `agent`, `badge` (engine disc plus mark or icon), `developer`/`maintainer`/`contributor` (mascots only; throws otherwise), `avatarClip`, `box`, `pill`, `chip`, `wire`, `arrow(id,fill,size)` (one marker), `arrows` (blue/purple pair), `svg`; `ease`, `esc`; `people()` mode, `who(p,i)` person or engine label and face, seeded `rand`; HTML builders `history` (stepped scrolling timeline: `next`/`prev`/`play`/`key`/`reset`/`tick`), `activity` (GitHub Insights-style contribution grid filled up to a date: `show`) and `crew` (teams: grouped or row bubble clusters of people and engines with hosts, ring legend and pop-in); base `fm-*` CSS in `runtimeCss`. Use them instead of hand-drawn discs, markers, clipPaths or local `ease`/`esc` copies; slides alias them (`const ico = aw.icon`) or wrap them as local `agent`/`dev`/`box`. |
| `---------- sound:` | `CracktroDeck.synth({ music, sounds, … })` builds `sfx`: band `music` and named in-slide `sounds` as voice-event lists, or kit functions (`mechanics.md` Sound); `slide(dir, music, shift)` transposes `shift` semitones. |
| `---------- band themes ----------` | `THEME` per band (see `mechanics.md`). |
| `---------- start ----------` | `CracktroDeck.create({ width, height, css, slides, themes, bands, solo, prototypes, last, sound, tours, type, tokens, skins, skin })`; `TOURS` above it holds the hard-coded tours (`mechanics.md`), then `TYPE` (typography) and `SKINS` (`theme.md`); `slides` may be a factory of `{ h, letters, resetIndex, sound, current }`. |
| runtime.js `create`, `navigation`, `search`, `slide map`, `animated background` | Rows, headers, chrome; `go()`, keys, dots, notes, hash; `fz-` search; map; `THEME` canvas grid. |
| runtime.js `ink` | ZoomIt-style arrows/boxes: per-slide SVG in stage units (`s.ink`), dock `.drb` buttons, Ctrl+2/Ctrl+drag keys, Esc clears; spotlight (Ctrl+4, `.spot` overlay) and zoom (Ctrl+1, `stageXf()` on `.stage`; pans with the pointer until a click fixes it and enters draw mode), Esc leaves them first. |
| runtime.js `evidence` | Show evidence: a slide's `evidence: cfg` field pins a subtle icon-only button top right (`.evb-slot`, accessible name "Show evidence"); `evidence(cfg)` returns a `.evb` button a slide places itself (Patch to PR); `dialog.evd` shows the bundled excerpt (`kind` `yaml`/`markdown`/`diff`/`run`, or a generated item `issue`/`pull`/`comment`/`review`/`discussion` rendered as light Markdown with an `outcome` pill and a nested pinned `source` workflow excerpt under "Generated by"; `title`, `file`, `lines`, `first`, `mark`, `note`, `href`), holds the slide clock, ticks and CSS animations while open, traps Tab, and Esc/Close returns focus to the button; a linked presenter/audience window opens and closes the same panel (`evd` message). |
| runtime.js `Phone dialog` | `CracktroDeck.phone({ title, subtitle?, chip?, message, reply?, label?, time? })` opens one user message in a full-screen phone (GitHub app chat, `.awd*` CSS) over an inert page, swallowing deck keys, clicks and swipes; Esc, Done or the backdrop closes it and restores focus. Returns the close function; `phone.close()`, `phone.isOpen()`. gh-aw's workflow prompt lines use it (`workflow-prompts.md`). |
| runtime.js `timer` | ZoomIt-style break timer `dialog.tmr`: Ctrl+3, the slide map's top-bar button and Break timer row (B), or the kiosk dock `.tmb` (kiosk keeps running; rotation holds while open); opens and closes through `tmrMotion` (View Transition `cracktro-timer`, instant under reduced motion or without the API); Date-based countdown, interval only while open, ticks via `sfx.clock` (T toggles, `aw-timer-tick`), length in localStorage `aw-timer`. |

The stage is a fixed 1920x1080 frame (`W`/`H`) scaled to the window.

## Slide object

```js
slides.push({
  notes: "...",           // public What/Why/When cues; toolbar button or N
  group: "security",      // band id; picks the THEME; crossing groups slides up
  experimental: "lsp",    // optional .xbadge; label only from the feature's `cracktro` entry in pkg/workflow/data/experimental_features.json (test-enforced)
  key: "improvers",      // optional; pattern slide heading a column of examples
  under: "improvers",    // optional; hangs below the same-group slide with that key (mechanics.md)
  techno: 1,              // optional built-in techno bed level 0..1 (synth `techno`; rolls on until a slide without it)
  el: h("section", { class: "slide" }, ...),
  enter(dir) {},          // reset per-slide state; dir = 1 forward, -1 back
  tick(t) {},             // called every frame, ONLY for the current slide; t (like CracktroDeck.now(), never performance.now()) is the slide clock, stopped while a tour jump parks it
  onNext() {}, onPrev() {}, onKey(e) {}, // return true to consume (in-slide steps; ←/→/Space/Enter/Backspace, never ⌘/Alt+←/→)
  steps() {},             // required with onNext: [done, total] presses; done < total exactly when onNext() would consume →; drives the toolbar step pips
  still() {},             // optional; a looping or tick-built slide draws its finished frame for the PDF export (tick then pauses)
});
```
