#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

if [[ "$#" -ne 1 || ! "$1" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Usage: $0 VERSION (stable Copilot CLI version)" >&2
  exit 1
fi

tag="v${1#v}"
curl --disable --proto '=https' --fail --silent --show-error \
  "https://api.github.com/repos/github/copilot-cli/releases/tags/$tag" |
  jq -er --arg tag "$tag" '
    select(.tag_name == $tag and .draft == false and .prerelease == false) |
    [.assets[] | select(.name == "SHA256SUMS.txt")] |
    select(length == 1 and .[0].state == "uploaded") |
    .[0].digest |
    select(type == "string" and test("^sha256:[0-9a-f]{64}$")) |
    ltrimstr("sha256:")
  '
