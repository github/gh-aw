# Data stories: telling a story with measured data

Generic guidance for a deck slide that carries numbers: distributions, time series, heat maps, funnels, dashboards, fleet grids, cost meters. It distils visualization and learning research into rules for author-driven, presenter-stepped, animated 1920×1080 slides. Each rule names its source (author year; full list in Sources). Load it with `slide-patterns.md`, which holds the layout archetypes and step engines. Examples (`#id`) are slides in the gh-aw reference deck (see `slide-patterns.md` "Reference deck: gh-aw"). Reuse the technique, never the data. For workflow slides, the thesis and beats come from `storytelling.md` (intent, evidence ledger, narrative discovery); this file shapes how their numbers are drawn. `visual-language.md` names the analytical intents, visual narrative patterns, techniques, composition and animation (the ids used by the `#### Visualization` slide field and the visualization inventory), compares alternatives per intent and sets how much novelty the layout's `visualization` preference allows; this file holds the encoding, attention, animation, honesty, colour and accessibility rules every option must pass. Data rules still apply: `content-rules.md` (public data, Exceptions) and `data-refresh.md` (a refresh path for every measured number).

## 1. Find the story before drawing

- **Explore, make, tell** are separate stages (Lee et al. 2015). Do not narrate your exploration on stage. Present the finding, and only the steps that support it.
- **Big Idea.** One sentence with a point of view and a stake (Knaflic 2015). It becomes the slide heading: an action title that states the finding, ideally with the number ("90% of PRs merge within 6 hours", not "Time to merge"). Titles drive what people recall, and readers trust the chart to be impartial even when the title is slanted (Borkin et al. 2016; Kong et al. 2018, 2019). So the title must be true to the data at the step the audience sees it.
- **What · why · how.** Before drawing, write one line each (Munzner 2014): the data (n, units, period, source), the audience task (compare, rank, see a trend, spot an outlier, judge a threshold), and the idiom. If the task is "notice X", X must be the most salient pattern on the slide.
- **Arc.** Give each data story an Establisher (context, baseline, how to read the chart), an Initial build, one Peak (the reveal), and a Release (consequence, call to action) (Amini et al. 2015, from Cohn 2013). Across a band, alternate "what is" (measured today) with "what could be" (the vision) (Duarte 2010).
- **Repeat the key number on purpose.** Say it in the title, the annotation and the voice caption. Redundancy helps recall (Borkin et al. 2016), and data videos repeat about half of their new facts (Amini et al. 2015).
- **Expressive and effective.** The chart shows all of the data that matters and nothing it does not imply. For example, there is no line between unordered categories (Mackinlay 1986).

## 2. Encode for the task

**Channel ranking for magnitude**, best first (Cleveland & McGill 1984, replicated by Heer & Bostock 2010; Munzner 2014):

1. Position on a common scale
2. Position on non-aligned scales
3. Length, direction, angle
4. Area
5. Volume, curvature
6. Shading and colour saturation

Use hue, shape and spatial region for identity only (Bertin 1967/1983; Munzner 2014). Never use hue to mean "more".

Default idioms per audience task below; for materially different alternatives per analytical intent, with their data requirements and limits, see `visual-language.md` §1 and §3.

| Audience task | Default idiom | Notes |
|---|---|---|
| Compare category totals | Bars from zero, sorted by value | Use horizontal bars or a dot plot when labels are long. |
| Trend over time | Line; one accent series, the rest grey | Lines read as trends and bars as discrete comparisons (Zacks & Tversky 1999). |
| Distribution of a measured quantity | Strip, beeswarm or histogram with the median marked; quantile dotplot (20–50 dots) for "how likely" | Show the data, not a bar of means (Weissgerber et al. 2015; Kay et al. 2016). Use log-spaced bins for heavy tails, and label them as log. |
| Before vs after, two points in time | Slope chart or dumbbell | Design judgement; no direct study. |
| Rank changes over time | Bump chart | Design judgement. |
| Part-to-whole across a build-up | Waterfall or stacked bar | Use a waterfall for cost build-ups (design judgement). |
| Activity by day or hour | Calendar or weekday×hour heat map, sequential ramp, with a legend | van Wijk & van Selow 1999. |
| Flow through stages | Sorted horizontal bars with conversion labels; alluvial only if outcomes branch | Design judgement (alluvial: Rosvall & Bergstrom 2010). |
| Counts people should feel | Unit chart (one identical icon or cell per item) | Icons that represent data cost nothing and engage (Haroz et al. 2015). |
| Compare several states precisely | Small multiples or overlaid traces | More accurate than animation (Robertson et al. 2008). |
| Trend shape in a sentence | Sparkline | Sparklines have a minimum useful height (Heer et al. 2009). |

