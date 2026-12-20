//go:build !integration

package safeoutputs

import (
	"testing"
)

func TestMissingDataConfigParsing(t *testing.T) {
	tests := []struct {
		name         string
		configData   map[string]any
		expectNil    bool
		expectMax    int
		expectIssue  *string
		expectTitle  string
		expectLabels []string
	}{
		{
			name: "Default config with nil value",
			configData: map[string]any{
				"missing-data": nil,
			},
			expectNil:    false,
			expectMax:    0,
			expectIssue:  strPtr("false"),
			expectTitle:  "[missing data]",
			expectLabels: []string{},
		},
		{
			name: "Config with create-issue disabled",
			configData: map[string]any{
				"missing-data": map[string]any{
					"create-issue": false,
				},
			},
			expectNil:    false,
			expectMax:    0,
			expectIssue:  strPtr("false"),
			expectTitle:  "[missing data]",
			expectLabels: []string{},
		},
		{
			name: "Config with create-issue as expression",
			configData: map[string]any{
				"missing-data": map[string]any{
					"create-issue": "${{ inputs.create-missing-data-issue }}",
				},
			},
			expectNil:    false,
			expectMax:    0,
			expectIssue:  strPtr("${{ inputs.create-missing-data-issue }}"),
			expectTitle:  "[missing data]",
			expectLabels: []string{},
		},
		{
			name: "Config with custom title and labels",
			configData: map[string]any{
				"missing-data": map[string]any{
					"title-prefix": "[data needed]",
					"labels":       []any{"data", "blocked"},
					"max":          10,
				},
			},
			expectNil:    false,
			expectMax:    10,
			expectIssue:  strPtr("false"),
			expectTitle:  "[data needed]",
			expectLabels: []string{"data", "blocked"},
		},
		{
			name: "Config explicitly disabled",
			configData: map[string]any{
				"missing-data": false,
			},
			expectNil:    true,
			expectMax:    0,
			expectIssue:  nil,
			expectTitle:  "",
			expectLabels: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			config := new(safeOutputDecoder).parseMissingDataConfig(tt.configData)

			if tt.expectNil {
				if config != nil {
					t.Error("Expected nil config, but got non-nil")
				}
				return
			}

			if config == nil {
				t.Fatal("Expected non-nil config, but got nil")
			}

			if TemplatableIntValue(config.Max) != tt.expectMax {
				t.Errorf("Expected Max=%d, got Max=%v", tt.expectMax, config.Max)
			}

			if tt.expectIssue == nil {
				if config.CreateIssue != nil {
					t.Errorf("Expected CreateIssue=nil, got CreateIssue=%q", *config.CreateIssue)
				}
			} else {
				if config.CreateIssue == nil {
					t.Errorf("Expected CreateIssue=%q, got CreateIssue=nil", *tt.expectIssue)
				} else if *config.CreateIssue != *tt.expectIssue {
					t.Errorf("Expected CreateIssue=%q, got CreateIssue=%q", *tt.expectIssue, *config.CreateIssue)
				}
			}

			if config.TitlePrefix != tt.expectTitle {
				t.Errorf("Expected TitlePrefix=%q, got TitlePrefix=%q", tt.expectTitle, config.TitlePrefix)
			}

			if len(config.Labels) != len(tt.expectLabels) {
				t.Errorf("Expected %d labels, got %d", len(tt.expectLabels), len(config.Labels))
			}
		})
	}
}
