#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 2 ]]; then
  echo "::error::Pi detector installer requires manifest and lockfile SHA-256 digests." >&2
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"

# pi_runtime.cjs resolves the SDK from this directory in the detector sandbox.
install_dir="${RUNNER_TEMP:?}/gh-aw/engine-cli/pi-detection"
mkdir -p "$install_dir"
cd "$install_dir"
for filename in package.json package-lock.json; do
  cp "$script_dir/pi-detection/$filename" "$filename"
  verify_release_digest "$filename" "$1"
  shift
done

# Do not let the repository's npm project or its lifecycle scripts influence provisioning.
npm ci --replace-registry-host=npmjs --ignore-scripts --no-audit --no-fund
if [[ ! -f node_modules/@earendil-works/pi-coding-agent/dist/index.js ]]; then
  echo "::error::The locked Pi detector project did not install the SDK entry point." >&2
  exit 1
fi
