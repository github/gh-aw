//go:build !integration && !js && !wasm

package console

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShowTextList(t *testing.T) {
	items := []ListItem{
		NewListItem("One", "First item", "one"),
		NewListItem("Two", "", "two"),
	}
	for _, tt := range []struct {
		name, input, want, errContains string
	}{
		{name: "first", input: "1\n", want: "one"},
		{name: "second", input: "2\n", want: "two"},
		{name: "invalid", input: "abc\n", errContains: "invalid input"},
		{name: "EOF", input: "", errContains: "invalid input"},
		{name: "zero", input: "0\n", errContains: "selection out of range"},
		{name: "too large", input: "3\n", errContains: "selection out of range"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := showTextList("Choose", items, strings.NewReader(tt.input))
			if tt.errContains != "" {
				require.ErrorContains(t, err, tt.errContains)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			}
		})
	}
}
