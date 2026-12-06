# Teacher

Teacher is an agent skill that builds interactive flashcard decks to teach one part of a codebase. Each deck lists the part's entities (modules, structs, enums, errors, invariants, limits, files and concepts) and the relations between them, and every card cites the file it came from. Decks run in a static app with no dependencies, on desktop and mobile.

## Requirements

Start in the root of a Git repository. You need Git, Node.js, a GitHub CLI version with `gh skill` (currently in preview), and Python 3 for the local preview. Use a coding agent that supports repository skills.

## Install

Install the skill into the repository you want to teach:

```bash
gh skill install github/gh-aw teacher --allow-hidden-dirs --pin main --agent github-copilot --scope project
```

This installs the skill for GitHub Copilot under `.agents/skills/teacher/`. The source is in a hidden directory, so `--allow-hidden-dirs` is required. For another agent, see `gh skill install --help`.

## Get started

1. Open the repository in your coding agent and ask it to discover the app layout:

   ```text
   /teacher Discover this repository's app layout and create .github/teacher.md.
   ```

   The skill examines the docs system and deployment, then asks you to confirm the proposed layout. See [setup.md](setup.md) for the manual steps.

2. From the repository root, create the app:

   ```bash
   node .agents/skills/teacher/scaffold.mjs
   ```

   The scaffold uses `.github/teacher.md` to choose the app folder. It copies the engine and, when the app has no deck yet, adds a starter deck about the app itself. It never overwrites existing files.

3. Run the preview command printed by the scaffold and open its URL. Flip a card with a click, a tap or Space; move with the arrow keys, the `‹` and `›` buttons, or a swipe.

4. Ask the skill for a deck about part of your code, for example:

   ```text
   /teacher path/to/module
   ```

## Update

Skills installed with `--pin` are skipped by `gh skill update`. To refresh from `main`, rerun the install command with `--force`, then rerun the scaffold. The install overwrites local edits to the installed skill; the scaffold replaces engine files but keeps deck files and `index.html`.

For the deck format, card rules and verification, see [SKILL.md](SKILL.md).
