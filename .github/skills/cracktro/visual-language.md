# Visualization pattern language

Load this when you choose, build or review a slide that carries data (stage 5 of `storytelling.md`, the
"Data slides: visualization concepts" section of `story-delight.md`, and the stage 7 tests in `story-review.md`).
It names what a visualization is for, how its states unfold and how it is drawn, using the canonical ids of the
`#### Visualization` slide field and the visualization inventory. `data-stories.md` holds the encoding,
attention, animation, honesty, colour and accessibility rules that every option here must pass; this file
helps you find options worth testing against them.

Evidence tags: **[E]** an empirical finding measured in the cited study; **[H]** a framework, taxonomy or expert
heuristic (descriptive, not tested for effectiveness); **[A]** a Cracktro adaptation for presenter-driven,
animated SVG slides, which no source tested. Never present [H] or [A] as [E].

## Layers: one taxonomy

A data slide is described at separate layers. Choose them in this order, and do not let a choice at one layer
stand in for another: a new colour or skin is not a new visualization, and a new chart type does not change
the story.

| Layer | Question | Recorded in | Vocabulary |
|---|---|---|---|
| Story pattern | What happened? | dossier `narrative.patterns` | `story-craft.md` §1 |
| Structure | In what order is it told? | dossier `narrative.structure` | `story-craft.md` |
| Data arc | Where is the peak number? | dossier `beats` | `data-stories.md` §1 |
| Analytical intent | Which relationship must the audience see? | `analytical-intent`, dossier `visualization.intent` | §1 |
| Visual narrative pattern | How do the visual states unfold? | `narrative-pattern`, dossier `visualization.patterns` | §2 |
| Technique | Which marks and encodings? | `techniques` (primary first) | §3 |
| Composition | How are views arranged? | `composition` | §4 |
| Animation | How do states change? | `animation` | §4 |
| Devices | What guides the reading? | `devices` | §5 |
| Layout archetype | What is the slide skeleton and step engine? | dossier `layout` | `slide-patterns.md` |

Shared words: `accumulation` and `transformation` exist as story patterns and as visual narrative patterns with
the same meaning, applied to the plot or to the marks. A story pattern suggests visual patterns but does not
fix them:

| Story pattern | Candidate visual narrative patterns |
|---|---|
| Accumulation | accumulation, rhythm, overview-to-detail |
| Transformation | transformation, contrast, reveal |
| Discovery, investigation | reveal, anomaly, overview-to-detail |
| Rescue, conflict | anomaly, contrast, journey |
| Hand-off, journey | journey, transformation |
| Restraint | contrast, contextualization |

The literary device "juxtaposition" (`story-craft.md` TECHNIQUES) sets two ideas against each other; the
composition `juxtaposed` places two views side by side. A slide may use either without the other.

## 1. Analytical intents

Name the relationship before the chart. The intents follow the Financial Times Visual Vocabulary categories
[H], which is a relationship-first chooser and, as its poster says, neither exhaustive nor a wizard; Cracktro
adds `hierarchy` and `uncertainty`, which the FT list leaves to Todo sections or folds into other categories.
Keep one primary intent per slide; list a second only when the slide also answers it.

| Id | The audience must see | FT category | Strong first options (§3) |
|---|---|---|---|
| `comparison` | how values differ (magnitude, deviation, before/after) | Magnitude, Deviation | bar-chart, dot-plot, dumbbell, slope-chart |
| `ranking` | order, and changes of order | Ranking | dot-plot, bar-chart (sorted), bump-chart, slope-chart |
| `distribution` | spread, shape, outliers | Distribution | strip-plot, beeswarm, histogram, box-plot, quantile-dotplot |
| `correlation` | whether two measures move together | Correlation | scatter-plot, connected-scatter, heatmap |
| `part-to-whole` | shares of a total | Part-to-whole | stacked-bar, unit-chart, treemap, waterfall, pie-chart |
| `temporal` | change over time | Change over time | line-chart, timeline, calendar-heatmap, small-multiples, sparkline |
| `flow` | movement between states or stages | Flow | sankey, funnel, flow-diagram, swimlane, waterfall |
| `hierarchy` | nesting and containment | (Part-to-whole) | treemap, tree-diagram, network-graph |
| `uncertainty` | how sure we are, run-to-run variance | (Todo section) | quantile-dotplot, hops, interval-plot, strip-plot |
| `spatial` | where things are | Spatial | map, heatmap |

