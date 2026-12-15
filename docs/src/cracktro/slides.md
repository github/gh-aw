# Cracktro slide list

The single ordered list of slides, in reading order. Slides are linked by their stable Id (`#<id>`), never by position: the deck is a grid of bands and columns, so numbers shift whenever a slide is added or moved. Never write slide numbers anywhere; refer to a slide by its Id or heading (and CSS prefix). Legacy `#N` links still open the Nth slide and are rewritten to its `#<id>`.

## Format

Each slide is one `###` section titled `<Heading> {#<id>}`, followed by `####` fields in this order; nothing else follows the first slide:

```markdown
### Safety and control {#safety-and-control}

#### Notes

illustrative

#### Summary

One public sentence.

#### Keywords

sandbox, firewall, read-only token

#### Captions

- First speaker's turn.
- Second speaker's turn.

#### Visualization

slide-type: data
analytical-intent: temporal, comparison
narrative-pattern: accumulation
techniques: unit-chart, small-multiples
composition: sequential
animation: progressive-reveal

#### Rank

total: 85.1
scores: thesis 3, arc 2, focus 2, encoding 3, evidence -, voice 2, memorability 2
fingerprint: 3f9c0a1b2d4e
rubric: 1
ranked: 2026-12-06
why: One-line reason for the weakest criterion.
fix: Recipe or technique to apply, plus a new action title.
```

- **Heading** (title before `{#`): the slide's first heading text, exactly as rendered.
- **Id** (`{#<id>}`): the slide's permanent link anchor (`#<id>`), lowercase kebab-case. The runtime slugs the heading (lines joined by spaces) unless the slide object sets `id`. Never change a published Id: when you reword a heading, set `id` on the slide object in `deck.js` to keep the old one. Pick the Id when adding a slide.
- **Notes** (optional): `illustrative` when the speaker notes must match `/illustrative|synthetic|simulated/i`; omit the field otherwise.
- **Summary**: one public sentence with the slide's executive takeaway. Start band headers with `Band header (<band>):`. Describe the durable point, not measured counts or dates that age. No URLs, handles or slide numbers.
- **Keywords**: comma-separated public search terms a viewer might type for this slide: synonyms, acronyms, feature and option names, pattern names. Prefer terms absent from the Heading and Summary; each must be accurate for the slide. No URLs, handles or slide numbers.
- **Captions**: the kiosk closed captions (C), also spoken by the voice (V): a short conversation between the two hosts in `tts/personas.md` (a GitHub developer-relations show: Host, then Builder) retelling the Summary, one `- ` list item per turn, at least two turns, alternating speakers (each turn a sentence or two). Public, plain text: no URLs, handles, slide numbers, real people or mascot names.
- **Visualization** (optional, agent-only, never published): the implemented visualization as `key: value` lines with canonical ids from the skill's `visual-language.md`: `slide-type` (one), then comma lists, primary first: `analytical-intent`, `narrative-pattern`, `techniques`, `composition`, `animation`, `devices`; bespoke `techniques`, `composition` or `animation` values are `custom:<kebab-name>`; `continuity: <reason>` marks a deliberate repeat of the previous slide's technique. An indented line continues the previous key. Partial fields are allowed; a slide without the field is unclassified (unknown, not "no visualization"). The agent-guide slide index shows it as a `[viz: …]` tag, and `story/check.mjs --visuals` builds the visualization inventory from it.

- **Rank** (optional, agent-only, never published): the slide's stored story rank (`story-rank.md` "Stored ranks"): `total`, `scores` (every rubric criterion 0–3, `-` for a null `evidence`), `fingerprint` (12 hex characters over the slide's `deck.js` block and its fields above), `rubric` (the rubric version judged under), `ranked` (YYYY-MM-DD), optional `why` and `fix`. Only `story/rank.mjs store` writes it; a fingerprint that no longer matches, or an older rubric, marks the rank stale, so the next ranking judges that slide again.

A field's lines join with spaces, so long text may wrap. The skill's `build/slides.js` parses this file and fails, with the line number, on a malformed slide title, an invalid Id, an unknown, repeated, missing or out-of-order field, an empty Heading, Summary, keyword or caption turn, fewer than two caption turns, an unknown Notes value, Visualization key or id or Rank key or criterion, an out-of-range Rank score, or a duplicate. The docs build injects every slide into the talk page's JSON-LD (`hasPart`: position, name, description, keywords, `#<id>` URL); the deck's fuzzy search (`/`) reads keywords from there, and `docs/tests/talk.spec.ts` checks the deck's ids, headings and that metadata against this list. The build and dev server also generate `cracktro/captions.js` (`window.CracktroCaptions`) from the Captions fields; it is never committed, so the plain `python3 -m http.server` preview has no captions and kiosk CC falls back to each slide's notes.

Editing: add, remove or move one slide section in the same change as `deck.js`, and rewrite the Summary, Keywords and Captions whenever the slide's message changes. Keep the Id; never renumber anything.

## Slides

### GitHubAgenticWorkflows {#github-agentic-workflows}

#### Summary

Title slide: GitHub Agentic Workflows are coding agents that run in GitHub Actions, written in Markdown, with guardrails.

#### Keywords

gh-aw, intro, overview, title, coding agents, GitHub Actions, markdown

#### Captions

- Hi everyone, and welcome! Today we're looking at GitHub Agentic Workflows, and what they mean for your repositories.
- Put simply, these are coding agents that run inside GitHub Actions, written in plain Markdown.
- Coding agents loose in the pipeline? That sounds a little adventurous for a weeknight.
- That is the twist. They come with guardrails built in, so teams stay firmly in control.

#### Rank

total: 50.9
scores: thesis 1, arc 1, focus 3, encoding 1, evidence -, voice 3, memorability 1
fingerprint: 905ca6a06d67
rubric: 1
ranked: 2026-12-15
why: Static three-word product name: the claim (agents in Actions, Markdown, guardrails) and the 'adventurous → guardrails' twist live only in captions; no demo-opening motion from the subject.
fix: Title slide demo opening (slide-patterns 'Title slide'): a Markdown file compiles into a lock file whose Actions run is ringed by a guardrail fence as the letters land, tagline with one accent phrase: "Coding agents in your Actions, on a leash you write in Markdown".

### Agentic Workflows {#agentic-workflows}

#### Summary

Band header (Agentic Workflows): what agentic workflows are, how they are written and why they pay off.

#### Keywords

platform, basics, what is gh-aw, introduction, why

#### Captions

- Up next, the Agentic Workflows section, starting with the basics.
- We will cover what agentic workflows are, how teams write them, and why they pay off.
- If you're new here, the newcomers' guide starts right after this.

#### Rank

total: 45.6
scores: thesis 1, arc 1, focus 2, encoding 2, evidence -, voice 1, memorability 1
fingerprint: 5e25f1311af6
rubric: 1
ranked: 2026-12-15
why: Subtitle 'AI-Powered workflows for GitHub' is a tagline, not the band's claim or dramatic question; the static card agenda never says why basics → anatomy → evolve → value → factory matters, and captions recite 'up next'.
fix: Band header with a stated thesis plus Transform pipeline teaser (prompt → Markdown → lock file → run → value) that lights the agenda cards in that order; open captions on the question, not 'Up next': "Write intent in Markdown; the compiler turns it into a CI job that pays its way".

### GitHub Actions, in five steps {#actions-basics}

#### Notes

illustrative

#### Summary

A workflow is a YAML file in .github/workflows that names a trigger and jobs. Each job runs on its own runner, in parallel by default, and runs its steps in order; the pull request shows one check per job, with step logs.

#### Keywords

GitHub Actions, workflow, ci.yml, .github/workflows, trigger, event, on, pull_request, job, jobs, runs-on, runner, ubuntu-latest, steps, uses, run, actions/checkout, YAML, parallel jobs, pull request check, logs, show evidence

#### Captions

- New to GitHub Actions? A workflow is a YAML file in your repository that automates work.
- This illustrative file runs on every pull request and defines two jobs, lint and test.
- Each job gets its own runner; jobs run in parallel, and each job's steps run in order.
- The pull request shows one check per job, with logs for every step.
- gh-aw compiles its Markdown workflows into this same Actions YAML.

#### Rank

total: 52.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence -, voice 1, memorability 1
fingerprint: 2735228fa997
rubric: 1
ranked: 2026-12-15
why: Thesis: "in five steps" is a topic label; voice: captions recite the slide; memorability: a generic Actions primer. Capture is a clean code ↔ flow split with stepped line highlights and a visible illustrative tag, so focus rises.
fix: Code ↔ consequence split: reveal one YAML block per step and light only its matching runner box, mute the rest, move the gh-aw note to the last caption; title "One YAML file: a trigger, parallel jobs, ordered steps"

### CI/CD meetsContinuous AI {#ci-cd-meets-continuous-ai}

#### Notes

illustrative

#### Summary

Agentic steps run inside the GitHub Actions pipelines teams already use, on the same runners, logs and checks.

#### Keywords

pipeline, CI, CD, runners, checks, logs, continuous integration, show evidence

#### Captions

- Let's start with pipelines: AI is moving into the same pipelines teams already run.
- Right, the agentic steps run inside existing GitHub Actions pipelines, on the same runners as everything else.
- So nobody has to learn a whole new system to watch these agents work?
- Exactly. Same runners, same logs, same checks. The agent just becomes another step you can see.

#### Rank

total: 63.2
scores: thesis 2, arc 2, focus 2, encoding 2, evidence -, voice 2, memorability 1
fingerprint: 9738c51d76e0
rubric: 1
ranked: 2026-12-15
why: Memorability: repeats the same-runners message of #reuse-your-ci and #continuous-ai; capture shows no "undefined" label but the final frame leaves a mostly empty log pane under the agentic-step pipeline.
fix: Transform pipeline: dim the CI lane, slide one accented agentic job onto the same runner row and land on its check beside build/test, filling the log pane with the agent step output; title "Agents run where your CI already runs"

### Continuous AI {#continuous-ai}

#### Notes

illustrative

#### Summary

Continuous AI, named after CI/CD, is any automated AI that supports software collaboration, such as documentation, triage, fault analysis and quality, kept auditable, event-triggered and under the team's control.

#### Keywords

definition, category, GitHub Next, triage, docs, fault analysis, auditable

#### Captions

- You may have heard a new term: Continuous AI. What exactly are we talking about?
- It is named after CI/CD. Any automated AI that supports software collaboration, like docs, triage and fault analysis.
- And who holds the remote control when that AI is running around the clock?
- The team does. It stays auditable, triggered by events, and under the team's control at every step.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: c3178cf19cd7
rubric: 1
ranked: 2026-12-15
why: Thesis: topic-title heading; capture is an orderly 4×2 card grid with one accented card and muted context, so focus is better than the text implied, but eight cards plus seven chips still dilute the lineage.
fix: Stepped timeline and crew clusters: CI → CD → Continuous AI on one axis first, then reveal three or four triggered categories, then the single 'team stays in control' Release; title "After CI and CD, AI joins the team's loop"

### Anatomy of a workflow {#anatomy-of-a-workflow}

#### Notes

illustrative

#### Summary

A workflow is one Markdown file: front matter declares triggers, tools, permissions, steps and safe outputs, and the body is the agent prompt.

#### Keywords

frontmatter, front matter, triggers, tools, permissions, prompt, file structure, yaml, show evidence

#### Captions

- Let's pop the hood and look at what a single workflow actually contains.
- It is just one Markdown file. The front matter declares triggers, tools, permissions, steps and safe outputs.
- And the rest of the page, the part below the front matter, what does that do?
- The body is the agent prompt. Settings up top, plain language instructions underneath, all in one file.

#### Rank

total: 61.4
scores: thesis 1, arc 2, focus 1, encoding 3, evidence -, voice 2, memorability 2
fingerprint: bcc4d12b68c5
rubric: 1
ranked: 2026-12-15
why: Thesis: topic label; focus: five callouts, four colour bands and the compile chip all visible at once. Capture shows colour bands, brackets and dotted leaders mapping each front-matter block to its callout, a strong annotated-code encoding.
fix: Code ↔ consequence split with stepped highlight: one front-matter block per step (schedule, tools, steps, safe outputs, prompt) with context muted, then compile to the lock file as the Peak, plus a visible illustrative label; title "Settings on top, the prompt below: one Markdown file"

### Eight pieces carry over, only the sandbox is new {#reuse-your-ci}

#### Notes

illustrative

#### Summary

gh aw compile turns an agentic workflow into a plain GitHub Actions run, so the pieces a platform team already owns carry over unchanged: self-hosted runners and environment approvals (compute), Entra ID and Vault through OIDC and GitHub App tokens (identity), and marketplace actions, custom jobs after detection and reusable workflow calls (integration). Your steps and jobs run outside the agent's sandbox with standard Actions security; the sandbox is the only new box. One limit: self-hosted runners must be Linux with Docker. The workflow, names and wiring are illustrative.

#### Keywords

Reuse your CI, platform teams, boundary map, runners, self-hosted runners, environments, required reviewers, OIDC, Entra ID, Vault, GitHub Apps, marketplace, reusable workflows, custom jobs, agent sandbox, firewall, lock file, show evidence

#### Captions

- One Markdown file is neat. But our platform team already runs runners, vaults and approval gates. Do we start over?
- No. gh aw compile turns it into plain GitHub Actions, so the run lands on your runners and waits for your production reviewers.
- And identity? We sign in to Azure with Entra ID, pull secrets from Vault and mint GitHub App tokens.
- Same steps you use today, over OIDC. They run in the agent job before the agent starts, outside its sandbox.
- What about our deploy job, and the chat-ops workflow we call afterwards?
- Plain Actions too, after detection, next to marketplace actions. Eight pieces carry over and one box is new, the sandbox. Next: letting an agent write that Markdown.

#### Steps

- A compiled run: activation, agent, detection and safe outputs, all plain Actions jobs
- Compute: your self-hosted runners (Linux with Docker) and the production environment's reviewers
- Identity: Entra ID, Vault and GitHub App token steps run outside the sandbox
- Integration: a marketplace action, a custom deploy job and a reusable workflow call
- Eight existing pieces carry over; the agent sandbox is the only new box

#### Visualization

slide-type: diagram
analytical-intent: flow, part-to-whole
narrative-pattern: accumulation
techniques: flow-diagram, custom:boundary-map
composition: nested
animation: progressive-reveal, custom:travelling-packets
devices: highlight, direct-labels, annotation

#### Rank

total: 43.9
scores: thesis 1, arc 1, focus 1, encoding 2, evidence -, voice 2, memorability 1
fingerprint: 30b5cff4e833
rubric: 1
ranked: 2026-12-15
why: Arc: eight numbered capability cards in one reveal, a list whose order carries nothing, overlapping #ci-cd-meets-continuous-ai.
fix: Boundary map with travelling packets: sandbox in the centre, existing Actions pieces (OIDC, Vault, App token, environments, reusable calls) light up outside it as a run passes through, grouped into identity/compute/integration; title "Your identity, runners and actions carry over unchanged"

### Turn Intent to Workflows {#turn-intent-to-workflow}

#### Summary

Describe a job in plain language, an agent writes the Markdown workflow, and gh aw compile deterministically turns it into a hardened Actions lock file.

#### Keywords

compile, lock file, gh aw compile, natural language, authoring, create workflow, show evidence

#### Captions

- Time for a how-to: turning a sentence of intent into a working workflow.
- You describe the job in plain language, and an agent writes the Markdown workflow for you.
- Then what? Does that Markdown just run as is, straight off the page?
- Not quite. gh aw compile deterministically turns it into a hardened Actions lock file, and that is what runs.

#### Rank

total: 62.1
scores: thesis 1, arc 3, focus 2, encoding 2, evidence 1, voice 2, memorability 2
fingerprint: 90dfa8cb2e8f
rubric: 1
ranked: 2026-12-15
why: Thesis: imperative label, not a finding; evidence: 900 lines, +38/−212 and the PR are illustrative but carry no visible label.
fix: Transform pipeline with a timer: keep prompt → Markdown → lock → PR, accent the 4-line Markdown vs 900-line lock contrast as the Peak and add a visible illustrative tag; title "One sentence tonight, a reviewed PR by morning"

### Ask once. The agent picks the guide. {#agentic-workflows-router}

#### Notes

illustrative

#### Summary

The /agentic-workflows agent is a router: it reads a plain-language request, picks a route such as create, update, debug, optimize, upgrade, report or share, loads that focused guide from .github/aw/ and follows it.

#### Keywords

agentic-workflows agent, router, dispatcher, slash command, intent, create workflow, update workflow, debug workflow, token optimization, upgrade, report, shared workflow, guides, prompts, show evidence

#### Captions

- Next up: one slash command, many jobs. Ask the agentic workflows agent once and it picks the guide.
- Right, it works like a router. It reads your plain request and chooses create, update, debug, optimize or upgrade.
- So I do not need to know which guide to open?
- No. It loads that focused guide and follows it, so the right instructions arrive for the right job.

#### Rank

total: 80.7
scores: thesis 3, arc 2, focus 2, encoding 3, evidence -, voice 2, memorability 2
fingerprint: d17b9e8c55ee
rubric: 1
ranked: 2026-12-15
why: Capture shows a clean hub fan-out with one dashed route and guide lit and the other six muted, with a visible illustrative label; the subtitle still restates the title.
fix: Router / hub fan-out: send two contrasting requests in sequence and light only the chosen route and guide file each time, muting the other five; captions open on the request, not 'Next up'; title "Ask once. The agent picks the guide."

### The compiler corrects the agent. {#authoring-loop}

#### Notes

illustrative

#### Summary

The agent writes workflow Markdown, gh aw compile rejects mistakes with precise fixes such as did-you-mean hints and strict-mode permission errors (real, abridged compiler messages), and the agent applies them until the workflow compiles to a lock file.

#### Keywords

authoring loop, agentic loop, gh aw compile, compiler errors, did you mean, strict mode, validation, self-correction, lock file, feedback loop

#### Captions

- Now a look inside the authoring loop, where the compiler keeps the agent honest.
- The agent writes the workflow Markdown, then gh aw compile checks it and rejects any mistakes.
- And the errors actually help? Not just a wall of red text?
- They are precise: did-you-mean hints and strict-mode permission fixes. The agent applies them until it compiles to a lock file.

#### Rank

total: 84.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: c869606570ba
rubric: 1
ranked: 2026-12-15
fix: Swimlane hand-off loop: keep the three rounds, add a round counter that drops errors 3 → 1 → 0 and land on the lock file as the Peak, captions naming the did-you-mean moment; title "The compiler corrects the agent."

### Personas test the guide. Agent fixes it. {#persona-optimization}

#### Notes

illustrative

#### Summary

Agent Persona Explorer role-plays many kinds of users against /agentic-workflows every day, scores each answer on five dimensions, probes what survives in the first 8,000 bytes and files gaps that an agent fixes in the agent guidance.

#### Keywords

Agent Persona Explorer, personas, evaluation, scoring, prefix probe, 8000 bytes, prompt truncation, guidance optimization, Copilot, measured data, daily report, show evidence

#### Captions

- Next up: personas put the guide to the test every single day.
- An explorer agent role-plays many kinds of users and scores each answer on five dimensions.
- What happens when an answer falls short?
- It checks what fits in the first eight thousand bytes, files the gaps, and an agent fixes the guidance.

#### Rank

total: 77.3
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: c81b049fce70
rubric: 1
ranked: 2026-12-15
why: Capture organises roster, loop and measured counters into three muted columns with one blue accent per column and a visible measured label; the 8,000-byte threshold bar is still small and not the Peak.
fix: Threshold story: lead with the 17,035-byte guide against the 8,000-byte probe line, flag rules lost past it, then tween fixed rules above the line with the measured PR count; demote the persona roster; title "Half the guide was invisible; personas found it"

### Workflows evolve. Runs select. {#workflows-evolve}

#### Notes

illustrative

#### Summary

Agentic workflows evolve like organisms: a prompt becomes a simple first workflow, and each run is a fitness test whose audit findings drive small mutations to the Markdown. Go Fan's lineage shows selection, strict-mode immunity, shared imports, repairs, fallbacks, experimental A/B variants with graders and evals, and cheaper model routing.

#### Keywords

workflow evolution, natural selection, mutation, fitness, lineage, iteration, refinement, optimization, Go Fan, go-fan, prompt to workflow, audit, gh aw audit, graders, evals, A/B experiment, experiments, model routing, router/economy, strict mode, shared imports, cache-memory, measured data, git history, show evidence

#### Captions

- Here is how a workflow grows up: it starts as a single prompt.
- That prompt becomes a small Markdown workflow, and every run becomes a fitness test.
- So what decides the next change?
- Audits, graders and evals of real runs pick each small mutation, and Go Fan has evolved through dozens of them.

#### Rank

total: 80.3
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 3
fingerprint: d266595e65ee
rubric: 1
ranked: 2026-12-15
why: Capture mutes later lineage rows and accents one mutation with the genome rows it changed, with a visible measured/illustrative label, so focus rises; still 200 words across three panels.
fix: Milestone timeline: show the 42 commits in grey on a time axis, accent the 8 named mutations one per step with the genome row flipping each time, and Peak on the A/B graders variant; title "Forty-two runs-driven mutations shaped Go Fan"

### Turn Workflows to Value {#turn-workflow-to-value}

#### Notes

illustrative

#### Summary

Track outcomes such as backlog burndown, quality and delivery speed to show what agentic workflows are worth.

#### Keywords

ROI, metrics, outcomes, backlog burndown, delivery speed, value, show evidence

#### Captions

- Now the question every team asks: are these agentic workflows actually worth it?
- The answer comes from tracking outcomes, things like backlog burndown, quality and delivery speed.
- So the measure is results on the board, not just how busy the robots look?
- Exactly. Outcomes are what show the value of agentic workflows, and teams can track them over time.

#### Rank

total: 53
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 1, voice 2, memorability 1
fingerprint: 3ef812733d48
rubric: 1
ranked: 2026-12-15
why: Evidence: synthetic −67%/−87%/4.8× outcomes are drawn as 'with vs without agents', implying causal value no data supports.
fix: Lockstep dashboard with small multiples, swapped to measured gh-aw outcomes (or one Before / after slope) with n, period and source, keeping one accented KPI as the Peak; title "Measure outcomes, not agent activity"

### At 128 factories, a person still makes every merge {#workflows-process-factory}

#### Notes

illustrative

#### Summary

A factory is a process, not a pile of agents: start from the simplest factory, one person writing and another reviewing, then add one role per step (a review agent, agentic reviewers with the PR Sous Chef, Copilot turning intent into code, daily improvers on runners) until one repository is right; then it buds, one copy at a time and faster and faster, into 128 small multiples, each mutated a little (an agent cloned or lost, an engine swapped, a loop rerouted) so no two factories are alike, and the close-up of one copy shows its mutations beside the amber-ringed person who still makes every merge. All counts are illustrative and computed from the drawn factories.

#### Keywords

A Factory of Factories, Turn Workflows into Factories, processes create factories, Repo Factory, recipe, bootstrap, simplest factory, human review, pull request review, review agent, agentic reviewers, PR Sous Chef, nudge, Copilot, intent to code, coding agent, daily improvers, schedule, runners, budding, small multiples, mutation, evolution, genome, remix, feedback loop, scale, 128 repositories, copy the process, human in the loop, maintainer gate, a person merges, close-up, layered graph, Sugiyama layout, MSAGL, SVG, Issue Monster, show evidence

#### Captions

- Once workflows show value, how do you build a factory of them? What is the simplest one?
- One person writes a pull request and another reviews and merges it. That is already a process.
- So where does the first agent go?
- In front of the reviewer, reading the pull request first. Then agentic reviewers join, and the PR Sous Chef nudges the author to fix what they found.
- And when does an agent write the code?
- When Copilot joins: a person states intent as an issue, and Copilot turns it into the pull request. Daily improvers file their own issues, and every agent run takes a runner.
- That is one repository. What happens with more?
- It buds, one copy at a time and faster and faster, to a hundred and twenty-eight. Each copy mutates a little, so no two are alike: an agent cloned or dropped, an engine swapped, a loop rerouted.
- Zoom in on one copy. Who merges?
- Still a person, ringed in amber, in every copy. Over a thousand illustrative agents do the work, and people make every merge. So how do you keep that many agents safe?

#### Steps

- The simplest factory: one person writes, another reviews
- Add one agent: it reviews before a person does
- Add reviewers and the PR Sous Chef, who nudges for fixes
- Add Copilot: a person states intent, an agent codes it
- Add daily improvers on a schedule, run on runners
- It buds to 128 copies, each mutated a little
- One copy up close: its agents mutated, a person still merges

#### Visualization

slide-type: diagram
analytical-intent: flow, hierarchy
narrative-pattern: accumulation, overview-to-detail, transformation
techniques: network-graph, small-multiples, custom:layered-graph-layout, custom:evolutionary-mutation
composition: sequential, nested
animation: progressive-reveal, morph, custom:budding, custom:work-item-flow
devices: highlight, direct-labels, annotation

#### Rank

total: 40.4
scores: thesis 1, arc 3, focus 1, encoding 0, evidence -, voice 1, memorability 1
fingerprint: bce24024fd04
rubric: 1
ranked: 2026-12-15
why: Encoding/focus/memorability/voice: the final-frame capture (what PDF export shows) is an empty grid under the title; the budding graph does not render, so captions describe a picture the export lacks. Thesis: imperative slogan heading.
fix: Network overview → neighborhood with a static final state: render the full budded graph (or an SVG fallback) on the last step so PDF export shows it, then zoom on one copy's amber-ringed human merger with a visible illustrative label; title "128 factories, no two alike, a person still merges"

