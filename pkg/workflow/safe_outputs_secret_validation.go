package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

const safeOutputsDocsURL = "https://github.github.com/gh-aw/reference/safe-outputs/"

type safeOutputSecretRequirement struct {
	secretNames  []string
	name         string
	docsAnchor   string
	envOverrides map[string]string
}

func getSafeOutputSecretRequirements(data *WorkflowData) []safeOutputSecretRequirement {
	if data == nil || data.SafeOutputs == nil {
		return nil
	}
	config := data.SafeOutputs
	if data.Environment != nil && data.Environment != "" || config.Environment != nil && config.Environment != "" {
		return nil
	}

	var requirements []safeOutputSecretRequirement
	return requirements
}

func buildSafeOutputSecretValidationSteps(requirements []safeOutputSecretRequirement) []actions.RunStep {
	steps := make([]actions.RunStep, 0, len(requirements))
	for i, requirement := range requirements {
		steps = append(steps, secretValidationStep(EngineSecretValidationConfig{
			SecretNames: requirement.secretNames,
			EngineName:  requirement.name,
			DocsURL:     safeOutputsDocsURL + requirement.docsAnchor,
		}, requirement.envOverrides, safeOutputSecretValidationStepID(i)))
	}
	return steps
}

func safeOutputSecretValidationStepID(index int) string {
	return fmt.Sprintf("validate-safe-output-secret-%d", index+1)
}

func hasSafeOutputSecretValidationSteps(data *WorkflowData) bool {
	return len(getSafeOutputSecretRequirements(data)) > 0
}

func hasSecretValidationStep(engine CodingAgentEngine, data *WorkflowData) bool {
	return EngineHasValidateSecretStep(engine, data) || hasSafeOutputSecretValidationSteps(data)
}
