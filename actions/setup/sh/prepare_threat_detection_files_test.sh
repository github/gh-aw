#!/usr/bin/env bash
set +o histexpand

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PREPARE_SCRIPT="${SCRIPT_DIR}/prepare_threat_detection_files.sh"
WRAPPER_SCRIPT="${SCRIPT_DIR}/prepare_detection_inputs.sh"
RESTORE_SCRIPT="${SCRIPT_DIR}/restore_detection_activation_metadata.sh"
TEST_ROOT="${PWD}/.prepare-detection-test-$$"
mkdir "${TEST_ROOT}"
trap 'rm -rf "${TEST_ROOT}"' EXIT

TESTS_PASSED=0
TESTS_FAILED=0

pass() { echo "PASS: $1"; TESTS_PASSED=$((TESTS_PASSED + 1)); }
fail() { echo "FAIL: $1"; echo "  $2"; TESTS_FAILED=$((TESTS_FAILED + 1)); }

assert_file_content() {
  local description="$1"
  local path="$2"
  local expected="$3"

  if [ ! -f "${path}" ]; then
    fail "${description}" "missing file: ${path}"
  elif [ "$(cat "${path}")" != "${expected}" ]; then
    fail "${description}" "unexpected content in ${path}"
  else
    pass "${description}"
  fi
}

test_stages_detection_inputs() {
  local sandbox
  sandbox="${TEST_ROOT}/stages"
  local activation_dir="${sandbox}/activation"
  local source_dir="${sandbox}/gh-aw"
  local detection_dir="${source_dir}/threat-detection"
  local input_dir="${source_dir}/threat-detection-inputs"

  mkdir -p "${activation_dir}/aw-prompts" "${source_dir}/aw-prompts" "${source_dir}/comment-memory" "${detection_dir}"
  printf 'prompt\n' >"${activation_dir}/aw-prompts/prompt.txt"
  printf 'template\n' >"${activation_dir}/aw-prompts/prompt-template.txt"
  printf '{"imports":[]}\n' >"${activation_dir}/aw-prompts/prompt-import-tree.json"
  printf '{"engine":"copilot"}\n' >"${activation_dir}/aw_info.json"
  printf 'diagnostic prompt\n' >"${source_dir}/aw-prompts/prompt.txt"
  printf '{"output":"done"}\n' >"${source_dir}/agent_output.json"
  printf 'memory\n' >"${source_dir}/comment-memory/context.md"
  printf 'ignored\n' >"${source_dir}/comment-memory/context.txt"
  printf 'patch\n' >"${source_dir}/aw-test.patch"
  printf 'bundle\n' >"${source_dir}/aw-test.bundle"
  local claim
  claim="$(printf '%064d' 1)"
  mkdir -p "${source_dir}/claims/${claim}"
  printf 'claim patch\n' >"${source_dir}/claims/${claim}/aw-test.patch"
  printf 'claim bundle\n' >"${source_dir}/claims/${claim}/aw-test.bundle"
  printf '{"verdict":"do not expose"}\n' >"${detection_dir}/detection_result.json"
  printf '{"evidence":"do not expose"}\n' >"${detection_dir}/execution.json"
  mkdir -p "${detection_dir}/sandbox/firewall"
  printf 'firewall log\n' >"${detection_dir}/sandbox/firewall/access.log"

  local output
  if ! output="$(ACTIVATION_DOWNLOAD_OUTCOME=success bash "${WRAPPER_SCRIPT}" "${activation_dir}" "${source_dir}" 2>&1)"; then
    fail "stages detection inputs" "script failed: ${output}"
    rm -rf "${sandbox}"
    return
  fi

  assert_file_content "copies prompt" "${detection_dir}/aw-prompts/prompt.txt" "prompt"
  assert_file_content "copies prompt template" "${detection_dir}/aw-prompts/prompt-template.txt" "template"
  assert_file_content "copies prompt import tree" "${detection_dir}/aw-prompts/prompt-import-tree.json" '{"imports":[]}'
  assert_file_content "copies workflow information" "${detection_dir}/aw_info.json" '{"engine":"copilot"}'
  assert_file_content "copies agent output" "${detection_dir}/agent_output.json" '{"output":"done"}'
  assert_file_content "copies markdown comment memory" "${detection_dir}/comment-memory/context.md" "memory"
  assert_file_content "copies patch artifact" "${detection_dir}/aw-test.patch" "patch"
  assert_file_content "copies bundle artifact" "${detection_dir}/aw-test.bundle" "bundle"
  assert_file_content "stages agent output in isolated input directory" "${input_dir}/agent_output.json" '{"output":"done"}'
  assert_file_content "stages workflow information in isolated input directory" "${input_dir}/aw_info.json" '{"engine":"copilot"}'
  assert_file_content "stages patch in isolated input directory" "${input_dir}/aw-test.patch" "patch"
  assert_file_content "stages bundle in isolated input directory" "${input_dir}/aw-test.bundle" "bundle"
  assert_file_content "stages claim patch" "${input_dir}/claims/${claim}/aw-test.patch" "claim patch"
  assert_file_content "stages claim bundle" "${input_dir}/claims/${claim}/aw-test.bundle" "claim bundle"
  assert_file_content "stages prompt in isolated input directory" "${input_dir}/aw-prompts/prompt.txt" "prompt"
  assert_file_content "stages comment memory in isolated input directory" "${input_dir}/comment-memory/context.md" "memory"
  if [ -e "${input_dir}/detection_result.json" ] || [ -e "${input_dir}/execution.json" ] || [ -e "${input_dir}/sandbox/firewall/access.log" ]; then
    fail "excludes verdict, evidence, and firewall files from allowed inputs" "sensitive detection outputs were staged"
  else
    pass "excludes verdict, evidence, and firewall files from allowed inputs"
  fi

  if [ -e "${detection_dir}/comment-memory/context.txt" ]; then
    fail "ignores non-markdown comment memory" "context.txt was copied"
  else
    pass "ignores non-markdown comment memory"
  fi

  rm -rf "${sandbox}"
}

