package model

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	yaml "github.com/goccy/go-yaml"
)

var runsOnSnippetLog = logger.New("workflow:runs_on_snippet")

func runsOnMarshalOptions() []yaml.EncodeOption {
	opts := append([]yaml.EncodeOption{}, DefaultMarshalOptions...)
	return append(opts, yaml.IndentSequence(true))
}

// renderRunsOnSnippet serializes a runs-on value into a "runs-on: ..." YAML snippet.
// Returns empty string for empty/unset values.
func RenderRunsOnSnippet(value any) string {
	if IsEmptyRunsOnValue(value) {
		return ""
	}

	var yamlBytes []byte
	var err error
	if valueMap, ok := value.(map[string]any); ok {
		orderedValue := OrderMapFields(valueMap, []string{})
		yamlBytes, err = MarshalYAMLWithOptions(yaml.MapSlice{{Key: "runs-on", Value: orderedValue}}, runsOnMarshalOptions()...)
	} else {
		yamlBytes, err = MarshalYAMLWithOptions(map[string]any{"runs-on": value}, runsOnMarshalOptions()...)
	}
	if err != nil {
		runsOnSnippetLog.Printf("Failed to marshal runs-on snippet: %v", err)
		return ""
	}

	return strings.TrimSuffix(string(yamlBytes), "\n")
}

func IsEmptyRunsOnValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []string:
		for _, label := range v {
			if strings.TrimSpace(label) != "" {
				return false
			}
		}
		return true
	case []any:
		if len(v) == 0 {
			return true
		}
		for _, label := range v {
			label, ok := label.(string)
			if !ok || strings.TrimSpace(label) != "" {
				return false
			}
		}
		return true
	case map[string]any:
		if len(v) == 0 {
			return true
		}

		group, hasGroup := v["group"].(string)
		labelsAny, hasLabelsAny := v["labels"].([]any)
		labelsStr, hasLabelsStr := v["labels"].([]string)
		if !hasGroup && !hasLabelsAny && !hasLabelsStr {
			return false
		}
		return strings.TrimSpace(group) == "" && len(labelsAny) == 0 && len(labelsStr) == 0
	default:
		return false
	}
}

// DefaultMarshalOptions provides standard YAML formatting options
// used throughout gh-aw for workflow and frontmatter generation.
//
// These options ensure consistent YAML output that follows GitHub Actions
// conventions and best practices:
//   - yaml.Indent(2): Use 2-space indentation (GitHub Actions standard)
//   - yaml.UseLiteralStyleIfMultiline(true): Use literal block scalars (|)
//     for multiline strings to preserve formatting and readability
var DefaultMarshalOptions = []yaml.EncodeOption{
	yaml.Indent(2),                        // Use 2-space indentation
	yaml.UseLiteralStyleIfMultiline(true), // Use literal block scalars for multiline strings
}
