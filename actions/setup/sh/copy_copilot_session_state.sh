#!/usr/bin/env bash
set +o histexpand

# Copy Copilot session state to the agent logs folder for artifact collection.
# Direct-mode durable runs use their capture baseline to select the exact
# session from HOME; never copy unrelated historical sessions.
#
# Copilot CLI writes session data inside UUID-named subdirectories:
#   <session-state-dir>/<session-uuid>/events.jsonl
#   <session-state-dir>/<session-uuid>/session.db
#   <session-state-dir>/<session-uuid>/plan.md
#   <session-state-dir>/<session-uuid>/checkpoints/
#   <session-state-dir>/<session-uuid>/files/
#
# Both the source and destination trees are writable by the agent, while this
# script runs on the host with write access to trusted action files. Never
# follow symlinks: reject symlinked path components and destination entries,
# and publish each copy by renaming a freshly created staging file.

set -euo pipefail

SESSION_STATE_DIR="${GH_AW_COPILOT_SESSION_STATE_DIR:-/tmp/gh-aw/sandbox/agent/session-state}"
SESSION_ID_FILE="${GH_AW_COPILOT_SESSION_ID_FILE:-/tmp/gh-aw/sandbox/agent/durable-sessions/copilot/capture-offset.json}"
LOGS_DIR="${GH_AW_COPILOT_SESSION_LOGS_DIR:-/tmp/gh-aw/sandbox/agent/logs/copilot-session-state}"

is_redactable_file() {
  case "$1" in
    *.txt|*.json|*.log|*.md|*.mdx|*.yml|*.jsonl|*.patch) return 0 ;;
    *) return 1 ;;
  esac
}

has_redactable_files() {
  local file
  while IFS= read -r -d '' file; do
    if is_redactable_file "$file"; then
      return 0
    fi
  done < <(find -P "$1" -type f -print0)
  return 1
}

path_has_symlink_component() {
  local path="$1"
  case "$path" in
    /*) ;;
    *) path="$PWD/$path" ;;
  esac
  while [ "$path" != "/" ] && [[ "$path" == */ ]]; do
    path="${path%/}"
  done
  while [ "$path" != "/" ]; do
    if [ -L "$path" ]; then return 0; fi
    path="$(dirname "$path")"
  done
  return 1
}