test_fails_without_activation_prompt() {
  local sandbox
  sandbox="${TEST_ROOT}/missing-prompt"
  local source_dir="${sandbox}/gh-aw"
  mkdir -p "${source_dir}/aw-prompts"
  printf 'diagnostic prompt\n' >"${source_dir}/aw-prompts/prompt.txt"

  local output
  if output="$(bash "${PREPARE_SCRIPT}" "${sandbox}/activation" "${source_dir}" 2>&1)"; then
    fail "requires activation prompt" "script succeeded with only the agent prompt"
  elif [[ "${output}" != *"Missing or invalid workflow prompt in the activation artifact"* ]]; then
    fail "requires activation prompt" "expected an explicit error: ${output}"
  else
    pass "requires activation prompt"
  fi

  rm -rf "${sandbox}"
}

test_no_activation_never_uses_agent_prompt() {
  local sandbox
  sandbox="${TEST_ROOT}/no-activation"
  local source_dir="${sandbox}/gh-aw"
  mkdir -p "${source_dir}/aw-prompts" "${source_dir}/threat-detection/aw-prompts"
  printf 'diagnostic prompt\n' >"${source_dir}/aw-prompts/prompt.txt"
  printf 'stale prompt\n' >"${source_dir}/threat-detection/aw-prompts/prompt.txt"
  printf '{"items":[]}\n' >"${source_dir}/agent_output.json"

  if ! env -u ACTIVATION_DOWNLOAD_OUTCOME bash "${WRAPPER_SCRIPT}" --no-activation "${source_dir}" >/dev/null 2>&1; then
    fail "no-activation mode" "script failed"
  elif [ -e "${source_dir}/threat-detection/aw-prompts/prompt.txt" ] ||
       [ -e "${source_dir}/threat-detection-inputs/aw-prompts/prompt.txt" ]; then
    fail "no-activation mode" "a prompt was staged without an activation artifact"
  elif [ ! -f "${source_dir}/threat-detection-inputs/agent_output.json" ]; then
    fail "no-activation mode" "agent output was not staged"
  else
    pass "no-activation mode stages agent outputs without a prompt"
  fi

  rm -rf "${sandbox}"
}

