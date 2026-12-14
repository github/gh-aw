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

### Agentic Workflows {#agentic-workflows}

#### Summary

Band header (Agentic Workflows): what agentic workflows are, how they are written and why they pay off.

#### Keywords

platform, basics, what is gh-aw, introduction, why

#### Captions

- Up next, the Agentic Workflows section, starting with the basics.
- We will cover what agentic workflows are, how teams write them, and why they pay off.
- If you're new here, the newcomers' guide starts right after this.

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

### Reuse your CI {#reuse-your-ci}

#### Notes

illustrative

#### Summary

Agentic workflows compile to plain GitHub Actions, so teams keep their environments, runners, Entra ID and Vault OIDC, GitHub Apps, marketplace actions, custom jobs and reusable workflow calls: all Actions infrastructure is reused.

#### Keywords

runners, OIDC, Entra ID, Vault, GitHub Apps, marketplace, reusable workflows, custom jobs, show evidence

#### Captions

- Good news for platform teams: your existing CI investment is not going anywhere.
- Agentic workflows compile to plain GitHub Actions, so environments, runners, GitHub Apps and marketplace actions all carry over.
- What about the identity plumbing, things like Entra ID and Vault OIDC, or custom jobs?
- All reused, along with reusable workflow calls. Every piece of your Actions infrastructure keeps doing its job.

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

### Build The Factory That Works For You {#workflows-process-factory}

#### Notes

illustrative

#### Summary

A factory is a process, not a pile of agents: start from the simplest factory, one person writing and another reviewing, then add one role per step (a review agent, agentic reviewers with the PR Sous Chef, Copilot turning intent into code, daily improvers on runners) until one repository is right, and then it buds copies that stay joined in one graph, one repository at a time and faster and faster, to 128 repositories, each a nested subgraph; each copy mutates a little (agent roles cloned or lost, engines swapped, the daily improver fan and the feedback loop remixed) so no two factories are alike, yet every merge is still made by a person.

#### Keywords

A Factory of Factories, Turn Workflows into Factories, processes create factories, Repo Factory, recipe, bootstrap, simplest factory, human review, pull request review, review agent, agentic reviewers, PR Sous Chef, nudge, Copilot, intent to code, coding agent, daily improvers, schedule, runners, budding, nested subgraphs, clusters, edge bundling, lineage graph, mutation, evolution, genome, remix, feedback loop, scale, 128 repositories, copy the process, human in the loop, maintainer gate, layered graph, Sugiyama layout, MSAGL, graph layout, full screen, WebGL, Issue Monster, show evidence

#### Captions

- What is the simplest factory you can build?
- One person writes a pull request and another reviews and merges it. That is already a process.
- So where does the first agent go?
- In front of the reviewer. It reads the pull request first. Then agentic reviewers join, and the PR Sous Chef nudges the author to fix what they found.
- And when does an agent write the code?
- When Copilot joins, a person states intent as an issue and Copilot turns it into the pull request. Daily improvers add their own issues on a schedule, and every agent run takes a runner.
- That is one repository. What happens when you have more?
- It buds: each repository copies itself and the copy stays joined in the same graph, two, then four, all the way to sixty-four. Each copy mutates a little. An agent is cloned or dropped, an engine swapped, the daily improvers restacked, the feedback loop rerouted.
- And who merges all of that?
- Still a person, ringed in amber in every copy. At a hundred and twenty-eight repositories no two factories are alike, a thousand agents do the work, and a person still makes each merge. The numbers here are illustrative.

#### Steps

- The simplest factory: an author opens a pull request, a reviewer reviews and merges it.
- One review agent joins and reads the pull request before the person does.
- Agentic reviewers join, and the PR Sous Chef nudges the author to fix their findings.
- Copilot joins: a person states intent as an issue and Copilot codes the pull request.
- Daily improvers file their own issues on a schedule, and agent runs light up a strip of runners.
- The factory buds: a copy joins the graph as its own nested subgraph and mutates a little; mutated roles pulse green.
- 4 repositories: copy the process, let the agents evolve: roles cloned or lost, engines swapped, improver fans and feedback loops remixed.
- 8 repositories: every merge still made by a person.
- 16 repositories: agents multiply, the gate stays; the drawing fills the screen.
- 32 repositories: agents work in parallel, people only decide; agents fade, the people who merge stay bright.
- 64 repositories: hundreds of agents, a person at every merge.
- 128 repositories, no two alike; a person still merges each. WebGL draws every step from the first bud.

