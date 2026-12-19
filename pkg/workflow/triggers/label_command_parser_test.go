//go:build !integration

package triggers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLabelCommandRequiresSpecialExpansion(t *testing.T) {
	const input = "label-command   deploy now  "
	ordinary, err := ParseShorthand(input)
	require.NoError(t, err)
	require.Nil(t, ordinary)

	special, err := ExpandSpecialShorthand(input)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"label_command": "deploy now", "workflow_dispatch": nil}, special)

	_, err = ExpandSpecialShorthand("label-command   ")
	require.EqualError(t, err, "label-command shorthand requires a label name after 'label-command'")
}