test_wrapper_rejects_download_failure() {
  local sandbox="${TEST_ROOT}/download-failure"
  local output outcome
  mkdir -p "${sandbox}/threat-detection-inputs"
  printf 'not touched' >"${sandbox}/threat-detection-inputs/sentinel"
  for outcome in failure skipped cancelled ''; do
    if output="$(ACTIVATION_DOWNLOAD_OUTCOME="${outcome}" bash "${WRAPPER_SCRIPT}" "${sandbox}/activation" "${sandbox}" 2>&1)"; then
      fail "rejects download outcome '${outcome}'" "script succeeded"
    elif [[ "${output}" != *"cannot proceed without the activation artifact"* ]]; then
      fail "rejects download outcome '${outcome}'" "unexpected error: ${output}"
    else
      pass "rejects download outcome '${outcome}'"
    fi
  done
  if output="$(env -u ACTIVATION_DOWNLOAD_OUTCOME bash "${WRAPPER_SCRIPT}" "${sandbox}/activation" "${sandbox}" 2>&1)"; then
    fail "rejects unset download outcome" "script succeeded"
  elif [[ "${output}" == *"cannot proceed without the activation artifact"* ]]; then
    pass "rejects unset download outcome"
  else
    fail "rejects unset download outcome" "unexpected error: ${output}"
  fi
  assert_file_content "download failure precedes input cleanup" "${sandbox}/threat-detection-inputs/sentinel" "not touched"
}

test_wrapper_contract_with_old_preparer() {
  local sandbox="${TEST_ROOT}/old-preparer"
  local source_dir="${sandbox}/gh-aw"
  local activation_dir="${sandbox}/activation"
  local mode activation output
  mkdir -p "${sandbox}/actions" "${activation_dir}/aw-prompts"
  cp "${WRAPPER_SCRIPT}" "${sandbox}/actions/"
  printf 'trusted prompt\n' >"${activation_dir}/aw-prompts/prompt.txt"
  cat >"${sandbox}/actions/prepare_threat_detection_files.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
input_dir="$2/threat-detection-inputs"
[[ ! -e "${input_dir}/stale" ]] || exit 91
[[ "${FAKE_MODE}" != missing ]] || exit 0
mkdir -p "${input_dir}/aw-prompts"
case "${FAKE_MODE}" in
  mismatch|unexpected) printf 'agent prompt\n' >"${input_dir}/aw-prompts/prompt.txt" ;;
  empty) : >"${input_dir}/aw-prompts/prompt.txt" ;;
  symlink) ln -s "$1/aw-prompts/prompt.txt" "${input_dir}/aw-prompts/prompt.txt" ;;
  dangling) ln -s missing "${input_dir}/aw-prompts/prompt.txt" ;;
  failure) exit 92 ;;
esac
EOF
  for mode in missing mismatch empty symlink dangling failure unexpected; do
    activation="${activation_dir}"
    [[ "${mode}" != unexpected ]] || activation=--no-activation
    mkdir -p "${source_dir}/threat-detection-inputs"
    printf 'stale' >"${source_dir}/threat-detection-inputs/stale"
    if output="$(FAKE_MODE="${mode}" ACTIVATION_DOWNLOAD_OUTCOME=success bash "${sandbox}/actions/prepare_detection_inputs.sh" "${activation}" "${source_dir}" 2>&1)"; then
      fail "rejects old preparer (${mode})" "script succeeded"
    elif [[ "${mode}" == failure || "${output}" == *"setup action revision is incompatible"* ]]; then
      pass "rejects old preparer (${mode})"
    else
      fail "rejects old preparer (${mode})" "unexpected error: ${output}"
    fi
  done
  # With no activation, a legacy no-op must still create an isolated input directory.
  if output="$(FAKE_MODE=missing bash "${sandbox}/actions/prepare_detection_inputs.sh" --no-activation "${source_dir}" 2>&1)"; then
    fail "rejects missing no-activation inputs" "script succeeded"
  elif [[ "${output}" == *"setup action revision is incompatible"* ]]; then
    pass "rejects missing no-activation inputs"
  else
    fail "rejects missing no-activation inputs" "unexpected error: ${output}"
  fi
  if output="$(FAKE_MODE=dangling bash "${sandbox}/actions/prepare_detection_inputs.sh" --no-activation "${source_dir}" 2>&1)"; then
    fail "rejects dangling no-activation prompt" "script succeeded"
  elif [[ "${output}" == *"setup action revision is incompatible"* ]]; then
    pass "rejects dangling no-activation prompt"
  else
    fail "rejects dangling no-activation prompt" "unexpected error: ${output}"
  fi
}