#### Visualization

slide-type: diagram
analytical-intent: flow, temporal
narrative-pattern: accumulation, transformation, overview-to-detail
techniques: network-graph, custom:nested-subgraphs, custom:layered-graph-layout, custom:force-directed-growth, custom:edge-bundling, custom:evolutionary-mutation
composition: sequential, custom:lineage-graph
animation: progressive-reveal, morph, custom:budding, custom:work-item-flow
devices: highlight, direct-labels, annotation

#### Rank

total: 89.4
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: 357b15b06646
rubric: 1
ranked: 2026-12-10
why: One graph now grows by budding: each repository is a framed nested subgraph with its own layered layout, and bundled lineage trunks show the process being copied, so growth reads as one factory rather than separate cells; the heading is still an imperative topic, and at 128 the eye must find the conserved amber merge rings among many varying agents.
fix: At 128 mute the varying agents further so only the amber merge rings, lineage trunks and green mutation pulses read, and split step 4 so daily improvers and runners arrive in separate beats.

### Security {#security}

#### Summary

Band header (Security): design every workflow as if the agent is already compromised.

#### Keywords

guardrails, threat model, compromised agent, defense in depth

#### Captions

- Up next, the Security section, and it starts with a sobering rule.
- The guiding rule here is simple: design every workflow as if the agent is already compromised.
- Assume the worst, build defenses in layers, then keep testing that they hold.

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

### Human agent processes {#human-agent-processes}

#### Summary

Band header (Human agent processes): engineer processes, not code, with patterns that pair people and agents, some with a column of worked examples below.

#### Keywords

patterns, ops, human in the loop, collaboration, processes

#### Captions

- Up next, the Human agent processes section.
- The theme is engineering processes, not code, using patterns that pair people with agents.
- We will walk through those patterns, with worked examples along the way.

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

### Work queue, modeled {#work-queue-modeled}

#### Notes

illustrative

#### Summary

The work queue is specified as TLA+ modules covering lifecycle, compare-and-swap publication on a git log, DAG and external gates; mutants must fail and witnesses must be reached.

#### Keywords

TLA+, compare-and-swap, git log, DAG, mutants, witnesses, formal, show evidence

#### Captions

- More formal methods now, with a work queue, fully modeled.
- The queue is specified as TLA+ modules covering lifecycle, compare-and-swap publication on a git log, DAG and external gates.
- How do they know the model is actually catching problems?
- Deliberate mutants must fail, and expected witnesses must be reached. The model has to prove it has teeth.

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

### FinOps {#cost-optimization}

#### Summary

Band header (FinOps): more value, less tokens.

#### Keywords

FinOps, cost optimization, cost, spend, tokens, budget, savings

#### Captions

- Up next, the FinOps section.
- We will look at how to get more value from agents while spending fewer tokens.
- Keep your wallets handy, folks.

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

### DeterministicOps {#deterministic-ops}

#### Notes

illustrative

#### Summary

A dial runs from 100% agentic to fully deterministic: run history shows the same prompt lines becoming the same data-gathering calls every run, audit flags them, and translating them into steps: commands that write a file the agent reads turns the dial toward deterministic and cuts token use.

#### Keywords

deterministic, steps, tokens, data gathering, scripts, pre-fetch, show evidence

#### Captions

- Picture a dial, folks. One end fully agentic, the other fully deterministic.
- Run history shows the same prompt lines turning into the same data-gathering calls every single run, and audit flags them.
- So what do you do with those repeats?
- Translate them into steps that write a file the agent reads. The dial turns deterministic, and token use drops.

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

### Agentic Engineering {#agentic-engineering}

#### Summary

