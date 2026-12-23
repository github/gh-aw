//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func claudeAzureWorkflow() *WorkflowData {
	return &WorkflowData{
		Engine: &EngineConfig{
			ID:   "claude",
			Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"},
			Env:  map[string]string{"ANTHROPIC_BASE_URL": "https://gateway.example.com"},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}
}

func TestClaudeAzureOIDCAuthentication(t *testing.T) {
	engine := NewClaudeEngine()
	for _, tt := range []struct {
		name       string
		change     func(*WorkflowData)
		wantSecret string
		wantError  string
	}{
		{"Entra behind AWF", func(*WorkflowData) {}, "", ""},
		{"without AWF", func(d *WorkflowData) { d.Network.Firewall.Enabled = false }, "ANTHROPIC_API_KEY", ""},
		{"without gateway", func(d *WorkflowData) { d.Engine.Env = nil }, "ANTHROPIC_API_KEY", "engine.env.ANTHROPIC_BASE_URL"},
		{"missing host", func(d *WorkflowData) { d.Engine.Env["ANTHROPIC_BASE_URL"] = "https:///v1" }, "ANTHROPIC_API_KEY", "engine.env.ANTHROPIC_BASE_URL"},
		{"incomplete auth", func(d *WorkflowData) { d.Engine.Auth.AzureClientID = "" }, "ANTHROPIC_API_KEY", "azure-client-id"},
		{"API key", func(d *WorkflowData) { d.Engine.Auth = nil }, "ANTHROPIC_API_KEY", ""},
		{"GitHub inference", func(d *WorkflowData) { d.Model = "copilot/claude-sonnet-4-6"; d.Engine.Env = nil }, "COPILOT_GITHUB_TOKEN", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := claudeAzureWorkflow()
			tt.change(data)
			err := validateAzureWIFEngineAuth(data)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
			} else {
				require.NoError(t, err)
			}
			secrets := engine.GetRequiredSecretNames(NewMainEngineRun(data))
			if tt.wantSecret == "" {
				assert.NotContains(t, secrets, "ANTHROPIC_API_KEY")
				assert.Empty(t, engine.GetSecretValidationStep(data))
			} else {
				assert.Contains(t, secrets, tt.wantSecret)
				assert.NotEmpty(t, engine.GetSecretValidationStep(data))
			}
		})
	}
}

func TestClaudeAzureOIDCFallback(t *testing.T) {
	data := claudeAzureWorkflow()
	data.Model = "claude-sonnet-4-6"
	data.Engine.FallbackModels = []string{"anthropic/claude-opus-4-6", "openai/gpt-5.4"}
	assert.Equal(t, []string{"CODEX_API_KEY", "OPENAI_API_KEY"}, fallbackProviderSecretNames(data))
	env := map[string]string{}
	applyFallbackProviderEnv(env, NewMainEngineRun(data))
	assert.NotContains(t, env, "ANTHROPIC_API_KEY")
	assert.Contains(t, env, "OPENAI_API_KEY")
	steps := buildFallbackProviderValidationSteps(data)
	require.Len(t, steps, 1)
	assert.Equal(t, "validate-fallback-openai", steps[0].id)

	data.Model = "copilot/claude-sonnet-4-6"
	data.Engine.FallbackModels = []string{"anthropic/claude-opus-4-6"}
	assert.Empty(t, buildFallbackProviderValidationSteps(data))
}

func TestClaudeAzureOIDCWorkflow(t *testing.T) {
	for _, url := range []string{"https://gateway.example.com", "${{ vars.AI_GATEWAY_BASE_URL }}"} {
		lock := compileWorkflowAndReadLock(t, fmt.Sprintf(`---
on: workflow_dispatch
permissions:
  contents: read
  id-token: write
engine:
  id: claude
  auth:
    type: github-oidc
    provider: azure
    azure-tenant-id: ${{ vars.AZURE_TENANT_ID }}
    azure-client-id: ${{ vars.AZURE_CLIENT_ID }}
    azure-scope: ${{ vars.AI_GATEWAY_SCOPE }}
  env:
    ANTHROPIC_BASE_URL: %s
network:
  allowed: [defaults, gateway.example.com, login.microsoftonline.com]
safe-outputs:
  add-comment:
---
Report findings.
`, url))
		assert.NotContains(t, lock, "secrets.ANTHROPIC_API_KEY")
		assert.NotContains(t, lock, "Validate ANTHROPIC_API_KEY secret")
		config := agentAWFConfigFromLock(t, []byte(lock))
		targets := config["apiProxy"].(map[string]any)["targets"].(map[string]any)
		assert.Equal(t, strings.TrimPrefix(url, "https://"), targets["anthropic"].(map[string]any)["host"])
		for _, job := range []string{"agent", "detection"} {
			section := extractJobSection(lock, job)
			require.Contains(t, section, `AWF_AUTH_PROVIDER: "azure"`)
			assert.Contains(t, section, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_TOKEN")
			assert.Contains(t, section, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_URL")
		}
	}
}
