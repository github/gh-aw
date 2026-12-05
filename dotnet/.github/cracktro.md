---
deck: ../docs/public/cracktro/dotnet
slides: ../docs/public/cracktro/dotnet/slides.md
serve: ../docs/public
url: https://github.github.com/gh-aw/cracktro/dotnet/
people: mascots
---

# Cracktro deck layout

Layout for the trial deck about agentic workflows (AWs) used across public `dotnet/*` repositories. Paths above are relative to the `dotnet/` working directory.

## Docs system

Astro copies the static deck from `docs/public/cracktro/dotnet/`. The `dotnet/data/` snapshots and `dotnet/refresh/` scripts remain outside the public directory.

## Deployment

The docs workflow publishes the deck with the rest of `docs/public/`.

## Preview

From the repository root, run `python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public` and open `http://127.0.0.1:4329/cracktro/dotnet/`.

## People

`people: mascots`.

## Integrations

- Captions, JSON-LD, agent-guide slide index: unavailable for this deck (the docs integration targets the primary deck).
- Voice track: unavailable (no trusted TTS venv on this machine for the trial).
- Tests: unavailable (no talk.spec.ts).
- Evidence and data refresh: partially available (from `dotnet/`, run `node refresh/fleet.mjs` and `node refresh/evidence-gen.mjs`; snapshots are in `data/`).

## Before publishing

Merge to `main`; the docs workflow builds and deploys the static deck.
