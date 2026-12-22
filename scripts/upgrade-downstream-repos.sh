#!/usr/bin/env bash
set -euo pipefail

case "${RECOVER_FAILED_UPGRADES:-0}" in
  0|1) ;;
  *) echo 'RECOVER_FAILED_UPGRADES must be 0 or 1.' >&2; exit 1 ;;
esac
recover_failed=${RECOVER_FAILED_UPGRADES:-0}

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
if [[ "$recover_failed" == 1 ]] && ! gh agent-task create --help >/dev/null; then
  echo 'Recovery requires a GitHub CLI with gh agent-task create support.' >&2
  exit 1
fi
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

compilation_failed() {
  # Only recover when the terminal error is fully accounted for by compile warnings.
  jq -es --arg repo "$1" '
    [.[] | select(.schema_version == 1 and .command == "upgrade" and .repository == $repo)] as $events
    | [$events[] | select(.event == "warning" and .kind == "compilation") | .error] as $errors
    | ([$events[] | select(.event == "repository_completed" or .event == "command_completed")] | last) as $result
    | ($errors | length) > 0
      and ($result.status == "failed" or $result.status == "error")
      and all($events[]; .event != "pull_request")
      and (($result.error | gsub("failed to (recompile after container pin update|compile workflows): "; "")) == ($errors | join("\n")))
  ' "$work_dir/upgrade.jsonl" >/dev/null
}

publish_recovery() (
  local repo=$1 base branch pr changes
  cd ".github/aw/updates/${repo//\//__}" || exit 1
  changes=$(git status --porcelain) || exit 1
  if [[ -z "$changes" ]]; then
    echo "No partial changes to publish for $repo." >&2
    exit 1
  fi
  base=$(git symbolic-ref --short HEAD) || exit 1
  branch="upgrade-agentic-workflows-recovery-${work_dir##*.}"
  git switch -c "$branch" &&
    git add -A &&
    git commit -m "chore: prepare gh-aw $tag upgrade for repair" \
      -m 'Co-authored-by: Copilot App <223556219+Copilot@users.noreply.github.com>' &&
    git push origin "HEAD:refs/heads/$branch" || exit 1
  pr=$(gh pr create --repo "$repo" --base "$base" --head "$branch" --draft \
    --title "Draft: upgrade agentic workflows to $tag" \
    --body "The upgrade to gh-aw $tag did not compile. This draft preserves the partial upgrade for repair; do not merge it until the workflows compile with $tag.") || exit 1
  echo "Created recovery draft: $pr"
  gh agent-task create --repo "$repo" --base "$branch" \
    "Repair the workflow compilation failures in $pr. Use the exact gh-aw release $tag with checksum verification, reproduce the compilation errors, fix the workflow sources, and regenerate locks. Verify all workflows compile with $tag. Preserve existing behavior and security controls; do not dispatch workflows, weaken validation, or merge the draft."
)

# Remote upgrade places its working clones under the current Git root.
git init -q "$work_dir/rollout"
(
  cd "$work_dir/rollout"
  # Older prereleases silently keep only the last --repo, so check before dispatch.
  upgrade_help=$("$binary" upgrade --help 2>&1)
  batch_repo_flag='--repo[[:blank:]]+(strings|stringArray)([[:blank:]]|$)'
  if [[ "$upgrade_help" =~ $batch_repo_flag ]]; then
    args=(upgrade --skip-extension-upgrade --yes --create-pull-request --auto-merge --jsonl)
    for repo in "${repos[@]}"; do args+=(--repo "$repo"); done
    if [[ "$recover_failed" == 0 ]]; then
      "$binary" "${args[@]}"
      exit
    fi
    status=0
    "$binary" "${args[@]}" | tee "$work_dir/upgrade.jsonl" || status=$?
    if (( status != 0 )); then
      for repo in "${repos[@]}"; do
        if compilation_failed "$repo" && ! publish_recovery "$repo"; then
          echo "Could not complete recovery for $repo; any branch or draft already created was left in place." >&2
        fi
      done
    fi
    exit "$status"
  fi

  echo "gh-aw $tag does not support repeatable --repo; using one invocation per repository." >&2
  failed=()
  for repo in "${repos[@]}"; do
    echo "Upgrading $repo with $tag"
    args=(upgrade --repo "$repo" --skip-extension-upgrade --yes --create-pull-request --auto-merge)
    if [[ "$recover_failed" == 1 ]]; then
      if "$binary" "${args[@]}" --jsonl >"$work_dir/upgrade.jsonl"; then
        continue
      fi
      if compilation_failed "$repo" && ! publish_recovery "$repo"; then
        echo "Could not complete recovery for $repo; any branch or draft already created was left in place." >&2
      fi
    elif "$binary" "${args[@]}"; then
      continue
    fi
    echo "Upgrade failed for $repo." >&2
    failed+=("$repo")
  done
  if (( ${#failed[@]} > 0 )); then
    printf 'Upgrade failed for: %s\n' "${failed[*]}" >&2
    exit 1
  fi
)
