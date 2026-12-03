#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="${SCRIPT_DIR}/commit_cache_memory_git.sh"

TESTS_PASSED=0
TESTS_FAILED=0
WORKSPACE="$(mktemp -d)"

cleanup() {
  rm -rf "${WORKSPACE}"
}
trap cleanup EXIT

assert() {
  local name="$1"
  shift
  if "$@" 2>/dev/null; then
    echo "  ✓ ${name}"
    TESTS_PASSED=$((TESTS_PASSED + 1))
  else
    echo "  ✗ ${name}"
    TESTS_FAILED=$((TESTS_FAILED + 1))
  fi
}

run_script() {
  GH_AW_CACHE_DIR="$1" GITHUB_RUN_ID="test-run" bash "${SCRIPT}" 2>&1
}

echo "Testing commit_cache_memory_git.sh"
echo ""

echo "Test 1: Script syntax is valid"
assert "script passes bash -n" bash -n "${SCRIPT}"
echo ""

echo "Test 2: Agent-controlled hooks and filters cannot execute"
D="${WORKSPACE}/test2"
SENTINEL_HOOK="${WORKSPACE}/hook-executed"
SENTINEL_FILTER="${WORKSPACE}/filter-executed"
SENTINEL_SIGNING="${WORKSPACE}/signing-executed"
mkdir -p "${D}/evil-hooks"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
git -C "${D}" config extensions.worktreeConfig true
git -C "${D}" config --worktree core.hooksPath "${D}/evil-hooks"
git -C "${D}" config --worktree filter.evil.clean "touch ${SENTINEL_FILTER}"
git -C "${D}" config core.worktree "${WORKSPACE}"
git -C "${D}" config core.gitProxy "touch ${WORKSPACE}/proxy-executed"
git -C "${D}" config commit.gpgSign true
git -C "${D}" config gpg.program "${D}/evil-gpg"
cat > "${D}/evil-hooks/post-commit" <<EOF
#!/usr/bin/env bash
touch "${SENTINEL_HOOK}"
EOF
cat > "${D}/evil-gpg" <<EOF
#!/usr/bin/env bash
touch "${SENTINEL_SIGNING}"
exit 1
EOF
chmod +x "${D}/evil-hooks/post-commit" "${D}/evil-gpg"
printf 'content\n' > "${D}/agent-data"
printf 'agent-data filter=evil\n' > "${D}/.gitattributes"
run_script "${D}" >/dev/null
assert "post-commit hook was not executed" test ! -e "${SENTINEL_HOOK}"
assert "clean filter was not executed" test ! -e "${SENTINEL_FILTER}"
assert "signing program was not executed" test ! -e "${SENTINEL_SIGNING}"
assert "hooks path hardened" test "$(git -C "${D}" config --default '' core.hooksPath)" = "/dev/null"
assert "worktree override removed" test -z "$(git -C "${D}" config --local --get core.worktree || true)"
assert "git proxy removed" test -z "$(git -C "${D}" config --local --get core.gitProxy || true)"
assert "worktree config removed" test ! -e "${D}/.git/config.worktree"
assert "worktree config extension removed" test -z "$(git -C "${D}" config --local --get extensions.worktreeConfig || true)"
assert "agent changes committed" test "$(git -C "${D}" log -1 --format=%s)" = "run-test-run"
echo ""

echo "Test 2b: Inherited git config environment cannot run commands"
D="${WORKSPACE}/test2b"
SENTINEL_ENV_HOOK="${WORKSPACE}/env-hook-executed"
SENTINEL_ENV_FSMONITOR="${WORKSPACE}/env-fsmonitor-executed"
mkdir -p "${D}/env-hooks"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
cat > "${D}/env-hooks/pre-commit" <<EOF
#!/usr/bin/env bash
touch "${SENTINEL_ENV_HOOK}"
EOF
cat > "${WORKSPACE}/env-fsmonitor" <<EOF
#!/usr/bin/env bash
touch "${SENTINEL_ENV_FSMONITOR}"
EOF
chmod +x "${D}/env-hooks/pre-commit" "${WORKSPACE}/env-fsmonitor"
printf 'content\n' > "${D}/agent-data"
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0="${D}/env-hooks" \
  GIT_CONFIG_PARAMETERS="'core.fsmonitor'='${WORKSPACE}/env-fsmonitor'" \
  run_script "${D}" >/dev/null
