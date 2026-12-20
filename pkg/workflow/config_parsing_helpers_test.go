//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestExtractStringFromMap(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected string
	}{
		{
			name: "valid string value",
			input: map[string]any{
				"my-key": "my-value",
			},
			key:      "my-key",
			expected: "my-value",
		},
		{
			name: "empty string value",
			input: map[string]any{
				"my-key": "",
			},
			key:      "my-key",
			expected: "",
		},
		{
			name:     "missing key",
			input:    map[string]any{},
			key:      "my-key",
			expected: "",
		},
		{
			name: "non-string type",
			input: map[string]any{
				"my-key": 123,
			},
			key:      "my-key",
			expected: "",
		},
		{
			name: "string with special characters",
			input: map[string]any{
				"my-key": "[Special] 🎯 Value",
			},
			key:      "my-key",
			expected: "[Special] 🎯 Value",
		},
		{
			name: "different key returns different value",
			input: map[string]any{
				"key1": "value1",
				"key2": "value2",
			},
			key:      "key2",
			expected: "value2",
		},
		{
			name: "non-string value returns empty",
			input: map[string]any{
				"my-key": []string{"array", "value"},
			},
			key:      "my-key",
			expected: "",
		},
		{
			name: "nil value returns empty",
			input: map[string]any{
				"my-key": nil,
			},
			key:      "my-key",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := safeoutputs.ExtractStringFromMap(tt.input, tt.key, nil)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}

func TestExtractTitlePrefixFromMap(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected string
	}{
		{
			name: "valid title-prefix",
			input: map[string]any{
				"title-prefix": "[bot] ",
			},
			expected: "[bot] ",
		},
		{
			name: "empty title-prefix",
			input: map[string]any{
				"title-prefix": "",
			},
			expected: "",
		},
		{
			name:     "missing title-prefix field",
			input:    map[string]any{},
			expected: "",
		},
		{
			name: "title-prefix as non-string type",
			input: map[string]any{
				"title-prefix": 123,
			},
			expected: "",
		},
		{
			name: "title-prefix with special characters",
			input: map[string]any{
				"title-prefix": "[AI-Generated] 🤖 ",
			},
			expected: "[AI-Generated] 🤖 ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := safeoutputs.ExtractStringFromMap(tt.input, "title-prefix", nil)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}

func TestExtractTargetRepoFromMap(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected string
	}{
		{
			name: "valid target-repo",
			input: map[string]any{
				"target-repo": "owner/repo",
			},
			expected: "owner/repo",
		},
		{
			name: "wildcard target-repo (returns * for caller to validate)",
			input: map[string]any{
				"target-repo": "*",
			},
			expected: "*",
		},
		{
			name:     "missing target-repo field",
			input:    map[string]any{},
			expected: "",
		},
		{
			name: "target-repo as non-string type",
			input: map[string]any{
				"target-repo": 123,
			},
			expected: "",
		},
		{
			name: "target-repo with organization and repo",
			input: map[string]any{
				"target-repo": "github/docs",
			},
			expected: "github/docs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := safeoutputs.ExtractStringFromMap(tt.input, "target-repo", nil)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}

// Integration tests to verify the helpers work correctly in the parser functions

func TestParseSafeOutputsConfigWithSteer(t *testing.T) {
	compiler := &Compiler{}
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"steer": true,
		},
	}

	result := compiler.extractSafeOutputsConfig(frontmatter)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if !result.Steer {
		t.Fatal("expected steer to be enabled")
	}
	if result.CreatePullRequests != nil {
		t.Fatal("expected steer not to enable create-pull-request")
	}
}

// Test wildcard target-repo is now allowed for all create/close handlers

func TestParseBoolFromConfig(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected bool
	}{
		{
			name: "true value",
			input: map[string]any{
				"my-key": true,
			},
			key:      "my-key",
			expected: true,
		},
		{
			name: "false value",
			input: map[string]any{
				"my-key": false,
			},
			key:      "my-key",
			expected: false,
		},
		{
			name:     "missing key",
			input:    map[string]any{},
			key:      "my-key",
			expected: false,
		},
		{
			name: "non-bool type (string)",
			input: map[string]any{
				"my-key": "true",
			},
			key:      "my-key",
			expected: false,
		},
		{
			name: "non-bool type (int)",
			input: map[string]any{
				"my-key": 1,
			},
			key:      "my-key",
			expected: false,
		},
		{
			name: "non-bool type (int 0)",
			input: map[string]any{
				"my-key": 0,
			},
			key:      "my-key",
			expected: false,
		},
		{
			name: "non-bool type (array)",
			input: map[string]any{
				"my-key": []bool{true, false},
			},
			key:      "my-key",
			expected: false,
		},
		{
			name: "nil value",
			input: map[string]any{
				"my-key": nil,
			},
			key:      "my-key",
			expected: false,
		},
		{
			name: "different keys with different values",
			input: map[string]any{
				"key1": true,
				"key2": false,
			},
			key:      "key1",
			expected: true,
		},
		{
			name: "explicit false value should be preserved",
			input: map[string]any{
				"my-key": false,
			},
			key:      "my-key",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseBoolFromConfig(tt.input, tt.key, nil)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

// TestParseStringArrayOrExprFromConfig verifies that the expression-aware array helper
// accepts GitHub Actions expression strings in addition to the usual array types.
func TestParseStringArrayOrExprFromConfig(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected []string
	}{
		{
			name:     "nil map returns nil",
			input:    nil,
			key:      "labels",
			expected: nil,
		},
		{
			name:     "missing key returns nil",
			input:    map[string]any{},
			key:      "labels",
			expected: nil,
		},
		{
			name: "valid []string array",
			input: map[string]any{
				"labels": []string{"bug", "enhancement"},
			},
			key:      "labels",
			expected: []string{"bug", "enhancement"},
		},
		{
			name: "valid []any array",
			input: map[string]any{
				"labels": []any{"bug", "enhancement"},
			},
			key:      "labels",
			expected: []string{"bug", "enhancement"},
		},
		{
			name: "empty array returns empty slice",
			input: map[string]any{
				"labels": []string{},
			},
			key:      "labels",
			expected: []string{},
		},
		{
			name: "GitHub Actions expression string wrapped in single-element slice",
			input: map[string]any{
				"labels": "${{ inputs['required-labels'] }}",
			},
			key:      "labels",
			expected: []string{"${{ inputs['required-labels'] }}"},
		},
		{
			name: "expression with extra whitespace is still valid",
			input: map[string]any{
				"allowed-repos": "${{  inputs['allowed-repos']  }}",
			},
			key:      "allowed-repos",
			expected: []string{"${{  inputs['allowed-repos']  }}"},
		},
		{
			name: "non-expression bare string returns nil",
			input: map[string]any{
				"labels": "not-an-expression",
			},
			key:      "labels",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := safeoutputs.ParseStringArrayOrExprFromConfig(tt.input, tt.key, nil)
			if tt.expected == nil {
				if result != nil {
					t.Errorf("expected nil, got %v", result)
				}
				return
			}
			if result == nil {
				t.Errorf("expected %v, got nil", tt.expected)
				return
			}
			if len(result) != len(tt.expected) {
				t.Errorf("expected length %d, got %d: %v", len(tt.expected), len(result), result)
				return
			}
			for i, v := range tt.expected {
				if result[i] != v {
					t.Errorf("element[%d]: expected %q, got %q", i, v, result[i])
				}
			}
		})
	}
}
