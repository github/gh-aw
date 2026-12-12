//go:build !integration

package workflow

import "testing"

func TestParsePositiveIntValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		raw      any
		expected int
	}{
		{name: "context-window int", raw: 3, expected: 3},
		{name: "context-window string", raw: "5", expected: 5},
		{name: "context-window invalid", raw: "oops", expected: 0},
		{name: "context-window zero", raw: 0, expected: 0},
		{name: "context-window negative", raw: -1, expected: 0},
		{name: "context-window nil", raw: nil, expected: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := parsePositiveIntValue(tt.raw, "context-window"); got != tt.expected {
				t.Fatalf("got %d, want %d", got, tt.expected)
			}
		})
	}
}

func TestParseIntOrExpressionValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		parse    func(any) string
		raw      any
		expected string
	}{
		{name: "non-negative accepts zero", parse: parseHarnessMaxRetriesValue, raw: 0, expected: "0"},
		{name: "non-negative accepts expression", parse: parseHarnessMaxRetriesValue, raw: "${{ inputs.max_retries }}", expected: "${{ inputs.max_retries }}"},
		{name: "non-negative trims whitespace", parse: parseHarnessMaxRetriesValue, raw: " 2 ", expected: "2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.parse(tt.raw); got != tt.expected {
				t.Fatalf("got %q, want %q", got, tt.expected)
			}
		})
	}
}
