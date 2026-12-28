package workflow

import (
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// unverifiedCreatorActionPrefixes lists action owner/repo prefixes whose publishers are not
// GitHub-verified on the Marketplace. The compiler injects a zizmor suppression comment before
// any uses: line whose action reference starts with one of these prefixes so that the
// informational github_action_from_unverified_creator_used finding is acknowledged in the
// compiled output. All such actions are already SHA-pinned by the compiler, so the residual
// risk is publisher-identity compromise rather than mutable-ref tampering.
//
// Runtimes handled in generateSetupStep (erlef/, astral-sh/) emit the annotation inline in
// the GitHubActionStep slice and do not rely on this list; they are included here as a
// belt-and-suspenders fallback for any code path that emits those uses: lines outside of
// generateSetupStep.
var unverifiedCreatorActionPrefixes = []string{
	"safedep/",
	"super-linter/",
	"actions-ecosystem/",
	"erlef/",
	"astral-sh/",
}

func renderGeneratedStep(step actions.Step, fields map[string]any) (string, error) {
	if _, authored := step.(actions.RawStep); authored {
		return ConvertStepToYAML(fields)
	}
	if action, ok := step.(actions.ActionStep); ok {
		const annotation = "zizmor: ignore[github_action_from_unverified_creator_used]"
		for _, prefix := range unverifiedCreatorActionPrefixes {
			if strings.HasPrefix(action.Uses, prefix) && !strings.Contains(action.Before["uses"], annotation) {
				before := make(map[string]string)
				maps.Copy(before, action.Before)
				before["uses"] = strings.TrimPrefix(before["uses"]+"\n"+annotation, "\n")
				action.Before = before
				return actions.RenderStep(action, fields)
			}
		}
	}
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
	return actions.RenderStep(actions.AuthoredStep(stepMap), stepMap)
}
