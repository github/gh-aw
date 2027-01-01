//go:build !integration

package validationerror_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNestedYAMLExample(t *testing.T) {
	assert.Equal(t, "port: 1", validationerror.NestedYAMLExample("port", 1), "single-segment field")
	assert.Equal(t, "sandbox:\n  mcp:\n    port: 1", validationerror.NestedYAMLExample("sandbox.mcp.port", 1), "dotted field")
}

func TestValidateIntRange(t *testing.T) {
	require.NoError(t, validationerror.ValidateIntRange(1, 1, 90, "retention-days"), "lower bound")
	require.NoError(t, validationerror.ValidateIntRange(90, 1, 90, "retention-days"), "upper bound")

	err := validationerror.ValidateIntRange(91, 1, 90, "memory.retention-days")
	require.Error(t, err, "value above range")
	assert.Equal(t, "memory.retention-days must be between 1 and 90, got 91. Expected an integer in this inclusive range. Example:\nmemory:\n  retention-days: 1", err.Error())

	require.Error(t, validationerror.ValidateIntRange(0, 1, 90, "retention-days"), "value below range")
}