### Security {#security}

#### Summary

Band header (Security): design every workflow as if the agent is already compromised.

#### Keywords

guardrails, threat model, compromised agent, defense in depth

#### Captions

- Up next, the Security section, and it starts with a sobering rule.
- The guiding rule here is simple: design every workflow as if the agent is already compromised.
- Assume the worst, build defenses in layers, then keep testing that they hold.

#### Rank

total: 59.6
scores: thesis 3, arc 1, focus 2, encoding 1, evidence -, voice 2, memorability 2
fingerprint: 025a40e475f8
rubric: 1
ranked: 2026-12-15
why: Strong stance, but the agenda cards render broken kicker text ('hijackedILLUSTRATIVE RUN', truncated 'simulatedILLUSTRATIV', 'Model- checked') instead of slide headings, and the static grid does not show the layered defence the thesis promises.
fix: Boundary map with travelling packets as an opener: one hostile packet meets wall after wall (trusted input, sandbox, no secrets, safe outputs, compile time) while the matching agenda cards light; use slide headings for card labels: "Assume the agent is compromised, then make that not matter".

### Every attack has to beat more than one wall {#agentic-attacks}

#### Notes

illustrative

#### Summary

Common attacks on agents, from prompt injection and secret exfiltration to hidden notes for the next agent and destructive commands, each run into two to four defence layers, from input filtering to the safe-outputs job that writes last: threat detection flags most of them but not all, and another layer always stops each attack first, so no attack depends on a single wall.

#### Keywords

prompt injection, exfiltration, secrets, destructive commands, threats, attack, OWASP, LLM Top 10, Agentic Top 10, goal hijack, tool misuse, inter-agent, defense in depth, layered defenses, threat model, threat detection, read-only token, protected files, secret leak, hidden messages, attack matrix, scenario console

#### Captions

- Prompt injection turns anything an agent reads into a weapon: an issue, a comment, even a dependency's README.
- Here are five attacks from the OWASP lists for language models and agents, from stealing a secret to deleting the repository.
- Each one runs into two to four walls. Before safe outputs write anything, threat detection reviews what the agent produced, and it flags four of the five.
- It misses the image-link leak, and a model reading attacker text can be fooled, so it never stands alone: another wall always got there first. So where do the walls go?

#### Visualization

slide-type: diagram
analytical-intent: comparison
narrative-pattern: accumulation, reveal
techniques: custom:attack-wall-matrix, custom:scenario-console, bar-chart
composition: juxtaposed
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation, predict-reveal

#### Rank

total: 90.9
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 3, memorability 3
fingerprint: 1ba9acb054ef
rubric: 1
ranked: 2026-12-15
why: Focus: 207 words at the last step; the scenario console competes with the attack-wall matrix Peak.
fix: Dense canvas grid: trim the scenario console to one verdict line per wall and keep the matrix as the Peak; title "No attack depends on a single wall"

### Untrusted in, sandboxed run, only declared writes out {#safety-and-control}

#### Notes

illustrative

#### Summary

Every agentic workflow run is designed as if the agent is already hijacked: only trusted input reaches it, it runs sandboxed with no secrets and only allowlisted network hosts, and its only writes are declared, scanned requests that a separate job applies, with compile-time checks before the run and continuous red teaming after it.

#### Keywords

assume breach, IN RUN OUT, boundary map, defense in depth, prompt injection, integrity filtering, sandbox, AWF, egress firewall, no secrets, safe outputs, threat detection, write job, compiler checks, red team, show evidence

#### Captions

- In three places around every run: what the agent reads, what it holds, and what it writes.
- Then we assume the injection lands anyway. A hijacked agent with no keys, no open network and no write access has very little to work with.
- Before a run, the compiler checks the workflow itself. After it, we keep attacking our own design.
- So start at the front door. What can an attacker slip in through a public comment?

#### Visualization

slide-type: diagram
narrative-pattern: journey, contrast
techniques: custom:boundary-map, flow-diagram
composition: sequential
animation: progressive-reveal, staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 86.4
scores: thesis 3, arc 3, focus 3, encoding 2, evidence 2, voice 3, memorability 2
fingerprint: 9d6aed33b344
rubric: 1
ranked: 2026-12-15
why: Encoding: a static boundary map; nothing travels to show the hijacked agent failing at each boundary.
fix: Boundary map with travelling packets: send one injected packet through IN, RUN and OUT and stop it at each; title "Assume the agent is hijacked: it still cannot write"

### Integrity filtering {#integrity-filtering}

#### Notes

illustrative

#### Summary

Malicious comments on a public pull request never reach the agent: the MCP gateway rates each item by its author's trust and drops everything below the configured minimum integrity before the model sees it.

#### Keywords

trust, min-integrity, untrusted input, public repo, MCP gateway, author association, show evidence

#### Captions

- So what can an attacker slip in? On a public repository, the easiest door is a comment on a pull request.
- Malicious comments never reach the agent. The MCP gateway rates each item by how trusted its author is.
- So a stranger's sneaky comment just quietly disappears before the model reads it?
- Right. Anything below the configured minimum integrity is dropped before the model sees it. But if one still got through, what could it steal?

#### Rank

total: 68.2
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 1, voice 2, memorability 2
fingerprint: d3349d03359c
rubric: 1
ranked: 2026-12-15
why: Evidence: capture shows no ILLUSTRATIVE label on the sample PR, and the gateway log says DIFC_FILTERED × 2 while three items are dropped. Thesis: the heading is a label; the finding lives only in the kicker.
fix: Transform pipeline (comments → trust rating → filter → agent context) with a visible ILLUSTRATIVE tag and a log count that matches the three dropped items; title "Three hostile comments never reached the model"

### Nothing to steal {#zero-secret-agents}

#### Notes

illustrative

#### Summary

Nothing to steal: the agent's sandbox, here the experimental micro-VM runtime, holds no API key and no GitHub token. Model calls and GitHub reads pick up their keys on the host, at the API proxy and the GitHub MCP server, and the egress firewall blocks unlisted hosts, so a hijacked agent has nothing to take and nowhere to send it.

#### Keywords

zero-secret agents, credentials, no secrets, API proxy, GitHub MCP server, MCP gateway, egress firewall, allowlist, exfiltration, prompt injection, token theft, micro-VM, cloud-hypervisor, isolation, show evidence

#### Captions

- Nothing at all. Let a hijacked agent search its own sandbox, and it finds no API key and no GitHub token.
- The keys live on the host. A model call leaves the sandbox empty-handed, and the API proxy adds the key on the way out.
- So a GitHub read works the same way?
- Yes. The GitHub MCP server holds the token outside the box, here an experimental micro-VM, and the firewall blocks any host not on the allowlist.
- So there's nothing to send, and nowhere to send it. But if the agent holds no token, how does any work reach the repository?

#### Visualization

slide-type: diagram
analytical-intent: flow, comparison
narrative-pattern: reveal
techniques: custom:key-search, flow-diagram, code-listing
composition: single
animation: progressive-reveal, staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 81.8
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 3
fingerprint: 2c0ffe1f657a
rubric: 1
ranked: 2026-12-15
why: Voice: 54% of caption vocabulary is printed on the slide.
fix: Scenario console: let captions react to each failed command instead of restating it; title "A hijacked agent searches its sandbox and finds zero keys"

### Sandboxed Steps {#sandboxed-steps}

#### Notes

illustrative

#### Summary

Experimental sandboxed run steps put individual deterministic workflow steps inside the firewall sandbox with their own network policy: allowed domains, wildcards and ecosystems, blocked destinations that win over a matching wildcard, an empty list that denies all egress, and an optional memory cap. Least privilege extends beyond the agent, but the sandbox limits network egress only and is not yet a boundary for untrusted code.

#### Keywords

sandboxed run steps, step sandbox, experimental, AWF, network allowed, network blocked, deny all egress, egress firewall, ecosystem identifiers, memory limit, least privilege, deterministic steps, pre-steps, post-steps, shell, custom shell template

#### Captions

- Least privilege is not just for the agent. Can a plain workflow step get its own sandbox too?
- Yes, with experimental sandboxed run steps. Add network or sandbox to a run step, and it runs inside the firewall.
- So an install step only reaches the package registry, and a processing step reaches nothing at all?
- Exactly. An empty allowed list denies all egress, and blocked entries win over a matching wildcard.
- And what does the sandbox not cover?
- It limits network egress only. The workspace stays writable, and it is not yet a boundary for untrusted code.

#### Rank

total: 71.2
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: e64ab6eeb75f
rubric: 1
ranked: 2026-12-15
why: Thesis: "Sandboxed Steps" is a topic label. The capture already shows a clean code ↔ consequence split with labelled illustrative hosts and stated limits, so the slide is not the wall of text the record suggested.
fix: Keep the code ↔ consequence split, collapse the four limit cards into one muted footnote line and promote the deny-all step to the Peak; title "Each run step gets its own firewall, and [] denies everything"

### Safe outputs {#safe-outputs}

#### Notes

illustrative

#### Summary

Front matter declares each allowed write under safe-outputs, with options such as max, labels, title-prefix and target; the agent only proposes, threat detection reviews each proposal, and a separate scoped job applies only those declared outputs.

#### Keywords

writes, threat detection, safe-outputs, scoped jobs, permissions, proposals, YAML, front matter, create-issue, add-comment, max, title-prefix, labels, target, triggering, close-older-issues, hide-older-comments, limits, show evidence

#### Captions

- With no token in the agent, how does any work reach the repository? Through safe outputs.
- It starts in the front matter: each allowed write is a typed entry, with limits like max, labels and target.
- Agents only propose writes. Threat detection then reviews each proposal before anything happens.
- So who actually presses the button once a proposal is cleared?
- A separate, scoped job applies only the declared outputs, adding the configured prefix and labels. The agent itself never writes. But what about private data it may read and must never repeat?

#### Rank

total: 62.1
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 1, voice 3, memorability 1
fingerprint: 926ee5b2dc48
rubric: 1
ranked: 2026-12-15
why: Evidence: the simulated 403 and proposed issue have no visible illustrative label. Memorability overlaps #extend-safe-outputs. The final frame freezes the 'in cart' card in transit while the write column stays empty, so the issue never lands.
fix: Swimlane hand-off loop with a visible ILLUSTRATIVE tag, ending with the created issue resting in the write-job column; title "Agents propose, a separate job writes"

### Extend writes without handing the agent a token {#extend-safe-outputs}

#### Notes

illustrative

#### Summary

Teams can extend what an agent may change without giving it a token: reach climbs on the far side of threat detection, from built-in handlers on gh-aw's scoped token, to safe scripts with per-call logic and no secrets, to safe jobs with their own steps and secrets, while the agent's side stays one typed tool call with zero write credentials.

#### Keywords

extensibility, custom safe outputs, safe-outputs.scripts, safe-outputs.jobs, safe-outputs.actions, inline script handlers, custom jobs, MCP tools, typed tool call, GH_AW_AGENT_OUTPUT, create-issue, built-in handlers, scoped token, write credentials, token, secrets, secrets exposure, capability ladder, staircase, job boundary, threat detection, sandbox, chat notification, webhooks, show evidence

#### Captions

- Teams always want agents to do more. Notify a chat, call a webhook. Does that mean handing the agent a token?
- Start with the sandbox. The agent holds zero write credentials, and every write is a typed tool call that passes threat detection.
- One step up, a built-in handler writes with gh-aw's scoped token. Next, a safe script adds your own logic per call, still with no secrets.
- At the top, a safe job runs your own steps with your secrets, here a chat webhook. And the sandbox still holds zero.
- Reach grows only on the far side. The agent's side never changes: one typed call, threat detection, zero write credentials.

#### Visualization

slide-type: diagram
analytical-intent: comparison
narrative-pattern: contrast
techniques: custom:capability-staircase, flow-diagram, code-listing
composition: single
animation: progressive-reveal, staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 81.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 1, memorability 2
fingerprint: 7e2bccd88388
rubric: 1
ranked: 2026-12-15
why: Voice: captions-read-slide (68% overlap); captions recite the staircase labels instead of adding perspective.
fix: Capability staircase (side-by-side contrast): rewrite captions around why teams need each tier and cut on-slide prose; title "Reach climbs, the agent's credentials stay at zero"

### Need-to-know enclaves {#need-to-know-enclaves}

#### Notes

illustrative

#### Summary

Experimental: single-use, isolated enclave agents read private repositories and return only schema-constrained values, so private data cannot leak into public replies.

#### Keywords

private repos, enclave, data leak, schema, isolation, experimental, show evidence

#### Captions

- Private data is the hardest case: the agent may read it but must never repeat it. Need-to-know enclaves, still experimental, handle it.
- Single-use, isolated enclave agents read private repositories and return only schema-constrained values.
- So they peek at the private material, but only hand back a tightly shaped answer?
- Exactly, so private data cannot leak into public replies. With the run locked down, what stops the workflow file itself from being unsafe?

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 1, encoding 3, evidence 1, voice 2, memorability 3
fingerprint: 616cd1b6382c
rubric: 1
ranked: 2026-12-15
why: Focus: the blueprint frame, compass, dimension rules and footprint badge cross the heading and compete with the output gate, and the '3 bits' line is tiny. Evidence: no visible ILLUSTRATIVE label.
fix: Rescaled big number: remove the blueprint chrome from the heading area, make the 3-bit gate the Peak with a visible ILLUSTRATIVE label; title "Only three bits leave the private repository"

### Your Markdown is rewritten into a hardened workflow {#supply-chain-hardening}

#### Summary

gh aw compile does not just check a workflow: it rewrites the short Markdown file you author into a much longer, hardened GitHub Actions lock file, adding protection you never wrote: a role check before the run, a read-only token, network firewall, MCP gateway and secret redaction around the agent, a threat-detection job on its output, and a separate safe-outputs job as the only writer, with every action pinned to a commit SHA. Built-in AW lint and static threat checks run first, and a failing check writes no lock.

#### Keywords

supply chain, hardening, rewrite, compile, gh aw compile, lock file, lock.yml, generated workflow, frontmatter, pre_activation, activation, role check, required roles, lock file hash, stale lock, read-only token, AWF, agent workflow firewall, network firewall, MCP gateway, secret redaction, clean credentials, threat detection, detection job, safe outputs, safe_outputs, least privilege, SHA pinning, pinned actions, env vars, expression safety, template injection, AW lint, gh aw lint, compiler threat detection, CTR rules, strict mode

#### Captions

- The compiler does. Before anything runs, gh aw compile rewrites your short Markdown file into a much longer, hardened workflow.
- First, only trusted roles can start it. The agent gets a read-only token, a firewall and a gateway for its tools, and its secrets are scrubbed.
- Then a job you never wrote checks the agent's output for threats; only after that can a separate job write anything.
- Actions get pinned, and if a check fails, no lock is written. Checks catch the mistakes we know; how do we know no run order skips a gate?

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: accumulation
techniques: flow-diagram, custom:source-to-lock-wires
composition: juxtaposed
animation: progressive-reveal
devices: highlight, direct-labels, annotation

#### Rank

total: 87.9
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 3
fingerprint: 4274ec7778be
rubric: 1
ranked: 2026-12-15
why: Evidence: "much longer" lock file is asserted but never quantified.
fix: Rescaled big number: show authored vs compiled line counts as a ratio beside the wires; title "You write the intent; the compiler writes the protection"

### Actions Linting {#actions-linting}

#### Notes

illustrative

#### Summary

gh aw lint is a dedicated, read-only linter for GitHub Actions and agentic workflows. A file can be valid YAML and still grant write-all permissions, run an action from a movable tag or echo an untrusted issue title into a shell. Rules that understand permissions, action references and untrusted expressions catch those supply-chain threats; each finding names a CTR threat ID, a severity, an AST path and a fix, never a secret value. Policy errors fail the compile, and scanners such as actionlint, zizmor and poutine add depth on lock files.

#### Keywords

gh aw lint, Actions Linting, workflow linter, GitHub Actions lint, agentic workflow lint, static analysis, linter, AST, AST path, CTR threat IDs, severity, permission-scope, action-pin, template-injection, write-all, least privilege, SHA pinning, expression injection, untrusted input, github.event.issue.title, strict mode, actionlint, zizmor, poutine, supply chain, SAST

#### Captions

- The first gate is a linter. Both of these workflows are valid YAML. Are they safe?
- A generic YAML checker stops at syntax. gh aw lint is built for workflows: it parses agentic workflows and plain GitHub Actions alike.
- Its rules know permissions, action references and untrusted expressions, so each risky line becomes a finding with a threat ID and an exact path.
- Valid YAML, three supply-chain threats, three fixes: least-privilege permissions, a pinned commit, and untrusted input bound through env.

#### Visualization

slide-type: diagram
narrative-pattern: reveal, anomaly
techniques: code-listing, flow-diagram
composition: panels
animation: progressive-reveal
devices: annotation, highlight, direct-labels

#### Rank

total: 80.3
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 1
fingerprint: 02f044175858
rubric: 1
ranked: 2026-12-15
why: Memorability: the same three findings (permission-scope, action-pin, template-injection) return on #compiler-normalization. The capture shows a visible ILLUSTRATIVE · REAL LINT OUTPUT tag and fix pills that bridge both file types.
fix: Code ↔ consequence split, merged with #compiler-normalization: findings on the left, compiler rewrites on the right; title "Valid YAML, three supply-chain threats"

### Compiler normalization {#compiler-normalization}

#### Notes

illustrative

#### Summary

gh aw lint flags unsafe patterns that coding agents often write into a workflow, such as tag-pinned actions (action-pin), expressions in shell commands (template-injection) and custom jobs that skip threat detection (custom-job-detection); the compiler rewrites them into commit SHA pins, environment-variable data and detection-gated jobs, and rejects write permissions on the agent, so the lock file lints clean.

#### Keywords

normalization, rewrite, agent-generated code, gh aw lint, lint rules, action-pin, template-injection, custom-job-detection, actionlint, SHA pinning, env var, shell injection, prompt expressions, detection gate, always(), contents: write, safe-outputs, lock file, CTR-002, CTR-005, CTR-006

#### Captions

- And when an agent writes the unsafe workflow itself? The compiler fixes it on the way to the lock file.
- gh aw lint flags unsafe patterns agents often write, like tag-pinned actions and expressions inside shell commands.
- Flagging is helpful, but does anything actually get fixed, or just reported?
- The compiler rewrites them into commit SHA pins, environment variables and detection-gated jobs, so the lock file lints clean.

#### Rank

total: 65.2
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 1, voice 2, memorability 1
fingerprint: c37c7fac9738
rubric: 1
ranked: 2026-12-15
why: Evidence: no visible illustrative label on the agent-written file. Memorability: it repeats #actions-linting's findings, although the numbered ⚠→✓ before/after mapping in the capture is strong.
fix: Keep the numbered before/after pairs, add an ILLUSTRATIVE tag and let 05 'rejected, not rewritten' be the Peak, or demote under #supply-chain-hardening; title "The compiler fixes four unsafe patterns and refuses the fifth"

### Model-checked {#model-checked}

#### Notes

illustrative

#### Summary

A bounded TLA+ model of the compiled workflow lets TLC check every job schedule against security invariants; seeded faults must break exactly one invariant, and witnesses prove validated writes still happen, shown as a replayed counterexample and witness trace across the job lanes.

#### Keywords

TLA+, TLC, formal methods, invariants, model checking, verification, counterexample, show evidence

#### Captions

- Static checks catch the mistakes we know about. To be sure no run order skips a gate, the security model is checked formally.
- A bounded TLA+ model of the compiled workflow lets TLC check every job schedule against security invariants.
- How do you know the checker itself is catching real problems and not just nodding along?
- Seeded faults must break exactly one invariant, and witness traces prove that validated writes still happen. A model proves the design, though. Who attacks the real system?

#### Rank

total: 60.6
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 1, voice 2, memorability 3
fingerprint: 02c2b8e7b09f
rubric: 1
ranked: 2026-12-15
why: Focus: about 25 trace events and 8 invariants compete. Encoding: the generic state graph is decoration, and the final frame pairs a seeded skip-detection fault with 'SECURE PROFILE exit 0', which reads as a contradiction. Evidence: no illustrative label.
fix: Trace across panels: replay only the skip-detection fault against DetectionGate, show TLC turn red, then the secure-profile witness turn green; title "Skip detection once and the checker catches it"

### Continuous Red Teaming {#continuous-red-teaming}

#### Notes

illustrative

#### Summary

A daily red-team agent keeps trying new ways to escape the agent firewall, and each escape it finds is turned into a firewall fix.

#### Keywords

red team, firewall escape, pentest, adversarial, security testing, show evidence

#### Captions

- Someone attacks the real system every day: a red-team agent whose only job is to break out.
- A daily red-team agent keeps trying new ways to escape the agent firewall.
- And when it actually succeeds? That sounds like bad news for someone.
- It is good news, really. Each escape it finds becomes a firewall fix. But if any layer can fail, who answers for what the agent does?

#### Rank

total: 74.2
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: 954e8d713f29
rubric: 1
ranked: 2026-12-15
why: Thesis: "Continuous Red Teaming" is a label, and the measured finding sits only in the cards. The capture shows a visible MEASURED source line (repo memory, Feb–Sep 2026) and a unit chart that lands #401. Stray doc icons add clutter.
fix: One in N unit chart: 400 grey techniques → #401 lights red → the 8-day fix closes it; drop the scattered doc icons; title "One escape in 400 attacks, fixed in eight days"

### People stay accountable: the agent only proposes {#responsible-ai}

#### Summary

Each Responsible AI principle (fairness, reliability and safety, privacy and security, inclusiveness, transparency, accountability) routes through a workflow owner to a control that owner can audit; the agent only proposes, so even if it is compromised every write is declared, checked and owned by a person, with safeguards rather than guarantees.

#### Keywords

RAI, responsible AI, responsible AI principles, fairness, reliability and safety, privacy and security, inclusiveness, transparency, accountability, workflow owner, human in the loop, compromised agent, audit, AI-generated footer, gh aw audit, staged mode, safe outputs, threat detection, manual-approval, roles, read-only token, min-integrity, transparency note, router, show evidence

#### Captions

- A person does, never the agent. Each of the six Responsible AI principles routes through the workflow's owner.
- And every principle lands on a setting that owner can open and check, from instructions reviewed in a pull request to the audit of a finished run.
- So what does the agent get to decide on its own?
- Only what to propose. Assume it is compromised, and every write is still declared, checked and owned by a person. Safeguards, not guarantees.

#### Visualization

slide-type: diagram
narrative-pattern: journey, reveal
techniques: custom:router-hub, flow-diagram
composition: single
animation: progressive-reveal, staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 80.3
scores: thesis 3, arc 2, focus 3, encoding 2, evidence 2, voice 3, memorability 2
fingerprint: 9eaece3aa27b
rubric: 1
ranked: 2026-12-15
why: Arc: not animated; principles and controls appear as a static fan-out with no Peak.
fix: Router / hub fan-out: route one principle at a time through the owner to its control, Peak on Accountability; title "Every principle routes to a control a person can audit"

### Stop manually translating intent into code. {#stop-manually-translating-intent-into-code}

#### Summary

The factory mindset: engineer processes that create trusted features instead of hand-translating intent into code.

#### Keywords

factory, mindset, processes, intent

#### Captions

- Here's a bold idea from the factory floor: stop manually translating intent into code.
- It is a mindset shift. Engineer the processes that create trusted features, instead of hand-writing every change.
- So the craft moves from writing the code to designing the factory that builds it?
- That is the factory mindset in a nutshell. Build trusted processes, and let them turn intent into features.

#### Rank

total: 68.4
scores: thesis 3, arc 2, focus 3, encoding 1, evidence -, voice 2, memorability 1
fingerprint: b4da1a4f3a93
rubric: 1
ranked: 2026-12-15
why: Encoding: capture shows a code-glyph mosaic with scattered PR/branch/check tiles, decoration rather than intent flowing through a process; memorability: same dim-heading → green punch-line structure as the trust interlude. Arc raised: final frame clearly shows the muted problem line superseded by the accented answer.
fix: slide-patterns 'Transform pipeline': glyph tiles (intent) sweep left-to-right through agent, checks and review gates and resolve into merged-PR tiles, while a hand-typing lane stalls; title "Engineer the factory, not the code: intent in, trusted features out"

### Human agent processes {#human-agent-processes}

#### Summary

Band header (Human agent processes): engineer processes, not code, with patterns that pair people and agents, some with a column of worked examples below.

#### Keywords

patterns, ops, human in the loop, collaboration, processes

#### Captions

- Up next, the Human agent processes section.
- The theme is engineering processes, not code, using patterns that pair people with agents.
- We will walk through those patterns, with worked examples along the way.

#### Rank

total: 52.6
scores: thesis 2, arc 1, focus 2, encoding 2, evidence -, voice 1, memorability 1
fingerprint: dfbf09e272d2
rubric: 1
ranked: 2026-12-15
why: Static 12-card agenda carries no order or build, and the captions only restate the subtitle ('Up next… the theme is…') without naming who decides and who does the work.
fix: Swimlane hand-off loop opener: a person lane and an agent lane trade one task (intent → draft → review → merge) while the pattern cards light on each hand-off they govern: "Agents do the work, people make the calls: engineer the hand-offs".

### Event-driven Hand-offs {#event-driven-hand-offs}

