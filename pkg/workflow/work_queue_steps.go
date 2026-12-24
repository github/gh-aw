package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func workQueueStagedEnv(trialMode bool, outputs *SafeOutputsConfig) []workQueueEnv {
	var staged *TemplatableBool
	if outputs != nil {
		staged = outputs.Staged
	}
	if value := resolveSafeOutputsStagedValue(trialMode, staged); value != nil {
		return []workQueueEnv{{Key: "GH_AW_SAFE_OUTPUTS_STAGED", Value: *value}}
	}
	return nil
}

// workQueueProjectorEnv passes the Issue projector token, and whether it is required.
func workQueueProjectorEnv(token string, required bool) []workQueueEnv {
	env := []workQueueEnv{{Key: "GH_AW_WORK_QUEUE_PROJECTOR_TOKEN", Value: token}}
	if required {
		env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED", Value: "true"})
	}
	return env
}

const workQueueDefaultToken = workflowyaml.WorkQueueDefaultToken

type workQueueStep = workflowyaml.WorkQueueStep
type workQueueEnv = workflowyaml.WorkQueueEnv
