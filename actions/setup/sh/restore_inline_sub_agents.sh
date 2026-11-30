#!/usr/bin/env bash
set +o histexpand

#
# restore_inline_sub_agents.sh - Copy inline sub-agent files from the activation
#                                 artifact into the workspace so the engine CLI
#                                 can discover them.
#
# During the activation job, `interpolate_prompt.cjs` extracts `## agent: \`name\``
# sections from the workflow markdown (after runtime-import macros are resolved)
# and writes them to /tmp/gh-aw/<GH_AW_SUB_AGENT_DIR>/. Those files are then
# uploaded as part of the activation artifact.
#
# This script copies those files from the downloaded artifact path into the
# workspace so the engine CLI (Copilot, Claude, etc.) can pick them up.
#
# Environment variables:
#   GH_AW_SUB_AGENT_DIR  - path relative to /tmp/gh-aw/ and to GITHUB_WORKSPACE/
#                          where sub-agent files live (e.g. ".agents/agents")
#   GH_AW_SUB_AGENT_EXT  - filename extension for sub-agent files (e.g. ".agent.md")
#
# Exit codes:
#   0 - Success (even when there are no sub-agent files to copy)

set -euo pipefail

SRC="/tmp/gh-aw/${GH_AW_SUB_AGENT_DIR}"
DST="${GITHUB_WORKSPACE}/${GH_AW_SUB_AGENT_DIR}"

echo "[restore-sub-agents] source: $SRC"

if [ -d "$SRC" ]; then
  count=$(ls "$SRC"/*"${GH_AW_SUB_AGENT_EXT}" 2>/dev/null | wc -l || echo 0)
  echo "[restore-sub-agents] found $count *${GH_AW_SUB_AGENT_EXT} file(s) in source"
  ls -la "$SRC"/*"${GH_AW_SUB_AGENT_EXT}" 2>/dev/null || echo "[restore-sub-agents] no *${GH_AW_SUB_AGENT_EXT} files in source"
  mkdir -p "$DST"
  exclude=""
  prefix=""
  if [ "$(git -C "$GITHUB_WORKSPACE" rev-parse --is-inside-work-tree 2>/dev/null || true)" = "true" ]; then
    exclude=$(git -C "$GITHUB_WORKSPACE" rev-parse --git-path info/exclude)
    case "$exclude" in
      /*) ;;
      *) exclude="${GITHUB_WORKSPACE}/${exclude}" ;;
    esac
    prefix=$(git -C "$GITHUB_WORKSPACE" rev-parse --show-prefix)
    mkdir -p "$(dirname "$exclude")"
  fi
  for file in "$SRC/"*"${GH_AW_SUB_AGENT_EXT}"; do
    [ -e "$file" ] || [ -L "$file" ] || continue
    path="${prefix}${GH_AW_SUB_AGENT_DIR}/${file##*/}"
    if [ -n "$exclude" ] && [[ "$path" == *$'\n'* ]]; then
      echo "[restore-sub-agents] cannot ignore a path containing a newline" >&2
      exit 1
    fi
    if cp -- "$file" "$DST/"; then
      if [ -n "$exclude" ]; then
        pattern="/${path//\\/\\\\}"
        pattern="${pattern//\*/\\*}"
        pattern="${pattern//\?/\\?}"
        pattern="${pattern//\[/\\[}"
        pattern="${pattern// /\\ }"
        if ! grep -Fxq -- "$pattern" "$exclude" 2>/dev/null; then
          printf '\n%s\n' "$pattern" >> "$exclude"
        fi
      fi
    else
      echo "[restore-sub-agents] cp failed for $file"
    fi
  done
  echo "[restore-sub-agents] destination ($DST) after copy:"
  ls -la "$DST" 2>/dev/null || echo "[restore-sub-agents] destination directory is empty or missing"
else
  echo "[restore-sub-agents] source directory not found — no inline sub-agents to restore"
fi
