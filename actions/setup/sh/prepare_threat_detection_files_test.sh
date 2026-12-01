#!/usr/bin/env bash
set +o histexpand

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PREPARE_SCRIPT="${SCRIPT_DIR}/prepare_threat_detection_files.sh"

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
  sandbox="$(mktemp -d)"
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
  printf '{"verdict":"do not expose"}\n' >"${detection_dir}/detection_result.json"
  printf '{"evidence":"do not expose"}\n' >"${detection_dir}/execution.json"
  mkdir -p "${detection_dir}/sandbox/firewall"
  printf 'firewall log\n' >"${detection_dir}/sandbox/firewall/access.log"

  local output
  if ! output="$(bash "${PREPARE_SCRIPT}" "${activation_dir}" "${source_dir}" 2>&1)"; then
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
  sandbox="$(mktemp -d)"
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
  sandbox="$(mktemp -d)"
  local source_dir="${sandbox}/gh-aw"
  mkdir -p "${source_dir}/aw-prompts" "${source_dir}/threat-detection/aw-prompts"
  printf 'diagnostic prompt\n' >"${source_dir}/aw-prompts/prompt.txt"
  printf 'stale prompt\n' >"${source_dir}/threat-detection/aw-prompts/prompt.txt"
  printf '{"items":[]}\n' >"${source_dir}/agent_output.json"

  if ! bash "${PREPARE_SCRIPT}" --no-activation "${source_dir}" >/dev/null 2>&1; then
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

echo "Running prepare_threat_detection_files.sh tests..."
echo

test_stages_detection_inputs
test_fails_without_activation_prompt
test_no_activation_never_uses_agent_prompt

echo
echo "==============================="
echo "Tests passed: ${TESTS_PASSED}"
echo "Tests failed: ${TESTS_FAILED}"
echo "==============================="

if [ "${TESTS_FAILED}" -gt 0 ]; then
  exit 1
fi
