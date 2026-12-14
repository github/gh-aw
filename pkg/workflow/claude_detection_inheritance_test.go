//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/stretchr/testify/assert"
)

func TestClaudeDetectionPreservesProviderAndContextPolicy(t *testing.T) {
	config := &EngineConfig{
		ID: "claude", LLMProvider: LLMProviderAnthropic, Bare: true, PermissionMode: "dontAsk",
		Auth:               &EngineAuthConfig{Type: "github-oidc", Provider: "anthropic"},
		deprecatedMaxTurns: "10", Agent: "main-only", Cwd: "/main-only",
	}
	data := &WorkflowData{
		AI: "claude", EngineConfig: config,
		Slices: FeatureSlices{
			Budgets: budgets.Config{MaxTurns: "10", MaxAICredits: budgets.CreditLimit{Numeric: 50}},
		},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	step := strings.Join(NewCompiler().buildDetectionEngineExecutionStep(data), "")
	assert.Contains(t, step, "GH_AW_LLM_PROVIDER: anthropic")
	assert.Contains(t, step, "--bare")
	assert.Contains(t, step, "--permission-mode dontAsk")
	assert.NotContains(t, step, "--max-turns 10")
	external := resolveExternalDetectorEngineConfig(data, "claude")
	assert.Equal(t, config.Auth, external.Auth)
	assert.True(t, external.Bare)
	assert.Equal(t, LLMProviderAnthropic, external.LLMProvider)
	assert.Empty(t, external.deprecatedMaxTurns)
	assert.Empty(t, external.Agent)
	assert.Empty(t, external.Cwd)
	assert.Equal(t, "main-only", config.Agent)
	assert.Equal(t, int64(50), data.Slices.Budgets.MaxAICredits.Numeric)
}

func TestDetectionDoesNotEnableMainCopilotSDK(t *testing.T) {
	data := &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true}}
	config := resolveExternalDetectorEngineConfig(data, "copilot")
	assert.False(t, config.CopilotSDK)
	assert.True(t, data.EngineConfig.CopilotSDK)
}
