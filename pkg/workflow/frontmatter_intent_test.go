//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFrontmatterConfigIntent(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
		expected    string
		wantErr     bool
	}{
		{
			name:        "intent not present",
			frontmatter: map[string]any{"description": "does a thing"},
			expected:    "",
		},
		{
			name:        "intent string is trimmed",
			frontmatter: map[string]any{"intent": "  Reduce manual issue-triage work.  "},
			expected:    "Reduce manual issue-triage work.",
		},
		{
			name:        "intent is not a string",
			frontmatter: map[string]any{"intent": 42},
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := ParseFrontmatterConfig(tt.frontmatter)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, config.Intent)
		})
	}
}

func TestFrontmatterConfigIntentToMap(t *testing.T) {
	fc := &FrontmatterConfig{
		Description: "Classifies newly opened issues and applies appropriate labels.",
		Intent:      "Reduce manual issue-triage work while keeping classifications evidence-based.",
	}

	result := fc.ToMap()
	assert.Equal(t, fc.Description, result["description"])
	assert.Equal(t, fc.Intent, result["intent"])

	empty := (&FrontmatterConfig{}).ToMap()
	_, hasIntent := empty["intent"]
	assert.False(t, hasIntent, "intent should be omitted when empty")
}