Band header (Agentic Engineering): an agent is a loop around a model; engineer what surrounds it: the providers, tools and code it reaches, when it runs or skips, what it remembers and hands off, and how its session is measured.

#### Keywords

engineering, agentic engineering, agent loop, providers, tools, context, scheduling, memory, handoffs, search, measurement

#### Captions

- Up next, the Agentic Engineering section.
- At its core an agent is a loop. Everything else is engineering around that loop.
- What it can reach, when it runs, what it remembers, and how you measure it: the nuts and bolts of agents that work well.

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
ranked: 2026-12-06
why: Focus: ~265 words with loop code, transcript, ledger and toggles all competing at the last step; strong simulated run otherwise.
fix: Code ↔ consequence split with progressive-reveal: reveal the cost ledger only at the Peak and mute the code; title 'Every turn resends the whole conversation, so verbose tool output is paid again'.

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

total: 68.2
scores: thesis 2, arc 2, focus 3, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: cb23e0c76708
rubric: 1
ranked: 2026-12-06
why: Memorability: repeats BYOK's engine/provider-swap message right next to it; slogan title rather than a finding.
fix: Side-by-side race / strike-out in a Code ↔ consequence split: diff the two front-matter lines while the guardrail layers stay lit; title 'Two lines swap the agent; the guardrails don't move'.

### Your key reaches the proxy, never the agent {#bring-your-own-key}

#### Notes

illustrative

#### Summary

With bring your own key, the credential travels from a repository secret or keyless OIDC token through the Actions job to the AWF API proxy and stops there: the agent container gets only a dummy key, the proxy adds the real one to each model call, and the provider account behind the key pays for inference.

#### Keywords

BYOK, bring your own key, COPILOT_PROVIDER_BASE_URL, COPILOT_PROVIDER_API_KEY, engine.env, engine.auth, OpenAI-compatible, router, gateway, vendor-neutral, myrouter, endpoint, OIDC, keyless, id-token, API proxy, AWF, sidecar, dummy key, agent container, sandbox, credentials, secrets, billing, who pays, inference, Actions minutes, show evidence

#### Captions

- Bring your own key raises one question: where does the key go?
- It starts as a repository secret, or a keyless OIDC token minted for the run.
- The Actions job hands it to the AWF API proxy, a sidecar outside the sandbox.
- The agent never gets it. Its container holds only a dummy key, and the proxy adds the real one to each model call.
- The provider account behind the key pays for inference, while Actions minutes stay with the repository owner.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: journey, reveal
techniques: flow-diagram, custom:key-token-path
composition: single
animation: staged-transition
devices: annotation, highlight, evidence-drill
continuity: one key token travels the same five-node path each step; the sandbox wall stays put so the stop reads as the Peak

#### Rank

total: 62.1
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 2cce784c3c28
rubric: 1
ranked: 2026-12-06
why: Focus: ~210 words across a six-layer stack, a credential flow and a code panel per scenario; four scenarios cycle without a Peak.
fix: Boundary map with travelling packets: the key token travels secret→AWF proxy→provider and is stopped at the agent container; title 'Your key reaches the proxy, never the agent'.

### Every MCP call stops at the gateway first {#mcp-through-the-gateway}

#### Notes

illustrative

#### Summary

The sandboxed agent's only MCP endpoint is the MCP gateway on the host, so every call stops there first and gets a verdict: an allowed tool passes with its server key added on the host, items below min-integrity are dropped before the agent sees them, and a write becomes a proposal that the safe-outputs job applies later; the gateway logs every call for gh aw audit.

#### Keywords

Model Context Protocol, MCP gateway, MCP servers, mcp-servers, tools, allowed, tool allowlist, min-integrity, integrity filtering, safeoutputs, safe outputs, proposal, GitHub MCP server, secrets, gh aw mcp inspect, gh aw audit, gateway log, sorting gate, show evidence

#### Captions

