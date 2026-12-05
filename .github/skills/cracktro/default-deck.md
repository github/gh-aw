# Default deck: a repository's agentic workflows, as a talk

Load when a user launches cracktro in a repository that has no talk yet (only the scaffold starter, or an
empty `slides` list), or asks for "the default deck" / "a deck about our workflows". Output: a complete deck
that tells the story of this repository's agentic workflows (AWs) and GitHub Actions: researched context,
clustered bands, one distinctive, evidence-backed story per AW (`storytelling.md`) with Show evidence, and a
skin and synth designed from the context.

Paths use gh-aw's layout; substitute the layout's `deck`, `slides` and skill directory.

## Rules

- Prerequisites: `.github/cracktro.md` exists (else `setup.md` first) and `scaffold.mjs` has run.
- Read-only research: `git`, `gh`, `jq`, `gh aw` read commands. Never dispatch, enable, disable or edit a
  workflow; never read secrets.
- Everything ships publicly (`content-rules.md`): no people, handles or avatars (mascots only), no private
  repository data. Visibility gate: `gh repo view "$REPO" --json visibility --jq .visibility`. Not `PUBLIC`:
  build every data strip as illustrative and say so, unless the user confirms the deck stays private.
- Never invent a number. A figure on a slide comes from a query recorded in a `refresh/<slug>.md`
  (`data-refresh.md`); anything else is labelled `ILLUSTRATIVE` and its notes match
  `/illustrative|synthetic|simulated/i`.
- Scratch goes to `$TMPDIR/cracktro-default/` (never committed): `context.md`, `inventory.json`,
  `clusters.json`, `raw/` (cached API output shared by child sessions), `stories/<slide-id>.json` (dossiers)
  and `stories/deck.json` (deck and band arcs).
- Gate after phase 4: show the context brief, cluster table, deck arc and each AW's thesis. Interactive: confirm with the
  user. Autopilot: state the assumptions and continue.

## Phases

| # | Phase | Output |
|---|---|---|
| 1 | Research the context and sniff the brand | `context.md` brief, `brand.json` |
| 2 | Inventory AWs and Actions | `inventory.json` |
| 3 | Recover intent and mine evidence (`storytelling.md` stages 1–2) | dossier `intent`, `evidence[]`; evidence ranges in `inventory.json` |
| 4 | Cluster, discover stories, compose the arc (stages 3–4) | `clusters.json`, dossier `narrative`, `deck.json` (gate) |
| 5 | Design the skin and synth | `SKINS`, `THEME`, `MUSIC`, `sound` in `deck.js` |
| 6 | Explore concepts and generate slides (stages 5–6) | dossier `concepts[]`, `metaphor`; `deck.js`, `slides`, `refresh/<slug>.md`, voice |
| 7 | Review, verify and publish (stage 7) | dossier `review`, preview captures, tests, PR |

## Execution contract

