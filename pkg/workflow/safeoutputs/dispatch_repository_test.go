//go:build !integration

package safeoutputs

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestParseDispatchRepositoryConfig_SingleTool tests parsing a single dispatch_repository tool
func TestParseDispatchRepositoryConfig_SingleTool(t *testing.T) {
	outputMap := map[string]any{
		"dispatch-repository": map[string]any{
			"trigger_ci": map[string]any{
				"description": "Trigger CI in another repository",
				"workflow":    "ci.yml",
				"event_type":  "ci_trigger",
				"repository":  "org/target-repo",
				"max":         1,
			},
		},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	require.NotNil(t, config, "Config should be parsed")
	require.Len(t, config.Tools, 1, "Should have 1 tool")

	tool := config.Tools["trigger_ci"]
	require.NotNil(t, tool, "trigger_ci tool should be present")
	assert.Equal(t, "Trigger CI in another repository", tool.Description)
	assert.Equal(t, "ci.yml", tool.Workflow)
	assert.Equal(t, "ci_trigger", tool.EventType)
	assert.Equal(t, "org/target-repo", tool.Repository)
	assert.Equal(t, strPtr("1"), tool.Max)
}

// TestParseDispatchRepositoryConfig_MultipleTools tests parsing multiple tools
func TestParseDispatchRepositoryConfig_MultipleTools(t *testing.T) {

	outputMap := map[string]any{
		"dispatch-repository": map[string]any{
			"trigger_ci": map[string]any{
				"workflow":   "ci.yml",
				"event_type": "ci_trigger",
				"repository": "org/target-repo",
			},
			"notify_service": map[string]any{
				"description": "Notify external service",
				"workflow":    "notify.yml",
				"event_type":  "notify_event",
				"allowed_repositories": []any{
					"org/service-repo",
					"org/backup-repo",
				},
				"inputs": map[string]any{
					"message": map[string]any{
						"type":        "string",
						"description": "Notification message",
					},
				},
				"max": 2,
			},
		},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	require.NotNil(t, config, "Config should be parsed")
	require.Len(t, config.Tools, 2, "Should have 2 tools")

	triggerCI := config.Tools["trigger_ci"]
	require.NotNil(t, triggerCI, "trigger_ci should be present")
	assert.Equal(t, "ci.yml", triggerCI.Workflow)
	assert.Equal(t, "ci_trigger", triggerCI.EventType)
	assert.Equal(t, "org/target-repo", triggerCI.Repository)

	notifyService := config.Tools["notify_service"]
	require.NotNil(t, notifyService, "notify_service should be present")
	assert.Equal(t, "notify.yml", notifyService.Workflow)
	assert.Equal(t, "notify_event", notifyService.EventType)
	assert.Equal(t, []string{"org/service-repo", "org/backup-repo"}, notifyService.AllowedRepositories)
	assert.NotNil(t, notifyService.Inputs, "Inputs should be present")
	assert.Equal(t, strPtr("2"), notifyService.Max)
}

// TestParseDispatchRepositoryConfig_UnderscoreAlias tests that "dispatch_repository" (underscore) remains supported.
func TestParseDispatchRepositoryConfig_UnderscoreAlias(t *testing.T) {
	outputMap := map[string]any{
		"dispatch_repository": map[string]any{
			"trigger_ci": map[string]any{
				"workflow":   "ci.yml",
				"event_type": "ci_trigger",
				"repository": "org/target-repo",
			},
		},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	require.NotNil(t, config, "Config should be parsed from underscore alias")
	require.Len(t, config.Tools, 1, "Should have 1 tool")
}

// TestParseDispatchRepositoryConfig_Absent tests that nil is returned when key is absent
func TestParseDispatchRepositoryConfig_Absent(t *testing.T) {
	outputMap := map[string]any{
		"create_issue": map[string]any{},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	assert.Nil(t, config, "Config should be nil when dispatch_repository is absent")
}

// TestParseDispatchRepositoryConfig_DashPrecedenceOverUnderscore tests that dispatch-repository (dashed)
// takes precedence over dispatch_repository (underscore) when both keys are present.
func TestParseDispatchRepositoryConfig_DashPrecedenceOverUnderscore(t *testing.T) {
	outputMap := map[string]any{
		"dispatch-repository": map[string]any{
			"dash_tool": map[string]any{
				"workflow":   "dash.yml",
				"event_type": "dash_event",
				"repository": "github/canonical",
			},
		},
		"dispatch_repository": map[string]any{
			"underscore_tool": map[string]any{
				"workflow":   "underscore.yml",
				"event_type": "underscore_event",
				"repository": "github/alias",
			},
		},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	require.NotNil(t, config)
	_, hasDashTool := config.Tools["dash_tool"]
	assert.True(t, hasDashTool, "dashed form should take precedence")
	_, hasUnderscoreTool := config.Tools["underscore_tool"]
	assert.False(t, hasUnderscoreTool, "underscore form should be shadowed by dashed form")
}

// TestParseDispatchRepositoryConfig_MaxCap tests that max is capped at 50
func TestParseDispatchRepositoryConfig_MaxCap(t *testing.T) {
	outputMap := map[string]any{
		"dispatch_repository": map[string]any{
			"trigger_ci": map[string]any{
				"workflow":   "ci.yml",
				"event_type": "ci_trigger",
				"repository": "org/target-repo",
				"max":        100,
			},
		},
	}

	config := new(safeOutputDecoder).parseDispatchRepositoryConfig(outputMap)
	require.NotNil(t, config)
	assert.Equal(t, strPtr("50"), config.Tools["trigger_ci"].Max, "Max should be capped at 50")
}
