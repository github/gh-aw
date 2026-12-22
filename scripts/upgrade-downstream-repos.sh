#!/usr/bin/env bash
set -euo pipefail

: "${GH_TOKEN:?Export GH_TOKEN with your operator token before running this target.}"
for tool in gh git jq; do
  command -v "$tool" >/dev/null || { echo "Required command not found: $tool" >&2; exit 1; }
done
if command -v sha256sum >/dev/null; then
  checksum=(sha256sum)
elif command -v shasum >/dev/null; then
  checksum=(shasum -a 256)
else
  echo 'sha256sum or shasum is required to verify the release binary.' >&2
  exit 1
fi

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  FreeBSD) os=freebsd ;;
  *) echo "Unsupported operating system: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT
work_dir=$(cd "$work_dir" && pwd -P)
upstream=github/gh-aw
repos=(
  githubnext/gh-aw-test
  githubnext-m/gh-aw-wizard
  githubnext/gh-aw-workshop
  githubnext/repotown
  githubnext/cracktro
)

# Use an isolated gh configuration and pass the token to Git via gh, not via URLs or disk.
export GH_CONFIG_DIR="$work_dir/gh-config" GH_HOST=github.com GH_PROMPT_DISABLED=1 GIT_TERMINAL_PROMPT=0
unset GH_REPO
mkdir "$GH_CONFIG_DIR"
git_config_count=${GIT_CONFIG_COUNT:-0}
if [[ ! "$git_config_count" =~ ^[0-9]{1,9}$ ]]; then
  echo 'Invalid GIT_CONFIG_COUNT.' >&2
  exit 1
fi
git_config_count=$((10#$git_config_count))
export "GIT_CONFIG_KEY_$git_config_count=credential.https://github.com.helper" "GIT_CONFIG_VALUE_$git_config_count="
((git_config_count += 1))
export "GIT_CONFIG_KEY_$git_config_count=credential.https://github.com.helper" "GIT_CONFIG_VALUE_$git_config_count=!gh auth git-credential"
export GIT_CONFIG_COUNT=$((git_config_count + 1))

asset="$os-$arch"
release=$(gh api --paginate --slurp "repos/$upstream/releases?per_page=100" |
  jq -er --arg asset "$asset" '
    [.[][] | select(.draft == false and .published_at != null)] | max_by(.published_at) |
    [.tag_name, (.assets // [] | map(select(.name == $asset)) | .[0].digest)] | @tsv
  ') || {
  echo "Could not resolve the newest published $upstream release." >&2
  exit 1
}
IFS=$'\t' read -r tag digest <<<"$release"
if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.+-]+)?$ ]]; then
  echo "No valid published $upstream release tag found." >&2
  exit 1
fi
if [[ ! "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
  echo "No valid SHA-256 digest for $upstream $tag asset $asset." >&2
  exit 1
fi

echo "Downloading $upstream $tag ($asset)"
binary="$work_dir/gh-aw"
gh release download "$tag" --repo "$upstream" --pattern "$asset" --output "$binary"
actual=$("${checksum[@]}" <"$binary")
if [[ "sha256:${actual%% *}" != "$digest" ]]; then
  echo "SHA-256 mismatch for $upstream $tag asset $asset; refusing to run it." >&2
  exit 1
fi
chmod +x "$binary"

# Remote upgrade places its working clones under the current Git root.
git init -q "$work_dir/rollout"
(
  cd "$work_dir/rollout"
  for repo in "${repos[@]}"; do
    echo "Upgrading $repo with $tag"
    "$binary" upgrade --repo "$repo" --skip-extension-upgrade --yes --create-pull-request --auto-merge || {
      echo "Upgrade failed for $repo; stopping the rollout without rolling back earlier upgrades." >&2
      exit 1
    }
  done
)
