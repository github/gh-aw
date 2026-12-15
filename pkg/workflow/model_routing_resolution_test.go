//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelRoutingCandidateIsolatedDuringResolution(t *testing.T) {
	config := &EngineConfig{ID: "claude"}
	data := &WorkflowData{Model: "copilot/auto", EngineConfig: config}

	reason := tryModelRouting(data, func(candidate *WorkflowData) string {
		candidate.Model = ""
		candidate.EngineConfig.LLMProvider = LLMProviderGitHub
		candidate.EngineConfig.ModelRouting = &CopilotModelRoutingConfig{Goal: routerModelGoal, Mode: "auto"}

		require.Equal(t, "copilot/auto", data.Model)
		require.Same(t, config, data.EngineConfig)
		require.Empty(t, config.LLMProvider)
		require.Nil(t, config.ModelRouting)
		return "reject candidate"
	})

	require.Equal(t, "reject candidate", reason)
	require.Equal(t, "copilot/auto", data.Model)
	require.Same(t, config, data.EngineConfig)
	require.Equal(t, EngineConfig{ID: "claude"}, *config)
}

func TestAutoModelRoutingStage1RejectionIsolated(t *testing.T) {
	config := &EngineConfig{ID: "claude", UserAgent: "test-agent"}
	firewall := &FirewallConfig{Enabled: true, Version: "v0.29.20"}
	data := &WorkflowData{Model: "copilot/auto", EngineConfig: config}
	data.Slices.Network.Firewall = firewall
	wantData, wantConfig, wantFirewall := *data, *config, *firewall

	outcome := NewCompiler().resolveAutoModelRouting(data, data.Model, false, false, "test.md")

	require.False(t, outcome.Routed)
	require.Contains(t, outcome.Reason, "AWF version does not support router fallback")
	require.Same(t, config, data.EngineConfig)
	require.Same(t, firewall, data.Slices.Network.Firewall)
	require.Equal(t, wantData, *data)
	require.Equal(t, wantConfig, *config)
	require.Equal(t, wantFirewall, *firewall)
}

func TestModelRoutingResolution(t *testing.T) {
	const selector = "${{ inputs.level }}"
	paths := []struct {
		name        string
		apply       func(*Compiler, *workflowBuildContext)
		model       string
		provider    LLMProvider
		wantModel   string
		wantRouting CopilotModelRoutingConfig
	}{
		{
			name:        "default",
			apply:       (*Compiler).applyDefaultModelRouting,
			provider:    LLMProviderGitHub,
			wantRouting: CopilotModelRoutingConfig{Goal: "cost", Mode: "auto", implicit: true},
		},
		{
			name:        "auto on Claude",
			apply:       (*Compiler).applyAutoModelRouting,
			model:       "copilot/auto",
			wantRouting: CopilotModelRoutingConfig{Goal: routerModelGoal, Mode: "auto", requested: "router"},
		},
		{
			name:        "dynamic",
			apply:       (*Compiler).applyDynamicModelRouting,
			model:       selector,
			provider:    LLMProviderGitHub,
			wantModel:   "${{ needs.activation.outputs.model-selector }}",
			wantRouting: CopilotModelRoutingConfig{Goal: routerModelGoal, Mode: "auto", selector: selector},
		},
	}

	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			for _, trial := range []struct {
				name    string
				blocked []string
			}{
				{name: "accepted"},
				{name: "rejected by model policy", blocked: []string{"github-copilot/*"}},
			} {
				t.Run(trial.name, func(t *testing.T) {
					config := &EngineConfig{ID: "claude", LLMProvider: path.provider, UserAgent: "test-agent"}
					data := &WorkflowData{Model: path.model, EngineConfig: config}
					data.Slices.Network.Firewall = &FirewallConfig{Enabled: true}
					firewall := data.Slices.Network.Firewall
					wantFirewall := *firewall
					data.Slices.ModelPolicy.Blocked = trial.blocked
					ctx := &workflowBuildContext{
						workflowData: data,
						engineSetup:  &engineSetupResult{engineConfig: config, modelChoiceDeclared: path.model != ""},
					}
					ctx.engineSetup.mainEngine.authoredAutoModelLocally = true
					wantConfig, wantModel := *config, path.model
					accepted := trial.blocked == nil
					if accepted {
						wantConfig.LLMProvider = LLMProviderGitHub
						wantConfig.ModelRouting = &path.wantRouting
						wantModel = path.wantModel
					}

					path.apply(NewCompiler(), ctx)

					require.Same(t, ctx.engineSetup.engineConfig, data.EngineConfig)
					require.Equal(t, wantConfig, *config)
					require.Equal(t, wantModel, data.Model)
					require.Same(t, firewall, data.Slices.Network.Firewall)
					require.Equal(t, wantFirewall, *firewall)
					if path.model == "copilot/auto" {
						outcome := data.Slices.ModelPolicy.AutoRouting
						require.NotNil(t, outcome)
						require.Equal(t, accepted, outcome.Routed)
						if !accepted {
							require.Equal(t, "model-routing candidates violate model policy", outcome.Reason)
						}
					}
				})
			}
		})
	}
}
