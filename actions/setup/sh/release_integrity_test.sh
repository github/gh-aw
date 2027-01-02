#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEMP_DIR="${PWD}/.release-integrity-test-$$-${RANDOM}"
mkdir -m 700 "$TEMP_DIR"
trap 'rm -rf "$TEMP_DIR"' EXIT
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$SCRIPT_DIR/release_integrity.sh"

mkdir -p "$TEMP_DIR/bin" "$TEMP_DIR/home" "$TEMP_DIR/scripts" "$TEMP_DIR/copilot-fixture" "$TEMP_DIR/runner"
cp "$SCRIPT_DIR/install_awf_binary.sh" "$TEMP_DIR/scripts/"
cp "$SCRIPT_DIR/install_copilot_cli.sh" "$TEMP_DIR/scripts/"
cp "$SCRIPT_DIR/install_privileges.sh" "$TEMP_DIR/scripts/"
printf '#!/usr/bin/env bash\necho EXECUTED >>"$EXECUTION_LOG"\n' >"$TEMP_DIR/payload"
payload_digest="$(shasum -a 256 "$TEMP_DIR/payload" | awk '{print $1}')"
for asset in awf-bundle.js awf-linux-x64 awf-linux-arm64 awf-darwin-x64 awf-darwin-arm64; do
  printf '%s  %s\n' "$payload_digest" "$asset"
done >"$TEMP_DIR/checksums.txt"
cp "$TEMP_DIR/checksums.txt" "$TEMP_DIR/valid-checksums.txt"
manifest_digest="$(shasum -a 256 "$TEMP_DIR/checksums.txt" | awk '{print $1}')"
cp "$TEMP_DIR/payload" "$TEMP_DIR/copilot-fixture/copilot"
chmod +x "$TEMP_DIR/copilot-fixture/copilot"
tar -czf "$TEMP_DIR/copilot-linux-x64.tar.gz" -C "$TEMP_DIR/copilot-fixture" copilot
cp "$TEMP_DIR/copilot-linux-x64.tar.gz" "$TEMP_DIR/copilot-linuxmusl-x64.tar.gz"
archive_digest="$(shasum -a 256 "$TEMP_DIR/copilot-linux-x64.tar.gz" | awk '{print $1}')"
printf '%s  copilot-linux-x64.tar.gz\n%s  copilot-linuxmusl-x64.tar.gz\n' "$archive_digest" "$archive_digest" >"$TEMP_DIR/SHA256SUMS.txt"
copilot_digest="$(shasum -a 256 "$TEMP_DIR/SHA256SUMS.txt" | awk '{print $1}')"
# Test pins live only beside copies of the real installers, never in production inputs.
sed -e "s/0b03f6ea5b638356a799fa541ade4fd7902a6ac8d7c3f0252ee09d8259a4ce8f/$manifest_digest/" \
    -e "s/372f0c8d3d50076455cd19ef080dc59dc2a32401d8b2d4f77ce190c8ab13bc59/$copilot_digest/" \
    -e "s/018625eac68670d66ede904b9b82cdcd6ab8f87ba20e6e1fbdf0b62c8295d5be/$copilot_digest/" \
    -e "s/26cd3e4b32cde498e4961fb4d48e7b85d7859fc69af1a645a19201fdd577bdb2/$copilot_digest/" \
    -e "s/ed34c70ab8194027aae48a728f80952fc10889bf4d81f21313b359acc8a8d034/$copilot_digest/" \
  "$SCRIPT_DIR/release_integrity.sh" >"$TEMP_DIR/scripts/release_integrity.sh"

cat >"$TEMP_DIR/bin/curl" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ "${1:-}" = "--help" ]; then echo '--retry-all-errors'; exit 0; fi
printf '%s\n' "$*" >>"$TEST_ROOT/curl.log"
out=""
write_out=""
https_only=false
https_redirects=false
while [ "$#" -gt 0 ]; do
  case "$1" in
    --proto)
      [ "$2" = '=https' ]
      https_only=true
      shift 2 ;;
    --proto-redir)
      [ "$2" = '=https' ]
      https_redirects=true
      shift 2 ;;
    -o) out="$2"; shift 2 ;;
    --write-out) write_out="$2"; shift 2 ;;
    *) url="$1"; shift ;;
  esac
done
if [ "$https_only" != true ] || [ "$https_redirects" != true ]; then
  echo "missing HTTPS-only initial/redirect policy" >&2; exit 96
fi
if [ "${AWF_TEST_FAIL_ASSET:-}" = "${url##*/}" ]; then
  printf 'incomplete download\n' >"$out"
  if [ -n "$write_out" ]; then printf '%s' "${AWF_TEST_HTTP_STATUS:-504}"; fi
  exit "${AWF_TEST_CURL_EXIT:-22}"
