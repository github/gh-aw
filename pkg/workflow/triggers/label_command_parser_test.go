//go:build !integration

package triggers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExpandLabelCommandShorthand verifies the expand helper function.
func TestExpandLabelCommandShorthand(t *testing.T) {
	result := expandLabelCommandShorthand("deploy")

	labelCmd, ok := result["label_command"]
	require.True(t, ok, "expanded map should have label_command key")
	assert.Equal(t, "deploy", labelCmd, "label_command should equal the label name")

	_, hasDispatch := result["workflow_dispatch"]
	assert.True(t, hasDispatch, "expanded map should have workflow_dispatch key")
}
