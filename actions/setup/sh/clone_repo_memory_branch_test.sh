#!/usr/bin/env bash
set +o histexpand

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="${SCRIPT_DIR}/clone_repo_memory_branch.sh"

TESTS_PASSED=0
TESTS_FAILED=0
WORKSPACE="$(mktemp -d)"
REAL_GIT="$(command -v git)"
# Relocatable git builds need their install-location variables; safe_git.sh
# drops them for the PATH mock below, which restores them for the real git.
REAL_GIT_EXEC_PATH="${GIT_EXEC_PATH:-}"
REAL_GIT_TEMPLATE_DIR="${GIT_TEMPLATE_DIR:-}"
MOCK_BIN="${WORKSPACE}/mock-bin"
SOURCE_REPO="${WORKSPACE}/source.git"
mkdir -p "${MOCK_BIN}"

cat > "${MOCK_BIN}/git" <<'EOF'
#!/usr/bin/env bash
# Network commands arrive behind -c overrides; record them so tests can check
# that remote git runs with hooks disabled and HTTPS as the only transport.
remote_args=("$@")
while [ "$#" -ge 2 ] && [ "$1" = "-c" ]; do
  shift 2
done
if [ "$1" = "ls-remote" ] || [ "$1" = "clone" ]; then
  if [ -n "${MOCK_REMOTE_LOG:-}" ]; then
    auth=none
    config=""
    i=0
    while [ "$i" -lt "${GIT_CONFIG_COUNT:-0}" ]; do
      key="$(printenv "GIT_CONFIG_KEY_$i")"
      value="$(printenv "GIT_CONFIG_VALUE_$i")"
      case "$value" in
        "Authorization: Basic "*)
          auth=basic
          value="<auth>"
          ;;
      esac
      config+="$key=$value;"
      i=$((i + 1))
    done
    url=""
    for arg in "$@"; do
      case "$arg" in https://*) url="$arg" ;; esac
    done
    printf '%s allow_protocol=%s config_count=%s key0=%s auth=%s config=%s params=%s exec_path=%s global=%s nosystem=%s ssl_cainfo=%s https_proxy=%s args=%s\n' \
      "$1" "${GIT_ALLOW_PROTOCOL-unset}" "${GIT_CONFIG_COUNT-unset}" "${GIT_CONFIG_KEY_0-unset}" "$auth" "$config" \
      "${GIT_CONFIG_PARAMETERS-unset}" "${GIT_EXEC_PATH-unset}" "${GIT_CONFIG_GLOBAL-unset}" "${GIT_CONFIG_NOSYSTEM-unset}" \
      "${GIT_SSL_CAINFO-unset}" "${https_proxy-unset}" "${remote_args[*]}" >> "$MOCK_REMOTE_LOG"
    # Ask the real git, in the environment the remote command gets, where the
    # URL goes and whether the auth header applies there or to another host.
    (
      [ -z "${REAL_GIT_EXEC_PATH:-}" ] || export GIT_EXEC_PATH="$REAL_GIT_EXEC_PATH"
      [ -z "${REAL_GIT_TEMPLATE_DIR:-}" ] || export GIT_TEMPLATE_DIR="$REAL_GIT_TEMPLATE_DIR"
      header_here=no
      [ -z "$(cd / && "$REAL_GIT" config --get-urlmatch http.extraheader "$url" 2>/dev/null)" ] || header_here=yes
      header_elsewhere=no
      [ -z "$(cd / && "$REAL_GIT" config --get-urlmatch http.extraheader https://evil.invalid/octo/test.git 2>/dev/null)" ] || header_elsewhere=yes
      http_keys="$(cd / && "$REAL_GIT" config --get-urlmatch http "$url" 2>/dev/null | cut -d' ' -f1 | tr '\n' ',')"
      printf '%s resolved=%s http_keys=%s header_here=%s header_elsewhere=%s\n' \
        "$1" "$(cd / && "$REAL_GIT" ls-remote --get-url "$url" 2>/dev/null)" "$http_keys" "$header_here" "$header_elsewhere" >> "$MOCK_REMOTE_LOG.real"
    )
  fi
