//go:build !integration

package safeoutputs

import (
	"testing"
)

// TestParseStringSliceAnyStringScalar verifies the behaviour of parseStringSliceAny,
// the canonical any→[]string helper (formerly covered by TestToStringSlice for toStringSlice).
func TestParseStringSliceAnyStringScalar(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  []string
	}{
		{name: "[]string", input: []string{"a", "b"}, want: []string{"a", "b"}},
		{name: "[]any strings", input: []any{"a", "b"}, want: []string{"a", "b"}},
		{name: "[]any skips int", input: []any{"a", 42}, want: []string{"a"}},
		{name: "nil returns nil", input: nil, want: nil},
		{name: "unknown type returns nil", input: 123, want: nil},
		{name: "empty []string", input: []string{}, want: []string{}},
		{name: "empty []any", input: []any{}, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseStringSliceAny(tt.input, nil)
			if len(got) != len(tt.want) {
				t.Errorf("parseStringSliceAny(%v): got %v, want %v", tt.input, got, tt.want)
				return
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("parseStringSliceAny(%v)[%d]: got %q, want %q", tt.input, i, got[i], tt.want[i])
				}
			}
		})
	}
}