- The agent wants three tools. Who decides what happens to each call?
- The MCP gateway on the host. The agent has no other endpoint, and holds no server keys.
- So the allowed search goes through, and the gateway adds the key on the way out.
- The issue list comes back with 12 items. The gateway drops the 2 below approved, so the agent sees 10.
- And the write? It doesn't happen. It becomes a proposal, and the safe-outputs job applies it later.
- Every one of those calls lands in the gateway log that gh aw audit reads.

#### Visualization

slide-type: diagram
analytical-intent: flow
narrative-pattern: journey, contrast
techniques: flow-diagram, custom:sorting-gate
composition: single
animation: staged-transition
devices: annotation, highlight, direct-labels, evidence-drill
continuity: one gateway bar, three verdict lanes; each step adds one verdict chip that stays, the write lane is the Peak, the log strip releases

#### Rank

total: 63.6
scores: thesis 1, arc 2, focus 2, encoding 2, evidence 2, voice 3, memorability 2
fingerprint: 26f5f0849593
rubric: 1
ranked: 2026-12-06
why: Thesis: topic label; the finding ('every call stops here') is only a small kicker.
fix: Boundary map with travelling packets: one allowed call, one dropped low-integrity item, one write turned into a proposal; title 'Every MCP call stops at the gateway first'.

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
fingerprint: 123a344f33b5
rubric: 1
ranked: 2026-12-07
why: Evidence is the softest point: the synthetic ≈20× is labelled, but 'same answer' is asserted with no stated limit (index staleness, missed hits), and the qmd star badge and imports footer add noise around the peak.
fix: Apply the data-stories §8 before/after recipe: add a muted 'assumes the index is current; a miss falls back to get' limit line beside ≈20×, and drop the star badge so the bar pair and big number carry the slide.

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

total: 69.7
scores: thesis 1, arc 3, focus 2, encoding 2, evidence 2, voice 3, memorability 2
fingerprint: 0ef10f432f1d
rubric: 1
ranked: 2026-12-06
why: Thesis: topic label; the counter-intuitive point (sparse trims the tree, not the download) is only in captions.
fix: Code ↔ consequence split with the meters as zero-based bars vs full clone and the caveat step as Peak; title 'Sparse checkout trims the tree, not the download'.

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
fingerprint: eb68e1b10f7b
rubric: 1
ranked: 2026-12-07
why: Focus is the weakest point: the footer row of seven merge-rule chips (deep merge, union, once each, first wins, typed inputs, pinned, hash covers imports) plus six identical STALE · recompile badges compete with the Peak line '1 reviewed edit reaches 6 workflows', so the eye has ~25 small labels at the last step.
fix: Apply the slide-patterns 'one accent, context muted' rule: move the merge-rule chips into Show evidence/notes, collapse the six STALE badges into one orange bracket on the workflow column, and retitle 'Review a part once; one edit reaches every workflow that imports it'.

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

total: 77.3
scores: thesis 3, arc 3, focus 1, encoding 2, evidence 2, voice 3, memorability 2
fingerprint: 4094c658fef0
rubric: 1
ranked: 2026-12-06
why: Focus: ~230 words over stage cards, an org grid and a PR card at once.
fix: Dense canvas grid for the --org fan-out with terse stage cards and the safe-update check as Peak; title 'One command upgrades every repository with one reviewable pull request'.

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

total: 63.6
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: e07f559f278a
rubric: 1
ranked: 2026-12-07
why: Memorability: two dense text panels (PR timeline and session trace) read like the band's other trace slides, and the only peak, a thin wire from [/tdd] to skill.invoked, is easy to miss, so nothing surprises.
fix: Use the visual-language highlight and staged-transition technique: dim the four unused skills to ghosts and make the wire from the review comment to the one invoked skill the single accented peak, retitled 'Five skills installed, one did the review'.

### 46% of skill-tagged comments saw a reply, a code change or a resolve {#skills-in-review}

#### Summary

When every inline comment starts with the skill it applied, a skills reviewer can be measured where work is judged: of 7,696 tagged comments on gh-aw's own pull requests, 46% saw a reply, a code change or a resolve, and the tag, not session telemetry, is the reliable signal.

#### Keywords

skills reviewer, skill tag, review comments, outcomes, reply, code changed, resolved, Copilot, 46%, measured, OpenTelemetry, show evidence

