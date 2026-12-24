package workflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/require"
)

func TestAWFNativeFallbackModels(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex", "gemini", "pi"} {
		t.Run(id, func(t *testing.T) {
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: id, FallbackModels: []string{"secondary", "last"}},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			}
			require.NoError(t, validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{}))
			require.Equal(t, []string{"secondary", "last"}, nativeAWFFallbackModels(NewMainEngineRun(data)))
			env := map[string]string{}
			applyEngineHarnessRetryEnv(env, NewMainEngineRun(data))
			require.NotContains(t, env, "GH_AW_NATIVE_FALLBACK_MODELS")
			require.NotContains(t, env, "GH_AW_FALLBACK_MODELS")
			config, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: id, Run: NewMainEngineRun(data)})
			require.NoError(t, err)
			var got struct {
				APIProxy struct {
					FallbackModels []string `json:"fallbackModels"`
					ModelFallback  struct {
						Enabled bool `json:"enabled"`
					} `json:"modelFallback"`
				} `json:"apiProxy"`
			}
			require.NoError(t, json.Unmarshal([]byte(config), &got))
			require.Equal(t, []string{"secondary", "last"}, got.APIProxy.FallbackModels)
			require.False(t, got.APIProxy.ModelFallback.Enabled)
		})
	}
}

func TestAWFNativeFallbackGates(t *testing.T) {
	for _, tc := range []struct {
		name, version, image string
		models               []string
		aliases              map[string][]string
	}{
		{"old firewall", "v0.28.30", "", []string{"secondary"}, nil},
		{"old proxy image", "", "ghcr.io/github/gh-aw-firewall/api-proxy:0.28.30", []string{"secondary"}, nil},
		{"unknown proxy version", "", "ghcr.io/github/gh-aw-firewall/api-proxy:development", []string{"secondary"}, nil},
		{"cross provider", "", "", []string{"openai/secondary"}, nil},
		{"runtime alias", "", "", []string{"recovery"}, map[string][]string{"recovery": {"copilot/secondary"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot", FallbackModels: tc.models},
				Network:     NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: tc.version}},
				ModelPolicy: modelpolicy.Resolved{Aliases: tc.aliases},
			}
			if tc.image != "" {
				data.Sandbox = SandboxConfig{Agent: &AgentSandboxConfig{Images: map[string]string{awfImageRoleAPIProxy: tc.image + "@sha256:" + strings.Repeat("a", 64)}}}
			}
			require.Error(t, validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{}))
			env := map[string]string{}
			applyEngineHarnessRetryEnv(env, NewMainEngineRun(data))
			require.NotContains(t, env, "GH_AW_FALLBACK_MODELS")
			require.NotContains(t, env, "GH_AW_NATIVE_FALLBACK_MODELS")
			config, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "copilot", Run: NewMainEngineRun(data)})
			require.Error(t, err)
			require.Empty(t, config)
		})
	}
}

func TestAWFNativeFallbackProviderPrefixes(t *testing.T) {
	data := &WorkflowData{
		Engine:  &EngineConfig{ID: "codex", FallbackModels: []string{"openai/secondary", "last"}},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}
	require.Equal(t, []string{"secondary", "last"}, nativeAWFFallbackModels(NewMainEngineRun(data)))
	data.Engine.ID = "gemini"
	data.Engine.FallbackModels = []string{"google/secondary", "gemini/last"}
	require.Equal(t, []string{"secondary", "last"}, nativeAWFFallbackModels(NewMainEngineRun(data)))
	data.Engine.FallbackModels = []string{"anthropic/last"}
	require.Error(t, validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{}))

	data.Engine.ID = "pi"
	data.Model = "codex/gpt-5.4"
	data.Engine.FallbackModels = []string{"codex/gpt-5.4-mini", "openai/gpt-5.4-nano"}
	config, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "pi", Run: NewMainEngineRun(data)})
	require.NoError(t, err)
	require.Contains(t, config, `"fallbackModels":["gpt-5.4-mini","gpt-5.4-nano"]`)
}
