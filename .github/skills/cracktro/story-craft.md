# Story craft: narrative discovery, literary techniques and presentation research

Load from `storytelling.md` stages 3 and 4, and at band or deck composition. A repertoire, not a template:
select techniques the evidence supports and the audience needs; never force a hero's journey or name a device
on the slide.

## 1. Discover the story (stage 3)

Read `intent` and the `evidence[]` ledger side by side and look for these patterns (`narrative.patterns`, ids
in backticks; list the strongest first):

| Pattern | Evidence that supports it | Do not claim it when |
|---|---|---|
| `transformation` | a before/after on the intent's own measure | only activity changed |
| `accumulation` | many small outcomes summed over a window | the sum counts touches, not distinct things |
| `discovery` | a finding nobody had recorded before (issue, report, alert) | the finding was already tracked |
| `struggle` | recurring failure clusters, rejected PRs, expired tasks | one transient failure |
| `breakthrough` | a dated change after which the trajectory differs | the change and the shift are unrelated in time |
| `prevention` | a blocked or caught case that is observable (rejected unsafe output, failing check before merge) | it would require counting incidents that did not happen |
| `evolution` | intent, prompt, outputs or template changed and results followed | changes are cosmetic |
| `irony` | outcome differs from what the intent expected | the expectation is yours, not the workflow's |
| `trade-off` | an improvement with a measured cost (AIC, noise, review load) | the cost is assumed |
| `unfinished` | the intent is not yet met and the data shows the gap | you need a happy ending |

These story patterns describe what the evidence shows. How a data slide's visual states unfold (contrast,
reveal, accumulation, overview-to-detail…) is the visual narrative pattern, chosen at stage 5 to serve them
(`visual-language.md` §2); `accumulation` and `transformation` mean the same in both, applied to the plot or to
the marks.

Do not manufacture tension, success or causality. Correlation in time is "after", never "because", unless the
ledger has an `impact` entry with `attribution`.

**Thesis** (`narrative.thesis`): one sentence, at most 220 characters, with a point of view, stating the most
interesting evidence-supported observation. Test: would a maintainer of this workflow learn something? Would it
survive the editor reading the ledger? Bad: "Delight improves UX." Good: "Once Delight shrank each task to one
file, every closed fix in its newest generation merged; its broader plans before that shipped no PR."

**Limits** (`narrative.limits[]`): the failures, uncertainty and contradicting evidence the slide must show.
Never empty.

## 2. Narrative structure (stage 4, `narrative.structure`)

| Id | Technique | Use when |
|---|---|---|
| `aristotelian` | Plot: events joined by because/therefore, not "and then" (Aristotle, Poetics) | causal links are in the ledger |
| `reversal` | Peripeteia: the trajectory turns against expectation | a dated turning point exists |
| `recognition` | Anagnorisis: a reveal changes what the audience thought was happening | a hidden variable explains the outcome |
| `tension` | Gap between the workflow's ambition and observed reality (Duarte) | outcome falls short or overshoots intent |
| `labov` | Orientation, complicating action, evaluation, result, coda (Labov and Waletzky) | one concrete episode carries the story |
| `in-medias-res` | Open on the most striking outcome, then reveal its origin | one outcome is vivid and verified |
| `nonlinear` | Reconstruct the sequence from its consequences | effects are visible before causes |
| `parallel` | Two workflows, periods, strategies or cohorts side by side | a fair comparison exists |

## 3. Devices (`narrative.techniques`)

| Id | Device | Guardrail |
|---|---|---|
| `extended-metaphor` | One coherent metaphorical world maps mechanism and outcomes (`story-delight.md`) | every mapping is true of the mechanism |
| `personification` | Processes get roles or habits | no unsupported agency, intent or emotion |
| `juxtaposition` | Contrasting evidence side by side | same units, same window |
| `foreshadowing` | An early clue pays off later in the slide or band | the payoff is shown |
| `motif` | A recurring visual or phrase across slides (`deck.json` `motifs`) | it carries meaning each time |
| `callback` | Revisit an earlier idea with new understanding | the audience saw the original |
| `defamiliarization` | A familiar process from an unexpected angle | it clarifies, not obscures |
| `irony` | Show the gap between expectation and result | the expectation is documented |
| `metonymy` | One artifact (a PR, an issue) stands for the process | label it "representative" or "latest"; say how it was chosen |
| `specificity` | Concrete episodes, files and consequences over abstractions | public, no people |

## 4. Presentation and visual storytelling research

