package jobsteps

import (
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

func RenderGeneratedStep(step actions.Step, fields map[string]any) (string, error) {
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
		if err := ValidatePromptContentRoundTrip([]byte(text), 1, intended); err != nil {
			return "", err
		}
	}
	return text, nil
}

type PromptStep struct {
	Name string            `yaml:"name,omitempty"`
	ID   string            `yaml:"id,omitempty"`
	Uses string            `yaml:"uses,omitempty"`
	Run  string            `yaml:"run,omitempty"`
	With map[string]any    `yaml:"with,omitempty"`
	Env  map[string]string `yaml:"env,omitempty"`
}

func ValidatePromptContentRoundTrip(encoded []byte, count int, intendedPromptContent map[string]string) error {
	var decoded []PromptStep
	if err := yaml.Unmarshal(encoded, &decoded); err != nil {
		return fmt.Errorf("parse encoded prompt steps: %w", err)
	}
	if len(decoded) != count {
		return fmt.Errorf("YAML round trip changed the prompt step count — expected %d, got %d", count, len(decoded))
	}
	seenContent := make(map[string]struct{}, len(intendedPromptContent))
	for _, step := range decoded {
		for key, actual := range step.Env {
			if !strings.HasPrefix(key, "GH_AW_PROMPT_CONTENT_") {
				continue
			}
			expected, exists := intendedPromptContent[key]
			if !exists {
				return fmt.Errorf("YAML round trip produced unexpected %s in prompt step %q", key, step.Name)
			}
			if actual != expected {
				return fmt.Errorf("YAML round trip changed %s in prompt step %q — expected prompt content to be preserved exactly", key, step.Name)
			}
			if _, duplicate := seenContent[key]; duplicate {
				return fmt.Errorf("YAML round trip duplicated %s in prompt steps", key)
			}
			seenContent[key] = struct{}{}
		}
	}
	for key := range intendedPromptContent {
		if _, exists := seenContent[key]; !exists {
			return fmt.Errorf("YAML round trip changed %s in prompt steps — expected prompt content to be preserved exactly", key)
		}
	}
	return nil
}
