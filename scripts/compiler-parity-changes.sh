#!/usr/bin/env bash
set -euo pipefail

# Successful schedules include no-ops. Look back at most a week, then run
# rather than guessing a baseline if history is missing or inaccessible.
api="repos/$GITHUB_REPOSITORY/actions"
runs=$(gh api "$api/workflows/compiler-parity.yml/runs?event=schedule&branch=$GITHUB_REF_NAME&status=success&per_page=7" |
    jq -r '.workflow_runs[] | [.id, .head_sha] | @tsv') || {
    echo "Schedule history unavailable; running compiler parity."
    exit 0
}

while read -r id sha; do
    [[ $id =~ ^[0-9]+$ && $sha =~ ^[0-9a-f]{40}$ ]] || break
    conclusion=$(gh api "$api/runs/$id/jobs" |
        jq -r '.jobs[].steps[] | select(.name == "Check compiler parity") | .conclusion') || break
    [[ $conclusion != skipped ]] || continue
    [[ $conclusion == success ]] || break

    if git merge-base --is-ancestor "$sha" HEAD &&
        git diff --quiet --no-renames "$sha" HEAD -- cmd/ pkg/ scripts/ Makefile go.mod go.sum \
            actions/setup/ aw.yml .github/workflows/ .github/aw/ .github/skills/ .github/agents/ .agents/; then
        echo "No compiler inputs changed since $sha."
        echo "skip=true" >> "$GITHUB_OUTPUT"
    else
        echo "Compiler inputs changed or comparison with $sha unavailable; running compiler parity."
    fi
    exit 0
done <<< "$runs"

echo "No confirmed compiler parity baseline; running."
