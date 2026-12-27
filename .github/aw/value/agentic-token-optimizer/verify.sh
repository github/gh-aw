#!/usr/bin/env bash
# Run from the owner checkout; never read its real logs or evidence.
set -euo pipefail
dir=.github/aw/value/agentic-token-optimizer
tmp=$(mktemp -d "${TMPDIR:-/tmp}/optimizer-fixtures.XXXXXXXX")
trap 'rm -f "$tmp"/{recipe,bundle,report,error}; rmdir "$tmp/logs" "$tmp"' EXIT
mkdir "$tmp/logs"
# The CLI rejects a future cutoff. Only translate the recipe's calendar for tests.
jq '.start |= sub("^2027"; "2001") | .end |= sub("^2027"; "2001")' "$dir/recipe.json" > "$tmp/recipe"

bundle() {
  jq "$1" "$dir/fixtures.json" | jq -e --slurpfile recipe "$tmp/recipe" -f "$dir/prepare.jq" > "$tmp/bundle"
}
report() {
  gh aw value agentic-token-optimizer --repo github/gh-aw --recipe "$tmp/recipe" \
    --logs-dir "$tmp/logs" --evidence "$tmp/bundle" --json > "$tmp/report"
}
check() {
  bundle "$2"
  report
  jq -e "has(\"attributed_value\") and .attributed_value == null and
    all(.evidence.changes[]; has(\"attributed_value\") and .attributed_value == null) and ($3)" \
    "$tmp/report" >/dev/null || { echo "failed: $1" >&2; exit 1; }
  echo "ok: $1"
}

check improvement '.' '(.evidence.changes | length) == 1 and .evidence.changes[0].change.value == 5'
check zero '.observations[1].slots[].cost.charges[].aic = 10' '.evidence.changes[0].change.value == 0'
check regression '.observations[1].slots[].cost.charges[].aic = 12' '.evidence.changes[0].change.value == -2'
check verified-zero-cost '.observations[1].slots[].cost |= (.requests = [] | .charges = [])' '.evidence.changes[0].change.value == 10'
check missing-outcome 'del(.observations[1])' '(.evidence.changes | length) == 0'
check partial-cost '.observations[1].slots[0].cost.coverage = "partial"' \
  '.evidence.observations[1].reason == "target_cost_incomplete" and .evidence.changes[0].change.value == null'
check missing-child-charge 'del(.observations[0].slots[0].cost.charges[1])' \
  '.evidence.observations[0].reason == "target_cost_incomplete" and .evidence.changes[0].change.value == null'
check lost-work '.observations[1].slots[0].observed = []' \
  '.evidence.observations[1].reason == "useful_work_not_preserved" and .evidence.changes[0].change.value == null'
check missing-oracle 'del(.observations[1].slots[1].observed)' \
  '.evidence.observations[1].reason == "quality_evidence_incomplete" and .evidence.changes[0].change.value == null'
check changed-population '.observations[1].slots[0] |= (.expected = ["other-case:fixed"] | .observed = .expected)' \
  '.evidence.changes[0].change.reason == "numeric_population_changed" and .evidence.changes[0].change.value == null'
check changed-context '.observations[1].context = "synthetic:different-price-basis"' \
  '.evidence.changes[0].change.reason == "measurement_context_changed" and .evidence.changes[0].change.value == null'
check late-evidence '.observations[1].observed_at = "2001-03-01T12:00:01Z"' \
  '.evidence.observations[1].reason == "evidence_after_cutoff" and .evidence.changes[0].change.value == null'
check no-implementation '.observations = [.observations[1] | del(.slots) | .eligibility = "no_implementation"]' \
  '.evidence.observations[0].reason == "no_implementation" and (.evidence.changes | length) == 0'

if bundle '.observations[1].slots[0].cost.charges[0].aic = null' 2>"$tmp/error"; then exit 1; fi
grep -q 'finite nonnegative AIC' "$tmp/error"
if bundle '.observations[1].slots[0].target_run_id = 201' 2>"$tmp/error"; then exit 1; fi
grep -q 'target run reused' "$tmp/error"
bundle '.observations[1].observed_at = "2000-01-01T00:00:00Z"'
if report 2>"$tmp/error"; then echo "native evaluator accepted reversed clocks" >&2; exit 1; fi
grep -q 'ordered event/observation clocks' "$tmp/error"
echo "ok: malformed cost, reused target run, malformed native observation"