fi
case "$url" in
  https://api.github.com/repos/github/copilot-cli/releases/*)
    if [ "${COPILOT_TEST_METADATA_FAIL:-}" = true ]; then exit 22; fi
    cp "$TEST_ROOT/release-metadata.json" "$out" ;;
  */compat.json) cp "$TEST_ROOT/compat.json" "$out" ;;
  */checksums.txt) cp "$TEST_ROOT/checksums.txt" "$out" ;;
  */SHA256SUMS.txt) cp "$TEST_ROOT/SHA256SUMS.txt" "$out" ;;
  */awf-bundle.js|*/awf-linux-*|*/awf-darwin-*) cp "$TEST_ROOT/payload" "$out" ;;
  */copilot-linux-x64.tar.gz) cp "$TEST_ROOT/copilot-linux-x64.tar.gz" "$out" ;;
  */copilot-linuxmusl-x64.tar.gz) cp "$TEST_ROOT/copilot-linuxmusl-x64.tar.gz" "$out" ;;
  *) echo "unexpected download: $url" >&2; exit 97 ;;
esac
if [ -n "$write_out" ]; then printf '200'; fi
EOF
cat >"$TEMP_DIR/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"$TEST_ROOT/gh.log"
echo "HTTP 401: Bad credentials (https://api.github.com)" >&2
exit 1
EOF
cat >"$TEMP_DIR/bin/node" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "--version" ]; then echo "${AWF_TEST_NODE_VERSION:-v24.0.0}"; else echo EXECUTED >>"$EXECUTION_LOG"; fi
EOF
cat >"$TEMP_DIR/bin/uname" <<'EOF'
#!/usr/bin/env bash
case "$1" in -s) echo "${AWF_TEST_OS:-Linux}" ;; -m) echo "${AWF_TEST_ARCH:-x86_64}" ;; esac
EOF
printf '#!/usr/bin/env bash\nexit 0\n' >"$TEMP_DIR/bin/sudo"
cat >"$TEMP_DIR/bin/find" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = /tmp ]; then exit 0; fi
exec /usr/bin/find "$@"
EOF
chmod +x "$TEMP_DIR/bin/"*

run_awf() {
  env TEST_ROOT="$TEMP_DIR" EXECUTION_LOG="$TEMP_DIR/executions" HOME="$TEMP_DIR/home" \
    GH_HOST=example.ghe.com GH_TOKEN=enterprise-test-token \
    GITHUB_PATH="$TEMP_DIR/github-path" PATH="$TEMP_DIR/bin:$PATH" \
    bash "$TEMP_DIR/scripts/install_awf_binary.sh" "$@" >"$TEMP_DIR/output" 2>&1
}
run_copilot() {
  env TEST_ROOT="$TEMP_DIR" EXECUTION_LOG="$TEMP_DIR/executions" HOME="$TEMP_DIR/home" \
    GITHUB_PATH="$TEMP_DIR/github-path" RUNNER_TOOL_CACHE="$TEMP_DIR/empty-cache" \
    GH_AW_COPILOT_GUEST_LIBC="${PIN_TEST_GUEST_LIBC:-}" RUNNER_TEMP="$TEMP_DIR/runner" \
    GH_AW_COMPILED_VERSION="${PIN_TEST_COMPILED_VERSION:-}" \
    GH_AW_COPILOT_MIN_VERSION="${PIN_TEST_MIN_VERSION:-}" PATH="$TEMP_DIR/bin:$PATH" \
    bash "$TEMP_DIR/scripts/install_copilot_cli.sh" "$@" >"$TEMP_DIR/output" 2>&1
}
COPILOT_INSTALL_DIR="$TEMP_DIR/runner/gh-aw/bin"

run_awf v0.28.62 --rootless
test -x "$TEMP_DIR/home/.local/bin/awf"
grep -q EXECUTED "$TEMP_DIR/executions"
echo "PASS: authenticated AWF bundle installs and executes"

for node_version in v24.0.0 v18.0.0; do
  rm -f "$TEMP_DIR/executions" "$TEMP_DIR/curl.log" "$TEMP_DIR/home/.local/bin/awf"
  AWF_TEST_NODE_VERSION="$node_version" run_awf v0.29.11 --rootless --checksums-sha256 "$manifest_digest"
  test -x "$TEMP_DIR/home/.local/bin/awf"
  grep -q EXECUTED "$TEMP_DIR/executions"
  test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 2
  test ! -e "$TEMP_DIR/gh.log"
done
echo "PASS: modern AWF bundle and binary verify real checksums on ghe.com without calling gh"

