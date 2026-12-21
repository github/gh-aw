package workflow

import (
	"encoding/json"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/goccy/go-yaml"
)

var runsOnSnippetLog = logger.New("workflow:runs_on_snippet")

// FormatRunsOn serialises a RunsOnValue to a YAML-compatible string that can
// be inlined directly after "runs-on: " in a generated workflow.
//
//   - empty / nil  → defaultRunsOn is returned
//   - single label → the label string (e.g. "ubuntu-latest")
//   - multiple labels → JSON-encoded flow sequence, e.g. ["self-hosted","linux"]
//
// For multi-label values json.Marshal is used so that any characters that are
// special in YAML or JSON (quotes, backslashes, …) are properly escaped.
// The schema already forbids newlines and control characters, providing a
// defence-in-depth against YAML injection.
func FormatRunsOn(runsOn RunsOnValue, defaultRunsOn string) string {
	if len(runsOn) == 0 {
		return defaultRunsOn
	}
	if len(runsOn) == 1 {
		if runsOn[0] == "" {
			return defaultRunsOn
		}
		return runsOn[0]
	}
	// Multiple labels: use json.Marshal to produce a properly-escaped YAML
	// flow sequence.  A JSON array is valid YAML flow sequence notation.
	encoded, err := json.Marshal([]string(runsOn))
	if err != nil {
		// []string marshalling never fails; fall back to the default just in case.
		return defaultRunsOn
	}
	return string(encoded)
}

func renderRunsOnSnippet(value any) string { return model.RenderRunsOnSnippet(value) }

func normalizeRunsOnSnippet(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	snippet := value
	if !strings.HasPrefix(snippet, "runs-on:") {
		snippet = "runs-on: " + snippet
	}

	var snippetMap map[string]any
	if err := yaml.Unmarshal([]byte(snippet), &snippetMap); err == nil {
		if runsOnValue, ok := snippetMap["runs-on"]; ok {
			if rendered := renderRunsOnSnippet(runsOnValue); rendered != "" {
				return rendered
			}
		}
	} else {
		runsOnSnippetLog.Printf("Could not parse runs-on snippet as YAML map, using raw form: %v", err)
	}
	return ensureRunsOnContinuationIndent(snippet)
}

// parseRunsOnSnippetValue decodes the YAML value inside a rendered "runs-on: ..." snippet.
func parseRunsOnSnippetValue(runsOn string) any {
	if strings.TrimSpace(runsOn) == "" {
		return nil
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(runsOn), &parsed); err != nil {
		return nil
	}
	return parsed["runs-on"]
}

func ensureRunsOnContinuationIndent(snippet string) string {
	lines := strings.Split(snippet, "\n")
	if len(lines) <= 1 {
		return snippet
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" || strings.HasPrefix(lines[i], " ") {
			continue
		}
		lines[i] = "  " + lines[i]
	}
	return strings.Join(lines, "\n")
}