#### Notes

illustrative

#### Summary

Event-driven hand-off patterns such as IssueOps, DailyOps, ReviewOps and LabelOps let agents do the work while people make the decisions.

#### Keywords

IssueOps, DailyOps, ReviewOps, LabelOps, events, handoff

#### Captions

- Let's look at hand-offs, the moments where work passes between people and agents.
- There are event-driven patterns for it, such as IssueOps, DailyOps, ReviewOps and LabelOps.
- And in all of those patterns, who gets the final say on what happens?
- Agents do the work, people make the decisions. That split is the heart of every pattern.

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: c4f11a69d943
rubric: 1
ranked: 2026-12-15
why: Thesis: 'Event-driven Hand-offs' is a topic label; the point (agents work, people decide) lives only in the captions, and the pattern table looks like every other band opener.
fix: slide-patterns.md comparison grid: mute the Trigger/Agent columns, accent the Human column as the Peak, and keep one measured count per row in the same unit; title "Agents do the work; a person makes every decision"

### Slash commands compile into guarded triggers {#repo-commands}

#### Notes

illustrative

#### Summary

Slash commands and label commands are synthetic triggers: one front matter line compiles into the real issue, comment, pull request and discussion events plus a first-word guard, a role check and a reaction with a status comment, so a passing mention or an unadmitted commenter never starts the agent and only a deliberate command does; a label command removes its label when the run starts, so applying it again re-runs.

#### Keywords

slash command, slash_command, ChatOps, label command, label_command, LabelOps, synthetic trigger, first-word guard, startsWith, role check, roles, eyes reaction, status comment, status-comment failure-only, accidental runs, show evidence

#### Captions

- A slash command is one line of front matter, on slash review, and it compiles into a trigger that only fires when somebody really means it.
- The compiler writes the real issue, comment, pull request and discussion events, then a guard: the command must be the first word.
- So three comments mention review. The passing mention is skipped, and the commenter with read access only is skipped too.
- Only the deliberate command starts one run, with an eyes reaction and a status comment. Label commands work the same way.

#### Visualization

slide-type: diagram
narrative-pattern: transformation, journey
techniques: code-listing, custom:comment-sieve
composition: juxtaposed
animation: progressive-reveal
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 89.4
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: bd742e152844
rubric: 1
ranked: 2026-12-15
fix: visual-language.md progressive reveal + highlight: fold the events/roles/activation cards into one compact sieve so the three-comment thread is the Peak, and stop captions restating the printed guard; title "One front matter line compiles into a trigger that ignores everything but a deliberate command"

### LabelOps state machines {#labelops-state-machines}

#### Notes

illustrative

#### Summary

Labels become the states of a process: replace-label swaps one state for the next, allowed-transitions limits agents to declared edges, and label commands let people with the triage role drive the human steps without push or merge access.

#### Keywords

labels, states, transitions, replace-label, triage, workflow states

#### Captions

- Let's talk labels, and how they are quietly becoming state machines.
- Labels become the states of a process. Replace-label swaps one state for the next.
- Can an agent just jump straight to whatever label it likes along the way?
- No. Allowed-transitions limits agents to declared edges, and people with triage role drive the human steps without push access.

#### Rank

total: 78.8
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: 24238954d203
rubric: 1
ranked: 2026-12-15
fix: slide-patterns.md state-machine archetype: make the rejected new→done edge the Peak and drop the three closing benefit cards; title "Labels become states, and agents may move only along the edges you declare"

### Issue statuses {#issue-statuses}

#### Notes

illustrative

#### Summary

Native issue statuses give each issue one status, from Backlog to Done, that GitHub advances on assignment and linked pull requests; create-issue can file into an open status, set-issue-status moves issues only to allowed statuses with closing and reopening opt-in, and the status_changed trigger filters transitions by category before an agent starts.

#### Keywords

issue status, issue statuses, planning status, set-issue-status, planning-status, allowed-statuses, allow-close, allow-reopen, duplicate_of, status_changed, status-categories, status-ids, Backlog, Todo, In progress, In review, Done, Not planned, Duplicate, IssueOps, project status sync, public preview, show evidence

#### Captions

- Issues now have a native status, from Backlog through Todo, In progress and In review, to Done.
- And GitHub moves it for you: assign Copilot and it goes to In progress, link a ready pull request and it goes to In review.
- So where do agents come in, and what stops one from closing everything?
- Safe outputs. Create-issue can file into an open status, and set-issue-status moves issues only to statuses you allow. Closing or reopening is a separate opt-in.
- And a workflow can wake up on a status change, filtered by category before the agent even starts.

#### Rank

total: 66.7
scores: thesis 1, arc 3, focus 2, encoding 2, evidence 2, voice 3, memorability 1
fingerprint: ae02f1788639
rubric: 1
ranked: 2026-12-15
why: Thesis: 'Issue statuses' is a label, and the open/closed lane diagram repeats the LabelOps state machine on the previous slide.
fix: slide-patterns.md before/after juxtaposition against LabelOps (labels you maintain vs statuses GitHub advances), with allow-close: false as the accented Peak; title "GitHub advances the status; agents may move it only where you allow"

### Pull Request Review² {#pull-request-review-squared}

#### Notes

illustrative

#### Summary

Marking a pull request ready starts agentic reviewers, and Copilot is nudged to fix their findings so the human reviewer sees a clean pull request.

#### Keywords

ReviewOps, code review, PR review, reviewers, ready for review, show evidence

#### Captions

- Code review, squared: reviewers that review before the humans do.
- Marking a pull request ready starts agentic reviewers, and Copilot is nudged to fix what they find.
- So by the time a human opens it, most of the nitpicks are already handled?
- That is the goal. The human reviewer sees a clean pull request and can focus on what matters.

#### Rank

total: 65.2
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 29f29af4db81
rubric: 1
ranked: 2026-12-15
why: Thesis: "Pull Request Review²" is a label; the capture shows a clean swimlane flow with the six measured tiles muted into one labelled strip, so focus is better than the text suggested, but no single Peak is accented.
fix: data-stories.md §8 before/after recipe: classic review vs Review² on time to merge, one accent, stat tiles muted to a footnote; title "Agents review first, so humans meet a clean pull request in a median 1.8 h"

### Ponytail Reviewer {#ponytail-reviewer}

#### Notes

illustrative

#### Summary

A read-only agentic reviewer reads each ready pull request only for unnecessary complexity, posts one-line findings with the lines each saves, and says ship once nothing is left to cut; measured on gh-aw, most ready pull requests are already lean and most findings get acted on.

#### Keywords

simplicity, complexity, lean, review bot, ship, code review, show evidence

#### Captions

- Meet a reviewer with a single obsession: unnecessary complexity in your pull requests.
- It is read-only. It posts one-line findings showing the lines each one saves, and says ship when nothing is left to cut.
- Does it actually find much, or does it just nag everybody about tidiness?
- Measured on gh-aw, most ready pull requests are already lean, and most of its findings get acted on.

#### Rank

total: 62.1
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 2, voice 3, memorability 3
fingerprint: 19fde8572b6e
rubric: 1
ranked: 2026-12-15
why: Focus: 233 words of diff, findings and stats at once; the title names the bot, not the 79% 'already lean' finding.
fix: visual-language.md annotated code + one big number: trim the diff to the three −lines findings, then reveal 79% as the Peak with n and period beside it; title "79% of ready pull requests are already lean, so Ponytail says ship"

### Issue Monster {#issue-monster}

#### Notes

illustrative

#### Summary

Issue Monster loves cookie issues: agents file their follow-ups into a cookie-labelled issue queue; a scheduler runs cheap deterministic gates and filters every few minutes and only wakes an agent to assign the best few issues to Copilot.

#### Keywords

cookie, queue, scheduler, assign, Copilot, backlog, show evidence

#### Captions

- Here's a sweet one: meet Issue Monster, a scheduler that loves cookie issues.
- Agents file their follow-ups into a cookie-labelled issue queue, and a scheduler keeps watch over it.
- Does the monster wake up an expensive agent every single time it checks that queue?
- No. It runs cheap deterministic gates first, and only wakes an agent to assign the best few issues to Copilot.

#### Rank

total: 63.6
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 3, voice 2, memorability 3
fingerprint: fa0d832cc4b7
rubric: 1
ranked: 2026-12-15
why: Focus: 259 words across queue, gates, scoring, PR outcomes, five stats and a monthly chart; the title is a mascot label.
fix: data-stories.md §8 funnel recipe: queue → cheap gates → three picks, accenting "92% of ticks skip the agent", fill the empty Copilot pull requests panel in the final frame and move the monthly chart behind Show evidence; title "92% of ticks never wake an agent: cheap gates pick the few issues worth Copilot"

### Decide · Draft · Record {#decide-draft-record}

#### Notes

illustrative

#### Summary

When a ready pull request carries an architecture decision with no record, an agent drafts an ADR that people finalize and merge with the code, and later agents read it to learn why the feature works that way.

#### Keywords

ADR, architecture decision record, design, docs, decisions, show evidence

#### Captions

- On the architecture side: making sure big design decisions do not go unrecorded.
- When a ready pull request carries an architecture decision with no record, an agent drafts an ADR.
- Does the agent just publish that record on its own, or do people step in?
- People finalize and merge it with the code, and later agents read it to learn why things work that way.

#### Rank

total: 63.6
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 1, memorability 2
fingerprint: ccc78fe0e069
rubric: 1
ranked: 2026-12-15
why: Voice: captions say people finalize every ADR, while the slide's own data shows 82% still Status: Draft and nobody names that gap.
fix: data-stories.md §8 honest-contrast recipe: make drafted vs Accepted the Peak and state the limit; title "Agents drafted 582 ADRs, but 82% were never finalized by a person"

### PR Sous Chef {#pr-sous-chef}

#### Notes

illustrative

#### Summary

PR Sous Chef regularly finds pull requests that sit idle with work waiting, such as unresolved review comments or failing CI, and nudges Copilot to pick them back up, while humans still review and merge.

#### Keywords

stale PRs, nudge, CI failures, review comments, idle pull requests, show evidence

#### Captions

- Into the kitchen: PR Sous Chef, keeping idle pull requests from going cold.
- It regularly finds pull requests with work waiting, like unresolved review comments or failing CI.
- And then what, does it take over the stove and cook the fix itself?
- It nudges Copilot to pick the work back up, while humans still review and merge.

#### Rank

total: 77.3
scores: thesis 2, arc 3, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: c46a07d0fee8
rubric: 1
ranked: 2026-12-15
why: Capture shows three tidy panels (scan, rule, nudge) and a muted measured strip; the 213 words read as structure, not a wall, though the title remains a name.
fix: slide-patterns.md decision-table archetype: keep the five-PR scan and the two-question rule, accent '90% merged, median 1.8 h after a nudge', move the monthly bars to Show evidence; title "A five-minute nudge turns idle pull requests into merges in a median 1.8 h"

### Issues as intent {#issues-as-intent}

#### Notes

illustrative

#### Summary

Contributors run a debug agent on their own failures and file anonymized issues that state intent, which maintainers plan and assign to Copilot.

#### Keywords

IssueOps, debug, bug reports, anonymized, contributors, planning, show evidence

#### Captions

- A community favorite: how contributor bug reports are turning into clear statements of intent.
- Contributors run a debug agent on their own failures, then file anonymized issues that state intent.
- What happens to those issues once they land with the maintainers?
- Maintainers plan them and assign them to Copilot, so a contributor's failure becomes a tracked fix.

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: ef7cfa977cba
rubric: 1
ranked: 2026-12-15
fix: visual-language.md boundary/enclosure technique: accent the on-prem line 'live data never leaves' as the Peak, add a visible 'flow illustrative' label and make the community counts land last; title "Contributors send intent, not logs, and maintainers turn it into Copilot fixes"

### Daily Improvers {#daily-improvers}

#### Notes

illustrative

#### Summary

Scheduled research agents find problems such as duplicated code; the hand-off evolved from issues assigned to Copilot to draft pull requests opened directly, and developers still refine and decide every fix.

#### Keywords

DailyOps, research, duplicate code, Duplicate Code Detector, scheduled, refactor, refactoring, improvements, create-pull-request, draft pull request, assign to Copilot, hand-off, show evidence

#### Captions

- Rise and shine, it is time for the Daily Improvers, agents that tidy up on a schedule.
- For a year, the duplicate code detector filed issues for Copilot, and more than half became merged fixes.
- So why not skip the hand-off, and let the detector open the pull request itself?
- That is what it does now. The fixes merge about as fast, and a developer still refines and decides each one.

#### Rank

total: 74.2
scores: thesis 1, arc 3, focus 2, encoding 2, evidence 3, voice 3, memorability 2
fingerprint: 5cbd71eef11a
rubric: 1
ranked: 2026-12-15
why: Thesis: "Daily Improvers" is a label; the capture shows the old issue hand-off ghosted behind the bright draft-PR path and one measured box, so the frame is focused despite the word count.
fix: data-stories.md §8 before/after recipe: two matched panels (issue hand-off 3.8 h vs draft PR 3.6 h), prompt and flow muted; title "Skipping the issue hand-off kept fixes as fast: 3.8 h then, 3.6 h now"

### Repo Assist {#repo-assist}

#### Notes

illustrative

#### Summary

A scheduled assistant picks maintenance tasks such as triage and stale pull requests, a maintainer reviews every result, and backlogs shrink.

#### Keywords

maintenance, triage, stale, backlog, assistant, maintainer, show evidence

#### Captions

- For overworked maintainers, some relief: a repository assistant on a schedule.
- Repo Assist picks maintenance tasks like triage and stale pull requests, all on its own schedule.
- Does anyone check its homework, or does it just ship whatever it likes?
- A maintainer reviews every result, and the backlogs shrink. Help, with a human still signing off.

#### Rank

total: 66.7
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: 7870c8d0cb04
rubric: 1
ranked: 2026-12-15
why: Thesis: "Repo Assist" is a label; the capture shows a visible "illustrative redraw · F# open-source repositories" label and no −79% figure, so evidence rises, but there is still no n, period or no-adoption baseline and the lower third is empty.
fix: data-stories.md §8 indexed line chart: show measured repos with n, period and source behind Show evidence, plus a no-adoption baseline, and state that it is a correlation; title "Repositories that adopted Repo Assist cut open issues by a median 79%"

### Research · Assign · Observe {#research-assign-observe}

#### Notes

illustrative

#### Summary

A daily benchmark agent files performance regressions, Copilot fixes them, and the next run observes the result to close the loop.

#### Keywords

performance, benchmarks, regressions, perf, ResearchPlanAssignOps, show evidence

#### Captions

- On performance: research, assign, observe, a loop that keeps speed in check.
- A daily benchmark agent files performance regressions, and Copilot works on fixing them.
- How does anyone know a fix actually made things faster again?
- The next run observes the result, which closes the loop. Measure, fix, and measure again.

#### Rank

total: 62.1
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 45fc3399cdc8
rubric: 1
ranked: 2026-12-15
why: Focus: a simulated production telemetry dashboard dominates the measured CLI regression loop, so two stories compete.
fix: data-stories.md §8 loop-closure recipe: drop the simulated fleet, plot each regression's +% and its fix time on one timeline, and accent '62 fixes, median 6.8 h'; title "Benchmarks file regressions and Copilot fixes 55 of 62 within a day"

### Hunt · Falsify · Fix {#hunt-falsify-fix}

#### Notes

illustrative

#### Summary

A daily agent hunts for vulnerabilities in deterministically scoped, rotating files and discards every lead it can falsify; most days nothing survives, and the few survivors become issues that Copilot fixes, while one weakness class keeps returning.

#### Keywords

vulnerabilities, security bugs, falsification, disproof, bug hunt, VulnHunter, CWE-88, argument injection, activity grid, noop, show evidence

#### Captions

- Back to security: a bug hunter that tries hard to prove itself wrong.
- Every day it scans the riskiest files plus a rotating window, and tries to falsify each lead before filing anything.
- So it files a new issue every day?
- No. Most days nothing survives, so it stays quiet; the few findings that do survive become issues, and Copilot fixes them.

#### Rank

total: 90.9
scores: thesis 3, arc 3, focus 1, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: d1910bf924b7
rubric: 1
ranked: 2026-12-15
why: Focus: 217 words land at once; scope, falsify checklist, issue, PR, four stats and the calendar all share the frame.
fix: visual-language.md progressive reveal: step scope → falsify ✕ → quiet day → surviving CWE-88 → one-square-per-day calendar as the Peak, stats behind Show evidence; title "Most days nothing survives falsification; the 10 that did became Copilot fixes"

### Query · Ask · Grow {#query-ask-grow}

#### Notes

illustrative

#### Summary

An expert DevOps agent read live telemetry through observability MCP servers and filed the most important instrumentation gap each day, growing OpenTelemetry support.

#### Keywords

observability, telemetry, OpenTelemetry, OTel, DevOps, instrumentation, show evidence

#### Captions

- Let's talk observability: an agent that reads live telemetry and reports what is missing.
- An expert DevOps agent read telemetry through observability MCP servers and found instrumentation gaps.
- Did it dump a huge list of problems on the team all at once?
- It filed the most important gap each day, steadily growing OpenTelemetry support.

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 35bab4e94e2f
rubric: 1
ranked: 2026-12-15
why: Capture: the exported final frame shows the Ask panel stuck on "waiting for spans…", the checklist still all ✕, and only April dots on the timeline with the Grafana and retirement zones empty, so the Peak never renders.
fix: visual-language.md checklist-fill (✗→✓): make the final frame show the filled checklist, the Grafana dots and the 9 Jun retirement as the accented Peak, plus a visible "flow illustrative" label; title "One gap a day grew OpenTelemetry support until the advisors ran out of findings"

### Instrument · Debug · Repeat {#instrument-debug-repeat}

#### Notes

illustrative

#### Summary

A daily Go Logger workflow adds side-effect-free log calls through small, reviewed pull requests that merge, but its scan predicate looks for one literal log declaration Go allows once per package, so it cannot see the named loggers it adds and keeps flagging nearly every file; merges show delivery, not debugging value.

#### Keywords

debug logging, DEBUG, DEBUG_COLORS, stderr, namespaces, logger, Go Logger, troubleshooting, silent failure, show evidence, ringing station, manifest predicate, register, named logger, logger coverage, grep

#### Captions

- Every morning, Go Logger picks a few Go files and adds debug log calls, like ringing a handful of birds.
- Its logbook is spotless: seventeen pull requests, seventeen merged.
- But its register only recognises one exact line, which Go allows once per package, so it still flags almost every file, even the ones it just instrumented.
- And has a log line ever saved a debugging run? Unknown, not zero: merges show delivery, not a debugging speedup.

#### Rank

total: 90.9
scores: thesis 3, arc 3, focus 1, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: 31b38d9dad1d
rubric: 1
ranked: 2026-12-15
why: Focus: 215 words at the last step; the logbook, register, code sample and recovery panel each carry their own captions.
fix: visual-language.md juxtaposition: keep only the 17/17 logbook strip against the frozen 2,159/2,161 register, move the code and DEBUG recovery to Show evidence; title "Every session ships, yet the register never moves"

### Semantic clustering {#semantic-clustering}

#### Notes

illustrative

#### Summary

Grouping functions by intent rather than by text exposes misplaced code that duplicate detection misses, and Copilot moves it.

#### Keywords

refactoring, misplaced code, intent, functions, code organization, show evidence

#### Captions

- To round out this set: semantic clustering, sorting code by what it means, not how it looks.
- Grouping functions by intent rather than by text exposes misplaced code that duplicate detection misses.
- So it finds the function that wandered into the wrong neighborhood?
- Exactly, and then Copilot moves it to where it belongs. Tidier code, organized by purpose.

#### Rank

total: 77.3
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: e9605c3e6e72
rubric: 1
ranked: 2026-12-15
why: Capture: a clear by-file grid beside by-intent clusters with "0 true duplicates" accented and a visible "Real report … 7 May 2026" source plus 762 files / 3,727 functions, so focus and evidence are stronger than the text-only read.
fix: visual-language.md regroup/sort animation: shrink the signatures to names only so the cards stop competing, and let the regroup into _validation.go / yaml_env_helpers.go land last as the Peak; title "Zero duplicates, yet the code lives in the wrong files: cluster by intent"

### Go Fan {#go-fan}

#### Notes

illustrative

#### Summary

A daily agent compares each Go dependency's releases with how the code uses it and files review issues that Copilot turns into fixes.

#### Keywords

Go, golang, dependencies, modules, releases, upgrades, review issue, recommendations, show evidence

#### Captions

- On dependencies: an agent that is a genuine fan of your Go modules.
- Every day it compares each Go dependency's new releases with how your code actually uses it.
- So it reads release notes so the team does not have to?
- Exactly, and it files review issues that Copilot then turns into fixes. Upgrades stop piling up.

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: b56cd9052aee
rubric: 1
ranked: 2026-12-15
why: Memorability: another daily scan → issue → Copilot PR loop, interchangeable with Daily Improvers and Terminal Stylist, under a label title.
fix: data-stories.md §8 release-vs-usage diff recipe: for one module, show the new API next to our older call site with the merged change as the Peak, plus counts with a period; title "Go Fan reads every release against our code, so upgrades stop piling up"

### Terminal Stylist {#terminal-stylist}

#### Notes

illustrative

#### Summary

A daily agent audits the CLI's console output against the shared formatters and terminal settings, then files one checklist issue that Copilot fixes, turning plain or hand-typed lines into consistently styled ones.

#### Keywords

terminal, console output, CLI, styling, formatting, prettify, before and after, warnings, headings, Lip Gloss, NO_COLOR, TTY, consistency, checklist issue, show evidence

#### Captions

- Next, the terminal. A CLI's output drifts one hand-typed warning at a time.
- Every day an agent audits the console output against our shared formatters and terminal settings.
- A hand-typed WARNING becomes a yellow warning line; a row of equals signs becomes a real heading.
- And it opens a ticket for every nit?
- No, one checklist issue a day at most. Copilot fixes it and a maintainer merges.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: fc601cca1ad9
rubric: 1
ranked: 2026-12-15
why: thesis: 'Terminal Stylist' is a label; the slogan kicker never states the finding (four issues, all fixed, same-day merge), and n is tiny with no stated limit.
fix: Threshold story-lite: diff lines morph plain→styled, then counters land with an 'n = 4 issues' caveat; title "One checklist a day keeps the CLI's output consistent"

### Delight {#delight}

#### Summary

A daily UX agent files at most one short-lived cookie issue a day; its template evolved from broad plans, to grouped one-file tasks with the report elsewhere, to one issue holding the report and its one-file tasks, and the smaller, self-contained issues are the ones Copilot merged.

#### Keywords

issue template, template evolution, user experience, UX, polish, safe outputs, create-issue, cookie label, fortune cookie, expires, max, Issue Monster, sub-issues, group, footer, checklist, single-file tasks, documentation, CLI help, error messages, show evidence

#### Captions

- Then there is delight: a daily agent that reviews docs, help texts and error messages.
- What changed most was not the reviewer but the issue it files: one cookie a day, which goes stale after two days.
- First, broad plans. None of them shipped as a pull request.
- Then one-file tasks, with the report kept in a separate discussion. About half merged; the rest went stale.
- Now a single issue holds the report and one or two small tasks. Did that work?
- So far every closed one merged within a day. Crack one open, though: the fix still touched a few files.

#### Rank

total: 71.2
scores: thesis 1, arc 3, focus 1, encoding 3, evidence 2, voice 3, memorability 2
fingerprint: 94018491fd12
rubric: 1
ranked: 2026-12-15
why: focus: three template cards, legend and four counters that repeat the card footers compete with the merge-rate story; 'Delight' label hides the finding. Capture: cookie unit glyphs per generation (0/4 → 6/13 → 4/5) read instantly.
fix: Before / after slope across three template generations (0/4 → 6/13 → 4/5 merged), templates collapsed to one-line cards; title "Smaller, self-contained cookie issues are the ones Copilot merges"

### Continuous Web Accessibility {#continuous-web-accessibility}

#### Notes

illustrative

#### Summary

A daily workflow tests the docs website across devices for accessibility, and Copilot ships one small, validated fix at a time; automated checks track progress but do not establish WCAG conformance.

#### Keywords

accessibility, a11y, WCAG, screen reader, assistive technology, skip link, touch targets, target size, headings, ARIA, accessible names, contrast, forced colors, Playwright, multi-device, docs website, daily improver, show evidence

#### Captions

- How do you keep a docs site accessible while it changes every day?
- Every day a workflow opens our docs on ten phones, tablets and desktops and files one report.
- And then someone has to fix every one of those findings?
- Copilot picks one finding and ships a focused fix. The pull request shows the before and after.
- Skip links, touch targets, headings and labels. Some regressed, and the next run caught them.
- Automated checks are not conformance, though. Keep a manual audit with real assistive technology.

#### Rank

total: 69.7
scores: thesis 1, arc 2, focus 1, encoding 3, evidence 3, voice 3, memorability 2
fingerprint: 8b4215f91b0f
rubric: 1
ranked: 2026-12-15
why: focus: six-step loop list and three criteria boxes crowd the left half; heading is a topic label. Capture: criteria × month dot timeline with re-fix marks and cumulative step line is a strong, truthful encoding.
fix: Event timeline with drill-in only: drop the numbered loop list to a one-line strip, accent the re-fix dots; title "17 small fixes in a year, and the daily run catches each regression"

### Merge fast, unslop daily {#merge-fast-unslop-daily}