Rules from the evidence:

- **Exact comparison uses position on a common scale.** [E] Position judgements were more accurate than length
  (errors 40–250% larger for length) and about twice as accurate as angle (Cleveland & McGill 1984). Their full
  ranking (position, length, angle, area, volume, colour) is a conjectured theory [H]; only position, length and
  angle were tested there. [A] When the takeaway is "A is larger than B by this much", put both on one aligned
  axis, close together, and label the difference.
- **Relational comparisons are slow and few.** [E] People see means and extremes at a glance, but each
  comparison between values takes hundreds of milliseconds and holds about four items (Franconeri et al.
  2021). [A] Design each step around one comparison; group its items (connecting line, proximity, shared
  colour) and encode the delta when the viewer would otherwise compute it.
- **Correlation invites causal reading.** [H] The FT notes that readers assume causation; say so, or show the
  mechanism, when the slide claims only co-movement.
- **Uncertainty needs outcomes, not bars.** [E] Lay viewers misread error bars as the data range (Franconeri et
  al. 2021); animated hypothetical outcomes improved judgements about two or three quantities (Hullman et al.
  2015); quantile dotplots made probability estimates more precise than density plots (Kay et al. 2016).

## 2. Visual narrative patterns

How the visual states unfold across a slide's steps. Each maps to patterns from Bach et al.'s narrative design
patterns (18 patterns in five groups: Argumentation, Flow, Framing, Emotion, Engagement) [H], their data-comics
patterns [H], and Segel & Heer's tactics [H]. These sources are descriptive design spaces built from expert
practice or corpus analysis; none measured effectiveness. Choose the pattern that serves the takeaway, then
check §3 for techniques that can carry it.

| Id | States unfold as | Serves | Source patterns | Pitfall |
|---|---|---|---|---|
| `contrast` | two states, groups or options set against each other | a difference the audience must feel | Compare; contrast, before/after (comics) | comparing what was never comparable |
| `reveal` | the frame first, then the answer | a surprising value or a guess | Gradual reveal; Make a guess | a reveal that only delays the obvious |
| `accumulation` | marks add up, step by step, to a total or density | scale, persistence, many small events | Repetition; build-up (comics) | a long build with no peak |
| `transformation` | the same marks move from one arrangement to another | change, cause, normalization | annotated transition (comics); object continuity (Segel & Heer) | morphs that change scale and position at once |
| `journey` | one item followed through stages | a process, hand-off or funnel | time-sequence, space-walkthrough (comics) | following an item that is not typical |
| `anomaly` | the norm is established, then one exception breaks it | an outlier, an incident, a catch | Convention breaking | calling noise an anomaly |
| `contextualization` | the number, then what to compare it with | a big or abstract number | Concretize; Familiarization; the-larger-picture | a misleading comparator |
| `rhythm` | the same frame repeats, changing one variable | cadence, regularity, schedules | Repetition; Speed-up/slow-down; Silent data | monotony when nothing changes |
| `overview-to-detail` | the whole, then zoom into the part that matters | a fleet, catalogue or long period | overview+detail, zoom (comics); drill-down story (Segel & Heer) | losing the overview after the zoom |

Rules:

- [H] Segel & Heer place slideshows and film at the author-driven end: linear order, heavy messaging
  (headlines, annotations, summary). A presenter-driven deck sits there; martini-glass and drill-down endings
  are optional, since the deck is not interactive by default. The martini glass was the most common hybrid in
  their corpus, not a proven best structure.
- [H] Bach et al. recommend Repetition by keeping everything constant except one variable, Silent data as a
  pause, and Speed-up/slow-down to give time for reflection or urgency.
- [A] One visual narrative pattern per slide is the norm; two when one frames the other (contextualization then
  reveal). Across a band, vary the pattern before varying the technique.

## 3. Techniques

The `techniques` list names the marks the slide draws, primary first. A technique is a family of encodings;
varying its colour, skin or ornament is the same technique. Bespoke encodings use `custom:<kebab-name>`
(for example `custom:sequencer-grid`) and must still name a §1 intent.

### Core techniques

