#!/usr/bin/env bash
# Read-only data pull for the cracktro "Token efficiency is security" slide (tes- measured cards).
# Sums logged AI Credits of gh-aw's Auto-Triage Issues over two windows with `gh aw logs` usage, and counts
# OpenAI secret references and api.openai.com in its compiled lock file before and after the routing change.
# Prints one JSON object on stdout.
# Usage: token-efficiency-is-security.sh
# Env: GH_AW (logs command, default "gh aw"), REPO (default: the current repository, see repo.sh), OUT (cache dir; default fresh mktemp),
#      MERGE (switch time, default 2026-11-02T21:25:41Z), COMMIT (switch merge commit),
#      AFTER_START / AFTER_END (steady-state window, default 2026-11-10 / 2026-11-17, end exclusive).
set -euo pipefail
GH_AW="${GH_AW:-gh aw}"
. "$(dirname "${BASH_SOURCE[0]}")/../../../../.github/skills/cracktro/refresh/repo.sh" # REPO from context (env, gh, origin)
WF="${WF:-auto-triage-issues}"
MERGE="${MERGE:-2026-11-02T21:25:41Z}"
COMMIT="${COMMIT:-e389756c6e283f6948e19c8c1c870d019dc9016f}"
AFTER_START="${AFTER_START:-2026-11-10}"
AFTER_END="${AFTER_END:-2026-11-17}"
OUT="${OUT:-$(mktemp -d "${TMPDIR:-/tmp}/tes.XXXXXX")}"
mkdir -p "$OUT"
echo "cache: $OUT" >&2

shift_days() { # iso-time days -> iso-time (BSD or GNU date)
  date -u -j -v"$2"d -f %Y-%m-%dT%H:%M:%SZ "$1" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d "$1 $2 days" +%Y-%m-%dT%H:%M:%SZ
}
BEFORE_START="$(shift_days "$MERGE" -7)"
BEFORE_END_DAY="$(shift_days "$MERGE" +1)"

pull() { # start-date end-date name
  $GH_AW logs "$WF" -r "$REPO" --start-date "$1" --end-date "$2" -c 1000 -o "$OUT/$3" --format jsonl > "$OUT/$3.jsonl"
}
pull "${BEFORE_START:0:10}" "${BEFORE_END_DAY:0:10}" before
pull "$AFTER_START" "$AFTER_END" after

window() { # file from to (ISO, end exclusive)
  grep '"type":"run"' "$1" | jq -s --arg a "$2" --arg b "$3" '
    map(.run) | unique_by(.run_id) | map(select(.created_at >= $a and .created_at < $b)) |
    { runs: length, without_usage: map(select(.aic_coverage != "available")) | length,
      aic: (map(.aic // 0) | add // 0 | . * 10 | round / 10),
      models: (group_by(.model) | map({ (.[0].model // "none"): length }) | add) }'
}

lock() { # ref
  local f
  f="$(git show "$1:.github/workflows/$WF.lock.yml")"
  jq -n --argjson o "$(grep -o 'secrets\.OPENAI_API_KEY' <<<"$f" | wc -l)" \
    --argjson c "$(grep -o 'secrets\.CODEX_API_KEY' <<<"$f" | wc -l)" \
    --argjson h "$(grep -c 'api\.openai\.com' <<<"$f" || true)" \
    '{ openai_api_key: $o, codex_api_key: $c, api_openai_com_lines: $h }'
}

jq -n --arg snap "$(date -u +%F)" --arg merge "$MERGE" \
  --argjson before "$(window "$OUT/before.jsonl" "$BEFORE_START" "$MERGE")" \
  --argjson after "$(window "$OUT/after.jsonl" "$AFTER_START" "$AFTER_END")" \
  --argjson lock_before "$(lock "$COMMIT^")" \
  --argjson lock_after "$(lock origin/main)" \
  '{ snapshot: $snap, switch: $merge, before: $before, after: $after, lock_before: $lock_before, lock_main: $lock_after }'
