#!/bin/bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMP_ROOT"' EXIT

mkdir -p "$TMP_ROOT/repo/actions/setup/js" "$TMP_ROOT/repo/eslint-factory" "$TMP_ROOT/repo/scripts" "$TMP_ROOT/bin"
cp "$ROOT/scripts/resolve-base-commit.sh" "$TMP_ROOT/repo/scripts/"
cat > "$TMP_ROOT/bin/npm" <<'EOF'
#!/bin/sh
printf '%s\n' "cwd=$PWD" "$@" >> "$NPM_LOG"
exit "${NPM_EXIT:-0}"
EOF
chmod +x "$TMP_ROOT/bin/npm"
export PATH="$TMP_ROOT/bin:$PATH" NPM_LOG="$TMP_ROOT/npm.log"
cd "$TMP_ROOT/repo"
git init -q -b main
git config user.email "test@test.com"
git config user.name "Test"
touch actions/setup/js/{work_queue_git_transport.cjs,work_queue_git_transport.test.cjs,shared.cjs,example.test.js,example.integration.test.cjs,frontmatter_hash_github_api.test.cjs,git_simulator_memory_helpers.test.cjs}
touch eslint-factory/example.js
git add .
git commit -qm baseline

reset_fixture() {
    git reset -q --hard HEAD
    git clean -qfd
    : > "$NPM_LOG"
}

run_target() {
    make -s -f "$ROOT/Makefile" -o build-js -o test-workflow-tool-contracts test-impacted-js BASE_REF=HEAD > "$TMP_ROOT/output"
}

assert_log_contains() {
    grep -Fx -- "$1" "$NPM_LOG" > /dev/null || { echo "Missing npm argument: $1" >&2; exit 1; }
}

assert_budgeted_setup_run() {
    assert_log_contains "cwd=$TMP_ROOT/repo/actions/setup/js"
    assert_log_contains "test:js-impacted"
    assert_log_contains "--max-seconds"
    assert_log_contains "120"
    for file in "$@"; do
        assert_log_contains "actions/setup/js/$file"
    done
}

echo changed >> actions/setup/js/work_queue_git_transport.cjs
run_target
assert_budgeted_setup_run work_queue_git_transport.cjs

reset_fixture
echo changed >> actions/setup/js/shared.cjs
run_target
assert_budgeted_setup_run shared.cjs

reset_fixture
rm actions/setup/js/shared.cjs
run_target
assert_budgeted_setup_run shared.cjs

reset_fixture
rm actions/setup/js/example.test.js
run_target
assert_budgeted_setup_run example.test.js

reset_fixture
rm actions/setup/js/example.integration.test.cjs
run_target
assert_budgeted_setup_run example.integration.test.cjs

reset_fixture
git mv actions/setup/js/work_queue_git_transport.test.cjs actions/setup/js/renamed.test.cjs
run_target
assert_budgeted_setup_run renamed.test.cjs

reset_fixture
echo changed > actions/setup/js/new_shared.cjs
run_target
assert_budgeted_setup_run new_shared.cjs

reset_fixture
echo changed >> actions/setup/js/work_queue_git_transport.test.cjs
echo changed >> actions/setup/js/example.test.js
run_target
assert_budgeted_setup_run work_queue_git_transport.test.cjs example.test.js
if grep -Fqx -- "--passWithNoTests" "$NPM_LOG"; then
    echo "Direct test changes must not silently pass without tests" >&2
    exit 1
fi

reset_fixture
echo changed >> actions/setup/js/shared.cjs
make -s -f "$ROOT/Makefile" -o build-js -o test-workflow-tool-contracts test-impacted-js BASE_REF=HEAD \
    JS_IMPACTED_TEST_MAX_SECONDS=45 JS_IMPACTED_TEST_CACHE_DIR="$TMP_ROOT/vitest cache" > "$TMP_ROOT/output"
assert_log_contains "45"
assert_log_contains "--cache-dir"
assert_log_contains "$TMP_ROOT/vitest cache"

reset_fixture
echo changed >> actions/setup/js/example.integration.test.cjs
echo changed >> actions/setup/js/frontmatter_hash_github_api.test.cjs
echo changed >> actions/setup/js/git_simulator_memory_helpers.test.cjs
run_target
test ! -s "$NPM_LOG"
grep -Fq "Only excluded setup tests changed" "$TMP_ROOT/output"

reset_fixture
echo unrelated > unrelated.txt
run_target
test ! -s "$NPM_LOG"
grep -Fq "skipping impacted JS tests" "$TMP_ROOT/output"

reset_fixture
if make -s -f "$ROOT/Makefile" -o build-js -o test-workflow-tool-contracts test-impacted-js BASE_REF=missing > "$TMP_ROOT/output" 2> "$TMP_ROOT/error"; then
    echo "An unresolved base must fail the target" >&2
    exit 1
fi
grep -Fq "Set BASE_REF explicitly" "$TMP_ROOT/output"

reset_fixture
rm eslint-factory/example.js
run_target
assert_log_contains "cwd=$TMP_ROOT/repo/eslint-factory"
assert_log_contains "test"

reset_fixture
echo changed >> actions/setup/js/work_queue_git_transport.test.cjs
echo changed >> eslint-factory/example.js
if NPM_EXIT=1 run_target 2> "$TMP_ROOT/error"; then
    echo "A failed setup test run must fail the target" >&2
    exit 1
fi
if grep -Fqx -- "cwd=$TMP_ROOT/repo/eslint-factory" "$NPM_LOG"; then
    echo "The target must stop after a failed setup test run" >&2
    exit 1
fi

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
    reset_fixture
    : > "$TMP_ROOT/calls"
    case "$changes" in
        setup|both) touch "$TMP_ROOT/repo/actions/setup/js/changed.cjs" ;;
    esac
    case "$changes" in
        eslint|both) touch "$TMP_ROOT/repo/eslint-factory/changed.js" ;;
    esac

    local status=0
    (cd "$TMP_ROOT/repo" && PATH="$TMP_ROOT/bin:$PATH" CALL_LOG="$TMP_ROOT/calls" FAIL_AREA="$fail_area" \
        make --no-print-directory -f "$ROOT/Makefile" -o build-js -o test-workflow-tool-contracts \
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
        grep -qx 'setup: run test:js-impacted -- --max-seconds 120 --min-probability 0.02 -- actions/setup/js/changed.cjs' "$TMP_ROOT/calls"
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

echo "Impacted JavaScript selection tests passed."
