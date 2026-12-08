---
name: cracktro-setup
description: Install and load the pinned upstream Cracktro skill on demand before editing, previewing, testing, or capturing the gh-aw talk deck.
---

# Cracktro setup

The Cracktro skill is not vendored. Install the pinned release from
`githubnext/cracktro` before any deck work: `docs/public/cracktro/`,
`docs/src/cracktro/`, voice, story, evidence, perf, previews or slide captures.

## Install

1. Read the pin. `REVISION` in `.github/scripts/prepare_cracktro.mjs` is the single source of truth:

   ```bash
   pin=$(sed -n 's/^const REVISION = "\([0-9a-f]\{40\}\)";$/\1/p' .github/scripts/prepare_cracktro.mjs)
   ```

2. Skip the install if it is current:

   ```bash
   grep -q "github-pinned: $pin" .agents/skills/cracktro/SKILL.md 2>/dev/null && echo current
   ```

3. Otherwise install it non-interactively:

   ```bash
   gh skill install githubnext/cracktro skills/cracktro --pin "$pin" --agent github-copilot --scope project --force
   ```

   This writes `.agents/skills/cracktro/`, which is git-ignored. Never commit it or copy it into `.github/skills/`.

## Load

A skill installed mid-session is not registered until the next session. Read these directly, in order:

1. `.agents/skills/cracktro/SKILL.md`: the upstream skill. Follow its routes.
2. `.github/cracktro.md`: the gh-aw host layout (deck, slides, stories, tests, preview).
3. `docs/src/cracktro/content-rules.md`, `workflow-prompts.md` and `data-refresh.md`: gh-aw editorial rules.

For previews, the docs build and Playwright tests, run `make prepare-cracktro`. It fetches the same pin into `.cracktro/`, verifies its SHA-256 and copies the runtime into `docs/public/cracktro/`. Run deck tools with `node .github/scripts/prepare_cracktro.mjs --tool <perf|test-perf|voice|story|evidence>`.

## Failures

- `gh skill` missing or the network denied: report it and stop. Never install from an unpinned ref, `main`, or a different release.
- Engine bugs (`runtime.js`, `pdf.js`, scaffold, tools): fix them upstream with an issue in `githubnext/cracktro`, not in ignored copies here.

## Upgrade the pin

Change every copy together, then run `make recompile`:

- `REVISION` and `SHA256` in `.github/scripts/prepare_cracktro.mjs`
- The release link and pin in `.github/cracktro.md`
- `skills:` in `.github/workflows/daily-cracktro-maintainer.md` and `.github/workflows/linkedin-editorial-agent.md`
