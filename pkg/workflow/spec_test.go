//go:build !integration

package workflow_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSpec_SafeOutputs_SafeOutputsConfigFromKeys validates that SafeOutputsConfigFromKeys
// builds a minimal SafeOutputsConfig from a list of safe-output key names, as documented
// in the workflow package README.md.
// Spec: "SafeOutputsConfigFromKeys — Creates a config from a list of type keys"
func TestSpec_SafeOutputs_SafeOutputsConfigFromKeys(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		validate func(t *testing.T, cfg *workflow.SafeOutputsConfig)
	}{
		{
			name: "empty keys returns empty config",
			keys: []string{},
			validate: func(t *testing.T, cfg *workflow.SafeOutputsConfig) {
				require.NotNil(t, cfg, "SafeOutputsConfigFromKeys must never return nil")
				assert.False(t, workflow.HasSafeOutputsEnabled(cfg), "empty key list must produce no enabled outputs")
			},
		},
		{
			name: "add-comment key enables the add-comment output",
			keys: []string{"add-comment"},
			validate: func(t *testing.T, cfg *workflow.SafeOutputsConfig) {
				require.NotNil(t, cfg, "config must not be nil")
				assert.True(t, workflow.HasSafeOutputsEnabled(cfg), "add-comment key must enable safe outputs")
			},
		},
		{
			name: "create-issue key enables the create-issue output",
			keys: []string{"create-issue"},
			validate: func(t *testing.T, cfg *workflow.SafeOutputsConfig) {
				require.NotNil(t, cfg, "config must not be nil")
				assert.True(t, workflow.HasSafeOutputsEnabled(cfg), "create-issue key must enable safe outputs")
			},
		},
		{
			name: "create-pull-request key enables the create-pull-request output",
			keys: []string{"create-pull-request"},
			validate: func(t *testing.T, cfg *workflow.SafeOutputsConfig) {
				require.NotNil(t, cfg, "config must not be nil")
				assert.True(t, workflow.HasSafeOutputsEnabled(cfg), "create-pull-request key must enable safe outputs")
			},
		},
		{
			name: "multiple keys enable multiple outputs",
			keys: []string{"add-comment", "close-issue", "create-pull-request"},
			validate: func(t *testing.T, cfg *workflow.SafeOutputsConfig) {
				require.NotNil(t, cfg, "config must not be nil")
				assert.True(t, workflow.HasSafeOutputsEnabled(cfg), "multiple keys must enable safe outputs")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := safeoutputs.SafeOutputsConfigFromKeys(tt.keys)
			tt.validate(t, cfg)
		})
	}
}

// TestSpec_SafeOutputs_HasSafeOutputsEnabled validates the documented behavior of
// HasSafeOutputsEnabled as described in the workflow package README.md.
// Spec: "HasSafeOutputsEnabled — Returns whether any safe-output type is enabled".
func TestSpec_SafeOutputs_HasSafeOutputsEnabled(t *testing.T) {
	t.Run("nil config reports no safe outputs enabled", func(t *testing.T) {
		assert.False(t, workflow.HasSafeOutputsEnabled(nil),
			"a nil SafeOutputsConfig must report no safe outputs enabled")
	})

	t.Run("empty config reports no safe outputs enabled", func(t *testing.T) {
		assert.False(t, workflow.HasSafeOutputsEnabled(&workflow.SafeOutputsConfig{}),
			"an empty SafeOutputsConfig must report no safe outputs enabled")
	})

	t.Run("config built from a key reports safe outputs enabled", func(t *testing.T) {
		cfg := safeoutputs.SafeOutputsConfigFromKeys([]string{"add-comment"})
		assert.True(t, workflow.HasSafeOutputsEnabled(cfg),
			"a config with an enabled output must report safe outputs enabled")
	})
}

