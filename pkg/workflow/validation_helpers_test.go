//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/stretchr/testify/assert"
)

// TestDirExists tests the fileutil.DirExists helper function
func TestDirExists(t *testing.T) {
	t.Run("empty path returns false", func(t *testing.T) {
		result := fileutil.DirExists("")
		assert.False(t, result, "empty path should return false")
	})

	t.Run("non-existent path returns false", func(t *testing.T) {
		result := fileutil.DirExists("/nonexistent/path/to/directory")
		assert.False(t, result, "non-existent path should return false")
	})

	t.Run("file path returns false", func(t *testing.T) {
		// validation_helpers.go should exist and be a file, not a directory
		result := fileutil.DirExists("validation_helpers.go")
		assert.False(t, result, "file path should return false")
	})

	t.Run("directory path returns true", func(t *testing.T) {
		// Current directory should exist
		result := fileutil.DirExists(".")
		assert.True(t, result, "current directory should return true")
	})

	t.Run("parent directory returns true", func(t *testing.T) {
		// Parent directory should exist
		result := fileutil.DirExists("..")
		assert.True(t, result, "parent directory should return true")
	})
}

// TestContainsTrigger tests the shared trigger detection helper.
func TestContainsTrigger(t *testing.T) {
	tests := []struct {
		name        string
		onSection   any
		triggerName string
		expected    bool
	}{
		// string form
		{
			name:        "string: matching trigger",
			onSection:   "workflow_dispatch",
			triggerName: "workflow_dispatch",
			expected:    true,
		},
		{
			name:        "string: non-matching trigger",
			onSection:   "push",
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		{
			name:        "string: partial match does not count",
			onSection:   "workflow_dispatch_extra",
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		// []any form
		{
			name:        "slice: contains trigger",
			onSection:   []any{"push", "workflow_dispatch"},
			triggerName: "workflow_dispatch",
			expected:    true,
		},
		{
			name:        "slice: trigger absent",
			onSection:   []any{"push", "pull_request"},
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		{
			name:        "slice: single element matching",
			onSection:   []any{"workflow_call"},
			triggerName: "workflow_call",
			expected:    true,
		},
		{
			name:        "slice: non-string element skipped",
			onSection:   []any{42, "workflow_dispatch"},
			triggerName: "workflow_dispatch",
			expected:    true,
		},
		{
			name:        "slice: empty slice",
			onSection:   []any{},
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		// map form
		{
			name:        "map: trigger key present",
			onSection:   map[string]any{"workflow_dispatch": nil},
			triggerName: "workflow_dispatch",
			expected:    true,
		},
		{
			name:        "map: trigger key present with value",
			onSection:   map[string]any{"workflow_dispatch": map[string]any{"inputs": nil}},
			triggerName: "workflow_dispatch",
			expected:    true,
		},
		{
			name:        "map: trigger key absent",
			onSection:   map[string]any{"push": nil, "pull_request": nil},
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		{
			name:        "map: empty map",
			onSection:   map[string]any{},
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		// nil / unsupported types
		{
			name:        "nil onSection",
			onSection:   nil,
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		{
			name:        "unsupported type",
			onSection:   42,
			triggerName: "workflow_dispatch",
			expected:    false,
		},
		// workflow_call variant (ensures triggerName is respected)
		{
			name:        "string: workflow_call matching",
			onSection:   "workflow_call",
			triggerName: "workflow_call",
			expected:    true,
		},
		{
			name:        "string: workflow_dispatch does not match workflow_call",
			onSection:   "workflow_dispatch",
			triggerName: "workflow_call",
			expected:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := containsTrigger(tt.onSection, tt.triggerName)
			if result != tt.expected {
				t.Errorf("containsTrigger(%v, %q) = %v, want %v", tt.onSection, tt.triggerName, result, tt.expected)
			}
		})
	}
}
