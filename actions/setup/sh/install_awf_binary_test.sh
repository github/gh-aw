#!/usr/bin/env bash
set +o histexpand

# Tests for install_awf_binary.sh flags, install paths, and bounded download retries.
# Run: bash install_awf_binary_test.sh

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "${SCRIPT_DIR}/release_integrity.sh"

TESTS_PASSED=0
TESTS_FAILED=0
TEST_ROOT="${PWD}/.awf-installer-test-$$-${RANDOM}"
mkdir -m 700 "$TEST_ROOT"
trap 'rm -rf "$TEST_ROOT"' EXIT

pass() { echo "PASS: $1"; TESTS_PASSED=$((TESTS_PASSED + 1)); }
fail() { echo "FAIL: $1"; echo "  $2"; TESTS_FAILED=$((TESTS_FAILED + 1)); }

# Inline the flag-parsing and directory-override block from install_awf_binary.sh
# in a subshell so we can vary the arguments without touching the real filesystem.
parse_and_override() {
  local args=("$@")
  bash -c '
    AWF_INSTALL_DIR="/usr/local/bin"
    AWF_LIB_DIR="/usr/local/lib/awf"
    ROOTLESS=false
    SANDBOXED_RUN_INSTALL=false
    for arg in "${@:1}"; do
      case "$arg" in
        --rootless) ROOTLESS=true ;;
        --sandboxed-run) SANDBOXED_RUN_INSTALL=true ;;
      esac
    done
    if [ "$ROOTLESS" = "true" ]; then
      AWF_USER_PREFIX="${HOME}/.local"
      AWF_INSTALL_DIR="${AWF_USER_PREFIX}/bin"
      AWF_LIB_DIR="${AWF_USER_PREFIX}/lib/awf"
    fi
    if [ "$SANDBOXED_RUN_INSTALL" = "true" ]; then
      AWF_INSTALL_DIR="${RUNNER_TEMP}/gh-aw-sandboxed-run-awf/bin"
      AWF_LIB_DIR="${RUNNER_TEMP}/gh-aw-sandboxed-run-awf/lib/awf"
    fi
    echo "AWF_INSTALL_DIR=${AWF_INSTALL_DIR}"
    echo "AWF_LIB_DIR=${AWF_LIB_DIR}"
  ' -- "${args[@]}"
}

echo "Running install_awf_binary.sh tests..."
echo

# Test 1: rootless flag sets AWF_INSTALL_DIR to $HOME/.local/bin
echo "Test 1: --rootless sets AWF_INSTALL_DIR to \$HOME/.local/bin..."
result=$(parse_and_override --rootless)
expected_install_dir="${HOME}/.local/bin"
if echo "$result" | grep -q "AWF_INSTALL_DIR=${expected_install_dir}"; then
  pass "AWF_INSTALL_DIR is ${expected_install_dir}"
else
  fail "AWF_INSTALL_DIR was not ${expected_install_dir}" "$result"
fi

# Test 2: rootless flag sets AWF_LIB_DIR to $HOME/.local/lib/awf
echo "Test 2: --rootless sets AWF_LIB_DIR to \$HOME/.local/lib/awf..."
expected_lib_dir="${HOME}/.local/lib/awf"
if echo "$result" | grep -q "AWF_LIB_DIR=${expected_lib_dir}"; then
  pass "AWF_LIB_DIR is ${expected_lib_dir}"
else
  fail "AWF_LIB_DIR was not ${expected_lib_dir}" "$result"
fi

# Test 3: sandboxed run install stays outside HOME and has a dedicated lib directory
echo "Test 3: --sandboxed-run installs under RUNNER_TEMP..."
result=$(RUNNER_TEMP="${TEST_ROOT}/runner-temp" parse_and_override --rootless --sandboxed-run)
if echo "$result" | grep -q "AWF_INSTALL_DIR=${TEST_ROOT}/runner-temp/gh-aw-sandboxed-run-awf/bin" &&
  echo "$result" | grep -q "AWF_LIB_DIR=${TEST_ROOT}/runner-temp/gh-aw-sandboxed-run-awf/lib/awf"; then
  pass "sandboxed AWF install uses RUNNER_TEMP"
else
  fail "sandboxed AWF install did not use RUNNER_TEMP" "$result"
fi

