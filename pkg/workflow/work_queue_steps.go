package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// workQueueStagedEnv is the GH_AW_SAFE_OUTPUTS_STAGED line of a queue step, if staged.
func workQueueStagedEnv(trialMode bool, data *WorkflowData) []string {
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	return buildTemplatableEnvVar("GH_AW_SAFE_OUTPUTS_STAGED", resolveSafeOutputsStagedValue(trialMode, staged))
}

// workQueueProjectorEnv passes the Issue projector token, and whether it is required.
func workQueueProjectorEnv(token string, required bool) []string {
	lines := []string{"          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN: " + token + "\n"}
	if required {
		lines = append(lines, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: \"true\"\n")
	}
	return lines
}

const workQueueDefaultToken = workflowyaml.WorkQueueDefaultToken

type workQueueStep workflowyaml.WorkQueueStep

func (s workQueueStep) lines() []string { return workflowyaml.WorkQueueStep(s).Lines() }
