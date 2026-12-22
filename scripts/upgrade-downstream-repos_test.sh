#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT
work_dir=$(cd "$work_dir" && pwd -P)
mkdir "$work_dir/bin" "$work_dir/tmp"
export PATH="$work_dir/bin:$PATH" TMPDIR="$work_dir/tmp"
export GH_TOKEN=operator-test-token
export GH_REPO=not-the/target
export INPUT_VERSION=v9.9.9 GITHUB_OUTPUT="$work_dir/unexpected-output"
export OPERATOR_HOME="$HOME"
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.name GIT_CONFIG_VALUE_0='Operator Fixture'
export CALLS="$work_dir/calls"
export FIXTURE="$work_dir/gh-aw"
export FIXTURE_REMOTE="$work_dir/remote"
git init -q --bare "$FIXTURE_REMOTE"

cat >"$FIXTURE" <<'BINARY'
#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  --help|version)
    [[ "$HOME" == "$TMPDIR"/*/home && -z "${GH_TOKEN:-}" ]]
    exit
    ;;
esac
[[ "$HOME" == "$OPERATOR_HOME" && "$GH_TOKEN" == operator-test-token ]]
[[ "$PWD" == "$TMPDIR"/*/rollout && "$(git rev-parse --show-toplevel)" == "$PWD" ]]
[[ "$(git config --get credential.https://github.com.helper)" == '!gh auth git-credential' ]]
[[ "$(git config --get user.name)" == 'Operator Fixture' ]]
if [[ "$*" == 'upgrade --help' ]]; then
  if [[ "${NATIVE_BATCH:-0}" == 1 ]]; then
    echo "  -r, --repo ${NATIVE_BATCH_TYPE:-strings}        Target repository; repeatable" >&2
  else
    echo '  -r, --repo string         Target repository' >&2
  fi
  exit
fi

upgrade_fixture() {
  local repo=$1 terminal_event=$2 failure_status=$3
  printf '%s\n' "$repo" >>"$CALLS"
  if [[ "${RECOVER_FAILED_UPGRADES:-0}" == 1 && "$repo" == "${COMPILE_FAIL_REPO:-}" ]]; then
    checkout=".github/aw/updates/${repo//\//__}"
    git init -q -b main "$checkout"
    git -C "$checkout" config user.email fixture@example.invalid
    git -C "$checkout" remote add origin "$FIXTURE_REMOTE"
    git -C "$checkout" commit -qm initial --allow-empty
    echo partial > "$checkout/change"
    jq -cn --arg repo "$repo" --arg terminal "$terminal_event" --arg status "$failure_status" '
      {schema_version: 1, command: "upgrade", repository: $repo} as $event
      | ($event + {event: "warning", kind: "compilation", error: "compilation failed"}),
        ($event + {event: $terminal, status: $status, error: "failed to compile workflows: compilation failed"})
    '
    return 1
  fi
  [[ "$repo" != "${FAIL_REPO:-}" ]]
}

if [[ "${NATIVE_BATCH:-0}" == 1 ]]; then
  [[ "$1 $2 $3 $4 $5 $6" == 'upgrade --skip-extension-upgrade --yes --create-pull-request --auto-merge --jsonl' ]]
  shift 6
  echo native >>"$CALLS"
  status=0
  while [[ "${1:-}" == --repo ]]; do
    upgrade_fixture "$2" repository_completed failed || status=$?
    shift 2
  done
  [[ "$#" == 0 ]]
  exit "$status"
fi

[[ "$1 $2 $4 $5 $6 $7" == 'upgrade --repo --skip-extension-upgrade --yes --create-pull-request --auto-merge' ]]
if [[ "${RECOVER_FAILED_UPGRADES:-0}" == 1 ]]; then
  [[ "$8" == --jsonl ]]
fi
upgrade_fixture "$3" command_completed error
BINARY
if command -v sha256sum >/dev/null; then
  fixture_hash=$(sha256sum <"$FIXTURE")
else
  fixture_hash=$(shasum -a 256 <"$FIXTURE")
fi
export FIXTURE_DIGEST="${fixture_hash%% *}"

cat >"$work_dir/bin/uname" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
  *) exit 1 ;;
esac
MOCK
cat >"$work_dir/bin/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$GH_TOKEN" == operator-test-token && "$GH_HOST" == github.com && -d "$GH_CONFIG_DIR" ]]
[[ -z "${GH_REPO+x}" ]]
case "$1 $2" in
  'pr create')
    [[ "$3 $4 $5 $6 $7" == "--repo $COMPILE_FAIL_REPO --base main --head" && "$9" == --draft ]]
    git --git-dir="$FIXTURE_REMOTE" show "$8:change" | grep -qx partial
    printf '%s\n' "$8" > "$CALLS.branch"
    echo draft >> "$CALLS"
    echo "https://github.com/$COMPILE_FAIL_REPO/pull/1"
    exit
    ;;
  'agent-task create')
    [[ "$3" != --help ]] || exit 0
    [[ "$3 $4 $5 $6" == "--repo $COMPILE_FAIL_REPO --base $(cat "$CALLS.branch")" ]]
    [[ "$7" == *"https://github.com/$COMPILE_FAIL_REPO/pull/1"* && "$7" == *'v2.2.0-rc.1'* ]]
    echo task >> "$CALLS"
    exit
    ;;
