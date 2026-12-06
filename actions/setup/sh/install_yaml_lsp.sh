#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 2 ]]; then
  echo "::error::YAML LSP installer requires manifest and lockfile SHA-256 digests."
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"
# Mounted read-only into the LSP MCP container at /lsp-mcp/yaml.
install_dir="${RUNNER_TEMP:?}/gh-aw/lsp-mcp/yaml"
mkdir -p "$install_dir"
for filename in package.json package-lock.json; do
  cp "$script_dir/yaml-lsp/$filename" "$install_dir/$filename"
  verify_release_digest "$install_dir/$filename" "$1"
  shift
done

# Run outside the workflow checkout so npm doesn't discover its workspaces.
# Map canonical npmjs lock URLs to the runner's configured registry; the server needs no install scripts.
(
  cd "$install_dir"
  npm ci --replace-registry-host=npmjs --ignore-scripts --no-audit --no-fund
)

if [[ ! -f "$install_dir/node_modules/yaml-language-server/bin/yaml-language-server" ]]; then
  echo "::error::The locked YAML LSP project did not install yaml-language-server."
  exit 1
fi
