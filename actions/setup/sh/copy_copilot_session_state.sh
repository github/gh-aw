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
# script runs on the host with write access to trusted action files, so every
# copy goes through the symlink-safe helpers in safe_copy_lib.sh.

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

SCRIPT_DIR="$(cd -P -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=actions/setup/sh/safe_copy_lib.sh
. "$SCRIPT_DIR/safe_copy_lib.sh"

SESSION_ID=""
if [ -f "$SESSION_ID_FILE" ] && [ -n "${GITHUB_RUN_ID:-}" ]; then
  SESSION_ID="$(node -e 'const fs = require("node:fs"); const state = JSON.parse(fs.readFileSync(process.argv[1], "utf8")); if (state.runId === process.env.GITHUB_RUN_ID && state.runAttempt === (process.env.GITHUB_RUN_ATTEMPT || "1") && typeof state.id === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(state.id)) process.stdout.write(state.id);' "$SESSION_ID_FILE" 2>/dev/null || true)"
fi

SOURCE_DIR=""
if [ -n "$SESSION_ID" ]; then
  COPILOT_HOME="${COPILOT_HOME:-$HOME/.copilot}"
  for candidate in "$SESSION_STATE_DIR" "$COPILOT_HOME/session-state"; do
    if ! safe_copy_has_no_symlinks "$candidate/$SESSION_ID"; then
      echo "::warning::Skipping symlinked Copilot session state path: $candidate/$SESSION_ID"
      continue
    fi
    if [ -d "$candidate/$SESSION_ID" ] && has_redactable_files "$candidate/$SESSION_ID"; then
      SOURCE_DIR="$candidate"
      break
    fi
  done
elif ! safe_copy_has_no_symlinks "$SESSION_STATE_DIR"; then
  echo "::warning::Skipping symlinked Copilot session state path: $SESSION_STATE_DIR"
elif [ -d "$SESSION_STATE_DIR" ] && has_redactable_files "$SESSION_STATE_DIR"; then
  SOURCE_DIR="$SESSION_STATE_DIR"
fi

if [ -z "$SOURCE_DIR" ]; then
  echo "::warning::No Copilot session state files found in $SESSION_STATE_DIR"
  exit 0
fi

echo "Copying Copilot session state from $SOURCE_DIR to $LOGS_DIR"
if ! safe_copy_ensure_directory "$LOGS_DIR"; then
  echo "::error::Copilot session state logs directory is not a real directory: $LOGS_DIR"
  exit 1
fi
if [ -n "$SESSION_ID" ]; then
  files_dir="$SOURCE_DIR/$SESSION_ID"
else
  files_dir="$SOURCE_DIR"
fi
not_redactable=0
while IFS= read -r -d '' file; do
  if ! is_redactable_file "$file"; then
    not_redactable=$((not_redactable + 1))
    safe_copy_debug "skipped non-redactable file" "$file"
    continue
  fi
  relative_path="${file#"$SOURCE_DIR"/}"
  if ! safe_copy_file "$file" "$LOGS_DIR/$relative_path"; then
    safe_copy_summary "Copilot session state"
    echo "::error::Aborting Copilot session state copy"
    exit 1
  fi
done < <(find -P "$files_dir" -type f -print0)
safe_copy_summary "Copilot session state ($not_redactable non-redactable file(s) not copied)"
echo "Session state directory copied successfully"