// TestSpec_SecretHandling_ExtractSecretName validates the documented behavior of
// ExtractSecretName as described in the workflow package README.md.
// Spec: "ExtractSecretName — Extracts the secret name from a ${{ secrets.NAME }} expression".
func TestSpec_SecretHandling_ExtractSecretName(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		expected string
	}{
		{
			name:     "extracts name from a secrets expression",
			value:    "${{ secrets.MY_TOKEN }}",
			expected: "MY_TOKEN",
		},
		{
			name:     "extracts name from an expression with a default fallback",
			value:    "${{ secrets.DD_SITE || 'datadoghq.com' }}",
			expected: "DD_SITE",
		},
		{
			name:     "returns empty string for a plain value with no secret",
			value:    "plain value",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := workflow.ExtractSecretName(tt.value)
			assert.Equal(t, tt.expected, result,
				"ExtractSecretName(%q) should match documented behavior", tt.value)
		})
	}
}

// TestSpec_Engine_RegistryLookupAndIdentity validates the documented engine-registry
// lookup and the Engine identity contract from the workflow package README.md.
//
// Spec ("Look up an engine" usage example): a global registry is obtained via
// GetGlobalEngineRegistry() and an engine is looked up by name. Spec (Engine
// interface): "Core identity: GetID(), GetDisplayName(), GetDescription(), IsExperimental()".
func TestSpec_Engine_RegistryLookupAndIdentity(t *testing.T) {
	registry := workflow.GetGlobalEngineRegistry()
	require.NotNil(t, registry, "GetGlobalEngineRegistry() must return a non-nil registry")

	engine, err := registry.GetEngine("copilot")
	require.NoError(t, err, "the documented copilot engine must be resolvable")
	require.NotNil(t, engine, "resolved engine must be non-nil")

	assert.Equal(t, "copilot", engine.GetID(),
		"Engine.GetID() must return the documented identity")
	assert.NotEmpty(t, engine.GetDisplayName(),
		"Engine.GetDisplayName() must return a non-empty display name")
	assert.NotEmpty(t, engine.GetDescription(),
		"Engine.GetDescription() must return a non-empty description")
}

// TestSpec_Engine_DocumentedEnginesRegistered validates that every AI engine documented
// in the workflow package README.md is registered and reports the documented identity.
// Spec: the engine architecture lists copilot, claude, codex, gemini,
// and pi engines, each created by a New<Name>Engine constructor.
func TestSpec_Engine_DocumentedEnginesRegistered(t *testing.T) {
	registry := workflow.GetGlobalEngineRegistry()
	require.NotNil(t, registry, "GetGlobalEngineRegistry() must return a non-nil registry")

	documentedEngines := []string{
		"copilot", "claude", "codex", "gemini",
		"pi",
	}

	for _, id := range documentedEngines {
		t.Run(id, func(t *testing.T) {
			engine, err := registry.GetEngine(id)
			require.NoError(t, err, "documented engine %q must be registered", id)
			require.NotNil(t, engine, "documented engine %q must be non-nil", id)
			assert.Equal(t, id, engine.GetID(),
				"engine %q must report its documented ID via GetID()", id)
		})
	}
}

// TestSpec_Engine_GlobalRegistrySingleton validates the documented thread-safety contract that
// GetGlobalEngineRegistry returns a singleton initialized once at startup.
// Spec ("Thread Safety"): "The GetGlobalEngineRegistry() singleton is initialized once at startup
// and is safe for concurrent reads thereafter."
func TestSpec_Engine_GlobalRegistrySingleton(t *testing.T) {
	first := workflow.GetGlobalEngineRegistry()
	second := workflow.GetGlobalEngineRegistry()
	require.NotNil(t, first, "GetGlobalEngineRegistry() must return a non-nil registry")
	assert.Same(t, first, second,
		"GetGlobalEngineRegistry() must return the same singleton instance on repeated calls")
}

