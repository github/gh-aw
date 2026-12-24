package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

const (
	javaLSPCommand = lsp.JavaCommand
	javaLSPBinDir  = constants.GhAwRootDirShell + "/engine-cli/java-lsp/bin"
)

func generateJavaLSPInstallStep(name string, pin *lspReleasePin) actions.RunStep {
	return javaLSPInstallStep(name, pin, false)
}

// javaLSPInstallStep installs onto the agent PATH, or with mcp into a read-only MCP tool tree.
func javaLSPInstallStep(name string, pin *lspReleasePin, mcp bool) actions.RunStep {
	command := `bash "` + SetupActionDestinationShell + `/install_java_lsp.sh"`
	if mcp {
		command += " --mcp"
	}
	if pin != nil {
		command += " " + pin.Version + " " + pin.SHA256
	}
	return pinnedLSPInstall(name, command, 5)
}

func prependJavaLSPPath(data *EngineRun, command string) string {
	if NewLSPManager(data.EffectiveTools().LSP.AgentServers).servers["java"].Command == javaLSPCommand {
		return `export PATH="` + javaLSPBinDir + `:$PATH" && ` + command
	}
	return command
}
