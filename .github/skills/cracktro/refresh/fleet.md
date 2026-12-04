---
name: cracktro-refresh-fleet
description: Mine the agentic workflow fleet of a GitHub owner's public repositories into an org deck's generated data file (window run counts, front matter, pinned evidence), read-only.
---

# Org fleet data (`fleet.mjs`)

Load `.github/skills/cracktro/SKILL.md` first. Used by org decks such as `docs/public/cracktro/dotnet/` (slide list `decks/dotnet/slides.md`), whose slides are generated from one data file by the runtime's AW kit (`CracktroDeck.aw`).

## Run (read-only, `gh` only, no secrets)

```bash
node .github/skills/cracktro/refresh/fleet.mjs --owner dotnet \
  --snapshot 2026-12-04 --days 30 \
  --out docs/public/cracktro/dotnet/fleet-data.js --var CracktroFleet
```

- `--repos a,b` limits discovery; otherwise code search finds compiled lock files (`gh-aw-metadata`) under each repository's root `.github/workflows/` (mirrors under `src/` are skipped). Public repositories only.
- Window: the `--days` whole UTC days before `--snapshot` (default today). Keep the snapshot fixed when re-running to compare numbers.
- Per workflow: front matter at the default-branch head (`name`, `description`, trigger `kind`, `cron`, `engine`, safe-output kinds, `source` without its ref), exact run counts by conclusion (`runs`, `agent` = success + failure, `success`, `skipped` = stopped at activation), cluster (`CLUSTERS`, first match wins) and one verbatim evidence excerpt (safe outputs, else triggers) with a pinned code-view permalink.
- Output is scrubbed for public use (`scrub`): no repository SHAs, description links reduced to their text, URLs removed from descriptions. Evidence `lines` stay verbatim.
- Never hand-edit the data file; change `CLUSTERS` or the miner and regenerate. Run counts above 2,500 per query are split by date until exact.

## Check

```bash
node .github/skills/cracktro/refresh/evidence.mjs --deck docs/public/cracktro/dotnet/fleet-data.js   # every excerpt ok
node --check docs/public/cracktro/dotnet/fleet-data.js
```

`repin` applies only to the main deck; for an org deck, rerun the miner to re-pin.

## After a refresh

- Every number on the deck derives from the file, so update only claims written in prose: `ROSTER_TAKE`, the finale and the pick titles in `deck.js`, and Summaries/Captions in `decks/<name>/slides.md` that state a count (they should not; keep them durable).
- A pick whose workflow disappeared is skipped; replace it in `PICKS` and in `slides.md` (ids are `<repo>-<workflow id>`).
- Preview every band and the finale; run `docs/tests/talk-dotnet.spec.ts` when the browser can run.