for failure in '504 22' '404 22' '000 28' '200 23'; do
  read -r http_status curl_exit <<<"$failure"
  rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions" "$TEMP_DIR/home/.local/bin/awf"
  installer_exit=0
  AWF_TEST_FAIL_ASSET=checksums.txt AWF_TEST_HTTP_STATUS="$http_status" AWF_TEST_CURL_EXIT="$curl_exit" \
    run_awf v0.28.62 --rootless || installer_exit=$?
  test "$installer_exit" = "$curl_exit"
  grep -qF "Failed to download checksums.txt from github/gh-aw-firewall v0.28.62 (HTTP $http_status, curl exit $curl_exit)" "$TEMP_DIR/output"
  if [ "$curl_exit" = 23 ]; then
    grep -qF 'Local write failure; check free disk space and permissions' "$TEMP_DIR/output"
  elif grep -qF 'Local write failure' "$TEMP_DIR/output"; then
    echo "FAIL: network error misdiagnosed as a local write failure" >&2; exit 1
  fi
  test ! -e "$TEMP_DIR/executions"
  test ! -e "$TEMP_DIR/home/.local/bin/awf"
  test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
done
echo "PASS: failed checksum downloads preserve HTTP/curl diagnostics and never install or execute partial files"

for http_status in 404 504; do
  rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions"
  AWF_TEST_FAIL_ASSET=awf-bundle.js AWF_TEST_HTTP_STATUS="$http_status" run_awf v0.28.62 --rootless
  grep -qF "HTTP $http_status, curl exit 22" "$TEMP_DIR/output"
  grep -q '/awf-linux-x64' "$TEMP_DIR/curl.log"
  grep -q EXECUTED "$TEMP_DIR/executions"
  test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 3
  if grep '/awf-bundle.js' "$TEMP_DIR/curl.log" | grep -q -- '--retry-all-errors'; then
    echo "FAIL: optional bundle retries permanent HTTP failures" >&2; exit 1
  fi
done
echo "PASS: bundle download failure retains the authenticated platform-binary fallback"

rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions" "$TEMP_DIR/home/.local/bin/awf"
installer_exit=0
AWF_TEST_NODE_VERSION=v18.0.0 AWF_TEST_FAIL_ASSET=awf-linux-x64 \
  run_awf v0.28.62 --rootless || installer_exit=$?
test "$installer_exit" = 22
grep -qF 'Failed to download awf-linux-x64 from github/gh-aw-firewall v0.28.62 (HTTP 504, curl exit 22)' "$TEMP_DIR/output"
test ! -e "$TEMP_DIR/executions"
test ! -e "$TEMP_DIR/home/.local/bin/awf"
test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 2
echo "PASS: failed platform-binary downloads cannot install or execute partial files"

run_copilot --rootless
test -x "$COPILOT_INSTALL_DIR/copilot"
grep -q '/v1.0.115/copilot-linux-x64.tar.gz' "$TEMP_DIR/curl.log"
echo "PASS: default Copilot release installs with its reviewed manifest pin"
run_copilot 1.0.98 --rootless
test -x "$COPILOT_INSTALL_DIR/copilot"
rm -f "$COPILOT_INSTALL_DIR/copilot"
echo "PASS: authenticated Copilot archive installs and executes"