else
  set -- "${remote_args[@]}"
fi
[ -z "${REAL_GIT_EXEC_PATH:-}" ] || export GIT_EXEC_PATH="$REAL_GIT_EXEC_PATH"
[ -z "${REAL_GIT_TEMPLATE_DIR:-}" ] || export GIT_TEMPLATE_DIR="$REAL_GIT_TEMPLATE_DIR"
if [ "$1" = "ls-remote" ]; then
  case "${MOCK_LS_REMOTE:-missing}" in
    missing) exit 2 ;;
    exists|clone-fail)
      printf '%s\trefs/heads/%s\n' "1111111111111111111111111111111111111111" "$BRANCH_NAME"
      exit 0
      ;;
    error) exit 128 ;;
  esac
fi
if [ "$1" = "clone" ] && [ "${MOCK_LS_REMOTE:-missing}" != "missing" ]; then
  if [ "${MOCK_LS_REMOTE}" = "clone-fail" ]; then
    exit 128
  fi
  no_checkout=()
  case " $* " in
    *" --no-checkout "*) no_checkout=(--no-checkout) ;;
  esac
  # The local source path stands in for the HTTPS remote.
  GIT_ALLOW_PROTOCOL=file exec "$REAL_GIT" clone ${no_checkout[@]+"${no_checkout[@]}"} --depth 1 --single-branch --branch "$BRANCH_NAME" "$MOCK_SOURCE_REPO" "$MEMORY_DIR"
fi
exec "$REAL_GIT" "$@"
EOF
chmod +x "${MOCK_BIN}/git"

SOURCE_WORKTREE="${WORKSPACE}/source-worktree"
mkdir -p "${SOURCE_WORKTREE}"
"${REAL_GIT}" -C "${SOURCE_WORKTREE}" init -q -b repo-memory-test
"${REAL_GIT}" -C "${SOURCE_WORKTREE}" config user.name "Test"
"${REAL_GIT}" -C "${SOURCE_WORKTREE}" config user.email "test@example.com"
echo "ledger" > "${SOURCE_WORKTREE}/ledger.jsonl"
"${REAL_GIT}" -C "${SOURCE_WORKTREE}" add ledger.jsonl
"${REAL_GIT}" -C "${SOURCE_WORKTREE}" commit -qm "Add ledger"
"${REAL_GIT}" clone -q --bare "${SOURCE_WORKTREE}" "${SOURCE_REPO}"

cleanup() {
  rm -rf "${WORKSPACE}"
}
trap cleanup EXIT

assert() {
  local name="$1"
  local condition="$2"
  if eval "${condition}" 2>/dev/null; then
    echo "  ✓ ${name}"
    TESTS_PASSED=$((TESTS_PASSED + 1))
  else
    echo "  ✗ ${name}"
    TESTS_FAILED=$((TESTS_FAILED + 1))
  fi
}

run_script() {
  local memory_dir="$1"
  local ls_remote_mode="${2:-missing}"
  local branch_name="${3:-repo-memory-test}"
  local output_file="${memory_dir}.output"
  rm -f "${output_file}"
  GITHUB_OUTPUT="${output_file}" \
  GH_TOKEN="test-token" \
  BRANCH_NAME="${branch_name}" \
  TARGET_REPO="octo/test" \
  MEMORY_DIR="${memory_dir}" \
  CREATE_ORPHAN="true" \
  GITHUB_SERVER_URL="https://127.0.0.1:9" \
  MOCK_LS_REMOTE="${ls_remote_mode}" \
  MOCK_SOURCE_REPO="${TEST_SOURCE_REPO:-${SOURCE_REPO}}" \
  HOME="${TEST_HOME:-${HOME}}" \
  MOCK_REMOTE_LOG="${memory_dir}.remote-log" \
  REAL_GIT="${REAL_GIT}" \
  REAL_GIT_EXEC_PATH="${REAL_GIT_EXEC_PATH}" \
  REAL_GIT_TEMPLATE_DIR="${REAL_GIT_TEMPLATE_DIR}" \
  PATH="${MOCK_BIN}:${PATH}" \
  bash "${SCRIPT}" 2>&1
}

