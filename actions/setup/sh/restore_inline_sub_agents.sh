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
  mkdir -p "$DST"
  exclude=""
  prefix=""
  if [ "$(git -C "$GITHUB_WORKSPACE" rev-parse --is-inside-work-tree 2>/dev/null || true)" = "true" ]; then
    git_dir=$(git -C "$GITHUB_WORKSPACE" rev-parse --path-format=absolute --git-dir)
    common_dir=$(git -C "$GITHUB_WORKSPACE" rev-parse --path-format=absolute --git-common-dir)
    if [ "$git_dir" = "$common_dir" ]; then
      exclude=$(git -C "$GITHUB_WORKSPACE" rev-parse --git-path info/exclude)
      case "$exclude" in
        /*) ;;
        *) exclude="${GITHUB_WORKSPACE}/${exclude}" ;;
      esac
      prefix=$(git -C "$GITHUB_WORKSPACE" rev-parse --show-prefix)
      mkdir -p "$(dirname "$exclude")"
    fi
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
else
  echo "[restore-sub-agents] source directory not found — no inline sub-agents to restore"
fi

if [ -n "${GH_AW_ROUTING_SUBAGENTS_FILE:-}" ]; then
  GH_AW_NODE_EXEC="${GH_AW_NODE_BIN:-}"
  if [ -z "$GH_AW_NODE_EXEC" ] || [ ! -x "$GH_AW_NODE_EXEC" ]; then
    GH_AW_NODE_EXEC="$(command -v node 2>/dev/null || true)"
  fi
  if [ -z "$GH_AW_NODE_EXEC" ]; then
    echo "[restore-sub-agents] node runtime missing on this runner; cannot stage routed sub-agents" >&2
    exit 127
  fi
  GH_AW_SUB_AGENT_SRC_DIR="$SRC" "$GH_AW_NODE_EXEC" "$(dirname -- "${BASH_SOURCE[0]}")/stage_routing_subagents.cjs"
fi
