package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/constants"
)

const lspAnalysisDir = constants.GhAwRootDirShell + "/lsp-analysis"

// buildLSPAnalysisSetupSteps is for the fresh analysis job only. Never pass
// workflow runtime options or agent server overrides to the installers here.
// Shared artifact pins are independent of those native settings.
func buildLSPAnalysisSetupSteps(data *WorkflowData) []GitHubActionStep {
	if !data.LSPStructuralDiffs {
		return nil
	}
	manager := NewLSPManager(data.LSPAnalysisServers)
	maps.DeleteFunc(manager.servers, func(key string, _ LSPServerConfig) bool {
		return lspInstallSpecs[key].AnalysisCommand == ""
	})
	steps := GenerateRuntimeSetupSteps(manager.RuntimeRequirements(), nil)
	return append(steps, manager.generateInstallSteps(nil, true, data.lspPins)...)
}

func isolatedLSPInstallStep(name, command string) GitHubActionStep {
	return GitHubActionStep{
		"      - name: " + name,
		"        shell: bash",
		"        run: |",
		`          mkdir -p "` + lspAnalysisDir + `/bin"`,
		`          cd "` + lspAnalysisDir + `"`,
		"          " + command,
		`          printf '%s\n' "` + lspAnalysisDir + `/bin" >> "$GITHUB_PATH"`,
	}
}
