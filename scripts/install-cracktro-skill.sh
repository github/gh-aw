#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
# githubnext/cracktro v0.0.1. Keep in sync with .github/workflows/shared/cracktro-skill.md.
revision=6a76e3de52a7b2bb297e7106e85bc86d3f70adb1
scratch=$(mktemp -d "${TMPDIR:-/tmp}/gh-aw-cracktro.XXXXXX")
trap 'rm -rf -- "$scratch"' EXIT

if ! gh api "repos/githubnext/cracktro/tarball/$revision" > "$scratch/release.tar.gz"; then
  echo "Cracktro v0.0.1 requires GitHub authentication with contents:read on githubnext/cracktro." >&2
  exit 1
fi
tar -xzf "$scratch/release.tar.gz" --strip-components=1 -C "$scratch"
test -f "$scratch/skills/cracktro/SKILL.md"
mkdir -p .agents/skills
rm -rf .agents/skills/cracktro
mv "$scratch/skills/cracktro" .agents/skills/cracktro