#### Notes

illustrative

#### Summary

Merge many small pull requests quickly and let agentic reviewers and daily improvers clean up, instead of polishing each one through endless nit rounds.

#### Keywords

slop, nits, small PRs, velocity, cleanup, iterate

#### Captions

- A new philosophy is sweeping engineering teams: merge fast, and clean up daily.
- Instead of polishing every pull request through endless rounds of nits, you merge many small ones quickly.
- And who tidies up the slop left behind?
- Agentic reviewers and daily improvers handle the cleanup, so velocity stays high and the code keeps improving.

#### Rank

total: 75.8
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 3
fingerprint: eb8603afa32c
rubric: 1
ranked: 2026-12-15
fix: Side-by-side race / strike-out with the measured improver-PR bars as the Peak and the causal 'code keeps improving' claim softened to the −10k net lines shown; title "Merge fast, unslop daily: improvers removed 10,000 more lines than they added"

### Dreaming {#dreaming}

#### Notes

illustrative

#### Summary

Dreaming agents mine the activity between people and agents, such as review threads, sessions and failed runs, to design and optimize agentic workflows, prompts, skills and linters.

#### Keywords

mining, optimization, prompts, skills, linters, self-improvement, meta, show evidence

#### Captions

- This one sounds like science fiction: agents are now dreaming. Yes, you heard that right.
- Dreaming agents mine the activity between people and agents, like review threads, sessions and failed runs.
- And what do they do with all those memories?
- They use them to design and optimize agentic workflows, prompts, skills and linters. The system improves itself.

#### Rank

total: 68.2
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 3
fingerprint: d43d20e2c98d
rubric: 1
ranked: 2026-12-15
why: thesis: one-word label 'Dreaming' states no finding; captions recite the summary. Capture: 'illustrative · synthetic activity, patterns and designs' is visible, so the ×12/×7 numbers are labelled.
fix: Transform pipeline: activity cards cluster overnight into one accented design (the slices.SortFunc linter), then point to the three loops below; title "Agents dream over yesterday's friction and wake up with new linters and workflows"

### Mine · Refine · Apply {#mine-refine-apply}

#### Notes

illustrative

#### Summary

Recurring review corrections are mined into Go linters, refined through review, and applied across the repository.

#### Keywords

linters, review corrections, static analysis, go vet, analyzers, show evidence

#### Captions

- Tired of leaving the same review comment again and again? This next one is for you.
- Recurring review corrections get mined and turned into Go linters, the kind of static analyzers go vet runs.
- So the reviewer's pet peeve becomes a rule?
- Right. The linter is refined through review, then applied across the whole repository automatically.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: dfedfa0b07b8
rubric: 1
ranked: 2026-12-15
why: thesis: the triad heading names steps, not the result (65 analyzers from 73 PRs); illustrative loop is not labelled on the slide.
fix: Milestone timeline: analyzers accumulate month by month to 65, one accented review-to-linter story, visible 'loop illustrative' tag; title "A reviewer's repeated nit became one of 65 linters the repo now enforces"

### Explore · Reuse · Lint {#explore-reuse-lint}

#### Notes

illustrative

#### Summary

A daily code-analysis agent keeps a strategy cache to balance reusing proven strategies with exploring new ones, and every pattern it finds becomes a linter.

#### Keywords

strategy cache, code analysis, exploration, exploitation, linters, show evidence

#### Captions

- Next, a code-analysis agent that keeps notes on what works.
- It runs daily with a strategy cache, balancing proven strategies against exploring brand new ones.
- Reuse what works, but keep looking. Sounds like a good life motto.
- And it pays off, because every pattern it finds becomes a linter that guards the code from then on.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 338c1aae874f
rubric: 1
ranked: 2026-12-15
why: focus: cache, pattern grid, decline bars, vein timeline and four counters (~210 words) compete; too close to the linter-mining neighbour.
fix: Distribution + median → threshold: findings per run fall 8.3 → 3.7 as the grid fills, then one cached vein yields 13 merges; title "Reusing a cached strategy found 13 fixes after fresh exploration ran dry"

### Scan · Fix · Learn {#scan-fix-learn}

#### Notes

illustrative

#### Summary

The .NET runtime team's CI health loop: a scanner files known build errors, a fixer attempts fixes, and a feedback agent tunes both.

#### Keywords

.NET, dotnet, runtime, CI health, build errors, flaky, show evidence

#### Captions

- Over to the .NET runtime team, where CI health now runs on a loop.
- A scanner files known build errors, and a fixer agent attempts fixes for them.
- And if the scanner or fixer gets it wrong?
- A feedback agent tunes both of them. Scan, fix, learn, and the build keeps getting healthier.

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 3, voice 1, memorability 2
fingerprint: 36b6b9d375a8
rubric: 1
ranked: 2026-12-15
why: voice: captions recite the slide (56% overlap) and claim the build keeps getting healthier while the slide shows only 5 of 22 fixer PRs merged.
fix: Funnel with evidence strip: 305 issues → 270 closed → 22 fixer PRs → 5 merged → 12 prompt edits, with the feedback loop as the Peak; title ".NET's CI loop files 300 known errors and learns its way to better prompts"

### Spec-driven testing {#spec-driven-testing}

#### Notes

illustrative

#### Summary

Agents keep specifications current from human intent and code changes, and an enforcer turns the specification into tests that guard the next change.

#### Keywords

SpecOps, specifications, tests, requirements, enforcer, show evidence

#### Captions

- On testing: specifications are finally keeping up with the code.
- Agents keep specs current from human intent and from code changes, so the document never goes stale.
- A living spec. But does anyone check the code against it?
- An enforcer agent does, turning the specification into tests that guard the next change.

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 46a0c7280184
rubric: 1
ranked: 2026-12-15
why: Capture: final frame leaves the Enforce panel almost empty (one func line; the four ✓ tests and 'go test ok' never render), hiding the payoff; panels otherwise read cleanly.
fix: Trace across panels with the final frame showing the passing spec tests in Enforce, counters cut to spec PRs and TestSpec_ 0 → 415; title "Every merged change now leaves a spec, and the spec writes the tests"

### Spec · Model · Test {#spec-model-test}

#### Notes

illustrative

#### Summary

Specification requirements become TLA+ invariants; model checking explores every state, and its traces become conformance tests.

#### Keywords

TLA+, invariants, conformance tests, model checking, traces, show evidence

#### Captions

- Now for something a little more mathematical, folks. Formal methods enter the chat.
- Specification requirements become TLA+ invariants, and model checking explores every possible state of the system.
- Every state? That sounds thorough. What comes out the other end?
- Its traces become conformance tests, so the real code is checked against the proven model.

#### Rank

total: 75.8
scores: thesis 2, arc 2, focus 1, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: c80c9934b363
rubric: 1
ranked: 2026-12-15
why: focus: TLA+ source panel and dense measured box (~215 words) bury the point for non-specialists; TLA+/TLC not introduced. Capture: state graph with the red counterexample path to 'TerminalPersistence violated' is a vivid, distinctive Peak.
fix: Rescaled big number: 1,055,182 states checked in 16 minutes vs one mutant caught in 735 states, TLA+ code moved to notes; title "A model checker tried a million interleavings and caught the broken one in 735"

### Two workers, one git log: only the up-to-date claim can win {#work-queue-modeled}

#### Notes

illustrative

#### Summary

In an illustrative race on the work queue's git log, two workers write from the same head: compare-and-swap lands only the up-to-date write, and the stale one replays. The mutant BrokenCAS skips that check, erases a completed fact and fails TerminalPersistence.

#### Keywords

work queue, compare-and-swap, git log, race, stale write, replay, BrokenCAS, mutant, TerminalPersistence, show evidence

#### Captions

- Many workflow runs share one queue with no server. What happens when two of them write at once?
- Both read the same head. The first write still matches it and lands; the second is now stale, so compare-and-swap rejects it.
- So the loser just retries blindly?
- It replays the new commit first, sees that Work is taken and claims another. The Peak is the mutant: skip that check and a completed fact vanishes.
- And the model notices?
- It has to. The checker reports the broken invariant, which proves the model has teeth.

#### Visualization

slide-type: diagram
analytical-intent: flow, comparison
narrative-pattern: contrast, reveal
techniques: flow-diagram, timeline
composition: juxtaposed
animation: staged-transition
devices: annotation, direct-labels, evidence-drill

#### Rank

total: 45.5
scores: thesis 2, arc 2, focus 1, encoding 1, evidence 1, voice 1, memorability 1
fingerprint: ad1bf97ff0f4
rubric: 1
ranked: 2026-12-15
why: encoding: final frame renders quadrant 04 (mutants/witnesses) empty and the DAG gates without their PR outcomes, while the 17-name module list encodes nothing; only the CAS race carries meaning. memorability: second formal-methods slide after Spec · Model · Test.
fix: Merge into #spec-model-test or recast as Scenario console on the CAS panel alone: two workers race, the stale one replays, mutant BrokenCAS breaks it, ensure the final frame shows the mutant result; title "Two workers, one git log: only the up-to-date claim can win"

### Docs that heal {#docs-that-heal}

#### Notes

illustrative

#### Summary

Small agents update, simplify and test documentation the way a newcomer reads it, and a healer turns each gap into a rule for the updater; calls it cannot settle alone need a human owner before they expire.

#### Keywords

documentation, docs, newcomer, unbloat, glossary, self-healing, doc healer, prompt rules, rule learning, expiry, expires, not planned, tutorials, show evidence

#### Captions

- If you've ever been lost in a tutorial, you'll like this: docs that heal themselves.
- Small agents update, simplify and test the documentation the way a newcomer would actually read it.
- A healer turns each gap into a new rule for the updater, and early on almost every rule landed.
- Later the harder calls quietly expired after three days, so give those a human owner.

#### Rank

total: 69.7
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 3, voice 3, memorability 2
fingerprint: a71506fb1007
rubric: 1
ranked: 2026-12-15
why: focus: four agents, a workflow file, a doc diff, a tester report and five counters (~255 words) compete with the strong lapse finding.
fix: Milestone timeline: healer rules land monthly in grey, accent the June peak then the expired calls after it; make the final frame show the Noob Tester's ✗ gap (currently missing); title "The healer taught the doc writer nine rules, then its harder calls expired unowned"

### Multi-device tester {#multi-device-tester}

#### Notes

illustrative

#### Summary

A daily agent browses the documentation on phone, tablet and desktop viewports and files what breaks; Copilot fixes it, a developer reviews the pull request and the next run re-tests.

#### Keywords

mobile, responsive, viewports, playwright, browser testing, tablet, show evidence

#### Captions

- Checking your phone right now? So is this agent, on behalf of the docs.
- Every day it browses the documentation on phone, tablet and desktop viewports and files whatever breaks.
- Then what happens next, does someone have to fix it by hand?
- Copilot fixes it, a developer reviews the pull request, and the next run re-tests. A tidy little loop.

#### Rank

total: 68.2
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 1
fingerprint: bb2b67fffd77
rubric: 1
ranked: 2026-12-15
why: memorability: same Multi-Device Docs Tester already shown in Continuous Web Accessibility and as a row in Findings that land.
fix: Fold into #continuous-web-accessibility or recast as One in N: ten viewports pass, the 768px tablet fails, and the final frame shows the merged CSS fix in the PR panel (currently empty); title "Nine devices passed; the tablet header spilt 48 px and Copilot fixed it in hours"

### Findings that land {#findings-that-land}

#### Notes

illustrative

#### Summary

Docs auditor agents file what they find as issues; the findings handed to Copilot as one checkable defect get fixed by merged pull requests, while unassigned rolling reports mostly expire.

#### Keywords

audits, issues, docs auditor, defects, reports, follow-through, show evidence

#### Captions

- Let's dig into audit reports, and which findings actually get fixed.
- Docs auditor agents file their findings as issues. The ones handed to Copilot as one checkable defect get fixed.
- And the big rolling reports nobody is assigned to?
- They mostly expire. Lesson learned: make each finding a single checkable defect with a clear owner.

#### Rank

total: 78.8
scores: thesis 3, arc 1, focus 2, encoding 3, evidence 2, voice 3, memorability 3
fingerprint: 3bbfd6c9374b
rubric: 1
ranked: 2026-12-15
why: arc: static table with no steps, so the 79% vs 7% Peak arrives all at once; assignment-vs-fix causation not caveated for selection. Capture: sorted bars with a dashed cut between assigned and unassigned auditors make the split obvious; cards labelled illustrative.
fix: Predict, then reveal: show the two illustrative cards, ask which gets fixed, then sorted bars and the 79% vs 7% split with a selection caveat; title "Findings handed to Copilot as one defect get fixed; rolling reports expire"

### Personas · Probe · Patch {#personas-probe-patch}

#### Notes

illustrative

#### Summary

A daily agent role-plays software personas asking the workflow-authoring agent for automations, scores its answers, and re-runs one on a truncated guidance prefix to find rules the cut hides; Copilot moves them up and the next run re-scores.

#### Keywords

personas, role-play, evals, prompt truncation, scoring, guidance, show evidence

#### Captions

- Time for some role-play. An agent is pretending to be your software users.
- Daily, it plays personas asking the workflow-authoring agent for automations, then scores the answers it gets.
- Scoring answers is one thing. Is there a twist here?
- It re-runs one on a truncated guidance prefix to find rules the cut hides. Copilot moves them up, and the next run re-scores.

#### Rank

total: 69.7
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 3, voice 2, memorability 3
fingerprint: 199a96fac541
rubric: 1
ranked: 2026-12-15
why: focus: four lanes, scorecard, probe and counters (~195 words) dilute the cut-line Peak; 'guidance prefix' is unexplained. Capture: the Patch panel renders empty in the final frame, so the fix (rule moved to 2 KB) never shows.
fix: Threshold story: the 16 KB file with a labelled 8,000 B line, the fork-PR rule beyond it flagged, then tweened above it with the final frame holding the moved rule; title "The agent never saw the fork-PR rule until we moved it above the 8,000-byte cut"

### Push SDLC {#push-sdlc}

#### Notes

illustrative

#### Summary

A task arrives with its own squad of human-led AI agents that join the developer's repository, pair with them, then step back and leave their decisions behind.

#### Keywords

squad, team, pairing, SDLC, AI agents, onboarding

#### Captions

- A different kind of team pattern now: help that arrives with the task.
- Each task comes with its own squad of human-led AI agents that join the developer's repository.
- So do those agents simply take over the work entirely?
- They pair with the developer, then step back and leave their decisions behind.

#### Rank

total: 73.7
scores: thesis 2, arc 2, focus 2, encoding 3, evidence -, voice 2, memorability 2
fingerprint: ae8dbcd9bd0f
rubric: 1
ranked: 2026-12-15
why: Capture: squad files strike out on completion leaving only .squad/decisions.md accented, a truthful visual for 'the team leaves, its decisions stay'.
fix: Stepped timeline and crew clusters: squad arrives, pairs, leaves with only .squad/decisions.md accented; title "The task arrives with its own squad and leaves its decisions behind"

### Speech To Agent {#speech-to-agent}

#### Notes

illustrative

#### Summary

A dictation glossary maps misheard speech-to-text phrases to exact identifiers, so spoken prompts produce terms agents can grep.

#### Keywords

dictation, voice, speech-to-text, glossary, transcription, show evidence

#### Captions

- For the folks who talk to their computers, this one is for you.
- A dictation glossary maps misheard speech-to-text phrases to the exact identifiers they were meant to be.
- So mumbling at the agent actually works now?
- Pretty much. Spoken prompts come out with precise terms that agents can grep for in the code.

#### Rank

total: 59.1
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 1, voice 2, memorability 3
fingerprint: f74d9caba751
rubric: 1
ranked: 2026-12-15
why: evidence: '214 matches in 31 files' is unlabelled as measured or illustrative and the illustrative label is hidden; heading is a label.
fix: Code ↔ consequence split: 'cash memory' → grep 0 matches, then glossary row → 214 matches, with a visible measured/illustrative tag; title "Say 'cash memory', grep cache-memory: a glossary turns speech into symbols"

### For PMs {#for-pms}

#### Notes

illustrative

#### Summary

Agentic workflows also serve product managers: an existing team habit triggers an agent, which leaves an artifact for a human to decide on.

#### Keywords

product managers, product, habits, artifacts, non-engineers

#### Captions

- Not an engineer? Stick around, because this one is for product managers.
- Agentic workflows serve PMs too. An existing team habit triggers an agent, no new process required.
- And what does the PM get out of it?
- The agent leaves an artifact, and a human makes the decision. Agents prepare, people decide.

#### Rank

total: 63.2
scores: thesis 1, arc 2, focus 2, encoding 2, evidence -, voice 3, memorability 2
fingerprint: 9e620b28bb3e
rubric: 1
ranked: 2026-12-15
why: thesis: 'For PMs' is an audience label; the point 'your habits are already triggers' sits in a side box.
fix: Swimlane hand-off loop: habit → agent → artifact → human for intake, then launch readiness, accenting the human decision; title "Your team's habits are already triggers; agents prepare, PMs decide"

### If every PR needs deep human review, you don’t trust your process. {#if-every-pr-needs-deep-human-review-you-dont-trust-your-process}

#### Notes

illustrative

#### Summary

Trust the process: if every pull request needs deep human review, improve checks, agent reviewers and tests until a skim is enough.

#### Keywords

trust, review, process, confidence, skim

#### Captions

- Here's a spicy take: if every pull request needs deep human review, you do not trust your process.
- The fix is not more reviewing. It is better checks, agent reviewers and tests.
- So we keep improving the process until what, exactly?
- Until a quick skim is enough. Build confidence into the process, and trust it.

#### Rank

total: 68.2
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 1, voice 2, memorability 2
fingerprint: af57bcf9aea2
rubric: 1
ranked: 2026-12-15
why: Evidence: '1H REVIEW VS 30SEC SKIM' and the 16 merge icons render with no visible ILLUSTRATIVE label. Arc raised: final frame shows a layered build (muted claim → fill race with merge icons stacking under the skim → green call to action).
fix: slide-patterns 'Side-by-side race': keep the fill race and merge-icon count, stack named checks/agent reviewers/tests onto the skim lane as it fills, add an ILLUSTRATIVE tag and crop the mascot clear of the pills; title "Add checks until a 30-second skim is enough"

### FinOps {#cost-optimization}

#### Summary

Band header (FinOps): more value, less tokens.

#### Keywords

FinOps, cost optimization, cost, spend, tokens, budget, savings

#### Captions

- Up next, the FinOps section.
- We will look at how to get more value from agents while spending fewer tokens.
- Keep your wallets handy, folks.

#### Rank

total: 45.6
scores: thesis 1, arc 1, focus 2, encoding 2, evidence -, voice 1, memorability 1
fingerprint: 74bc37366a3c
rubric: 1
ranked: 2026-12-15
why: 'More value, less tokens' is an ungrammatical slogan with no dramatic question (where do tokens go, and what stops them?); captions recite it ('Keep your wallets handy').
fix: Predict, then reveal opener (data-stories §8): ask where an agent run's tokens go, reveal the context re-read as the dominant bar (labelled ILLUSTRATIVE) and light the cards that attack each slice: "Most agent spend is re-reading context, so cut the reads, not the work".

### Cost management {#cost-management}

#### Notes

illustrative

#### Summary

Cut agent spend by scheduling less often, fetching data in deterministic steps, capping credits, using sub-agents and choosing a model for each run.

#### Keywords

spend, credits, scheduling, sub-agents, model routing, tokens, show evidence

#### Captions

- Let us talk money. How do teams keep agent spend under control?
- Schedule less often, fetch data in deterministic steps, cap credits, and use sub-agents for focused work.
- Any help picking which model to pay for?
- Yes, model routing picks a model for each run. Small habits add up to real savings.

#### Rank

total: 72.7
scores: thesis 1, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: e222e3fcbf1a
rubric: 1
ranked: 2026-12-15
why: thesis: 'Cost management' is a topic label; the −96% finding sits in the chart, not the heading.
fix: Keep the code ↔ consequence split (annotated front matter driving the labelled illustrative credit waterfall) and promote the finding to the heading; title "Five front-matter edits cut weekly credits by 96%"

### Every turn re-reads the context {#context-window-simulation}

#### Notes

illustrative

#### Summary

An illustrative simulation of a 20-turn agent session. The model is stateless, so every turn sends the whole history again; billed input grows far faster than the tokens written, and a full context window forces compaction.

#### Keywords

context window, input tokens, stateless model, compaction, tool output, simulation

#### Captions

- Twenty turns, eight thousand tokens of tool output each. How many input tokens do we pay for?
- About seven times what was ever written. The model is stateless, so each turn re-reads the whole history. Drag tool output down and the bill falls fast.

#### Visualization

slide-type: data
analytical-intent: temporal, comparison
narrative-pattern: reveal
techniques: bar-chart, line-chart
composition: juxtaposed
animation: none
devices: direct-labels, predict-reveal, reference-line

#### Rank

total: 83.3
scores: thesis 3, arc 1, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: f8850cc4d021
rubric: 1
ranked: 2026-12-15
why: arc: static slide; the predict-reveal lives only in captions and the slider, nothing steps.
fix: Predict, then reveal recipe: empty axes and the question → pause → cumulative billed line draws past the new-tokens line → compaction marker; title "You pay 7× the tokens you ever wrote"

### Switching models re-reads the context {#model-switch-simulation}

#### Notes

illustrative

#### Summary

An illustrative simulation with illustrative prices. A prompt cache belongs to one model, so switching a long session to a cheaper model re-reads the whole context; switching late can cost more than staying, while a fresh session with a short handoff costs least.

#### Keywords

smaller model, model switch, prompt cache, handoff, session cost, simulation

#### Captions

- Two turns from the end, we switch to a model at a quarter of the price. Do we save?
- No. The cache belongs to the old model, so the switch re-reads everything. Switch earlier and it pays off, but a fresh session with a short handoff is cheaper still.

#### Visualization

slide-type: data
analytical-intent: comparison
narrative-pattern: reveal
techniques: line-chart, bar-chart
composition: juxtaposed
animation: none
devices: direct-labels, predict-reveal, reference-line

#### Rank

total: 74.2
scores: thesis 3, arc 1, focus 2, encoding 2, evidence 3, voice 3, memorability 2
fingerprint: 44eaa2d80530
rubric: 1
ranked: 2026-12-15
why: arc: static slide; the +2% switch penalty is a near-invisible gap between overlapping lines in the capture, only the bar panel carries it.
fix: Predict, then reveal with a Before / after slope (or dot plot zoomed on the last 10 turns) of stay, switch and handoff, accenting the switch spike; title "Switching models late costs more than staying"

### Cost guardrails {#cost-guardrails}

#### Notes

illustrative

#### Summary

Layered guardrails stop runaway agents: execution controls, including the experimental user rate limit, throttle events, the daily budget blocks runs before activation, per-run limits hard-stop a run, and optional central admission approves or denies each run before it starts.

#### Keywords

rate limit, budget, limits, admission, runaway, throttle, max-ai-credits, show evidence

#### Captions

- On cost: how to stop a runaway agent before it runs up the bill.
- Guardrails are layered. Execution controls, including an experimental user rate limit, throttle events first.
- And if throttling alone is not enough to stop it?
- A daily budget blocks runs before activation, per-run limits hard-stop a run, and optional central admission approves or denies each run.

#### Rank

total: 53
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 2, voice 1, memorability 2
fingerprint: 811456094e86
rubric: 1
ranked: 2026-12-15
why: focus: tiers, five gates, 12-line front matter and a credit panel at once, and the top-right EXPERIMENTAL tag overlaps the BUDGET/ADMIT labels; voice: captions recite the gate list.
fix: Boundary map with travelling packets: one runaway event stopped at each gate in turn, fix the overlapping experimental tag, move front matter to notes; title "Four gates stop a runaway agent before it runs up the bill"

### Budget steering {#budget-steering}

#### Notes

illustrative

#### Summary

As a run nears its AI-credit or time budget, the firewall's API proxy appends a notice to the end of the agent's next model request saying what is left and what to do, once per conversation, so the agent submits what it has before the hard stop and audit records every delivery.

#### Keywords

budget notice, API proxy, time limit, credits, context, hard stop, show evidence

#### Captions

- What happens when an agent is about to run out of budget? We have the answer.
- As a run nears its credit or time budget, the firewall's API proxy appends a notice to the agent's next model request.
- A heads-up for the agent. What does the notice actually say?
- What is left and what to do, once per conversation, so the agent submits its work before the hard stop. Audit records every delivery.

#### Rank

total: 60.6
scores: thesis 1, arc 3, focus 2, encoding 1, evidence 2, voice 2, memorability 2
fingerprint: 50bcf8b13d9f
rubric: 1
ranked: 2026-12-15
why: encoding: the final frame (PDF) renders empty — blank conversation, empty notice box and unfilled budget bar, so the threshold story never lands.
fix: Threshold story recipe: make the last step hold the filled budget bar at 90%, both notices and the agent's reply (static final state for export); title "A budget warning lets the agent ship before the hard stop"

### Model routing {#model-routing}

#### Notes

illustrative

#### Summary

With model: router, each run gets the cheapest model and reasoning effort that is good enough for its task and stakes, and audit shows why.

#### Keywords

router, cheapest model, reasoning effort, model selection, router/economy, router/balanced, router/robust, default routing, model-routing: false, opt out, show evidence

#### Captions

