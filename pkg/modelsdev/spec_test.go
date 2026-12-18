//go:build !integration

package modelsdev_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/github/gh-aw/pkg/modelsdev"
)

// TestSpec_PublicAPI_NormalizeProvider validates the documented alias,
// whitespace, and case-normalization behavior of NormalizeProvider as
// described in the modelsdev README.md specification.
func TestSpec_PublicAPI_NormalizeProvider(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "github alias", input: "github", expected: "github-copilot"},
		{name: "copilot alias", input: "copilot", expected: "github-copilot"},
		{name: "github_models alias", input: "github_models", expected: "github-copilot"},
		{name: "other provider lower-cased", input: "OpenAI", expected: "openai"},
		{name: "other provider trimmed and lower-cased", input: " OpenAI ", expected: "openai"},
		{name: "blank other identifier trims to empty", input: " \t ", expected: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, modelsdev.NormalizeProvider(tt.input),
				"NormalizeProvider(%q) should follow the documented provider normalization", tt.input)
		})
	}
}

// TestSpec_PublicAPI_NormalizeComparableModelID validates the documented
// comparison normalization of NormalizeComparableModelID as described in the
// modelsdev README.md specification.
func TestSpec_PublicAPI_NormalizeComparableModelID(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "documented usage example", input: "GPT_4.1", expected: "gpt-4-1"},
		{name: "blank identifier trims to empty", input: " \t ", expected: ""},
		{name: "period separator", input: "model.1", expected: "model-1"},
		{name: "underscore separator", input: "model_1", expected: "model-1"},
		{name: "trims lower-cases and normalizes separators", input: " GPT_4.1_mini ", expected: "gpt-4-1-mini"},
		{name: "normalizes mixed separators", input: "claude-3_5.sonnet", expected: "claude-3-5-sonnet"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, modelsdev.NormalizeComparableModelID(tt.input),
				"NormalizeComparableModelID(%q) should follow the documented model ID normalization", tt.input)
		})
	}
}
