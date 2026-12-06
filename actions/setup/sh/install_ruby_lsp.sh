#!/usr/bin/env bash
# Provisions pinned Solargraph for the read-only Ruby LSP MCP backend.
# Usage: install_ruby_lsp.sh <ruby-3.3-image@sha256:...> <output-dir>
# Gems are downloaded on the runner, digest-verified, then installed offline in the
# pinned Ruby image. Output layout (mount read-only at /ruby-lsp):
#   <output-dir>/bin/gh-aw-solargraph  hardened launcher (run_ruby_lsp.sh)
#   <output-dir>/gems                  GEM_HOME
# The runtime image must provide the same Ruby 3.3 with its bundled racc, json and
# benchmark gems; Bundler is never used.
set -euo pipefail

if [[ "$#" != 2 || ! "$1" =~ ^[a-z0-9./_-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$ ]]; then
  echo "::error::Ruby LSP installer requires a digest-pinned Ruby 3.3 image and an output directory."
  exit 1
fi
image="$1"
out="$2"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"

case "$(uname -m)" in
  x86_64 | amd64) nokogiri="nokogiri-1.16.8-x86_64-linux ed7b1f80713ac968dd93fe2b96fc3df6e448b73bd02dd77d5fc89ba92a1ed6d9" ;;
  aarch64 | arm64) nokogiri="nokogiri-1.16.8-aarch64-linux b1d41cd9abf4180adef496cc8c9fcb5b2e38d39f5e23c8a2445362226a5df6b8" ;;
  *)
    echo "::error::Unsupported architecture for Ruby LSP: $(uname -m)"
    exit 1
    ;;
esac

# Dependency order: each gem is installed with --ignore-dependencies, so the
# closure below is the complete runtime set for solargraph 0.50.0 on Ruby 3.3.
gems=(
  "ast-2.4.2 1e280232e6a33754cde542bc5ef85520b74db2aac73ec14acef453784447cc12"
  "backport-1.2.0 912c7dfdd9ee4625d013ddfccb6205c3f92da69a8990f65c440e40f5b2fc7f75"
  "diff-lcs-1.5.1 273223dfb40685548436d32b4733aa67351769c7dea621da7d9dd4813e63ddfe"
  "e2mmap-0.1.0 45ee6bba2d97a7d91ee0885774261feee87e28c598355df31e93b56196ec0f59"
  "jaro_winkler-1.5.6 007db7805527ada1cc12f2547676181d63b0a504ec4dd7a9a2eb2424521ccd81"
  "rexml-3.3.9 d71875b85299f341edf47d44df0212e7658cbdf35aeb69cefdb63f57af3137c9"
  "kramdown-2.4.0 b62e5bcbd6ea20c7a6730ebbb2a107237856e14f29cebf5b10c876cc1a2481c5"
  "kramdown-parser-gfm-1.1.0 fb39745516427d2988543bf01fc4cf0ab1149476382393e0e9c48592f6581729"
  "$nokogiri"
  "parser-3.3.6.0 25d4e67cc4f0f7cab9a2ae1f38e2005b6904d2ea13c34734511d0faad038bc3b"
  "rbs-2.8.4 060ad5b664adf609016adb0290cf15a4230435775cc3bc5d406920998f2df235"
  "reverse_markdown-2.1.1 b2206466b682ac1177b6b8ec321d00a84fca02d096c5d676a7a0cc5838dc0701"
  "parallel-1.26.3 d86babb7a2b814be9f4b81587bf0b6ce2da7d45969fab24d8ae4bf2bb4d4c7ef"
  "rainbow-3.1.1 039491aa3a89f42efa1d6dec2fc4e62ede96eb6acd95e52f1ad581182b79bc6a"
  "regexp_parser-2.9.3 4b620657ed8349d82e1331a076415c79b9dd714a5546162ddd790ea9988f6379"
  "rubocop-ast-1.29.0 d1da2ab279a074baefc81758ac430c5768a8da8c7438dd4e5819ce5984d00ba1"
  "ruby-progressbar-1.13.0 80fc9c47a9b640d6834e0dc7b3c94c9df37f08cb072b7761e4a71e22cff29b33"
  "unicode-display_width-2.6.0 12279874bba6d5e4d2728cef814b19197dbb10d7a7837a869bab65da943b7f5a"
  "rubocop-1.50.2 7cfeb0616f686ac61d049beae89f31446792d7e9f5728152657548f70aa78650"
  "thor-1.3.2 eef0293b9e24158ccad7ab383ae83534b7ad4ed99c09f96f1a6b036550abbeda"
  "tilt-2.4.0 df74f29a451daed26591a85e8e0cebb198892cb75b6573394303acda273fba4d"
  "yard-0.9.37 a6e910399e78e613f80ba9add9ba7c394b1a935f083cccbef82903a3d2a26992"
  "solargraph-0.50.0 278d0f7de7181376a64d54a55b5df1a22ce8aa1d0e6a103ff76bf34cb37e7261"
)

create_release_staging ruby-lsp
mkdir -p "$TEMP_DIR/cache" "$TEMP_DIR/out/bin" "$TEMP_DIR/out/gems"
for entry in "${gems[@]}"; do
  file="${entry%% *}.gem"
  curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time 120 \
    -o "$TEMP_DIR/cache/$file" "https://rubygems.org/downloads/$file"
  verify_release_digest "$TEMP_DIR/cache/$file" "${entry##* }"
done

# Install without network, ignoring gem dependency resolution and documentation.
order=()
for entry in "${gems[@]}"; do order+=("/cache/${entry%% *}.gem"); done
docker run --rm --network none --read-only --tmpfs /tmp \
  --user "$(id -u):$(id -g)" -e HOME=/tmp -e GEM_HOME=/out/gems -e GEM_PATH=/out/gems \
  -v "$TEMP_DIR/cache:/cache:ro" -v "$TEMP_DIR/out/gems:/out/gems" \
  "$image" gem install --local --ignore-dependencies --no-document --no-user-install \
  --install-dir /out/gems "${order[@]}"

install -m 0755 "$script_dir/run_ruby_lsp.sh" "$TEMP_DIR/out/bin/gh-aw-solargraph"

# Offline load check against the read-only layout the runtime mounts.
docker run --rm --network none --read-only --tmpfs /tmp \
  -e HOME=/tmp -e GEM_HOME=/ruby-lsp/gems -e GEM_PATH=/ruby-lsp/gems \
  -v "$TEMP_DIR/out:/ruby-lsp:ro" "$image" \
  ruby -e 'gem "solargraph", "0.50.0"; require "solargraph"; require "solargraph/language_server"'

rm -rf -- "$out"
mkdir -p "$(dirname "$out")"
mv "$TEMP_DIR/out" "$out"
chmod -R a-w "$out"
