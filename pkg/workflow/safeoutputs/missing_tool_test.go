//go:build !integration

package safeoutputs

import (
	"testing"
)

func TestMissingToolConfigParsing(t *testing.T) {

	tests := []struct {
		name              string
		configData        map[string]any
		expectMax         int
		expectCreateIssue *string
		expectTitlePrefix string
		expectLabels      []string
		expectError       bool
	}{
		{
			name:              "Empty config - defaults",
			configData:        map[string]any{"missing-tool": nil},
			expectMax:         0,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name: "Config with max as int",
			configData: map[string]any{
				"missing-tool": map[string]any{"max": 5},
			},
			expectMax:         5,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name: "Config with max as float64 (from YAML)",
			configData: map[string]any{
				"missing-tool": map[string]any{"max": float64(10)},
			},
			expectMax:         10,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name: "Config with max as int64",
			configData: map[string]any{
				"missing-tool": map[string]any{"max": int64(15)},
			},
			expectMax:         15,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name:       "No missing-tool key",
			configData: map[string]any{},
			expectMax:  -1, // Indicates nil config
		},
		{
			name: "Explicit false disables missing-tool",
			configData: map[string]any{
				"missing-tool": false,
			},
			expectMax: -1, // Indicates nil config (disabled)
		},
		{
			name: "create-issue explicitly disabled",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"create-issue": false,
				},
			},
			expectMax:         0,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name: "create-issue as expression",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"create-issue": "${{ inputs.create-issue }}",
				},
			},
			expectMax:         0,
			expectCreateIssue: strPtr("${{ inputs.create-issue }}"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{},
		},
		{
			name: "Custom title-prefix",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"title-prefix": "🔧 Missing:",
				},
			},
			expectMax:         0,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "🔧 Missing:",
			expectLabels:      []string{},
		},
		{
			name: "Custom labels",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"labels": []any{"bug", "enhancement", "missing-tool"},
				},
			},
			expectMax:         0,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{"bug", "enhancement", "missing-tool"},
		},
		{
			name: "Custom labels as []string",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"labels": []string{"bug", "enhancement", "missing-tool"},
				},
			},
			expectMax:         0,
			expectCreateIssue: strPtr("false"),
			expectTitlePrefix: "[missing tool]",
			expectLabels:      []string{"bug", "enhancement", "missing-tool"},
		},
		{
			name: "Full configuration",
			configData: map[string]any{
				"missing-tool": map[string]any{
					"max":          3,
					"create-issue": true,
					"title-prefix": "[Tool Missing]",
					"labels":       []any{"needs-triage", "missing-tool"},
				},
			},
			expectMax:         3,
			expectCreateIssue: strPtr("true"),
			expectTitlePrefix: "[Tool Missing]",
			expectLabels:      []string{"needs-triage", "missing-tool"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseMissingToolConfig(tt.configData)

			if tt.expectMax == -1 {
				if config != nil {
					t.Error("Expected nil config when missing-tool key is absent or disabled")
				}
			} else {
				if config == nil {
					t.Fatal("Expected non-nil config")
				}
				if TemplatableIntValue(config.Max) != tt.expectMax {
					t.Errorf("Expected max %d, got %v", tt.expectMax, config.Max)
				}
				if tt.expectCreateIssue == nil {
					if config.CreateIssue != nil {
						t.Errorf("Expected create-issue nil, got %q", *config.CreateIssue)
					}
				} else {
					if config.CreateIssue == nil {
						t.Errorf("Expected create-issue %q, got nil", *tt.expectCreateIssue)
					} else if *config.CreateIssue != *tt.expectCreateIssue {
						t.Errorf("Expected create-issue %q, got %q", *tt.expectCreateIssue, *config.CreateIssue)
					}
				}
				if config.TitlePrefix != tt.expectTitlePrefix {
					t.Errorf("Expected title-prefix %q, got %q", tt.expectTitlePrefix, config.TitlePrefix)
				}
				if len(config.Labels) != len(tt.expectLabels) {
					t.Errorf("Expected %d labels, got %d", len(tt.expectLabels), len(config.Labels))
				} else {
					for i, label := range tt.expectLabels {
						if config.Labels[i] != label {
							t.Errorf("Expected label[%d] %q, got %q", i, label, config.Labels[i])
						}
					}
				}
			}
		})
	}
}

// TestMissingToolReportAsFailureConfig verifies the report-as-failure field behavior.
func TestMissingToolReportAsFailureConfig(t *testing.T) {

	tests := []struct {
		name                  string
		configData            map[string]any
		expectReportAsFailure *string
	}{
		{
			name:                  "Default (nil value) - report-as-failure defaults to true",
			configData:            map[string]any{"missing-tool": nil},
			expectReportAsFailure: strPtr("true"),
		},
		{
			name: "Map config without report-as-failure key - defaults to true",
			configData: map[string]any{
				"missing-tool": map[string]any{"max": 3},
			},
			expectReportAsFailure: strPtr("true"),
		},
		{
			name: "report-as-failure explicitly false",
			configData: map[string]any{
				"missing-tool": map[string]any{"report-as-failure": false},
			},
			expectReportAsFailure: strPtr("false"),
		},
		{
			name: "report-as-failure explicitly true",
			configData: map[string]any{
				"missing-tool": map[string]any{"report-as-failure": true},
			},
			expectReportAsFailure: strPtr("true"),
		},
		{
			name: "report-as-failure as expression",
			configData: map[string]any{
				"missing-tool": map[string]any{"report-as-failure": "${{ inputs.report-as-failure }}"},
			},
			expectReportAsFailure: strPtr("${{ inputs.report-as-failure }}"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseMissingToolConfig(tt.configData)
			if tt.expectReportAsFailure == nil {
				if config != nil && config.ReportAsFailure != nil {
					t.Errorf("Expected report-as-failure nil, got %q", *config.ReportAsFailure)
				}
			} else {
				if config == nil {
					t.Fatal("Expected non-nil config")
				}
				if config.ReportAsFailure == nil {
					t.Errorf("Expected report-as-failure %q, got nil", *tt.expectReportAsFailure)
				} else if *config.ReportAsFailure != *tt.expectReportAsFailure {
					t.Errorf("Expected report-as-failure %q, got %q", *tt.expectReportAsFailure, *config.ReportAsFailure)
				}
			}
		})
	}
}

// TestReportIncompleteDoesNotHaveReportAsFailure verifies that report-incomplete does not parse report-as-failure.
func TestReportIncompleteDoesNotHaveReportAsFailure(t *testing.T) {
	configData := map[string]any{
		"report-incomplete": map[string]any{"report-as-failure": false},
	}
	config := new(safeOutputDecoder).parseReportIncompleteConfig(configData)
	if config == nil {
		t.Fatal("Expected non-nil config")
	}
	// report-as-failure should NOT be parsed for report-incomplete
	if config.ReportAsFailure != nil {
		t.Errorf("Expected ReportAsFailure nil for report-incomplete, got %q", *config.ReportAsFailure)
	}
}
