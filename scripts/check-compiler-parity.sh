#!/usr/bin/env bash
set -euo pipefail

binary=$(realpath "${1:?Usage: check-compiler-parity.sh <race-enabled gh-aw>}")
tmp=$(mktemp -d)
checkout="$tmp/repo"
cleanup() {
    if [[ -f "$checkout/.git" ]]; then
        git worktree remove --force "$checkout"
    fi
    rm -rf -- "$tmp"
}
trap cleanup EXIT

# JSON includes absolute paths. Recreate the checkout at the same path so
# nothing, not even ignored files, carries over from the serial run.
for workers in 1 0; do
    git worktree add --quiet --detach "$checkout" HEAD
    if [[ $workers == 1 ]]; then
        cp -a "$checkout/.github" "$tmp/committed"
    fi
    echo "Compiling with --workers $workers"
    (
        cd "$checkout" || exit 1
        GORACE=halt_on_error=1 "$binary" compile --workers "$workers" --validate --no-check-update --purge --json
    ) > "$tmp/$workers.json" || {
        cat "$tmp/$workers.json" >&2
        exit 1
    }
    mv "$checkout/.github" "$tmp/$workers"
    git worktree remove --force "$checkout"
done

# Compare the entire output tree, including new, removed and ignored files.
diff -qr --no-dereference "$tmp/committed" "$tmp/0"
diff -qr --no-dereference "$tmp/1" "$tmp/0"
diff -u "$tmp/1.json" "$tmp/0.json"