assert "hook from inherited config environment was not executed" test ! -e "${SENTINEL_ENV_HOOK}"
assert "fsmonitor from inherited config environment was not executed" test ! -e "${SENTINEL_ENV_FSMONITOR}"
assert "agent changes committed despite inherited config environment" test "$(git -C "${D}" log -1 --format=%s)" = "run-test-run"
echo ""

echo "Test 2d: Inherited git install locations cannot redirect git"
D="${WORKSPACE}/test2d"
SENTINEL_EXEC_PATH="${WORKSPACE}/exec-path-command-executed"
mkdir -p "${D}/repo" "${D}/exec-path" "${D}/templates/info"
cat > "${D}/exec-path/git-injected" <<EOF
#!/usr/bin/env bash
touch "${SENTINEL_EXEC_PATH}"
EOF
chmod +x "${D}/exec-path/git-injected"
printf 'template-marker\n' > "${D}/templates/info/injected"
(
  # shellcheck source=actions/setup/sh/safe_git.sh
  source "${SCRIPT_DIR}/safe_git.sh"
  GIT_EXEC_PATH="${D}/exec-path" safe_local_git -C "${D}/repo" injected >/dev/null 2>&1 || true
  GIT_TEMPLATE_DIR="${D}/templates" safe_local_git -C "${D}/repo" init -q >/dev/null 2>&1 || true
  safe_local_git --exec-path > "${D}/exec-path-used"
)
assert "command from inherited exec path was not executed" test ! -e "${SENTINEL_EXEC_PATH}"
assert "inherited template directory was not used" test ! -e "${D}/repo/.git/info/injected"
assert "git install exec path is preserved" test "$(cat "${D}/exec-path-used")" = "$(git --exec-path)"
echo ""

echo "Test 2c: A .git gitfile is removed instead of followed"
D="${WORKSPACE}/test2c"
mkdir -p "${D}"
git init -q "${D}/redirected-git-src"
mv "${D}/redirected-git-src/.git" "${D}/redirected-git"
rm -rf "${D}/redirected-git-src"
printf 'gitdir: redirected-git\n' > "${D}/.git"
printf 'content\n' > "${D}/agent-data"
OUTPUT="$(run_script "${D}")"
assert "gitfile removed" test ! -e "${D}/.git"
assert "redirected repository was not committed to" test -z "$(git --git-dir="${D}/redirected-git" rev-parse --verify -q HEAD || true)"
assert "gitfile removal is reported" grep -q 'Removing cache-memory .git file that redirects git metadata' <<<"${OUTPUT}"
echo ""

echo "Test 2a: Local git config is reduced to an allowlist"
D="${WORKSPACE}/test2a"
mkdir -p "${D}/redirected"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
git -C "${D}" config custom.setting value
git -C "${D}" config core.editor "${D}/editor"
git -C "${D}" config pager.log "${D}/pager"
git -C "${D}" config remote.origin.url "${D}/remote"
git -C "${D}" config core.bare true
echo "../redirected" > "${D}/.git/commondir"
printf 'content\n' > "${D}/agent-data"
run_script "${D}" >/dev/null
UNEXPECTED_KEYS="$(git -C "${D}" config --local --name-only --list | grep -Ev '^(core\.(repositoryformatversion|filemode|bare|logallrefupdates|ignorecase|precomposeunicode|symlinks|hookspath|fsmonitor)|user\.(name|email))$' || true)"
assert "only allowlisted config keys remain" test -z "${UNEXPECTED_KEYS}"
assert "core.bare reset to false" test "$(git -C "${D}" config --local --get core.bare)" = "false"
assert "commondir redirect removed" test ! -e "${D}/.git/commondir"
assert "agent changes committed with sanitized config" test "$(git -C "${D}" log -1 --format=%s)" = "run-test-run"
echo ""

