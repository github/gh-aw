//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeSourceSteps(t *testing.T) {
	source := []any{map[string]any{"if": false, "timeout-minutes": float64(5), "env": map[string]any{"COUNT": 42}, "continue-on-error": "false"}}
	steps, err := normalizeSourceSteps(source, false)
	require.NoError(t, err)
	require.Equal(t, stepList{{"if": "false", "timeout-minutes": 5, "env": map[string]string{"COUNT": "42"}, "continue-on-error": false}}, steps)
	_, err = normalizeSourceSteps([]any{source[0], 42}, false)
	require.ErrorContains(t, err, "step 1 is not a map")
}
