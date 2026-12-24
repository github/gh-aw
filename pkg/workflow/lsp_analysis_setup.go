package workflow

import (
	"strings"

	"maps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

const lspAnalysisDir = constants.GhAwRootDirShell + "/lsp-analysis"

// buildLSPAnalysisSetupSteps is for the fresh analysis job only. Never pass
// workflow runtime options or agent server overrides to the installers here.
// Shared artifact pins are independent of those native settings.
func buildLSPAnalysisSetupSteps(settings lsp.Resolved) (installation, []actions.RunStep) {
	if !settings.StructuralDiffs {
		return nil, nil
	}
	manager := NewLSPManager(settings.AnalysisServers)
	maps.DeleteFunc(manager.servers, func(key string, _ LSPServerConfig) bool {
		caps, ok := lsp.BuiltIn(key)
		return !ok || !caps.AnalysisSupported
	})
	steps := runtimeInstallation(manager.RuntimeRequirements(), nil, actionPinServices{}, "")
	return steps, manager.generateInstallSteps(lspInstallOptions{isolated: true, pins: settings.Pins})
}

func isolatedLSPInstallStep(name, command string) actions.RunStep {
	var step actions.RunStep
	step.Name = name
	step.Shell = "bash"
	step.Run = strings.Join([]string{
		`mkdir -p "` + lspAnalysisDir + `/bin"`,
		`cd "` + lspAnalysisDir + `"`,
		command,
		`printf '%s\n' "` + lspAnalysisDir + `/bin" >> "$GITHUB_PATH"`,
	}, "\n") + "\n"
	return step
}
