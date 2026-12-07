#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
export MOCK_RESPONSE="$work/response" MOCK_CURL_LOG="$work/curl.log"
cat > "$work/bin/curl" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$MOCK_CURL_LOG"
[[ "$*" == "--disable --proto =https --fail --silent --show-error https://api.github.com/repos/github/copilot-cli/releases/tags/v1.2.3" ]]
[[ "${MOCK_CURL_FAIL:-0}" == 0 ]] || exit 22
cat "$MOCK_RESPONSE"
MOCK
chmod +x "$work/bin/curl"
export PATH="$work/bin:$PATH"
resolver="$repo_root/scripts/resolve-copilot-manifest-sha.sh"
digest="$(printf '%064d' 1)"

printf '{"tag_name":"v1.2.3","draft":false,"prerelease":false,"assets":[{"name":"SHA256SUMS.txt","state":"uploaded","digest":"sha256:%s"}]}\n' "$digest" > "$MOCK_RESPONSE"
[[ "$(bash "$resolver" 1.2.3)" == "$digest" ]]
[[ "$(bash "$resolver" v1.2.3)" == "$digest" ]]
cp "$MOCK_RESPONSE" "$work/valid"

reject() {
  if bash "$resolver" "$@" > "$work/output" 2>&1; then
    echo "FAIL: resolver accepted invalid input or release metadata: $*" >&2
    exit 1
  fi
  [[ ! -s "$work/output" ]] || ! grep -Eq '^[0-9a-f]{64}$' "$work/output"
}

rm "$MOCK_CURL_LOG"
reject
reject '1.2.3?bad'
reject 1.2.3-rc1
reject 1.2.3 extra
[[ ! -e "$MOCK_CURL_LOG" ]]
for filter in \
  '.tag_name = "v1.2.4"' \
  '.draft = true' \
  '.prerelease = true' \
  '.assets = []' \
  '.assets += .assets' \
  '.assets[0].state = "new"' \
  '.assets[0].digest = null' \
  '.assets[0].digest = "sha256:abc"' \
  '.assets[0].digest = ("sha256:" + ("A" * 64))'; do
  jq "$filter" "$work/valid" > "$MOCK_RESPONSE"
  reject 1.2.3
done
printf 'not json\n' > "$MOCK_RESPONSE"
reject 1.2.3
export MOCK_CURL_FAIL=1
reject 1.2.3
echo "PASS: Copilot release manifest digest resolution fails closed"
