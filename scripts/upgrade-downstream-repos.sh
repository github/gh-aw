#!/usr/bin/env bash
set -euo pipefail

: "${GH_TOKEN:?Export GH_TOKEN with your operator token before running this target.}"
for tool in gh git jq; do
  command -v "$tool" >/dev/null || { echo "Required command not found: $tool" >&2; exit 1; }
done

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT
work_dir=$(cd "$work_dir" && pwd -P)
upstream=github/gh-aw
repos=(
  githubnext/gh-aw-test
  githubnext/gh-aw-security
  githubnext/gh-aw-wizard
  githubnext/gh-aw-workshop
  githubnext/repotown
  githubnext/cracktro
  githubnext/gh-cao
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

tag=$(gh api --paginate --slurp "repos/$upstream/releases?per_page=100" |
  jq -r '[.[][] | select(.draft == false and .prerelease == true and .published_at != null)] | max_by(.published_at) | .tag_name') || {
  echo "Could not resolve the newest published $upstream prerelease." >&2
  exit 1
}
if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.+-]+)?$ ]]; then
  echo "No valid published $upstream prerelease tag found." >&2
  exit 1
fi
# The release is public. Keep the operator token out of the installer's curl
# arguments, and isolate installation without changing HOME for the upgrades.
install_home="$work_dir/home"
mkdir "$install_home"
HOME="$install_home" GH_TOKEN= INPUT_VERSION= GITHUB_OUTPUT= bash "$script_dir/../install-gh-aw.sh" "$tag"
binary="$install_home/.local/share/gh/extensions/gh-aw/gh-aw"
if [[ ! -f "$binary" ]]; then
  binary="$binary.exe"
fi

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
