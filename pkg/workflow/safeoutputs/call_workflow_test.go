//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseCallWorkflowConfig_ArrayFormat tests parsing call-workflow with array format
func TestParseCallWorkflowConfig_ArrayFormat(t *testing.T) {
	outputMap := map[string]any{
		"call-workflow": []any{"worker-a", "worker-b", "worker-c"},
	}

	config := new(safeOutputDecoder).parseCallWorkflowConfig(outputMap)
	require.NotNil(t, config, "Should return a config")
	assert.Equal(t, []string{"worker-a", "worker-b", "worker-c"}, config.Workflows, "Should parse all workflows")
	assert.Equal(t, "1", *config.Max, "Default max should be 1")
}

// TestParseCallWorkflowConfig_MapFormat tests parsing call-workflow with map format
func TestParseCallWorkflowConfig_MapFormat(t *testing.T) {
	outputMap := map[string]any{
		"call-workflow": map[string]any{
			"workflows": []any{"spring-boot-bugfix", "frontend-dep-upgrade"},
			"max":       3,
		},
	}

	config := new(safeOutputDecoder).parseCallWorkflowConfig(outputMap)
	require.NotNil(t, config, "Should return a config")
	assert.Equal(t, []string{"spring-boot-bugfix", "frontend-dep-upgrade"}, config.Workflows, "Should parse workflows")
	assert.Equal(t, "3", *config.Max, "Should parse max value")
}

// TestParseCallWorkflowConfig_DefaultMax tests that max defaults to 1
func TestParseCallWorkflowConfig_DefaultMax(t *testing.T) {
	outputMap := map[string]any{
		"call-workflow": map[string]any{
			"workflows": []any{"worker-a"},
		},
	}

	config := new(safeOutputDecoder).parseCallWorkflowConfig(outputMap)
	require.NotNil(t, config, "Should return a config")
	assert.Equal(t, "1", *config.Max, "Default max should be 1")
}

// TestParseCallWorkflowConfig_MaxCap tests that max is capped at 50
func TestParseCallWorkflowConfig_MaxCap(t *testing.T) {
	outputMap := map[string]any{
		"call-workflow": map[string]any{
			"workflows": []any{"worker-a"},
			"max":       100,
		},
	}

	config := new(safeOutputDecoder).parseCallWorkflowConfig(outputMap)
	require.NotNil(t, config, "Should return a config")
	assert.Equal(t, "50", *config.Max, "Max should be capped at 50")
}

// TestParseCallWorkflowConfig_NotPresent tests that nil is returned when call-workflow is not configured
func TestParseCallWorkflowConfig_NotPresent(t *testing.T) {
	outputMap := map[string]any{}

	config := new(safeOutputDecoder).parseCallWorkflowConfig(outputMap)
	assert.Nil(t, config, "Should return nil when call-workflow is not configured")
}
