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
		DeprecatedMaxTurns: "10", Agent: "main-only", Cwd: "/main-only",
	}
	data := &WorkflowData{
		Engine:      config,
		Budgets:     budgets.Config{MaxTurns: "10", MaxAICredits: budgets.CreditLimit{Numeric: 50}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	step := strings.Join(newJobBuilderCompiler().buildExternalDetectorExecutionStep(data), "")
	assert.Equal(t, "anthropic", detectorEnv(t, step)["GH_AW_LLM_PROVIDER"])
	assert.NotContains(t, step, "--max-turns 10")
	external := resolveExternalDetectorEngineConfig(data, "claude", "")
	assert.Equal(t, config.Auth, external.Auth)
	assert.True(t, external.Bare)
	assert.Equal(t, "dontAsk", external.PermissionMode)
	assert.Equal(t, LLMProviderAnthropic, external.LLMProvider)
	assert.Empty(t, external.DeprecatedMaxTurns)
	assert.Empty(t, external.Agent)
	assert.Empty(t, external.Cwd)
	assert.Equal(t, "main-only", config.Agent)
	assert.Equal(t, int64(50), data.Budgets.MaxAICredits.Numeric)
}

func TestDetectionDoesNotEnableMainCopilotSDK(t *testing.T) {
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot", CopilotSDK: true}}
	config := resolveExternalDetectorEngineConfig(data, "copilot", "")
	assert.False(t, config.CopilotSDK)
	assert.True(t, data.Engine.CopilotSDK)
}
