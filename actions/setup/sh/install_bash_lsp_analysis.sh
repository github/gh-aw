#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 2 ]]; then
  echo "::error::Bash LSP analysis installer requires manifest and lockfile SHA-256 digests."
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"
install_dir="${RUNNER_TEMP:?}/gh-aw/lsp-analysis/bash-lsp"
create_release_staging bash-lsp
project="$TEMP_DIR/project"
mkdir -m 0755 "$project"
for filename in package.json package-lock.json; do
  cp "$script_dir/bash-lsp/$filename" "$project/$filename"
  verify_release_digest "$project/$filename" "$1"
  shift
done

# Don't expose a partially installed project in the analysis container.
(
  cd "$project"
  npm ci --ignore-scripts --replace-registry-host=npmjs --no-audit --no-fund
)
if [[ -e "$install_dir" || -L "$install_dir" ]]; then
  echo "::error::Bash LSP analysis installation directory already exists."
  exit 1
fi
mkdir -p "$(dirname "$install_dir")"
mv "$project" "$install_dir"