- What if the same workflow gets an easy task one day and a hard one the next?
- With model set to router, each run gets the cheapest model and reasoning effort good enough for its task and stakes.
- Cheap is great, but can we see why it chose what it chose?
- Yes. Audit shows the reasoning behind each choice, so savings never become a mystery.

#### Rank

total: 56.1
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: a3667058e0c0
rubric: 1
ranked: 2026-12-15
why: focus: the final frame shows the MODEL/EFFORT/COST split-flap stuck on garbage ('07FGJP1U'), competing with three panels; thesis is a label.
fix: Router / hub fan-out that settles to a real model/effort/cost readout on the last step, then the measured before/after bars as the Peak; title "Routing cut cost per run 75% with quality unchanged"

### Adaptive routing {#adaptive-routing}

#### Notes

illustrative

#### Summary

With learning: true, the router's top three picks for a routed workflow compete on its runs. Every run is judged and updates that model's success rate. The workflow starts on the router's first pick, tries the cheapest pick and switches once it keeps passing, and when that model fails, tries the next cheapest the same way, so it keeps saving without repeating failures.

#### Keywords

routing learning, model-routing learning, learning: observe, router top three, incumbent, trial, back-to-back tests, routing judge, success rate, bandit, cheaper model, switch models, total cost, cost per success, gh aw routing status, show evidence

#### Captions

- The router picks a good model on average. But what if one workflow could get by on something cheaper?
- That is adaptive routing. The router's top three picks compete, and every run is judged and updates that model's success rate.
- So it starts on the router's first pick, then tries a cheaper one?
- Right. The cheapest pick gets trial runs, and once it keeps passing it takes over, so every run costs less.
- And when that cheap model fails?
- It tries the next cheapest pick, which takes over once it keeps passing. The workflow keeps saving, and the failure does not pile up.

#### Rank

total: 81.8
scores: thesis 2, arc 3, focus 3, encoding 3, evidence 1, voice 3, memorability 2
fingerprint: fda3ae25cd73
rubric: 1
ranked: 2026-12-15
why: evidence: $36→$19 and −47% are illustrative but no illustrative label is visible.
fix: Run variance (quantile dotplot) per model card plus a visible 'Illustrative' tag on the cost chart; title "The cheapest model that keeps passing takes over"

### Move repeated fetches into steps {#deterministic-ops}

#### Notes

illustrative

#### Summary

In an illustrative daily PR summary, run history shows the agent making the same data-gathering calls in the same order every run. gh aw audit flags the run as Partially Reducible To Deterministic. Moving those calls into steps: commands that write a file the agent reads turns the dial from 100% to about 29% agentic. The next run drops from 412k to 118k tokens and from 34 to 10 agent turns, while the agent still picks the highlights from the same PR data.

#### Keywords

deterministic, steps, tokens, data gathering, scripts, pre-fetch, gh aw audit, partially reducible to deterministic, agentic fraction, agent turns, show evidence

#### Captions

- A cheaper model helps, but some turns need no model at all. Here are thirty runs of one daily PR summary workflow.
- See the gold bars? The same twenty-four fetch calls, in the same order, every run. Audit flags it as partially reducible to deterministic.
- So most of the agent's turns just gather data?
- About seventy percent. Move those calls into steps that write a file, and the agent just reads it and reasons.
- And what does that do to the token bill?
- In this illustrative run, it drops from four hundred twelve thousand to about one hundred eighteen thousand. Seventy-one percent fewer, and the agent still picks the highlights.
- Nice. But the agent still calls tools, and every response lands in context too.

#### Visualization

slide-type: data
analytical-intent: comparison, flow
narrative-pattern: transformation
techniques: bar-chart, small-multiples, flow-diagram
composition: sequential
animation: staged-transition
devices: highlight, direct-labels, annotation, predict-reveal, evidence-drill
continuity: the gold fetch bars from run history become the steps: rows and their output file, and the saved share of the next-run bar is drawn in the same gold

#### Rank

total: 45.5
scores: thesis 1, arc 2, focus 1, encoding 1, evidence 1, voice 2, memorability 2
fingerprint: 37b9e491e727
rubric: 1
ranked: 2026-12-15
why: encoding: the final frame's payoff contradicts the claim — 'after' bar shows 412k, same as before, and the −71% never renders; 418k/70% still lack an illustrative label.
fix: Transform pipeline ending on a correct before/after bar (412k → ~120k) with an 'Illustrative' tag and the dial as the only accent; title "70% of the turns just fetch data — move them to steps"

### CLI vs MCP {#cli-vs-mcp}

#### Notes

illustrative

#### Summary

A fat MCP call such as listing code scanning alerts pours every field of every alert into the context; with gh-proxy and cli-proxy the agent works in bash, discovers each CLI through --help, writes the full response to a file and pipes out only the answer with jq, sort and head, so data grows on disk instead of in context.

#### Keywords

gh-proxy, cli-proxy, jq, bash, context window, MCP tools, tokens, show evidence

#### Captions

- A head-to-head matchup: CLI versus MCP, and your context window is the prize.
- A fat MCP call, like listing code scanning alerts, pours every field of every alert into context.
- That sounds expensive. So what is the alternative approach?
- With gh-proxy and cli-proxy, the agent saves the full response to a file and pipes out only the answer with jq.

#### Rank

total: 65.2
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: d99ce59b2c32
rubric: 1
ranked: 2026-12-15
why: thesis: 'CLI vs MCP' is a topic label; the bash lane is nearly empty in the final frame, so the pipe-the-answer payoff never shows.
fix: Side-by-side race with a context meter per lane; finish the bash lane with file → jq → one-line answer and show the measured 16.7k → 12.8k on the meters; title "Pipe the answer, not the response: data grows on disk, not in context"

### Inlined Skills & Agents {#inlined-skills-and-agents}

#### Notes

illustrative

#### Summary

Defer detailed instructions into inline skills and delegate focused work to smaller-model agents, with real workflow examples showing both patterns in use.

#### Keywords

skills, sub-agents, smaller models, delegation, prompt size, show evidence

#### Captions

- Prompts getting too long? Here is an engineering tip.
- Defer detailed instructions into inline skills, and delegate focused work to agents running on smaller models.
- Does anyone actually work this way in practice?
- Real workflow examples show both patterns in use. Smaller prompts, smaller models, same results.

#### Rank

total: 63.6
scores: thesis 1, arc 2, focus 1, encoding 3, evidence 3, voice 1, memorability 2
fingerprint: 7625006a3980
rubric: 1
ranked: 2026-12-15
why: focus: three lanes plus a four-card stats row in three hues; voice: captions claim 'same results' while the slide says success ≠ measured savings.
fix: Keep the before/after context-per-turn bars as the Peak, move the monolithic lane and stats row to notes; title "Load instructions on demand and per-turn context shrinks"

### Audit & Optimize {#audit-and-optimize}

#### Notes

illustrative

#### Summary

A health agent spots a failing or costly workflow, audits its unified session through the agentic-workflows skill, and tunes it so the next run is cheaper.

#### Keywords

audit, optimization, health, cost, tuning, failing workflow, show evidence

#### Captions

- Next, a health agent that checks up on other workflows.
- It spots a failing or costly workflow, then audits its unified session through the agentic-workflows skill.
- A doctor for workflows, then. And what is the treatment?
- It tunes the workflow, so the next run is cheaper. Diagnosis and cure in one loop.

#### Rank

total: 62.1
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 1, voice 2, memorability 2
fingerprint: 7c1179f5ca0e
rubric: 1
ranked: 2026-12-15
why: evidence: run figures (58, 412k, 41 turns, 5× search) carry no illustrative label and the next-run result is not shown; thesis is a label.
fix: Keep the swimlane hand-off loop and close on a labelled illustrative next-run delta after 'approves'; title "A health agent finds the costly run and ships the fix"

### Token efficiency is security {#token-efficiency-is-security}

#### Notes

illustrative

#### Summary

An illustrative U-shaped curve shows token waste rising when an agent's privileges are too restrictive or too permissive; the audit-and-optimize loop converges on least privilege, and one measured gh-aw change shows that cutting cost also shrinks the attack surface: routing Auto-Triage Issues off a pinned model cut its weekly AI Credits and removed its OpenAI secrets and egress.

#### Keywords

token efficiency, security, least privilege, token waste, attack surface, agent privileges, overprivileged, underprivileged, U-curve, blocked calls, retries, unused tools, excessive context, toolsets, network allowlist, deterministic pre-step, model right-sizing, model routing, AI Credits, AIC, credentials, API key, Auto-Triage Issues, gh aw logs, lock file, GitHub Next, show evidence

#### Captions

- Here's a question we hear a lot: is token efficiency only about cost?
- Not at all. Too few privileges cause blocked calls and retries, too many add unused tools and context. Both waste tokens.
- So every audit and optimize pass moves the workflow toward least privilege?
- Exactly. When our triage workflow swapped a pinned model for cost routing, its logged credits fell sharply, and its OpenAI keys and egress disappeared.
- Optimize cost, and you shrink the attack surface too.

#### Rank

total: 80.3
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 3
fingerprint: 1fec42b08cdc
rubric: 1
ranked: 2026-12-15
fix: Before / after slope recipe for the measured panel: accent the 1,894→219 credits and 16→0 secret references as one slope after the illustrative U-curve; title "Cutting tokens cut 16 secret references to zero"

### Agentic Engineering {#agentic-engineering}

#### Summary

Band header (Agentic Engineering): an agent is a loop around a model; engineer what surrounds it: the providers, tools and code it reaches, when it runs or skips, what it remembers and hands off, and how its session is measured.

#### Keywords

engineering, agentic engineering, agent loop, providers, tools, context, scheduling, memory, handoffs, search, measurement

#### Captions

- Up next, the Agentic Engineering section.
- At its core an agent is a loop. Everything else is engineering around that loop.
- What it can reach, when it runs, what it remembers, and how you measure it: the nuts and bolts of agents that work well.

#### Rank

total: 50.9
scores: thesis 2, arc 2, focus 1, encoding 1, evidence -, voice 2, memorability 1
fingerprint: 7b8ceb6160d2
rubric: 1
ranked: 2026-12-15
why: Eighteen tiny cards with glitched labels ('compositionILLUSTR… SYNTHETIC…', 'Matt Pocock Skills Reviewer · real workflow · synthetic…') form a wall, and the reach/run/remember/measure frame is not used to group them; 'an agent is a loop' is only spoken.
fix: Router / hub fan-out opener: draw the agent loop at the centre, then fan out four labelled spokes (reach, run, remember, measure) each collecting its cards as one step, with headings as labels: "An agent is just a loop; everything around it is engineering".

### An Agent Is a Loop {#agent-is-a-loop}

#### Notes

illustrative

#### Summary

At its core an agent engine is a loop: it sends the whole conversation and tool definitions to a stateless cloud model, runs each requested tool call locally, appends the result and resends until the model answers without a tool call, so verbose tool output is paid again on every later request and prompt caching can discount the repeated prefix when it hits, while modern engines layer context management, compaction, permissions, hooks, recovery and subagents on top.

#### Keywords

agent loop, agentic loop, engine loop, tool calling, tool use, function calling, bash tool, conversation history, context window, stateless LLM, prompt caching, cache hit, cache miss, cached input tokens, uncached input tokens, output tokens, token cost, cost ledger, illustrative pricing, verbose tool output, context management, compaction, subagents

#### Captions

- Strip an agent down and you find a loop: send the conversation to the model, run the bash command it asks for, append the result, send again.
- The model is stateless, so every request resends the whole history, and a long tool log is paid for again on every later turn.
- So what makes that affordable?
- Prompt caching bills a matching prefix at a lower rate when it hits, though hits are never guaranteed, and real engines add compaction, permissions, hooks and subagents on top.

#### Rank

total: 81.8
scores: thesis 2, arc 3, focus 1, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: 0999f455f815
rubric: 1
ranked: 2026-12-15
why: Focus: about 265 words at the last step (loop code, conversation, ledger, extras list) compete with the token-bar peak.
fix: Scenario console archetype: dim the code and extras list to muted context, let the token bars and the cache-miss vs hit ledger carry the peak; title "Every tool log is paid again on every later request"

### Any agent, any provider {#any-agent-any-provider}

#### Notes

illustrative

#### Summary

One Markdown workflow switches its coding agent and model provider with two front matter lines while keeping the same guardrails.

#### Keywords

engines, Copilot, Claude, Codex, Gemini, models, providers, show evidence

#### Captions

- Switching agents used to mean a rewrite. Not anymore.
- One Markdown workflow switches its coding agent and model provider with just two front matter lines.
- And the safety guardrails? Do they survive the switch?
- They stay exactly the same. Any agent, any provider, one set of guardrails.

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: cb23e0c76708
rubric: 1
ranked: 2026-12-15
why: Capture confirms a clean code ↔ consequence split with nested guardrail boxes ticked 'same'; minor render defect: stacked 'repro/repro/new' chips overlap the LOCK label.
fix: Code ↔ consequence split with stepped engine swaps (copilot → claude → codex): only lines 4–5 change while the nested guardrail rows tick 'same'; fix the overlapping lock chips; title "Two lines swap the agent; the guardrails never move"

### Bring your own key {#bring-your-own-key}

#### Notes

illustrative

#### Summary

Bring your own key separates the workflow, engine, model, provider endpoint, credential and bill: keys stay in repository secrets or keyless OIDC, only the AWF API proxy holds them, and the provider account behind the credential pays for inference.

#### Keywords

BYOK, bring your own key, COPILOT_PROVIDER_BASE_URL, COPILOT_PROVIDER_API_KEY, COPILOT_PROVIDER_WIRE_API, engine.env, model-provider, COPILOT_PROVIDER_WIRE_MODEL, OpenAI-compatible, router, gateway, LLM gateway, vendor-neutral, myrouter, MYROUTER_API_KEY, endpoint, allow-list, Anthropic, ANTHROPIC_API_KEY, copilot-requests, COPILOT_GITHUB_TOKEN, OIDC, workload identity federation, WIF, engine.auth, id-token, API proxy, AWF, credentials, secrets, gh aw secrets set, billing, AI Credits, inference, show evidence

#### Captions

- Can we run agentic workflows on our own model provider and our own contract?
- Yes. The workflow, engine and model stay separate from the provider endpoint, the credential and the bill.
- So where does the key live, and does the agent ever see it?
- It lives in repository secrets or comes from keyless OIDC. Only the API proxy holds it, and the account behind the key pays.

#### Rank

total: 59.1
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: 2cce784c3c28
rubric: 1
ranked: 2026-12-15
why: Focus/memorability: capture confirms tabs, 12-line code, six-row stack, four-box flow and two footnotes all on the final frame; reads like its config-to-stack neighbours.
fix: Boundary map with travelling packets: follow one credential from OIDC to the AWF proxy, stop it at the dashed agent-container wall, land the bill on the provider account; mute the six-row stack; title "The proxy holds your key; the agent never touches it"

### MCP through the gateway {#mcp-through-the-gateway}

#### Notes

illustrative

#### Summary

Front matter declares MCP servers under tools, mcp-servers and safe-outputs; the sandboxed agent reaches them only through the MCP gateway on the host, which exposes only allowed tools, drops items below min-integrity, adds each server's secret outside the sandbox and logs every call for audit, while writes become safe-output proposals.

#### Keywords

Model Context Protocol, MCP servers, mcp-servers, tools, allowed, tool allowlist, min-integrity, integrity filtering, safeoutputs, GitHub MCP server, toolsets, container, secrets, gh aw mcp inspect, gh aw audit, MCP tool usage, gateway log, show evidence

#### Captions

- Let's talk tools. How does an agent in a workflow actually use MCP servers?
- You declare them in front matter: the GitHub server, a containerized server with an allowed list, and safe outputs.
- So does the agent connect to each of those servers directly?
- No. It sees one endpoint, the MCP gateway on the host. The gateway exposes only allowed tools and filters low-integrity items.
- And the keys for those servers, where do they live?
- The gateway adds them outside the sandbox and logs every call for audit. Writes only become proposals for the safe-outputs job.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 26f5f0849593
rubric: 1
ranked: 2026-12-15
why: Thesis: 'MCP through the gateway' is a topic label; the finding lives only in the kicker. Capture is clean, but the gateway-log strip is mostly empty.
fix: Router / hub fan-out with travelling packets: draw sandbox → gateway → server wires and step a call, a dropped low-integrity item, a secret injection and a write turned proposal, filling the log strip line by line; title "Every MCP call stops at one gateway outside the sandbox"

### Read the hits, not the files {#index-and-search}

#### Notes

illustrative

#### Summary

Experimental: a plain indexing job builds a search index outside the agent, and the agent job, with no checkout and no write tools, queries it and reads only the matching passages instead of whole files.

#### Keywords

QMD, search index, retrieval, RAG, BM25, vector search, embeddings, MCP, query, get, artifact, cache-memory, contents: none, checkout: false, tokens, token cost, experimental, show evidence

#### Captions

- How does it find the right code fast? Not by reading every file. In this illustrative run, whole files cost about one hundred eighty thousand tokens.
- So an ordinary job with read access builds a search index first, then hands it to the agent job as an artifact. This search is still experimental.
- And the agent job gets that index without a checkout?
- Right, its contents permission is none. It runs one query, gets two passages, and reads about nine thousand tokens.
- That's roughly twenty times fewer. Could the agent rebuild or tamper with the index?
- No, it has no update or embed tool. Which raises a question: how little of the repository does it actually need?

#### Visualization

slide-type: data
analytical-intent: comparison, flow
narrative-pattern: contrast, reveal
techniques: bar-chart, flow-diagram, big-number
composition: sequential, juxtaposed
animation: progressive-reveal, staged-transition
devices: predict-reveal, perspective, direct-labels, highlight, evidence-drill

#### Rank

total: 87.9
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 3, memorability 2
fingerprint: a6d6bd6bc311
rubric: 1
ranked: 2026-12-15
fix: Predict, then reveal recipe: keep the 180k vs 9k bars, drop or label the stray 'qmd 31k' figure and mute the job-boundary detail; title "Read two hits, not forty files: twenty times fewer tokens"

### Precision checkout {#precision-checkout}

#### Notes

illustrative

#### Summary

Narrow a large repository checkout to what an agentic task needs with fetch-depth, sparse-checkout patterns, ref and fetch, and per-entry paths; gh-aw keeps full blobs, sparse checkout is not a security boundary, and shallow history limits Git operations.

#### Keywords

checkout, sparse checkout, sparse-checkout, shallow clone, fetch-depth, monorepo, ref, fetch, path, repository, multiple checkouts, github-token, submodules, lfs, partial clone, blobless, blob filter, merge-base, git blame, agent context, checkout time, show evidence

#### Captions

- Big monorepo, small task. Does the agent really need every file and every commit?
- No. Set fetch depth to one, then list sparse checkout patterns for just the packages the task touches.
- Does sparse checkout download less?
- Not in gh-aw. It narrows the working tree, but full blobs still arrive, because the agent has no credentials to fetch more later.
- Add a ref, extra branches to fetch, or a second repository at its own path.
- And remember: sparse is not a security boundary, and shallow history limits log, blame and merge base.

#### Rank

total: 66.7
scores: thesis 1, arc 3, focus 1, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 0ef10f432f1d
rubric: 1
ranked: 2026-12-15
why: Thesis/focus: topic-label heading; final frame shows tree, history, tabs, two caveats and four metric bars together. Evidence raised: 'SYNTHETIC' and 'SIMULATED · NOT MEASURED' labels and %-of-full-clone baselines are visible.
fix: Rescaled big number / before-after slope: let the struck-through tree shrink 48,206 → 2,566 files (5%) as the peak, then move the caveats to a muted release strip; title "Check out 5% of the monorepo, not all of it"

### Compose workflows from shared parts: review once, reuse everywhere {#imports-and-reuse}

#### Notes

illustrative

#### Summary

Workflows are composed from small shared parts: each part is written without a trigger and reviewed once, and every workflow imports it instead of copying it. Compiling merges the parts by field rule and hashes them into each lock; a new workflow is a few import lines, reusing the same parts with its own typed inputs, and editing a part reaches every workflow that imports it once each is recompiled.

#### Keywords

imports, shared components, shared parts, composition, reuse, includes, modules, uses, with, import-schema, typed inputs, cross-repo imports, merge rules, frontmatter hash, stale lock, recompile, gh aw compile, show evidence

#### Captions

- How do teams share the pieces they assemble? They write each part once, with no trigger, and review it once.
- Each workflow is composed by importing those parts: nine imports, no copies, and every lock is hashed.
- A new workflow is three import lines, reusing the same parts with its own inputs.
- Edit one part, and all six workflows pick it up once they are recompiled. So who keeps shared workflows current?

#### Visualization

slide-type: diagram
analytical-intent: flow, hierarchy
narrative-pattern: journey, accumulation
techniques: flow-diagram, custom:fan-out-import-graph, custom:travelling-packets
composition: single
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 84.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: f928e4bb9644
rubric: 1
ranked: 2026-12-15
fix: Router / hub fan-out: fix the duplicated heading text, reconcile the caption's 'nine imports' with the twelve import edges drawn, and land on the one-edit-six-stale peak; title "Review a part once; one edit reaches every importer"

### Workflow Maintenance {#workflow-maintenance}

#### Notes

illustrative

#### Summary

Agentic workflows are versioned software: one gh aw upgrade refreshes the dispatcher skill and Copilot setup steps, applies codemods, refreshes action pins and recompiles lock files, checking each lock against the old lock's manifest so new secrets or actions need --approve. With --create-pull-request the result is one reviewable pull request with a summary and release highlights; --org repeats it in every repository. Shared workflows with a source: field update separately with gh aw update.

#### Keywords

lifecycle, maintenance, upgrade, gh aw upgrade, create-pull-request, auto-merge, org, organization, fleet, gh aw update, gh aw fix, gh aw compile, codemods, actions-lock.json, action pins, lock files, safe update, gh-aw-manifest, approve, release highlights, source field, three-way merge, version control, pull request

#### Captions

- Reuse spreads one workflow across many repositories. So how do you keep all of them current when gh-aw ships a release?
- One command. gh aw upgrade refreshes the setup, applies codemods, re-pins actions and recompiles every lock file.
- What if the new lock file quietly adds a secret or a new action?
- The compiler compares it with the old lock's manifest, so anything new needs your approval. Everything lands in one pull request, and with org, one per repository.

#### Visualization

slide-type: diagram
narrative-pattern: accumulation, contextualization
techniques: custom:stage-cards, custom:pull-request-card, custom:org-grid
composition: juxtaposed
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation

#### Rank

total: 72.7
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 4dfe1f28e4b6
rubric: 1
ranked: 2026-12-15
why: Focus raised: capture is well grouped (command bar, eight-repo grid, one PR card) with a single purple accent; the repeated grid reads as one idea, not a wall of text.
fix: Transform pipeline: step the four stages, collapse them into the PR card, then fan out to the org grid as the peak with earlier panels muted; title "One upgrade command becomes one reviewable pull request per repository"

### Skills install on demand and show up in the session {#skills}

#### Notes

illustrative

#### Summary

Team know-how travels with a workflow as skills: marking a pull request ready for review calls the skills reviewer, whose activation job installs its commit-pinned skills on demand for that run only; the unified agent session records which skills were installed and which one the agent actually used, next to the review comment it produced, and exports every event to OpenTelemetry; the next agent or a human then fixes the comment.

#### Keywords

skills, SKILL.md, on-demand install, gh skill install, pinned skills, commit pin, activation job, .github/skills, ready_for_review, slash command, Matt Pocock Skills Reviewer, unified agent session, UAS, session trace, skill.inventory, skill.invoked, safe_output.result, OpenTelemetry, OTel, OTLP log records, gh-aw.session.event_type, pull request review comment, REQUEST_CHANGES, Copilot fix, resolved conversation, show evidence

#### Captions

- How does team know-how travel with a workflow? As skills. Mark a pull request ready for review, and the Matt Pocock Skills Reviewer is called.
- Its five skills install on demand, each pinned to a commit, for this run only.
- The session records the skill the agent used, next to the review comment it produced, and exports both to OpenTelemetry.
- Then the next agent, or a human, fixes it. So across many reviews, does that know-how show up where work is judged?

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: journey
techniques: code-listing, custom:pr-timeline, custom:trace-wire
composition: juxtaposed
animation: progressive-reveal, ambient
devices: highlight, annotation, direct-labels, evidence-drill

#### Rank

total: 77.3
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: ba27168c6589
rubric: 1
ranked: 2026-12-15
why: Encoding/evidence raised: the trace wire from the [/tdd] comment to skill.invoked tdd carries the message, and 'REAL WORKFLOW · SYNTHETIC PULL REQUEST' plus commit pins are visible.
fix: Trace across panels: keep the wire as the peak and accent only the tdd row and comment, muting the other four skills; title "Every review comment traces back to the skill that wrote it"

### Nearly half of skill-tagged review comments got a follow-up {#skills-in-review}

#### Summary

Measured on gh-aw's own pull requests: 46% of the skills reviewer's 7,696 skill-tagged inline comments got a reply, a code change after, or a resolved thread; the signals overlap, and most replies came from Copilot because every comment asks it to act.

#### Keywords

skills reviewer, review comments, follow-up, outcomes, Copilot replies, resolved threads, skill tag, unit chart, measured, OpenTelemetry, skill.invoked, show evidence

#### Captions

