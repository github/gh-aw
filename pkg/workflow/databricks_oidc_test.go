//go:build !integration

package workflow

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDatabricksOIDCExperimentalWarning(t *testing.T) {
	auth := &EngineConfig{Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "databricks"}}
	tests := []struct {
		name string
		data *WorkflowData
		want bool
	}{
		{"main engine", &WorkflowData{EngineConfig: auth}, true},
		{"detector engine", &WorkflowData{SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: auth}}}, true},
		{"both engines", &WorkflowData{EngineConfig: auth, SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: auth}}}, true},
		{"disabled detector", &WorkflowData{SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, EngineConfig: auth}}}, false},
		{"other provider", &WorkflowData{EngineConfig: &EngineConfig{Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "anthropic"}}}, false},
		{"no auth", &WorkflowData{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, batch := range []bool{false, true} {
				compiler := NewCompiler()
				compiler.SetBatchMode(batch)
				var output bytes.Buffer
				compiler.emitExperimentalFeatureWarningsTo(tt.data, &output)
				const warning = "Using experimental feature: Databricks OIDC"
				if tt.want {
					assert.Equal(t, 1, compiler.GetExperimentalWarningCount())
					if batch {
						assert.Equal(t, 1, compiler.GetExperimentalFeatureUsage()[warning])
					} else {
						assert.Contains(t, output.String(), warning)
					}
				} else {
					assert.Zero(t, compiler.GetExperimentalWarningCount())
					assert.NotContains(t, output.String(), warning)
					assert.Empty(t, compiler.GetExperimentalFeatureUsage())
				}
			}
		})
	}
}

func TestValidateDatabricksOIDC(t *testing.T) {
	tests := []struct {
		name string
		edit func(*WorkflowData)
		want string
	}{
		{"valid", nil, ""},
		{"missing host", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost = "" }, "databricks-host and audience"},
		{"missing audience", func(d *WorkflowData) { d.EngineConfig.Auth.Audience = " " }, "databricks-host and audience"},
		{"http", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost = "http://workspace.example.com" }, "HTTPS workspace origin"},
		{"path", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost += "/path" }, "HTTPS workspace origin"},
		{"credentials", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost = "https://user@workspace.example.com" }, "HTTPS workspace origin"},
		{"query", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost += "?x=y" }, "HTTPS workspace origin"},
		{"bad port", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost += ":99999" }, "HTTPS workspace origin"},
		{"empty port", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost += ":" }, "HTTPS workspace origin"},
		{"wrong engine", func(d *WorkflowData) { d.EngineConfig.ID = "codex" }, "requires claude"},
		{"disabled firewall", func(d *WorkflowData) { d.NetworkPermissions.Firewall.Enabled = false }, "firewall"},
		{"missing base", func(d *WorkflowData) { delete(d.EngineConfig.Env, "ANTHROPIC_BASE_URL") }, "ANTHROPIC_BASE_URL"},
		{"mismatched base", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "https://other.example.com/ai-gateway/anthropic"
		}, "same HTTPS origin"},
		{"http base", func(d *WorkflowData) { d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "http://workspace.example.com" }, "same HTTPS origin"},
		{"explicit default port", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "https://workspace.example.com:443/ai-gateway/anthropic"
		}, ""},
		{"dynamic base without path", func(d *WorkflowData) { d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "${{ vars.BASE_URL }}" }, "literal gateway path"},
		{"dynamic base with path", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "${{ vars.BASE_URL }}/ai-gateway/anthropic"
		}, ""},
		{"dynamic host", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost = "${{ vars.HOST }}" }, ""},
		{"old firewall", func(d *WorkflowData) { d.NetworkPermissions.Firewall.Version = "v0.29.20" }, "v0.29.21"},
		{"old proxy", func(d *WorkflowData) {
			d.SandboxConfig = &SandboxConfig{Agent: &AgentSandboxConfig{Images: map[string]string{
				awfImageRoleAPIProxy: "ghcr.io/example/proxy:v0.29.20@sha256:" + strings.Repeat("a", 64),
			}}}
		}, "API proxy image"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &WorkflowData{
				EngineConfig: &EngineConfig{ID: "claude", Auth: &EngineAuthConfig{
					Type: "github-oidc", Provider: "databricks", DatabricksHost: "https://workspace.example.com", Audience: "account-id",
				}, Env: map[string]string{"ANTHROPIC_BASE_URL": "https://workspace.example.com/ai-gateway/anthropic"}},
				NetworkPermissions: &NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			}
			if tt.edit != nil {
				tt.edit(d)
			}
			err := validateDatabricksOIDC(d)
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.want)
			}
		})
	}
}