#### Captions

- In six months that reviewer left 7,696 tagged comments on our own pull requests. Did anyone act on them?
- About a third got a reply, mostly from Copilot; every comment asks it to. About a quarter saw the code change underneath.
- So how many saw at least one of those?
- 46 percent. The rest show nothing on the thread, which is not the same as ignored.
- Why count the tag and not the session telemetry?
- The agent reads skills with bash, so skill invoked fired once in 419 sessions. Which means the files it reads had better stay readable.

#### Visualization

slide-type: data
analytical-intent: part-to-whole, comparison
narrative-pattern: reveal, accumulation
techniques: bar-chart, big-number
composition: single
animation: progressive-reveal
devices: highlight, annotation, direct-labels, reference-line, evidence-drill
continuity: picks up the skill-tagged comment from #skills; every bar shares one 7,696-comment scale, the purple union is the Peak

#### Rank

total: 57.6
scores: thesis 1, arc 2, focus 1, encoding 2, evidence 3, voice 1, memorability 2
fingerprint: 6db021f80a4e
rubric: 1
ranked: 2026-12-06
why: Topic label; five dense panels (~211 words) compete; captions name no number although the 46% outcome is the Peak.
fix: Funnel with evidence strip: comments → replied → code changed → resolved, accent 'any of these 46%'; title '46% of skill-cited review comments led to a reply, a change or a resolve'.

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

total: 66.7
scores: thesis 1, arc 2, focus 1, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: 961efb0f39dd
rubric: 1
ranked: 2026-12-06
why: Topic label; threshold chart, daily loop, monthly PR chart, totals and a prompt crowd one frame (~221 words).
fix: Threshold story recipe alone: before bars past the 8,000-byte line tween under it, totals as an evidence strip; title 'A daily janitor pulls every contract under the 8,000-byte line'.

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

total: 86.4
scores: thesis 2, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 3
fingerprint: 9555d302d204
rubric: 1
ranked: 2026-12-06
why: Anchor: hypothetical→measured morph with clear labels; title is a label and ~300 words crowd the All You Can Eat panel.
fix: Hypothetical → measured morph recipe: split All You Can Eat to its own step and lead with the finding; title 'Daily schedules hash to their own off-peak minute, so runs never spike'.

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

total: 90.9
scores: thesis 3, arc 2, focus 3, encoding 3, evidence 3, voice 3, memorability 2
fingerprint: 657574cb487c
rubric: 1
ranked: 2026-12-09
fix: Predict-and-reveal variant: prompt a three-slot prediction before the viewer changes capacity; title: At four slots, staggered jobs start right away.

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

total: 86.4
scores: thesis 2, arc 3, focus 3, encoding 3, evidence 2, voice 2, memorability 3
fingerprint: 259c0103d9e1
rubric: 1
ranked: 2026-12-06
why: Anchor: heat map with playhead, finding annotated on slide; measured label lacks the week's dates and source.
fix: Heat map with playhead recipe: add period and source to the measured strip and say '17 per hour at most' in captions; title 'No midnight, no stampede: at most 17 of 144 daily runs in any hour'.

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

total: 72.7
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 2
fingerprint: 0c3f5de213e3
rubric: 1
ranked: 2026-12-06
why: Point-of-view title; seven gate cards read as an ordered list without volume, and 'illustrative' is not visible.
fix: Funnel with evidence strip (labelled illustrative): events thinned at each gate so few reach the model; title 'Seven cheap gates run before any model is called'.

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

total: 71.2
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 18a4873bfa02
rubric: 1
ranked: 2026-12-06
why: Honest-vs-hallucinated contrast plus measured counts (n=712, period) is solid, but the surprise that report_incomplete (266) outnumbers noop (168) is never the peak and captions skip the numbers.
fix: Side-by-side race / strike-out then Rescaled big number: strike the invented issue, then reveal the counts as a unit chart; retitle 'Two runs in three end honestly: noop or a reported gap'.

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

