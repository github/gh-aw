//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/stretchr/testify/require"
)

func TestValidateMaxToolDenialsSupport(t *testing.T) {
	t.Parallel()

	registry := GetGlobalEngineRegistry()

	copilotEngine, err := registry.GetEngine("copilot")
	require.NoError(t, err)

	claudeEngine, err := registry.GetEngine("claude")
	require.NoError(t, err)

	tests := []struct {
		name        string
		engineCfg   *EngineConfig
		budgetsCfg  budgets.Config
		engine      CodingAgentEngine
		expectError string
	}{
		{
			name:      "no max-tool-denials",
			engineCfg: &EngineConfig{ID: "claude"},
			engine:    claudeEngine,
		},
		{
			name:       "copilot sdk with max-tool-denials",
			engineCfg:  &EngineConfig{ID: "copilot", CopilotSDK: true},
			budgetsCfg: budgets.Config{MaxToolDenials: "6"},
			engine:     copilotEngine,
		},
		{
			name:        "copilot without sdk rejects max-tool-denials",
			engineCfg:   &EngineConfig{ID: "copilot"},
			budgetsCfg:  budgets.Config{MaxToolDenials: "6"},
			engine:      copilotEngine,
			expectError: "requires Copilot SDK mode",
		},
		{
			name:        "non-copilot rejects max-tool-denials",
			engineCfg:   &EngineConfig{ID: "claude"},
			budgetsCfg:  budgets.Config{MaxToolDenials: "6"},
			engine:      claudeEngine,
			expectError: "does not support max-tool-denials",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateMaxToolDenialsConfig(tt.engineCfg, tt.budgetsCfg, tt.engine)
			if tt.expectError == "" {
				require.NoError(t, err)
				return
			}

			require.ErrorContains(t, err, tt.expectError)
		})
	}
}

func TestValidateMaxToolCallsSupport(t *testing.T) {
	t.Parallel()

	registry := GetGlobalEngineRegistry()
	copilotEngine, err := registry.GetEngine("copilot")
	require.NoError(t, err)
	claudeEngine, err := registry.GetEngine("claude")
	require.NoError(t, err)

	tests := []struct {
		name        string
		engineCfg   *EngineConfig
		budgetsCfg  budgets.Config
		engine      CodingAgentEngine
		expectError string
	}{
		{
			name:       "copilot sdk with built-in driver",
			engineCfg:  &EngineConfig{ID: "copilot", CopilotSDK: true},
			budgetsCfg: budgets.Config{MaxToolCalls: "10"},
			engine:     copilotEngine,
		},
		{
			name:        "non-copilot engine rejected",
			engineCfg:   &EngineConfig{ID: "claude"},
			budgetsCfg:  budgets.Config{MaxToolCalls: "10"},
			engine:      claudeEngine,
			expectError: "other engines do not currently expose",
		},
		{
			name:        "copilot without sdk rejected",
			engineCfg:   &EngineConfig{ID: "copilot"},
			budgetsCfg:  budgets.Config{MaxToolCalls: "10"},
			engine:      copilotEngine,
			expectError: "requires engine 'copilot' with engine.copilot-sdk: true",
		},
		{
			name:        "custom driver rejected",
			engineCfg:   &EngineConfig{ID: "copilot", CopilotSDK: true, Driver: "custom-driver.js"},
			budgetsCfg:  budgets.Config{MaxToolCalls: "10"},
			engine:      copilotEngine,
			expectError: "requires the built-in Copilot SDK driver and harness",
		},
		{
			name:        "custom harness rejected",
			engineCfg:   &EngineConfig{ID: "copilot", CopilotSDK: true, HarnessScript: "custom-harness.cjs"},
			budgetsCfg:  budgets.Config{MaxToolCalls: "10"},
			engine:      copilotEngine,
			expectError: "requires the built-in Copilot SDK driver and harness",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateMaxToolCallsConfig(tt.engineCfg, tt.budgetsCfg, tt.engine)
			if tt.expectError == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.expectError)
		})
	}
}
