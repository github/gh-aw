package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

const lspMCPServerName = "lsp"
const lspMCPSnapshot = constants.GhAwRootDirShell + "/lsp-mcp/snapshot.json"
const lspMCPMinGatewayVersion = "v0.5.17"
const isolatedLSPImage = "node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f"

var lspMCPTools = []string{"list_symbols", "get_symbol", "find_symbol", "find_references"}

var lspMCPCheckoutPathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// lspMCPWorkspaceMount mounts the live primary checkout read-only at /workspace for workspace symbol queries.
func lspMCPWorkspaceMount(data *WorkflowData) (string, error) {
	raw := strings.TrimSpace(NewCheckoutManager(data.CheckoutConfigs).GetCurrentCheckoutPath())
	checkout := normalizeCurrentCheckoutPatchPath(raw)
	if checkout == "" && raw != "" && raw != "." && raw != "./" {
		return "", fmt.Errorf("tools.lsp.mcp requires the primary checkout path to stay inside the workspace (found %q)", raw)
	}
	if checkout != "" && (!lspMCPCheckoutPathPattern.MatchString(checkout) || strings.HasPrefix(checkout, "-")) {
		return "", fmt.Errorf("tools.lsp.mcp requires a primary checkout path of letters, digits, '.', '_', '-', and '/' (found %q)", raw)
	}
	source := "${GITHUB_WORKSPACE}"
	if checkout != "" {
		source += "/" + checkout
	}
	return source + ":/workspace:ro", nil
}

func validateLSPMCPEngine(engine string) error {
	switch engine {
	case "", "copilot", "claude", "codex":
		return nil
	default:
		return fmt.Errorf("tools.lsp.mcp is supported only by the Copilot, Claude, and Codex engines (found %q)", engine)
	}
}

func validateLSPMCPRunner(runsOn any) error {
	for _, label := range extractRunnerLabels(runsOn) {
		label = strings.ToLower(label)
		if strings.HasPrefix(label, "macos") || strings.HasPrefix(label, "windows") || label == "ubuntu-slim" {
			return errors.New("tools.lsp.mcp requires a Linux runner with Docker; use ubuntu-latest")
		}
	}
	return nil
}

func validateLSPMCPWorkflow(data *WorkflowData) error {
	if len(data.lspMCPExtensions) == 0 {
		return nil
	}
	if typescriptLSPPinsErr != nil {
		return fmt.Errorf("load bundled TypeScript LSP pins: %w", typescriptLSPPinsErr)
	}
	hasCurrentCheckout := false
	for _, checkout := range data.CheckoutConfigs {
		if checkout.Current {
			hasCurrentCheckout = true
			break
		}
	}
	switch {
	case data.CheckoutDisabled || (data.CheckoutSkipDefault && !hasCurrentCheckout):
		return errors.New("tools.lsp.mcp requires a primary repository checkout")
	case enclavesEnabled(data):
		return errors.New("tools.lsp.mcp is not supported with enclaves")
	}
	if data.SandboxConfig != nil && data.SandboxConfig.MCP != nil {
		gateway := data.SandboxConfig.MCP
		if (gateway.Container != "" && gateway.Container != constants.DefaultMCPGatewayContainer) ||
			gateway.Entrypoint != "" || len(gateway.EntrypointArgs) > 0 || len(gateway.Args) > 0 {
			return errors.New("tools.lsp.mcp requires the built-in MCP gateway container and startup command")
		}
	}
	if _, err := lspMCPWorkspaceMount(data); err != nil {
		return err
	}
	version := effectiveMCPGatewayVersion(data)
	if strings.EqualFold(version, "latest") || !versionAtLeast(version, string(constants.DefaultMCPGatewayVersion), lspMCPMinGatewayVersion) {
		return fmt.Errorf("tools.lsp.mcp requires a pinned MCP Gateway version %s or newer", lspMCPMinGatewayVersion)
	}
	return validateLSPMCPEngine(ResolveEngineID(data))
}

func agentLSPInstallSteps(data *WorkflowData) []GitHubActionStep {
	manager := NewLSPManager(data.LSP)
	if len(data.lspMCPExtensions) == 0 {
		return manager.GenerateInstallSteps(data)
	}
	delete(manager.servers, "typescript")
	pinnedTypeScript := NewLSPManager(map[string]LSPServerConfig{"typescript": {}})
	return append(manager.GenerateInstallSteps(data), pinnedTypeScript.generateInstallSteps(nil, false, data.lspPins)...)
}

func (c *Compiler) generateLSPMCPSnapshotStep(yaml *strings.Builder, data *WorkflowData) error {
	if len(data.lspMCPExtensions) == 0 {
		return nil
	}
	extensions, err := json.Marshal(data.lspMCPExtensions)
	if err != nil {
		return fmt.Errorf("encode LSP MCP file selectors: %w", err)
	}
	checkout := normalizeCurrentCheckoutPatchPath(NewCheckoutManager(data.CheckoutConfigs).GetCurrentCheckoutPath())
	yaml.WriteString("      - name: Snapshot source for read-only LSP MCP\n")
	yaml.WriteString("        id: capture_lsp_mcp_snapshot\n")
	yaml.WriteString("        timeout-minutes: 1\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_EXTENSIONS", string(extensions))
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_CHECKOUT", checkout)
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/lsp_mcp_snapshot.cjs');\n")
	yaml.WriteString("            main(core);\n")
	return nil
}

func renderLSPMCP(yaml *strings.Builder, data *WorkflowData, isLast bool) error {
	workspaceMount, err := lspMCPWorkspaceMount(data)
	if err != nil {
		return err
	}
	yaml.WriteString("              \"lsp\": {\n")
	err = renderSharedMCPConfig(yaml, lspMCPServerName, map[string]any{
		"type":           "stdio",
		"container":      data.isolatedLSPImage(),
		"entrypoint":     "/usr/local/bin/node",
		"entrypointArgs": []any{"/runtime/lsp_mcp_server.cjs"},
		"mounts": []any{
			SetupActionDestinationShell + "/lsp_mcp_server.cjs:/runtime/lsp_mcp_server.cjs:ro",
			SetupActionDestinationShell + "/lsp_client.cjs:/runtime/lsp_client.cjs:ro",
			lspMCPSnapshot + ":/snapshot.json:ro",
			typescriptLSPDir + ":/typescript:ro",
			workspaceMount,
		},
		"args": []any{
			"--pull=never", "--network", "none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--user=65532:65532", "--pids-limit=64", "--cpus=1", "--memory=512m", "--memory-swap=512m",
			"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=32m", "--workdir", "/tmp",
		},
		"allowed": lspMCPTools,
	}, MCPConfigRenderer{Format: "json", IndentLevel: "                ", RequiresCopilotFields: true})
	if err != nil {
		return err
	}
	yaml.WriteString("              }" + renderMCPComma(isLast) + "\n")
	return nil
}