printf '%s\n' '{"draft":false,"tag_name":"v1.0.98","published_at":"2020-01-01T00:00:00Z"}' >"$TEMP_DIR/release-metadata.json"
for server in https://github.com https://example.ghe.com ''; do
  rm -f "$TEMP_DIR/curl.log"
  GITHUB_SERVER_URL="$server" GITHUB_TOKEN=workflow-test-token run_copilot 1.0.98 --rootless --cooldown-days 7
  metadata_request="$(grep -F 'https://api.github.com/repos/github/copilot-cli/releases/tags/v1.0.98' "$TEMP_DIR/curl.log")"
  if [ "$server" = https://github.com ]; then
    [[ "$metadata_request" = *'Authorization:'* ]]
    [[ "$metadata_request" = *'workflow-test-token'* ]]
  else
    [[ "$metadata_request" != *'Authorization:'* ]]
    [[ "$metadata_request" != *'workflow-test-token'* ]]
  fi
done
rm -f "$TEMP_DIR/curl.log"
GITHUB_SERVER_URL=https://github.com GITHUB_TOKEN='' run_copilot 1.0.98 --rootless --cooldown-days 7
metadata_request="$(grep -F 'https://api.github.com/repos/github/copilot-cli/releases/tags/v1.0.98' "$TEMP_DIR/curl.log")"
[[ "$metadata_request" != *'Authorization:'* ]]
echo "PASS: Copilot release-age checks authenticate only with github.com workflow tokens"

printf '%s\n' '{"draft":false,"tag_name":"v1.0.98","published_at":"2999-01-01T00:00:00Z"}' >"$TEMP_DIR/release-metadata.json"
if GITHUB_SERVER_URL=https://example.ghe.com GITHUB_TOKEN=workflow-test-token run_copilot 1.0.98 --rootless --cooldown-days 7; then
  echo "FAIL: Copilot release-age check accepted a recent release" >&2; exit 1
fi
grep -q 'release metadata is invalid or the release is too recent' "$TEMP_DIR/output"
if GITHUB_SERVER_URL=https://example.ghe.com GITHUB_TOKEN=workflow-test-token COPILOT_TEST_METADATA_FAIL=true \
  run_copilot 1.0.98 --rootless --cooldown-days 7; then
  echo "FAIL: Copilot release-age check accepted unavailable metadata" >&2; exit 1
fi
grep -q 'GitHub release metadata is unavailable' "$TEMP_DIR/output"
echo "PASS: Copilot release-age checks fail closed for recent releases and unavailable metadata"

cat >"$TEMP_DIR/bin/id" <<'EOF'
#!/usr/bin/env bash
case "$1" in -u) echo 12345 ;; -g) echo 31 ;; *) exit 1 ;; esac
EOF
cat >"$TEMP_DIR/bin/chown" <<'EOF'
#!/usr/bin/env bash
test "$1" = -R && test "$2" = 12345:31 && test "$3" = "$HOME/.copilot"
EOF
cat >"$TEMP_DIR/bin/sudo" <<'EOF'
#!/usr/bin/env bash
echo "$*" >>"$TEST_ROOT/sudo.log"
exit 1
EOF
chmod +x "$TEMP_DIR/bin/id" "$TEMP_DIR/bin/chown" "$TEMP_DIR/bin/sudo"
rm -f "$TEMP_DIR/github-path"
run_copilot 1.0.98
test -x "$COPILOT_INSTALL_DIR/copilot"
grep -qF "$COPILOT_INSTALL_DIR" "$TEMP_DIR/github-path"
test "$(cat "$TEMP_DIR/sudo.log")" = "-n true"
echo "PASS: native UID 12345/GID 31 installs a checksum-verified Copilot archive without privileged file operations"
rm -f "$TEMP_DIR/bin/id" "$TEMP_DIR/bin/chown" "$COPILOT_INSTALL_DIR/copilot"
printf '#!/usr/bin/env bash\nexit 0\n' >"$TEMP_DIR/bin/sudo"

printf '%s\n' '{"agent-compat-v1":{"copilot":[{"min-gh-aw":"0.72.0","max-gh-aw":"*","min-agent":"1.0.21","max-agent":"1.0.115"}]}}' >"$TEMP_DIR/compat.json"
PIN_TEST_COMPILED_VERSION=v0.93.0 PIN_TEST_MIN_VERSION=1.0.35 run_copilot --rootless
grep -q 'installation complete' "$TEMP_DIR/output"
echo "PASS: compat-selected release installs on a runner with an empty toolcache"

sed 's/1.0.115/9.9.9/' "$TEMP_DIR/compat.json" >"$TEMP_DIR/compat-next.json"
cp "$TEMP_DIR/compat-next.json" "$TEMP_DIR/compat.json"
rm -f "$TEMP_DIR/curl.log"
PIN_TEST_COMPILED_VERSION=v0.93.0 PIN_TEST_MIN_VERSION=1.0.35 run_copilot --rootless
grep -q 'falling back to reviewed default 1.0.115' "$TEMP_DIR/output"
grep -q '/v1.0.115/copilot-linux-x64.tar.gz' "$TEMP_DIR/curl.log"
if grep -q '/v9.9.9/' "$TEMP_DIR/curl.log"; then
  echo "FAIL: downloaded an unreviewed compat target" >&2; exit 1
fi
echo "PASS: unpinned compat target falls back to an authenticated in-window default"

for bounds in '1.0.116 9.9.9' '1.0.21 1.0.97'; do
  read -r min_agent max_agent <<<"$bounds"
  printf '{"agent-compat-v1":{"copilot":[{"min-gh-aw":"0.72.0","max-gh-aw":"*","min-agent":"%s","max-agent":"%s"}]}}\n' \
    "$min_agent" "$max_agent" >"$TEMP_DIR/compat.json"
  rm -f "$TEMP_DIR/curl.log"
  if PIN_TEST_COMPILED_VERSION=v0.93.0 run_copilot --rootless; then
    echo "FAIL: installed a default outside the compatibility window" >&2; exit 1
  fi
  test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
