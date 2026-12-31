//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/stretchr/testify/assert"
)

// TestValidateIntRange tests the validateIntRange helper function with boundary values
func TestValidateIntRange(t *testing.T) {
	tests := []struct {
		name      string
		value     int
		min       int
		max       int
		fieldName string
		wantError bool
		errorText string
	}{
		{
			name:      "value at minimum",
			value:     1,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: false,
		},
		{
			name:      "value at maximum",
			value:     100,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: false,
		},
		{
			name:      "value in middle of range",
			value:     50,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: false,
		},
		{
			name:      "value below minimum",
			value:     0,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 1 and 100, got 0",
		},
		{
			name:      "value above maximum",
			value:     101,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 1 and 100, got 101",
		},
		{
			name:      "negative value below minimum",
			value:     -1,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 1 and 100, got -1",
		},
		{
			name:      "zero when minimum is zero",
			value:     0,
			min:       0,
			max:       100,
			fieldName: "test-field",
			wantError: false,
		},
		{
			name:      "large negative value",
			value:     -9999,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 1 and 100, got -9999",
		},
		{
			name:      "large positive value exceeding maximum",
			value:     999999,
			min:       1,
			max:       100,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 1 and 100, got 999999",
		},
		{
			name:      "single value range (min equals max)",
			value:     42,
			min:       42,
			max:       42,
			fieldName: "test-field",
			wantError: false,
		},
		{
			name:      "single value range - below",
			value:     41,
			min:       42,
			max:       42,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 42 and 42, got 41",
		},
		{
			name:      "single value range - above",
			value:     43,
			min:       42,
			max:       42,
			fieldName: "test-field",
			wantError: true,
			errorText: "test-field must be between 42 and 42, got 43",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validationerror.ValidateIntRange(tt.value, tt.min, tt.max, tt.fieldName)

			if tt.wantError {
				if err == nil {
					t.Errorf("Expected error, got nil")
				} else {
					if !strings.Contains(err.Error(), tt.errorText) {
						t.Errorf("Expected error containing '%s', got '%s'", tt.errorText, err.Error())
					}
					if !strings.Contains(err.Error(), "Example:") {
						t.Errorf("Expected error to contain 'Example:', got '%s'", err.Error())
					}
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error, got: %v", err)
				}
			}
		})
	}
}

// TestValidateIntRangeWithRealWorldValues tests validateIntRange with actual constraint values
func TestValidateIntRangeWithRealWorldValues(t *testing.T) {
	tests := []struct {
		name      string
		value     int
		min       int
		max       int
		fieldName string
		wantError bool
	}{
		// Port validation (1-65535)
		{
			name:      "port - minimum valid",
			value:     1,
			min:       1,
			max:       65535,
			fieldName: "port",
			wantError: false,
		},
		{
			name:      "port - maximum valid",
			value:     65535,
			min:       1,
			max:       65535,
			fieldName: "port",
			wantError: false,
		},
		{
			name:      "port - zero invalid",
			value:     0,
			min:       1,
			max:       65535,
			fieldName: "port",
			wantError: true,
		},
		{
			name:      "port - above maximum",
			value:     65536,
			min:       1,
			max:       65535,
			fieldName: "port",
			wantError: true,
		},

		// Max-file-size validation (1-104857600)
		{
			name:      "max-file-size - minimum valid",
			value:     1,
			min:       1,
			max:       104857600,
			fieldName: "max-file-size",
			wantError: false,
		},
		{
			name:      "max-file-size - maximum valid",
			value:     104857600,
			min:       1,
			max:       104857600,
			fieldName: "max-file-size",
			wantError: false,
		},
		{
			name:      "max-file-size - zero invalid",
			value:     0,
			min:       1,
			max:       104857600,
			fieldName: "max-file-size",
			wantError: true,
		},
		{
			name:      "max-file-size - above maximum",
			value:     104857601,
			min:       1,
			max:       104857600,
			fieldName: "max-file-size",
			wantError: true,
		},

		// Max-file-count validation (1-1000)
		{
			name:      "max-file-count - minimum valid",
			value:     1,
			min:       1,
			max:       1000,
			fieldName: "max-file-count",
			wantError: false,
		},
		{
			name:      "max-file-count - maximum valid",
			value:     1000,
			min:       1,
			max:       1000,
			fieldName: "max-file-count",
			wantError: false,
		},
		{
			name:      "max-file-count - zero invalid",
			value:     0,
			min:       1,
			max:       1000,
			fieldName: "max-file-count",
			wantError: true,
		},
		{
			name:      "max-file-count - above maximum",
			value:     1001,
			min:       1,
			max:       1000,
			fieldName: "max-file-count",
			wantError: true,
		},

		// Retention-days validation (1-90)
		{
			name:      "retention-days - minimum valid",
			value:     1,
			min:       1,
			max:       90,
			fieldName: "retention-days",
			wantError: false,
		},
		{
			name:      "retention-days - maximum valid",
			value:     90,
			min:       1,
			max:       90,
			fieldName: "retention-days",
			wantError: false,
		},
		{
			name:      "retention-days - zero invalid",
			value:     0,
			min:       1,
			max:       90,
			fieldName: "retention-days",
			wantError: true,
		},
		{
			name:      "retention-days - above maximum",
			value:     91,
			min:       1,
			max:       90,
			fieldName: "retention-days",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validationerror.ValidateIntRange(tt.value, tt.min, tt.max, tt.fieldName)

			if tt.wantError {
				if err == nil {
					t.Errorf("Expected error for %s=%d, got nil", tt.fieldName, tt.value)
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error for %s=%d, got: %v", tt.fieldName, tt.value, err)
				}
			}
		})
	}
}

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
