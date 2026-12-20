//go:build !integration

package safeoutputs

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestNormalizeTargetString(t *testing.T) {
	for _, target := range []string{"123", "#123"} {
		require.Equal(t, "123", normalizeTargetString(target))
	}
	for _, target := range []string{"", "triggering", "*", "${{ inputs.pr_number }}"} {
		require.Equal(t, target, normalizeTargetString(target))
	}
	for _, target := range []string{"#0", "#0123", "#123.5", "#triggering", "##123", "#123oops"} {
		require.Equal(t, target, normalizeTargetString(target))
		require.Error(t, validateTargetValue("push-to-pull-request-branch", normalizeTargetString(target)))
	}
}
