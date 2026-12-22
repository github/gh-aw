#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT
mkdir "$work_dir/bin" "$work_dir/tmp"
export PATH="$work_dir/bin:$PATH" TMPDIR="$work_dir/tmp"
export GH_TOKEN=operator-test-token
export GH_REPO=not-the/target
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.name GIT_CONFIG_VALUE_0='Operator Fixture'
export CALLS="$work_dir/calls"
export FIXTURE="$work_dir/gh-aw"

cat >"$FIXTURE" <<'BINARY'
#!/usr/bin/env bash
set -euo pipefail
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
export FIXTURE_DIGEST="sha256:${fixture_hash%% *}"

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
case "$1" in
  api)
    [[ "$*" == 'api --paginate --slurp repos/github/gh-aw/releases?per_page=100' ]]
    cat <<JSON
[[{"tag_name":"v3.0.0","draft":true,"published_at":"2026-02-04T00:00:00Z"},
  {"tag_name":"v2.1.0","draft":false,"prerelease":false,"published_at":"2026-02-01T00:00:00Z"}],
 [{"tag_name":"v2.2.0-rc.1","draft":false,"prerelease":true,"published_at":"2026-02-03T00:00:00Z",
   "assets":[{"name":"darwin-amd64","digest":"unused"},{"name":"linux-amd64","digest":"$FIXTURE_DIGEST"}]},
  {"tag_name":"v2.0.0","draft":false,"prerelease":false,"published_at":"2026-01-01T00:00:00Z"}]]
JSON
    ;;
  release)
    [[ "${*:1:8}" == 'release download v2.2.0-rc.1 --repo github/gh-aw --pattern linux-amd64 --output' ]]
    echo download >>"$CALLS"
    cp "$FIXTURE" "$9"
    if [[ "${CORRUPT_DOWNLOAD:-}" == 1 ]]; then
      echo '# corrupted' >>"$9"
    fi
    ;;
  *) exit 1 ;;
esac
MOCK
chmod +x "$work_dir/bin/gh" "$work_dir/bin/uname"

bash "$script_dir/upgrade-downstream-repos.sh"
diff -u - "$CALLS" <<'EXPECTED'
download
githubnext/gh-aw-test
githubnext-m/gh-aw-wizard
githubnext/gh-aw-workshop
githubnext/repotown
githubnext/cracktro
EXPECTED

: >"$CALLS"
if CORRUPT_DOWNLOAD=1 bash "$script_dir/upgrade-downstream-repos.sh" 2>"$work_dir/error"; then
  echo 'Expected digest mismatch to stop the rollout' >&2
  exit 1
fi
grep -q 'SHA-256 mismatch' "$work_dir/error"
[[ "$(cat "$CALLS")" == download ]]

: >"$CALLS"
if FIXTURE_DIGEST= bash "$script_dir/upgrade-downstream-repos.sh" 2>"$work_dir/error"; then
  echo 'Expected missing digest to prevent download' >&2
  exit 1
fi
grep -q 'No valid SHA-256 digest' "$work_dir/error"
[[ ! -s "$CALLS" ]]

: >"$CALLS"
if FAIL_REPO=githubnext-m/gh-aw-wizard bash "$script_dir/upgrade-downstream-repos.sh"; then
  echo 'Expected an upgrade failure to stop the rollout' >&2
  exit 1
fi
[[ "$(cat "$CALLS")" == $'download\ngithubnext/gh-aw-test\ngithubnext-m/gh-aw-wizard' ]]
[[ -z "$(ls -A "$TMPDIR")" ]]