- The skills reviewer leaves thousands of tagged comments. Did any of them actually lead somewhere?
- We counted. Of 7,696 skill-tagged comments, about a third got a reply, mostly from Copilot, because every comment asks it to act.
- And beyond replies? Did code change or threads close?
- Code changed after 27% and 14% were resolved. These overlap, so the Peak is the union: 46% got at least one follow-up.
- So why trust the skill tag rather than session telemetry?
- Because skill.invoked fired in one of 419 runs; the agent reads skill files directly. The tag on each comment is the reliable usage signal.

#### Visualization

slide-type: data
analytical-intent: part-to-whole
narrative-pattern: reveal
techniques: unit-chart, bar-chart, sparkline
composition: sequential
animation: progressive-reveal
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 51.5
scores: thesis 1, arc 1, focus 1, encoding 2, evidence 3, voice 1, memorability 2
fingerprint: 45ef9eacb74c
rubric: 1
ranked: 2026-12-15
why: Arc/focus/thesis: capture confirms a static five-panel dashboard of ~30 numbers under a topic-label heading; captions recite panels without naming a peak.
fix: Funnel with evidence strip: comments → author replied → code changed → resolved, landing on the 46% acted-on share, with the annotated weekly history and OTel panel muted or drillable; title "Nearly half of skill-tagged review comments led to action"

### Instructions Janitor {#instructions-janitor}

#### Notes

illustrative

#### Summary

A daily agentic workflow keeps instruction files readable by agents that see only a file's first bytes: it packs each file's contract above a marker, moves duplicates to one home and splits long files, then proposes the fix as a pull request.

#### Keywords

instructions janitor, instruction prefix, 8,000 bytes, 7,500-byte contract, prompt truncation, instruction-prefix-end, check-instruction-prefixes, deduplication, line limits, .github/aw, Copilot CLI, daily workflow, measured, show evidence

#### Captions

- Some agents only read the first eight thousand bytes of an instruction file. What happens to the rules below that?
- They vanish. So a daily janitor packs every file's must-follow rules near the top, above a marker.
- And when the same rule lives in three files?
- It keeps one home and links to it, splits files that grow too long, and opens a pull request, or does nothing when all is clean.

#### Rank

total: 60.6
scores: thesis 1, arc 1, focus 1, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: b418ff766328
rubric: 1
ranked: 2026-12-15
why: Thesis/arc/focus: label heading, no steps; capture shows the before/after limit-line chart plus loop, monthly bars, run totals and a prompt strip at once.
fix: Threshold story recipe: before values → 7,500/8,000 limit lines → over-limit files flagged → after values tween under the line as the peak, then PR totals as release; title "A daily janitor pulled 27 contracts back under 7,500 bytes"

### Fuzzy schedules {#fuzzy-schedules}

#### Notes

illustrative

#### Summary

Fuzzy schedules such as daily hash each workflow to its own stable, off-peak time so runs never spike together; hourly, every N minutes, hours or days and weekly forms scatter too, while only a raw cron stays fixed; and the All You Can Eat pattern wakes often but skips while its last output is open, serving one item at a time as people consume them.

#### Keywords

cron, schedule, daily, hourly, off-peak, scatter, all you can eat, show evidence

#### Captions

- Traffic report for your workflows: fuzzy schedules are keeping the roads clear.
- A daily schedule hashes each workflow to its own stable, off-peak time, so runs never spike together.
- Clever. Does every kind of schedule get scattered like that?
- Most do, though raw cron stays fixed. The All You Can Eat pattern wakes often but skips while its last output is open.

#### Rank

total: 80.3
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: 438b4f62ff4b
rubric: 1
ranked: 2026-12-15
fix: Hypothetical → measured morph: keep the midnight spike morphing into the measured scatter, move the syntax table and All You Can Eat panel into later steps or a column; title "Hashed schedules spread 111 daily workflows away from midnight"

### Staggering cuts the queue {#runner-queue-simulation}

#### Notes

illustrative

#### Summary

An illustrative runner simulation compares simultaneous and staggered arrivals at the same runner capacity. Spreading the work can shorten the queue, but too few runner slots still cause a backlog.

#### Keywords

fuzzy schedules, runner queue, capacity, simulation, staggered arrivals

#### Captions

- Same jobs, same runners. Can changing the start times really clear the queue?
- Yes. With four slots, staggered runs start right away. Try one fewer slot: now both schedules queue. Spreading starts helps, but it doesn’t add capacity.

#### Visualization

slide-type: data
analytical-intent: comparison
narrative-pattern: reveal
techniques: line-chart
composition: juxtaposed
animation: none
devices: direct-labels, predict-reveal

#### Rank

total: 84.8
scores: thesis 3, arc 1, focus 3, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: eff8ad9edcab
rubric: 1
ranked: 2026-12-15
why: Arc: static slide; the slider reveal depends entirely on the presenter, with no stepped build to a peak.
fix: Predict, then reveal: step 4 slots (only fixed queues) → 3 slots (both queue) as presenter steps while keeping the slider; title "Staggering clears the queue, but it can't add runners"

### Week of daily runs {#week-of-daily-runs}

#### Summary

A measured week of gh-aw's daily workflows by weekday and UTC hour shows the fuzzy scatter at fleet scale: nothing runs at 00 or 01 UTC, the quiet 02 to 05 UTC hours carry the most, weekends lighten as weekday-only reports drop out, and no hour holds more than a small share of the fleet.

#### Keywords

schedule, heatmap, UTC, weekday, fleet, runs, load

#### Captions

- We have the numbers on a measured week of gh-aw's own daily workflows.
- Plotted by weekday and UTC hour, the fuzzy scatter shows up at fleet scale. The earliest hours after midnight stay empty.
- So where does the load actually land during the week?
- The quiet early-morning UTC hours carry the most, weekends lighten, and no hour holds more than a small share.

#### Rank

total: 81.8
scores: thesis 2, arc 2, focus 3, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 259c0103d9e1
rubric: 1
ranked: 2026-12-15
fix: Heat map with playhead: promote the footer finding to the heading and annotate the hot 02–05 UTC band and lighter weekends; title "No midnight, no stampede: 144 daily workflows, at most 17 an hour"

### Don’t Run the Agent {#dont-run-the-agent}

#### Notes

illustrative

#### Summary

The cheapest agent call is the one never made: cheap deterministic gates from triggers to noop short-circuits run first, and an experimental model-based skip decision only when necessary.

#### Keywords

skip, gates, noop, skip-if, pre-activation, cheap checks, show evidence

#### Captions

- My top money-saving tip is a simple one: do not run the agent.
- The cheapest agent call is the one never made. Cheap deterministic gates, from triggers to noop short-circuits, run first.
- And what if those cheap gates cannot decide on their own?
- Only then, if necessary, an experimental model-based skip decision steps in. Cheap checks first, agents last.

#### Rank

total: 78.8
scores: thesis 3, arc 2, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: e2972e60d74f
rubric: 1
ranked: 2026-12-15
why: Focus/encoding raised: capture shows one orange skip line dropping events at each gate, later gates muted, and a cheap → model-based gradient bar that maps cost truthfully.
fix: Funnel with evidence strip: step the gates cheapest first, each lifting its share of events onto the skip line, ending at the experimental decision, with a visible illustrative label; title "Most runs should stop before the agent ever starts"

### It’s ok to say no(op) {#its-ok-to-noop}

#### Notes

illustrative

#### Summary

When there is nothing to do an agent calls the noop safe output instead of inventing work, and when a run goes wrong it reports the missing tool, missing data or incomplete run rather than faking a result. Measured runs of gh-aw itself, counted with gh aw audit, show how often each honest outcome occurs.

#### Keywords

noop, no-op, hallucination, report_missing_tool, report_missing_data, report_incomplete, missing tool, missing data, honest failure, diagnostics, gh aw audit, measured, show evidence

#### Captions

- Here's a lesson in honesty: sometimes the best thing an agent can do is nothing at all.
- When there is nothing to do, the agent calls the noop safe output instead of inventing an issue or a fake finding.
- And when a run hits a wall, say a missing tool, missing data or a crashed server?
- It reports exactly that, missing tool, missing data or incomplete, instead of faking a result. Silence never counts as a noop.

#### Rank

total: 56.1
scores: thesis 2, arc 1, focus 2, encoding 1, evidence 3, voice 1, memorability 2
fingerprint: 18a4873bfa02
rubric: 1
ranked: 2026-12-15
why: Encoding: the measured counts (168 noop, 266 incomplete of 712) are printed as text labels, not lengths, and nothing builds; captions ignore that report_incomplete outnumbers noop.
fix: Funnel with evidence strip (data-stories §8): tempting-vs-honest contrast → sorted bars for the four outcomes across 712 runs → accent report_incomplete as the peak; title "Most honest runs say 'incomplete', not 'nothing to do'".

### Agent memory {#agent-memory}

#### Notes

illustrative

#### Summary

Agents start every run empty, so pick a memory store by how long state must live: cache-memory for scratch state in the Actions cache, comment-memory for notes on one issue or pull request, repo-memory for a git branch with no expiry. In each, the agent edits a local copy and a separate step saves it after the run.

#### Keywords

memory, agent memory, cache-memory, comment-memory, repo-memory, persistence, state, lifetime, retention, eviction, Actions cache, git branch, managed comment, update_cache_memory, push_repo_memory, comment_memory, show evidence

#### Captions

- Every agent run starts empty. When the job ends, its workspace is gone. So where does memory live?
- cache-memory keeps scratch state in the Actions cache until it sits idle for seven days. comment-memory keeps notes in one comment on the issue or pull request.
- And for state that must outlive both?
- repo-memory commits files to a git branch with no expiry. In every store, the agent edits a local copy, and a separate step saves it after the run.

#### Visualization

slide-type: diagram
analytical-intent: comparison
narrative-pattern: contrast, overview-to-detail
techniques: bar-chart, custom:store-cards, code-listing
composition: sequential
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, evidence-drill

#### Rank

total: 71.2
scores: thesis 3, arc 2, focus 1, encoding 3, evidence 2, voice 1, memorability 2
fingerprint: 11329c42ac11
rubric: 1
ranked: 2026-12-15
why: Focus: three dense cards with scope/good-for/saved-by plus code compete with the lifetime chart; captions recite the card text (58% overlap). Capture: the lifetime bar chart (length = how long state survives, cache fading) is a strong position/length encoding.
fix: Stepped timeline (slide-patterns) on the lifetime bars alone: one store per step pinned at its lifetime, card detail behind evidence-drill; title "Choose memory by how long state must live: run, thread or forever".

### Memory with a History {#memory-with-a-history}

#### Notes

illustrative

#### Summary

Ledgers keep append-only records on their own git branch, replayed each run into a read-only SQLite projection; the agent queries it and can only queue a change, which the trusted push job validates and appends for the next run, so history is never rewritten.

#### Keywords

ledger, tools.ledger, append-only, git branch, SQLite, projection, ledger_query, ledger_append, push_ledger_changes, safe outputs, history, state, compaction, show evidence

#### Captions

- Agent memory with a history: ledgers keep append-only records on their own git branch, replayed each run into a read-only SQLite database.
- The agent queries that database, and can only request a change. The write is queued, not visible in this run.
- So who actually writes to the ledger?
- The trusted push job validates the request and appends it. The next run replays the longer history, and nothing is ever rewritten.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: overview-to-detail
techniques: swimlane, code-listing, custom:handoff-arrow
composition: panels
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, evidence-drill

#### Rank

total: 84.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: fe0ad80b33e5
rubric: 1
ranked: 2026-12-15
fix: Swimlane hand-off loop (slide-patterns): add a visible ILLUSTRATIVE tag and strike the queued row into run 42 as the Peak; title "The agent only asks; the trusted job appends, and history is never rewritten".

### Durable execution {#durable-execution}

#### Notes

illustrative

#### Summary

Experimental: when the agent calls the request-continuation safe output with hints, its native session is checkpointed and the next run is dispatched, which restores the session and continues instead of starting over.

#### Keywords

request-continuation, request_continuation, safe outputs, durable, resume, checkpoint, continuation, hints, dispatch, aw_context, chain, max, session, experimental, show evidence

#### Captions

- Experimental, and very welcome: agents that pick up where they left off.
- When the work outgrows one run, the agent requests continuation and leaves hints for its successor.
- So the next run does not start from scratch?
- Right, it restores the session, reads the hints and carries on. No request, no checkpoint: the chain stops.

#### Rank

total: 56.1
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 3e7c5cad9a3b
rubric: 1
ranked: 2026-12-15
why: Thesis: topic-label heading; the real point (resume the session, not the side effects) is buried in the footer among six competing panels.
fix: Swimlane hand-off loop (slide-patterns): run 57 → checkpoint → run 58 in steps, with 'what comes back' as the Peak strike-out of workspace edits; title "Resume the session, not the side effects".

### Agents Trigger Agents {#agents-trigger-agents}

#### Notes

illustrative

#### Summary

Agents chain through safe-output dispatches with typed inputs and completion signals, each running inside its own workflow run.

#### Keywords

dispatch, workflow_dispatch, chaining, orchestration, call workflow, show evidence

#### Captions

- Chain reaction: agents are now triggering other agents.
- They chain through safe-output dispatches, with typed inputs and completion signals passed along.
- Does that mean one giant run doing everything?
- No, each agent runs inside its own workflow run. Orchestration without one big tangle.

#### Rank

total: 59.1
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 1, voice 2, memorability 1
fingerprint: 039d4af7b6d4
rubric: 1
ranked: 2026-12-15
why: Memorability: three-box run chain reads like the durable-execution run 57→58 neighbour. Evidence: capture confirms runs 301–303 and issue 88 carry no visible illustrative label. Capture is cleaner than text implied (focus 2).
fix: Boundary map with travelling packets (slide-patterns): a typed-input packet crosses each run boundary as data, never instructions; label synthetic runs; title "Each agent gets its own run; only typed data crosses the line".

### Safe outputs expire so human attention does not {#ephemerals}

#### Notes

illustrative

#### Summary

Safe outputs can carry their own end: close-older, deduplicate-by-title, expires, hide-older-comments and stop-after close, drop or collapse stale agent output, so the items still asking for human attention stay few instead of piling up.

#### Keywords

ephemerals, expires, expiry, cleanup, close-older-issues, close-older-discussions, deduplicate-by-title, hide-older-comments, stop-after, agentics-maintenance, noise, notifications, human attention, illustrative, show evidence

#### Captions

- Who cleans up what agents leave behind? Here are three illustrative weeks where no output has an end date.
- In this synthetic replay, nineteen reports, discussions, comments and drafts all stay open, and every one of them waits on a human.
- So what changes when the same outputs carry their own end?
- Close-older replaces the last report, duplicates are dropped, expires closes stale discussions and drafts, older comments are hidden, and stop-after ends the schedule.
- And on day twenty-one, only four items still ask for attention. That is fifteen fewer.
- Exactly. Safe outputs expire so human attention does not. But with this many agents at work, how do we see what every agent did?

#### Visualization

slide-type: data
analytical-intent: comparison
narrative-pattern: contrast
techniques: swimlane, line-chart, big-number
composition: dashboard
animation: playhead, staged-transition
devices: annotation, reference-line, evidence-drill

#### Rank

total: 92.4
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 2
fingerprint: 3dd07677d445
rubric: 1
ranked: 2026-12-15
fix: Lockstep dashboard (data-stories §8): keep the playhead, mute swimlane labels until each rule acts so the 19 → 4 line is the only accent; title "Safe outputs expire so human attention does not: 19 open items become 4".

### Every engine writes one record that audit, graders and agents all read {#unified-agent-session}

#### Notes

illustrative

#### Summary

Every agentic workflow run, whichever engine runs it, writes one unified agent session: a JSON Lines file where each line is one time-ordered event with its type, essential data and a provenance tag naming its source, with secrets redacted before writing; audit turns it into an agent bill of materials (AgBOM) linked to the workflow SBOM, experimental graders score it without model calls, and agents read it through the agentic-workflows MCP server.

#### Keywords

UAS, unified agent session, unified agentic session, multi-agent, multi-engine, Copilot, Claude, Codex, Pi, aw_session.jsonl, JSONL, JSON Lines, session.format, event type, provenance, redaction, audit, AgBOM, agent bill of materials, OWASP ACS, run.obom.agbom.json, SBOM, CycloneDX, BOM-Link, graders, grader.result, audit --search, BM25, audit-diff, logs, agentic-workflows MCP, trace, telemetry

#### Captions

- How do we see what every agent did? Each run writes one file, and every source appends a line to it.
- Copilot, Claude, Codex or Pi: the lines look the same.
- Each line says what happened and which source wrote it, with secrets masked.
- Audit reads it into an agent bill of materials, and graders score it without calling a model.
- Can an agent read that record to fix itself?

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: overview-to-detail
techniques: code-listing, custom:record-lenses, flow-diagram
composition: nested
animation: progressive-reveal, staged-transition
devices: highlight, annotation, direct-labels

#### Rank

total: 83.3
scores: thesis 3, arc 3, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 59a338c83aa6
rubric: 1
ranked: 2026-12-15
fix: Router / hub fan-out (slide-patterns): many sources fan into one JSONL file, then three readers fan out, replacing the long code listing with one highlighted line; title "Every engine writes one record that audit, graders and agents all read".

### Agents that debug agents {#agents-that-debug-agents}

#### Notes

illustrative

#### Summary

Any agent can debug a failed agentic workflow through the agentic-workflows MCP server: logs lists the workflow's runs, audit reads one run's unified session and names a key finding with a recommendation (such as a missing tool), the agent edits the front matter and calls compile, and audit-diff against the next run confirms the fix.

#### Keywords

debugging, troubleshooting, root cause, logs, audit, audit-diff, compile, MCP server, gh aw mcp-server, agentic-workflows MCP, unified session, key findings, recommendations, missing tool, report_missing_tool, report_incomplete, bash allow-list, tools, run comparison, aw-failure-investigator, show evidence

#### Captions

- A triage run stopped short overnight. Instead of reading raw logs, ask an agent to find out why.
- Through the agentic-workflows MCP server it calls logs, spots the one run that did not finish, then audits that run's session.
- And the audit says what went wrong?
- It names the cause: jq was not in the bash allow-list. The agent adds it, recompiles, and audit-diff on the next run confirms the fix.

#### Visualization

slide-type: diagram
narrative-pattern: journey, overview-to-detail
techniques: custom:tool-call-bar, custom:run-list, custom:session-timeline, custom:front-matter-diff
composition: juxtaposed
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, evidence-drill

#### Rank

total: 92.4
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 2
fingerprint: 3cb56e61089c
rubric: 1
ranked: 2026-12-15
fix: Trace across panels (slide-patterns): keep the three numbered panels but dim each previous panel as the next lands, with audit-diff 1 → 0 missing tools as the Peak; title "One audit names the missing tool; the next run proves the fix".

### A/B test the agent. Guardrails can veto the winner. {#experiments-graders-and-evals}

#### Notes

illustrative

#### Summary

Experimental: A/B test the agent like a product change: an experiment splits the runs between two workflow variants, version A and version B, a deterministic grader scores every run, and gh aw experiments analyze compares the variants on the primary metric; mandatory guardrail metrics from graders or evals can still reject a statistically clear winner, so a change that gets cheaper by breaking something else is not promoted.

#### Keywords

A/B testing, A/B test, traffic split, version A, version B, control, candidate, winner, experiments, graders, evals, variants, guardrails, guardrail_metrics, mandatory guardrail, guardrail_failed, REJECT, PROMOTE, EXTEND, insufficient_samples, min_samples, Mann-Whitney, mann_whitney, statistical test, primary metric, execution-step-count, tool-failure-count, LLM requests, quantile dotplot, gh aw experiments analyze, prompt variants, show evidence

#### Captions

- How do we know a change made it better? A/B test it. An experiment splits the runs between two prompts: A, detailed, and B, concise.
- Twenty runs each, and a grader counts every run's model requests. No opinions, and no model doing the judging.
- B wins. About a third fewer requests, and the statistical test says it's no fluke.
- But guardrails get a vote. An eval still finds the fixes explained, and a grader counts failed tool calls. The cheapest concise runs are the ones whose tools failed.
- So the analyzer rejects the winner. If a grader can veto a win, what else can a grader check?

#### Visualization

slide-type: data
analytical-intent: distribution, comparison
narrative-pattern: contrast, reveal
techniques: quantile-dotplot, custom:ab-split, code-listing, table
composition: juxtaposed
animation: progressive-reveal, staged-transition
devices: predict-reveal, reference-line, annotation, highlight, direct-labels, evidence-drill
continuity: a runs pill splits traffic 50/50 down two branches into the A and B strips, a token rides its branch as each run lands; frontmatter lines light as each step acts; the B WINS call is struck through, not replaced, when REJECT lands; dots keep their positions from collect through verdict, and the guardrail step only rings existing B dots, so the veto lands on the same runs that won

#### Rank

total: 95.5
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: d2f127ea0465
rubric: 1
ranked: 2026-12-15
fix: Run variance (quantile dotplot) with Predict, then reveal (data-stories §8): shrink the front matter behind evidence-drill so the dotplot and veto dominate; title "B is 37% cheaper, and a guardrail still vetoes it".

### Grade the session, not just the answer {#the-grader-catalog}

#### Summary

Experimental: every agent run leaves a recorded Unified Agent Session, and built-in graders score how the agent worked, not just what it shipped: each asks one question of that record (cost, tools, recovery, policy, behaviour, dynamics, memory), none calls a model so the same session always gets the same grades, and a few run on every session while the rest are opt-in.

#### Keywords

graders, built-in graders, session grading, agentic session, agent session, Unified Agent Session, UAS, trace graders, deterministic grading, no model call, reproducible scores, defaults, default graders, opt-in graders, frontmatter graders, metrics, cost, tool success, retries, loops, policy, trajectory, compaction, history retrieval, context and memory, grader catalog, unit chart, small multiples, show evidence

#### Captions

- Every agent run leaves a record: each model request, tool call, retry and network hit, kept as one session.
- Seventy-seven built-in graders read that record, each asking one question: what did it cost, did its tools work, what did it remember.
- And here is the point: zero of seventy-seven call a model. Same session in, same scores out.
- Ten grade every run by default: cost, tool success, loops and retries. The other sixty-seven you switch on.
- A pass on the answer hides how the agent got there. Grade the session, and open any square for its formula.

#### Visualization

slide-type: data
analytical-intent: part-to-whole, comparison, distribution
narrative-pattern: reveal, contrast
techniques: unit-chart, small-multiples
composition: single
animation: morph, progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 84.8
scores: thesis 3, arc 2, focus 3, encoding 3, evidence 3, voice 1, memorability 2
fingerprint: 6af1128ded11
rubric: 1
ranked: 2026-12-15
why: Voice: captions recite the printed text ("Same session in, same scores out", "Every agent run leaves a record"), 57% overlap, adding no perspective. Capture: a clean unit chart by question with the ten defaults outlined is a strong, focused encoding.
fix: Drillable unit chart by question (slide-patterns): let all 77 cells flip to 'no model' as the Peak, with captions explaining why determinism matters for comparison; title "All 77 graders score the session without calling a model".

### Delivered is not adopted {#delivered-is-not-adopted}

#### Summary

Delivery and adoption are separate facts: a safe output that was applied is delivered, but most delivered outputs are accepted by rule, by automation or as bookkeeping, many have no evidence yet and some are rejected. Only a person's explicit acceptance counts toward value, so measure the thin ribbon of human adoption across the whole fleet before claiming value, and treat missing evidence as unknown, never zero.

#### Keywords

delivery, adoption, delivered vs adopted, adoption rate, output lifecycle, lifecycle ledger, Metrics Collector, accepted_human, explicit_human, accepted_automation, accepted_delivery_fallback, fallback delivery, rejected, pending, unknown, not applicable, partial coverage, value attribution, safe outputs, gh aw logs --adoption, sankey, flow, measured, fleet, show evidence

#### Captions

- Every applied safe output counts as delivered. Over two weeks, gh-aw's own workflows delivered more than five thousand.
- Most were accepted by rule at delivery: comments, reviews and labels. Others are bookkeeping. No person was asked.
- Hundreds have no answer yet. Missing evidence is unknown, not zero, and some outputs were rejected outright.
- Only a person's yes counts toward value: about three in a hundred. Pull requests fared best. Measure that ribbon before you claim value.

#### Visualization

slide-type: data
analytical-intent: flow, part-to-whole
narrative-pattern: reveal, contrast
techniques: sankey
composition: single
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 95.5
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: 830e05a56b07
rubric: 1
ranked: 2026-12-15
fix: Funnel with evidence strip (data-stories §8) as a sankey: fix the '1643.1%' run-together label so 164 and 3.1% read separately; title "Of 5,250 delivered outputs, only 3 in 100 were adopted by a person".

### Turn Intent into Value {#turn-intent-into-value}

#### Notes

illustrative

#### Summary

Experimental: the same Markdown that becomes automation also defines value: a design agent extracts its goal, what counts, how to check and what it ships into one deterministic value function, frozen before any results are seen.

#### Keywords

value function, intent, goals, metrics, acceptance criteria, deterministic measurement, experimental, show evidence

#### Captions

- Now an experimental twist: the same Markdown that drives automation can also define its value.
- A design agent extracts the goal, what counts, how to check it and what it ships.
- And all of that turns into one value function?
- One deterministic value function, frozen before any results are seen, so nobody moves the goalposts later.

#### Rank

