#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT
mkdir "$work_dir/bin" "$work_dir/tmp"
export PATH="$work_dir/bin:$PATH" TMPDIR="$work_dir/tmp"
export GH_TOKEN=operator-test-token
export GH_REPO=not-the/target
export INPUT_VERSION=v9.9.9 GITHUB_OUTPUT="$work_dir/unexpected-output"
export OPERATOR_HOME="$HOME"
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.name GIT_CONFIG_VALUE_0='Operator Fixture'
export CALLS="$work_dir/calls"
export FIXTURE="$work_dir/gh-aw"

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
[[ "$1 $2 ${*:4}" == 'upgrade --repo --skip-extension-upgrade --yes --create-pull-request --auto-merge' ]]
printf '%s\n' "$3" >>"$CALLS"
[[ "$3" != "${FAIL_REPO:-}" ]]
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
diff -u - "$CALLS" <<'EXPECTED'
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
  echo 'Expected an upgrade failure to stop the rollout' >&2
  exit 1
fi
[[ "$(cat "$CALLS")" == $'download\ngithubnext/gh-aw-test\ngithubnext/gh-aw-security\ngithubnext/gh-aw-wizard' ]]
[[ -z "$(ls -A "$TMPDIR")" ]]
[[ ! -e "$GITHUB_OUTPUT" ]]