# Test 4: without --rootless, AWF_INSTALL_DIR stays /usr/local/bin
echo "Test 4: without --rootless, AWF_INSTALL_DIR stays /usr/local/bin..."
result=$(parse_and_override)
if echo "$result" | grep -q "AWF_INSTALL_DIR=/usr/local/bin"; then
  pass "AWF_INSTALL_DIR is /usr/local/bin"
else
  fail "AWF_INSTALL_DIR was not /usr/local/bin" "$result"
fi

# Test 5: without --rootless, AWF_LIB_DIR stays /usr/local/lib/awf
echo "Test 5: without --rootless, AWF_LIB_DIR stays /usr/local/lib/awf..."
if echo "$result" | grep -q "AWF_LIB_DIR=/usr/local/lib/awf"; then
  pass "AWF_LIB_DIR is /usr/local/lib/awf"
else
  fail "AWF_LIB_DIR was not /usr/local/lib/awf" "$result"
fi

# Test 6: GITHUB_PATH export — install dir is written when GITHUB_PATH is set
echo "Test 6: AWF_INSTALL_DIR is appended to GITHUB_PATH in rootless mode..."
FAKE_GITHUB_PATH="${TEST_ROOT}/github-path"
: > "$FAKE_GITHUB_PATH"
bash -c '
  AWF_INSTALL_DIR="${HOME}/.local/bin"
  ROOTLESS=true
  SANDBOXED_RUN_INSTALL=false
  GITHUB_PATH="'"${FAKE_GITHUB_PATH}"'"
  if [ "$ROOTLESS" = "true" ] && [ "$SANDBOXED_RUN_INSTALL" != "true" ]; then
    if [ -n "${GITHUB_PATH:-}" ]; then
      echo "${AWF_INSTALL_DIR}" >> "${GITHUB_PATH}"
    else
      echo "WARNING: --rootless install complete but \$GITHUB_PATH is unset; add ${AWF_INSTALL_DIR} to PATH manually" >&2
    fi
  fi
'
expected_path_entry="${HOME}/.local/bin"
if grep -qF "${expected_path_entry}" "${FAKE_GITHUB_PATH}"; then
  pass "${expected_path_entry} written to GITHUB_PATH"
else
  fail "${expected_path_entry} not found in GITHUB_PATH" "$(cat "${FAKE_GITHUB_PATH}")"
fi
rm -f "${FAKE_GITHUB_PATH}"

# Test 7: sandboxed run installation validates its dedicated install context
echo "Test 7: --sandboxed-run validates its installation context..."
if RUNNER_TEMP="${TEST_ROOT}/runner-temp" bash "${SCRIPT_DIR}/install_awf_binary.sh" v0.28.62 --sandboxed-run >"${TEST_ROOT}/private-no-rootless" 2>&1; then
  fail "--sandboxed-run was accepted without --rootless" "$(cat "${TEST_ROOT}/private-no-rootless")"
elif ! grep -q -- "--sandboxed-run requires --rootless" "${TEST_ROOT}/private-no-rootless"; then
  fail "--sandboxed-run failed for an unexpected reason" "$(cat "${TEST_ROOT}/private-no-rootless")"
else
  pass "--sandboxed-run requires --rootless"
fi

if env -u RUNNER_TEMP bash "${SCRIPT_DIR}/install_awf_binary.sh" v0.28.62 --rootless --sandboxed-run >"${TEST_ROOT}/private-no-runner-temp" 2>&1; then
  fail "--sandboxed-run was accepted without RUNNER_TEMP" "$(cat "${TEST_ROOT}/private-no-runner-temp")"
elif ! grep -q -- "--sandboxed-run requires an absolute RUNNER_TEMP path" "${TEST_ROOT}/private-no-runner-temp"; then
  fail "--sandboxed-run failed for an unexpected reason" "$(cat "${TEST_ROOT}/private-no-runner-temp")"
else
  pass "--sandboxed-run requires absolute RUNNER_TEMP"
fi

