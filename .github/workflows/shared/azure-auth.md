---
description: Azure OIDC authentication for the Azure CLI or Azure MCP.
import-schema:
  azure-client-id:
    type: string
    required: true
    description: Azure App (client) ID for OIDC authentication
  azure-tenant-id:
    type: string
    required: true
    description: Azure tenant ID
  azure-mcp:
    type: boolean
    default: false
    description: Stage a workload identity token for Azure MCP instead of signing in to the Azure CLI

permissions:
  id-token: write

env:
  AZURE_CONFIG_DIR: /tmp/gh-aw/agent/.azure

network:
  allowed:
    - login.microsoftonline.com
    - management.azure.com

pre-steps:
  - name: Fetch Azure OIDC token
    id: azure-oidc
    if: "! fromJSON('${{ github.aw.import-inputs.azure-mcp }}')"
    run: |
      OIDC_TOKEN=$(curl -sS --max-time 30 \
        -H "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
        "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=api://AzureADTokenExchange" \
        | jq -r '.value')
      if [ -z "$OIDC_TOKEN" ] || [ "$OIDC_TOKEN" = "null" ]; then
        echo "::error::Failed to obtain Azure OIDC token — ensure id-token: write permission is granted"
        exit 1
      fi
      echo "::add-mask::$OIDC_TOKEN"
      TOKEN_DIR="${RUNNER_TEMP:-/tmp}/gh-aw/azure"
      mkdir -p "$TOKEN_DIR"
      TOKEN_FILE=$(mktemp "$TOKEN_DIR/oidc-token.XXXXXX")
      chmod 600 "$TOKEN_FILE"
      printf '%s' "$OIDC_TOKEN" > "$TOKEN_FILE"
      echo "GH_AW_AZURE_OIDC_TOKEN_FILE=$TOKEN_FILE" >> "$GITHUB_ENV"

pre-agent-steps:
  - name: Re-authenticate Azure CLI with OIDC
    if: "! fromJSON('${{ github.aw.import-inputs.azure-mcp }}')"
    env:
      GH_AW_AZURE_CLIENT_ID: ${{ github.aw.import-inputs.azure-client-id }}
      GH_AW_AZURE_TENANT_ID: ${{ github.aw.import-inputs.azure-tenant-id }}
    run: |
      if [ -z "$GH_AW_AZURE_OIDC_TOKEN_FILE" ] || [ ! -f "$GH_AW_AZURE_OIDC_TOKEN_FILE" ]; then
        echo "::error::Azure OIDC token file not found — the Fetch Azure OIDC token step may have failed"
        exit 1
      fi
      mkdir -p "$AZURE_CONFIG_DIR"
      chmod 700 "$AZURE_CONFIG_DIR"
      cleanup() {
        rm -f "$GH_AW_AZURE_OIDC_TOKEN_FILE"
      }
      trap cleanup EXIT
      az login --service-principal \
        --username "$GH_AW_AZURE_CLIENT_ID" \
        --tenant "$GH_AW_AZURE_TENANT_ID" \
        --federated-token "$(cat "$GH_AW_AZURE_OIDC_TOKEN_FILE")" \
        --output none \
        --only-show-errors
      az account show --output table
  - name: Stage Azure MCP workload identity token
    id: azure-mcp-oidc
    if: "fromJSON('${{ github.aw.import-inputs.azure-mcp }}')"
    run: |
      set -euo pipefail
      fetch_token() {
        curl --fail --silent --show-error --max-time 30 \
          -H "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
          "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=api://AzureADTokenExchange" \
          | jq -er '.value | strings | select(length > 0)'
      }
      if ! token=$(fetch_token); then
        echo "::error::Failed to obtain Azure MCP OIDC token — check id-token: write permission"
        exit 1
      fi
      echo "::add-mask::$token"
      # Keep the credential outside the gh-aw runtime tree mounted into the agent.
      dir=$(mktemp -d "$RUNNER_TEMP/gh-aw-azure-mcp.XXXXXX")
      refresh_pid=
      trap '[ -z "$refresh_pid" ] || kill "$refresh_pid" 2>/dev/null || true; rm -rf -- "$dir"' EXIT
      umask 077
      mkdir "$dir/mount"
      chmod 0711 "$dir/mount"
      printf '%s' "$token" > "$dir/mount/token"
      chmod 0444 "$dir/mount/token"
      (
        sleeper=
        trap '[ -z "$sleeper" ] || kill "$sleeper" 2>/dev/null || true; exit' TERM
        while true; do
          sleep 60 &
          sleeper=$!
          wait "$sleeper" || exit
          sleeper=
          if token=$(fetch_token 2>/dev/null); then
            printf '%s' "$token" > "$dir/mount/.token.tmp"
            chmod 0444 "$dir/mount/.token.tmp"
            mv -f -- "$dir/mount/.token.tmp" "$dir/mount/token"
          else
            touch "$dir/refresh-failed"
          fi
        done
      ) </dev/null >/dev/null 2>&1 &
      refresh_pid=$!
      refresh_start=$(awk '{print $22}' "/proc/$refresh_pid/stat")
      printf 'token-dir=%s\nrefresh-pid=%s\nrefresh-start=%s\n' "$dir/mount" "$refresh_pid" "$refresh_start" >> "$GITHUB_OUTPUT"
      trap - EXIT