**Slope chart** (`slope-chart`). Data: a few items measured at exactly two points (before/after, two groups).
Objective: who rose, who fell, by how much. Strengths: position on two aligned axes, with direction read as line
slope; labels sit at both ends. Limits: about 12 lines before crossings tangle; intermediate points are hidden;
slope steepness depends on the axis gap. Examples: the "Before / after slope" recipe (`data-stories.md` §8);
model cost before and after routing. Evidence: no direct study [H]; it rests on position encoding [E, Cleveland
& McGill 1984].

**Beeswarm** (`beeswarm`, with `strip-plot` its unjittered sibling). Data: one measure for tens to a few hundred
items, optionally by group. Objective: show every item, the shape of the spread and the outliers. Strengths:
position along one scale, each dot an item the presenter can point at; median and percentiles as reference
lines. Limits: the packing moves points off-axis (it is for spread, not exact values); does not scale to
thousands (use a histogram). Examples: PR merge times per workflow; `#how-prs-land` uses binned bars for the
same intent. Evidence: show the data, not a bar of means (`data-stories.md` §2) [E].

**Unit chart** (`unit-chart`). Data: counts up to a few hundred, where each unit is meaningful (a run, a PR, a
finding). Objective: make a count felt; part-to-whole as countable units; "one in N". Strengths: counting and
grouping; pictographs that represent data had no user cost and some benefits (Haroz et al. 2015) [E]; frequency
formats help lower-numeracy audiences (Franconeri et al. 2021) [E]. Limits: imprecise for close totals; large N
needs aggregation (one icon = 10 runs, labelled). Examples: `#continuous-red-teaming` (one in N); "17 of 20 runs
under budget". Combine with `pictograms` (§5) only when the icon is the unit.

**Small multiples** (`small-multiples`). Data: the same chart over several groups, periods or conditions with a
shared scale. Objective: precise comparison of states. Strengths: [E] small multiples were more accurate than
animation for analysis (Robertson et al. 2008); juxtaposition keeps every state visible (Gleicher et al. 2011)
[H]. Limits: each panel is small (about 3 to 12 on a 1920×1080 stage); panels need identical scales and order;
the eye must travel. Examples: the "Small multiples of runs" recipe; one panel per engine. Pair with a
`highlight` on the panel that differs.

**Heatmap** (`heatmap`, `calendar-heatmap`). Data: a value on a two-dimensional grid (weekday × hour, workflow ×
day). Objective: where activity concentrates; periodic patterns. Strengths: dense overview, rhythm becomes
visible; calendar layout matches a familiar convention (van Wijk & van Selow 1999). Limits: colour carries the
value, the least accurate channel [H, Cleveland & McGill 1984]; needs a sequential ramp and legend, never a
rainbow (`data-stories.md` §6); exact values need labels. Examples: `#week-of-daily-runs` (heat map with
playhead).

**Sankey** (`sankey`). Data: quantities moving between categories or stages with branches (triggers → outcomes).
Objective: where the volume goes and what is lost. Strengths: link widths make flow volume and splits visible
at once. Limits: widths are length-like but curved, hard to compare precisely; more than about 3 stages or 8
nodes per stage tangles; cycles do not draw. Prefer `funnel` (sorted bars) for a single linear path
(`data-stories.md` §2). Examples: issues → triage outcomes → PRs.

**Waterfall** (`waterfall`). Data: a start value, signed contributions and an end value. Objective: how a total
is built or eroded; which step matters most. Strengths: floating bars on a common scale with signed direction.
Limits: order changes the reading; more than about 10 steps blurs; negatives need a non-colour cue (sign,
pattern). Examples: token cost build-up by stage; time saved by each guardrail.

**Treemap** (`treemap`). Data: a hierarchy of positive sizes (repository → folder → file; workflow cluster →
workflow). Objective: what dominates the whole, at two levels at most. Strengths: compact; nesting by
containment. Limits: area is a weak channel for precise comparison [H, Cleveland & McGill 1984]; thin
rectangles vanish; labels need space. Use a sorted bar chart when exact sizes matter (the FT note on
part-to-whole: if the interest is the size of components, consider a magnitude chart [H]).

**Timeline** (`timeline`). Data: dated events, durations or milestones. Objective: sequence, gaps and the
moment things changed. Strengths: position along time is familiar; events can carry cards. Limits: dense
periods overlap; uneven event spacing can read as a rate; time scale must be labelled. Examples:
`#first-commit-to-ga` (milestone timeline), `#continuous-web-accessibility` (event timeline with drill-in).

