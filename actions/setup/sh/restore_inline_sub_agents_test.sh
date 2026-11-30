#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="${SCRIPT_DIR}/restore_inline_sub_agents.sh"
WORKSPACE="$(mktemp -d)"
mkdir -p /tmp/gh-aw
SOURCE="$(mktemp -d /tmp/gh-aw/restore-test.XXXXXX)"
trap 'rm -rf -- "$WORKSPACE" "$SOURCE"' EXIT

SUB_AGENT_DIR="${SOURCE#/tmp/gh-aw/}/agents"
mkdir -p "$SOURCE/agents"
printf 'reviewer\n' > "$SOURCE/agents/reviewer.agent.md"
printf 'special\n' > "$SOURCE/agents/a [*] agent.agent.md"
printf 'not an agent\n' > "$SOURCE/agents/other.txt"

run_restore() {
  GITHUB_WORKSPACE="$1" GH_AW_SUB_AGENT_DIR="$SUB_AGENT_DIR" GH_AW_SUB_AGENT_EXT=".agent.md" \
    bash "$SCRIPT" >/dev/null
}

REPO="$WORKSPACE/repo"
mkdir -p "$REPO"
git -C "$REPO" init -q
mkdir -p "$REPO/subdir"
rm -f "$(git -C "$REPO" rev-parse --git-path info/exclude | sed "s|^|$REPO/|")"
run_restore "$REPO/subdir"
EXCLUDE="$(git -C "$REPO/subdir" rev-parse --git-path info/exclude)"
case "$EXCLUDE" in /*) ;; *) EXCLUDE="$REPO/subdir/$EXCLUDE" ;; esac
test -f "$REPO/subdir/$SUB_AGENT_DIR/reviewer.agent.md"
test -f "$REPO/subdir/$SUB_AGENT_DIR/a [*] agent.agent.md"
test ! -e "$REPO/subdir/$SUB_AGENT_DIR/other.txt"
git -C "$REPO" check-ignore -q -- "subdir/$SUB_AGENT_DIR/reviewer.agent.md"
git -C "$REPO" check-ignore -q -- "subdir/$SUB_AGENT_DIR/a [*] agent.agent.md"
printf 'other\n' > "$REPO/subdir/$SUB_AGENT_DIR/a x agent.agent.md"
if git -C "$REPO" check-ignore -q -- "subdir/$SUB_AGENT_DIR/a x agent.agent.md"; then
  echo "Ignore pattern matched a different file" >&2
  exit 1
fi
test "$(git -C "$REPO" ls-files --others --exclude-standard)" = "subdir/$SUB_AGENT_DIR/a x agent.agent.md"
cp "$EXCLUDE" "$WORKSPACE/exclude-before"
run_restore "$REPO/subdir"
cmp "$WORKSPACE/exclude-before" "$EXCLUDE"

PLAIN="$WORKSPACE/plain"
mkdir -p "$PLAIN"
run_restore "$PLAIN"
test -f "$PLAIN/$SUB_AGENT_DIR/reviewer.agent.md"

git -C "$REPO" -c user.name=Test -c user.email=test@example.com commit --allow-empty -qm initial
cp "$EXCLUDE" "$WORKSPACE/exclude-before-worktree"
git -C "$REPO" worktree add -q "$WORKSPACE/linked"
run_restore "$WORKSPACE/linked"
test -f "$WORKSPACE/linked/$SUB_AGENT_DIR/reviewer.agent.md"
cmp "$WORKSPACE/exclude-before-worktree" "$EXCLUDE"
if git -C "$WORKSPACE/linked" check-ignore -q -- "$SUB_AGENT_DIR/reviewer.agent.md"; then
  echo "Restoring in a linked worktree modified the shared exclude file" >&2
  exit 1
fi
test -n "$(git -C "$WORKSPACE/linked" status --short)"

echo "Inline sub-agent restoration tests passed"
