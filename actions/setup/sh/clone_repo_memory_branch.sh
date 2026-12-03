#!/usr/bin/env bash
set +o histexpand

# Clone repo-memory branch script
# Clones a repo-memory branch or creates an orphan branch if it doesn't exist
#
# Required environment variables:
#   GH_TOKEN: GitHub token for authentication
#   BRANCH_NAME: Name of the branch to clone
#   TARGET_REPO: Repository to clone from (e.g., owner/repo)
#   MEMORY_DIR: Directory to clone into
#   CREATE_ORPHAN: Whether to create orphan branch if it doesn't exist (true/false)
#   GITHUB_SERVER_URL: GitHub server URL (e.g., https://github.com or https://ghe.company.com)

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/safe_git.sh
source "${SCRIPT_DIR}/safe_git.sh"

scrub_git_config_entries() {
  local key_prefix="$1"
  while IFS= read -r key_name; do
    [ -n "$key_name" ] || continue
    safe_local_git config --unset-all "$key_name" >/dev/null 2>&1 || true
  done < <(
    safe_local_git config --local --name-only --list 2>/dev/null \
      | grep -E -i "^${key_prefix}\\." \
      | sort -u
  )
}

has_symlinked_git_metadata() {
  local repo_root="$1"
  local path
  for path in "$repo_root/.git" "$repo_root/.git/config" "$repo_root/.git/info" "$repo_root/.git/hooks"; do
    if [ -L "$path" ]; then
      return 0
    fi
  done
  return 1
}

harden_repo_memory_git_state() {
  local repo_root="$1"
  local safe_origin_url="$2"

  if [ ! -d "$repo_root/.git" ] && [ ! -L "$repo_root/.git" ]; then
    return 0
  fi

  if [ -d "$repo_root/.git/hooks" ]; then
    find "$repo_root/.git/hooks" -mindepth 1 -maxdepth 1 \( -type f -o -type l \) ! -name '*.sample' -delete
  fi
  mkdir -p "$repo_root/.git/info"
  rm -f "$repo_root/.git/info/exclude" "$repo_root/.git/info/attributes" "$repo_root/.git/info/grafts" "$repo_root/.git/info/sparse-checkout"

  safe_local_git -C "$repo_root" config --unset-all core.attributesFile >/dev/null 2>&1 || true
  safe_local_git -C "$repo_root" config --unset-all core.fsmonitor >/dev/null 2>&1 || true
  safe_local_git -C "$repo_root" config --unset-all core.sshCommand >/dev/null 2>&1 || true
  safe_local_git -C "$repo_root" config --unset-all core.hooksPath >/dev/null 2>&1 || true
  (
    cd "$repo_root" || exit 1
    scrub_git_config_entries include
    scrub_git_config_entries includeif
    scrub_git_config_entries credential
    scrub_git_config_entries alias
    scrub_git_config_entries filter
    scrub_git_config_entries merge
  )

  safe_local_git -C "$repo_root" config user.name "github-actions[bot]"
  safe_local_git -C "$repo_root" config user.email "github-actions[bot]@users.noreply.github.com"
  safe_local_git -C "$repo_root" config core.hooksPath /dev/null
  safe_local_git -C "$repo_root" config core.fsmonitor false

  # Never leave a credential-embedded remote URL persisted in .git/config
  if [ -n "$safe_origin_url" ] && safe_local_git -C "$repo_root" remote get-url origin >/dev/null 2>&1; then
    safe_local_git -C "$repo_root" remote set-url origin "$safe_origin_url"
  fi
}

# head is the commit the agent starts from, or "empty" when the branch does not
# exist yet; push_repo_memory replays the agent's changes relative to it so rows
# saved meanwhile by other runs survive.
write_clone_output() {
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    printf 'cloned=%s\n' "$1" >> "$GITHUB_OUTPUT"
    if [ -n "${2:-}" ]; then
      printf 'head=%s\n' "$2" >> "$GITHUB_OUTPUT"
    fi
  fi
}

# Validate required environment variables
if [ -z "$GH_TOKEN" ]; then
  echo "ERROR: GH_TOKEN environment variable is required"
  exit 1
fi

if [ -z "$BRANCH_NAME" ]; then
  echo "ERROR: BRANCH_NAME environment variable is required"
  exit 1
fi