done
cp "$TEMP_DIR/compat-next.json" "$TEMP_DIR/compat.json"
rm -f "$TEMP_DIR/curl.log"
if PIN_TEST_COMPILED_VERSION=v0.93.0 PIN_TEST_MIN_VERSION=1.0.116 run_copilot --rootless; then
  echo "FAIL: default fallback bypassed the feature minimum" >&2; exit 1
fi
test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
rm -f "$TEMP_DIR/curl.log"
if run_copilot 9.9.9 --rootless; then
  echo "FAIL: explicit unreviewed release silently fell back" >&2; exit 1
fi
test ! -e "$TEMP_DIR/curl.log"
rm -f "$COPILOT_INSTALL_DIR/copilot"
echo "PASS: fallback respects compatibility bounds, feature minimums, and explicit versions"

for platform in Linux Darwin; do
  for arch in x86_64 arm64; do
    AWF_TEST_NODE_VERSION=v18.0.0 AWF_TEST_OS="$platform" AWF_TEST_ARCH="$arch" run_awf v0.28.62 --rootless
    test -x "$TEMP_DIR/home/.local/bin/awf"
  done
done
echo "PASS: authenticated AWF fallback binaries cover Linux/macOS x64/arm64"

run_awf v9.9.9 --checksums-sha256 "$manifest_digest" --rootless
grep -q '/v9.9.9/awf-bundle.js' "$TEMP_DIR/curl.log"
echo "PASS: frontmatter-style AWF pin enables a different version"

cache_bin="$TEMP_DIR/empty-cache/copilot-cli/9.9.9/x64/bin"
mkdir -p "$cache_bin"
printf '#!/usr/bin/env bash\necho CACHED_EXECUTED >>"$EXECUTION_LOG"\n' >"$cache_bin/copilot"
chmod +x "$cache_bin/copilot"
rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions"
PIN_TEST_GUEST_LIBC=musl run_copilot 9.9.9 --rootless --checksums-sha256 "$copilot_digest"
grep -q '/v9.9.9/copilot-linux-x64.tar.gz' "$TEMP_DIR/curl.log"
grep -q '/v9.9.9/copilot-linuxmusl-x64.tar.gz' "$TEMP_DIR/curl.log"
test -x "$TEMP_DIR/runner/gh-aw/nvx-engine/copilot"
if grep -q CACHED_EXECUTED "$TEMP_DIR/executions"; then
  echo "FAIL: explicit pin was bypassed by an unverified cache hit" >&2; exit 1
fi
rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions"
run_copilot 9.9.9 --rootless --checksums-sha256 "$copilot_digest" --prefer-toolcache
grep -q 'installation complete (cached)' "$TEMP_DIR/output"
grep -q CACHED_EXECUTED "$TEMP_DIR/executions"
test ! -e "$TEMP_DIR/curl.log"
echo "PASS: prefer-toolcache reuses the pinned version without downloading the host archive"
rm -f "$TEMP_DIR/executions"
PIN_TEST_GUEST_LIBC=musl run_copilot 9.9.9 --rootless --checksums-sha256 "$copilot_digest" --prefer-toolcache
grep -q CACHED_EXECUTED "$TEMP_DIR/executions"
grep -q '/v9.9.9/copilot-linuxmusl-x64.tar.gz' "$TEMP_DIR/curl.log"
if grep -q '/copilot-linux-x64.tar.gz' "$TEMP_DIR/curl.log"; then
  echo "FAIL: cached host unnecessarily downloaded" >&2; exit 1
fi
echo "PASS: a cached host still uses the supplied pin to authenticate the musl guest"
rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions"
run_copilot 9.9.8 --rootless --checksums-sha256 "$copilot_digest" --prefer-toolcache
grep -q '/v9.9.8/copilot-linux-x64.tar.gz' "$TEMP_DIR/curl.log"
if grep -q CACHED_EXECUTED "$TEMP_DIR/executions"; then
  echo "FAIL: prefer-toolcache selected a different version" >&2; exit 1
fi
echo "PASS: a cache miss downloads the exact version with checksum verification"
rm -f "$cache_bin/copilot" "$COPILOT_INSTALL_DIR/copilot"

rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/executions"
for bad_pin in "" abc "${copilot_digest^^}" '${{ inputs.pin }}'; do
  if run_awf v9.9.9 --checksums-sha256 "$bad_pin" --rootless ||
    run_copilot 9.9.9 --checksums-sha256 "$bad_pin" --rootless; then
    echo "FAIL: malformed explicit digest accepted" >&2; exit 1
  fi
  test ! -e "$TEMP_DIR/curl.log"