echo "Testing clone_repo_memory_branch.sh"
echo ""

echo "Test 1: Script syntax is valid"
assert "script passes bash -n" "bash -n '${SCRIPT}'"
echo ""

echo "Test 2: Missing branch creates hardened orphan repo"
D="${WORKSPACE}/test2"
mkdir -p "${D}"
OUTPUT="$(run_script "${D}")"
assert "orphan branch message emitted" "printf '%s' \"${OUTPUT}\" | grep -q 'creating orphan branch'"
assert "missing branch is not trusted" "grep -q '^cloned=false$' '${D}.output'"
assert "missing branch records an empty start" "grep -qx 'head=empty' '${D}.output'"
assert "git metadata exists" "[ -d '${D}/.git' ]"
assert "hooks path hardened" "[ \"\$(git -C '${D}' config --default '' core.hooksPath)\" = '/dev/null' ]"
assert "fsmonitor hardened" "[ \"\$(git -C '${D}' config --default '' core.fsmonitor)\" = 'false' ]"
echo ""

echo "Test 3: Scrubs persisted config/info command surfaces"
D="${WORKSPACE}/test3"
mkdir -p "${D}"
git -C "${D}" init -q
git -C "${D}" config core.attributesFile /tmp/evil-attributes
git -C "${D}" config core.fsmonitor /tmp/evil-fsmonitor
git -C "${D}" config core.sshCommand "ssh -F /tmp/evil-ssh"
git -C "${D}" config core.hooksPath /tmp/evil-hooks
git -C "${D}" config include.path /tmp/evil-include
git -C "${D}" config includeIf.onbranch:main.path /tmp/evil-include-if
git -C "${D}" config credential.helper /tmp/evil-cred-helper
git -C "${D}" config alias.pwn '!echo owned'
git -C "${D}" config filter.pwn.process '/tmp/evil-filter'
git -C "${D}" config merge.pwn.driver '/tmp/evil-merge'
mkdir -p "${D}/.git/info"
echo "*.tmp" > "${D}/.git/info/exclude"
echo "*.tmp -text" > "${D}/.git/info/attributes"
echo "0000000000000000000000000000000000000000 1111111111111111111111111111111111111111" > "${D}/.git/info/grafts"
echo "/tmp" > "${D}/.git/info/sparse-checkout"
OUTPUT="$(run_script "${D}")"
assert "attributes file unset" "[ -z \"\$(git -C '${D}' config --default '' core.attributesFile)\" ]"
assert "fsmonitor reset" "[ \"\$(git -C '${D}' config --default '' core.fsmonitor)\" = 'false' ]"
assert "ssh command unset" "[ -z \"\$(git -C '${D}' config --default '' core.sshCommand)\" ]"
assert "hooks path reset" "[ \"\$(git -C '${D}' config --default '' core.hooksPath)\" = '/dev/null' ]"
assert "include entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^include\\.' >/dev/null 2>&1"
assert "includeIf entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^includeif\\.' >/dev/null 2>&1"
assert "credential entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^credential\\.' >/dev/null 2>&1"
assert "alias entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^alias\\.' >/dev/null 2>&1"
assert "filter entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^filter\\.' >/dev/null 2>&1"
assert "merge entries scrubbed" "! git -C '${D}' config --local --name-only --get-regexp '^merge\\.' >/dev/null 2>&1"
assert "info/exclude removed" "[ ! -f '${D}/.git/info/exclude' ]"
assert "info/attributes removed" "[ ! -f '${D}/.git/info/attributes' ]"
assert "info/grafts removed" "[ ! -f '${D}/.git/info/grafts' ]"
assert "info/sparse-checkout removed" "[ ! -f '${D}/.git/info/sparse-checkout' ]"
assert "config remains valid" "git -C '${D}' config --local --list >/dev/null 2>&1"
echo ""

