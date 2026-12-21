package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/ghaccess"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
)

// InferGitHubAppTokenPermissionsFromShellScripts returns permission-* inputs
// for scripts that contain only GitHub CLI read operations whose scopes are
// explicitly known. It declines to infer permissions for write, unknown, or
// unrecognized API operations so callers can require manual review.
func InferGitHubAppTokenPermissionsFromShellScripts(scripts []string) (map[string]string, bool) {
	inferred, ok := ghaccess.KnownReads(scripts)
	if !ok {
		return nil, false
	}
	fields := convertPermissionsToAppTokenFields(permissions.NewFromMap(inferred))
	for scope := range inferred {
		if scope == PermissionScope("secrets") || scope == PermissionScope("variables") {
			fields["permission-"+string(scope)] = "read"
		}
	}
	if len(fields) == 0 {
		return nil, false
	}
	return fields, true
}

// extractRunScriptsFromSectionYAML parses a step-section YAML string (e.g. as stored in
// WorkflowData.PreSteps, PostSteps, PreAgentSteps, or CustomSteps) and returns the `run`
// script text from every step. sectionName must match the top-level key in the YAML
// (e.g. "pre-steps", "post-steps", "pre-agent-steps", "steps").
func extractRunScriptsFromSectionYAML(sectionYAML, sectionName string) []string {
	if sectionYAML == "" {
		return nil
	}
	var wrapper map[string][]map[string]any
	if err := yaml.Unmarshal([]byte(sectionYAML), &wrapper); err != nil {
		return nil
	}
	steps := wrapper[sectionName]
	if len(steps) == 0 {
		return nil
	}
	var scripts []string
	for _, step := range steps {
		if runVal, ok := step["run"].(string); ok && runVal != "" {
			scripts = append(scripts, runVal)
		}
	}
	return scripts
}

// extractRunScriptsFromJobSection returns the `run` script text from every step in the
// named section (e.g. "pre-steps", "steps", "post-steps") of the named job configuration
// inside the frontmatter jobs map.
//
// It is a read-only extraction: it never mutates the jobs map.
func extractRunScriptsFromJobSection(jobs map[string]any, jobName, sectionName string) []string {
	if len(jobs) == 0 {
		return nil
	}

	jobConfig, ok := jobs[jobName]
	if !ok {
		return nil
	}

	configMap, ok := jobConfig.(map[string]any)
	if !ok {
		return nil
	}

	raw, ok := configMap[sectionName]
	if !ok {
		return nil
	}

	stepsList, ok := raw.([]any)
	if !ok {
		return nil
	}

	var scripts []string
	for _, step := range stepsList {
		stepMap, ok := step.(map[string]any)
		if !ok {
			continue
		}
		if runVal, ok := stepMap["run"].(string); ok && runVal != "" {
			scripts = append(scripts, runVal)
		}
	}
	return scripts
}
