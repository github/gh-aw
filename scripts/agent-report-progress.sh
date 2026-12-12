#!/bin/bash
set +o histexpand
set -euo pipefail

WITH_TESTS=0
JS_TEST_EXCLUDES=(
    --exclude '**/*.integration.test.cjs'
    --exclude '**/frontmatter_hash_github_api.test.cjs'
)
if [ "${1:-}" = "--with-tests" ]; then
    WITH_TESTS=1
elif [ "$#" -ne 0 ]; then
    echo "Usage: scripts/agent-report-progress.sh [--with-tests]" >&2
    exit 1
fi

PARALLEL_DIR=$(mktemp -d)
job_log_seq=0
job_pids=()
job_labels=()
job_logs=()
job_done_files=()
go_lint_pid=""
go_lint_label=""
go_lint_log=""
go_lint_done=""

terminate_tree() {
    local pid="$1"
    local child
    local children=""

    if command -v pgrep >/dev/null 2>&1; then
        children=$(pgrep -P "$pid" 2>/dev/null || true)
    else
        children=$(ps -eo pid=,ppid= 2>/dev/null | awk -v parent="$pid" '$2 == parent { print $1 }' || true)
    fi
    for child in $children; do
        terminate_tree "$child"
    done
    kill "$pid" 2>/dev/null || true
}

cleanup() {
    if [ -n "$go_lint_pid" ]; then
        terminate_tree "$go_lint_pid"
        wait "$go_lint_pid" 2>/dev/null || true
    fi
    rm -rf "$PARALLEL_DIR"
}
trap cleanup EXIT

start_job() {
    local label="$1"
    shift
    job_log_seq=$((job_log_seq + 1))
    local log_file="$PARALLEL_DIR/job-$job_log_seq.log"
    local done_file="$PARALLEL_DIR/job-$job_log_seq.done"

    echo "Starting $label..."
    (
        started_seconds=$SECONDS
        trap 'echo "Elapsed: $((SECONDS - started_seconds))s"; : > "$done_file"' EXIT
        "$@"
    ) >"$log_file" 2>&1 &
    job_pids+=("$!")
    job_labels+=("$label")
    job_logs+=("$log_file")
    job_done_files+=("$done_file")
}

wait_for_jobs() {
    local failed=0
    local index

    for index in "${!job_pids[@]}"; do
        if wait "${job_pids[$index]}"; then
            echo "✓ ${job_labels[$index]}"
        else
            echo "✗ ${job_labels[$index]}" >&2
            failed=1
        fi
        cat "${job_logs[$index]}"
    done

    job_pids=()
    job_labels=()
    job_logs=()
    job_done_files=()
    return "$failed"
}

reap_go_lint() {
    if [ -z "$go_lint_pid" ]; then
        return 0
    fi
    job_pids+=("$go_lint_pid")
    job_labels+=("$go_lint_label")
    job_logs+=("$go_lint_log")
    job_done_files+=("$go_lint_done")
    go_lint_pid=""
    go_lint_done=""
    wait_for_jobs
}

BASE_REF="${BASE_REF:-origin/main}"
BASE_COMMIT=$(bash "$(dirname "${BASH_SOURCE[0]}")/resolve-base-commit.sh" --base-ref "$BASE_REF" || true)
if [ -z "$BASE_COMMIT" ]; then
    echo "Set BASE_REF explicitly, for example: BASE_REF=origin/main make agent-report-progress" >&2
    exit 1
fi

CHANGED_FILES=()
while IFS= read -r file; do
    CHANGED_FILES+=("$file")
done < <(
    {
        git diff --name-only --diff-filter=ACDMR "$BASE_COMMIT"
        git ls-files --others --exclude-standard
    } | sed '/^$/d' | LC_ALL=C sort -u
)

if [ "${#CHANGED_FILES[@]}" -eq 0 ]; then
    echo "No changes relative to $BASE_REF; skipping pre-PR validation."
    exit 0
fi

go_files=()
go_lint_files=()
go_packages=()
setup_js_files=()
eslint_factory_files=()
action_shell_files=()
workflow_drift_required=0
session_schema_validation_required=0
schema_binary_validation_required=0
go_module_changed=0
dev_loop_validation_required=0