done
if run_awf v9.9.9 --checksums-sha256 ||
  run_copilot 9.9.9 --checksums-sha256 ||
  run_awf v9.9.9 --checksums-sha256 "$manifest_digest" --checksums-sha256 "$manifest_digest" ||
  run_copilot 9.9.9 --checksums-sha256 "$copilot_digest" --checksums-sha256 "$copilot_digest" ||
  run_awf latest --checksums-sha256 "$manifest_digest" ||
  run_copilot latest --checksums-sha256 "$copilot_digest" ||
  run_copilot --checksums-sha256 "$copilot_digest"; then
  echo "FAIL: duplicate, missing or unbound explicit pin accepted" >&2; exit 1
fi
test ! -e "$TEMP_DIR/curl.log"
echo "PASS: malformed, duplicate and unbound explicit pins fail before network access"

wrong_pin="$(printf '0%.0s' {1..64})"
if run_awf v9.9.9 --rootless --checksums-sha256 "$wrong_pin" ||
  run_copilot 9.9.9 --rootless --checksums-sha256 "$wrong_pin" ||
  run_copilot 9.9.9 --rootless --checksums-sha256 "$wrong_pin" --prefer-toolcache; then
  echo "FAIL: mismatched explicit manifest pin accepted" >&2; exit 1
fi
test ! -e "$TEMP_DIR/executions"
echo "PASS: mismatched explicit pins never execute downloaded code"

# Replacing the manifest and executable together must fail before any execution.
rm -f "$TEMP_DIR/executions" "$TEMP_DIR/curl.log"
printf 'attacker payload\n' >"$TEMP_DIR/payload"
attacker_digest="$(shasum -a 256 "$TEMP_DIR/payload" | awk '{print $1}')"
printf '%s  awf-bundle.js\n' "$attacker_digest" >"$TEMP_DIR/checksums.txt"
for version in v0.28.62 v0.29.11; do
  rm -f "$TEMP_DIR/curl.log" "$TEMP_DIR/home/.local/bin/awf"
  if run_awf "$version" --rootless --checksums-sha256 "$manifest_digest"; then
    echo "FAIL: AWF accepted artifact-plus-manifest replacement" >&2; exit 1
  fi
  grep -q 'Trusted SHA256 verification failed' "$TEMP_DIR/output"
  test ! -e "$TEMP_DIR/executions"
  test ! -e "$TEMP_DIR/home/.local/bin/awf"
  test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
done
echo "PASS: AWF rejects artifact-plus-manifest replacement before downloading executable"

# An authentic manifest must not allow a tampered bundle to trigger a binary fallback.
cp "$TEMP_DIR/valid-checksums.txt" "$TEMP_DIR/checksums.txt"
for version in v0.28.62 v0.29.11; do
  for node_version in v24.0.0 v18.0.0; do
    rm -f "$TEMP_DIR/curl.log"
    if AWF_TEST_NODE_VERSION="$node_version" run_awf "$version" --rootless --checksums-sha256 "$manifest_digest"; then
      echo "FAIL: AWF accepted a tampered payload" >&2; exit 1
    fi
    grep -q 'Checksum verification failed' "$TEMP_DIR/output"
    if [ "$node_version" = v24.0.0 ]; then
      grep -q 'refusing fallback' "$TEMP_DIR/output"
    fi
    test ! -e "$TEMP_DIR/executions"
    test ! -e "$TEMP_DIR/home/.local/bin/awf"
    test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 2
  done
done
echo "PASS: AWF bundle integrity failure cannot fall back"

printf '%s  copilot-linux-x64.tar.gz\n' "$attacker_digest" >"$TEMP_DIR/SHA256SUMS.txt"
rm -f "$TEMP_DIR/curl.log"
if run_copilot 1.0.98 --rootless; then
  echo "FAIL: Copilot accepted artifact-plus-manifest replacement" >&2; exit 1
fi
grep -q 'Trusted SHA256 verification failed' "$TEMP_DIR/output"
test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
test ! -e "$COPILOT_INSTALL_DIR/copilot"
echo "PASS: Copilot authenticates its manifest before downloading or extracting executable"

rm -f "$TEMP_DIR/curl.log"
if run_awf latest --rootless || run_awf v9.9.9 --rootless; then
  echo "FAIL: AWF accepted an unreviewed release" >&2; exit 1
fi
test ! -e "$TEMP_DIR/curl.log"
printf '%s\n' '{"draft":false,"tag_name":"v9.9.9","published_at":"2020-01-01T00:00:00Z"}' >"$TEMP_DIR/release-metadata.json"
if run_copilot latest --rootless; then
  echo "FAIL: Copilot accepted an unreviewed latest download" >&2; exit 1
