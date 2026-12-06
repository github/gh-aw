#!/usr/bin/env bash
set +o histexpand

# Start DIFC proxy on the host for AWF CLI proxy sidecar
# This script starts the awmg proxy container so AWF's cli-proxy container
# can connect to it via host.docker.internal:18443 for gh CLI access.
#
# This script exports GH_HOST (and related vars) within the script for use when
# launching the proxy container, but does NOT write to $GITHUB_ENV and the
# exports do not persist beyond this script.
#
# Environment:
#   CLI_PROXY_POLICY    - JSON guard policy string
#   CLI_PROXY_IMAGE     - Container image to use (e.g., ghcr.io/github/gh-aw-mcpg:v0.2.2)
#   GH_TOKEN            - GitHub token passed to the proxy container
#   GITHUB_SERVER_URL   - GitHub server URL for upstream routing
#   HTTP_PROXY, HTTPS_PROXY, NO_PROXY (and lowercase forms) - Optional upstream proxy settings
#   GH_AW_SECRET_NAMES  - Optional comma-separated custom secret names to redact
#   SECRET_*            - Additional supplied secret values to redact

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ "${RUNNER_ENVIRONMENT:-}" == "self-hosted" ]]; then
  # shellcheck source=assert_docker_lease.sh
  source "${SCRIPT_DIR}/assert_docker_lease.sh" awmg-cli-proxy
fi

# Do not inherit TMPDIR: it can point inside an uploaded artifact directory.
if ! DIAGNOSTIC_DIR="$(mktemp -d /Users/peli/.copilot/repos/copilot-worktrees/gh-aw/pelikhan-ideal-waffle/actions/setup/js/.gh-aw-cli-proxy-test-QGMB3G/private/gh-aw-cli-proxy.XXXXXX 2>/dev/null)"; then
  echo "::error::CLI proxy diagnostics could not be captured safely"
  exit 1
fi
artifact_root() {
  local parent=$1
  if [ -d "$parent/gh-aw" ]; then
    (cd "$parent/gh-aw" && pwd -P)
  elif [ ! -L "$parent/gh-aw" ]; then
    (cd "$parent" && printf '%s/gh-aw\n' "$(pwd -P)")
  else
    return 1
  fi
}
validate_diagnostic_directory() {
  local parent root
  DIAGNOSTIC_DIR="$(cd "$DIAGNOSTIC_DIR" && pwd -P)" || return 1
  for parent in "/Users/peli/.copilot/repos/copilot-worktrees/gh-aw/pelikhan-ideal-waffle/actions/setup/js/.gh-aw-cli-proxy-test-QGMB3G/system-temp" "${RUNNER_TEMP:-/tmp}"; do
    root="$(artifact_root "$parent")" || return 1
    case "$DIAGNOSTIC_DIR/" in
      "$root/"*) return 1 ;;
    esac
  done
}
if ! validate_diagnostic_directory 2>/dev/null; then
  rmdir "$DIAGNOSTIC_DIR" 2>/dev/null || true
  echo "::error::CLI proxy diagnostics could not be captured safely"
  exit 1
fi
if ! mkfifo "$DIAGNOSTIC_DIR/capture" 2>/dev/null; then
  rmdir "$DIAGNOSTIC_DIR" 2>/dev/null || true
  echo "::error::CLI proxy diagnostics could not be captured safely"
  exit 1
fi
(
  capture_status=0
  node "${SCRIPT_DIR}/redact_cli_proxy_diagnostics.cjs" --capture || capture_status=$?
  cat > /dev/null
  exit "$capture_status"
) < "$DIAGNOSTIC_DIR/capture" > "$DIAGNOSTIC_DIR/startup.log" 2>/dev/null &
CAPTURE_PID=$!
exec 3>&1 4>&2
publish_diagnostics() {
  local status=$?
  local capture_status=0
  exec 1>&3 2>&4
  wait "$CAPTURE_PID" || capture_status=$?
  if [ "$capture_status" -eq 0 ]; then
    cat "$DIAGNOSTIC_DIR/startup.log" >&3
    printf '\n' >&3
    if [ "$status" -ne 0 ]; then
      echo "::error::CLI proxy startup failed (exit status $status)" >&4
    fi
  elif [ "$capture_status" -eq 2 ]; then
    echo "::error::CLI proxy diagnostics withheld because capture exceeded the byte limit" >&4
    status=1
  else
    echo "::error::CLI proxy diagnostics withheld because secret redaction failed" >&4
    status=1
  fi
  if ! rm -rf "$DIAGNOSTIC_DIR" >/dev/null 2>&1; then
    echo "::warning::CLI proxy diagnostic cleanup failed" >&4
    status=1
  fi
  exit "$status"
}
trap publish_diagnostics EXIT
exec >"$DIAGNOSTIC_DIR/capture" 2>&1

# shellcheck source=proxy_env_lib.sh
source "${SCRIPT_DIR}/proxy_env_lib.sh"

POLICY="${CLI_PROXY_POLICY:-}"
CONTAINER_IMAGE="${CLI_PROXY_IMAGE:-}"

if [ -z "$CONTAINER_IMAGE" ]; then
  echo "::warning::CLI proxy container image not specified, skipping proxy start"
  exit 0
fi

TLS_DIR=/Users/peli/.copilot/repos/copilot-worktrees/gh-aw/pelikhan-ideal-waffle/actions/setup/js/.gh-aw-cli-proxy-test-QGMB3G/tls
MCP_LOG_DIR=/Users/peli/.copilot/repos/copilot-worktrees/gh-aw/pelikhan-ideal-waffle/actions/setup/js/.gh-aw-cli-proxy-test-QGMB3G/mcp-logs

