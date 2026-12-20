package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

type repoTargetAccessor func(*model.SafeOutputsConfig) *model.SafeOutputTargetConfig

func ComputeRepoParamForTool(toolName string, safeOutputs *model.SafeOutputsConfig) map[string]any {
	if safeOutputs == nil {
		return nil
	}
	handler, ok := lookupSafeOutputTool(toolName)
	if !ok || handler.typed.repoTarget == nil {
		return nil
	}
	return RepoParameter(handler.typed.repoTarget(safeOutputs))
}