fi
test "$(wc -l <"$TEMP_DIR/curl.log" | tr -d ' ')" = 1
grep -q 'api.github.com/repos/github/copilot-cli/releases/latest' "$TEMP_DIR/curl.log"
echo "PASS: unreviewed downloads fail before fetching release assets"

for repository in github/copilot-cli github/gh-aw-firewall; do
  manifest=SHA256SUMS.txt
  config_field=engine
  if [ "$repository" = github/gh-aw-firewall ]; then
    manifest=checksums.txt
    config_field=sandbox.agent
  fi
  if release_artifact_sha256 "$repository" v9.9.9 "$manifest" >"$TEMP_DIR/pin-output" 2>"$TEMP_DIR/pin-error"; then
    echo "FAIL: unreviewed pin unexpectedly resolved" >&2; exit 1
  fi
  test ! -s "$TEMP_DIR/pin-output"
  grep -q 'gh extension upgrade gh-aw' "$TEMP_DIR/pin-error"
  grep -q 'gh aw compile <workflow.md>' "$TEMP_DIR/pin-error"
  grep -q "${config_field}.checksums-sha256" "$TEMP_DIR/pin-error"
  grep -q "SHA256 of ${manifest} (not the CLI archive)" "$TEMP_DIR/pin-error"
  grep -q "scripts/update-release-pins.sh ${repository} v9.9.9 ${manifest}" "$TEMP_DIR/pin-error"
done
echo "PASS: missing-pin errors explain upgrade, recompile, and independently trusted manifest overrides"

test -n "$(release_artifact_sha256 github/gh-aw-firewall v0.28.62 checksums.txt)"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.0 checksums.txt)" = \
  "2d49727b3b65630b5d0ba5375168687a852afac319d05c911d4769c43fa2ed61"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.13 checksums.txt)" = \
  "8b26d786ec7fef8b44d9d71b8ba52627c8696f6655d5554c3c40c44ee70f67fa"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.14 checksums.txt)" = \
  "63de9cabca7739d852315932a01ffb3cc6e0bd639887afe6f5d1fc920ff315f6"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.16 checksums.txt)" = \
  "6891cd50542511cbae92fc89adbec0bbe0586d332d038bd494e582be76afa478"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.17 checksums.txt)" = \
  "f56a82090eb65c9afba912c43fb2aa08de2ca54f8776f27a3fb851bbac21fa92"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.18 checksums.txt)" = \
  "bd7b3b0ed6d7a29d5711e1b7ce066e229c2a38577be0c363da899ef17b036b86"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.20 checksums.txt)" = \
  "344d3c3dda4c1ee5cbd2ce9090ad2e5fc3482770494efd07f32565f8bb218cfd"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.21 checksums.txt)" = \
  "322c4b494c42174384f2879ab536c62e1291500396b0f16e3400105e4b4c770d"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.22 checksums.txt)" = \
  "f372effed5c4b3c3dbe3f60250804d89773d21f24fd21963724f19253d74f197"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.23 checksums.txt)" = \
  "d22c9d571fbfa4c2ea773621610e66599fd26fb584f21f71db023c268a4d442f"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.24 checksums.txt)" = \
  "d6f68b0cd777e74f2aa4c12703c1c808996dd883f4f9822bc4e316d703ffbc74"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.25 checksums.txt)" = \
  "e8b5d99f400951a9e033b093481084d1492fbe53f2292f3c60618ed1fb492bfe"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.26 checksums.txt)" = \
  "3a7a9c21fae016d9cf42341fafc4466063d7ec4e8a8295cb768d575ba2b18713"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.28 checksums.txt)" = \
  "784540a049c88edcd0bb2cd72db545644b0a983367cdda8cd86727f9dd408b9a"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.29 checksums.txt)" = \
  "be320d830756ccfd91b79130aa92659bb6965006453c5e11c6bc3ae5a617274d"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.30 checksums.txt)" = \
  "61e538237534003e21706ee78e330b4b8c092656f9dbed8981060445906a3f62"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.31 checksums.txt)" = \
  "7abbff8e0ae3c309fb45bf2e5e03be0ffd91563a9bd1431eb445172d945bc390"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.29.32 checksums.txt)" = \
  "e3a66b8ebedf809582fba703e9c85cd11a68a404776774b4a9b3426e9e9467e3"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.0 checksums.txt)" = \
  "c15d525281c6eeb57a5f0d9761b08f456e361cd518e25847043988917fdbef30"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.2 checksums.txt)" = \
  "256d37b254f23bcf9d60f8258f13f7583fbe93bfddce01296051206bc756f988"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.3 checksums.txt)" = \
  "8a981e3a40e808913b7d9e04d0e2ede10fb7ad108eee5bcc5fb0970cf56ef66c"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.4 checksums.txt)" = \
  "7a7f7dc540a42ecb58dd0ea3a4f544d4b2e69106440cb98f2edeb78c9839f744"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.6 checksums.txt)" = \
  "9c21cc1106807784fdbbc28836a0947bfafc9b192fa3308a01453be5efd5c020"
