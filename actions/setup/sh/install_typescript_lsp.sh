#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 2 && "$#" != 4 ]]; then
  echo "::error::TypeScript LSP installer requires manifest and lockfile SHA-256 digests, optionally followed by a release version and archive SHA-256."
  exit 1
fi
if [[ "$#" == 4 && ( ! "$3" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ || ! "$4" =~ ^[0-9a-f]{64}$ ) ]]; then
  echo "::error::Invalid TypeScript LSP release version or archive SHA-256."
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"
install_dir="${RUNNER_TEMP:?}/gh-aw/engine-cli/typescript-lsp"
mkdir -p "$install_dir"
for filename in package.json package-lock.json; do
  cp "$script_dir/typescript-lsp/$filename" "$install_dir/$filename"
  verify_release_digest "$install_dir/$filename" "$1"
  shift
done

# Run outside the workflow checkout so npm doesn't discover its workspaces.
# Map canonical npmjs lock URLs to the runner's configured registry.
(
  cd "$install_dir"
  if [[ "$#" == 2 ]]; then
    # Keep npm ci and the pinned TypeScript SDK; replace only the server tarball pin.
    node - "$1" "$2" <<'NODE'
const fs = require("node:fs");
const [version, sha256] = process.argv.slice(2);
const name = "typescript-language-server";
const manifest = JSON.parse(fs.readFileSync("package.json", "utf8"));
const lock = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));
manifest.dependencies[name] = lock.packages[""].dependencies[name] = version;
Object.assign(lock.packages[`node_modules/${name}`], {
  version,
  resolved: `https://registry.npmjs.org/${name}/-/${name}-${version}.tgz`,
  integrity: `sha256-${Buffer.from(sha256, "hex").toString("base64")}`,
});
fs.writeFileSync("package.json", JSON.stringify(manifest));
fs.writeFileSync("package-lock.json", JSON.stringify(lock));
NODE
    npm ci --replace-registry-host=npmjs --ignore-scripts --no-audit --no-fund
  else
    npm ci --replace-registry-host=npmjs --no-audit --no-fund
  fi
)

bin_dir="$install_dir/node_modules/.bin"
if [[ "${RUNNER_OS:-}" == Windows ]]; then
  if command -v wslpath >/dev/null 2>&1; then
    bin_dir="$(wslpath -w "$bin_dir")"
  else
    bin_dir="$(cygpath -w "$bin_dir")"
  fi
fi
printf '%s\n' "$bin_dir" >> "${GITHUB_PATH:?}"
