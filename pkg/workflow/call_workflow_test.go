//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestContainsWorkflowCall_StringForm tests containsWorkflowCall with string form
func TestContainsWorkflowCall_StringForm(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected bool
	}{
		{
			name:     "workflow_call string",
			input:    "workflow_call",
			expected: true,
		},
		{
			name:     "push string",
			input:    "push",
			expected: false,
		},
		{
			name:     "array with workflow_call",
			input:    []any{"push", "workflow_call"},
			expected: true,
		},
		{
			name:     "array without workflow_call",
			input:    []any{"push", "pull_request"},
			expected: false,
		},
		{
			name:     "map with workflow_call",
			input:    map[string]any{"workflow_call": map[string]any{"inputs": nil}},
			expected: true,
		},
		{
			name:     "map without workflow_call",
			input:    map[string]any{"push": nil},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := containsWorkflowCall(tt.input)
			assert.Equal(t, tt.expected, result, "containsWorkflowCall result should match expected")
		})
	}
}
