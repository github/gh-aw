---
pre-agent-steps:
  # Frontmatter skills travel in a downloadable activation artifact. Keep this
  # private dependency on the agent runner instead.
  - name: Check out pinned Cracktro release
    uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
    with:
      repository: githubnext/cracktro
      ref: 6a76e3de52a7b2bb297e7106e85bc86d3f70adb1 # v0.0.1; keep in sync with scripts/install-cracktro-skill.sh
      token: ${{ secrets.CRACKTRO_READ_TOKEN }}
      path: .cracktro-upstream
      sparse-checkout: skills/cracktro
      persist-credentials: false
  - name: Place pinned Cracktro skill in Pi's skill directory
    run: |
      set -euo pipefail
      test -f .cracktro-upstream/skills/cracktro/SKILL.md
      mkdir -p .pi/skills
      mv .cracktro-upstream/skills/cracktro .pi/skills/cracktro
      rm -rf .cracktro-upstream
---