**Data comic** (`data-comic`). Data: a few numbers inside a process or argument that needs explanation. Objective:
explain cause, sequence or a question-and-answer around data. Strengths: Bach et al. (2018) describe six
content-relation families (Narrative, Temporal, Faceting, Visual Encoding, Granular, Spatial) and nine panel
layouts [H]; in a workshop, participants rated the patterns usable (7.8/10) and reduced each panel to one
message [E, small informal study; effectiveness not assessed]. They note that in presentations "a panel
corresponds to a single frame or short scene". Limits: more panels than a slide can hold; reading order needs
flow marks. [A] In Cracktro, panels are presenter steps or a `panels` composition; begin with a question,
introduce the encoding (legend or build-up panel) before the chart, end with a summary statement.

**Bespoke animated visualization** (`custom:<name>`). Data: any, when the data's own mechanism (a schedule, a
queue, a sandbox, a review loop) can be drawn as marks that behave like it. Objective: memorability and
mechanism at once. Strengths: [E] less common chart types and human-recognizable objects scored higher for
memorability at a glance (Borkin et al. 2013); embellishments tied to the data can improve memory for the
message, while unrelated ones distract (Franconeri et al. 2021, mixed evidence). Limits: memorable is not the
same as understood (Borkin et al. 2013 measured recognition, not comprehension); unfamiliar encodings must be
taught (Franconeri et al. 2021); highest build and performance cost (`perf.md`). [A] Every bespoke mark still
maps one data value to one visual property, has a legend or build-up step, and lands on a readable static end
state. Examples: `#fuzzy-schedules` (hypothetical → measured morph); `#turn-workflow-to-value` (lockstep
dashboard).

### Other techniques

| Id | Best for | Watch out |
|---|---|---|
| `bar-chart` | magnitude, ranking (sorted, from zero) | the default: choose it, do not fall into it |
| `dot-plot` | precise comparison and ranking with long labels | needs a visible axis or labels |
| `dumbbell` | two values per item, gap as the message | more than ~15 rows |
| `bump-chart` | rank changes over several periods | hides magnitudes |
| `histogram` | distribution of many values | bin choice shapes the story; label log bins |
| `strip-plot` | every value on one axis | overplotting past ~100 points |
| `box-plot` | comparing spreads across groups | hides shape and n; lay audiences misread it |
| `quantile-dotplot` | probability of outcomes, ~20 dots (Kay et al. 2016) | needs a sentence on what a dot is |
| `hops` | uncertainty as a loop of outcomes (Hullman et al. 2015) | requires animation; pair with a static summary |
| `interval-plot` | estimates with ranges | lay viewers misread error bars |
| `scatter-plot` | relationship between two measures | causal reading; overplotting |
| `connected-scatter` | two measures evolving over time | hard to read without annotation |
| `line-chart` | trend over continuous time | more than ~5 series; accent one, grey the rest |
| `area-chart` | cumulative volume over time | stacked areas hide individual series |
| `sparkline` | trend shape inline with text | minimum useful height (Heer et al. 2009) |
| `stacked-bar` | part-to-whole across a few groups | only the first segment shares a baseline |
| `pie-chart` | one share of a whole, at most 3 slices | angle is less accurate than position [E] |
| `funnel` | linear stage conversion | implies a single path |
| `flow-diagram` | process structure, with data on edges | becomes a box diagram without data |
| `swimlane` | hand-offs between actors over time | many lanes shrink |
| `network-graph` | connections and clusters | hairballs past a few dozen nodes |
| `tree-diagram` | explicit hierarchy | breadth runs out of stage |
| `map` | location matters to the message | size of regions biases attention |
| `big-number` | one value the audience must remember | needs a comparator (§5 perspective) |
| `table` | lookup of exact values, few rows | reading, not seeing |
| `code-listing` | config as evidence beside data | not a visualization of quantities |
| `illustration` | non-quantitative depiction | never encodes numbers |

## 4. Composition and animation

**Composition** names how views share the stage. `single`, `juxtaposed` (side by side), `superposed` (overlaid on
one axis) and nested views follow Gleicher et al.'s comparison taxonomy (juxtaposition, superposition, explicit
encoding) [H]; `sequential` is one view per step (a slideshow within the slide, Segel & Heer [H]); `panels` is a
comic-style layout (Bach et al. 2018 [H]); `dashboard` is several coordinated charts.

