#!/bin/bash
# sanitize_cache_memory_git_config.sh
# Shared helper sourced by the cache-memory git scripts.
#
# Cache-memory git metadata is restored from previous runs and is writable by
# the agent, so every repository-local git setting is untrusted. Instead of
# removing known-dangerous keys, rebuild the local config from a small allowlist
# of inert repository settings and drop files that redirect or extend the
# config git reads.

# shellcheck source=actions/setup/sh/safe_git.sh
source "$(dirname "${BASH_SOURCE[0]}")/safe_git.sh"

# remove_gitfile_metadata [repo_root]
# A .git file ("gitdir: <path>") points git at metadata outside the checks in
# these scripts. Remove it so the repository is treated as missing. Symlinked
# .git entries are handled separately by each caller.
remove_gitfile_metadata() {
  local git_path="${1:-.}/.git"
  if [ ! -L "$git_path" ] && [ -e "$git_path" ] && [ ! -d "$git_path" ]; then
    echo "WARNING: Removing cache-memory .git file that redirects git metadata"
    rm -f "$git_path"
  fi
}

# cache_memory_git <repo_root> <command> [args...]
# Runs safe_local_git against <repo_root>/.git with an explicit work tree so
# git never discovers a different repository (for example a parent directory)
# when the cache metadata is missing or invalid.
cache_memory_git() {
  local repo_root="$1"
  shift
  if [ "${1:-}" = "init" ]; then
    safe_local_git -C "$repo_root" "$@"
  else
    safe_local_git --git-dir="$repo_root/.git" --work-tree="$repo_root" "$@"
  fi
}

CACHE_MEMORY_GIT_CONFIG_ALLOWLIST='^(core\.(repositoryformatversion|filemode|logallrefupdates|ignorecase|precomposeunicode|symlinks)|extensions\.(objectformat|refstorage)|user\.(name|email))$'

# sanitize_cache_memory_git_config [repo_root]
# Rebuilds <repo_root>/.git/config keeping only allowlisted keys. Callers must
# reject symlinked git metadata before calling this function.
sanitize_cache_memory_git_config() {
  local repo_root="${1:-.}"
  local git_dir="$repo_root/.git"
  local config_file="$git_dir/config"
  local sanitized_file
  local entry key value

  if [ ! -d "$git_dir" ] || [ -L "$git_dir" ]; then
    return 0
  fi

  # These files make git read configuration from outside .git/config.
  rm -f "$git_dir/commondir" "$git_dir/config.worktree"

  sanitized_file="$(mktemp "$git_dir/config.sanitized.XXXXXX")"
  if [ -f "$config_file" ] && [ ! -L "$config_file" ]; then
    while IFS= read -r -d '' entry; do
      key="${entry%%$'\n'*}"
      if [[ "$entry" == *$'\n'* ]]; then
        value="${entry#*$'\n'}"
      else
        value="true"
      fi
      if [[ "$key" =~ $CACHE_MEMORY_GIT_CONFIG_ALLOWLIST ]]; then
        safe_local_git config --file "$sanitized_file" --add "$key" "$value"
      fi
    done < <(safe_local_git config --file "$config_file" --no-includes --list -z 2>/dev/null || true)
  fi
  safe_local_git config --file "$sanitized_file" core.bare false
  chmod 0644 "$sanitized_file"
  mv -f "$sanitized_file" "$config_file"
}
