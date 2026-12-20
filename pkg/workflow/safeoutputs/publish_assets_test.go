//go:build !integration

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"testing"
)

func TestParseUploadAssetConfig(t *testing.T) {

	tests := []struct {
		name     string
		input    map[string]any
		expected *model.UploadAssetsConfig
	}{
		{
			name: "upload-asset config with custom values",
			input: map[string]any{
				"upload-asset": map[string]any{
					"branch":       "my-assets/${{ github.event.repository.name }}",
					"max-size":     5120,
					"allowed-exts": []any{".jpg", ".png", ".txt"},
					"github-token": "${{ secrets.CUSTOM_TOKEN }}",
				},
			},
			expected: &model.UploadAssetsConfig{
				BranchName:           "my-assets/${{ github.event.repository.name }}",
				MaxSizeKB:            5120,
				AllowedExts:          []string{".jpg", ".png", ".txt"},
				BaseSafeOutputConfig: model.BaseSafeOutputConfig{GitHubToken: "${{ secrets.CUSTOM_TOKEN }}"},
			},
		},
		{
			name: "upload-asset config with max",
			input: map[string]any{
				"upload-asset": map[string]any{
					"max": 5,
				},
			},
			expected: &model.UploadAssetsConfig{
				BranchName:           "assets/${{ github.workflow }}",
				MaxSizeKB:            10240,
				AllowedExts:          []string{".png", ".jpg", ".jpeg"},
				BaseSafeOutputConfig: model.BaseSafeOutputConfig{Max: strPtr("5")},
			},
		},
		{
			name: "upload-asset config normalizes allowed-exts without dots",
			input: map[string]any{
				"upload-asset": map[string]any{
					"allowed-exts": []any{"png", " SVG ", ".jpg", "png"},
				},
			},
			expected: &model.UploadAssetsConfig{
				BranchName:           "assets/${{ github.workflow }}",
				MaxSizeKB:            10240,
				AllowedExts:          []string{".png", ".svg", ".jpg"},
				BaseSafeOutputConfig: model.BaseSafeOutputConfig{},
			},
		},
		{
			name: "upload-asset config preserves github actions expressions in allowed-exts",
			input: map[string]any{
				"upload-asset": map[string]any{
					"allowed-exts": []any{"${{ inputs.allowed_exts }}", " PNG "},
				},
			},
			expected: &model.UploadAssetsConfig{
				BranchName:           "assets/${{ github.workflow }}",
				MaxSizeKB:            10240,
				AllowedExts:          []string{"${{ inputs.allowed_exts }}", ".png"},
				BaseSafeOutputConfig: model.BaseSafeOutputConfig{},
			},
		},
		{
			name:     "no upload-asset config",
			input:    map[string]any{},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := new(safeOutputDecoder).parseUploadAssetConfig(tt.input)

			if tt.expected == nil {
				if result != nil {
					t.Errorf("Expected nil, got %+v", result)
				}
				return
			}

			if result == nil {
				t.Errorf("Expected %+v, got nil", tt.expected)
				return
			}

			if result.BranchName != tt.expected.BranchName {
				t.Errorf("BranchName: expected %s, got %s", tt.expected.BranchName, result.BranchName)
			}

			if result.MaxSizeKB != tt.expected.MaxSizeKB {
				t.Errorf("MaxSizeKB: expected %d, got %d", tt.expected.MaxSizeKB, result.MaxSizeKB)
			}

			if result.GitHubToken != tt.expected.GitHubToken {
				t.Errorf("GitHubToken: expected %s, got %s", tt.expected.GitHubToken, result.GitHubToken)
			}

			if (result.Max == nil) != (tt.expected.Max == nil) || (result.Max != nil && *result.Max != *tt.expected.Max) {
				t.Errorf("Max: expected %v, got %v", tt.expected.Max, result.Max)
			}

			if len(result.AllowedExts) != len(tt.expected.AllowedExts) {
				t.Errorf("AllowedExts length: expected %d, got %d", len(tt.expected.AllowedExts), len(result.AllowedExts))
			}
			for i := range tt.expected.AllowedExts {
				if i >= len(result.AllowedExts) {
					break
				}
				if result.AllowedExts[i] != tt.expected.AllowedExts[i] {
					t.Errorf("AllowedExts[%d]: expected %s, got %s", i, tt.expected.AllowedExts[i], result.AllowedExts[i])
				}
			}
		})
	}
}