for file in "${CHANGED_FILES[@]}"; do
    case "$file" in
        *.go)
            package_dir=$(dirname "$file")
            # Analyzer fixtures under testdata/ are excluded from ./... package
            # patterns, so they must not be linted or tested as real packages.
            case "$file" in
                testdata/*|*/testdata/*) package_dir="" ;;
            esac
            if [ -n "$package_dir" ] && find "$package_dir" -maxdepth 1 -type f -name '*.go' -print -quit 2>/dev/null | grep -q .; then
                go_packages+=("./$package_dir")
            fi
            if [ -f "$file" ]; then
                go_files+=("$file")
                if [ -n "$package_dir" ]; then
                    go_lint_files+=("$file")
                fi
            fi
            ;;
    esac

    case "$file" in
        actions/setup/js/*.cjs|actions/setup/js/*.js|actions/setup/js/*.mjs|actions/setup/js/*.ts)
            [ -f "$file" ] && setup_js_files+=("${file#actions/setup/js/}")
            ;;
        eslint-factory/*.cjs|eslint-factory/*.js|eslint-factory/*.mjs|eslint-factory/*.ts)
            [ -f "$file" ] && eslint_factory_files+=("$file")
            ;;
        actions/setup/sh/*.sh)
            [ -f "$file" ] && action_shell_files+=("$file")
            ;;
    esac

    case "$file" in
        .github/workflows/*.md|.github/workflows/*.lock.yml|cmd/*.go|pkg/*.go|go.mod|go.sum)
            workflow_drift_required=1
            ;;
    esac

    case "$file" in
        go.mod|go.sum) go_module_changed=1 ;;
        pkg/parser/schemas/*) schema_binary_validation_required=1 ;;
    esac
    case "$file" in
        Makefile|scripts/agent-report-progress*|scripts/format-changed*)
            dev_loop_validation_required=1
            ;;
    esac

    case "$file" in
        actions/setup/js/types/*session*|actions/setup/js/scripts/*session*|actions/setup/js/agent_session.cjs|actions/setup/js/agent_execution.cjs|actions/setup/js/unified_session*.cjs|actions/setup/js/package*.json|docs/public/schemas/*session.schema.json)
            session_schema_validation_required=1
            ;;
    esac
done

echo "Validating ${#CHANGED_FILES[@]} changed file(s) relative to $BASE_REF..."

CHECK_STALE_LOCK_BASE_REF="$BASE_REF" make --no-print-directory check-stale-lock-files
make --no-print-directory check-instruction-prefixes

bash "$(dirname "${BASH_SOURCE[0]}")/format-changed.sh" "${CHANGED_FILES[@]}"

git diff --check "$BASE_COMMIT"

if [ "$WITH_TESTS" -eq 1 ] || [ "$schema_binary_validation_required" -eq 1 ]; then
    echo "Building gh-aw..."
    make --no-print-directory build
else
    make --no-print-directory check-agent-local-settings
fi

if [ "$go_module_changed" -eq 1 ]; then
    go_packages+=("./cmd/gh-aw")
fi

if [ "${#go_packages[@]}" -gt 0 ]; then
    sorted_go_packages=()
    while IFS= read -r package; do
        sorted_go_packages+=("$package")
    done < <(printf '%s\n' "${go_packages[@]}" | LC_ALL=C sort -u)
    go_packages=("${sorted_go_packages[@]}")
fi
normalize_repo_path() {
    local file="$1"
    file="${file#"$PWD"/}"
    file="${file#./}"
    printf '%s\n' "$file"
}

is_changed_go_file() {
    local diagnostic_file
    local changed_file

    if [ "${#go_files[@]}" -eq 0 ]; then
        return 1
    fi

    diagnostic_file=$(normalize_repo_path "$1")
    for changed_file in "${go_files[@]}"; do
        if [ "$diagnostic_file" = "$(normalize_repo_path "$changed_file")" ]; then
            return 0
        fi
    done
    return 1
}

is_linter_summary_line() {
    local line="$1"
    [[ "$line" =~ ^[0-9]+[[:space:]]issues?:$ ]] ||
        [[ "$line" =~ ^\*[[:space:]][^:]+:[[:space:]][0-9]+$ ]] ||
        [[ "$line" = "Building custom linters..." ]] ||
        [[ "$line" =~ ^Running\ custom\ linters\ \((tier=[^,]+,\ )?largefunc\ max-lines=[0-9]+\)\.\.\.$ ]] ||
        [[ "$line" =~ ^make(\[[0-9]+\])?:[[:space:]]\*\*\*[[:space:]]\[Makefile:[0-9]+:[[:space:]]golint-custom(-ci)?\][[:space:]]Error[[:space:]][0-9]+$ ]]
}

run_change_scoped_go_linter() {
    local label="$1"
    shift
    local output
    local status
    local diagnostic_found=0
    local relevant_diagnostic_found=0
    local non_diagnostic_failure=0
    local last_diagnostic_relevant=0
    local diagnostic_detail_lines_remaining=0
    local line

    set +e
    output=$("$@" 2>&1)
    status=$?
    set -e

    if [ "$status" -eq 0 ]; then
        printf '%s\n' "$output"
        return 0
    fi

    while IFS= read -r line; do
        if [[ "$line" =~ ^([^:]+\.go):[0-9]+:[0-9]+: ]]; then
            diagnostic_found=1
            if is_changed_go_file "${BASH_REMATCH[1]}"; then
                printf '%s\n' "$line"
                relevant_diagnostic_found=1
                last_diagnostic_relevant=1
            else
                last_diagnostic_relevant=0
            fi
            diagnostic_detail_lines_remaining=2
        elif [ "$diagnostic_detail_lines_remaining" -gt 0 ]; then
            if [ "$last_diagnostic_relevant" -eq 1 ]; then
                printf '%s\n' "$line"
            fi
            diagnostic_detail_lines_remaining=$((diagnostic_detail_lines_remaining - 1))
        elif [[ "$line" =~ ^[[:space:]] || "$line" =~ ^[[:space:]]*\^+$ ]]; then
            continue
        elif is_linter_summary_line "$line"; then
            continue
        else
            printf '%s\n' "$line"
            non_diagnostic_failure=1
            last_diagnostic_relevant=0
        fi
    done <<< "$output"

    if [ "$relevant_diagnostic_found" -eq 1 ] || [ "$non_diagnostic_failure" -eq 1 ] || [ "$diagnostic_found" -eq 0 ]; then
        return "$status"
    fi

    echo "$label diagnostics were limited to unchanged files; skipping them for this change-scoped gate."
    return 0
}

write_golangci_config_without_formatters() {
    local src="$1"
    local dst="$2"
    local has_rel=0

    if grep -Eq '^[[:space:]]*relative-path-mode:' "$src"; then
        has_rel=1
    fi

    # Strip the top-level formatters section so package-wide `golangci-lint run`
    # does not re-run goimports over every unchanged file in large packages like
    # pkg/workflow; changed Go files are format-checked directly with
    # `golangci-lint fmt --diff`. Keep diagnostic and exclusion paths relative
    # to the repo working directory even though the generated config lives in
    # $PARALLEL_DIR.
    awk -v has_rel="$has_rel" '
        /^formatters:[[:space:]]*(#.*)?$/ { skip = 1; next }
        skip && /^[^[:space:]#]/ { skip = 0 }
        skip { next }
        {
            print
            if (has_rel == 0 && /^run:[[:space:]]*(#.*)?$/ && !injected) {
                print "  relative-path-mode: wd"
                injected = 1
            }
        }
        END {
            if (has_rel == 0 && !injected) {
                print "run:"
                print "  relative-path-mode: wd"
            }
        }
    ' "$src" > "$dst"
}

lint_go_packages() {
    local golangci_bin=""
    local no_fmt_cfg=""
    GOPATH=$(go env GOPATH)
    if command -v golangci-lint >/dev/null 2>&1; then
        golangci_bin="golangci-lint"
    elif [ -x "$GOPATH/bin/golangci-lint" ]; then
        golangci_bin="$GOPATH/bin/golangci-lint"
    else
        echo "golangci-lint is not installed. Run 'make deps-dev' to install dependencies." >&2
        return 1
    fi

    if [ -f .golangci.yml ] && grep -Eq '^formatters:[[:space:]]*(#.*)?$' .golangci.yml; then
        if [ "${#go_lint_files[@]}" -gt 0 ]; then
            env PATH="$GOPATH/bin:$PATH" "$golangci_bin" fmt --diff "${go_lint_files[@]}"
        fi
        no_fmt_cfg="$PARALLEL_DIR/golangci-no-formatters.yml"
        write_golangci_config_without_formatters .golangci.yml "$no_fmt_cfg"
        run_change_scoped_go_linter "Go linter" env PATH="$GOPATH/bin:$PATH" "$golangci_bin" run -c "$no_fmt_cfg" --timeout=40m "${go_packages[@]}"
    else
        run_change_scoped_go_linter "Go linter" env PATH="$GOPATH/bin:$PATH" "$golangci_bin" run --timeout=40m "${go_packages[@]}"
    fi
}

lint_custom_go_packages() {
    run_change_scoped_go_linter "Custom Go linter" make --no-print-directory golint-custom-ci LINTER_PACKAGES="${go_packages[*]}"
}

lint_javascript() {
    (cd eslint-factory && npm run build --silent)

    if [ "${#setup_js_files[@]}" -gt 0 ]; then
        (
            cd actions/setup/js
            ../../../eslint-factory/node_modules/.bin/eslint \
                --config ../../../eslint-factory/eslint.config.cjs \
                "${setup_js_files[@]}"
        )
    fi
}

lint_action_shell_files() {
    make --no-print-directory lint-action-sh
    GOPATH=$(go env GOPATH)
    if command -v shellcheck >/dev/null 2>&1 || [ -x "$GOPATH/bin/shellcheck" ]; then
        PATH="$GOPATH/bin:$PATH" shellcheck --severity=error "${action_shell_files[@]}"
    else
        echo "shellcheck is not installed. Run 'make deps-dev' to install dependencies." >&2
        return 1
    fi
}

test_setup_javascript() {
    (
        cd actions/setup/js
        npm run typecheck --silent
        # Runs beside the CPU-bound custom-linter job; lock-parsing tests that take
        # ~1s alone have exceeded vitest's 10s default there.
        npm run test:js -- \
            --no-file-parallelism \
            --testTimeout=30000 \
            --passWithNoTests \
            "${JS_TEST_EXCLUDES[@]}" \
            "${setup_js_files[@]}"
    )
}

test_eslint_factory() {
    (cd eslint-factory && npm test)
}

test_go_packages() {
    make --no-print-directory test-unit BASE_REF="$BASE_REF"
}

compile_go_packages() {
    go test -run '^$' "${go_packages[@]}"
}

if [ "${#go_packages[@]}" -gt 0 ]; then
    if [ "$WITH_TESTS" -eq 1 ]; then
        start_job "Go lint (${#go_packages[@]} package(s))" lint_go_packages
        if [ "$workflow_drift_required" -eq 1 ]; then
            # Keep Go lint running across the first wait_for_jobs barrier so
            # foreground check-workflow-drift can overlap with it once tests
            # stop reading .github/workflows/*.lock.yml.
            go_lint_pid="${job_pids[0]}"
            go_lint_label="${job_labels[0]}"
            go_lint_log="${job_logs[0]}"
            go_lint_done="${job_done_files[0]}"
            job_pids=()
            job_labels=()
            job_logs=()
            job_done_files=()
        fi
        start_job "custom Go linters (${#go_packages[@]} package(s))" lint_custom_go_packages
    else
        start_job "Go compile/vet (${#go_packages[@]} package(s), no test bodies)" compile_go_packages
        echo "Deferring package-wide Go lint and custom Go linters to make agent-report-progress."
    fi
fi
if [ "${#setup_js_files[@]}" -gt 0 ] || [ "${#eslint_factory_files[@]}" -gt 0 ]; then
    start_job "JavaScript lint" lint_javascript
fi
if [ "${#action_shell_files[@]}" -gt 0 ]; then
    start_job "action shell lint" lint_action_shell_files
fi
if [ "$WITH_TESTS" -eq 1 ] || [ "$schema_binary_validation_required" -eq 1 ]; then
    start_job "schema freshness check" make --no-print-directory check-stale-schema-binary
fi
if [ "$session_schema_validation_required" -eq 1 ]; then
    start_job "session schema freshness check" make --no-print-directory check-session-schemas
fi

if [ "$WITH_TESTS" -eq 1 ]; then
    start_job "impacted Go tests" test_go_packages
    if [ "$dev_loop_validation_required" -eq 1 ]; then
        start_job "dev-loop script tests" make --no-print-directory test-agent-dev-loop
    fi
    if [ "${#setup_js_files[@]}" -gt 0 ]; then
        start_job "impacted setup JavaScript tests" test_setup_javascript
    fi
    if [ "${#eslint_factory_files[@]}" -gt 0 ]; then
        start_job "eslint-factory tests" test_eslint_factory
    fi
fi

wait_for_jobs

if [ "$workflow_drift_required" -eq 1 ] && [ "$WITH_TESTS" -eq 1 ]; then
    # If background Go lint already finished during the fast checks, reap it
    # first so a lint failure aborts before starting workflow drift.
    if [ -n "$go_lint_pid" ] && [ -f "$go_lint_done" ]; then
        reap_go_lint
    fi
    make --no-print-directory check-workflow-drift
    reap_go_lint
elif [ "$workflow_drift_required" -eq 1 ]; then
    echo "Deferring full workflow recompilation to make agent-report-progress."
else
    echo "No workflow source or compiler changes; skipping full workflow recompilation."
fi

if [ "$WITH_TESTS" -eq 1 ]; then
    echo "Pre-PR validation passed (changed files formatted and linted, impacted tests pass). Safe to call report_progress."
else
    echo "Intermediate validation passed (changed files formatted, Go packages compile/vet; full Go lint and workflow drift deferred). Safe to call report_progress."
fi
echo "Validation elapsed: ${SECONDS}s"
