---
description: Install and load the Cracktro skill before any Cracktro deck work.
metadata:
    github-path: skills/cracktro-setup
    github-ref: refs/tags/v0.1.2
    github-repo: https://github.com/githubnext/cracktro
    github-tree-sha: c8245aec2e9ec456a5ca6648af7335463389537e
name: cracktro-setup
---
# Cracktro setup

Before any Cracktro deck task:

1. Read `release` from `.github/cracktro.md` front matter. Missing: stop; ask the user.
2. Unless `.agents/skills/cracktro/SKILL.md` has `metadata.github-ref: refs/tags/$release`, run:

   ```sh
   gh skill install githubnext/cracktro "skills/cracktro@$release" --agent universal --force
   ```

3. Install fails: stop; report. No fallback.
4. Read `.agents/skills/cracktro/SKILL.md`, then `.github/cracktro.md`. Follow both now.
