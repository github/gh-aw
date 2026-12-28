package workflow

import (
	"fmt"

	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func renderGeneratedStep(step actions.Step, fields map[string]any) (string, error) {
	text, err := actions.RenderStep(step, fields)
	if err != nil {
		return "", err
	}
	env, _ := fields["env"].(map[string]any)
	if _, prompt := env["GH_AW_PROMPT_CONFIG"]; prompt {
		intended := map[string]string{}
		for key, value := range env {
			if strings.HasPrefix(key, "GH_AW_PROMPT_CONTENT_") {
				content, ok := value.(string)
				if !ok {
					return "", fmt.Errorf("prompt content %s must be a string", key)
				}
				intended[key] = content
			}
		}
		if err := validatePromptContentRoundTrip([]byte(text), 1, intended); err != nil {
			return "", err
		}
	}
	return text, nil
}

func authoredStep(fields map[string]any) jobsteps.List {
	return jobsteps.AuthoredWithRenderer(fields, func(_ actions.Step, fields map[string]any) (string, error) {
		return ConvertStepToYAML(fields)
	})
}

// ConvertStepToYAML converts a step map to YAML string with proper indentation.
// This is a shared utility function used by all engines and the compiler.
func ConvertStepToYAML(stepMap map[string]any) (string, error) {
	return renderGeneratedStep(actions.IndexedStep{}, stepMap)
}
