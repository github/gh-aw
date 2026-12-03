#!/bin/bash
set +o histexpand

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/sanitize_cache_memory_git_config.sh
source "${SCRIPT_DIR}/sanitize_cache_memory_git_config.sh"

CACHE_DIR="${GH_AW_CACHE_DIR:-/tmp/gh-aw/cache-memory}"

# A symlinked cache root or parent could redirect the cleanup below into
# another checkout on the host.
if path_has_symlink_component "$CACHE_DIR"; then
  echo "::warning title=cache-memory git integrity::Skipping git maintenance for symlinked cache-memory path"
  exit 0
fi

remove_gitfile_metadata "$CACHE_DIR"

if [ -L "$CACHE_DIR/.git" ] || [ -n "$(find -P "$CACHE_DIR/.git" -type l -print -quit 2>/dev/null)" ]; then
  echo "::warning title=cache-memory git integrity::Skipping git maintenance for symlinked cache-memory git metadata"
  exit 0
fi

if [ -d "$CACHE_DIR/.git" ]; then
  # Agent-written git metadata is untrusted; clear command surfaces before
  # running any git command against it.
  if [ -d "$CACHE_DIR/.git/hooks" ]; then
    find "$CACHE_DIR/.git/hooks" -mindepth 1 -maxdepth 1 \( -type f -o -type l \) ! -name '*.sample' -delete
  fi
  sanitize_cache_memory_git_config "$CACHE_DIR"
  cache_memory_git "$CACHE_DIR" config core.hooksPath /dev/null >/dev/null 2>&1 || true
  cache_memory_git "$CACHE_DIR" config core.fsmonitor false >/dev/null 2>&1 || true

  if ! cache_memory_git "$CACHE_DIR" fsck --no-dangling >/dev/null 2>&1; then
    echo "::warning title=cache-memory git integrity::Detected git corruption; reseeding cache-memory git repository"
    rm -rf "$CACHE_DIR/.git" || true
    cache_memory_git "$CACHE_DIR" init >/dev/null 2>&1 || true
    cache_memory_git "$CACHE_DIR" \
      -c user.name="github-actions[bot]" \
      -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
      commit --allow-empty -m "chore(cache-memory): reseed after corruption" >/dev/null 2>&1 || true
  else
    cache_memory_git "$CACHE_DIR" gc --prune=now >/dev/null 2>&1 || true
  fi
fi
