package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

const lspAnalysisDir = constants.GhAwRootDirShell + "/lsp-analysis"

// buildLSPAnalysisSetupSteps is for the fresh analysis job only. Never pass
// workflow runtime options or agent server overrides to the installers here.
// Shared artifact pins are independent of those native settings.
func buildLSPAnalysisSetupSteps(data *WorkflowData) []GitHubActionStep {
	settings := &data.EffectiveTools().LSP
	if !settings.StructuralDiffs {
		return nil
	}
	manager := NewLSPManager(settings.AnalysisServers)
	maps.DeleteFunc(manager.servers, func(key string, _ LSPServerConfig) bool {
		caps, ok := lsp.BuiltIn(key)
		return !ok || !caps.AnalysisSupported
	})
	steps := GenerateRuntimeSetupSteps(manager.RuntimeRequirements(), nil)
	return append(steps, manager.generateInstallSteps(nil, true, settings.Pins)...)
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