post-steps:
  - name: Remove Azure MCP workload identity token
    if: always() && steps.azure-mcp-oidc.outputs.token-dir != ''
    env:
      TOKEN_DIR: ${{ steps.azure-mcp-oidc.outputs.token-dir }}
      REFRESH_PID: ${{ steps.azure-mcp-oidc.outputs.refresh-pid }}
      REFRESH_START: ${{ steps.azure-mcp-oidc.outputs.refresh-start }}
    run: |
      if [[ "$REFRESH_PID" =~ ^[0-9]+$ ]] && [[ "$REFRESH_START" =~ ^[0-9]+$ ]] &&
        [[ "$(awk '{print $22}' "/proc/$REFRESH_PID/stat" 2>/dev/null)" = "$REFRESH_START" ]]; then
        kill "$REFRESH_PID" 2>/dev/null || true
      fi
      dir=$(dirname -- "$TOKEN_DIR")
      if [ -f "$dir/refresh-failed" ]; then
        echo "::warning::Azure MCP OIDC token refresh failed; later Azure requests may fail"
      fi
      rm -rf -- "$dir"
---

<!--

## Azure CLI OIDC Re-Authentication

This shared component resolves the process-boundary authentication gap where an Azure CLI
login performed during the GitHub Actions runner setup is not available to the later agent
sandbox process.

### How It Works

1. **pre-steps**: Requests a short-lived OIDC token from the GitHub Actions token endpoint and
   writes it to a restricted temporary file on the runner.

2. **pre-agent-steps**: Reads the token and runs `az login --federated-token` in a writable
   `AZURE_CONFIG_DIR` (`/tmp/gh-aw/agent/.azure`). This ensures the agent sandbox inherits a
   valid Azure CLI session from a directory it can read.

3. The OIDC token file is deleted immediately after use.

### Required Permissions

The importing workflow must declare `id-token: write`:

```yaml
permissions:
  contents: read
  id-token: write
```

### Setup

1. Register a federated identity credential on your Azure app registration:
   - **Issuer**: `https://token.actions.githubusercontent.com`
   - **Subject**: matches the GitHub Actions OIDC subject for your repository and trigger
     (e.g. `repo:<org>/<repo>:ref:refs/heads/main` or `environment:<name>`)
   - **Audience**: `api://AzureADTokenExchange`

2. Add `shared/azure-auth.md` to your workflow's imports:

```yaml
---
permissions:
  contents: read
  id-token: write
imports:
  - uses: shared/azure-auth.md
    with:
      azure-client-id: "00000000-0000-0000-0000-000000000000"  # your app client ID
      azure-tenant-id: "00000000-0000-0000-0000-000000000000"  # your tenant ID
---
```

The `azure-client-id` and `azure-tenant-id` values are Azure application registration IDs,
not credentials. They can be hardcoded or read from GitHub Actions repository variables.

### Network Domains

This component adds `login.microsoftonline.com` and `management.azure.com` to the network
allow-list. Your workflow may need additional Azure service domains depending on what resources
the agent accesses.

### Usage with Azure MCP (`@azure/mcp`)

Set `azure-mcp: true` to stage and refresh a short-lived GitHub OIDC token on the runner
instead of signing in to the Azure CLI. Use Microsoft's Azure MCP image and mount the
dedicated token directory read-only. Azure MCP uses `WorkloadIdentityCredential`
with the settings in the linked example. Refresh stops and the directory is removed
after execution, including on gateway startup failure. This requires a Linux runner with Docker.

Do not use `command: npx` for `@azure/mcp`: automatic containerization uses an Alpine
Node image, incompatible with the npm package's glibc binary. A compatible Node image
alone would not share the runner's Azure CLI session with the MCP server.

See the complete [Azure MCP OIDC workflow example](https://github.github.com/gh-aw/guides/mcps/#azure-shared-imports-oidc-azure-devops-azure-mcp).

### Usage with Azure DevOps CLI

In the default CLI mode, the Azure DevOps CLI (`az devops`) uses the same `AZURE_CONFIG_DIR` session, so it also
becomes available to the agent after this component runs.

-->