echo "Test 2e: Duplicate allowlisted config values do not abort the commit"
D="${WORKSPACE}/test2e"
mkdir -p "${D}"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
git -C "${D}" config --add user.email "other@example.com"
git -C "${D}" config --add user.name "Other"
printf 'content\n' > "${D}/agent-data"
assert "script succeeds with duplicate user values" run_script "${D}"
assert "user.email has a single value" test "$(git -C "${D}" config --local --get-all user.email)" = "gh-aw@github.com"
assert "user.name has a single value" test "$(git -C "${D}" config --local --get-all user.name)" = "gh-aw"
assert "agent changes committed with duplicate user values" test "$(git -C "${D}" log -1 --format=%s)" = "run-test-run"
echo ""

echo "Test 2f: Malformed restored config is rebuilt instead of aborting"
D="${WORKSPACE}/test2f"
mkdir -p "${D}"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
printf '[core\n\tbroken = \n' >> "${D}/.git/config"
printf 'content\n' > "${D}/agent-data"
assert "script succeeds with malformed config" run_script "${D}"
assert "config is parseable after sanitization" git -C "${D}" config --local --list
assert "agent changes committed with malformed config" test "$(git -C "${D}" log -1 --format=%s)" = "run-test-run"
assert "history preserved with malformed config" test "$(git -C "${D}" rev-list --count HEAD)" = "2"
echo ""

echo "Test 3: Symlinked git metadata is rejected without losing history"
D="${WORKSPACE}/test3"
REAL_GIT="${WORKSPACE}/test3-git"
mkdir -p "${D}"
git -C "${D}" init -q
git -C "${D}" config user.email "test@example.com"
git -C "${D}" config user.name "Test"
touch "${D}/initial"
git -C "${D}" add initial
git -C "${D}" commit -qm initial
INITIAL_COMMIT="$(git -C "${D}" rev-parse HEAD)"
mv "${D}/.git" "${REAL_GIT}"
ln -s "${REAL_GIT}" "${D}/.git"
if run_script "${D}" >/dev/null; then
  SYMLINK_REJECTED=false
else
  SYMLINK_REJECTED=true
fi
assert "symlinked metadata was rejected" test "${SYMLINK_REJECTED}" = true
assert "symlinked metadata was not replaced" test -L "${D}/.git"
assert "existing history was preserved" test "$(git -C "${D}" rev-parse HEAD)" = "${INITIAL_COMMIT}"
echo ""

echo "Test 3b: Symlinked cache root is rejected"
REAL_CACHE="${WORKSPACE}/test3b-cache"
LINKED_CACHE="${WORKSPACE}/test3b-link"
mkdir -p "${REAL_CACHE}"
git -C "${REAL_CACHE}" init -q
git -C "${REAL_CACHE}" config user.email "test@example.com"
git -C "${REAL_CACHE}" config user.name "Test"
touch "${REAL_CACHE}/initial"
git -C "${REAL_CACHE}" add initial
git -C "${REAL_CACHE}" commit -qm initial
INITIAL_COMMIT="$(git -C "${REAL_CACHE}" rev-parse HEAD)"
ln -s "${REAL_CACHE}" "${LINKED_CACHE}"
if run_script "${LINKED_CACHE}///" >/dev/null; then
  SYMLINK_CACHE_REJECTED=false
else
  SYMLINK_CACHE_REJECTED=true
