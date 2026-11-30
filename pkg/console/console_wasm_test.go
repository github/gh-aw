//go:build js || wasm

package console

import (
	"reflect"
	"strings"
	"testing"
)

func TestWasmRulesAndTitleBox(t *testing.T) {
	for _, tt := range []struct {
		name string
		fn   func(int) string
		char string
	}{
		{"section", FormatRule, "━"},
		{"light", FormatLightRule, "─"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, width := range []int{-1, 0, 1, 60} {
				if got, want := tt.fn(width), strings.Repeat(tt.char, max(0, width)); got != want {
					t.Errorf("width %d: got %q, want %q", width, got, want)
				}
			}
		})
	}

	for _, width := range []int{-1, 0, 3} {
		rule := strings.Repeat("━", max(0, width))
		if got, want := RenderTitleBox("Title", width), []string{rule, "  Title", rule}; !reflect.DeepEqual(got, want) {
			t.Errorf("width %d: got %q, want %q", width, got, want)
		}
	}
}