# Creates each missing component with plain mkdir so that a symlinked or
# non-directory component fails closed instead of redirecting the copy.
ensure_directory_path_without_symlinks() {
  local path="$1"
  local current_path
  local component
  local -a components

  if [[ "$path" = /* ]]; then
    current_path="/"
  else
    current_path="$(pwd -P)"
  fi

  IFS='/' read -r -d '' -a components < <(printf '%s\0' "$path")
  for component in "${components[@]}"; do
    case "$component" in
      ""|.) continue ;;
      ..)
        echo "::error::Refusing to use a path with a parent directory component: $path"
        return 1
        ;;
    esac

    if [[ "$current_path" = "/" ]]; then
      current_path="/$component"
    else
      current_path="$current_path/$component"
    fi
    if [[ -L "$current_path" ]]; then
      echo "::error::Refusing to use a path with a symlinked component: $current_path"
      return 1
    fi
    if [[ -e "$current_path" ]]; then
      if [[ ! -d "$current_path" ]]; then
        echo "::error::Session state path component is not a directory: $current_path"
        return 1
      fi
    else
      if ! mkdir -- "$current_path"; then
        echo "::error::Failed to create session state path component: $current_path"
        return 1
      fi
      if [[ -L "$current_path" || ! -d "$current_path" ]]; then
        echo "::error::Session state path component is not a real directory: $current_path"
        return 1
      fi
    fi
  done
}

STAGED_FILE=""
cleanup_staged_file() {
  if [ -n "$STAGED_FILE" ]; then
    rm -f -- "$STAGED_FILE"
  fi
}
trap cleanup_staged_file EXIT

copy_session_file() {
  local source_file="$1"
  local destination_dir="$2"
  local destination_file="$destination_dir/${source_file##*/}"

  if [ -L "$source_file" ] || [ ! -f "$source_file" ]; then
    echo "::warning::Skipping non-regular session state file: $source_file"
    return 0
  fi
  if ! ensure_directory_path_without_symlinks "$destination_dir"; then
    return 1
  fi
  if [ -L "$destination_file" ] || { [ -e "$destination_file" ] && [ ! -f "$destination_file" ]; }; then
    echo "::error::Refusing to replace a symlinked or non-regular session state destination: $destination_file"
    return 1
  fi
  STAGED_FILE="$(mktemp "$destination_dir/.gh-aw-session-state.XXXXXX")"
  cp -- "$source_file" "$STAGED_FILE"
  if [ -L "$destination_file" ] || [ -d "$destination_file" ]; then
    echo "::error::Refusing to replace a symlinked or non-regular session state destination: $destination_file"
    return 1
  fi
  mv -f -- "$STAGED_FILE" "$destination_file"
  STAGED_FILE=""
}

SESSION_ID=""
if [ -f "$SESSION_ID_FILE" ] && [ -n "${GITHUB_RUN_ID:-}" ]; then
  SESSION_ID="$(node -e 'const fs = require("node:fs"); const state = JSON.parse(fs.readFileSync(process.argv[1], "utf8")); if (state.runId === process.env.GITHUB_RUN_ID && state.runAttempt === (process.env.GITHUB_RUN_ATTEMPT || "1") && typeof state.id === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(state.id)) process.stdout.write(state.id);' "$SESSION_ID_FILE" 2>/dev/null || true)"
fi

SOURCE_DIR=""
if [ -n "$SESSION_ID" ]; then
  COPILOT_HOME="${COPILOT_HOME:-$HOME/.copilot}"
  for candidate in "$SESSION_STATE_DIR" "$COPILOT_HOME/session-state"; do
    if path_has_symlink_component "$candidate/$SESSION_ID"; then
      echo "::warning::Skipping symlinked Copilot session state path: $candidate/$SESSION_ID"
      continue
    fi
    if [ -d "$candidate/$SESSION_ID" ] && has_redactable_files "$candidate/$SESSION_ID"; then
      SOURCE_DIR="$candidate"
      break
    fi
  done
elif path_has_symlink_component "$SESSION_STATE_DIR"; then
  echo "::warning::Skipping symlinked Copilot session state path: $SESSION_STATE_DIR"
elif [ -d "$SESSION_STATE_DIR" ] && has_redactable_files "$SESSION_STATE_DIR"; then
  SOURCE_DIR="$SESSION_STATE_DIR"
fi

if [ -z "$SOURCE_DIR" ]; then
  echo "::warning::No Copilot session state files found in $SESSION_STATE_DIR"
  exit 0
fi

echo "Copying Copilot session state from $SOURCE_DIR to $LOGS_DIR"
if ! ensure_directory_path_without_symlinks "$LOGS_DIR"; then
  echo "::error::Copilot session state logs directory is not a real directory: $LOGS_DIR"
  exit 1
fi
if [ -n "$SESSION_ID" ]; then
  files_dir="$SOURCE_DIR/$SESSION_ID"
else
  files_dir="$SOURCE_DIR"
fi
while IFS= read -r -d '' file; do
  if ! is_redactable_file "$file"; then
    continue
  fi
  relative_path="${file#"$SOURCE_DIR"/}"
  if [[ "$relative_path" == */* ]]; then
    destination_dir="$LOGS_DIR/${relative_path%/*}"
  else
    destination_dir="$LOGS_DIR"
  fi
  if ! copy_session_file "$file" "$destination_dir"; then
    echo "::error::Aborting Copilot session state copy"
    exit 1
  fi
done < <(find -P "$files_dir" -type f -print0)
echo "Session state directory copied successfully"