Follow [phases 1–4](#1-research-the-context) for repository research, workflow inventory, intent, evidence
and a coherent deck arc; use the phase 4 gate above before production. Then read [phase 5](#5-design-the-skin-and-synth)
for the skin and isolated sound, [phase 6](#6-generate-slides) for production and
[phase 7](#7-review-verify-and-publish) for editorial review, evidence, preview, tests and PR requirements.
Follow all seven phases; do not treat the later phases as optional.

When history or team composition supports the thesis, research public dated milestones and aggregate roles
with sources, windows and snapshots. Daily activity needs reproducible counts including zero days. Consider
`aw.history`, `aw.activity` and `aw.crew` via `slide-patterns.md` "Stepped timeline and crew clusters"; do not
infer causation, individual identities or unmeasured team size. Apply the layout's people mode and content
rules. Measured values need a refresh plan and content exception; label synthetic parts illustrative.

Keep the title slide first and alone in a header-less `SOLO` group, separate from `intro`; give it its own
`THEME` entry and include that group in the full tour. Every workflow story slide must set an `evidence`
config so the runtime shows its top-right button; an excerpt bundled in a data object alone does not create
the button. Add buttons to other measured or source-backed slides only when the pinned excerpt directly
supports their claim. Each workflow slide needs its dossier, slide metadata, speaker notes, refresh plan for
measured data, and voice when available. Run both story checks, applicable refresh and evidence checks,
preview every evidence-backed slide and open its button to verify the excerpt, and run layout-provided tests
and performance guard. Report unavailable validation; never invent evidence or dispatch workflows.

<!-- instruction-prefix-end -->

## 1. Research the context

Goal: know what the repository builds, for whom and how it works, before counting anything.

```bash
. .github/skills/cracktro/refresh/repo.sh
gh repo view "$REPO" --json name,description,repositoryTopics,primaryLanguage,languages,homepageUrl,visibility,createdAt,stargazerCount,licenseInfo
gh api "repos/$REPO/releases?per_page=5" --jq '.[] | {tag_name, published_at}'
gh api "repos/$REPO/labels?per_page=100" --jq '.[].name'
```

Read only what the brief needs: `README.md` (first screen), `CONTRIBUTING.md`, `AGENTS.md`,
`.github/copilot-instructions.md`, the docs landing page. Count activity for the window (default the last
30 days; keep the snapshot date): merged PRs, opened and closed issues, bot-authored vs human-authored shares
(counts only, never names).

Write `context.md`, at most 15 lines:

- Product: one sentence; Audience; Domain; Maturity (age, release cadence); Team shape (counts).
- Pain points the automation answers (from labels, issue titles, CONTRIBUTING).
- Tone: three words (for example calm, precise, playful).
- Visual motifs: three concrete images from the domain (for example circuit traces, tide charts, ledger
  lines); never logos or third-party marks.
- Sound mood: tempo, mode, texture (for example 92 bpm, dorian, soft pads with plucks).
- Thesis: one sentence the talk proves ("Agents keep <product> <promise> while the team <does what>").
- Brand: the product landing page and what `brand.json` found (primary, ramps, fonts); see below.

Sniff the product brand from its landing page: `homepageUrl`, else the product site the README or docs link
first (for an org of many repositories, the product's own site, for example `https://dotnet.microsoft.com/en-us/`).
Ask the user when no public landing page is evident; never guess one.

```bash
node .github/skills/cracktro/refresh/brand.mjs "<landing-url>" > brand.json
```

It reads the page and up to four same-origin stylesheets, then reports `primary`, colour `ramps`
(`--<family>-primary|shade-N|tint-N` tokens), the most frequent chromatic `colors`, `fonts`, and a `skin`
seed: `base` and `pal` from the primary's darkest shades, `accents` and `uiAccent` from the lightest
readable ramp tint (or primary); unreadable ramps are dropped and `uiAccent` falls back to a contrasting
neutral. Each accent keeps 4.5:1 on the base. Keep `brand.json` with the deck data; rerun it when the site changes.

When history or team composition can support the deck thesis, record dated public milestones and aggregate
team roles with sources, windows and snapshot dates. For an activity grid, collect reproducible daily counts
including zero days and state what is counted. Missing history or team evidence is unknown, not zero; do not
infer individual identities or claim workflow causation from repository-wide activity.

## 2. Inventory AWs and Actions

Agentic workflows (`.github/workflows/*.md` with a sibling `.lock.yml`; skip `shared/`, imports and
README-like files):

```bash
gh aw list --json                                  # workflow, engine_id, compiled, labels, on, source
gh aw health --days 30 --json                      # runs and success rates per workflow
```

From each source's front matter record: id, `name`, `description`, `on` (trigger kind: schedule, event,
slash command, label, manual; schedule in words), `engine`, `tools`, `safe-outputs` kinds, `permissions`,
`network`, `imports`, `source:` (upstream-managed), and the line ranges of `on:` and `safe-outputs:` for
evidence. Mark `status`: active (a run in the window), dormant, failing (success under 50%), uncompiled.

Plain Actions (`.github/workflows/*.yml` that are not `.lock.yml`): name, triggers, job count, notable
`uses:` (deploy, release, test, copilot-setup-steps). They are the conveyor the agents ride on; they get one
overview slide, not one slide each.

No AWs at all: the deck becomes "Our automation today" (Actions clusters) plus a finale proposing where AWs
fit, driven by the context's pain points; skip the per-AW mining and slides.

## 3. Recover intent and mine evidence

Per active AW, run `storytelling.md` stages 1–2 (Intent and Evidence researcher child sessions; batch several AWs
per session, share `raw/`). Intent first (`story-intent.md`): it decides which signals below matter. Then, in
the window, attribute outputs by the workflow footer (`gh-aw-workflow-id: <id>`) in PR,
issue and comment bodies, never by fuzzy title alone:

- Runs: total, success rate (`gh aw health`).
- PRs: opened, merged, median open-to-merge; issues: opened, closed, closed by a merged PR; comments or
  reviews posted; labels applied. Keep only the 2 to 6 signals that answer the dossier's `intent.questions`,
  levelled as activity, outcome or impact (`story-evidence.md`); add health, episode, adoption and value
  reports where the intent calls for them.
- One concrete sample: the latest merged PR or closed issue, as counts and a shortened title (no number on
  the slide, no people).
- Prompt provenance: the creating session's first message (`workflow-prompts.md`), also the intent source
  when the workflow has no `intent:` front matter.
- Evidence: one excerpt per AW, 3 to 10 verbatim lines of `on:` plus `safe-outputs:` from its `.md` at a
  pinned SHA, `kind: "yaml"` (`refresh/evidence.md`).

Respect caps: search stops at 1,000 results, so window by date; batch `gh api` calls; cache raw JSON in
scratch. Any number that does not reproduce on a second run is dropped, not rounded.

## 4. Cluster, discover stories and compose the arc

Cluster by job-to-be-done, from safe outputs first, then trigger, then name and description:

| Signal | Cluster (rename in the repository's vocabulary) |
|---|---|
| labels or comments on new issues/PRs, event trigger | Triage and intake |
| PR reviews or review comments | Review |
| scheduled `create-pull-request` | Continuous improvement |
| scheduled `create-issue` or discussions, reports | Research and reporting |
| tests, fuzzing, browsers, benchmarks | Quality |
| scanning, dependencies, firewall, threat findings | Security |
| docs or changelog edits | Docs |
| releases, deploys, incident follow-up | Release and operations |
| workflows that maintain workflows or instructions | Meta |

- 3 to 7 clusters. Merge clusters with one AW into the nearest neighbour or "More workflows".
- Each cluster is a band (`group`) with a header (`Band header (<band>):` in `slides`) naming the problem it
  solves. Inside a band, order AWs as a pipeline (intake before review before improvement) and, for more than
  6, make the strongest AW the column head (`key`) and hang the rest `under` it (`mechanics.md`).
- Over about 40 AWs: per-AW slides for the active ones with the most measured impact; the rest appear on the
  band's roster slide. Dormant and failing AWs appear on the inventory slide, honestly labelled.

Per AW, run stages 3–4 (`story-craft.md`): patterns, thesis, limits, structure, devices and beats in its
dossier. Then compose each band's arc and the deck arc in `deck.json` (`story-craft.md` §6). The skeleton
below is the default deck arc; per-AW slides take their headline from the thesis.

Deck skeleton (`deck.json` bands and slide ids; non-AW slides need no dossier):

1. Title: repository name and the thesis.
2. Context: what the repository builds and for whom; measured activity strip.
3. Inventory: every AW as a tile coloured by cluster, triggers on a 24 h clock (event vs schedule), counts.
4. One band per cluster: header (problem), then one slide per AW.
5. Hand-offs: where one AW's output is another's input (an issue filed by A, assigned by B, fixed by the
   coding agent, reviewed by C), from shared labels, footers and triggers.
6. Guardrails: aggregate permissions, safe outputs, network and threat detection across the fleet, with
   evidence.
7. Results: window totals that the per-AW refresh skills already measure (no new queries).
8. Finale: gaps (clusters without AWs, top pain points left), next workflows to add, the docs link the
   content rules allow.

Every slide states one claim as its headline (an outcome, not the workflow name); the workflow name is the
kicker. Band order and transitions follow the band arcs, not just the pipeline.

Where they support the arc, add a project-history slide and a team slide near Context. Choose evidence-backed
milestones, not a mandatory list of releases; show team roles and agents without implying an unmeasured team
size, ownership or contribution. If the evidence is insufficient, omit the slide or label a synthetic
visualization illustrative.

## 5. Design the skin and synth

Visual (`brand.md`, `theme.md`): one skin derived from `context.md` and `brand.json`, first in `SKINS`, named
after the product.

- Brand: `skin.base` and `skin.pal` set the dark canvas and glows, `skin.uiAccent` the chrome `--ui-accent`
  and title gradient hue; band accents come from `skin.accents`, matched to the semantic hues (`brand.md`),
  and never red against green for opposing states. The brand tints the deck; it does not replace the rules:
  neutral text, one accent hue per slide, no logos, marks or mascots of the product.
- Fonts: use a sniffed family only when it is OFL or similarly licensed and you ship it with its licence
  under the deck's `fonts/`; otherwise keep Mona Sans and Monaspace.
- Keep a neutral fallback skin (the starter's) second in `SKINS` for projectors and print.

- Pattern from the motifs: structured or infrastructure `grid`; data or science `dots`; security or
  compliance `cross`; writing or docs `lines`; calm or minimal `none`. Angle and `cell` echo the motif
  (diagonal for motion, wide cells for calm).
- One accent hue per band from the semantic hues; neutral canvas; titles `#f0f6fc` or a single-hue gradient.
- Check contrast with the `theme.md` command; never red against green for opposing states.

Synth: the scaffold ships no sound. Implement `Sound` from `runtime.d.ts` in a deck.js
`// ---------- sound: <summary> ----------` section (required `muted`, `toggle`, `cut`, `techno`, `slide`, `touch`,
`step`; optional `theme`, `unlock`, `clock`, `notify`) and pass it to `create({ sound })`.

- One WebAudio context created on the first gesture; a persistent `master` gain into a compressor and delay;
  a per-slide `out` bus that `cut()` fades and replaces, so themes never leak (`mechanics.md`, Audio
  isolation). Respect the mute state the runtime persists.
- `MUSIC`: one short loop per band from the sound mood (tempo, mode, texture); `title` and `finale` themes
  bookend; each band's `THEME.prog` shifts semitones along its slides so the band evolves.
- Map moods: calm or mature, slow pads, major or lydian; fast-moving, arpeggios, minor pentatonic; security,
  low drone with sparse bells; playful, square-wave plucks. Volume low; no samples, no fetched audio.

## 6. Generate slides

Per AW, run stage 5 (`story-delight.md`): at least three concepts, one selected, its metaphor expressed
through slide mechanics. Check the deck inventory (`node .github/skills/cracktro/story/check.mjs --inventory
"$TMPDIR/cracktro-default/stories"`) before selecting, so no two slides share a metaphor world.

Keep `deck.js` data-driven: one `AW` table (one row per slide: id, cluster, thesis, trigger, engine, safe
outputs, `MEAS` numbers, window, snapshot, sample, evidence config) and one `awSlide(row)` factory. Refresh
skills edit rows, never layout code. The factory is the five-star baseline; the selected concept lives in the
row's per-row hook (its own layout, steps and motion) whenever it is more than five-star.

`awSlide` baseline anatomy, 1920x1080, steps on Right/Space (one step per beat):

1. Kicker (workflow name, trigger chip, engine) and the thesis headline.
2. Flow: trigger, agent with its tools, safe outputs, human gate, outcome; animated SVG
   (`EDGES`/`SEQ`/`LANE`, `mechanics.md`), the AW's cluster accent.
3. Measured strip: `MEASURED · <WINDOW> · snapshot <date>` plus 2 to 4 numbers, or an `ILLUSTRATIVE` label.
4. A per-row pinned `evidence:` config that renders the top-right button; verify the button and excerpt in
   preview. Bundling an excerpt without passing it to the slide is not sufficient. Optional
   `/agentic-workflows` prompt line.

For a history or team story, use the runtime patterns in `slide-patterns.md` "Stepped timeline and crew
clusters": `aw.history` for dated milestones, optionally synchronized with `aw.activity` for daily counts,
and `aw.crew` for grouped roles and engines. Choose them only when they clarify the thesis. Follow the
layout's people mode and `content-rules.md`; for gh-aw, use mascots and never real identities. Measured
timelines, activity counts and crew sizes need reproducible sources, windows, snapshot, refresh plan and
content exception; otherwise label the corresponding part illustrative.

For every slide, in the same change:

- `slides` section: Heading `{#id}`, Notes (`illustrative` or empty), Summary, Keywords (workflow id,
  trigger, safe outputs, cluster, `show evidence`), Captions.
- Speaker notes per `speaker-notes.md`; a "Measured:" sentence names the window.
- `refresh/<slug>.md` (and optional read-only helper) for each measured strip, with the dossier in its
  `## Story` block, plus its row in `data-refresh.md` and its Exception bullet in `content-rules.md`.
- Evidence permalinks pinned with `refresh/evidence.mjs`; the test allowlist when tests exist.
- Voice clip when the layout marks voice available (`voice.md`).
- `TOURS`: `short` (title, context, inventory, one AW per band, finale) and `full`; include the solo title
  group explicitly in `full`.

Replace the scaffold's starter slides; keep `index.html` meta pointing at the layout's `url`.

## 7. Review, verify and publish

- Editorial review (`story-review.md`) per slide in a fresh Editor session, then the deck pass; apply its
  change requests. `node .github/skills/cracktro/story/check.mjs "$TMPDIR/cracktro-default/stories"` and
  `node .github/skills/cracktro/story/check.mjs` (persisted `refresh/` blocks) exit 0.
- `node --check` each edited JS file; `node .github/skills/cracktro/refresh/evidence.mjs` exits 0.
- Re-run each refresh query once and compare with the slide's numbers.
- Preview loop (`SKILL.md`): open every slide, step to its last step, capture `.stage`; on each
  evidence-backed slide, open the top-right button and verify its highlighted excerpt and source link. Check
  the skin cycle (T) and sound toggle; no console warnings from `create` (tours, ids).
- Tests and the performance guard (`perf.md`) when the layout marks them available; otherwise report them as
  not run.
- PR per `SKILL.md` Pull requests: inline captures of the title, inventory, one slide per band and the
  finale; list the context brief, cluster table, deck arc and story inventory in the description; name every
  illustrative strip.