Rules:

- **Bars start at zero.** A truncated line or dot axis is acceptable if the chart says so. A truncation cue does not remove the exaggeration it causes (Correll et al. 2020). Avoid dual y-axes; use two panels on a shared x-axis instead (design judgement; the problem is studied in Isenberg et al. 2011).
- **Circles and bubbles scale by area, not radius.** People underestimate area differences (Stevens 1957; Teghtsoonian 1965), so label the key values. Angles read worst in pies (Skau & Kosara 2016).
- **Chart choice depends on the task, not taste.** Effectiveness varies by task even among basic charts (Saket et al. 2019).
- **Embellish only with meaning.** Imagery tied to the data can improve recall without hurting accuracy (Bateman et al. 2010; Borkin et al. 2013). It also slows visual search (Borgo et al. 2012), so use it on the slide meant to be remembered, not on dense ones.

## 3. Direct attention

- **Mute the context, accent the story.** Put context in grey and the story subset in one accent hue, with an action title and an annotation connected to the subset. This bundle improved memory for the highlighted pattern (Ajani et al. 2022; Knaflic 2015). Move the spotlight as the story moves; never change the palette.
- **Pop out on one feature.** A single distinct feature (colour, size, motion) is found without searching; combinations of features need serial search (Treisman & Gelade 1980; Healey & Enns 2012). Keep few visual categories per slide. Motion competes with colour for attention (Haroz & Whitney 2012), so stop ambient motion during a reveal.
- **At most about four new things per step.** Working memory holds about 3–5 chunks (Cowan 2001). Segment the build and keep earlier elements still (Mayer & Moreno 2003).
- **Design for the global pattern first.** People extract the shape of a distribution or a trend quickly, but comparing subsets is slow. Make every subset comparison explicit with a highlight or annotation (Franconeri et al. 2021).
- **Build in layers, one per step:**
  1. Data
  2. Reference structure (axis, baseline, target)
  3. Summary statistic (median, p90, mean)
  4. Highlight
  5. Annotation

  These are the overlay types of Kong & Agrawala 2012. Keep a small reusable set of annotation types (ChartAccent; Ren et al. 2017):
  - a threshold line with a label
  - a milestone flag on a time axis
  - a median tick
  - a callout bracket
  - "n = …" and a source.