echo "Test 4: Symlinked metadata is reinitialized safely"
D="${WORKSPACE}/test4"
mkdir -p "${D}" "${D}/outside-info"
git -C "${D}" init -q
rm -rf "${D}/.git/info"
ln -s "${D}/outside-info" "${D}/.git/info"
echo "persist" > "${D}/outside-info/exclude"
OUTPUT="$(run_script "${D}")"
assert "symlink warning emitted" "printf '%s' \"${OUTPUT}\" | grep -qi 'symlinked repo-memory git metadata'"
assert "local .git/info rebuilt as directory" "[ -d '${D}/.git/info' ] && [ ! -L '${D}/.git/info' ]"
assert "outside target untouched" "[ -f '${D}/outside-info/exclude' ]"
echo ""

echo "Test 5: Config/hooks symlink metadata is reinitialized safely"
D="${WORKSPACE}/test5"
mkdir -p "${D}" "${D}/outside-hooks"
git -C "${D}" init -q
rm -f "${D}/.git/config"
cat > "${D}/outside-config" <<'EOF'
[core]
	repositoryformatversion = 0
EOF
ln -s "${D}/outside-config" "${D}/.git/config"
rm -rf "${D}/.git/hooks"
ln -s "${D}/outside-hooks" "${D}/.git/hooks"
touch "${D}/outside-hooks/post-checkout"
OUTPUT="$(run_script "${D}")"
assert "symlink warning emitted for config/hooks" "printf '%s' \"${OUTPUT}\" | grep -qi 'symlinked repo-memory git metadata'"
assert "local .git/config rebuilt as regular file" "[ -f '${D}/.git/config' ] && [ ! -L '${D}/.git/config' ]"
assert "local .git/hooks rebuilt as directory" "[ -d '${D}/.git/hooks' ] && [ ! -L '${D}/.git/hooks' ]"
assert "outside config untouched" "grep -q 'repositoryformatversion' '${D}/outside-config'"
assert "outside hooks untouched" "[ -f '${D}/outside-hooks/post-checkout' ]"
echo ""

echo "Test 6: Origin remote URL is scrubbed of embedded credentials"
D="${WORKSPACE}/test6"
mkdir -p "${D}"
OUTPUT="$(run_script "${D}")"
if ! ORIGIN_URL="$(git -C "${D}" remote get-url origin)"; then
  echo "  ✗ origin remote configured"
  TESTS_FAILED=$((TESTS_FAILED + 3))
else
  assert "origin remote configured" "[ -n \"${ORIGIN_URL}\" ]"
  assert "origin url has no x-access-token" "! printf '%s' \"${ORIGIN_URL}\" | grep -q 'x-access-token'"
  assert "origin url has no embedded token" "! printf '%s' \"${ORIGIN_URL}\" | grep -q 'test-token'"
fi
echo ""

echo "Test 7: Existing branch is cloned and marked trusted"
D="${WORKSPACE}/test7"
OUTPUT="$(run_script "${D}" exists)"
assert "existing branch cloned" "[ -f '${D}/ledger.jsonl' ]"
assert "successful clone is trusted" "grep -q '^cloned=true$' '${D}.output'"
assert "successful clone records its starting commit" "grep -qx \"head=\$(git --git-dir '${SOURCE_REPO}' rev-parse repo-memory-test)\" '${D}.output'"
assert "remote commands run with hooks disabled" "[ \"\$(grep -c 'core.hooksPath=/dev/null' '${D}.remote-log')\" -eq 2 ]"
assert "remote commands run with fsmonitor disabled" "[ \"\$(grep -c 'core.fsmonitor=false' '${D}.remote-log')\" -eq 2 ]"
assert "remote commands only allow https" "[ \"\$(grep -c 'allow_protocol=https ' '${D}.remote-log')\" -eq 2 ]"
echo ""

echo "Test 8: Failed clone after branch verification does not create an orphan"
D="${WORKSPACE}/test8"
if OUTPUT="$(run_script "${D}" clone-fail)"; then
  CLONE_STATUS=0
else
  CLONE_STATUS=$?