| Id | Use when | Avoid when |
|---|---|---|
| `single` | one chart answers the takeaway | the message is a comparison of states |
| `juxtaposed` | states must be compared precisely | panels need different scales |
| `superposed` | few series share an axis; differences are small | more than ~4 overlapping series |
| `sequential` | states replace each other on presenter steps | the audience must compare non-adjacent steps |
| `nested` | detail inside an overview (inset, lens) | the inset hides the context it explains |
| `panels` | a data comic: question, evidence, answer | reading order is unclear without flow marks |
| `dashboard` | the message is that several measures move together | any one chart must be read precisely |

**Animation** names how states change. [E] Viewers track only one or two moving objects (Franconeri et al.
2021); animation produced more errors than static diagrams in one study while viewers rated it easier, and a
review of animation studies found no accuracy advantage over labelled static diagrams (Tversky et al. 2002,
as reported by Franconeri et al.). The exception is uncertainty: animated outcome draws help (Hullman et al.
2015). Animated transitions between statistical charts were preferred to static cuts, staged ones most, and were
more accurate in some tasks (Heer & Robertson 2007), and animation was faster and more enjoyable for
presentation but least accurate for analysis (Robertson et al. 2008). `data-stories.md` §4 holds the rules.

| Id | Role | Use when | Cost |
|---|---|---|---|
| `none` | — | the end state is the message | none |
| `progressive-reveal` | direct attention | layers or marks appear one step at a time (Gradual reveal) | low |
| `staged-transition` | keep context | a chart changes one property per stage (Heer & Robertson 2007) | medium |
| `morph` | encode change | marks keep identity while moving to a new arrangement (object constancy) | medium |
| `playhead` | encode time | a cursor sweeps time and fills or highlights marks | medium |
| `semantic-zoom` | keep context | zooming changes the level of detail, not just scale | high |
| `outcome-loop` | encode uncertainty | a loop of discrete draws (HOPs) | medium |
| `ambient` | attract attention | an idle loop on a parked slide; carries no data | must stay subtle (`perf.md`) |

[A] Every animated step lands on a readable static state, moves one thing at a time, and respects
`CracktroDeck.reducedMotion()`. Use small multiples instead when the audience must compare time points.

## 5. Presentation devices

Devices guide the reading; list them in `devices`. They do not replace a technique.

| Id | What it does | Evidence |
|---|---|---|
| `annotation` | text placed at the data it explains | [E] text near the visual avoids search (Franconeri et al. 2021); titles were fixated in most viewings and were the most described element in recall (Borkin et al. 2016, correlational) |
| `highlight` | one accent, the rest grey | [H] grouping and highlighting narrow attention to one comparison (Franconeri et al. 2021); highlighting frames interpretation (Hullman & Diakopoulos 2011) |
| `direct-labels` | values and series named on the marks, no legend | [H] convert legends to direct labels (Franconeri et al. 2021); [E] data redundancy correlated with better recall descriptions (Borkin et al. 2016, correlational) |
| `reference-line` | a labelled baseline, target or limit | [H] `data-stories.md` §5 |
| `pictograms` | icons that stand for data units or the subject | [E] pictograms did not hinder recall (Borkin et al. 2016) and data-bearing pictographs had no user cost (Haroz et al. 2015); superfluous images distract |
| `perspective` | a ratio, rank or familiar comparison for a big number | [E] perspective phrases improved recall and estimation (Barrio et al. 2016) |
| `predict-reveal` | the audience guesses before the answer | [H] Make a guess (Bach et al.); desirable difficulty (Hullman et al. 2011) |
| `evidence-drill` | a Show evidence excerpt or click-to-open card | [A] `refresh/evidence.md` |

Semantic zoom, progressive disclosure and animated transitions are animation ids (§4); juxtaposition is a
composition (§4).

## 6. Visualization preference

The layout's optional `visualization` key (`.github/cracktro.md` front matter; `setup.md` §5) sets the deck's
appetite for novelty. Missing means `editorial`; any other value fails the build
(`build/layout.js`). Every mode keeps the honesty and accessibility rules of `data-stories.md`: accuracy is
never traded for novelty.