mkdir -p "$TLS_DIR" "$MCP_LOG_DIR"

derive_proxy_upstream_env

# Remove any leftover container from a prior run (e.g., cancelled job on a self-hosted runner)
docker rm -f awmg-cli-proxy 2>/dev/null || true

echo "Starting CLI proxy container: $CONTAINER_IMAGE"
echo "Using CLI proxy upstream host: ${GH_HOST} (API: ${GITHUB_API_URL})"

# Build docker run command arguments
POLICY_ARGS=()
if [ -n "$POLICY" ]; then
  POLICY_ARGS=(--policy "$POLICY")
fi

DOCKER_NETWORK_ARGS=(--network bridge -p 127.0.0.1:18443:18443)
if [ "${GH_AW_NETWORK_ISOLATION:-false}" != "true" ]; then
  # AWF's CLI sidecar reaches host.docker.internal through Docker's bridge
  # gateway. Publish there too, never on the runner's LAN/public interfaces.
  if ! DOCKER_GATEWAY="$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}')"; then
    echo "::error::CLI proxy could not resolve the Docker bridge gateway" >&4
    exit 1
  fi
  valid_gateway=true
  if [[ ! "$DOCKER_GATEWAY" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ || "$DOCKER_GATEWAY" = "0.0.0.0" ]]; then
    valid_gateway=false
  else
    IFS=. read -r -a gateway_octets <<< "$DOCKER_GATEWAY"
    for octet in "${gateway_octets[@]}"; do
      if [[ "$octet" =~ ^0[0-9] ]] || (( 10#$octet > 255 )); then valid_gateway=false; fi
    done
    if (( 10#${gateway_octets[0]} == 0 || 10#${gateway_octets[0]} == 127 || 10#${gateway_octets[0]} >= 224 )); then valid_gateway=false; fi
  fi
  if [ "$valid_gateway" = false ]; then
    echo "::error::CLI proxy requires a concrete IPv4 Docker bridge gateway" >&4
    exit 1
  fi
  DOCKER_NETWORK_ARGS+=(-p "$DOCKER_GATEWAY:18443:18443")
fi

PROXY_ENV_ARGS=()
for proxy_var in HTTP_PROXY HTTPS_PROXY NO_PROXY http_proxy https_proxy no_proxy; do
  if [ "${!proxy_var+x}" = x ]; then
    PROXY_ENV_ARGS+=(-e "$proxy_var")
  fi
done

docker run -d --name awmg-cli-proxy "${DOCKER_NETWORK_ARGS[@]}" \
  --label "io.github.gh-aw.invocation=${GH_AW_DOCKER_OWNER:-}" \
  --user "$(id -u):$(id -g)" \
  -e GH_TOKEN \
  -e GH_HOST \
  -e GITHUB_HOST \
  -e GITHUB_ENTERPRISE_HOST \
  -e GITHUB_SERVER_URL \
  -e GITHUB_API_URL \
  -e GITHUB_GRAPHQL_URL \
  -e GITHUB_COPILOT_BASE_URL \
  "${PROXY_ENV_ARGS[@]}" \
  -e DEBUG='*' \
  -v "$TLS_DIR:$TLS_DIR" \
  -v "$MCP_LOG_DIR:$MCP_LOG_DIR" \
  "$CONTAINER_IMAGE" proxy \
    "${POLICY_ARGS[@]}" \
    --listen 0.0.0.0:18443 \
    --log-dir "$MCP_LOG_DIR" \
    --tls --tls-dir "$TLS_DIR" \
    --guards-mode filter \
    --trusted-bots github-actions[bot],github-actions,dependabot[bot],copilot,copilot-pull-request-reviewer,github-agentic-autofix[bot],github-agentic-autofix

# Wait for TLS cert + health check (up to 30s)
PROXY_READY=false
for i in $(seq 1 30); do
  if [ -f "$TLS_DIR/ca.crt" ]; then
    if curl -sf --noproxy '*' --connect-timeout 2 --max-time 2 --cacert "$TLS_DIR/ca.crt" "https://localhost:18443/api/v3/health" -o /dev/null 2>/dev/null; then
      PROXY_READY=true
      break
    fi
  fi
  sleep 1
done

if [ "$PROXY_READY" = "false" ]; then
  echo "::error::CLI proxy failed to start within 30s" >&4
  docker logs awmg-cli-proxy 2>&1 || true
  docker rm -f awmg-cli-proxy 2>/dev/null || true
  exit 1
fi

# Exercise the proxy's upstream HTTP client, not just its local health endpoint.
UPSTREAM_READY=false
for attempt in 1 2 3; do
  if curl -sf --noproxy '*' --connect-timeout 5 --max-time 15 \
    --cacert "$TLS_DIR/ca.crt" "https://localhost:18443/api/v3/rate_limit" -o /dev/null 2>/dev/null; then
    UPSTREAM_READY=true
    break
  fi
  if [ "$attempt" -lt 3 ]; then
    sleep 1
  fi
done

if [ "$UPSTREAM_READY" = "false" ]; then
  echo "::error::CLI proxy could not reach the upstream GitHub API. Check runner connectivity and HTTP(S)_PROXY/NO_PROXY settings." >&4
  docker logs awmg-cli-proxy 2>&1 || true
  docker rm -f awmg-cli-proxy 2>/dev/null || true
  exit 1
fi

echo "CLI proxy ready on port 18443"