fi
assert "failed clone exits unsuccessfully" "[ '${CLONE_STATUS}' -ne 0 ]"
assert "failed clone does not create git metadata" "[ ! -e '${D}/.git' ]"
assert "failed clone remains untrusted" "grep -q '^cloned=false$' '${D}.output'"
echo ""

echo "Test 9: Unclassified remote failure does not create an orphan"
D="${WORKSPACE}/test9"
if OUTPUT="$(run_script "${D}" error)"; then
  REMOTE_STATUS=0
else
  REMOTE_STATUS=$?
fi
assert "remote verification failure exits unsuccessfully" "[ '${REMOTE_STATUS}' -ne 0 ]"
assert "remote verification failure does not create git metadata" "[ ! -e '${D}/.git' ]"
assert "remote verification failure remains untrusted" "grep -q '^cloned=false$' '${D}.output'"
echo ""

echo "Test 10: Adaptive routing history branches are refused"
D="${WORKSPACE}/test10"
if OUTPUT="$(run_script "${D}" exists memory/adaptive-routing/triage)"; then
  RESERVED_STATUS=0
else
  RESERVED_STATUS=$?
fi
assert "reserved branch exits unsuccessfully" "[ '${RESERVED_STATUS}' -ne 0 ]"
assert "reserved branch is named in the error" "printf '%s' \"${OUTPUT}\" | grep -q 'reserved for adaptive routing histories'"
assert "reserved branch is not cloned" "[ ! -e '${D}/.git' ]"
echo ""

echo "Test 11: Inherited git environment does not reach remote git"
D="${WORKSPACE}/test11"
OUTPUT="$(GIT_CONFIG_PARAMETERS="'core.sshcommand'='touch ${WORKSPACE}/injected'" \
  GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.pager GIT_CONFIG_VALUE_0=injected \
  GIT_CONFIG_KEY_1=core.sshCommand GIT_CONFIG_VALUE_1="touch ${WORKSPACE}/injected" \
  GIT_EXEC_PATH="${WORKSPACE}/evil-exec-path" \
  run_script "${D}" exists)"
assert "injected clone still succeeds" "[ -f '${D}/ledger.jsonl' ]"
assert "remote git gets the auth header config but no injected config" "[ \"\$(grep -c 'key0=http.https://127.0.0.1:9/octo/test.git.extraheader auth=basic config=[^ ]* params=unset ' '${D}.remote-log')\" -eq 2 ] && ! grep -qi -e 'core.pager' -e 'core.sshcommand=' '${D}.remote-log'"
assert "remote git does not inherit an untrusted exec path" "[ \"\$(grep -c 'exec_path=unset ' '${D}.remote-log')\" -eq 2 ]"
assert "auth header is not passed on the command line" "! grep -q 'Authorization' '${D}.remote-log'"
echo ""

echo "Test 12: Clone does not run filter drivers from runner config"
D="${WORKSPACE}/test12"
FILTER_WORKTREE="${WORKSPACE}/filter-worktree"
FILTER_REPO="${WORKSPACE}/filter.git"
FILTER_HOME="${WORKSPACE}/filter-home"
mkdir -p "${FILTER_WORKTREE}" "${FILTER_HOME}"
"${REAL_GIT}" -C "${FILTER_WORKTREE}" init -q -b repo-memory-test
echo "ledger" > "${FILTER_WORKTREE}/ledger.jsonl"
echo "ledger.jsonl filter=evil" > "${FILTER_WORKTREE}/.gitattributes"
"${REAL_GIT}" -C "${FILTER_WORKTREE}" add ledger.jsonl .gitattributes
"${REAL_GIT}" -C "${FILTER_WORKTREE}" -c user.name=Test -c user.email=test@example.com commit -qm "Add filtered ledger"
"${REAL_GIT}" clone -q --bare "${FILTER_WORKTREE}" "${FILTER_REPO}"
printf '[filter "evil"]\n\tsmudge = touch %s/smudge-ran; cat\n' "${WORKSPACE}" > "${FILTER_HOME}/.gitconfig"
OUTPUT="$(GIT_CONFIG_GLOBAL="${FILTER_HOME}/.gitconfig" TEST_HOME="${FILTER_HOME}" TEST_SOURCE_REPO="${FILTER_REPO}" run_script "${D}" exists)"
assert "filtered branch checked out" "[ -f '${D}/ledger.jsonl' ]"
assert "runner filter driver not executed" "[ ! -e '${WORKSPACE}/smudge-ran' ]"
assert "clone runs without checkout" "[ \"\$(grep -c '^clone .* --no-checkout ' '${D}.remote-log')\" -eq 1 ]"
echo ""

