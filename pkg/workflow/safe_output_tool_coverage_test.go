//go:build !integration

package workflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/require"
)

func TestCompilerCollectorSchemaIsolation(t *testing.T) {
	compiler := NewCompiler()
	for _, data := range []string{"  data:\n    verdict: string\n", ""} {
		const path = "verdict.md"
		source := "---\non: workflow_dispatch\nsafe-outputs:\n  create-issue:\n  close-issue:\n" + data + "---\nReport a verdict.\n"
		workflow, err := compiler.ParseWorkflowString(source, path)
		require.NoError(t, err)
		lock, err := compiler.CompileToYAML(workflow, path)
		require.NoError(t, err)
		var rules map[string]safeoutputs.TypeValidationConfig
		for _, step := range lockJobs(t, lock)["agent"]["steps"].([]any) {
			env, _ := step.(map[string]any)["env"].(map[string]any)
			if raw, ok := env["GH_AW_VALIDATION_JSON"].(string); ok {
				require.NoError(t, json.Unmarshal([]byte(raw), &rules))
				break
			}
		}
		require.Contains(t, rules, "close_issue")
		require.False(t, rules["close_issue"].DataEnabled)
		require.Nil(t, rules["close_issue"].DataSchema)
		require.Contains(t, rules, "create_issue")
		create := rules["create_issue"]
		require.Equal(t, data != "", create.DataEnabled)
		if data == "" {
			require.Nil(t, create.DataSchema)
		} else {
			require.Equal(t, map[string]any{"verdict": map[string]any{"type": "string"}}, create.DataSchema["properties"])
		}
	}
}

func TestValidationConfigCoversToolInputSchemas(t *testing.T) {
	var tools []struct {
		Name        string `json:"name"`
		InputSchema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal([]byte(setup.SafeOutputsTools), &tools); err != nil {

		t.Fatalf("failed to parse safe outputs tool schema: %v", err)
	}

	metadataFields := map[string]bool{"secrecy": true, "integrity": true}
	for _, tool := range tools {
		typeName := strings.ReplaceAll(tool.Name, "-", "_")
		config, ok := safeoutputs.ValidationConfig[typeName]
		if !ok {
			t.Errorf("%s tool is missing from ValidationConfig", tool.Name)
			continue
		}
		for fieldName := range tool.InputSchema.Properties {
			if metadataFields[fieldName] {
				continue
			}
			if _, ok := config.Fields[fieldName]; !ok {
				t.Errorf("%s tool input %q is missing from ValidationConfig", tool.Name, fieldName)
			}
		}
	}
}

func TestValidationConfigCoversInjectedToolProperties(t *testing.T) {
	configs := map[string]*SafeOutputsConfig{
		"omitted state-reason": {
			CloseIssues: &CloseIssuesConfig{},
		},
		"list state-reason and allowed-events": {
			CloseIssues: &CloseIssuesConfig{AllowedStateReason: []string{"completed", "duplicate"}},
			SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
				AllowedEvents: []string{"APPROVE", "COMMENT"},
			},
		},
	}

	for name, safeOutputs := range configs {
		t.Run(name, func(t *testing.T) {
			injections := safeoutputs.NewToolsMeta(safeOutputs).PropertyInjections
			for toolName, properties := range injections {
				for propertyName := range properties {
					if _, ok := safeoutputs.ValidationConfig[toolName].Fields[propertyName]; !ok {
						t.Errorf("%s injected property %q is missing from ValidationConfig", toolName, propertyName)
					}
				}
			}
		})
	}
}
