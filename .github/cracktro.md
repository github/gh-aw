---
release: v0.1.15
deck: docs/public/cracktro
slides: docs/src/cracktro/slides.md
stories: docs/src/cracktro/refresh
tests: docs/tests/talk.spec.ts
serve: docs/public
url: https://github.github.com/gh-aw/cracktro/
people: mascots
engines: random
visualization: editorial
---

# Cracktro deck layout

Update this layout when the docs or deployment change.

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

`engines: random`: agent nodes draw a seeded engine per slide (`aw.pickEngine`, `pickAgent()` in `deck.js`) to show engine diversity, since the deck teaches gh-aw itself rather than one repository's workflows. The default `engines: workflow` would draw each workflow's declared engine. `scaffold.mjs` mirrors the value into `index.html` (`<meta name="cracktro-engines">`) and a test keeps them in sync.

## Integrations

- Runtime and build tools: the docs build, dev server and tests fetch the source archive for [Cracktro v0.1.15](https://github.com/githubnext/cracktro/releases/tag/v0.1.15) into the ignored `.cracktro/` cache and verify its SHA-256 on first use. The published deck serves its own runtime and reuses the site's Mona Sans.
- Simulations: the runtime stages `sim.js` from the same pin. The **Staggering cuts the queue** secondary slide under **Fuzzy schedules** loads `sim/fuzzy-schedules.js` while that slide is active. The three secondary slides under **Cost management** (**Every turn re-reads the context**, **One timestamp busts the cache**, **Switching models re-reads the context**) load `sim/context-window.js`, `sim/prompt-cache.js` and `sim/model-switch.js` the same way; their numbers are illustrative, not usage data.
- Skill for interactive agents: `.github/skills/cracktro-setup/` (installed from upstream with `gh skill install githubnext/cracktro skills/cracktro-setup@v0.1.15 --dir .github/skills --force`) installs `release` on demand into the ignored `.agents/skills/cracktro/`. Agentic workflows pin the same release's commit in `skills:`.
- Captions, reading metadata, JSON-LD and the agent-guide slide index: provided by the upstream Astro integration in `docs/astro.config.mjs`.
- Voice track: `node .github/scripts/prepare_cracktro.mjs --tool voice check`; recordings live in `docs/public/cracktro/voice/`.
- Tests: available (`docs/tests/talk.spec.ts`, Playwright, run from `docs/`).
- Evidence and data refresh: use `node .github/scripts/prepare_cracktro.mjs --tool evidence`; per-slide plans, helpers and `deck.json` live in `docs/src/cracktro/refresh/`.
- Repository-specific editorial guidance: `docs/src/cracktro/content-rules.md`, `workflow-prompts.md` and `data-refresh.md`.

## Before publishing

Merge to `main`; the docs workflow builds and deploys. The canonical, Open Graph, Twitter and JSON-LD URLs in `docs/public/cracktro/index.html` must match `url` above, and the build checks the JSON-LD URL.