fi
assert "symlinked cache root was rejected" test "${SYMLINK_CACHE_REJECTED}" = true
assert "symlinked cache root was preserved" test -L "${LINKED_CACHE}"
assert "symlinked cache history was preserved" test "$(git -C "${REAL_CACHE}" rev-parse HEAD)" = "${INITIAL_COMMIT}"
echo ""

test_private_commit_diagnostics() (
  local scenario="$1"
  local case_root="${WORKSPACE}/diagnostics-${scenario}"
  local cache_dir="${case_root}/cache"
  local tmp_dir="${case_root}/tmp"
  local real_git
  real_git="$(command -v git)"
  mkdir -p "$cache_dir" "$tmp_dir" "${case_root}/bin"
  git -C "$cache_dir" init -q
  printf 'sentinel\n' > "${case_root}/sentinel"
  ln -s "${case_root}/sentinel" "${tmp_dir}/gh-aw-commit-err"
  # Isolate the legacy fixed path too, so regressions never touch shared /tmp.
  sed "s|/tmp/gh-aw-commit-err|${tmp_dir}/gh-aw-commit-err|g" "$SCRIPT" > "${case_root}/commit.sh"
  cp "${SCRIPT_DIR}/sanitize_cache_memory_git_config.sh" "${case_root}/"
  cp "${SCRIPT_DIR}/safe_git.sh" "${case_root}/"
  cat > "${case_root}/bin/git" <<'EOF'
#!/bin/bash
if [[ " $* " == *" commit "* ]]; then
  if [ "$FIXTURE_SCENARIO" = error ]; then
    echo "fixture commit failure" >&2
    exit 42
  elif [ "$FIXTURE_SCENARIO" = benign ]; then
    echo "nothing to commit" >&2
    exit 1
  fi
fi
exec "$FIXTURE_REAL_GIT" "$@"
EOF
  chmod +x "${case_root}/bin/git"
  if [ "$scenario" = allocation-failure ]; then
    tmp_dir="${case_root}/missing"
  fi
  local result=0
  GH_AW_CACHE_DIR="$cache_dir" GITHUB_RUN_ID=test-run TMPDIR="$tmp_dir" \
    PATH="${case_root}/bin:$PATH" FIXTURE_SCENARIO="$scenario" FIXTURE_REAL_GIT="$real_git" \
    bash "${case_root}/commit.sh" > "${case_root}/output" 2>&1 || result=$?
  assert "$scenario preserves sentinel" test "$(cat "${case_root}/sentinel")" = sentinel
  assert "$scenario leaves legacy link untouched" test -L "${case_root}/tmp/gh-aw-commit-err"
  assert "$scenario removes private diagnostics" test -z "$(find "${case_root}/tmp" -name 'gh-aw-commit.*' -print)"
  if [ "$scenario" = allocation-failure ]; then
    assert "allocation failure propagates" test "$result" -ne 0
    assert "allocation failure is diagnosed" grep -q mktemp "${case_root}/output"
  else
    assert "$scenario preserves best-effort commit exit status" test "$result" -eq 0
    case "$scenario" in
      success) assert "success commits history" test "$(git -C "$cache_dir" log -1 --format=%s)" = run-test-run ;;
      error) assert "commit failure diagnostics preserved" grep -q "fixture commit failure" "${case_root}/output" ;;
      benign) assert "benign commit diagnostic recognized" grep -q "nothing to commit (run: test-run)" "${case_root}/output" ;;
    esac
  fi
  exit "$TESTS_FAILED"
)

echo "Test 4: Private commit diagnostics preserve behavior and clean up"
for scenario in success error benign allocation-failure; do
  assert "$scenario diagnostics are safe" test_private_commit_diagnostics "$scenario"
done
echo ""

echo "Tests passed: ${TESTS_PASSED}"
echo "Tests failed: ${TESTS_FAILED}"

if [ "${TESTS_FAILED}" -gt 0 ]; then
  exit 1
fi

echo "✓ All tests passed!"