esac
[[ "$*" == 'api --paginate --slurp repos/github/gh-aw/releases?per_page=100' ]]
cat <<'JSON'
[[{"tag_name":"v3.0.0-rc.1","draft":true,"prerelease":true,"published_at":"2026-02-05T00:00:00Z"},
  {"tag_name":"v2.3.0","draft":false,"prerelease":false,"published_at":"2026-02-04T00:00:00Z"}],
 [{"tag_name":"v2.2.0-rc.1","draft":false,"prerelease":true,"published_at":"2026-02-03T00:00:00Z"},
  {"tag_name":"v2.0.0","draft":false,"prerelease":false,"published_at":"2026-01-01T00:00:00Z"}]]
JSON
MOCK
cat >"$work_dir/bin/curl" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$HOME" == "$TMPDIR"/*/home && -z "${GH_TOKEN:-}" ]]
while [[ "$1" != -o ]]; do shift; done
case "$3" in
  https://github.com/github/gh-aw/releases/download/v2.2.0-rc.1/linux-amd64)
    echo download >>"$CALLS"
    cp "$FIXTURE" "$2"
    if [[ "${CORRUPT_DOWNLOAD:-}" == 1 ]]; then
      echo '# corrupted' >>"$2"
    fi
    ;;
  https://github.com/github/gh-aw/releases/download/v2.2.0-rc.1/checksums.txt)
    printf '%s  linux-amd64\n' "$FIXTURE_DIGEST" >"$2"
    ;;
  *) exit 1 ;;
esac
MOCK
chmod +x "$work_dir/bin/gh" "$work_dir/bin/uname" "$work_dir/bin/curl"

bash "$script_dir/upgrade-downstream-repos.sh"
diff -u "$CALLS" - <<'EXPECTED'
download
githubnext/gh-aw-test
githubnext/gh-aw-security
githubnext/gh-aw-wizard
githubnext/gh-aw-workshop
githubnext/repotown
githubnext/cracktro
githubnext/gh-cao
EXPECTED

: >"$CALLS"
if CORRUPT_DOWNLOAD=1 bash "$script_dir/upgrade-downstream-repos.sh" >"$work_dir/error" 2>&1; then
  echo 'Expected digest mismatch to stop the rollout' >&2
  exit 1
fi
grep -q 'Checksum verification failed' "$work_dir/error"
[[ "$(cat "$CALLS")" == download ]]

: >"$CALLS"
if FAIL_REPO=githubnext/gh-aw-wizard bash "$script_dir/upgrade-downstream-repos.sh"; then
  echo 'Expected the rollout to report an upgrade failure' >&2
  exit 1
fi
[[ "$(tail -1 "$CALLS")" == githubnext/gh-cao ]]

: >"$CALLS"
if RECOVER_FAILED_UPGRADES=1 COMPILE_FAIL_REPO=githubnext/gh-aw-test FAIL_REPO=githubnext/gh-aw-wizard \
  bash "$script_dir/upgrade-downstream-repos.sh" >"$work_dir/output" 2>"$work_dir/error"; then
  echo 'Expected the rollout to report both upgrade failures' >&2
  exit 1
fi
diff -u "$CALLS" - <<'EXPECTED'
download
githubnext/gh-aw-test
draft
task
githubnext/gh-aw-security
githubnext/gh-aw-wizard
githubnext/gh-aw-workshop
githubnext/repotown
githubnext/cracktro
githubnext/gh-cao
EXPECTED
grep -q '^Upgrade failed for: githubnext/gh-aw-test githubnext/gh-aw-wizard$' "$work_dir/error"

: >"$CALLS"
NATIVE_BATCH=1 bash "$script_dir/upgrade-downstream-repos.sh" >"$work_dir/output" 2>"$work_dir/error"
[[ "$(grep -c '^native$' "$CALLS")" == 1 ]]
[[ "$(grep -c '^githubnext/' "$CALLS")" == 7 ]]

: >"$CALLS"
NATIVE_BATCH=1 NATIVE_BATCH_TYPE=stringArray bash "$script_dir/upgrade-downstream-repos.sh" >"$work_dir/output" 2>"$work_dir/error"
[[ "$(grep -c '^native$' "$CALLS")" == 1 ]]
[[ "$(grep -c '^githubnext/' "$CALLS")" == 7 ]]

: >"$CALLS"
if NATIVE_BATCH=1 RECOVER_FAILED_UPGRADES=1 COMPILE_FAIL_REPO=githubnext/gh-aw-test FAIL_REPO=githubnext/gh-aw-wizard \
  bash "$script_dir/upgrade-downstream-repos.sh" >"$work_dir/output" 2>"$work_dir/error"; then
  echo 'Expected the native batch to preserve the failure exit status' >&2
  exit 1
fi
diff -u "$CALLS" - <<'EXPECTED'
download
native
githubnext/gh-aw-test
githubnext/gh-aw-security
githubnext/gh-aw-wizard
githubnext/gh-aw-workshop
githubnext/repotown
githubnext/cracktro
githubnext/gh-cao
draft
task
EXPECTED
[[ -z "$(ls -A "$TMPDIR")" ]]
[[ ! -e "$GITHUB_OUTPUT" ]]
