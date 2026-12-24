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
			err := validateAzureWIFEngineAuth(data.Engine)
			if err == nil {
				err = validateClaudeAzureOIDC(workflowEngineSettings(data), "engine")
			}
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
	require.True(t, anthropicUsesOIDC(workflowEngineSettings(data)))
	assert.Equal(t, []string{"CODEX_API_KEY", "OPENAI_API_KEY"}, fallbackProviderSecretNames(workflowEngineSettings(data)))
	env := map[string]string{}
	applyFallbackProviderEnv(env, NewMainEngineRun(data))
	assert.NotContains(t, env, "ANTHROPIC_API_KEY")
	assert.Contains(t, env, "OPENAI_API_KEY")
	steps := buildFallbackProviderValidationSteps(workflowEngineSettings(data), data.Environment)
	require.Len(t, steps, 1)
	assert.Equal(t, "validate-fallback-openai", string(steps[0].ID))

	data.Model = "copilot/claude-sonnet-4-6"
	data.Engine.FallbackModels = []string{"anthropic/claude-opus-4-6"}
	assert.Empty(t, buildFallbackProviderValidationSteps(workflowEngineSettings(data), data.Environment))
}

func TestClaudeAzureOIDCWorkflow(t *testing.T) {
	for _, tt := range []struct {
		baseURL string
		host    string
		path    string
	}{
		{baseURL: "https://gateway.example.com", host: "gateway.example.com"},
		{baseURL: "https://gateway.example.com/anthropic", host: "gateway.example.com", path: "/anthropic"},
	} {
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
`, tt.baseURL))
		assert.NotContains(t, lock, "secrets.ANTHROPIC_API_KEY")
		assert.NotContains(t, lock, "Validate ANTHROPIC_API_KEY secret")
		config := agentAWFConfigFromLock(t, []byte(lock))
		targets := config["apiProxy"].(map[string]any)["targets"].(map[string]any)
		assert.Equal(t, tt.host, targets["anthropic"].(map[string]any)["host"])
		if tt.path != "" {
			assert.Contains(t, lock, "--anthropic-api-base-path "+tt.path)
		}
		for _, job := range []string{"agent", "detection"} {
			section := extractJobSection(lock, job)
			require.Contains(t, section, `AWF_AUTH_PROVIDER: "azure"`)
			assert.Contains(t, section, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_TOKEN")
			assert.Contains(t, section, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_URL")
		}
	}
}

func TestClaudeAzureOIDCValidation(t *testing.T) {
	tests := []struct {
		name      string
		change    func(*WorkflowData)
		wantError string
	}{
		{name: "literal HTTPS gateway"},
		{name: "gateway path is preserved", change: func(d *WorkflowData) {
			d.Engine.Env["ANTHROPIC_BASE_URL"] = "https://gateway.example.com/anthropic"
		}},
		{name: "rejects HTTP", change: func(d *WorkflowData) {
			d.Engine.Env["ANTHROPIC_BASE_URL"] = "http://gateway.example.com"
		}, wantError: "literal HTTPS URL"},
		{name: "rejects expression URL", change: func(d *WorkflowData) {
			d.Engine.Env["ANTHROPIC_BASE_URL"] = "${{ github.event.pull_request.title }}"
		}, wantError: "expressions are not supported"},
		{name: "rejects default Anthropic target", change: func(d *WorkflowData) {
			d.Engine.Env["ANTHROPIC_BASE_URL"] = "https://api.anthropic.com/v1"
		}, wantError: "Entra-protected gateway"},
		{name: "rejects mismatched provider origins", change: func(d *WorkflowData) {
			d.Engine.Env["OPENAI_BASE_URL"] = "https://other.example.com"
		}, wantError: "same HTTPS origin"},
		{name: "accepts matching provider origins", change: func(d *WorkflowData) {
			d.Engine.Env["OPENAI_BASE_URL"] = "https://gateway.example.com/openai"
		}},
		{name: "rejects URL query", change: func(d *WorkflowData) {
			d.Engine.Env["ANTHROPIC_BASE_URL"] += "?token=value"
		}, wantError: "without credentials, query, or fragment"},
		{name: "rejects auth type override", change: func(d *WorkflowData) {
			d.Engine.Env["AWF_AUTH_TYPE"] = "static"
		}, wantError: "AWF_AUTH_TYPE must match"},
		{name: "rejects auth provider override", change: func(d *WorkflowData) {
			d.Engine.Env["AWF_AUTH_PROVIDER"] = "anthropic"
		}, wantError: "AWF_AUTH_PROVIDER must match"},
		{name: "rejects tenant override", change: func(d *WorkflowData) {
			d.Engine.Env["AWF_AUTH_AZURE_TENANT_ID"] = "other-tenant"
		}, wantError: "AWF_AUTH_AZURE_TENANT_ID must match"},
		{name: "rejects client override", change: func(d *WorkflowData) {
			d.Engine.Env["AWF_AUTH_AZURE_CLIENT_ID"] = "other-client"
		}, wantError: "AWF_AUTH_AZURE_CLIENT_ID must match"},
		{name: "rejects agent auth override", change: func(d *WorkflowData) {
			d.Sandbox.Agent = &AgentSandboxConfig{Env: map[string]string{"AWF_AUTH_TYPE": "static"}}
		}, wantError: "sandbox.agent.env.AWF_AUTH_TYPE"},
		{name: "rejects agent gateway override", change: func(d *WorkflowData) {
			d.Sandbox.Agent = &AgentSandboxConfig{Env: map[string]string{"ANTHROPIC_BASE_URL": "https://other.example.com"}}
		}, wantError: "sandbox.agent.env.ANTHROPIC_BASE_URL"},
		{name: "rejects old AWF version", change: func(d *WorkflowData) {
			d.Network.Firewall.Version = "v0.29.25"
		}, wantError: "requires AWF v0.29.26 or newer"},
		{name: "rejects old API proxy image", change: func(d *WorkflowData) {
			d.Sandbox.Agent = &AgentSandboxConfig{Images: map[string]string{
				awfImageRoleAPIProxy: "ghcr.io/example/proxy:v0.29.25@sha256:" + strings.Repeat("a", 64),
			}}
		}, wantError: "API proxy image"},
		{name: "rejects custom API target override", change: func(d *WorkflowData) {
			d.Network.Firewall.Args = []string{"--anthropic-api-target=other.example.com"}
		}, wantError: "--anthropic-api-target"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := claudeAzureWorkflow()
			if tt.change != nil {
				tt.change(data)
			}
			err := validateClaudeAzureOIDC(workflowEngineSettings(data), "engine")
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestClaudeAzureOIDCDetectorValidation(t *testing.T) {
	data := &WorkflowData{
		Engine:  &EngineConfig{ID: "copilot"},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{
			ID: "claude",
			Auth: &EngineAuthConfig{
				Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client",
			},
			Env: map[string]string{"ANTHROPIC_BASE_URL": "https://gateway.example.com"},
		}}},
	}
	compiler := NewCompiler()
	require.NoError(t, compiler.standaloneSteps().validateWIFEngineAuth(compiler.engineBinding, data))

	data.SafeOutputs.ThreatDetection.EngineConfig.Env["ANTHROPIC_BASE_URL"] = ""
	require.ErrorContains(t, compiler.standaloneSteps().validateWIFEngineAuth(compiler.engineBinding, data),
		"safe-outputs.threat-detection", "safe-outputs.threat-detection.engine.env.ANTHROPIC_BASE_URL")

	data.SafeOutputs.ThreatDetection.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "https://gateway.example.com"
	data.Network.Firewall.Version = "v0.29.25"
	require.ErrorContains(t, compiler.standaloneSteps().validateWIFEngineAuth(compiler.engineBinding, data),
		"safe-outputs.threat-detection", "requires AWF v0.29.26 or newer")

	data = &WorkflowData{
		Engine: &EngineConfig{
			ID: "claude",
			Auth: &EngineAuthConfig{
				Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client",
			},
			Env: map[string]string{"ANTHROPIC_BASE_URL": "https://gateway.example.com"},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{
			ID:  "claude",
			Env: map[string]string{"ANTHROPIC_BASE_URL": ""},
		}}},
	}
	require.ErrorContains(t, compiler.standaloneSteps().validateWIFEngineAuth(compiler.engineBinding, data),
		"safe-outputs.threat-detection", "safe-outputs.threat-detection.engine.env.ANTHROPIC_BASE_URL")
}

func TestClaudeAzureOIDCSecretBindings(t *testing.T) {
	data := claudeAzureWorkflow()
	data.Engine.Auth.AzureTenantID = "${{ secrets.AZURE_TENANT_ID }}"
	data.Engine.Auth.AzureClientID = "${{ secrets.AZURE_CLIENT_ID }}"
	data.Engine.Env["AWF_AUTH_AZURE_TENANT_ID"] = data.Engine.Auth.AzureTenantID
	data.Engine.Env["AWF_AUTH_AZURE_CLIENT_ID"] = data.Engine.Auth.AzureClientID

	env := NewClaudeEngine().executionBindings(NewMainEngineRun(data), actionPinServices{})
	assert.Equal(t, data.Engine.Auth.AzureTenantID, env["AWF_AUTH_AZURE_TENANT_ID"])
	assert.Equal(t, data.Engine.Auth.AzureClientID, env["AWF_AUTH_AZURE_CLIENT_ID"])

	excluded := ComputeAWFExcludeEnvVarNames(data, nil)
	assert.Contains(t, excluded, "AWF_AUTH_AZURE_TENANT_ID")
	assert.Contains(t, excluded, "AWF_AUTH_AZURE_CLIENT_ID")
}