total: 84.8
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 2, voice 2, memorability 2
fingerprint: 143473bb6bc0
rubric: 1
ranked: 2026-12-06
why: Action title true at the end and lifetime bars encode the choice well; three text cards plus lifecycle strip crowd the last step and captions recite the cards.
fix: Stepped timeline and crew clusters: keep the lifetime axis as the hero, fold card details into drill-ins; title 'Pick memory by how long state must live'.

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

total: 87.7
scores: thesis 3, arc 3, focus 2, encoding 3, evidence -, voice 2, memorability 2
fingerprint: 0a32aaaa5a9e
rubric: 1
ranked: 2026-12-06
why: Swimlane hand-off between run 41 and 42 makes the append-only rule visible; duplicated JSONL tables and captions reading the slide dilute it, and it shares the memory topic with its neighbour.
fix: Swimlane hand-off loop: dim run 41 once run 42 replays, accent only record 4; retitle 'The agent asks, a trusted job writes, history never changes'.

### Resume the session, not the side effects {#durable-execution}

#### Notes

illustrative

#### Summary

Experimental `engine.durable` checkpoints each run's native session files, redacted and validated, for 7 days by default; the next run or a re-run restores and resumes that session with its own current prompt, credentials, model and tools, but workspace edits are not restored and tool calls are not replayed, so writes must be retry-safe.

#### Keywords

engine.durable, durable, retention-days, checkpoint, resume, session, re-run, artifact, workspace edits, exactly-once, retry-safe, idempotent, experimental, show evidence

#### Captions

- This one is experimental: a durable engine lets a long task pick up its own conversation in the next run.
- In this illustrative case, run 57 stops at turn 14 of 24, and only its session files are checkpointed.
- So run 58 gets everything back?
- Just the conversation. It resumes at turn 15, but the workspace edits are gone and the tool calls are not replayed.
- Then anything that wrote something might write it twice?
- Exactly, so keep every write retry-safe. Prompt, credentials and tools come fresh from the new run.

#### Visualization

slide-type: diagram
analytical-intent: flow, comparison
narrative-pattern: contrast
techniques: custom:restart-sieve, flow-diagram
composition: juxtaposed
animation: progressive-reveal, staged-transition
devices: highlight, direct-labels, annotation, evidence-drill
continuity: follows the memory swimlane with a kept-versus-dropped crossing; the next slide's run chain is about a different agent, not the same session

#### Rank

total: 61.4
scores: thesis 2, arc 2, focus 1, encoding 2, evidence -, voice 2, memorability 2
fingerprint: 3e7c5cad9a3b
rubric: 1
ranked: 2026-12-06
why: Topic heading; run lanes, checkpoint, frontmatter, what-comes-back and audit panels all at full weight at once.
fix: Trace across panels: step run 57 → checkpoint → run 58, demote frontmatter/audit to drill-ins; retitle 'Resume the session, not the side effects'.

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

total: 63.2
scores: thesis 2, arc 2, focus 2, encoding 2, evidence -, voice 2, memorability 1
fingerprint: 039d4af7b6d4
rubric: 1
ranked: 2026-12-06
why: Three run boxes chained left-to-right mirror durable-execution's run 57→58 chain next door; no unexpected moment.
fix: Boundary map with travelling packets: send typed inputs as packets crossing each run's token/firewall boundary; retitle 'Each hand-off crosses a boundary as data, never as instructions'.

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

total: 89.4
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: d9aacaa4ca53
rubric: 1
ranked: 2026-12-07
why: Focus and voice: six swimlanes, each with its own config key, plus a chart and a marker footer compete at the last step, and one caption recites the five swimlane options instead of adding perspective.
fix: Keep the slope-contrast recipe but stage the swimlanes so each lights in turn while the blue line flattens, and replace the reciting caption with why each mechanism exists (replace, drop, expire, hide, stop).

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

