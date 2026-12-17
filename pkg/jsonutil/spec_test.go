//go:build !integration

package jsonutil_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/jsonutil"
)

type failingMarshaler struct{}

// TestSpec_PublicAPI_UnmarshalString derives from the Public API and Overview:
// decode one complete JSON value, reject trailing data, and allow whitespace.
func TestSpec_PublicAPI_UnmarshalString(t *testing.T) {
	for _, test := range []struct {
		name     string
		input    string
		expected any
		wantErr  bool
	}{
		{"complete object", `{"key":"value","count":2}`, map[string]any{"key": "value", "count": float64(2)}, false},
		{"complete array", `[true,"value",null]`, []any{true, "value", nil}, false},
		{"complete string", `"value"`, "value", false},
		{"complete number", `42`, float64(42), false},
		{"complete boolean", `true`, true, false},
		{"complete null", `null`, nil, false},
		{"surrounding whitespace", " \t\r\n{\"key\":\"value\"}\t\r\n ", map[string]any{"key": "value"}, false},
		{"empty document has no value", "", nil, true},
		{"whitespace has no value", " \t\r\n ", nil, true},
		{"incomplete object", `{"key":`, nil, true},
		{"trailing object", `{} {}`, nil, true},
		{"trailing boolean", `null false`, nil, true},
		{"trailing string", `"first" "second"`, nil, true},
		{"trailing number", `1 2`, nil, true},
		{"trailing array", `true []`, nil, true},
		{"trailing null", `[] null`, nil, true},
		{"trailing malformed data", `{} invalid`, nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var value any
			err := jsonutil.UnmarshalString(test.input, &value)
			if test.wantErr {
				require.Error(t, err, "UnmarshalString must reject %s", test.name)
				return
			}
			require.NoError(t, err, "UnmarshalString must accept %s", test.name)
			assert.Equal(t, test.expected, value, "UnmarshalString must decode %s", test.name)
		})
	}
}

// SPEC_AMBIGUITY: README.md does not define behavior for invalid decode targets
// or the returned string on marshal errors, so those results are not asserted.

func (failingMarshaler) MarshalJSON() ([]byte, error) {
	return nil, assert.AnError
}

// TestSpec_PublicAPI_MarshalCompactNoHTMLEscape validates the documented behavior
// of MarshalCompactNoHTMLEscape as described in the package README.md.
func TestSpec_PublicAPI_MarshalCompactNoHTMLEscape(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected string
		wantErr  bool
	}{
		{
			name: "documented github actions expression preserves html-sensitive characters",
			input: map[string]string{
				"expr": "${{ env.MCP_ENV == 'staging' && env.MCP_URL_STAGING || env.MCP_URL_PROD }}",
			},
			expected: `{"expr":"${{ env.MCP_ENV == 'staging' && env.MCP_URL_STAGING || env.MCP_URL_PROD }}"}`,
		},
		{
			name:     "compact json output has no trailing newline",
			input:    []string{"one", "two"},
			expected: `["one","two"]`,
		},
		{
			name:     "documented html-sensitive characters remain literal",
			input:    map[string]string{"value": "a&b<c>d"},
			expected: `{"value":"a&b<c>d"}`,
		},
		{
			name:     "string newlines remain encoded within compact json",
			input:    map[string]string{"value": "first\nsecond"},
			expected: `{"value":"first\nsecond"}`,
		},
		{
			name:    "marshal error is returned",
			input:   map[string]any{"bad": math.Inf(1)},
			wantErr: true,
		},
		{
			name:    "custom marshaler errors are returned",
			input:   failingMarshaler{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := jsonutil.MarshalCompactNoHTMLEscape(tt.input)
			if tt.wantErr {
				require.Error(t, err, "should return error for: %s", tt.name)
				return
			}

			require.NoError(t, err, "unexpected error for: %s", tt.name)
			assert.Equal(t, tt.expected, result, "result mismatch for: %s", tt.name)
			assert.NotContains(t, result, "\\u0026", "should not HTML-escape ampersands for: %s", tt.name)
			assert.NotContains(t, result, "\n", "should trim trailing newline for: %s", tt.name)
		})
	}
}
