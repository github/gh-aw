---
release: v0.11.0
deck: docs/public/cracktro
slides: docs/src/cracktro/slides.md
stories: docs/src/cracktro/refresh
tests: docs/tests/talk.spec.ts
serve: docs/public
url: https://github.github.com/gh-aw/cracktro/
people: mascots
engines: random
visualization: editorial
audience: "Developers, maintainers and engineering leads who know GitHub but not agentic workflows; decide whether and how to adopt gh-aw safely; confident, concrete, lightly playful tone; conceptual main line with optional security, cost and enterprise depth"
---

# Cracktro deck layout

Update this layout when the docs or deployment change.

## Audience

- Primary readers: developers and repository maintainers who use GitHub daily and want AI agents to automate repository chores (triage, CI failure investigation, docs, reviews) without giving up control. Product users write workflows; the talk's viewers are mostly evaluating adoption. Evidence: `README.md:16`, `README.md:18`, `docs/src/content/docs/index.mdx:3`.
- Secondary readers: engineering leads, security reviewers and platform/enterprise admins deciding on rollout; the Security, FinOps and Enterprise bands serve them as optional depth. Evidence: `docs/src/cracktro/slides.md:388`, `docs/src/cracktro/slides.md:1583`, `docs/src/cracktro/slides.md:2906`.
- Familiarity: GitHub repositories, issues and pull requests are assumed. GitHub Actions is introduced from scratch (`docs/src/cracktro/slides.md:98`) and newcomers get a guide after the first band header (`docs/src/cracktro/slides.md:96`). Introduce MCP, safe outputs, sandboxing/firewall, engines and frontmatter before relying on them.
- Tone and depth: confident, concrete and lightly playful (two-speaker captions); the main line stays conceptual with real workflows and measured data; code and configuration detail is optional.
- Assumption (editorial, not mined): viewers are not AI/LLM specialists; avoid model-internals jargon.

## Docs system

Astro 5 with Starlight in `docs/` (`docs/astro.config.mjs`). Static files live in `docs/public/` and are copied as is. The published base is `site` + `base` (`docs/astro.config.mjs:39-40`).

## Deployment

The `Doc Build - Deploy` workflow (`.github/workflows/docs.yml`) runs `npm run build` in `docs/`, uploads `docs/dist` with `actions/upload-pages-artifact` and deploys with `actions/deploy-pages`. It runs on pushes to `main`, releases and a daily schedule. Its trigger paths include `docs/**` and `docs/src/cracktro/slides.md`.

## Preview

- Static deck, no docs build: run `make prepare-cracktro`, then `python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public` and open `http://127.0.0.1:4329/cracktro/`.
- Docs dev server, with captions and the slide index: run `npm run dev` in `docs/`, then open `http://localhost:4321/gh-aw/cracktro/`.

## People

`people: mascots`: every person in the deck is the mona or ducky mascot (`aw.who`, `aw.crew`, `aw.history`); no GitHub logins or avatars. `people: github` would show `@login` and `github.com/<login>.png` for people that carry a `login`. `scaffold.mjs` mirrors the value into `index.html` (`<meta name="cracktro-people">`) and a test keeps them in sync.

## Engines

`engines: random`: agent nodes use seeded engine choices supplied by the shared `deck.js` kit to show engine diversity, since the deck teaches gh-aw itself rather than one repository's workflows. The default `engines: workflow` would draw each workflow's declared engine. `scaffold.mjs` mirrors the value into `index.html` (`<meta name="cracktro-engines">`) and a test keeps them in sync.

## Integrations

- Runtime and build tools: the docs build, dev server and tests fetch the source archive for [Cracktro v0.11.0](https://github.com/githubnext/cracktro/releases/tag/v0.11.0) into the ignored `.cracktro/` cache and verify its SHA-256 on first use. The published deck serves its own runtime and reuses the site's Mona Sans. Slide definitions live in `docs/public/cracktro/deck/<id>.js`; their script tags follow `slides.md` order. `measurements.js` formats numeric labels. `plot.js` (`CracktroPlot.linear`) supplies the shared chart scales of **How workflows evolve**, **Turn Workflows to Value** and **A/B test the agent**.
- Simulations: the runtime stages `sim.js` from the same pin. The **Staggering cuts the queue** secondary slide under **Fuzzy schedules** runs two instances of Cracktro's built-in discrete-event pipeline worker (`pipeline.js`, staged with `sim.js`) while that slide is active and seeks them minute by minute; its numbers are illustrative. The two secondary slides under **Cost management** (**Every turn re-reads the context**, **Switching models re-reads the context**) load the custom models `sim/context-window.js` and `sim/model-switch.js` while active; their numbers are illustrative, not usage data.
- Skill for interactive agents: `.github/skills/cracktro-setup/` installs `release` on demand into the ignored `.agents/skills/cracktro/`. Agentic workflows pin the same release's commit in `skills:`.
- Captions, reading metadata, JSON-LD and the agent-guide slide index: provided by the upstream Astro integration in `docs/astro.config.mjs`.
- Voice track: `make test-cracktro-voice` checks the existing Qwen recordings against the published captions. On a machine with a supported hardware WebGPU browser, run `node .github/scripts/prepare_cracktro.mjs --tool voice build` to migrate the whole track to Kokoro. Commit the new recordings and the generated index together after `node .github/scripts/prepare_cracktro.mjs --tool voice check` passes. See the [v0.11.0 voice guide](https://github.com/githubnext/cracktro/blob/v0.11.0/skills/cracktro/voice.md) for setup.
- Tests: available (`docs/tests/talk.spec.ts`, Playwright, run from `docs/`).
- Evidence and data refresh: use `node .github/scripts/prepare_cracktro.mjs --tool evidence`; per-slide plans, helpers and `deck.json` live in `docs/src/cracktro/refresh/`.
- Repository-specific editorial guidance: `docs/src/cracktro/content-rules.md`, `workflow-prompts.md` and `data-refresh.md`.

## Before publishing

Merge to `main`; the docs workflow builds and deploys. The canonical, Open Graph, Twitter and JSON-LD URLs in `docs/public/cracktro/index.html` must match `url` above, and the build checks the JSON-LD URL.