total: 69.7
scores: thesis 3, arc 2, focus 2, encoding 2, evidence 2, voice 2, memorability 1
fingerprint: 5ce336055ccf
rubric: 1
ranked: 2026-12-07
why: The Peak 'Copilot, Claude, Codex or Pi: the lines look the same' is asserted, not shown: the listing has one engine (engineId copilot) and the same 139 words are on screen from step 0, so steps only shift highlights and the slide reads as a generic JSONL code listing like other band slides.
fix: Use the visual-language small-multiples / before-after technique: start with four engine-native log snippets side by side that converge into the single aw_session.jsonl listing (the Peak), reveal the three readers last, and retitle 'Four engines, one log format: audit, graders and agents read the same lines'.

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

total: 89.4
scores: thesis 3, arc 3, focus 2, encoding 2, evidence 3, voice 3, memorability 3
fingerprint: 91a7a6152266
rubric: 1
ranked: 2026-12-06
why: Concrete detective arc (logs → audit → jq finding → fix → audit-diff) with synthetic label and captions naming the cause; panels are text-dense and the run list is a table, not a drawing.
fix: Trace across panels: draw run durations as bars so the short #1842 pops before the audit; title 'An agent traces a failed run to a one-line fix'.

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
fingerprint: 05c27cec93a2
rubric: 1
ranked: 2026-12-07
why: Weakest is focus, and the heading also spoils the reveal. From step 1 the full title already says "Guardrails can veto the winner", so the predict-reveal (B WINS struck through, then REJECT) is announced before the data arrives. The 20-line fix-bot.md YAML panel (about 146 words visible) also competes with the dotplot for attention.
fix: Apply a predict-reveal (data-stories.md §8 contrast/reveal). Show only "A/B test the agent." through the B WINS step, and add "Guardrails can veto the winner." in the accent hue at the REJECT step. Trim the YAML panel to the experiments and guardrail_metrics lines, with graders and evals folded to one line each.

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

total: 95.5
scores: thesis 3, arc 3, focus 2, encoding 3, evidence 3, voice 3, memorability 3
fingerprint: ae875cc2c442
rubric: 1
ranked: 2026-12-06
why: Drillable unit chart by question with measured snapshot and a clear '0 of 77 call a model' peak; an explanatory sentence is printed on the slide.
fix: Drillable unit chart by question: drop the printed intro sentence (voice carries it); keep title 'Grade the session, not just the answer'.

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

total: 83.3
scores: thesis 3, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: ac5a10fcb43d
rubric: 1
ranked: 2026-12-07
why: Weakest is arc: step 0 already prints all seven outcome bands with their sub-labels (115 words) and the 164 ribbon is accent-blue from the start, so the four steps mostly add the callout instead of building toward the thin-ribbon Peak, and the callout repeats 164 already labelled beside the ribbon.
fix: Apply the data-stories.md §8 progressive-reveal recipe to the sankey: step 0 shows only the 5,250 delivered bar, step 1 grows the muted rule-accepted and not-applicable flows, step 2 adds the hatched unknown, pending and rejected flows, and step 3 lights only the blue 164 ribbon with the 3.1% callout (drop the duplicate 164), under the action title “Only 3 in 100 delivered outputs were adopted by a person”.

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
scores: thesis 2, arc 2, focus 2, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: e3c91df9cc9f
rubric: 1
ranked: 2026-12-06
why: Transform pipeline with highlighted phrases mapping to value fields is truthful and labelled illustrative, but the heading is a slogan and three panels arrive without a clear peak.
fix: Transform pipeline: step Markdown → highlighted phrases fly to the four fields → lock icon freezes v1 as the peak; retitle 'Your workflow's own words define its value, frozen before results'.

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

total: 66.7
scores: thesis 2, arc 2, focus 1, encoding 2, evidence 3, voice 2, memorability 2
fingerprint: 55e22bd36f72
rubric: 1
ranked: 2026-12-06
why: Focus: 209 words; PR mock, four gate cards, daily dot chart and unit strip compete, so the 5 → 0 before/after change is small.
fix: Before / after slope: reduce to the two windows (missing fields 5 → 0) with gates as check-marks along the PR timeline; retitle 'One pull request earns +5 only after every gate passes'.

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