// TestSpec_Sandbox_Constants validates the documented SandboxType constant values.
// Spec ("Sandbox Constants"): SandboxTypeAWF = "awf", SandboxTypeDefault = "default" (alias for AWF).
func TestSpec_Sandbox_Constants(t *testing.T) {
	assert.Equal(t, "awf", string(workflow.SandboxTypeAWF),
		"SandboxTypeAWF must equal the documented value")
	assert.Equal(t, "default", string(workflow.SandboxTypeDefault),
		"SandboxTypeDefault must equal the documented value")
}

// TestSpec_MCPScripts_Constants validates the documented MCP Scripts constants.
// Spec ("MCP Scripts Constants"): MCPScriptsModeHTTP = "http" is the only supported transport mode;
// MCPScriptsDirectory is the runtime directory where MCP scripts files are generated.
func TestSpec_MCPScripts_Constants(t *testing.T) {
	assert.Equal(t, "http", workflow.MCPScriptsModeHTTP,
		"MCPScriptsModeHTTP must be the documented http transport mode")
	assert.NotEmpty(t, workflow.MCPScriptsDirectory,
		"MCPScriptsDirectory must be a non-empty runtime directory path")
}

// TestSpec_ActionPinning_ActionMode validates the documented ActionMode alias and DetectActionMode.
// Spec ("Action Pinning"): ActionMode is an "Action reference mode" with DetectActionMode detecting it.
//
// TestSpec_ActionPinning_ActionMode validates the documented ActionMode values
// and the DetectActionMode override behavior.
func TestSpec_ActionPinning_ActionMode(t *testing.T) {
	assert.Equal(t, "dev", string(workflow.ActionModeDev), "ActionModeDev value")
	assert.Equal(t, "release", string(workflow.ActionModeRelease), "ActionModeRelease value")

	// DetectActionMode honors the GH_AW_ACTION_MODE override deterministically, independent of the
	// (unused) version argument.
	t.Setenv("GH_AW_ACTION_MODE", string(workflow.ActionModeRelease))
	mode := workflow.DetectActionMode("ignored-version")
	assert.Equal(t, workflow.ActionModeRelease, mode,
		"DetectActionMode must honor the GH_AW_ACTION_MODE override regardless of the version arg")
}

// TestSpec_Constants_LockSchemaVersions validates the documented lock schema
// version values and supported-version set.
func TestSpec_Constants_LockSchemaVersions(t *testing.T) {
	tests := []struct {
		name     string
		version  workflow.LockSchemaVersion
		expected string
	}{
		{name: "legacy v1", version: workflow.LockSchemaV1, expected: "v1"},
		{name: "strict-field v2", version: workflow.LockSchemaV2, expected: "v2"},
		{name: "agent-metadata v3", version: workflow.LockSchemaV3, expected: "v3"},
		{name: "current v4", version: workflow.LockSchemaV4, expected: "v4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, string(tt.version),
				"lock schema version must match the documented value")
			assert.True(t, workflow.IsSchemaVersionSupported(tt.version),
				"documented lock schema version %q must be supported", tt.version)
		})
	}
}

// TestSpec_Constants_TimeDeltaLimits validates the documented one-year bounds
// for relative time delta units.
func TestSpec_Constants_TimeDeltaLimits(t *testing.T) {
	tests := []struct {
		name     string
		actual   int
		expected int
	}{
		{name: "months", actual: workflow.MaxTimeDeltaMonths, expected: 12},
		{name: "weeks", actual: workflow.MaxTimeDeltaWeeks, expected: 52},
		{name: "days", actual: workflow.MaxTimeDeltaDays, expected: 365},
		{name: "hours", actual: workflow.MaxTimeDeltaHours, expected: 8760},
		{name: "minutes", actual: workflow.MaxTimeDeltaMinutes, expected: 525600},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.actual,
				"%s time delta limit must match the documented value", tt.name)
		})
	}
}

// TestSpec_Environment_EmptyOverride validates the documented contract that an
// empty environment override is allowed and means no override.
func TestSpec_Environment_EmptyOverride(t *testing.T) {
	assert.NoError(t, workflow.ValidateEnvironmentOverride(""),
		"an empty environment override must be accepted as documented")
}
