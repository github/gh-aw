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

# The host daemon would bypass the network namespace via its Unix socket.
unset DOCKER_CONTEXT
export DOCKER_HOST="unix://$tmp/docker-disabled.sock"

snapshot() {
    mkdir "$1"
    cp -a "$checkout/.github" "$1/"
    if [[ -e "$checkout/.gitattributes" || -L "$checkout/.gitattributes" ]]; then
        cp -a "$checkout/.gitattributes" "$1/"
    fi
}

# JSON includes absolute paths. Recreate the checkout at the same path so
# nothing, not even ignored files, carries over from the serial run.
for workers in 1 0; do
    git worktree add --quiet --detach "$checkout" HEAD
    if [[ $workers == 1 ]]; then
        snapshot "$tmp/committed"
    fi
    echo "Compiling with --workers $workers"
    (
        cd "$checkout" || exit 1
        GORACE=halt_on_error=1 "$binary" compile --workers "$workers" --validate --no-check-update --purge --json
    ) > "$tmp/$workers.json" 2> "$tmp/$workers.stderr" || {
        cat "$tmp/$workers.stderr" "$tmp/$workers.json" >&2
        exit 1
    }
    # Direct compiler diagnostics can arrive in worker completion order.
    LC_ALL=C sort -u -o "$tmp/$workers.stderr" "$tmp/$workers.stderr"
    snapshot "$tmp/$workers"
    git worktree remove --force "$checkout"
done

# Compare the entire output tree, including new, removed and ignored files.
diff -qr --no-dereference "$tmp/committed" "$tmp/0"
diff -qr --no-dereference "$tmp/1" "$tmp/0"
diff -u "$tmp/1.json" "$tmp/0.json"
diff -u --label serial-stderr --label parallel-stderr "$tmp/1.stderr" "$tmp/0.stderr"