| Mode | Emphasis | Concept range at stage 5 | Repetition warning | Dominance warning |
|---|---|---|---|---|
| `analytical` | quantitative precision and readability | conventional techniques favoured; one concept may be the plain precise chart | 3 adjacent slides with the same primary technique | one primary technique on more than 50% of slides |
| `editorial` (default) | clarity, memorability, storytelling and variety together | at least one concept beyond the §1 first options | 2 adjacent slides | more than 34% |
| `experimental` | original visual metaphors, bespoke SVG, data comics, cinematic transitions | at least one `custom:` technique, `data-comic` or `panels` concept | 2 adjacent slides | more than 25% |

Dominance is judged only with at least 6 non-header slides that record a primary technique. Adjacent means
adjacent within a band: a band header (or an unclassified slide) breaks a run, so repeats never chain across
bands. A deliberate repeat recorded as
`continuity:` on the later slide silences the repetition warning. Tours warn when 4 or more of their slides with a
primary technique use fewer than half as many distinct primary techniques. Tour repetition compares slides
adjacent in the tour as listed; an unknown slide id, like an unclassified slide, breaks a run. All are soft warnings that never fail a check.

Scoring weights (§7): `analytical` breaks ties by `perception` and `accuracy`; `editorial` by the total;
`experimental` by `originality` and `memorability`, provided `accuracy` is at least 2.

## 7. Creative direction record

At stage 5 (`story-delight.md` "Data slides: visualization concepts"), a dossier for a substantive data slide
adds a `visualization` object and gives each concept a `visual`. `story/check.mjs` validates them and warns
(never fails) on a measured dossier without `visualization`, so persisted dossiers that predate it keep passing
until their slide is reworked.

```json
"visualization": {
  "takeaway": "Most PRs from this workflow merge within a day; a long tail waits on review.",
  "audience": "maintainers deciding whether to automate review",
  "data": "merge times for 180 PRs over 90 days; one measure, heavy tail",
  "intent": ["distribution", "comparison"],
  "patterns": ["anomaly", "contextualization"],
  "inventory": "beeswarm unused in the deck; neighbours use bar-chart and timeline"
},
"concepts": [
  { "...": "...", "visual": { "techniques": ["beeswarm"], "composition": "single", "animation": "progressive-reveal",
    "scores": { "perception": 3, "accuracy": 3, "memorability": 2, "accessibility": 2, "originality": 2, "performance": 3 } } }
]
```

- `intent` uses §1 ids, `patterns` §2 ids, `visual.techniques` §3 ids or `custom:<name>`, `composition` and
  `animation` §4 ids.
- At least three concepts carry `visual`, with at least three distinct signatures (sorted techniques plus
  composition). Animation, colour or skin alone do not make a concept different.
- Scores are 0–3 for `perception` (§1 channel fit), `accuracy` (no distortion, context present), `memorability`,
  `accessibility` (`data-stories.md` §7), `originality` (against the visualization inventory and neighbours)
  and `performance` (`perf.md`). The selected concept has no 0 and `accuracy` of at least 2.
- `inventory` records what you read in the visualization inventory: which techniques the deck and neighbours
  already use, and any `continuity:` you intend.
- The dossier keeps the alternatives and the rationale; the shipped encoding is recorded only in the slide's
  `#### Visualization` field (§8). The checker warns when the selected concept's `visual` disagrees with it.
- `review.tests.diversity` and `review.tests.encoding` are required when `visualization` is present (§9).

## 8. Slide field and inventory

The optional `#### Visualization` field after Captions in the slides file records what the slide draws:

```markdown
#### Visualization

slide-type: data
analytical-intent: temporal, comparison
narrative-pattern: accumulation
techniques: unit-chart, small-multiples
composition: sequential
animation: progressive-reveal
devices: annotation, direct-labels
continuity: shares the unit grid with the previous slide so the counts compare
```

- `slide-type` is one of `data`, `diagram`, `concept`, `guide`, `code`, `header`, `title`. Other keys are comma
  lists, primary first. `techniques`, `composition` and `animation` also accept `custom:<kebab-name>`.
- Completeness: `header` and `title` need only `slide-type`; `diagram`, `concept`, `guide` and `code` also need
  `techniques`, `composition` and `animation`; `data` also needs `analytical-intent` and `narrative-pattern`.
  A field missing required keys is `partial`; a slide without the field is `unclassified`.
