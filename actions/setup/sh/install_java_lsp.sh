#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/release_integrity.sh"

# --mcp installs a read-only tool tree for the isolated LSP MCP container instead of the agent PATH.
mcp=false
if [[ "${1:-}" == --mcp ]]; then
  mcp=true
  shift
fi

# Pin the exact publisher artifacts; do not resolve a tag or fetch digests at runtime.
jdt_version=1.63.0-202610191322
jdt_sha=b1f2abe0b3cccb462cf64fb4a5587c7d09df60cf8be7748b152cbd89d018bdc4
if [[ "$#" == 2 && "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+-[0-9]{12}$ && "$2" =~ ^[0-9a-f]{64}$ ]]; then
  jdt_version="$1"
  jdt_sha="$2"
elif [[ "$#" != 0 ]]; then
  echo "::error::Java LSP override requires a milestone release with build timestamp and its SHA-256."
  exit 1
fi
jdt_url="https://download.eclipse.org/jdtls/milestones/${jdt_version%-*}/jdt-language-server-${jdt_version}.tar.gz"
jdk_release=https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5.1%2B2
jdk_strip=1
case "$(uname -s):$(uname -m)" in
  Linux:x86_64)
    jdk_platform=x64_linux
    jdk_sha=760f91b22c3efc9bd1b64ff950598231be82928cc807e30691a0e7a2995a62c0
    jdt_config=config_linux
    ;;
  Linux:aarch64)
    jdk_platform=aarch64_linux
    jdk_sha=c37879e0d08eeb1baa69fcbb7758cd455b7b1c0ceab1e2a136ccb1713c530984
    jdt_config=config_linux_arm
    ;;
  Darwin:arm64)
    # Local real-server integration test; agentic workflow macOS runners are unsupported.
    jdk_platform=aarch64_mac
    jdk_sha=248353ea41be39d5d2c1c67c7ce0ae4d1668966aacd0c5308464bc1be42f677b
    jdt_config=config_mac_arm
    jdk_strip=3
    ;;
  *)
    echo "::error::The built-in Java language server requires Linux x64 or ARM64."
    exit 1
    ;;
esac

create_release_staging java-lsp
cd "$TEMP_DIR"
curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time 120 \
  --output jdt.tar.gz "$jdt_url"
curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time 120 \
  --output jdk.tar.gz "$jdk_release/OpenJDK25U-jdk_${jdk_platform}_hotspot_25.0.5.1_2.tar.gz"
verify_release_digest jdt.tar.gz "$jdt_sha"
verify_release_digest jdk.tar.gz "$jdk_sha"

mkdir -p java-lsp/{bin,jdk,server}
tar -xzf jdt.tar.gz -C java-lsp/server
tar -xzf jdk.tar.gz --strip-components "$jdk_strip" -C java-lsp/jdk
test -x java-lsp/jdk/bin/java
test -f "java-lsp/server/$jdt_config/config.ini"
launchers=(java-lsp/server/plugins/org.eclipse.equinox.launcher_*.jar)
if [[ "${#launchers[@]}" != 1 || ! -f "${launchers[0]}" ]]; then
  echo "::error::Expected exactly one Eclipse Equinox launcher in the Java LSP release."
  exit 1
fi
printf '%s\n' "${launchers[0]##*/}" > java-lsp/server-launcher
printf '%s\n' "$jdt_config" > java-lsp/server-config
install -m 755 "$script_dir/run_java_lsp.sh" java-lsp/bin/gh-aw-jdtls

if [[ "$mcp" == true ]]; then
  parent="${RUNNER_TEMP:?}/gh-aw/lsp-mcp"
  target="$parent/java"
else
  parent="${RUNNER_TEMP:?}/gh-aw/engine-cli"
  target="$parent/java-lsp"
fi
mkdir -p "$parent"
if [[ -e "$target" || -L "$target" ]]; then
  echo "::error::Java language server install directory already exists; refusing to reuse it."
  exit 1
fi
# The MCP container runs as another user and mounts this tree read-only.
if [[ "$mcp" == true ]]; then chmod -R a+rX,go-w java-lsp; fi
mv java-lsp "$target"
if [[ "$mcp" == false ]]; then printf '%s\n' "$target/bin" >> "${GITHUB_PATH:?}"; fi
