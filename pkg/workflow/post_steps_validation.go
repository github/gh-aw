package workflow

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/ghaccess"
)

var (
	postStepOutputRE     = regexp.MustCompile(`(?i)(?:\bagent_output\.json\b|(?:safeoutputs|safe-outputs)/output\.json\b|\boutputs\.jsonl\b|\bsafeoutputs\.jsonl\b|\bGH_AW_AGENT_OUTPUT\b|\bGH_AW_SAFE_OUTPUTS\b|steps\.set-runtime-paths\.outputs\.GH_AW_SAFE_OUTPUTS)`)
	postStepArtifactRoot = regexp.MustCompile(`(?i)^(?:/tmp/gh-aw|\$\{?RUNNER_TEMP\}?/gh-aw)(?:/\*\*)?/?$`)
)

func postStepArtifactPath(value string) bool {
	value = conditions.ExpressionReferencePattern(false, []string{"runner", "temp"}, 2, -1).ReplaceAllString(value, "$RUNNER_TEMP")
	return postStepArtifactRoot.MatchString(value)
}

var postStepFileInputActions = map[string][]string{
	"actions/cache":                 {"path"},
	"actions/upload-artifact":       {"path"},
	"actions/upload-pages-artifact": {"path"},
}

func extractPostStepMap(raw any) (map[string]any, bool) {
	if step, ok := raw.(map[string]any); ok {
		return step, true
	}
	if m, isMapAny := raw.(map[any]any); isMapAny {
		step := make(map[string]any, len(m))
		for k, v := range m {
			step[fmt.Sprint(k)] = v
		}
		return step, true
	}
	return nil, false
}

func extractPostStepScripts(step map[string]any) []string {
	scripts := []string{}
	if run, ok := step["run"].(string); ok {
		scripts = append(scripts, run)
	}
	if withRaw, ok := step["with"]; ok {
		if with, ok := extractPostStepMap(withRaw); ok {
			if script, ok := with["script"].(string); ok {
				scripts = append(scripts, script)
			}
		}
	}
	return scripts
}

// ValidatePostStepsSafeOutputs checks only user-provided post-steps, not compiler-generated steps.
// It verifies that post-steps do not access safe outputs output files directly, do not create issues
// directly without using safe-outputs, and do not expose secrets in env.
func ValidatePostStepsSafeOutputs(steps []any) error {
	for i, raw := range steps {
		step, ok := extractPostStepMap(raw)
		if !ok {
			continue
		}
		location := fmt.Sprintf("post-steps step %d", i+1)
		if err := validatePostStepMap(step, location); err != nil {
			return err
		}
	}
	return nil
}

func validatePostStepMap(step map[string]any, location string) error {
	if name, ok := step["name"].(string); ok && name != "" {
		location += fmt.Sprintf(" (%q)", name)
	}
	if err := validatePostStepInputs(step, location); err != nil {
		return err
	}
	for _, script := range extractPostStepScripts(step) {
		if ghaccess.CreatesIssue(script) {
			return issueCreationError(location)
		}
		if postStepOutputRE.MatchString(script) {
			return fmt.Errorf("%s accesses the safe outputs output file directly; use safe-outputs instead. See: https://github.github.com/gh-aw/reference/safe-outputs/", location)
		}
	}
	if children, ok := step["parallel"].([]any); ok {
		for i, child := range children {
			fields, valid := extractPostStepMap(child)
			if !valid {
				continue
			}
			if err := validatePostStepMap(fields, fmt.Sprintf("%s.parallel[%d]", location, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// validatePostStepsSafeOutputs is an unexported alias for ValidatePostStepsSafeOutputs.
func validatePostStepsSafeOutputs(steps []any) error {
	return ValidatePostStepsSafeOutputs(steps)
}

func validatePostStepInputs(step map[string]any, location string) error {
	if containsPostStepSecretEnv(step["env"]) {
		return fmt.Errorf("%s exposes a secret through its env section; secrets are not allowed in post-steps", location)
	}
	uses, ok := step["uses"].(string)
	if !ok {
		return nil
	}
	action, _, _ := strings.Cut(uses, "@")
	with, ok := extractPostStepMap(step["with"])
	if !ok {
		return nil
	}
	for _, input := range postStepFileInputActions[strings.ToLower(action)] {
		if path, exists := with[input]; exists && fileInputContainsSafeOutput(path) {
			return fmt.Errorf("%s reads a safe outputs file or its containing directory; use a narrower file path", location)
		}
	}
	return nil
}

func issueCreationError(location string) error {
	return fmt.Errorf("%s attempts to create an issue directly; use safe-outputs.create-issue instead. See: https://github.github.com/gh-aw/reference/safe-outputs/", location)
}

func containsPostStepSecret(value string) bool {
	for _, path := range conditions.InterpolationReferences(value) {
		if strings.EqualFold(path[0], "secrets") {
			return true
		}
	}
	return false
}

func containsPostStepSecretEnv(env any) bool {
	switch values := env.(type) {
	case string:
		return containsPostStepSecret(values)
	case map[string]any:
		for _, value := range values {
			if text, ok := value.(string); ok && containsPostStepSecret(text) {
				return true
			}
		}
	case map[any]any:
		for _, value := range values {
			if text, ok := value.(string); ok && containsPostStepSecret(text) {
				return true
			}
		}
	case map[string]string:
		for _, value := range values {
			if containsPostStepSecret(value) {
				return true
			}
		}
	}
	return false
}

func fileInputContainsSafeOutput(path any) bool {
	switch value := path.(type) {
	case string:
		trimmed := strings.Trim(strings.TrimSpace(value), `"'`)
		return postStepOutputRE.MatchString(value) || postStepArtifactPath(trimmed)
	case []any:
		return slices.ContainsFunc(value, fileInputContainsSafeOutput)
	}
	return false
}
