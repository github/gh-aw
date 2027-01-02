//go:build !integration

package validationerror_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNestedYAMLExample(t *testing.T) {
	assert.Equal(t, "port: 1", validationerror.NestedYAMLExample("port", 1), "single field")
	assert.Equal(t, "sandbox:\n  mcp:\n    port: 1", validationerror.NestedYAMLExample("sandbox.mcp.port", 1), "dotted field")
}

func TestValidateIntRange(t *testing.T) {
	require.NoError(t, validationerror.ValidateIntRange(5, 1, 10, "field"), "in range")
	require.NoError(t, validationerror.ValidateIntRange(1, 1, 10, "field"), "lower bound")
	require.NoError(t, validationerror.ValidateIntRange(10, 1, 10, "field"), "upper bound")

	err := validationerror.ValidateIntRange(11, 1, 10, "a.b")
	require.Error(t, err, "out of range")
	assert.Contains(t, err.Error(), "a.b must be between 1 and 10, got 11")
	assert.Contains(t, err.Error(), "a:\n  b: 1")
}