# Test 8: sandboxed run installs are not exposed through GITHUB_PATH
echo "Test 8: --sandboxed-run does not add the private AWF directory to GITHUB_PATH..."
FAKE_GITHUB_PATH="${TEST_ROOT}/private-github-path"
: > "$FAKE_GITHUB_PATH"
bash -c '
  AWF_INSTALL_DIR="${RUNNER_TEMP}/gh-aw-sandboxed-run-awf/bin"
  ROOTLESS=true
  SANDBOXED_RUN_INSTALL=true
  GITHUB_PATH="'"${FAKE_GITHUB_PATH}"'"
  if [ "$ROOTLESS" = "true" ] && [ "$SANDBOXED_RUN_INSTALL" != "true" ]; then
    echo "${AWF_INSTALL_DIR}" >> "${GITHUB_PATH}"
  fi
'
if [ ! -s "$FAKE_GITHUB_PATH" ]; then
  pass "private AWF directory is not added to GITHUB_PATH"
else
  fail "private AWF directory was added to GITHUB_PATH" "$(cat "$FAKE_GITHUB_PATH")"
fi
rm -f "$FAKE_GITHUB_PATH"

# Test 9: --retry-all-errors is used only when curl supports it
echo "Test 9: --retry-all-errors is conditional on curl support..."
test_curl_retry_all_errors() {
  local curl_help_all="$1"
  local expected="$2"
  local help_all_fails="${3:-false}"
  local curl_help="${4:-${curl_help_all}}"
  local node_version="${5:-v18.0.0}"
  local platform="${6:-Linux}"
  local release_version="${7:-v0.28.62}"
  local curl_failure_asset="${8:-}"
  local expect_download_failure="${9:-false}"
  local test_dir
  local option_index
  local -a actual_options
  local -a common_options=(-fsSL --proto '=https' --proto-redir '=https' --retry 8 --retry-max-time 180 --connect-timeout 15)
  local -a expected_options
  TEST_FAILURE_REASON=""
  test_dir="${TEST_ROOT}/case-${RANDOM}"
  mkdir -m 700 "$test_dir"
  mkdir -p "${test_dir}/bin" "${test_dir}/home"
  cat > "${test_dir}/bin/curl" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "--help" ]; then
  if [ "$2" = "all" ] && [ "${CURL_HELP_ALL_FAILS}" = "true" ]; then
    exit 1
  fi
  if [ "$2" = "all" ]; then
    printf '%s\n' "${CURL_HELP_ALL_OUTPUT}"
  else
    printf '%s\n' "${CURL_HELP_OUTPUT}"
  fi
  exit 0
fi
count_file="${CURL_ARGS_FILE}.count"
count=$(cat "${count_file}" 2>/dev/null || echo 0)
count=$((count + 1))
printf '%s\n' "${count}" > "${count_file}"
printf '%s\n' "$@" > "${CURL_ARGS_FILE}.${count}"
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then
    output="$2"
    break
  fi
  shift
done
case "${output:-}" in
  */"${AWF_TEST_CURL_FAILURE_ASSET:-__never__}")
    echo "simulated curl network failure" >&2
    exit 7
    ;;
esac
if [[ "${output}" == *checksums.txt ]]; then
  printf '%064d awf-linux-x64\n%064d awf-darwin-x64\n%064d awf-bundle.js\n' 0 0 0 > "${output}"
else
  printf '#!/usr/bin/env bash\nexit 0\n' > "${output}"
fi
EOF
  cat > "${test_dir}/bin/gh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$AWF_TEST_GH_LOG"
echo "HTTP 401: Bad credentials (https://api.github.com)" >&2
exit 1
EOF
  cat > "${test_dir}/bin/node" <<'EOF'
#!/usr/bin/env bash
echo "$AWF_TEST_NODE_VERSION"
EOF
  cat > "${test_dir}/bin/sha256sum" <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == *checksums.txt ]]; then
  printf '%s %s\n' "$AWF_TEST_MANIFEST_SHA256" "$1"
else
  printf '%064d %s\n' 0 "$1"
fi
EOF
  cat > "${test_dir}/bin/uname" <<'EOF'
#!/usr/bin/env bash
case "$1" in
  -s) echo "$AWF_TEST_OS" ;;
  -m) echo x86_64 ;;