func TestDatabricksOIDCSecretsAndPermissions(t *testing.T) {
	data := &WorkflowData{EngineConfig: &EngineConfig{ID: "claude", Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "databricks"}}}
	assert.True(t, claudeSkipsStaticSecret(LLMProviderAnthropic, data))
	assert.NotContains(t, NewClaudeEngine().GetRequiredSecretNames(data), "ANTHROPIC_API_KEY")
	assert.Empty(t, NewClaudeEngine().GetSecretValidationStep(data))
	require.ErrorContains(t, validateOIDCPermissions(data, nil), "permissions.id-token: write")
}

func TestTargetAuthScheme(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai"} {
		t.Run(provider, func(t *testing.T) {
			data := &WorkflowData{
				EngineConfig:       &EngineConfig{ID: "claude"},
				NetworkPermissions: &NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
				SandboxConfig: &SandboxConfig{Agent: &AgentSandboxConfig{Targets: map[string]*AgentAPIProxyTargetConfig{
					provider: {AuthHeader: "Authorization", AuthScheme: "Bearer"},
				}}},
			}
			require.NoError(t, validateTargetAuthSchemes(data))
			config, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "claude", AllowedDomains: "github.com", WorkflowData: data})
			require.NoError(t, err)
			assert.Contains(t, config, `"authHeader":"Authorization"`)
			assert.Contains(t, config, `"authScheme":"Bearer"`)
			data.NetworkPermissions.Firewall.Version = "v0.29.20"
			require.ErrorContains(t, validateTargetAuthSchemes(data), "v0.29.21")
			data.NetworkPermissions.Firewall.Version = "v0.29.21"
			data.SandboxConfig.Agent.Images = map[string]string{
				awfImageRoleAPIProxy: "ghcr.io/example/proxy:v0.29.20@sha256:" + strings.Repeat("a", 64),
			}
			require.ErrorContains(t, validateTargetAuthSchemes(data), "API proxy image")
		})
	}
}

func TestDatabricksOIDCWorkflow(t *testing.T) {
	dir := testutil.TempDir(t, "databricks-oidc-*")
	workflows := filepath.Join(dir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflows, 0o755))
	file := filepath.Join(workflows, "databricks.md")
	require.NoError(t, os.WriteFile(file, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
  id-token: write
engine:
  id: claude
  env:
    ANTHROPIC_BASE_URL: https://workspace.example.com/ai-gateway/anthropic
  auth:
    type: github-oidc
    provider: databricks
    databricks-host: https://workspace.example.com
    databricks-client-id: ${{ vars.DATABRICKS_CLIENT_ID }}
    audience: ${{ vars.DATABRICKS_ACCOUNT_ID }}
network:
  allowed: [defaults, workspace.example.com]
---
Inspect the repository.
`), 0o644))
	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(file))
	assert.GreaterOrEqual(t, compiler.GetExperimentalWarningCount(), 1)
	content, err := os.ReadFile(filepath.Join(workflows, "databricks.lock.yml"))
	require.NoError(t, err)
	lock := string(content)
	assert.Contains(t, lock, "AWF_AUTH_PROVIDER: databricks")
	assert.Contains(t, lock, "AWF_AUTH_DATABRICKS_HOST: https://workspace.example.com")
	assert.Contains(t, lock, "AWF_AUTH_DATABRICKS_CLIENT_ID: ${{ vars.DATABRICKS_CLIENT_ID }}")
	assert.Contains(t, lock, "AWF_AUTH_OIDC_AUDIENCE: ${{ vars.DATABRICKS_ACCOUNT_ID }}")
	assert.NotContains(t, lock, "Validate ANTHROPIC_API_KEY secret")

	source, err := os.ReadFile(file)
	require.NoError(t, err)
	secretSource := strings.ReplaceAll(string(source), "databricks-host: https://workspace.example.com", "databricks-host: ${{ secrets.DATABRICKS_HOST }}")
	secretSource = strings.ReplaceAll(secretSource, "vars.DATABRICKS_CLIENT_ID", "secrets.DATABRICKS_CLIENT_ID")
	secretSource = strings.ReplaceAll(secretSource, "vars.DATABRICKS_ACCOUNT_ID", "secrets.DATABRICKS_ACCOUNT_ID")
	secretFile := filepath.Join(workflows, "databricks-secrets.md")
	require.NoError(t, os.WriteFile(secretFile, []byte(secretSource), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(secretFile))
	secretLock, err := os.ReadFile(filepath.Join(workflows, "databricks-secrets.lock.yml"))
	require.NoError(t, err)
	for _, key := range []string{"AWF_AUTH_DATABRICKS_HOST", "AWF_AUTH_DATABRICKS_CLIENT_ID", "AWF_AUTH_OIDC_AUDIENCE"} {
		assert.Contains(t, string(secretLock), key+": ${{ secrets.")
		assert.Contains(t, string(secretLock), "--exclude-env "+key)
	}
}
