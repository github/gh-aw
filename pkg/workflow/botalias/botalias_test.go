//go:build !integration

package botalias

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExpand(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected []string
	}{
		{
			name:     "empty list",
			input:    []string{},
			expected: []string{},
		},
		{
			name:     "nil list",
			input:    nil,
			expected: nil,
		},
		{
			name:     "copilot alias expands to all copilot bot names",
			input:    []string{"copilot"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "@app/copilot-swe-agent alias expands to all copilot bot names",
			input:    []string{"@app/copilot-swe-agent"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "copilot-swe-agent expands to all copilot bot names",
			input:    []string{"copilot-swe-agent"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "non-copilot bots pass through unchanged",
			input:    []string{"dependabot[bot]", "renovate[bot]"},
			expected: []string{"dependabot[bot]", "renovate[bot]"},
		},
		{
			name:     "copilot mixed with other bots deduplicates",
			input:    []string{"dependabot[bot]", "copilot", "renovate[bot]"},
			expected: []string{"dependabot[bot]", "copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent", "renovate[bot]"},
		},
		{
			name:     "@app/copilot-swe-agent mixed with other bots deduplicates",
			input:    []string{"dependabot[bot]", "@app/copilot-swe-agent", "renovate[bot]"},
			expected: []string{"dependabot[bot]", "copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent", "renovate[bot]"},
		},
		{
			name:     "copilot and @app/copilot-swe-agent both expand and deduplicate",
			input:    []string{"copilot", "@app/copilot-swe-agent"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "copilot-swe-agent explicit does not double-expand",
			input:    []string{"copilot", "copilot-swe-agent"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "Copilot explicit does not double-expand",
			input:    []string{"copilot", "Copilot"},
			expected: []string{"copilot-swe-agent", "Copilot", "copilot", "@app/copilot-swe-agent"},
		},
		{
			name:     "no copilot alias leaves list unchanged",
			input:    []string{"github-actions[bot]"},
			expected: []string{"github-actions[bot]"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, Expand(tt.input))
		})
	}
}

func TestHasCopilot(t *testing.T) {
	assert.True(t, HasCopilot([]string{"dependabot[bot]", "copilot-swe-agent", "renovate[bot]"}))
	assert.False(t, HasCopilot([]string{"dependabot[bot]", "renovate[bot]"}))
}
