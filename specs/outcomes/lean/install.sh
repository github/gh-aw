#!/usr/bin/env bash
set -euo pipefail

# Reviewed publisher asset 303975753, leanprover/lean4 v4.24.0.
if [ "$#" -ne 1 ] || [[ "$1" != /* ]] || [ "$1" = / ]; then
  echo "Usage: bash install.sh ABSOLUTE_FRESH_DIRECTORY" >&2
  exit 1
fi
destination="${1%/}"
if [ "$(uname -s)" != Linux ] || [ "$(uname -m)" != x86_64 ]; then
  echo "The reviewed Lean bundle supports Linux x64 only" >&2
  exit 1
fi
if [ -e "$destination" ] || [ -L "$destination" ]; then
  echo "Refusing to reuse an existing Lean installation destination" >&2
  exit 1
fi
mkdir -p "$(dirname "$destination")"
staging=$(mktemp -d "${destination}.install.XXXXXX")
trap 'rm -rf "$staging"' EXIT
curl --fail --location --silent --show-error \
  --proto '=https' --proto-redir '=https' \
  --retry 2 --connect-timeout 10 --max-time 300 \
  --output "$staging/lean.zip" \
  https://github.com/leanprover/lean4/releases/download/v4.24.0/lean-4.24.0-linux.zip
printf '%s  %s\n' \
  8f2ce2aa6de5ede5847a3e9517a930ede3d6954444f44535155da3250ac7f2fc \
  "$staging/lean.zip" | sha256sum --check --strict
unzip -q "$staging/lean.zip" -d "$staging"
"$staging/lean-4.24.0-linux/bin/lean" --version | grep -F 'version 4.24.0'
mv -T "$staging/lean-4.24.0-linux" "$destination"
printf 'Installed Lean 4.24.0: %s/bin/lean\n' "$destination"