total: 71.2
scores: thesis 2, arc 1, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 3a0a719cff2b
rubric: 1
ranked: 2026-12-15
why: Arc: all three stages are visible at once and the single step only adds a code listing. Capture: colour-matched highlights map each Markdown phrase to its design field truthfully, and the ILLUSTRATIVE label is visible.
fix: Transform pipeline (slide-patterns): markdown → extracted phrases fly into the four design fields → the frozen value function with a lock as the Peak, code behind evidence-drill; title "Your workflow's own words define its value, frozen before any results".

### Deliver · Accept · Attribute {#deliver-accept-attribute}

#### Notes

illustrative

#### Summary

Experimental: one workflow pull request, followed on its GitHub timeline, earns attributed value only after it is delivered, a person accepts it, equal windows around the merge show the outcome change and its files survive the whole window: event-aligned, not sole causation.

#### Keywords

attribution, pull request, acceptance, merge window, outcome measurement, survival, experimental

#### Captions

- Still in the experimental corner, let's follow a single workflow pull request along its timeline.
- It earns attributed value only after it is delivered and a person actually accepts it.
- That sounds strict. What else has to happen?
- Equal windows around the merge must show the outcome change, and its files must survive the whole window.

#### Rank

total: 71.2
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 55e22bd36f72
rubric: 1
ranked: 2026-12-15
why: Thesis: a three-noun label; the finding (+5 fields attributed only after every gate passes) is not in the title. Capture: gate timeline plus 5,5,5…|0,0,0 before/after cells with an accented +5 card read cleanly.
fix: Before / after slope (data-stories §8): the 7-day windows around the merge with the 5 → 0 drop accented and gates ticking in steps; title "One merged pull request earns +5 fields only after all four gates pass".

### From Delivery to Value {#from-delivery-to-value}

#### Frozen

Measured, curated record of Schema Feature Coverage; change it only on an explicit request naming this slide.

#### Summary

Experimental: the full record of a workflow puts every opened and merged pull request, the all-author outcome line and its before and after windows on one timeline: a strong outcome, with value attributed only where every gate passes.

#### Keywords

historical replay, attribution window, pull requests, outcomes, survival, value measurement, experimental

#### Captions

- Zooming out now, from one pull request to a workflow's full record.
- Every opened and merged pull request lands on one timeline, with the all-author outcome line and its before and after windows.
- So a strong outcome automatically counts as the workflow's win?
- Not quite. Value is attributed only where every gate passes. Careful accounting, still experimental.

#### Rank

total: 71.2
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: f3186a209f0e
rubric: 1
ranked: 2026-12-15
why: Thesis: topic-label heading; the surprise (coverage 71% → 100%, yet only +5 fields attributed to one merge) is not stated in the title. Capture: annotated line chart with before/after windows, opened/merged rugs and the accented excerpt box is a strong encoding.
fix: Milestone timeline (data-stories §8): grey all-author line → accent the one gated merge → perspective number '+5 fields attributed of the whole rise'; title "Coverage reached 100%, but only one merge earned attributed value".

### Enterprise {#enterprise}

#### Summary

Band header (Enterprise): agents run inside your controls (your rules, your runners, your identities, your traces), asking whether an agent can do real work while only allowlisted traffic crosses your perimeter; a perimeter map groups the band's slides into those four zones, shows model API calls leaving only through the firewall allowlist and outside events entering only through the webhook gateway, and tags the experimental pieces (OIDC token broker, connectors, webhook gateway).

#### Keywords

enterprise, perimeter, firewall allowlist, governance, Actions policies, self-hosted runners, identities, GitHub App, OIDC, connectors, webhook gateway, traces, OpenTelemetry, SBOM, admins, platform teams

#### Captions

- So value only counts where every gate passes. For admins, the enterprise itself is the next gate: can an agent work here without leaving our controls?
- It can. Your rules govern the run, your runners execute it, your identities scope it, and your collector keeps its traces. Only allowlisted traffic, like calls to the model API, gets out.
- And when an outside service, like Jira, wants to start a run?
- It comes in through a verified gateway, still treated as untrusted input. That gateway is experimental, like the token broker and connectors, and every step still leaves a trace you own.
- So where does it start?
- With the most boring part: a workflow compiles to plain Actions YAML. That's infrastructure as code.

#### Visualization

slide-type: header
narrative-pattern: journey
techniques: custom:boundary-map
composition: single
animation: progressive-reveal

#### Rank

total: 38.6
scores: thesis 1, arc 1, focus 2, encoding 1, evidence -, voice 1, memorability 1
fingerprint: a1dc0c9b1a20
rubric: 1
ranked: 2026-12-15
why: 'Any agent, any provider, any scale' repeats the Agentic Engineering slide title and misstates the band (governance, your runners, your identities, your traces); four cards show kicker text ('ILLUSTRATIVE · synthetic trace') instead of headings.
fix: Boundary map opener: the organisation's perimeter with runners, identity broker, connectors and collector inside it, each lighting its agenda card in turn, labels from slide headings: "Agents run inside your controls: your runners, your identities, your traces".

### Agentic workflows compile to plain Actions, so everything you run Actions on still applies {#infrastructure-as-code}

#### Notes

illustrative

#### Summary

An illustrative triage.md compiles to plain Actions YAML in triage.lock.yml (real compiler lines, excerpted): its trigger stays an ordinary on: block, its permissions become read-only agent job scopes, its network allow list becomes an AWF firewall step in the agent job, and its safe output becomes a separate safe_outputs job that alone can write, after threat detection. The result is six plain Actions jobs committed next to the source, so everything you run Actions on still applies.

#### Keywords

infrastructure as code, IaC, compile, gh aw compile, lock file, .lock.yml, plain Actions YAML, frontmatter, trigger, permissions, network allow list, AWF firewall, safe outputs, safe_outputs job, threat detection, jobs, pull request review, show evidence

#### Captions

- A Markdown file, then. What does the compiler actually turn it into?
- Take this illustrative triage workflow. Its trigger stays an ordinary on block, and its permissions become read-only scopes on the agent job.
- And the parts that sound new, like the network allow list?
- Ordinary steps. The allow list becomes a firewall config the agent runs through, and the safe output becomes its own job, the only one allowed to write.
- So the lock file is the real thing?
- Six plain Actions jobs, committed beside the source and reviewed in a pull request, like any other workflow you already govern.

#### Visualization

slide-type: code
narrative-pattern: transformation, reveal
techniques: code-listing, flow-diagram
composition: juxtaposed
animation: staged-transition
devices: highlight, direct-labels, annotation, evidence-drill
continuity: answers the Enterprise header's closing question and hands the lock file to github-native-governance

#### Rank

total: 47
scores: thesis 1, arc 1, focus 1, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: 40bd6312cfa5
rubric: 1
ranked: 2026-12-15
why: Capture confirms: topic-label heading over a static code panel, four control cards and eight governance chips all at once; the chips preview the next slides, so nothing builds or stands out in the band.
fix: Code ↔ consequence split (slide-patterns.md) staged as a Transform pipeline: each highlighted frontmatter line lights the card it compiles into, ending on the .lock.yml; drop chips the next slides own. Title: "Agentic workflows compile to plain Actions, so everything you run Actions on still applies"

### Agentic jobs answer to the same rules as any other job {#github-native-governance}

#### Notes

illustrative

#### Summary

An agentic workflow compiles to ordinary Actions jobs, so the controls admins already trust govern it: Actions policies check its SHA-pinned actions, a protected environment holds its safe-outputs write job for required reviewers, and a branch ruleset gates the pull request it opens. GH_AW_* variables set with gh aw env add enterprise, organization or repository defaults, but only as cooperative defaults that workflow frontmatter can override.

#### Keywords

governance, Actions policy, allowed actions, SHA pinning, protected environments, required reviewers, environment, safe-outputs, rulesets, branch protection, required checks, GH_AW_DEFAULT_*, GH_AW_POLICY_*, GH_AW_MAX_AI_CREDITS, gh aw env, organization variables, enterprise, defaults, lock file, admins, show evidence

#### Captions

- Which rules still apply to agentic jobs? The same ones as every other job. Here is one lock file: every action is pinned to a full commit, and your Actions policy checks it.
- The agent job reads its AI credit budget from an organization variable, set with gh aw env. That one is a default, not a lock: frontmatter still wins.
- The job that writes runs in a protected environment, so it waits for your required reviewers.
- Its pull request into main still has to pass your branch ruleset's checks and review.
- Any other job meets the same three gates; only the defaults are new. But where do those jobs actually run?

#### Visualization

slide-type: diagram
narrative-pattern: journey, contrast
techniques: custom:gate-track, code-listing
composition: juxtaposed
animation: staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 83.3
scores: thesis 3, arc 3, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: c0cc61f09ffd
rubric: 1
ranked: 2026-12-15
fix: Side-by-side race / strike-out (slide-patterns.md): animate the agentic and any-other-job columns hitting each gate together, muting the lock listing after step 1 to cut words, and land the dashed cooperative-default row as the Peak. Title: "Agentic jobs pass the same three gates as any other job; only the defaults are new"

### Every job runs on your runners, and the compiler enforces it {#operator-owned-infrastructure}

#### Notes

illustrative

#### Summary

Self-hosted runners are first class: runs-on moves only the agent job, require_self_hosted_runners in aw.json makes gh aw compile fail until every generated job selects a self-hosted runner, and runs-on-slim plus a detection runner move the rest; rootless installs, ARC with Docker-in-Docker, automatic Node setup and air-gapped mirrors are built in, while Linux hosts and their isolation stay the operator's.

#### Keywords

self-hosted runners, first-class support, runs-on, runs-on-slim, require_self_hosted_runners, --require-self-hosted-runners, enforcement, runner groups, framework jobs, threat detection, safe-outputs, aw.json, gh aw compile, Kubernetes, Actions Runner Controller, ARC, Docker-in-Docker, DinD, rootless, actions/setup-node, air-gapped, on-prem, action_pin_prefixes, container_pins, host isolation, show evidence

#### Captions

- So where do those jobs actually run? Point a workflow at your self-hosted runners with runs-on, and only the agent job moves: five generated jobs still run on GitHub-hosted runners.
- Turn on require self-hosted runners in aw dot json, and the compiler fails, naming every job that would leave your runners.
- Add runs-on-slim and a detection runner: all six jobs select your runners, and the compile passes.
- Self-hosted is first class: rootless installs, Actions Runner Controller with Docker-in-Docker, Node set up for you, and air-gapped mirrors. Host isolation stays yours.

#### Visualization

slide-type: diagram
narrative-pattern: transformation, contrast
techniques: custom:job-migration-board, code-listing, big-number
composition: juxtaposed
animation: staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 89.4
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 1, memorability 3
fingerprint: 80f1b8fba599
rubric: 1
ranked: 2026-12-15
why: Voice: captions still recite the printed config and compiler text; capture shows the final frame is far calmer than the 229-word count (empty GitHub-hosted column, six checked jobs, a big 0), so focus and encoding rise.
fix: Threshold story (data-stories.md §8) on the job-migration board: keep the empty-column + big 0 Peak, move the first-class feature list into the evidence drill and rewrite captions to say why enforcement matters rather than reading the config. Title: "The compiler refuses to build until all six jobs run on your runners"

### Every gate must agree before an agent's request becomes a write {#github-app-permissions}

#### Notes

illustrative

#### Summary

A GitHub App turns an agent's request into a write only when nested scopes all agree: the App must be installed on the repository, the per-job installation token must list it in repositories:, the token's permissions follow the job's permissions: so the agent job stays read-only, and the safe-outputs job writes only declared output types within their target and max count, with a short-lived token revoked at job end.

#### Keywords

GitHub App, installation, installation token, short-lived token, token revocation, repositories, permissions, permission-*, least privilege, read-only agent, write permissions rejected, safe-outputs, safe-outputs.github-app, tools.github.github-app, allowed-repos, target-repo, max, scope, personal access token, PAT, blast radius, show evidence

#### Captions

- Which identity touches your repositories? A GitHub App, and every request it carries must pass four rings before it becomes a write.
- Read the billing repository? Refused: the App isn't installed there.
- Read web? Refused: this run's token was minted for api only.
- Push a commit to api? Refused: the agent's token is read-only, and the compiler rejects write permissions on the agent job.
- Open an issue? Refused: the workflow never declared that safe output.
- A comment on api passes every ring, so the safe-outputs job writes it, and its token is revoked when the job ends. But what if one change has to land in many repositories at once?

#### Visualization

slide-type: diagram
narrative-pattern: anomaly, accumulation
techniques: custom:scope-rings, custom:request-console
composition: juxtaposed
animation: staged-transition
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 95.5
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: e26822d616cb
rubric: 1
ranked: 2026-12-15
fix: Keep the Scenario console with nested scope rings (slide-patterns.md); mute the console rows already refused so each step shows only the current ring and request, keeping about four new things per step. Title: "Four rings must all agree before an agent's request becomes a write"

### Multi-repo PRs {#multi-repo-prs}

#### Notes

illustrative

#### Summary

One run checks out several repositories with a read-only GitHub App, the agent edits them without any token, and the safe-outputs job uses a second, write-capable GitHub App to open one pull request in each allowlisted repository.

#### Keywords

multi-repo, cross-repo, pull requests, GitHub App, checkout, allowlist

#### Captions

- What if one change has to land in many repositories at once? One run handles them all.
- It checks out several repositories with a read-only GitHub App, and the agent edits them without any token.
- Then who actually opens the pull requests at the end?
- The safe-outputs job, using a second write-capable GitHub App, opens one per allowlisted repository.

#### Rank

total: 66.7
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: c37ed897d07f
rubric: 1
ranked: 2026-12-15
why: Thesis: "Multi-repo PRs" is a topic label; the capture shows a clean blue-read / orange-write boundary map whose finding (agent holds no token) sits only in the footer chips.
fix: Boundary map with travelling packets (slide-patterns.md): keep the two-hue key split, promote the footer to the heading and stage checkout → tokenless edit → 2× create_pull_request packet → two PRs; add an illustrative label. Title: "Two Apps split the keys: one run opens a PR in every repository while the agent holds none"

### OIDC token broker {#oidc-token-broker}

#### Notes

illustrative

#### Summary

Experimental: a deployment-owned broker verifies a job's OIDC identity and returns a short-lived credential, so no long-lived secret is stored in the repository.

#### Keywords

OIDC, credentials, broker, short-lived, secrets, identity, show evidence

#### Captions

- And what about credentials for services outside GitHub? There is an experimental way to keep long-lived secrets out of repositories.
- A deployment-owned broker verifies a job's OIDC identity before handing out anything.
- And what does the job get back once it checks out?
- A short-lived credential, so no long-lived secret has to be stored in the repository.

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: 2069a3a1e097
rubric: 1
ranked: 2026-12-15
why: Thesis and memorability: topic-label heading, and the job → OIDC → check → short-lived-credential flow repeats #azure-intelligence-connectors; the capture reads as one tidy left-to-right pipeline, so focus rises to 2.
fix: Merge with #azure-intelligence-connectors as a second exchange lane, or recast as a Swimlane hand-off loop (slide-patterns.md) whose Peak is the REFUSED lane, with the 'today: detection and evals only' chips as Release. Title: "No stored secret: the broker trades a verified job identity for a credential that expires in minutes"

### Connectors {#connectors}

#### Notes

illustrative

#### Summary

Experimental: a connector declares everything a third-party service offers; a workflow imports it and selects only the reads and writes it needs.

#### Keywords

third-party, integrations, Slack, Jira, connectors, services, show evidence

#### Captions

- So which outside services can a workflow reach? Any of them, through experimental connectors.
- A connector declares everything a third-party service offers, all in one place.
- Does every workflow get all of that access?
- No, a workflow imports the connector and selects only the reads and writes it needs.

#### Rank

total: 60.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: b7f6224ed1f2
rubric: 1
ranked: 2026-12-15
why: Thesis: "Connectors" is a topic label; the capture shows numbered Declare → Select → Expose columns with consistent blue-read / orange-write colour, which orders the reading better than the text implied (focus 2).
fix: Rescaled big number / One in N unit chart (data-stories.md §8): turn the contract column into ~40 capability cells and light only the 2 readers + 1 staged writer selected, keeping column 3's sandbox split; move the 14-service row into the evidence drill. Title: "Importing a connector grants nothing; a workflow lights only the 3 of 40 capabilities it selects"

### Entra trades OIDC for Azure tokens {#azure-intelligence-connectors}

#### Notes

illustrative

#### Summary

Where supported, Microsoft Entra workload identity federation trades a run's GitHub OIDC token for a short-lived Azure token on a trusted host outside the agent, after checking issuer, exact subject and audience, so no Azure secret is stored; Azure OpenAI, Azure AI Gateway models and MCP servers and the Azure Monitor federated reader federate, while experimental Web IQ, Foundry IQ and Azure DevOps and the Azure MCP server use a stored token by default, and a failed exchange fails closed.

#### Keywords

Azure, Microsoft Azure, Azure AI Gateway, Web IQ, Foundry IQ, Azure AI Search, knowledge base, Azure Monitor, Log Analytics, Azure DevOps, Azure OpenAI, BYOK, Codex, Azure MCP server, Microsoft Entra ID, workload identity federation, federated identity credential, token exchange, AzureADTokenExchange, OIDC, id-token write, azure-oidc, no stored secret, client secret, short-lived token, credential broker, connectors, grounding, inference, show evidence

#### Captions

- Calling Azure from a workflow used to mean storing a long-lived client secret and handing it to the run.
- Instead, the run asks GitHub for an OIDC token that says exactly which repository and branch it is.
- So who decides whether that is enough to reach Azure?
- Microsoft Entra checks the issuer, the exact subject and the audience on a trusted host, then hands back a short-lived token: there is no Azure secret left to steal.
- Most Azure routes federate today; a few connectors still use a stored token by default, and a failed exchange fails closed.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: contrast, transformation
techniques: flow-diagram, illustration
composition: superposed
animation: staged-transition
devices: highlight, annotation, direct-labels, evidence-drill

#### Rank

total: 77.3
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: cf52e54ef74c
rubric: 1
ranked: 2026-12-15
fix: Before / after slope (data-stories.md §8): keep the trusted-host exchange and the stamped-out stored-secret route as the Peak, then fold #oidc-token-broker in as a second exchange lane to remove the duplicate slide. Title: "Entra swaps a run's OIDC token for a minutes-long Azure token, so there is no Azure secret to steal"

### Outside events arrive verified, batched and untrusted {#webhook-gateway}

#### Notes

illustrative

#### Summary

Experimental: outside events reach an agent only through a hosted receiver, a gh cao research prototype you deploy, that verifies each delivery's signature, drops events no workflow subscribes to and batches one event family into a single repository dispatch; compiled jobs then check the sending App and an OIDC admission, and the agent reads the derived items as untrusted input.

#### Keywords

webhooks, webhook gateway, external events, Jira, receiver, HMAC, signature verification, subscription, gateway-dispatch, on.gateway-dispatch, repository_dispatch, batching, gateway_provenance, gateway_admission, OIDC admission, context.items, untrusted input, prompt injection, trust boundary, boundary map, integrations, CAO, gh cao, research prototype, show evidence

#### Captions

- How do those services' events reach a workflow? Through an experimental webhook gateway: a hosted receiver, a gh cao research prototype that you deploy.
- Five Jira deliveries arrive. One has a bad signature and bounces; one is an event no workflow subscribes to, so it is dropped.
- So does the agent get three separate events?
- No. They travel as one batch of one kind; compiled jobs check the sending App, and the agent reads the items as untrusted data. Once a workflow runs, though, can you see what it did?

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: journey, anomaly
techniques: flow-diagram, illustration
composition: single
animation: progressive-reveal
devices: annotation, direct-labels, highlight, evidence-drill
continuity: keeps the enterprise band's shared boundary-diagram vocabulary (lit steps, travelling packets) so trust lines read the same from slide to slide

#### Rank

total: 83.3
scores: thesis 3, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 4631c265be08
rubric: 1
ranked: 2026-12-15
fix: Boundary map with travelling packets (slide-patterns.md) split into presenter steps: five deliveries arrive → bad HMAC bounces and unsubscribed event drops as the Peak → three batch into one dispatch → agent reads them as untrusted items. Title: "Five outside events arrive; two are stopped and three reach the agent as one untrusted batch"

### Your traces go to your collector {#opentelemetry}

#### Notes

illustrative

#### Summary

Agentic workflows always record OpenTelemetry spans locally and can export them over OTLP to a collector you run, configured per workflow in frontmatter or once as an organization default; a collector outage never fails a run.

#### Keywords

OTel, OTLP, OpenTelemetry, traces, spans, telemetry, observability, collector, otel.jsonl, observability.otlp, frontmatter endpoint, GH_AW_DEFAULT_OTLP_ENDPOINT, GH_AW_DEFAULT_OTLP_HEADERS, organization default, opt out, masked headers, AI credits, alerts, boundary map, show evidence

#### Captions

- Once a workflow runs, can you see what it did? Every run already records OpenTelemetry spans to a local file. So where can those traces go?
- Add an endpoint in the workflow frontmatter, and its spans stream to the collector you run, with the auth headers masked.
- Do we have to edit every workflow to switch that on?
- No. One organization default covers every workflow without its own config. And if your collector goes down, the export fails quietly and the run still succeeds.

#### Visualization

slide-type: diagram
techniques: flow-diagram, bar-chart
composition: single
animation: staged-transition, ambient
devices: annotation, highlight, direct-labels, reference-line, evidence-drill
continuity: keeps the band's flow-diagram vocabulary but reverses direction: telemetry leaves for your collector where the webhook map showed events arriving

#### Rank

total: 80.3
scores: thesis 2, arc 3, focus 2, encoding 2, evidence 3, voice 3, memorability 2
fingerprint: 9352a8c61217
rubric: 1
ranked: 2026-12-15
fix: Boundary map with travelling packets (slide-patterns.md): drop or demote the AI-credit bar chart (it belongs to the next slide) so the collector outage, with every run still green, is the single Peak. Title: "Your traces go to your collector, and a collector outage never fails a run"

### One trace id follows a task across three repositories and a rerun {#distributed-tracing}

#### Notes

illustrative

#### Summary

One OpenTelemetry trace id follows a task across repositories: dispatch passes it with the parent span and episode id in aw_context, each child hop records its caller as parent, a rerun records a new hop in the same episode, and AI credits sum to one number per trace.

#### Keywords

traces, distributed tracing, spans, OpenTelemetry, OTel, OTLP, trace id, trace propagation, aw_context, otel_trace_id, otel_parent_span_id, dispatch_workflow, cross-repo, cross-repository dispatch, allowed-repos, episode, gh-aw.episode.id, hop, gh-aw.hop.id, gh-aw.hop.parent_id, run_attempt, rerun, timeout, gh-aw.aic, AI credits, cost rollup, swimlane, observability, show evidence

#### Captions

- Can you follow one task across repositories? Yes: a triage run in one repository starts a trace, and when it dispatches fixes to two others, the trace id travels with them.
- Each dispatched run joins that same trace and records its caller's hop as its parent, so the chain is never guessed.
- And when one of them times out and gets rerun?
- The rerun records attempt two as a new hop in the same episode, and the AI credits of all four hops add up to one number. You can count what it cost, but can you prove what actually ran?

#### Visualization

slide-type: diagram
techniques: swimlane, big-number
composition: single
animation: progressive-reveal
devices: annotation, direct-labels, highlight, evidence-drill
analytical-intent: flow
narrative-pattern: journey, anomaly
continuity: keeps the enterprise band's shared lit-step and travelling-packet vocabulary, but swaps the previous slide's boundary map for repository swimlanes so the journey, not the export path, carries the message

#### Rank

total: 86.4
scores: thesis 3, arc 2, focus 2, encoding 3, evidence 3, voice 3, memorability 2
fingerprint: 0119039101e0
rubric: 1
ranked: 2026-12-15
fix: Swimlane hand-off loop (slide-patterns.md) with explicit presenter steps: root hop → dispatch carries the trace id → two child hops → timeout and rerun as the Peak → 8.5 aic total as the Release. Title: "One trace id follows a task across three repositories and a rerun, and adds its cost to one number"

### SBOM and AgBOM {#agentic-sbom}

#### Notes

illustrative

#### Summary

An opt-in CycloneDX 1.7 workflow SBOM bound to each compiled lock lists what agents declare, and a full single-run audit exports a native ACS Inspect AgBOM of what one run used, linked to the SBOM of the historical lock that ran, never the current checkout. Read together they expose the gap between declared and used components as NIST SSDF evidence, with session checkpoints showing integrity rather than identity and no ACS or SSDF conformance claim.

#### Keywords

SBOM, OBOM, AgBOM, CycloneDX, ACS, Agent Control Standard, ACS Inspect, run.obom.agbom.json, lock.cdx.json, gh aw compile --sbom, gh aw audit, declared vs used, least privilege, unused MCP tools, historical lock, sbom_ref, BOM-Link, lock_sha256, x-gh-aw.usage, SSDF, NIST SP 800-218, provenance, supply chain, compliance, UAS checkpoint, integrity, software bill of materials, agent bill of materials, unit chart, show evidence

#### Captions

- Can you prove what actually ran? Compile with the SBOM flag and every lock gets a CycloneDX bill of materials: one cell per action, container, engine, MCP server, tool and skill it declares, bound to that lock's hash.
- Anything the compiler cannot resolve stays marked as unknown, never guessed.
- But which of those did the agent actually use, on the lock that really ran?
- A full audit of one run exports an ACS Inspect agent bill of materials, linked to that historical lock's SBOM when recoverable, and marks what the run used: here only 3 of 12 declared MCP tools. Its session checkpoint shows integrity, not identity, and none of it claims ACS or SSDF conformance.

