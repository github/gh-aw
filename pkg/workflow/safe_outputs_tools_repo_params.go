package workflow

import "github.com/github/gh-aw/pkg/workflow/safeoutputs"

type repoTargetAccessor func(*SafeOutputsConfig) *SafeOutputTargetConfig

// addRepoParameterIfNeeded adds a "repo" parameter to the tool's inputSchema
// if the safe output configuration has allowed-repos entries or a wildcard "*" target-repo
func addRepoParameterIfNeeded(tool map[string]any, toolName string, safeOutputs *SafeOutputsConfig) {
	param := computeRepoParamForTool(toolName, safeOutputs)
	if param == nil {
		return
	}
	// Get the inputSchema
	inputSchema, ok := tool["inputSchema"].(map[string]any)
	if !ok {
		return
	}

	properties, ok := inputSchema["properties"].(map[string]any)
	if !ok {
		return
	}

	properties["repo"] = param
}

func computeRepoParamForTool(toolName string, safeOutputs *SafeOutputsConfig) map[string]any {
	if safeOutputs == nil {
		return nil
	}
	handler, ok := lookupSafeOutputTool(toolName)
	if !ok || handler.typed.repoTarget == nil {
		return nil
	}
	return safeoutputs.RepoParameter(handler.typed.repoTarget(safeOutputs))
}
