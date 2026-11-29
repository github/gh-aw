//go:build !integration

package typeutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseBool(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected bool
	}{
		{name: "true value", input: map[string]any{"enabled": true}, key: "enabled", expected: true},
		{name: "false value", input: map[string]any{"enabled": false}, key: "enabled", expected: false},
		{name: "nil map", input: nil, key: "enabled", expected: false},
		{name: "missing key", input: map[string]any{}, key: "enabled", expected: false},
		{name: "non-bool value", input: map[string]any{"enabled": "true"}, key: "enabled", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, ParseBool(tt.input, tt.key), "ParseBool(%v, %q) should return %v", tt.input, tt.key, tt.expected)
		})
	}
}

func TestLookupMap(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected map[string]any
		ok       bool
	}{
		{
			name: "existing map value",
			input: map[string]any{
				"tool": map[string]any{"name": "Bash"},
			},
			key:      "tool",
			expected: map[string]any{"name": "Bash"},
			ok:       true,
		},
		{
			name:     "nil map",
			input:    nil,
			key:      "tool",
			expected: nil,
			ok:       false,
		},
		{
			name:     "missing key",
			input:    map[string]any{},
			key:      "tool",
			expected: nil,
			ok:       false,
		},
		{
			name: "wrong type",
			input: map[string]any{
				"tool": "not-a-map",
			},
			key:      "tool",
			expected: nil,
			ok:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, ok := LookupMap(tt.input, tt.key)
			assert.Equal(t, tt.ok, ok, "LookupMap(%v, %q) ok should be %v", tt.input, tt.key, tt.ok)
			assert.Equal(t, tt.expected, result, "LookupMap(%v, %q) result should be %v", tt.input, tt.key, tt.expected)
		})
	}
}

func TestLookupString(t *testing.T) {
	nested := map[string]any{
		"type": "tool_use",
		"input": map[string]any{
			"command": "echo hello",
		},
	}

	tests := []struct {
		name     string
		input    map[string]any
		key      string
		expected string
		ok       bool
	}{
		{name: "existing string value", input: nested, key: "type", expected: "tool_use", ok: true},
		{name: "missing key", input: nested, key: "missing", expected: "", ok: false},
		{name: "nil map", input: nil, key: "type", expected: "", ok: false},
		{name: "non-string value", input: nested, key: "input", expected: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, ok := LookupString(tt.input, tt.key)
			assert.Equal(t, tt.ok, ok, "LookupString(%q) ok should be %v", tt.key, tt.ok)
			assert.Equal(t, tt.expected, result, "LookupString(%q) value should be %q", tt.key, tt.expected)
		})
	}
}

func TestLookupStringPath(t *testing.T) {
	nested := map[string]any{
		"type": "tool_use",
		"input": map[string]any{
			"command": "echo hello",
		},
	}

	tests := []struct {
		name     string
		input    map[string]any
		path     []string
		expected string
		ok       bool
	}{
		{name: "nested string value", input: nested, path: []string{"input", "command"}, expected: "echo hello", ok: true},
		{name: "top-level string value", input: nested, path: []string{"type"}, expected: "tool_use", ok: true},
		{name: "missing final key", input: nested, path: []string{"input", "missing"}, expected: "", ok: false},
		{name: "missing intermediate key", input: nested, path: []string{"missing", "command"}, expected: "", ok: false},
		{name: "intermediate value is not a map", input: nested, path: []string{"type", "command"}, expected: "", ok: false},
		{name: "final value is not a string", input: nested, path: []string{"input"}, expected: "", ok: false},
		{name: "empty path", input: nested, path: nil, expected: "", ok: false},
		{name: "nil map", input: nil, path: []string{"type"}, expected: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, ok := LookupStringPath(tt.input, tt.path...)
			assert.Equal(t, tt.ok, ok, "LookupStringPath(%v) ok should be %v", tt.path, tt.ok)
			assert.Equal(t, tt.expected, result, "LookupStringPath(%v) value should be %q", tt.path, tt.expected)
		})
	}
}
