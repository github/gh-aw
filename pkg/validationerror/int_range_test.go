//go:build !integration

package validationerror

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNestedYAMLExample(t *testing.T) {
	assert.Equal(t, "port: 1", NestedYAMLExample("port", 1), "undotted field should render on a single line")
	assert.Equal(t, "sandbox:\n  mcp:\n    port: 2", NestedYAMLExample("sandbox.mcp.port", 2), "dotted field should render as nested mapping")
}

func TestValidateIntRange(t *testing.T) {
	require.NoError(t, ValidateIntRange(1, 1, 10, "f"), "lower bound is inclusive")
	require.NoError(t, ValidateIntRange(10, 1, 10, "f"), "upper bound is inclusive")

	err := ValidateIntRange(11, 1, 10, "a.b")
	require.Error(t, err, "value above range should fail")
	assert.Equal(t, "a.b must be between 1 and 10, got 11. Expected an integer in this inclusive range. Example:\na:\n  b: 1", err.Error(), "message should include range, value, and example")

	require.Error(t, ValidateIntRange(0, 1, 10, "f"), "value below range should fail")
}
