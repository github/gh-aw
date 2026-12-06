package workflow

import "github.com/github/gh-aw/pkg/constants"

// Java backend inputs for the read-only LSP MCP registry in lsp_mcp.go.
const (
	javaLSPMCPDir = constants.GhAwRootDirShell + "/lsp-mcp/java"
	// JDT LS needs a 640 MiB heap plus bounded metaspace, code cache and direct memory.
	javaLSPMCPMemoryMB = 1280
	// JDT LS keeps OSGi state and a ~45 MiB JRE index per project session in scratch.
	javaLSPMCPScratchMB = 160
	// The JVM and Eclipse job pools need more threads than the Node-only TypeScript server.
	javaLSPMCPPidsLimit = 256
)

var javaLSPMCPRuntimeFiles = []string{"lsp_mcp_java.cjs"}

// javaLSPMCPMounts exposes the pinned JDK and JDT LS read-only at /java, the module's trusted tool root.
func javaLSPMCPMounts(*WorkflowData) []string {
	return []string{javaLSPMCPDir + ":/java:ro"}
}

// javaLSPMCPInstallSteps provisions the pinned JDK and JDT LS outside the agent PATH.
func javaLSPMCPInstallSteps(data *WorkflowData) []GitHubActionStep {
	command := `bash "` + SetupActionDestinationShell + `/install_java_lsp.sh" --mcp`
	if pin := data.lspPins.Java; pin != nil {
		command += " " + pin.Version + " " + pin.SHA256
	}
	return []GitHubActionStep{{
		"      - name: Install Java language server for read-only LSP MCP",
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        env:",
		"          BASH_ENV: ''",
		"        run: " + command,
		"        timeout-minutes: 5",
	}}
}
