#!/bin/bash
set +o histexpand
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP_ROOT=$(mktemp -d)
trap 'rm -rf "$TMP_ROOT"' EXIT

mkdir -p "$TMP_ROOT/repo/scripts" "$TMP_ROOT/repo/actions/setup/js" "$TMP_ROOT/repo/eslint-factory" "$TMP_ROOT/bin"
cp "$SCRIPT_DIR/resolve-base-commit.sh" "$TMP_ROOT/repo/scripts/"
git -C "$TMP_ROOT/repo" init -q
git -C "$TMP_ROOT/repo" -c user.name=Test -c user.email=test@example.com commit -q --allow-empty -m base

cat > "$TMP_ROOT/bin/npm" <<'SH'
#!/bin/bash
set -euo pipefail
case "$PWD" in
    */actions/setup/js) area=setup ;;
    */eslint-factory) area=eslint ;;
    *) echo "Unexpected npm directory: $PWD" >&2; exit 1 ;;
esac
printf '%s: %s\n' "$area" "$*" >> "$CALL_LOG"
if [ "$area" = "$FAIL_AREA" ]; then
    exit 1
fi
SH
chmod +x "$TMP_ROOT/bin/npm"

run_case() {
    local name="$1" changes="$2" fail_area="$3" expected_status="$4" expected_calls="$5"
    rm -f "$TMP_ROOT/repo/actions/setup/js/changed.cjs" "$TMP_ROOT/repo/eslint-factory/changed.js"
    : > "$TMP_ROOT/calls"
    case "$changes" in
        setup|both) touch "$TMP_ROOT/repo/actions/setup/js/changed.cjs" ;;
    esac
    case "$changes" in
        eslint|both) touch "$TMP_ROOT/repo/eslint-factory/changed.js" ;;
    esac

    local status=0
    (cd "$TMP_ROOT/repo" && PATH="$TMP_ROOT/bin:$PATH" CALL_LOG="$TMP_ROOT/calls" FAIL_AREA="$fail_area" \
        make --no-print-directory -f "$SCRIPT_DIR/../Makefile" -o build-js -o test-workflow-tool-contracts \
        test-impacted-js BASE_REF=HEAD > "$TMP_ROOT/output" 2>&1) || status=$?
    if { [ "$expected_status" = success ] && [ "$status" -ne 0 ]; } ||
       { [ "$expected_status" = failure ] && [ "$status" -eq 0 ]; }; then
        echo "FAIL: $name: unexpected exit status $status"
        cat "$TMP_ROOT/output"
        exit 1
    fi
    cut -d: -f1 "$TMP_ROOT/calls" > "$TMP_ROOT/actual"
    printf '%s' "$expected_calls" > "$TMP_ROOT/expected"
    if ! cmp -s "$TMP_ROOT/expected" "$TMP_ROOT/actual"; then
        echo "FAIL: $name: unexpected npm calls"
        cat "$TMP_ROOT/calls"
        exit 1
    fi
    if grep -q '^setup:' "$TMP_ROOT/calls"; then
        grep -q '^setup: run test:js -- --no-file-parallelism --passWithNoTests .*changed.cjs' "$TMP_ROOT/calls"
    fi
    if grep -q '^eslint:' "$TMP_ROOT/calls"; then
        grep -q '^eslint: test$' "$TMP_ROOT/calls"
    fi
    echo "PASS: $name"
}

run_case "no changes" none none success ""
run_case "setup succeeds" setup none success $'setup\n'
run_case "eslint succeeds" eslint none success $'eslint\n'
run_case "both succeed" both none success $'setup\neslint\n'
run_case "setup fails alone" setup setup failure $'setup\n'
run_case "setup fails with both changed" both setup failure $'setup\n'
run_case "eslint fails alone" eslint eslint failure $'eslint\n'
run_case "eslint fails with both changed" both eslint failure $'setup\neslint\n'