# Adaptive routing histories are written only by push_routing_history and gh aw routing reset,
# so an agent's memory must never check one out, even through a branch-name expression.
case "$BRANCH_NAME" in
  memory/adaptive-routing | memory/adaptive-routing/*)
    echo "ERROR: Branch $BRANCH_NAME is reserved for adaptive routing histories; repo-memory cannot use it"
    exit 1
    ;;
esac

if [ -z "$TARGET_REPO" ]; then
  echo "ERROR: TARGET_REPO environment variable is required"
  exit 1
fi

if [ -z "$MEMORY_DIR" ]; then
  echo "ERROR: MEMORY_DIR environment variable is required"
  exit 1
fi

if [ -z "$CREATE_ORPHAN" ]; then
  echo "ERROR: CREATE_ORPHAN environment variable is required"
  exit 1
fi

# Default to github.com if not set
if [ -z "$GITHUB_SERVER_URL" ]; then
  GITHUB_SERVER_URL="https://github.com"
fi

# Extract host from server URL (remove https:// or http:// prefix)
SERVER_HOST="${GITHUB_SERVER_URL#https://}"
SERVER_HOST="${SERVER_HOST#http://}"
SAFE_ORIGIN_URL="https://${SERVER_HOST}/${TARGET_REPO}.git"

# Authenticate via a transient HTTP extra header instead of embedding the
# token in the remote URL, so the credential is never written to .git/config.
# safe_remote_git scopes the header to SAFE_GIT_REMOTE_URL and passes it to git
# through the environment only, so it never appears in the process argument list.
SAFE_GIT_REMOTE_URL="$SAFE_ORIGIN_URL"
SAFE_GIT_REMOTE_AUTH_HEADER="Authorization: Basic $(printf 'x-access-token:%s' "$GH_TOKEN" | base64 | tr -d '\n')"

write_clone_output false

# Verify the branch before cloning so only a confirmed missing branch can
# fall back to an orphan. Authentication and transport failures must fail closed.
if safe_remote_git ls-remote --exit-code --heads "$SAFE_ORIGIN_URL" "refs/heads/$BRANCH_NAME" >/dev/null 2>&1; then
  if ! safe_remote_git clone --depth 1 --single-branch --branch "$BRANCH_NAME" "$SAFE_ORIGIN_URL" "$MEMORY_DIR" 2>/dev/null; then
    echo "ERROR: failed to clone repo-memory branch after it was confirmed to exist" >&2
    exit 1
  fi
  CLONE_SUCCEEDED=true
else
  LS_REMOTE_EXIT_CODE=$?
  if [ "$LS_REMOTE_EXIT_CODE" -ne 2 ]; then
    echo "ERROR: failed to verify repo-memory branch; refusing to create an orphan branch" >&2
    exit 1
  fi
  CLONE_SUCCEEDED=false
fi

if [ "$CLONE_SUCCEEDED" = "false" ]; then
  # The remote confirmed that the branch does not exist.
  write_clone_output false empty
  if [ "$CREATE_ORPHAN" = "true" ]; then
    echo "Branch $BRANCH_NAME does not exist, creating orphan branch"
    mkdir -p "$MEMORY_DIR"
    cd "$MEMORY_DIR"
    if has_symlinked_git_metadata "$MEMORY_DIR"; then
      echo "WARNING: Detected symlinked repo-memory git metadata; reinitializing git metadata"
      rm -rf "$MEMORY_DIR/.git"
    fi
    safe_local_git init
    safe_local_git checkout --orphan "$BRANCH_NAME"
    safe_local_git remote remove origin >/dev/null 2>&1 || true
    safe_local_git remote add origin "$SAFE_ORIGIN_URL"
    harden_repo_memory_git_state "$MEMORY_DIR" "$SAFE_ORIGIN_URL"
  else
    echo "Branch $BRANCH_NAME does not exist and create-orphan is false, skipping"
    mkdir -p "$MEMORY_DIR"
  fi
else
  # Clone succeeded
  echo "Successfully cloned $BRANCH_NAME branch"
  cd "$MEMORY_DIR"
  if has_symlinked_git_metadata "$MEMORY_DIR"; then
    echo "WARNING: Detected symlinked repo-memory git metadata; recloning branch"
    cd ..
    rm -rf "$MEMORY_DIR"
    if ! safe_remote_git clone --depth 1 --single-branch --branch "$BRANCH_NAME" "$SAFE_ORIGIN_URL" "$MEMORY_DIR" 2>/dev/null; then
      echo "ERROR: failed to re-clone repo-memory branch after symlink metadata detection" >&2
      exit 1
    fi
    cd "$MEMORY_DIR"
  fi
  safe_local_git remote remove origin >/dev/null 2>&1 || true
  safe_local_git remote add origin "$SAFE_ORIGIN_URL"
  harden_repo_memory_git_state "$MEMORY_DIR" "$SAFE_ORIGIN_URL"
  # safe_remote_git clones without a checkout; populate the work tree here so
  # no filter driver or hook can run.
  if ! safe_local_git checkout -q -f "$BRANCH_NAME" --; then
    echo "ERROR: failed to check out the cloned repo-memory branch" >&2
    exit 1
  fi
  if ! CLONED_HEAD="$(safe_local_git rev-parse --verify HEAD)" || [ -z "$CLONED_HEAD" ]; then
    echo "ERROR: failed to read the cloned repo-memory commit" >&2
    exit 1
  fi
  write_clone_output true "$CLONED_HEAD"
fi
unset SAFE_GIT_REMOTE_AUTH_HEADER SAFE_GIT_REMOTE_URL

# Ensure memory directory exists
mkdir -p "$MEMORY_DIR"
echo "Repo memory directory ready at $MEMORY_DIR"