#### Visualization

slide-type: data
analytical-intent: part-to-whole, comparison
narrative-pattern: contrast, reveal
techniques: unit-chart, timeline
composition: superposed
animation: staged-transition
devices: annotation, direct-labels, highlight, evidence-drill

#### Rank

total: 71.2
scores: thesis 1, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 2a5fde28d827
rubric: 1
ranked: 2026-12-15
why: Thesis: "SBOM and AgBOM" is a topic label; the capture shows the unit chart makes "3 of 12 used" the clear focal point (arrowed from the AgBOM, pinned to r2), so the gap is not buried and encoding/focus rise.
fix: Drillable unit chart by question (slide-patterns.md), One in N recipe: keep the 12 declared tool cells with 3 lit as the Peak and the r2 lock arc, and move the LIMITS bar and standards chips into the evidence drill. Title: "The agent declared 12 MCP tools and used 3, and the audit proves it on the lock that actually ran"

### Central Agentic Ops {#central-agentic-ops}

#### Summary

Band header (Central Agentic Ops): gh cao, a research prototype for operating agentic workflows across many repositories.

#### Keywords

CAO, gh cao, central, fleet, operations, research prototype

#### Captions

- Up next, the Central Agentic Ops section.
- It covers gh cao, a research prototype for operating agentic workflows across many repositories.
- Think fleet operations at a whole new level.

#### Rank

total: 49.1
scores: thesis 1, arc 1, focus 2, encoding 2, evidence -, voice 1, memorability 2
fingerprint: 307e382b6ca9
rubric: 1
ranked: 2026-12-15
why: Subtitle 'CAO · gh cao · research prototype' is a label with no claim or question about fleets; captions add only hype ('a whole new level').
fix: Dense canvas grid opener: hundreds of repository cells each running workflows, a control repository sweeps a campaign across them and one aggregate query lights the costliest cell, keeping the RESEARCH PROTOTYPE badge: "Run a fleet of agentic workflows from one control repository".

### At 128,701 repos you can't watch runs, only aggregates {#hyperscale-agentics}

#### Notes

illustrative

#### Summary

Research prototype, illustrative fleet: at 128,701 repositories (one square ≈ 87) nobody can watch runs. Every run reports into telemetry, an operations database and a session data lake, and the gh cao loop (monitoring, a fix campaign, cost control) manages the fleet from aggregates.

#### Keywords

scale, fleet, hyperscale, aggregates, unit chart, telemetry, OpenTelemetry, operations database, data lake, drift, fix campaign, cost control, budget, gh cao, research prototype, show evidence

#### Captions

- Picture an illustrative fleet: a hundred and twenty-eight thousand repositories running agents. Could anyone just watch the runs?
- You would see one square, about eighty-seven repos. So every run reports into telemetry, an operations database and a session data lake instead.
- Fine, but what does all that data actually buy you?
- One query outlines the drift. Then the control repo sends a fix campaign, and its ripple turns most amber squares healthy again.
- And who stops those campaigns from getting expensive?
- Each wave stays under budget and costs less per repo. That is the peak: ninety-nine percent healthy, all illustrative, managed from aggregates, never one run at a time.

#### Reading

[{"type":"table","caption":"Illustrative fleet managed from aggregates (research prototype; synthetic numbers; 1 square ≈ 87 of 128,701 repos)","columns":["Step","What appears","Illustrative value"],"rows":[["Fleet","Unit chart of 1,472 squares; one highlighted square is all a person can watch","128,701 repos"],["Stores","Runs report into OpenTelemetry, an ops database and a session data lake","—"],["Monitoring","One query over the stores outlines drifted squares","≈18,900 drifted"],["Evolution","A fix campaign ripples out from the control repo","≈17,600 fixed"],["Cost control","Four waves under budget, AI Credits per repo falling","0.92 → 0.62"],["Value","Healthy repositories, repositories fixed, cost per fix","99% · ≈17,600 · −33%"]]}]

#### Visualization

slide-type: data
analytical-intent: part-to-whole, flow
narrative-pattern: overview-to-detail, accumulation
techniques: unit-chart, big-number, flow-diagram, bar-chart
composition: sequential
animation: staged-transition
devices: highlight, direct-labels, annotation
continuity: opens the CAO band after #central-agentic-ops; ends on acting from aggregates, which centralized-campaigns answers by rolling one campaign out in stages

#### Rank

total: 48.5
scores: thesis 1, arc 1, focus 1, encoding 2, evidence 1, voice 2, memorability 3
fingerprint: 8f578a8d79b8
rubric: 1
ranked: 2026-12-15
why: Topic title; the capture is a striking 128,701-repo unit chart with packets streaming into three stores, but it shares the frame with three store KPIs and four loop cards (1.2M spans, 1,224 drifted, 99%, −20%) whose numbers carry only a RESEARCH PROTOTYPE badge, not an illustrative label, and there are no steps.
fix: Rescaled big number recipe, stepped: unit chart of repos (1 square ≈ 87 repos) → stores as one muted strip → the loop cards one at a time with Value as Peak, an ILLUSTRATIVE tag on every KPI; title "At 128,701 repos you can't watch runs, only aggregates".

### One control repo rolls each campaign out to every enrolled org {#centralized-campaigns}

#### Notes

illustrative

#### Summary

Research prototype, illustrative fleet: a control repository promotes a reviewed campaign version, here Repo Assist v2, from review (nothing runs) to limited live (dispatch capped to one pilot repo per enrolled org) to scheduled live (every enrolled repo), while an org that never enrolled is never touched.

#### Keywords

campaigns, rollout, staged rollout, control repo, campaign manifest, review, limited live, scheduled live, pilot, enrolled org, fleet, organization, hub and spoke, gh cao, research prototype

#### Captions

- Telemetry tells you where to act. But how does one change reach every organisation without hitting all of them at once?
- Through a control repo. It governs reviewed campaign manifests, like Repo Assist version two, and a new version starts in review, where nothing runs yet.
- So when does it actually touch a repository?
- In limited live. The campaign orchestrates, but dispatch is capped to one pilot repo per enrolled org, each worker bound to a single target.
- And once those pilots come back green?
- Promote it to scheduled live, the peak: every enrolled repo turns green, labs, never enrolled, is skipped, and results stay in each repo. An illustrative fleet, observed from one place.

#### Reading

[{"type":"table","caption":"Illustrative rollout of Repo Assist v2 from one control repo (research prototype; invented fleet of 6 orgs, 47 repos)","columns":["Stage","What runs","Enrolled repos reached","@labs (not enrolled)"],"rows":[["Review","Nothing; the reviewed manifest waits in the control repo","0 of 42","untouched"],["Limited live","One pilot repo per enrolled org (@web, @data, @mobile, @payments, @infra)","5 of 42","untouched"],["Scheduled live","Every enrolled repo, on the campaign's schedule","42 of 42","untouched"]]}]

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: journey, accumulation
techniques: network-graph, swimlane, big-number
composition: juxtaposed
animation: staged-transition
devices: highlight, direct-labels, annotation
continuity: answers hyperscale-agentics' question of how to act on a whole fleet; hands one campaign to dispatcher-and-worker, which opens it to show one target per worker

#### Rank

total: 47
scores: thesis 1, arc 1, focus 2, encoding 2, evidence 1, voice 1, memorability 2
fingerprint: 6646cb1a0ae3
rubric: 1
ranked: 2026-12-15
why: Topic title; the capture reveals a real hub-and-spoke diagram (control repo with versioned campaigns → org clusters turning green, @labs not enrolled, review → limited live → scheduled live) that the text hid, but it shares the frame with the static 01–05 list, the 63% success figure has no illustrative label, and the captions never name a stage or Peak.
fix: Hub-and-spoke swimlane hand-off (slide-patterns.md), stepped: control repo → campaigns dispatch → org clusters turn green → promotion pill advances to scheduled live as Peak; move the 01–05 list into captions and tag 63% ILLUSTRATIVE; title "One control repo rolls each campaign out to every enrolled org".

### One dispatcher, one repo per worker, one mission per prompt {#dispatcher-and-worker}

#### Notes

illustrative

#### Summary

Research prototype: a campaign dispatcher ranks repositories and hands each worker exactly one target repository, while a shared control component supplies admission, credentials, write caps and report format, so each worker prompt shrinks to its mission.

#### Keywords

dispatcher, orchestrator, worker, fan-out, target_repo, one repo per worker, mission prompt, shared control, control.md, imports, dispatch-workflow, admission, write caps, campaign anatomy, EU CRA, Cyber Resilience Act, show evidence

#### Captions

- Inside a campaign now: who decides which repository each agent works on?
- In this research prototype, the dispatcher ranks the org and sends every worker exactly one repository.
- And the plumbing, like tokens, write caps and report format?
- One shared control file handles those, so a worker prompt shrinks to two lines: audit this repo, file one issue.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: transformation
techniques: flow-diagram, code-listing
composition: nested
animation: progressive-reveal
devices: annotation, highlight, direct-labels, evidence-drill

#### Rank

total: 84.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: 047e27ed74ad
rubric: 1
ranked: 2026-12-15
fix: Keep the Side-by-side race / strike-out archetype but mute the dispatcher roster after its step so the struck-through prompt lines are the only accent at the Peak, and drop the +5 / max 48 detail to notes; title "Dispatcher and shared control take the plumbing, so a worker prompt is just its mission".

### AW maintenance {#aw-maintenance}

#### Notes

illustrative

#### Summary

Research prototype: four maintenance loops sweep a drifting fleet of agentic workflows back to healthy, one at a time: an atomic version bump and recompile, a lock file drift check, failure clustering into one issue per root cause, and token optimization.

#### Keywords

maintenance, fleet health, status grid, unit chart, upgrades, version bump, recompile, lock files, integrity drift, failures, root cause, token optimization, show evidence

#### Captions

- In this research prototype, twenty three of forty repositories have quietly drifted: old versions, stale lock files, failing runs, heavy token use.
- One version bump recompiles ten of them in a single revision, and a drift check resyncs four lock files.
- And the four repositories with failing runs, do they each get their own issue?
- No, the failures fold into one issue per root cause, a token audit trims the heaviest workflows, and all forty are healthy.

#### Visualization

slide-type: data
analytical-intent: part-to-whole, comparison
narrative-pattern: transformation
techniques: unit-chart
composition: single
animation: staged-transition
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 83.3
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 65740e2a7afb
rubric: 1
ranked: 2026-12-15
fix: One in N unit chart / lockstep dashboard: promote the visible accent subtitle to the heading and trim each loop card to name + delta so the 40/40 grid is the Peak; title "Four loops bring all 40 drifted repos back to healthy".

### Sessions land redacted and immutable, walled off from the dashboards {#session-data-lake}

#### Notes

illustrative

#### Summary

Research prototype: run sessions are collected only from repositories that opt in, pass a redaction gate, and land as a new immutable generation published by one pointer flip, with no automatic join to the separate dashboard store.

#### Keywords

data lake, sessions, aw_session.jsonl, opt-in, redaction, secrets, immutable, Parquet, generation pointer, privacy, boundary, dashboard store, no automatic join, research prototype, show evidence

#### Captions

- In this illustrative research prototype, twelve runs each write one session file. Does all of that get collected?
- No, capture is off by default. Repositories that never opted in are dropped at the gate, and secrets are redacted on the way through.
- So what happens to the nine sessions that pass?
- They land as a new immutable generation. One pointer flip publishes it, so readers never see half a write, and the old generation stays untouched.
- Can the dashboards just join against that detail?
- No, that's the wall. The dashboard store keeps only minimized run records, with no automatic join to the session lake.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: reveal
techniques: flow-diagram
composition: single
animation: progressive-reveal
devices: highlight, direct-labels, annotation, evidence-drill

#### Rank

total: 50
scores: thesis 1, arc 1, focus 2, encoding 2, evidence 1, voice 2, memorability 2
fingerprint: e75800bc587a
rubric: 1
ranked: 2026-12-15
why: Topic title over an unstepped five-stage pipeline; the counters (13 sessions, 763 events, generation 43) carry no illustrative label, though the orange ✕ no-automatic-join wall to the dashboard store is a clear, distinct Peak in the capture.
fix: Stepped boundary map with travelling packets (slide-patterns.md): runs → opt-in/redact gate drops packets → immutable Parquet generation → the ✕ wall to the dashboard store as Peak, with an ILLUSTRATIVE tag on the counters; title "Sessions land redacted and immutable, walled off from the dashboards".

### Agents find your costliest workflow in one read-only query {#ops-data-for-agents}

#### Notes

illustrative

#### Summary

Research prototype: one read-only query through the gh cao MCP server ranks a fleet's workflows by AI Credits, so an agent sees which single workflow dominates spend and fixes that one first.

#### Keywords

ops data, operations data, ranking, top 10, costliest workflow, AI Credits, AIC, spend, bar chart, dashboard language, query language, cao_query, MCP, read-only, loopback, gh cao, audit smell, model downgrade, token optimizer, research prototype, show evidence

#### Captions

- In this research prototype, an agent asks one question: which workflows cost the most this week?
- One read-only query, no SQL and no scripts, returns the ten costliest workflows, ranked.
- In this illustrative fleet, issue triage burns 4,820 AI Credits, nearly twice the next workflow.
- Its audit smell says a smaller model will do, so one optimizer pull request could cut it by almost half.

#### Visualization

slide-type: data
analytical-intent: ranking, comparison
narrative-pattern: reveal
techniques: bar-chart
composition: juxtaposed
animation: progressive-reveal
devices: highlight, annotation, direct-labels, perspective, evidence-drill

#### Rank

total: 81.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 1, memorability 2
fingerprint: 6f7a031fcc13
rubric: 1
ranked: 2026-12-15
why: Captions read the slide (68% overlap), reciting the query and the 4,820 figure instead of adding perspective.
fix: Keep the Threshold story / sorted bar chart but rewrite captions to add perspective (why one workflow dominating is typical, what the agent does next) and fold the query panel into a single muted line; title "One read-only query shows a single workflow eats a quarter of the spend".

### AW factory {#aw-factory}

#### Summary

Band header (AW factory): how gh-aw builds itself with agentic workflows, from its measured project history to the safe output that lands agent changes as pull requests.

#### Keywords

dogfooding, factory, history, how gh-aw is built

#### Captions

- Up next, the AW factory section.
- It shows how gh-aw builds itself with agentic workflows, from measured project history to agent changes landing as pull requests.
- A behind-the-scenes look at the factory floor.

#### Rank

total: 64.9
scores: thesis 2, arc 1, focus 3, encoding 2, evidence -, voice 2, memorability 2
fingerprint: d6cd332bdd29
rubric: 1
ranked: 2026-12-15
why: Static five-card agenda: the dogfooding hook is intriguing but states no finding about how gh-aw is built, and nothing builds toward the measured slides.
fix: Rescaled big number opener (data-stories §8): one measured headline (share of gh-aw PRs started by agents or workflows, with n, period and MEASURED label) lands before the cards light in order: "gh-aw is built by its own agentic workflows; here is the measured record".

### First commit to GA {#first-commit-to-ga}

#### Summary

Measured history of gh-aw from its first commit to general availability, showing how much of the work agents and workflows started.

#### Keywords

history, timeline, GA, general availability, commits, stats

#### Captions

- A look back now at gh-aw's journey from first commit to general availability.
- This is measured history, showing how much of the work agents and workflows started.
- So the project really was built with its own tools?
- That is the story the history tells, agentic workflows helping build agentic workflows.

#### Rank

total: 53
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 2, voice 1, memorability 2
fingerprint: 2cd19d890e99
rubric: 1
ranked: 2026-12-15
why: Thesis: the capture confirms a topic-label heading over a strong stacked monthly chart with milestone flags; focus: six big KPIs and two split bars compete with that chart, and the GA flag at Oct renders without its label.
fix: Milestone timeline recipe (data-stories §8): grey stacked monthly series → accent agent-started work → labelled GA flag → one perspective number; move the KPI wall to Show evidence; title "Agents authored 84% of the commits that took gh-aw to GA"

### Road to GA {#road-to-ga}

#### Summary

Measured milestones of gh-aw on a scrolling timeline, from the first commit through tagged releases and the technical and public previews to general availability, beside a contribution grid of commits on main per day that fills as the date moves.

#### Keywords

timeline, milestones, releases, tags, roadmap, technical preview, public preview, GA, general availability, history, contribution graph, insights, activity, commits per day

#### Captions

- Here is the road to general availability, one milestone at a time.
- From the first commit, tagged releases shipped more than once a day on average.
- Behind them, commits landed on main almost every day.
- When did people outside the team get to try it?
- First a technical preview, then a public preview, and finally general availability.

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: a4120555a0e9
rubric: 1
ranked: 2026-12-15
why: Memorability: the final frame repeats #first-commit-to-ga's milestones; the scrolled timeline clips the Technical preview card at the left edge and only two of 549 releases are visible, so the cadence claim is not encoded.
fix: Merge with #first-commit-to-ga, or rebuild as a Rescaled big number (data-stories §8): 549 tags against 442 days → contribution grid fills → GA flag, keeping the whole timeline in frame; title "549 tags in 442 days: gh-aw shipped more than once a day to reach GA"

### How PRs land {#how-prs-land}

#### Summary

Measured time to merge and size of gh-aw pull requests, compared by whether people, Copilot or workflows started them.

#### Keywords

pull requests, merge time, PR size, stats, Copilot, metrics

#### Captions

- How do pull requests actually land in gh-aw? The numbers are in.
- We measured time to merge and size of pull requests, split by who started them.
- So who are the contenders in this particular race?
- People, Copilot and workflows, compared side by side on speed and size.

#### Rank

total: 83.3
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: f91432a1ebee
rubric: 1
ranked: 2026-12-15
fix: Distribution + median recipe (data-stories §8): keep the bins and median ticks, then accent only the workflow-PR origin and land the takeaway annotation; title "Workflow PRs merge in 55 minutes with a median of 34 lines"

### How workflows evolve {#how-workflows-evolve}

#### Summary

Measured history of how gh-aw's own workflow Markdown changed and grew over time.

#### Keywords

history, markdown growth, evolution, stats, workflows

#### Captions

- Workflows change over time too, and gh-aw kept the receipts.
- This is measured history of how gh-aw's own workflow Markdown changed and grew.
- So the workflows evolve like any other code?
- Exactly, they are edited, extended and improved, and the history shows that growth.

#### Rank

total: 62.1
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 3, voice 1, memorability 2
fingerprint: e3a10b037678
rubric: 1
ranked: 2026-12-15
why: Thesis: topic-label heading; voice: captions only say the workflows grew. The capture is tidier than the text implied: muted grey histogram, one accented stat (4.5 → 0.75), so focus rises to 2, but the churn decline is a number, not a plotted series.
fix: Distribution + median recipe (data-stories §8): plot commits per live workflow per month as the accent series beside the log-bin histogram; demote ρ, p and Gini to Show evidence; title "Workflows settle: edits stay at 18 lines while churn falls from 4.5 to 0.75 commits a month"

### Patch to PR {#patch-to-pr}

#### Notes

illustrative

#### Summary

The create-pull-request safe output turns an agent's local commits into a pull request through scanning, file policy checks and signed pushes, falling back to issues.

#### Keywords

create-pull-request, patch, signed commits, git push, safe output, show evidence, excluded-files, protected-files, fallback-to-issue, draft

#### Captions

- Back to security, and how an agent's commits safely become a pull request.
- The create-pull-request safe output turns local commits into a pull request through scanning and file policy checks.
- And can reviewers trust the pushes that come out of it?
- They are signed, and if a pull request cannot be created, it falls back to opening issues.

#### Rank

total: 56.1
scores: thesis 1, arc 2, focus 2, encoding 2, evidence -, voice 1, memorability 2
fingerprint: ea9043c92aef
rubric: 1
ranked: 2026-12-15
why: Thesis: topic-label heading; voice: "Back to security" in the data band and captions recite the summary. The capture already accents only the active run path and mutes the other gates (focus 1 → 2), though a stray Show evidence button sits mid-diagram.
fix: Scenario console archetype (slide-patterns.md): keep one accented run per step, end on the fallback-to-issue run, move the evidence button off the diagram; title "Every agent patch clears scan, file policy and signing gates or becomes an issue"

### Chaos PR Bundle Fuzzer {#chaos-pr-bundle-fuzzer}

#### Notes

illustrative

#### Summary

A scheduled chaos agent stress-tests the create-pull-request safe output: it picks a persona and the least-tested git strategy from cache memory, builds a tiny branch shaped by amends, staged edits, renames, line endings or merges, and opens a short-lived draft pull request through the same patch and bundle checks.

#### Keywords

chaos testing, fuzzing, fuzzer, create-pull-request, git bundle, patch, safe output, cache-memory, persona, octopus merge, amend, line endings, CRLF, diverged history, draft pull request, expires, close-older-pull-requests, stress test, show evidence

#### Captions

- How do you know create-pull-request survives strange git histories?
- A chaos agent runs every week, picks a persona and the least-tested strategy, and shapes a tiny branch: an amend, a rename, an octopus merge.
- And those branches go through the real safe output?
- Yes, the same patch and bundle checks, ending in a draft pull request that expires and is closed by the next run.

#### Rank

total: 66.7
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 3, voice 1, memorability 3
fingerprint: d3622319c24a
rubric: 1
ranked: 2026-12-15
why: Focus: the capture confirms seven panels plus a prompt line over the kicker and about a dozen Show evidence icons; the octopus-merge git graph is the memorable peak, but captions repeat 65% of the slide.
fix: Swimlane hand-off loop archetype (slide-patterns.md): pick → shape → check → draft PR across steps, with the strategy bars, prompt and per-panel evidence icons moved to one Show evidence; title "507 chaos PRs in 200 days push odd git shapes through create-pull-request"

### 13 lines you write. 2,428 you don't. {#workflow-editor}

#### Notes

illustrative

#### Summary

A live editor holds a synthetic 13-line triage workflow. Captured from gh aw compile at 0164652, it becomes a 2,428-line, 170.6 KB lock file with six jobs, drawn to scale against the source; changing copilot to copliot fails with a located did-you-mean. Compile runs the same compiler, built to WebAssembly, and downloads only when you edit or press Compile.

#### Keywords

workflow editor, live editor, try it, playground, WebAssembly, WASM, gh aw compile, browser, lock file, did you mean, compiler errors, predict, lazy loading, hands-on, AW factory

#### Captions

- So the factory even fuzzes its own safe outputs. What builds each of those workflows? Here are thirteen lines of Markdown. Guess how much YAML they become.
- About twenty four hundred lines and six jobs, captured from gh aw compile. All that hardening is generated, so nobody writes it by hand.
- And if I change one letter, copilot to copliot?
- It points at line two and asks, did you mean copilot? Fix it right here; the compiler loads once you start typing. Ready to write your own?

#### Visualization

slide-type: code
techniques: code-listing, bar-chart, big-number
composition: juxtaposed
animation: staged-transition
devices: predict-reveal, highlight, direct-labels, annotation

### Choose your own workflow {#choose-your-own-workflow}

#### Summary

Choose your own workflow: a gamebook wizard walks through a goal, a pattern, a trigger, safe outputs, extras and an engine, and ends with a prompt that asks your agent to build the workflow.

#### Keywords

wizard, workflow wizard, gamebook, choose your own adventure, workflow generator, getting started, prompt, W key, quest, pattern, trigger, schedule, safe outputs, engine, agentic-workflows

#### Captions

- Where do you start with your first workflow?
- Open the book. Pick a quest, the hour it wakes and what it may write.
- Then choose the agent at your side.
- The last page is a prompt. Paste it into your agent and it builds the workflow.

#### Rank

total: 59.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence -, voice 1, memorability 3
fingerprint: 58cbc5e30f20
rubric: 1
ranked: 2026-12-15
why: Thesis: capture confirms a topic title ('Choose your own workflow'); voice: captions recite the printed subtitle. Final frame is the cover with the six-chapter path, consistent with the text-only score.
fix: slide-patterns 'Clickable explorer' with a pre-played path: walk one concrete quest (daily CI doctor) from QUEST to COMPANION along the drawn path, then land on the generated prompt; drop the empty corner frames; title "Six choices turn into one prompt that builds your workflow"

### GıtHub Agentic Workflows {#finale}

#### Notes

illustrative

#### Summary

Finale: a control repository coordinates small, guarded agentic processes across many repositories; processes, not prompts.

#### Keywords

finale, ending, closing, processes not prompts, control repo, thanks

#### Captions

- And that brings us to the wrap-up: GitHub Agentic Workflows.
- A control repository coordinates small, guarded agentic processes across many repositories.
- If folks remember one thing, what should it be?
- Processes, not prompts. Thanks for joining us, and happy building!

#### Rank

total: 63.6
scores: thesis 1, arc 1, focus 2, encoding 3, evidence 2, voice 2, memorability 3
fingerprint: bf5809f2bfb5
rubric: 1
ranked: 2026-12-15
why: Thesis: heading is the product name and 'processes, not prompts' lives only in captions; arc: no steps, final frame shows no layered build. Capture resolves the '0 RUNS' concern (counter lands at 73) and shows a truthful hub fan-out from one control repo to an ILLUSTRATIVE repo constellation, a distinct closing image.
fix: slide-patterns 'Router / hub fan-out' (already rendered): add a step that dims the constellation and lands "Processes, not prompts" as the accented action title over the settled counter; title "Processes, not prompts: one control repo runs the factory"