- Unknown keys or ids fail the parse with a line number. The field is agent-only: it adds a `[viz: …]` tag to the
  agent-guide slide index and is never published in JSON-LD, captions or the deck.
- Write it when you add or change a data slide (stage 6). Do not guess metadata for slides you did not inspect.

The inventory:

```bash
node .github/skills/cracktro/story/check.mjs --visuals                       # visualization inventory of the layout's slides
node .github/skills/cracktro/story/check.mjs --visuals --tours tours.json --mode experimental --json
node .github/skills/cracktro/story/check.mjs --inventory "$TMPDIR/stories"   # dossier inventory plus visualization inventory
```

`--slides FILE` reads another slides file; `--mode` overrides the layout preference; `--tours FILE` reads
`{ "<tour>": ["<id>", ...] }`, exported from a running deck (preview console) with
`copy(JSON.stringify(Object.fromEntries(CracktroDeck.deck().tours().map(t => [t, CracktroDeck.deck().tourSlides(t)]))))`.
The report lists coverage (classified, partial, unclassified), technique, narrative-pattern, composition,
animation and device frequencies with example slide ids, diversity per key, adjacent repetition and runs, tour
diversity, techniques and narrative patterns with no example among the slides that record that key (with
how many slides are unknown for it), and warnings.

**Missing metadata is unknown, never absence.** Frequencies and "no example" lists cover classified and partial
slides only; an unclassified slide may use any technique. Search the deck (`slides.md` Summaries, then
`deck.js` markers) before claiming a technique is new.

## 9. Review tests

`story-review.md` runs these on data slides and records them in `review.tests.encoding` and
`review.tests.diversity`.

Encoding:

- The primary comparison uses position or length on a shared scale unless the intent is a rough share or a
  pattern (§1).
- No misleading quantities: bars start at zero; areas scale by area, not radius; no dual axes or 3D; a mean is
  shown with its spread; illustrative numbers are labelled (`data-stories.md` §5).
- Context is present: baseline or target, n, period, source; big numbers have a perspective.
- Each animation has a role (§4) and lands on a readable end state; nothing moves that does not need to.
- The `#### Visualization` field matches what the captures show, and the dossier's selected `visual`.

Diversity, at four levels:

- Slide: are at least three concepts materially different (§7)? Was the selected one chosen for the takeaway,
  not habit?
- Neighbours: does the primary technique, composition or narrative pattern repeat the previous slide without
  `continuity:`?
- Tours: does a tour show one technique over and over?
- Deck: does one technique or pattern dominate the inventory (§6 thresholds)? Are whole intents never shown
  differently?

Repetition is a soft penalty. Keep deliberate repetition that supports comparison (a shared scale across a
band) or narrative continuity (a recurring motif), and record it. Never request a less accurate encoding for
the sake of variety.

## References

Primary sources; bibliographic details were checked against Crossref or the publisher.

- Bach, B., Stefaner, M., Boy, J., Drucker, S., Bartram, L., Wood, J., Ciuccarelli, P., Engelhardt, Y.,
  Köppen, U., Tversky, B. (2018). Narrative Design Patterns for Data-Driven Storytelling. In N. Henry Riche,
  C. Hurter, N. Diakopoulos, S. Carpendale (Eds.), *Data-Driven Storytelling*. CRC Press / A K Peters.
  https://doi.org/10.1201/9781315281575-5 · Microsoft Research:
  https://www.microsoft.com/en-us/research/publication/narrative-design-patterns-for-data-driven-storytelling/
  [H] 18 patterns in five groups (Argumentation, Flow, Framing, Emotion, Engagement), from a 2016 Dagstuhl
  seminar; not evaluated empirically.
- Bach, B., Wang, Z., Farinella, M., Murray-Rust, D., Henry Riche, N. (2018). Design Patterns for Data Comics.
  *Proceedings of CHI 2018*, Article 38, 1–12. https://doi.org/10.1145/3173574.3173612 [H] design space; [E]
  small informal workshop (23 participants), effectiveness not assessed.
- Borkin, M. A., Vo, A. A., Bylinskii, Z., Isola, P., Sunkavalli, S., Oliva, A., Pfister, H. (2013). What Makes a
  Visualization Memorable? *IEEE TVCG* 19(12), 2306–2315. https://doi.org/10.1109/TVCG.2013.234 [E]
  recognition after 1 s exposure; does not measure comprehension.
