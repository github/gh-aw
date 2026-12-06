package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

const lspAnalysisDir = constants.GhAwRootDirShell + "/lsp-analysis"

func buildLSPAnalysisSetupSteps(data *WorkflowData) []GitHubActionStep {
	if !data.LSPStructuralDiffs {
		return nil
	}
	var runtimes []RuntimeRequirement
	seen := make(map[string]bool)
	var installers []GitHubActionStep
	for _, key := range sliceutil.SortedKeys(data.LSPAnalysisServers) {
		spec := lspInstallSpecs[key]
		if spec.AnalysisCommand == "" {
			continue
		}
		if !seen[spec.RuntimeID] {
			if runtime := findRuntimeByID(spec.RuntimeID); runtime != nil {
				runtimes = append(runtimes, RuntimeRequirement{Runtime: runtime, Cooldown: true})
			}
			seen[spec.RuntimeID] = true
		}
		name := spec.StepName
		switch key {
		case "typescript":
			installers = append(installers, appendNpmLSPInstallPolicy(generateTypeScriptLSPInstallStep(data.lspPins.TypeScript), false, true))
		case "go":
			command := `GOBIN="` + lspAnalysisDir + `/bin" GOENV=off GOWORK=off GOTOOLCHAIN=local go install golang.org/x/tools/gopls@v` + goplsVersion
			installers = append(installers, append(isolatedLSPInstallStep(name, command), "        timeout-minutes: 10"))
		case "csharp":
			installers = append(installers, csharpInstallStep(name, csharpAnalysisDir))
		case "markdown":
			installers = append(installers, generateMarksmanInstallStep(name, lspAnalysisDir+"/bin", data.lspPins.Markdown))
		case "python", "yaml":
			args := append([]string{"npm", "install", "-g", `--prefix "` + lspAnalysisDir + `"`}, spec.AnalysisNpmArgs...)
			args = append(args, spec.NpmPackage)
			installers = append(installers, appendNpmLSPInstallPolicy(isolatedLSPInstallStep(name, strings.Join(args, " ")), false, true))
		}
	}
	return append(GenerateRuntimeSetupSteps(runtimes, nil), installers...)
}

func appendNpmLSPInstallPolicy(step GitHubActionStep, runInstallScripts, cooldownEnabled bool) GitHubActionStep {
	if !runInstallScripts || cooldownEnabled {
		step = append(step, "        env:")
	}
	if !runInstallScripts {
		step = append(step, "          NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	}
	if cooldownEnabled {
		step = append(step, fmt.Sprintf("          NPM_CONFIG_MIN_RELEASE_AGE: '%d'", npmDefaultCooldownDays))
	}
	return append(step, "        timeout-minutes: 10")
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
