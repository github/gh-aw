---
description: Install and load the Cracktro skill before any Cracktro deck work.
metadata:
    github-path: skills/cracktro-setup
    github-ref: refs/tags/v0.2.4
    github-repo: https://github.com/githubnext/cracktro
    github-tree-sha: b4afe2b952c7fd835a1426f58673f37182821511
name: cracktro-setup
---
# Cracktro setup

Before any Cracktro deck task:

1. Read `release` from `.github/cracktro.md` front matter. Missing: stop; ask the user.
2. Unless `.agents/skills/cracktro/SKILL.md` has `metadata.github-ref: refs/tags/$release`, run:

   ```sh
   gh skill install githubnext/cracktro "skills/cracktro@$release" --agent universal --force </dev/null
   ```

3. Install fails: stop; report. No fallback.
4. Read `.agents/skills/cracktro/SKILL.md`, then `.github/cracktro.md`. Follow both now.