esac
EOF
  printf '#!/usr/bin/env bash\nexit 0\n' >"${test_dir}/bin/sudo"
  printf '#!/usr/bin/env bash\nexit 0\n' >"${test_dir}/bin/find"
  chmod +x "${test_dir}/bin/"*
  local installer_exit=0
  AWF_TEST_MANIFEST_SHA256="$(release_artifact_sha256 github/gh-aw-firewall "$release_version" checksums.txt)" \
    CURL_HELP_ALL_OUTPUT="${curl_help_all}" CURL_HELP_OUTPUT="${curl_help}" CURL_HELP_ALL_FAILS="${help_all_fails}" CURL_ARGS_FILE="${test_dir}/curl-args" \
    AWF_TEST_GH_LOG="${test_dir}/gh-calls" GH_HOST=example.ghe.com GH_TOKEN=enterprise-test-token \
    AWF_TEST_CURL_FAILURE_ASSET="$curl_failure_asset" \
    AWF_TEST_NODE_VERSION="$node_version" AWF_TEST_OS="$platform" HOME="${test_dir}/home" GITHUB_PATH="${test_dir}/github-path" \
    RUNNER_TEMP="$test_dir" PATH="${test_dir}/bin:${PATH}" bash "${SCRIPT_DIR}/install_awf_binary.sh" "$release_version" --rootless >"${test_dir}/output" 2>&1 || installer_exit=$?
  if [ "$expect_download_failure" = true ]; then
    if [ "$installer_exit" -eq 0 ]; then
      TEST_FAILURE_REASON="installer succeeded after a required download failed"
      rm -rf "$test_dir"
      return 1
    fi
    if ! grep -qF "simulated curl network failure" "${test_dir}/output" ||
      ! grep -qF "ERROR: Failed to download ${curl_failure_asset}" "${test_dir}/output" ||
      ! grep -qF "(HTTP 000, curl exit 7)." "${test_dir}/output"; then
      TEST_FAILURE_REASON="required download failure diagnostics did not include the curl error, asset, HTTP status, and exit code"
      cat "${test_dir}/output"
      rm -rf "$test_dir"
      return 1
    fi
    rm -rf "$test_dir"
    return 0
  fi
  if [ "$installer_exit" -ne 0 ]; then
    TEST_FAILURE_REASON="installer exited unsuccessfully"
    cat "${test_dir}/output"
    rm -rf "${test_dir}"
    return 1
  fi
  if [ -e "${test_dir}/gh-calls" ] || [ ! -x "${test_dir}/home/.local/bin/awf" ]; then
    TEST_FAILURE_REASON="checksum-verified installation must succeed without invoking gh"
    cat "${test_dir}/output"
    rm -rf "$test_dir"
    return 1
  fi
  local curl_args
  local -a curl_args_files
  shopt -s nullglob
  curl_args_files=("${test_dir}"/curl-args.[0-9]*)
  shopt -u nullglob
  local expected_downloads=2
  if [ -n "$curl_failure_asset" ]; then
    expected_downloads=$((expected_downloads + 1))
    if ! grep -qF "simulated curl network failure" "${test_dir}/output" ||
      ! grep -qF "ERROR: Failed to download ${curl_failure_asset}" "${test_dir}/output" ||
      ! grep -qF "(HTTP 000, curl exit 7)." "${test_dir}/output"; then
      TEST_FAILURE_REASON="failed curl output was not included in the installer diagnostics"
      rm -rf "$test_dir"
      return 1
    fi
  fi
  if [ "${#curl_args_files[@]}" -ne "$expected_downloads" ]; then
    TEST_FAILURE_REASON="expected $expected_downloads downloads, got ${#curl_args_files[@]}"
    rm -rf "${test_dir}"
    return 1
  fi
  for curl_args in "${curl_args_files[@]}"; do
    mapfile -t actual_options < "${curl_args}"
    expected_options=("${common_options[@]}")
    case "${actual_options[${#actual_options[@]}-1]}" in
      */awf-linux-*|*/awf-darwin-*) expected_options+=(--speed-limit 1 --speed-time 60) ;;
      *) expected_options+=(--max-time 60) ;;
    esac
    if [ "$expected" = true ] && [[ "${actual_options[${#actual_options[@]}-1]}" != */awf-bundle.js ]]; then
      expected_options+=(--retry-all-errors)
    fi
    for option_index in "${!expected_options[@]}"; do
      if [ "${actual_options[option_index]:-}" != "${expected_options[option_index]}" ]; then
        TEST_FAILURE_REASON="expected curl argument ${expected_options[option_index]} at position ${option_index}"
        rm -rf "${test_dir}"
        return 1
      fi
    done
    # The option list must end here: the next argument is the download target, so any
    # extra retry flag (such as an unconditional --retry-all-errors) is caught.
    if [ "${actual_options[${#expected_options[@]}]:-}" != "-o" ]; then
      TEST_FAILURE_REASON="expected -o at position ${#expected_options[@]}, got ${actual_options[${#expected_options[@]}]:-<none>}"
      rm -rf "${test_dir}"
      return 1
    fi
    if [ "${actual_options[${#expected_options[@]}+2]:-}" != "--write-out" ] ||
      [ "${actual_options[${#expected_options[@]}+3]:-}" != '%{http_code}' ]; then
      TEST_FAILURE_REASON="download did not capture the final HTTP status"
      rm -rf "${test_dir}"
      return 1
    fi
  done
  rm -rf "${test_dir}"
}

