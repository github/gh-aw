package workflow

import "github.com/github/gh-aw/pkg/workflow/safeoutputs"

type repoTargetAccessor func(*SafeOutputsConfig) *SafeOutputTargetConfig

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