- **Assertion-evidence** (Alley): each beat (`narrative.beats[]`) is a full-sentence assertion plus visual
  evidence that proves it, citing ledger ids. No topic headings ("Results"), no text walls, no metric
  collections without a purpose. The headline is the thesis or the first beat.
- **What is / what could be** (Duarte, Resonate): build tension by alternating the repository's reality and
  the desired state; move from the original problem to the ambition to the outcome actually achieved, only
  where evidence supports each point. End on a new bliss only the data earns.
- **Narrative visualization** (Segel and Heer): pick a genre (annotated chart, timeline, small multiples,
  before/after, drill-down) and balance author-driven and reader-driven parts with the martini-glass shape:
  presenter steps tell the story without interaction; the last step opens optional exploration (Show evidence,
  hover detail, clickable explorer, timeline scrubbing). `interaction` names that exploration.
- **History and team:** when evidence and thesis warrant them, consider `aw.history` for milestones,
  `aw.activity` for a synchronized daily series and `aw.crew` for role/engine clusters. Follow
  `slide-patterns.md` "Stepped timeline and crew clusters" for wiring and evidence rules. Compressed timeline
  gaps are not a linear time scale; a concurrent activity trend does not prove a milestone caused it. Crew
  grouping and bubble weights must not imply unmeasured ownership, contributions or team size.

`layout` is `"<archetype>: detail"`, where the archetype is a `slide-patterns.md` Archetypes heading,
`Concept manifesto`, `Guide board` or `custom: <structure name>` (a bare `custom` fails); the checker uses it to
flag repeated structure + layout pairs and same-band layout repeats, custom names included.
Recipes for charts, encoding and honest uncertainty: `data-stories.md`. Archetypes and step engines:
`slide-patterns.md`.

## 5. Beats

`narrative.beats[]`: 2 to 5 entries `{ assertion, evidence: [ids], visual }` in stepping order. Each
assertion is true at the step the audience sees it. The final beat answers "why it matters" and reconnects to
intent (Labov's coda). Captions (`slides.md`) speak the beats, not the metaphor's vocabulary alone.

## 6. Band and deck composition

- **Band arc** (`deck.json` `bands[].arc`): relate workflows as a pipeline, contrast, pair or escalation.
  End each slide with a question the next slide in the band answers; record `bands[].transitions`. Vary
  neighbouring stories within the band. Bands are separate (`storytelling.md` "Deck inventory"): the first
  slide opens fresh after its band header, and no transition crosses into another band.
- **Deck arc** (`deck.json` `thesis`): the repository's adoption of agentic engineering. Open in medias res,
  escalate band by band, alternate measured "what is" and "what could be", put surprises after calmer slides,
  and close with an honest `unfinished` coda and a callback to the opening.
- **Motifs** (`deck.json` `motifs`): two or three recurring elements showing progress or a new view.

<!-- instruction-prefix-end -->

## References

- Aristotle. *Poetics*, plot, reversal, recognition and causality. https://classics.mit.edu/Aristotle/poetics.1.1.html
  Informs `aristotelian`, `reversal` and `recognition`: plot is a causal chain, and the strongest turns arise
  from the events themselves. Cracktro requires causal links to come from the ledger.
- Labov, W. and Waletzky, J. (1967). *Narrative Analysis: Oral Versions of Personal Experience*; see also
  *Beginning the Study of Narrative*. https://doi.org/10.1017/9781009208932.008
  Informs `labov` and the beat order: orientation, complication, evaluation (why it matters), result, coda
  that returns to the present.
- Duarte, N. (2010). *Resonate: Present Visual Stories That Transform Audiences*. https://www.resonatebook.com/chapter-2/
  Informs `tension` and deck pacing: contrast between what is and what could be.
- Segel, E. and Heer, J. (2010). Narrative Visualization: Telling Stories with Data. *IEEE TVCG*.
  https://doi.org/10.1109/TVCG.2010.179 · https://idl.uw.edu/papers/narrative
  Informs genre choice and the author-driven/reader-driven balance (martini glass) behind `interaction`.
- Alley, M. (2013). *The Craft of Scientific Presentations*. https://doi.org/10.1007/978-1-4419-8279-7
  Informs assertion-evidence beats and the ban on topic headings and bullet walls.
- Chesky, B. (2017). Do Things That Don't Scale. *Masters of Scale*. https://mastersofscale.com/brian-chesky/
  Informs the eleven-star exercise in `story-delight.md`.

These URLs are for agents; slides follow the `content-rules.md` URL allowlist.