test "$(release_artifact_sha256 github/gh-aw-firewall v0.30.7 checksums.txt)" = \
  "a5c134799cd22a2afe493b48959fa33a9b78746d99237ca0ae785d8bc7b0b7da"
for version in v0.29.10 0.29.10; do
  test "$(release_artifact_sha256 github/gh-aw-firewall "$version" checksums.txt)" = \
    "a60c61e67aad4810e9a4f52ae26d3b2a58a7cf190aff66aeb338238b7b0e1467"
done
test "$(release_artifact_sha256 github/copilot-cli v1.0.101 SHA256SUMS.txt)" = \
  "018625eac68670d66ede904b9b82cdcd6ab8f87ba20e6e1fbdf0b62c8295d5be"
test "$(release_artifact_sha256 github/copilot-cli v1.0.103 SHA256SUMS.txt)" = \
  "26cd3e4b32cde498e4961fb4d48e7b85d7859fc69af1a645a19201fdd577bdb2"
sdk_companion_pin="9c6645bbda3dee56b9d0059a654de521f7a117ec08719c84f1f6652d4ed7a6c9"
test "$(release_artifact_sha256 github/copilot-cli v1.0.129 SHA256SUMS.txt "$sdk_companion_pin")" = "$sdk_companion_pin"
if release_artifact_sha256 github/copilot-cli v1.0.129 SHA256SUMS.txt >/dev/null 2>&1; then
  echo "FAIL: SDK companion release resolved without its compiler-supplied pin" >&2; exit 1
fi
if release_artifact_sha256 github/gh-aw-firewall v0.28.62 wrong-asset >/dev/null 2>&1; then
  echo "FAIL: digest pin was not asset-bound" >&2; exit 1
fi
if verify_release_digest "$TEMP_DIR/payload" invalid >/dev/null 2>&1; then
  echo "FAIL: malformed trusted digest accepted" >&2; exit 1
fi
echo "PASS: trusted pins are asset-bound and validated"

awk '{print} /^github\/gh-aw-firewall / {print}' "$SCRIPT_DIR/release_integrity.sh" >"$TEMP_DIR/duplicate-pins.sh"
if bash -c 'source "$1"; release_artifact_sha256 github/gh-aw-firewall v0.28.62 checksums.txt' -- "$TEMP_DIR/duplicate-pins.sh" >"$TEMP_DIR/output" 2>&1; then
  echo "FAIL: duplicate trusted pins accepted" >&2; exit 1
fi
grep -q 'No reviewed SHA256 pin' "$TEMP_DIR/output"
echo "PASS: duplicate trusted release entries fail closed"

# Real curl enforces the protocol policy, independent of the download mock.
if curl --proto '=https' --proto-redir '=https' -fsSL --max-time 2 http://127.0.0.1:1 >"$TEMP_DIR/curl-output" 2>&1; then
  echo "FAIL: HTTP URL accepted" >&2; exit 1
fi
grep -qi 'protocol.*disabled' "$TEMP_DIR/curl-output"
echo "PASS: real curl refuses HTTP before connecting"

# Lock files compiled by older gh-aw versions call these from inline helper steps.
verify_release_identity "$TEMP_DIR/valid-checksums.txt" "$TEMP_DIR/release-identity.txt" \
  github/gh-aw-firewall v0.29.11 "$manifest_digest"
if verify_release_identity "$TEMP_DIR/valid-checksums.txt" "$TEMP_DIR/release-identity.txt" \
  github/gh-aw-firewall v0.29.11 "$payload_digest" 2>/dev/null; then
  echo "FAIL: legacy identity shim accepted an untrusted manifest" >&2; exit 1
fi
echo "PASS: legacy identity shim enforces the trusted manifest digest"

if ! verify_release_attestation "$TEMP_DIR/payload" github/gh-aw-firewall 2>"$TEMP_DIR/attestation-stderr"; then
  echo "FAIL: legacy attestation shim returned a nonzero status" >&2; exit 1
fi
if ! grep -Fxq 'Notice: release attestation verification is no longer performed for payload; relying on trusted SHA256 verification' \
  "$TEMP_DIR/attestation-stderr"; then
  echo "FAIL: legacy attestation shim did not emit the expected notice on stderr" >&2; exit 1
fi
echo "PASS: legacy attestation shim succeeds and reports that attestation verification is no longer performed"
