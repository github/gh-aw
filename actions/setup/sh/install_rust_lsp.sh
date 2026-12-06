#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 2 || ! "$1" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ || ! "$2" =~ ^[0-9a-f]{64}$ ]]; then
  echo "::error::Rust LSP installer requires a YYYY-MM-DD release and archive SHA-256."
  exit 1
fi
if [[ "${RUNNER_OS:-}" != Linux || "${RUNNER_ARCH:-}" != X64 ]]; then
  echo "::error::Read-only Rust LSP requires a Linux X64 runner."
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"
create_release_staging rust-lsp
install_dir="${RUNNER_TEMP:?}/gh-aw/lsp-mcp/rust"
curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
  "https://github.com/rust-lang/rust-analyzer/releases/download/$1/rust-analyzer-x86_64-unknown-linux-gnu.gz" \
  -o "$TEMP_DIR/rust-analyzer.gz"
verify_release_digest "$TEMP_DIR/rust-analyzer.gz" "$2"
gzip -dc "$TEMP_DIR/rust-analyzer.gz" > "$TEMP_DIR/rust-analyzer"
mkdir -p "$install_dir"
cp "$TEMP_DIR/rust-analyzer" "$install_dir/rust-analyzer"
chmod 755 "$install_dir/rust-analyzer"
