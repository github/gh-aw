//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestMissingDataSafeOutput(t *testing.T) {
	tests := []struct {
		name         string
		frontmatter  map[string]any
		expectConfig bool
		expectJob    bool
		expectMax    int
	}{
		{
			name:         "No safe-outputs config should NOT enable missing-data by default",
			frontmatter:  map[string]any{"name": "Test"},
			expectConfig: false,
			expectJob:    false,
			expectMax:    0,
		},
		{
			name: "Safe-outputs with other config should enable missing-data by default",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
				},
			},
			expectConfig: true,
			expectJob:    false, // Job not built in config test
			expectMax:    0,
		},
		{
			name: "Explicit missing-data: false should disable it",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
					"missing-data": false,
				},
			},
			expectConfig: false,
			expectJob:    false,
			expectMax:    0,
		},
		{
			name: "Explicit missing-data config with max",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"missing-data": map[string]any{
						"max": 5,
					},
				},
			},
			expectConfig: true,
			expectJob:    false,
			expectMax:    5,
		},
		{
			name: "Missing-data with other safe outputs",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
					"missing-data": nil,
				},
			},
			expectConfig: true,
			expectJob:    false,
			expectMax:    0,
		},
		{
			name: "Empty missing-data config",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"missing-data": nil,
				},
			},
			expectConfig: true,
			expectJob:    false,
			expectMax:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			// Extract safe outputs config
			safeOutputs := compiler.extractSafeOutputsConfig(tt.frontmatter)

			// Verify config expectations
			if tt.expectConfig {
				if safeOutputs == nil {
					t.Fatal("Expected SafeOutputsConfig to be created, but it was nil")
				}
				if safeOutputs.MissingData == nil {
					t.Error("Expected MissingData config to be present, but it was nil")
				} else {
					if safeoutputs.TemplatableIntValue(safeOutputs.MissingData.Max) != tt.expectMax {
						t.Errorf("Expected Max=%d, got Max=%v", tt.expectMax, safeOutputs.MissingData.Max)
					}
				}
			} else {
				if safeOutputs != nil && safeOutputs.MissingData != nil {
					t.Error("Expected MissingData config to be nil, but it was present")
				}
			}
		})
	}
}