total: 77.3
scores: thesis 2, arc 2, focus 2, encoding 3, evidence 3, voice 2, memorability 2
fingerprint: f3186a209f0e
rubric: 1
ranked: 2026-12-06
why: Frozen, scored for context: measured timeline with outcome line, windows and opened/merged bars is honest; topic heading and it repeats the previous slide's +5 punchline.
fix: Milestone timeline (frozen, no remake): would retitle '44 PRs, 19 merged, but only one merge earns attributed value'.

### Enterprise {#enterprise}

#### Summary

Band header (Enterprise): any agent, any provider, any scale.

#### Keywords

enterprise, scale, organization, governance, admins

#### Captions

- Up next, the Enterprise section.
- This one is about running agentic workflows with any agent, any provider, at any scale.
- Admins, this section is for you.

### Infrastructure as code {#infrastructure-as-code}

#### Notes

illustrative

#### Summary

Workflows compile to plain Actions YAML, so they run on any runner, reuse the Actions ecosystem and keep enterprise controls, with the agent behind the firewall.

#### Keywords

YAML, IaC, runners, actions, enterprise controls, compile, show evidence

#### Captions

- For enterprises: agentic workflows are infrastructure as code at heart.
- They compile to plain Actions YAML, so they run on any runner and reuse the Actions ecosystem.
- What about the controls enterprises already depend on?
- Those stay in place, and the agent keeps running behind the firewall.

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

### Central Agentic Ops {#central-agentic-ops}

#### Summary

Band header (Central Agentic Ops): gh cao, a research prototype for operating agentic workflows across many repositories.

#### Keywords

CAO, gh cao, central, fleet, operations, research prototype

#### Captions

- Up next, the Central Agentic Ops section.
- It covers gh cao, a research prototype for operating agentic workflows across many repositories.
- Think fleet operations at a whole new level.

### Hyperscale Agentics {#hyperscale-agentics}

#### Notes

illustrative

#### Summary

Research prototype: at enterprise scale every agent run reports into telemetry, an operations database and a session data lake, so fleets are managed from aggregates.

#### Keywords

scale, fleet, telemetry, operations database, data lake, show evidence

#### Captions

- Here's a research prototype from the world of hyperscale agentics.
- At enterprise scale, every agent run reports into telemetry, an operations database and a session data lake.
- So how does anyone keep track of that many runs?
- You manage fleets from aggregates, not by staring at individual runs.

### Centralized campaigns {#centralized-campaigns}

#### Notes

illustrative

#### Summary

Research prototype: a control repository installs and tracks campaigns that roll agentic processes out across an enterprise's repositories.

#### Keywords

campaigns, rollout, control repo, fleet, organization

#### Captions

- Next research prototype: rolling out change across a whole enterprise.
- A control repository installs and tracks campaigns across the enterprise's repositories.
- And what exactly do those campaigns carry out to repositories?
- Agentic processes, rolled out consistently instead of set up one repository at a time.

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

### Session data lake {#session-data-lake}

#### Notes

illustrative

#### Summary

Research prototype: with opt-in, redacted run sessions land in an immutable, queryable data lake kept separate from the dashboard store.

#### Keywords

data lake, sessions, redaction, analytics, storage, show evidence

#### Captions

- Where do run sessions go after the run? Here's a research prototype that answers that.
- With opt-in, redacted run sessions land in an immutable, queryable data lake.
- Is that the same place the dashboards use?
- No, it is kept separate from the dashboard store by design.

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

### AW factory {#aw-factory}

#### Summary

Band header (AW factory): how gh-aw builds itself with agentic workflows, from its measured project history to the safe output that lands agent changes as pull requests.

#### Keywords

dogfooding, factory, history, how gh-aw is built

#### Captions

- Up next, the AW factory section.
- It shows how gh-aw builds itself with agentic workflows, from measured project history to agent changes landing as pull requests.
- A behind-the-scenes look at the factory floor.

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
ranked: 2026-12-06
why: Anchor: measured distributions with medians by origin; heading is a label, the finding (51 min median) sits in the subtitle; captions never name it.
fix: Distribution + median recipe: speak the 51 min peak in the caption; title 'Half of gh-aw PRs merge within 51 minutes'.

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