test_deferred_values_are_explicit_data() {
  local sandbox="${TEST_ROOT}/deferred"
  local input_dir="${sandbox}/threat-detection-inputs/deferred-prompt-values"
  local payload output
  payload=$'$(touch should-not-exist) `id` "quotes" \\\nnext\n\n'
  if ! output="$(env -u GH_AW_DEFERRED_UNSET GH_AW_DEFERRED_VALUE="${payload}" GH_AW_DEFERRED_EMPTY='' \
    GH_AW_DEFERRED_SECRET='never stage' UNRELATED_SECRET='never stage' \
    bash "${WRAPPER_SCRIPT}" --no-activation "${sandbox}" GH_AW_DEFERRED_VALUE GH_AW_DEFERRED_EMPTY GH_AW_DEFERRED_UNSET 2>&1)"; then
    fail "stages explicit deferred values" "${output}"
    return
  fi
  printf '%s' "${payload}" >"${sandbox}/expected"
  if cmp -s "${sandbox}/expected" "${input_dir}/GH_AW_DEFERRED_VALUE" &&
     [[ -f "${input_dir}/GH_AW_DEFERRED_EMPTY" && ! -s "${input_dir}/GH_AW_DEFERRED_EMPTY" &&
        -f "${input_dir}/GH_AW_DEFERRED_UNSET" && ! -s "${input_dir}/GH_AW_DEFERRED_UNSET" &&
        ! -e "${input_dir}/GH_AW_DEFERRED_SECRET" && ! -e "${input_dir}/UNRELATED_SECRET" ]]; then
    pass "writes only explicit deferred values verbatim, preserving empty and unset values"
  else
    fail "stages explicit deferred values" "contents or allowlist differ"
  fi
  if output="$(bash "${WRAPPER_SCRIPT}" --no-activation "${sandbox}" '../UNRELATED_SECRET' 2>&1)"; then
    fail "rejects invalid deferred name" "script succeeded"
  elif [[ "${output}" == *"Invalid deferred prompt environment variable name"* ]]; then
    pass "rejects invalid deferred name"
  else
    fail "rejects invalid deferred name" "unexpected error: ${output}"
  fi
}

test_metadata_restores_only_regular_files() {
  local sandbox="${TEST_ROOT}/metadata"
  local activation_dir="${sandbox}/activation"
  local source_dir="${sandbox}/gh-aw"
  local mode metadata_file
  for mode in regular symlink dangling directory missing; do
    rm -rf "${sandbox}"
    mkdir -p "${activation_dir}" "${source_dir}/aw_info.json" "${source_dir}/models.json"
    printf 'external data' >"${sandbox}/external"
    for metadata_file in aw_info.json models.json; do
      case "${mode}" in
        regular) printf 'trusted %s' "${metadata_file}" >"${activation_dir}/${metadata_file}" ;;
        symlink) ln -s "${sandbox}/external" "${activation_dir}/${metadata_file}" ;;
        dangling) ln -s missing "${activation_dir}/${metadata_file}" ;;
        directory) mkdir "${activation_dir}/${metadata_file}" ;;
      esac
    done
    if ! bash "${RESTORE_SCRIPT}" "${activation_dir}" "${source_dir}"; then
      fail "restores metadata (${mode})" "script failed"
      continue
    fi
    for metadata_file in aw_info.json models.json; do
      if [[ "${mode}" == regular ]]; then
        assert_file_content "restores trusted ${metadata_file}" "${source_dir}/${metadata_file}" "trusted ${metadata_file}"
      elif [[ -e "${source_dir}/${metadata_file}" || -L "${source_dir}/${metadata_file}" ]]; then
        fail "removes stale ${metadata_file} (${mode})" "untrusted metadata remains"
      else
        pass "removes stale ${metadata_file} (${mode})"
      fi
    done
    assert_file_content "does not alter metadata symlink target (${mode})" "${sandbox}/external" "external data"
  done
}

echo "Running prepare_threat_detection_files.sh tests..."
echo

test_stages_detection_inputs
test_fails_without_activation_prompt
test_no_activation_never_uses_agent_prompt
test_wrapper_rejects_download_failure
test_wrapper_contract_with_old_preparer
test_deferred_values_are_explicit_data
test_metadata_restores_only_regular_files

echo
echo "==============================="
echo "Tests passed: ${TESTS_PASSED}"
echo "Tests failed: ${TESTS_FAILED}"
echo "==============================="

if [ "${TESTS_FAILED}" -gt 0 ]; then
  exit 1
fi
