package workflow

import "github.com/github/gh-aw/pkg/constants"

// Java backend pieces for the read-only LSP MCP container; the shared backend registry wires them in.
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
	return []GitHubActionStep{javaLSPInstallStep("Install Java language server for read-only LSP MCP", data.lspPins.Java, true)}
}
