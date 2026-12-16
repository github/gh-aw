package workflow

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
)

// Language backends for the LSP MCP server. Each backend's pinned tools are provisioned under
// lspMCPToolsDir/<name> on the runner and mounted read-only at /lsp-mcp/<name> in the container,
// where the matching lsp_mcp_<name>.cjs adapter expects them.
const (
	lspMCPToolsDir        = constants.GhAwRootDirShell + "/lsp-mcp"
	lspMCPBackendMemoryMB = 512
)

var yamlLSPManifestSHA256, yamlLSPLockSHA256, yamlLSPPinsErr = loadYAMLLSPPins()

func loadYAMLLSPPins() (manifestSHA256, lockSHA256 string, err error) {
	manifest, err := setup.YAMLLSPProject.ReadFile("yaml-lsp/package.json")
	if err != nil {
		return "", "", err
	}
	lock, err := setup.YAMLLSPProject.ReadFile("yaml-lsp/package-lock.json")
	if err != nil {
		return "", "", err
	}
	if len(manifest) == 0 || len(lock) == 0 {
		return "", "", errors.New("embedded YAML LSP project is empty")
	}
	return fmt.Sprintf("%x", sha256.Sum256(manifest)), fmt.Sprintf("%x", sha256.Sum256(lock)), nil
}

func lspMCPToolMount(name string) string {
	return lspMCPToolsDir + "/" + name + ":/lsp-mcp/" + name + ":ro"
}

// Markdown: Marksman supports document symbols, workspace symbols, and link references.
var markdownLSPMCPRuntimeFiles = []string{"lsp_mcp_markdown.cjs"}

func markdownLSPMCPMounts(*WorkflowData) []string {
	return []string{lspMCPToolMount("markdown")}
}

func markdownLSPMCPInstallSteps(data *WorkflowData) []GitHubActionStep {
	var pin *lspMarksmanPin
	if data != nil {
		pin = data.EffectiveTools().LSP.Pins.Markdown
	}
	return []GitHubActionStep{generateMarksmanInstallStep("Install Markdown LSP for LSP MCP", lspMCPToolsDir+"/markdown", pin)}
}

// YAML: yaml-language-server 1.15.0 supports document symbols only; workspace symbols and references are unsupported.
var yamlLSPMCPRuntimeFiles = []string{"lsp_mcp_yaml.cjs"}

func yamlLSPMCPMounts(*WorkflowData) []string {
	return []string{lspMCPToolMount("yaml")}
}

func yamlLSPMCPInstallSteps(data *WorkflowData) []GitHubActionStep {
	cooldownEnabled := true
	if data != nil {
		cooldownEnabled = resolveRuntimeCooldown(data, "node")
	}
	step := GitHubActionStep{
		"      - name: Install YAML LSP for LSP MCP",
		"        shell: bash",
		"        run: |",
		fmt.Sprintf(`          bash "%s/install_yaml_lsp.sh" %s %s`, SetupActionDestinationShell, yamlLSPManifestSHA256, yamlLSPLockSHA256),
	}
	// The locked server needs no install scripts, whatever the workflow allows elsewhere.
	return []GitHubActionStep{appendNpmLSPInstallPolicy(step, false, cooldownEnabled)}
}
