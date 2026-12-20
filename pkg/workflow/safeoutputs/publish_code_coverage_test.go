//go:build !integration

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"testing"
)

func TestParseUploadCodeCoverageConfig(t *testing.T) {

	tests := []struct {
		name     string
		input    map[string]any
		expected *model.UploadCodeCoverageConfig
	}{
		{
			name: "upload-code-coverage config with custom values",
			input: map[string]any{
				"upload-code-coverage": map[string]any{
					"fail-on-error":               false,
					"wait-for-processing-timeout": 60,
					"github-token":                "${{ secrets.CUSTOM_TOKEN }}",
				},
			},
			expected: &model.UploadCodeCoverageConfig{
				FailOnError:              boolPtr(false),
				WaitForProcessingTimeout: 60,
				BaseSafeOutputConfig:     model.BaseSafeOutputConfig{GitHubToken: "${{ secrets.CUSTOM_TOKEN }}", Max: strPtr("1")},
			},
		},
		{
			name: "upload-code-coverage config with defaults (empty map)",
			input: map[string]any{
				"upload-code-coverage": map[string]any{},
			},
			expected: &model.UploadCodeCoverageConfig{
				FailOnError:              boolPtr(true),
				WaitForProcessingTimeout: defaultCodeCoverageWaitForProcessingTimeout,
				BaseSafeOutputConfig:     model.BaseSafeOutputConfig{Max: strPtr("1")},
			},
		},
		{
			name: "upload-code-coverage config null value uses defaults",
			input: map[string]any{
				"upload-code-coverage": nil,
			},
			expected: &model.UploadCodeCoverageConfig{
				FailOnError:              boolPtr(true),
				WaitForProcessingTimeout: defaultCodeCoverageWaitForProcessingTimeout,
				BaseSafeOutputConfig:     model.BaseSafeOutputConfig{Max: strPtr("1")},
			},
		},
		{
			name: "upload-code-coverage explicitly disabled",
			input: map[string]any{
				"upload-code-coverage": false,
			},
			expected: nil,
		},
		{
			name:     "no upload-code-coverage config",
			input:    map[string]any{},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := new(safeOutputDecoder).parseUploadCodeCoverageConfig(tt.input)

			if tt.expected == nil {
				if result != nil {
					t.Errorf("expected nil, got %+v", result)
				}
				return
			}

			if result == nil {
				t.Fatalf("expected %+v, got nil", tt.expected)
			}

			if result.FailOnError == nil || tt.expected.FailOnError == nil || *result.FailOnError != *tt.expected.FailOnError {
				t.Errorf("FailOnError = %v, want %v", result.FailOnError, tt.expected.FailOnError)
			}
			if result.WaitForProcessingTimeout != tt.expected.WaitForProcessingTimeout {
				t.Errorf("WaitForProcessingTimeout = %d, want %d", result.WaitForProcessingTimeout, tt.expected.WaitForProcessingTimeout)
			}
			if result.GitHubToken != tt.expected.GitHubToken {
				t.Errorf("GitHubToken = %q, want %q", result.GitHubToken, tt.expected.GitHubToken)
			}
			gotMax := ""
			if result.Max != nil {
				gotMax = *result.Max
			}
			wantMax := ""
			if tt.expected.Max != nil {
				wantMax = *tt.expected.Max
			}
			if gotMax != wantMax {
				t.Errorf("Max = %q, want %q", gotMax, wantMax)
			}
		})
	}
}