- Borkin, M. A., Bylinskii, Z., Kim, N. W., Bainbridge, C. M., Yeh, C. S., Borkin, D., Pfister, H., Oliva, A.
  (2016). Beyond Memorability: Visualization Recognition and Recall. *IEEE TVCG* 22(1), 519–528.
  https://doi.org/10.1109/TVCG.2015.2467732 [E] eye tracking and recall (33 participants); title and
  redundancy findings are correlational.
- Cleveland, W. S., McGill, R. (1984). Graphical Perception: Theory, Experimentation, and Application to the
  Development of Graphical Methods. *Journal of the American Statistical Association* 79(387), 531–554.
  https://doi.org/10.1080/01621459.1984.10478080 [E] position–length and position–angle experiments; [H] the
  full ranking of elementary tasks.
- Financial Times Visual Journalism Team (A. Smith, C. Campbell, I. Bott, L. Faunce, G. Parrish,
  B. Ehrenberg-Shannon, P. McCallum, M. Stabe). *Visual Vocabulary*.
  https://github.com/Financial-Times/chart-doctor/tree/main/visual-vocabulary [H] nine relationship categories;
  poster content © The Financial Times Limited (paraphrased here, not copied).
- Franconeri, S. L., Padilla, L. M., Shah, P., Zacks, J. M., Hullman, J. (2021). The Science of Visual Data
  Communication: What Works. *Psychological Science in the Public Interest* 22(3), 110–161.
  https://doi.org/10.1177/15291006211051956 Review: reports [E] studies; its guidelines are [H].
- Segel, E., Heer, J. (2010). Narrative Visualization: Telling Stories with Data. *IEEE TVCG* 16(6), 1139–1148.
  https://doi.org/10.1109/TVCG.2010.179 [H] design space from 58 examples: seven genres, visual and narrative
  tactics, author- and reader-driven structures.

Secondary sources (abstracts and excerpts read):

- Gleicher, M., Albers, D., Walker, R., Jusufi, I., Hansen, C. D., Roberts, J. C. (2011). Visual Comparison for
  Information Visualization. *Information Visualization* 10(4), 289–309.
  https://doi.org/10.1177/1473871611416549 [H]
- Haroz, S., Kosara, R., Franconeri, S. L. (2015). ISOTYPE Visualization: Working Memory, Performance, and
  Engagement with Pictographs. *Proceedings of CHI 2015*, 1191–1200. https://doi.org/10.1145/2702123.2702275 [E]
- Heer, J., Robertson, G. (2007). Animated Transitions in Statistical Data Graphics. *IEEE TVCG* 13(6),
  1240–1247. https://doi.org/10.1109/TVCG.2007.70539 [E]
- Hullman, J., Diakopoulos, N. (2011). Visualization Rhetoric: Framing Effects in Narrative Visualization.
  *IEEE TVCG* 17(12), 2231–2240. https://doi.org/10.1109/TVCG.2011.255 [H]
- Hullman, J., Resnick, P., Adar, E. (2015). Hypothetical Outcome Plots Outperform Error Bars and Violin Plots for
  Inferences about Reliability of Variable Ordering. *PLOS ONE* 10(11), e0142444.
  https://doi.org/10.1371/journal.pone.0142444 [E]
- Kay, M., Kola, T., Hullman, J. R., Munson, S. A. (2016). When (ish) is My Bus? User-centered Visualizations of
  Uncertainty in Everyday, Mobile Predictive Systems. *Proceedings of CHI 2016*, 5092–5103.
  https://doi.org/10.1145/2858036.2858558 [E]
- Robertson, G., Fernandez, R., Fisher, D., Lee, B., Stasko, J. (2008). Effectiveness of Animation in Trend
  Visualization. *IEEE TVCG* 14(6), 1325–1332. https://doi.org/10.1109/TVCG.2008.125 [E]
- Tversky, B., Morrison, J. B., Bétrancourt, M. (2002). Animation: Can It Facilitate? *International Journal of
  Human-Computer Studies* 57(4), 247–262. https://doi.org/10.1006/ijhc.2002.1017 [H] review.

Other works cited by short name (Barrio et al. 2016, van Wijk & van Selow 1999, Heer et al. 2009, Hullman et al.
2011) are listed in `data-stories.md` Sources.