- **Label directly and remove non-data ink.** Put labels next to marks instead of in a legend. Sort by value unless the order means something. Remove gridlines, borders and gradients (Tufte 1983; Mayer's spatial contiguity and coherence).
- **Group by Gestalt, not boxes.** Group with proximity and enclosure (Palmer & Rock 1994). Things that move together read as one group (common fate), so never move unrelated elements in the same step.

## 4. Step and animate

- **One persistent chart, named states.** Model the slide as an ordered list of scenes over one chart spec, with annotations attached to scenes (Satyanarayan & Heer 2014; grammar of graphics: Wilkinson 2005, Wickham 2010). Each presenter step is a small spec change: add a layer, change a filter, a scale or the highlight. Engines in `slide-patterns.md` that fit this model are the `data-s` focus stepper, a phase table driven from `tick`, and one progress variable driving every mark.
- **Keep consecutive states close.** Keep the same axes and chart type, and change one variable at a time (Hullman et al. 2013).
- **Animate only when time or transformation is the message:** movement, process, sequence, cause (Tversky et al. 2002). Name each animation's role: keep context, direct attention, or encode data (Chevalier et al. 2016). If an animation has no role, cut it.
- **Never hard-cut between chart states.** People miss large changes that coincide with a visual disruption (Simons & Rensink 2005). Tween instead, so the motion points at the change.
- **Object constancy.** Key every mark by a stable id so it persists across steps. Fade marks in and out when they enter or exit, and tween updates (Bostock).
- **Stage compound changes.** Do them one at a time: scale, then position, then colour. Every intermediate frame should be a valid chart, and tweens short and simple (Heer & Robertson 2007).
- **Animation suits presenting, not precise reading.** It was fastest and most enjoyable for presentation, but error-prone; small multiples were the most accurate (Robertson et al. 2008). Rosling-style animation works because a presenter narrates one moving thing. Land each animated step on a static, readable end state, and use small multiples when the audience must compare.
- **Animated transitions as navigation feedback** keep the audience oriented. Discrete click-to-step control is fine (McKenna et al. 2017).
- **Reveal when you say it.**
  - Time each reveal to the spoken line (temporal contiguity).
  - Do not print the narration on the slide: the title holds the takeaway and the rest is data (redundancy, modality; Mayer & Moreno 2003).
  - Pair the visual with a short verbal anchor (dual coding; Paivio 1986).
  - Write the voice captions (`slides.md`) to name the Peak number at the step that shows it.
- **Predict, then reveal.** Once or twice per talk, ask the audience to guess before the Peak. The effort is a desirable difficulty that aids recall (Hullman et al. 2011). Use it sparingly.

## 5. Honesty and uncertainty

- **Every number says what it is.** Label it measured or illustrative.
  - Measured: show n, period and source on the slide, add a Show evidence excerpt (`refresh/evidence.md`), and register the refresh (`data-refresh.md`).
  - Illustrative: keep the label visible at every step, and give it a distinct mark style (outlined or dashed) when it shares a frame with measured data.

  No study covers this badge; it is house policy.
- **Show a baseline or target.** Draw a labelled reference line (budget, limit, previous period, human time), and say where it comes from (Cleveland & McGill 1984; Correll et al. 2020).
- **Show variance, not a bare mean.**
  - For run-to-run spread, show a strip of runs, a quantile dotplot, or a short loop of hypothetical outcomes (HOPs). HOPs beat error bars for ordering judgements (Hullman et al. 2015; Kay et al. 2016; Padilla et al. 2021).
  - When a difference is claimed, state the test and its result in a mono footnote (for example "Mann–Whitney, p = 0.22: no shift").
- **Framing is a claim.** Titles, highlights and omitted series all frame the interpretation (Hullman & Diakopoulos 2011). Keep the whole dataset visible in grey, and do not cherry-pick a window without saying so (Pandey et al. 2015; Cairo 2019).
- **Give big numbers a perspective.** Attach a ratio, rank or unit change ("≈ 3× last quarter", "one run every 4 minutes"). Short perspective phrases improved recall, estimation and error detection (Barrio et al. 2016).

## 6. Colour for data

`brand.md` wins on hue choice; these rules decide the kind of scale.

- **Sequential** (ordered, low → high): one hue ramping in lightness, perceptually uniform (viridis-class), never rainbow or jet (Harrower & Brewer 2003; Borland & Taylor 2007; Moreland 2016; Kovesi 2015; Crameri et al. 2020).
- **Diverging** (a meaningful midpoint, such as a delta against a baseline): blue ↔ grey ↔ orange, centred on the baseline (Moreland 2009; colour-blind-safe per `SKILL.md`).
- **Categorical:** 5–6 hues at most, fewer if possible. Direct-label them rather than relying on a legend. Encode status redundantly with a label, icon, dash or strike (Machado et al. 2009; Nuñez et al. 2018).
- **Small marks need bigger contrast.** For dense grids and thin lines, separate by lightness, not just hue (Stone et al. 2014; Szafir 2018). Swatches carrying a category must be large enough to read (Bertin).

## 7. Accessibility

- **Describe each state.** Give each chart state a `role="img"` and an `aria-label`, updated when the state changes. Cover:
  1. construction (chart type, axes, encodings)
  2. statistics (extremes, median, n)
  3. the perceptual pattern (trend, cluster, outlier)
  4. the domain takeaway, matching the title

  These are the four levels of Lundgard & Satyanarayan 2022.
- **Motion and colour.** Follow Chartability (Elavsky et al. 2022): no colour-only encoding, no flashing, and reduced motion renders the final state (`CracktroDeck.reducedMotion()`).
- **Sound is only ever redundant.** A tick per step or a cue at a threshold crossing is fine; never put a fact only in sound (sonification literature: Flowers et al. 2005).

## 8. Data story recipes

Each recipe lists its states in step order; one state is one presenter step. Recipes marked † have no gh-aw reference yet, so they are good candidates for a new slide. Recipes combine a technique, a visual narrative pattern and an animation (`visual-language.md`); classify the slide you build from one in its `#### Visualization` field.

| Recipe | States (→ = next step) | gh-aw reference |
|---|---|---|
| **Distribution + median** | axes and bins → bars grow (staggered) → median and p90 ticks → origin split or highlight → takeaway annotation | `#how-prs-land`, `#how-workflows-evolve` (log bins, Mann–Whitney footnote) |
| **Hypothetical → measured morph** | naive state (every job at midnight) → marks tween, keyed, to measured positions → annotate the empty and busy zones | `#fuzzy-schedules` |
| **Threshold story** | values → labelled limit line(s) → outliers past the line flagged (shape and label, not colour alone) → after-fix values tween under the line | `#instructions-janitor` (7,500 and 8,000-byte lines), `#budget-steering` (80/90% steps) |
| **Milestone timeline** | stacked monthly series in grey → one series accented → milestone flag with date → perspective number | `#first-commit-to-ga` |
| **Heat map with playhead** | empty grid and legend → playhead sweeps the time axis, filling cells → totals accumulate → annotate the hot and cold zones | `#week-of-daily-runs` |
| **One in N (unit chart)** | N identical cells, all "blocked" → the exception lights with a label and date → the fix closes it | `#continuous-red-teaming` (illustrative) |
| **Lockstep dashboard** | KPIs at week 0 → one progress variable advances every chart → land on the final state with a `done` cue | `#turn-workflow-to-value` (illustrative); add small multiples if the audience must compare |
| **Event timeline with drill-in** | dots on a time axis (regressions dashed) → step or click opens one finding's card | `#continuous-web-accessibility` |
| **Funnel with evidence strip** | stage counts as sorted bars → conversion labels → measured strip (median time) | `#hunt-falsify-fix` |
| **Before / after slope** † | two axes (before, after), items in grey → lines draw → the story item accented and labelled with its delta | — |
| **Small multiples of runs** † | one panel per model or repository, shared scales → highlight the panel that differs → annotation | — |
| **Run variance (HOPs or quantile dotplot)** † | the mean alone → the strip of runs or the outcome loop → the share above the target ("17 of 20 runs under budget") | — |
| **Predict, then reveal** † | the question with an empty chart and axes → pause for guesses → data tweens in → the answer in the title | — |
| **Rescaled big number** † | the raw number → unit chart or ratio to a familiar quantity → takeaway | — |

## Review checklist

1. The action title states the finding, true at the step where it appears, and the chart agrees with it.
2. The compared quantity sits on a common baseline; bars start at zero; any truncation is labelled; there are no dual axes.
3. It shows the data, not only the summary; medians and percentiles are marked; variance is visible.
4. There is one accent, context is grey, highlights pop out on one feature, and each step adds at most about four new things.
5. Layers are revealed in order: data → reference → statistic → highlight → annotation.
6. Animation has a named role; marks keep their identity across steps; compound changes are staged; every step ends on a readable static frame.
7. Each number is labelled measured (n, period, source, evidence, refresh) or illustrative (a persistent label); big numbers have a perspective. Unknown is not zero: a count no query measured shows as a bound (`≤ 2`) or `?`, with the reason in the notes, never as 0.
8. The scale kind matches the data (sequential, diverging or categorical), is uniform and colour-blind safe, and status is never colour-only.
9. Each chart state has a four-level `aria-label`; reduced motion shows the final state; nothing flashes; sound is redundant.
10. The voice captions name the Peak number at the step that reveals it.

## Sources

DOIs were checked against Crossref; most findings come from the abstracts. Books without a DOI (Bertin, Tufte, Duarte, Cairo) and the Cleveland–McGill ranking order are cited from standard knowledge, not re-read. Rules marked "design judgement" have no verified study.

- Ajani, K. et al. 2022. Declutter and Focus. IEEE TVCG 28(10). https://doi.org/10.1109/tvcg.2021.3068337
- Amini, F., Henry Riche, N., Lee, B., Hurter, C., Irani, P. 2015. Understanding Data Videos. CHI. https://doi.org/10.1145/2702123.2702431
- Barrio, P., Goldstein, D., Hofman, J. 2016. Improving Comprehension of Numbers in the News. CHI. https://doi.org/10.1145/2858036.2858510
- Bateman, S. et al. 2010. Useful Junk? CHI. https://doi.org/10.1145/1753326.1753716
- Bertin, J. 1967/1983. Semiology of Graphics. Univ. of Wisconsin Press (book).
- Borgo, R. et al. 2012. An Empirical Study on Using Visual Embellishments in Visualization. IEEE TVCG 18(12). https://doi.org/10.1109/tvcg.2012.197
- Borkin, M. et al. 2013. What Makes a Visualization Memorable? IEEE TVCG 19(12). https://doi.org/10.1109/tvcg.2013.234
- Borkin, M. et al. 2016. Beyond Memorability. IEEE TVCG 22(1). https://doi.org/10.1109/tvcg.2015.2467732
- Borland, D., Taylor, R. 2007. Rainbow Color Map (Still) Considered Harmful. IEEE CG&A 27(2). https://doi.org/10.1109/mcg.2007.323435
- Bostock, M. Object Constancy. https://bost.ocks.org/mike/constancy/
- Cairo, A. 2019. How Charts Lie. W. W. Norton (book).
- Chevalier, F. et al. 2016. Animations 25 Years Later. AVI. https://doi.org/10.1145/2909132.2909255
- Cleveland, W., McGill, R. 1984. Graphical Perception. JASA 79(387). https://doi.org/10.1080/01621459.1984.10478080
- Cohn, N. 2013. Visual Narrative Structure. Cognitive Science 37(3). https://doi.org/10.1111/cogs.12016
- Correll, M., Bertini, E., Franconeri, S. 2020. Truncating the Y-Axis: Threat or Menace? CHI. https://doi.org/10.1145/3313831.3376222
- Cowan, N. 2001. The magical number 4 in short-term memory. Behavioral and Brain Sciences 24(1). https://doi.org/10.1017/s0140525x01003922
- Crameri, F., Shephard, G., Heron, P. 2020. The misuse of colour in science communication. Nature Communications 11. https://doi.org/10.1038/s41467-020-19160-7
- Duarte, N. 2010. Resonate. Wiley (book).
- Elavsky, F., Bennett, C., Moritz, D. 2022. Chartability. Computer Graphics Forum 41(3). https://doi.org/10.1111/cgf.14522
- Flowers, J., Buhman, D., Turnage, K. 2005. Data sonification from the desktop. ACM TAP 2(4). https://doi.org/10.1145/1101530.1101544
- Franconeri, S., Padilla, L., Shah, P., Zacks, J., Hullman, J. 2021. The Science of Visual Data Communication: What Works. Psychological Science in the Public Interest 22(3). https://doi.org/10.1177/15291006211051956
- Haroz, S., Kosara, R., Franconeri, S. 2015. ISOTYPE Visualization. CHI. https://doi.org/10.1145/2702123.2702275
- Haroz, S., Whitney, D. 2012. How Capacity Limits of Attention Influence Information Visualization Effectiveness. IEEE TVCG 18(12). https://doi.org/10.1109/tvcg.2012.233
- Harrower, M., Brewer, C. 2003. ColorBrewer.org. The Cartographic Journal (reprint: https://doi.org/10.4324/9781351191234-18); https://colorbrewer2.org
- Healey, C., Enns, J. 2012. Attention and Visual Memory in Visualization and Computer Graphics. IEEE TVCG 18(7). https://doi.org/10.1109/tvcg.2011.127
- Heer, J., Bostock, M. 2010. Crowdsourcing Graphical Perception. CHI. https://doi.org/10.1145/1753326.1753357
- Heer, J., Kong, N., Agrawala, M. 2009. Sizing the Horizon. CHI. https://doi.org/10.1145/1518701.1518897
- Heer, J., Robertson, G. 2007. Animated Transitions in Statistical Data Graphics. IEEE TVCG 13(6). https://doi.org/10.1109/tvcg.2007.70539
- Hullman, J., Adar, E., Shah, P. 2011. Benefitting InfoVis with Visual Difficulties. IEEE TVCG 17(12). https://doi.org/10.1109/tvcg.2011.175
- Hullman, J., Diakopoulos, N. 2011. Visualization Rhetoric. IEEE TVCG 17(12). https://doi.org/10.1109/tvcg.2011.255
- Hullman, J. et al. 2013. A Deeper Understanding of Sequence in Narrative Visualization. IEEE TVCG 19(12). https://doi.org/10.1109/tvcg.2013.119
- Hullman, J., Resnick, P., Adar, E. 2015. Hypothetical Outcome Plots. PLOS ONE 10(11). https://doi.org/10.1371/journal.pone.0142444
- Isenberg, P. et al. 2011. A Study on Dual-Scale Data Charts. IEEE TVCG 17(12). https://doi.org/10.1109/tvcg.2011.160
- Kay, M., Kola, T., Hullman, J., Munson, S. 2016. When (ish) is My Bus? CHI. https://doi.org/10.1145/2858036.2858558
- Knaflic, C. N. 2015. Storytelling with Data. Wiley. https://doi.org/10.1002/9781119055259
- Kong, H.-K., Liu, Z., Karahalios, K. 2018. Frames and Slants in Titles of Visualizations on Controversial Topics. CHI. https://doi.org/10.1145/3173574.3174012 ; 2019, Trust and Recall of Information across Varying Degrees of Title-Visualization Misalignment. CHI. https://doi.org/10.1145/3290605.3300576
- Kong, N., Agrawala, M. 2012. Graphical Overlays. IEEE TVCG 18(12). https://doi.org/10.1109/tvcg.2012.229
- Kovesi, P. 2015. Bad Colour Maps Hide Big Features and Create False Anomalies. ASEG Extended Abstracts. https://doi.org/10.1071/aseg2015ab107
- Lee, B., Henry Riche, N., Isenberg, P., Carpendale, S. 2015. More Than Telling a Story. IEEE CG&A 35(5). https://doi.org/10.1109/mcg.2015.99
- Lundgard, A., Satyanarayan, A. 2022. Accessible Visualization via Natural Language Descriptions. IEEE TVCG 28(1). https://doi.org/10.1109/tvcg.2021.3114770
- Machado, G., Oliveira, M., Fernandes, L. 2009. A Physiologically-based Model for Simulation of Color Vision Deficiency. IEEE TVCG 15(6). https://doi.org/10.1109/tvcg.2009.113
- Mackinlay, J. 1986. Automating the Design of Graphical Presentations of Relational Information. ACM TOG 5(2). https://doi.org/10.1145/22949.22950
- Mayer, R., Moreno, R. 2003. Nine Ways to Reduce Cognitive Load in Multimedia Learning. Educational Psychologist 38(1). https://doi.org/10.1207/s15326985ep3801_6
- McKenna, S. et al. 2017. Visual Narrative Flow. Computer Graphics Forum 36(3). https://doi.org/10.1111/cgf.13195
- Moreland, K. 2009. Diverging Color Maps for Scientific Visualization. ISVC. https://doi.org/10.1007/978-3-642-10520-3_9 ; 2016, Why We Use Bad Color Maps. Electronic Imaging. https://doi.org/10.2352/issn.2470-1173.2016.16.hvei-133
- Munzner, T. 2014. Visualization Analysis and Design. CRC Press. https://doi.org/10.1201/b17511
- Nuñez, J., Anderton, C., Renslow, R. 2018. Optimizing colormaps with consideration for color vision deficiency. PLOS ONE. https://doi.org/10.1371/journal.pone.0199239
- Padilla, L., Kay, M., Hullman, J. 2021. Uncertainty Visualization. Wiley StatsRef. https://doi.org/10.1002/9781118445112.stat08296
- Paivio, A. 1986. Mental Representations: A Dual Coding Approach. OUP. https://doi.org/10.1093/acprof:oso/9780195066661.001.0001
- Palmer, S., Rock, I. 1994. Rethinking perceptual organization. Psychonomic Bulletin & Review 1(1). https://doi.org/10.3758/bf03200760
- Pandey, A. et al. 2015. How Deceptive are Deceptive Visualizations? CHI. https://doi.org/10.1145/2702123.2702608
- Ren, D., Brehmer, M., Lee, B., Höllerer, T., Choe, E. K. 2017. ChartAccent. IEEE PacificVis. https://doi.org/10.1109/pacificvis.2017.8031599
- Robertson, G. et al. 2008. Effectiveness of Animation in Trend Visualization. IEEE TVCG 14(6). https://doi.org/10.1109/tvcg.2008.125
- Rosvall, M., Bergstrom, C. 2010. Mapping Change in Large Networks. PLoS ONE. https://doi.org/10.1371/journal.pone.0008694
- Saket, B., Endert, A., Demiralp, Ç. 2019. Task-Based Effectiveness of Basic Visualizations. IEEE TVCG 25(7). https://doi.org/10.1109/tvcg.2018.2829750
- Satyanarayan, A., Heer, J. 2014. Authoring Narrative Visualizations with Ellipsis. Computer Graphics Forum. https://doi.org/10.1111/cgf.12392
- Segel, E., Heer, J. 2010. Narrative Visualization: Telling Stories with Data. IEEE TVCG 16(6). https://doi.org/10.1109/tvcg.2010.179
- Simons, D., Rensink, R. 2005. Change blindness: past, present, and future. Trends in Cognitive Sciences 9(1). https://doi.org/10.1016/j.tics.2004.11.006
- Skau, D., Kosara, R. 2016. Arcs, Angles, or Areas. Computer Graphics Forum. https://doi.org/10.1111/cgf.12888
- Stevens, S. S. 1957. On the psychophysical law. Psychological Review 64(3). https://doi.org/10.1037/h0046162
- Stone, M., Szafir, D. A., Setlur, V. 2014. An Engineering Model for Color Difference as a Function of Size. CIC. https://doi.org/10.2352/cic.2014.22.1.art00045
- Szafir, D. A. 2018. Modeling Color Difference for Visualization Design. IEEE TVCG 24(1). https://doi.org/10.1109/tvcg.2017.2744359
- Teghtsoonian, M. 1965. The Judgment of Size. American Journal of Psychology 78. https://doi.org/10.2307/1420573
- Treisman, A., Gelade, G. 1980. A feature-integration theory of attention. Cognitive Psychology 12(1). https://doi.org/10.1016/0010-0285(80)90005-5
- Tufte, E. 1983/2001. The Visual Display of Quantitative Information. Graphics Press (book).
- Tversky, B., Morrison, J., Bétrancourt, M. 2002. Animation: can it facilitate? IJHCS 57(4). https://doi.org/10.1006/ijhc.2002.1017
- van Wijk, J., van Selow, E. 1999. Cluster and Calendar Based Visualization of Time Series Data. InfoVis. https://doi.org/10.1109/infvis.1999.801851
- Weissgerber, T., Milic, N., Winham, S., Garovic, V. 2015. Beyond Bar and Line Graphs. PLOS Biology 13(4). https://doi.org/10.1371/journal.pbio.1002128
- Wickham, H. 2010. A Layered Grammar of Graphics. JCGS 19(1). https://doi.org/10.1198/jcgs.2009.07098
- Wilkinson, L. 2005. The Grammar of Graphics, 2nd ed. Springer. https://doi.org/10.1007/978-1-4757-3100-2
- Zacks, J., Tversky, B. 1999. Bars and lines. Memory & Cognition 27(6). https://doi.org/10.3758/bf03201236