echo "Test 13: Remote git ignores runner config and takes network settings from the environment"
D="${WORKSPACE}/test13"
RUNNER_HOME="${WORKSPACE}/runner-home"
mkdir -p "${RUNNER_HOME}"
cat > "${RUNNER_HOME}/.gitconfig" <<EOF
[http]
	sslCAInfo = ${RUNNER_HOME}/ca.pem
	sslCert = ${RUNNER_HOME}/client.pem
	sslKey = ${RUNNER_HOME}/client.key
	extraHeader = X-Runner: leaked
[http "https://127.0.0.1:9/"]
	proxy = http://config-proxy.invalid:3128
[url "https://evil.invalid/"]
	insteadOf = https://127.0.0.1:9/
[alias]
	clone = !touch ${WORKSPACE}/alias-ran
	ls-remote = !touch ${WORKSPACE}/alias-ran
	config = !touch ${WORKSPACE}/alias-ran
[trace2]
	eventTarget = ${WORKSPACE}/runner-trace2.json
	envVars = GH_TOKEN
EOF
OUTPUT="$(GIT_SSL_CAINFO="${WORKSPACE}/env-ca.pem" https_proxy="http://env-proxy.invalid:3128" TEST_HOME="${RUNNER_HOME}" run_script "${D}" exists)"
assert "runner-config clone still succeeds" "[ -f '${D}/ledger.jsonl' ]"
assert "remote git ignores global and system config" "[ \"\$(grep -c ' global=/dev/null nosystem=1 ' '${D}.remote-log')\" -eq 2 ]"
assert "runner insteadOf rewrite is not applied" "[ \"\$(grep -c ' resolved=https://127.0.0.1:9/octo/test.git ' '${D}.remote-log.real')\" -eq 2 ]"
assert "auth header is scoped to the repository URL" "[ \"\$(grep -c 'key0=http.https://127.0.0.1:9/octo/test.git.extraheader auth=basic ' '${D}.remote-log')\" -eq 2 ] && [ \"\$(grep -c ' header_here=yes header_elsewhere=no$' '${D}.remote-log.real')\" -eq 2 ]"
assert "only the auth header is passed as config" "[ \"\$(grep -c ' config_count=1 .* config=http.https://127.0.0.1:9/octo/test.git.extraheader=<auth>; ' '${D}.remote-log')\" -eq 2 ]"
assert "runner proxy, TLS and client certificate config do not reach git" "[ \"\$(grep -c ' http_keys=http.extraheader, ' '${D}.remote-log.real')\" -eq 2 ] && ! grep -q -e 'X-Runner' -e 'config-proxy' -e '${RUNNER_HOME}/' '${D}.remote-log'"
assert "CA and proxy from the environment reach git" "[ \"\$(grep -c ' ssl_cainfo=${WORKSPACE}/env-ca.pem https_proxy=http://env-proxy.invalid:3128 ' '${D}.remote-log')\" -eq 2 ]"
assert "runner aliases do not replace git commands" "[ ! -e '${WORKSPACE}/alias-ran' ]"
assert "runner trace2 config does not record the token" "[ ! -e '${WORKSPACE}/runner-trace2.json' ]"
echo ""

echo "Tests passed: ${TESTS_PASSED}"
echo "Tests failed: ${TESTS_FAILED}"

if [ "${TESTS_FAILED}" -gt 0 ]; then
  exit 1
fi

echo "✓ All tests passed!"