if test_curl_retry_all_errors '--retry-all-errors' true; then
  pass "supported curl receives --retry-all-errors"
else
  fail "supported curl retry options were incorrect" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '' true true '--retry-all-errors'; then
  pass "curl help fallback detects --retry-all-errors"
else
  fail "curl help fallback retry options were incorrect" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '' true false '--retry-all-errors'; then
  pass "curl help fallback detects an option missing from help all"
else
  fail "curl help fallback did not detect an option missing from help all" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '' false; then
  pass "unsupported curl omits --retry-all-errors"
else
  fail "unsupported curl retry options were incorrect" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v24.0.0; then
  pass "optional bundle uses standard retries without retrying HTTP 404"
else
  fail "optional bundle retry options were incorrect" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v18.0.0 Darwin; then
  pass "macOS binary uses a stall timeout without a total transfer limit"
else
  fail "macOS binary timeout options were incorrect" "${TEST_FAILURE_REASON}"
fi
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v24.0.0 Linux v0.29.5; then
  pass "helper-capable bundle installs using checksums without github.com API access"
else
  fail "modern release bundle verification failed" "$TEST_FAILURE_REASON"
fi
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v18.0.0 Linux v0.29.5; then
  pass "helper-capable binary installs using checksums without github.com API access"
else
  fail "modern release binary verification failed" "$TEST_FAILURE_REASON"
fi
for release_version in v0.29.11 v0.29.14; do
  for node_version in v24.0.0 v18.0.0; do
    if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' "$node_version" Linux "$release_version"; then
      pass "$release_version installs on ghe.com without github.com API access with $node_version"
    else
      fail "Enterprise release installation failed" "$TEST_FAILURE_REASON"
    fi
  done
done
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v24.0.0 Linux v0.29.5 awf-bundle.js; then
  pass "optional bundle failure diagnostics are retained before fallback"
else
  fail "optional bundle failure diagnostics were not preserved" "$TEST_FAILURE_REASON"
fi
if test_curl_retry_all_errors '--retry-all-errors' true false '--retry-all-errors' v24.0.0 Linux v0.28.62 checksums.txt true; then
  pass "required download failure diagnostics include the curl error and exit status"
else
  fail "required download failure diagnostics were incomplete" "$TEST_FAILURE_REASON"
fi

# Test 7: warning emitted when GITHUB_PATH is unset in rootless mode
echo "Test 10: warning emitted when GITHUB_PATH is unset in rootless mode..."
warning_output=$(bash -c '
  AWF_INSTALL_DIR="${HOME}/.local/bin"
  ROOTLESS=true
  unset GITHUB_PATH
  if [ "$ROOTLESS" = "true" ]; then
    if [ -n "${GITHUB_PATH:-}" ]; then
      echo "${AWF_INSTALL_DIR}" >> "${GITHUB_PATH}"
    else
      echo "WARNING: --rootless install complete but \$GITHUB_PATH is unset; add ${AWF_INSTALL_DIR} to PATH manually" >&2
    fi
  fi
' 2>&1)
if echo "$warning_output" | grep -q "WARNING"; then
  pass "WARNING emitted when GITHUB_PATH is unset"
else
  fail "No WARNING when GITHUB_PATH is unset" "$warning_output"
fi

echo
echo "Tests passed: $TESTS_PASSED"
echo "Tests failed: $TESTS_FAILED"

if [ "$TESTS_FAILED" -gt 0 ]; then
  exit 1
fi

echo "✓ All tests passed!"
