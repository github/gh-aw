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
		{"dynamic base without path", func(d *WorkflowData) { d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "${{ vars.BASE_URL }}" }, "literal URL"},
		{"dynamic base with path", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "${{ vars.BASE_URL }}/ai-gateway/anthropic"
		}, "literal URL"},
		{"expression in path", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] += "/${{ github.event.issue.title }}"
		}, "literal URL"},
		{"shell substitution in path", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] += "/`id`"
		}, "literal URL"},
		{"backslash in path", func(d *WorkflowData) {
			d.EngineConfig.Env["ANTHROPIC_BASE_URL"] += "/\\path"
		}, "literal URL"},
		{"dynamic host", func(d *WorkflowData) { d.EngineConfig.Auth.DatabricksHost = "${{ vars.HOST }}" }, "literal HTTPS workspace origin"},
		{"host override mismatch", func(d *WorkflowData) {
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "https://other.example.com"
		}, "same HTTPS origin"},
		{"host override expression", func(d *WorkflowData) {
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "${{ secrets.HOST }}"
		}, "literal HTTPS workspace origin"},
		{"host override valid", func(d *WorkflowData) {
			d.EngineConfig.Auth.DatabricksHost = "https://unused.example.com"
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "https://workspace.example.com"
		}, ""},
		{"invalid declared host with valid override", func(d *WorkflowData) {
			d.EngineConfig.Auth.DatabricksHost = "http://unused.example.com"
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "https://workspace.example.com"
		}, "literal HTTPS workspace origin"},
		{"dynamic declared host with valid override", func(d *WorkflowData) {
			d.EngineConfig.Auth.DatabricksHost = "${{ vars.HOST }}"
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "https://workspace.example.com"
		}, "literal HTTPS workspace origin"},
		{"missing declared host with valid override", func(d *WorkflowData) {
			d.EngineConfig.Auth.DatabricksHost = ""
			d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "https://workspace.example.com"
		}, "databricks-host and audience"},
		{"empty host override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_DATABRICKS_HOST"] = "" }, "databricks-host and audience"},
		{"empty audience override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_OIDC_AUDIENCE"] = "" }, "databricks-host and audience"},
		{"valid audience override", func(d *WorkflowData) {
			d.EngineConfig.Auth.Audience = ""
			d.EngineConfig.Env["AWF_AUTH_OIDC_AUDIENCE"] = "${{ secrets.ACCOUNT }}"
		}, ""},
		{"type override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_TYPE"] = "static" }, "must match engine.auth"},
		{"empty type override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_TYPE"] = "" }, "must match engine.auth"},
		{"dynamic type override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_TYPE"] = "${{ vars.TYPE }}" }, "must match engine.auth"},
		{"provider override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_PROVIDER"] = "anthropic" }, "must match engine.auth"},
		{"empty provider override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_PROVIDER"] = "" }, "must match engine.auth"},
		{"dynamic provider override", func(d *WorkflowData) { d.EngineConfig.Env["AWF_AUTH_PROVIDER"] = "${{ vars.PROVIDER }}" }, "must match engine.auth"},
		{"matching selectors", func(d *WorkflowData) {
			d.EngineConfig.Env["AWF_AUTH_TYPE"] = "github-oidc"
			d.EngineConfig.Env["AWF_AUTH_PROVIDER"] = "databricks"
		}, ""},
		{"non-anthropic provider", func(d *WorkflowData) { d.EngineConfig.LLMProvider = LLMProviderGitHub }, "Anthropic inference provider"},
		{"non-anthropic model", func(d *WorkflowData) { d.Model = "copilot/gpt-4.1" }, "Anthropic inference provider"},
		{"base query", func(d *WorkflowData) { d.EngineConfig.Env["ANTHROPIC_BASE_URL"] += "?x=y" }, "no query or fragment"},
		{"base fragment", func(d *WorkflowData) { d.EngineConfig.Env["ANTHROPIC_BASE_URL"] += "#" }, "no query or fragment"},
		{"agent host override", func(d *WorkflowData) {
			d.SandboxConfig = &SandboxConfig{Agent: &AgentSandboxConfig{Env: map[string]string{"AWF_AUTH_DATABRICKS_HOST": "https://other.example.com"}}}
		}, "sandbox.agent.env.AWF_AUTH_DATABRICKS_HOST"},
		{"agent base override", func(d *WorkflowData) {
			d.SandboxConfig = &SandboxConfig{Agent: &AgentSandboxConfig{Env: map[string]string{"ANTHROPIC_BASE_URL": "https://other.example.com"}}}
		}, "sandbox.agent.env.ANTHROPIC_BASE_URL"},
		{"api target override", func(d *WorkflowData) {
			d.NetworkPermissions.Firewall.Args = []string{"--anthropic-api-target=other.example.com"}
		}, "--anthropic-api-target"},
		{"custom config override", func(d *WorkflowData) { d.NetworkPermissions.Firewall.Args = []string{"--config", "config.json"} }, "--config"},
		{"old image tag flag", func(d *WorkflowData) { d.NetworkPermissions.Firewall.Args = []string{"--image-tag", "0.29.20"} }, "--image-tag"},
		{"image registry flag", func(d *WorkflowData) { d.NetworkPermissions.Firewall.Args = []string{"--image-registry=example.com"} }, "--image-registry"},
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
			data.NetworkPermissions.Firewall.Args = []string{"--image-tag=0.29.20"}
			require.ErrorContains(t, validateTargetAuthSchemes(data), "--image-tag")
			for _, selector := range []string{"--image-registry", "--build-local", "--config"} {
				data.NetworkPermissions.Firewall.Args = []string{selector}
				require.ErrorContains(t, validateTargetAuthSchemes(data), selector)
			}
			for _, selector := range []string{"--ssl-bump", "--agent-image", "--sysroot-image", "--dind-staging-image"} {
				data.NetworkPermissions.Firewall.Args = []string{selector}
				require.NoError(t, validateTargetAuthSchemes(data), selector)
			}
			data.NetworkPermissions.Firewall.Args = nil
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
	secretSource := strings.ReplaceAll(string(source), "vars.DATABRICKS_CLIENT_ID", "secrets.DATABRICKS_CLIENT_ID")
	secretSource = strings.ReplaceAll(secretSource, "vars.DATABRICKS_ACCOUNT_ID", "secrets.DATABRICKS_ACCOUNT_ID")
	secretFile := filepath.Join(workflows, "databricks-secrets.md")
	require.NoError(t, os.WriteFile(secretFile, []byte(secretSource), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(secretFile))
	secretLock, err := os.ReadFile(filepath.Join(workflows, "databricks-secrets.lock.yml"))
	require.NoError(t, err)
	for _, key := range []string{"AWF_AUTH_DATABRICKS_CLIENT_ID", "AWF_AUTH_OIDC_AUDIENCE"} {
		assert.Contains(t, string(secretLock), key+": ${{ secrets.")
		assert.Contains(t, string(secretLock), "--exclude-env "+key)
	}

	inherited := strings.ReplaceAll(secretSource, "\n---\nInspect", "\nsafe-outputs:\n  add-comment:\n  threat-detection:\n    engine:\n      id: claude\n---\nInspect")
	inheritedFile := filepath.Join(workflows, "databricks-inherited.md")
	require.NoError(t, os.WriteFile(inheritedFile, []byte(inherited), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(inheritedFile))
	inheritedLock, err := os.ReadFile(filepath.Join(workflows, "databricks-inherited.lock.yml"))
	require.NoError(t, err)
	detection := extractJobSection(string(inheritedLock), "detection")
	assert.Contains(t, detection, "id-token: write")
	assert.Contains(t, detection, "AWF_AUTH_PROVIDER: databricks")
	for _, key := range []string{"AWF_AUTH_DATABRICKS_CLIENT_ID", "AWF_AUTH_OIDC_AUDIENCE"} {
		assert.Contains(t, detection, key+": ${{ secrets.")
		assert.Contains(t, detection, "--exclude-env "+key)
	}
	assert.Contains(t, detection, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	assert.NotContains(t, detection, "Validate ANTHROPIC_API_KEY secret")

	envOnly := strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_TYPE: github-oidc\n    AWF_AUTH_PROVIDER: databricks\n    AWF_AUTH_DATABRICKS_HOST: https://workspace.example.com\n    AWF_AUTH_OIDC_AUDIENCE: account\n    ANTHROPIC_BASE_URL:")
	envOnly = strings.ReplaceAll(envOnly, `  auth:
    type: github-oidc
    provider: databricks
    databricks-host: https://workspace.example.com
    databricks-client-id: ${{ vars.DATABRICKS_CLIENT_ID }}
    audience: ${{ vars.DATABRICKS_ACCOUNT_ID }}
`, "")
	for _, tt := range []struct {
		name, source, errorText string
	}{
		{"dynamic-host", strings.ReplaceAll(string(source), "databricks-host: https://workspace.example.com", "databricks-host: ${{ secrets.DATABRICKS_HOST }}"), "literal HTTPS workspace origin"},
		{"dynamic-base", strings.ReplaceAll(string(source), "https://workspace.example.com/ai-gateway/anthropic", "${{ vars.BASE_URL }}/ai-gateway/anthropic"), "literal URL"},
		{"override-host", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_DATABRICKS_HOST: https://other.example.com\n    ANTHROPIC_BASE_URL:"), "same HTTPS origin"},
		{"invalid-declared-host", strings.ReplaceAll(strings.ReplaceAll(string(source), "databricks-host: https://workspace.example.com", "databricks-host: http://unused.example.com"), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_DATABRICKS_HOST: https://workspace.example.com\n    ANTHROPIC_BASE_URL:"), "literal HTTPS workspace origin"},
		{"override-type", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_TYPE: static\n    ANTHROPIC_BASE_URL:"), "must match engine.auth"},
		{"empty-type", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_TYPE: ''\n    ANTHROPIC_BASE_URL:"), "must match engine.auth"},
		{"dynamic-type", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_TYPE: ${{ vars.TYPE }}\n    ANTHROPIC_BASE_URL:"), "must match engine.auth"},
		{"empty-provider", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_PROVIDER: ''\n    ANTHROPIC_BASE_URL:"), "must match engine.auth"},
		{"dynamic-provider", strings.ReplaceAll(string(source), "    ANTHROPIC_BASE_URL:", "    AWF_AUTH_PROVIDER: ${{ vars.PROVIDER }}\n    ANTHROPIC_BASE_URL:"), "must match engine.auth"},
		{"env-only", envOnly, "requires engine.auth"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(workflows, tt.name+".md")
			require.NoError(t, os.WriteFile(path, []byte(tt.source), 0o644))
			require.ErrorContains(t, NewCompiler().CompileWorkflow(path), tt.errorText)
		})
	}
}

func TestDatabricksOIDCDetectorWorkflow(t *testing.T) {
	dir := testutil.TempDir(t, "databricks-detector-*")
	file := filepath.Join(dir, "workflow.md")
	source := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
network:
  allowed: [defaults, workspace.example.com]
safe-outputs:
  add-comment:
  threat-detection:
    engine:
      id: claude
      env:
        ANTHROPIC_BASE_URL: https://workspace.example.com/ai-gateway/anthropic
        UNRELATED_SECRET: ${{ secrets.UNRELATED }}
      auth:
        type: github-oidc
        provider: databricks
        databricks-host: https://workspace.example.com
        databricks-client-id: ${{ secrets.CLIENT_ID }}
        audience: ${{ secrets.ACCOUNT }}
---
Inspect the repository.
`
	require.NoError(t, os.WriteFile(file, []byte(source), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(file))
	lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	detection := extractJobSection(string(lock), "detection")
	assert.Contains(t, detection, "id-token: write")
	assert.Contains(t, detection, "AWF_AUTH_PROVIDER: databricks")
	for _, key := range []string{"AWF_AUTH_DATABRICKS_CLIENT_ID", "AWF_AUTH_OIDC_AUDIENCE"} {
		assert.Contains(t, detection, key+": ${{ secrets.")
		assert.Contains(t, detection, "--exclude-env "+key)
	}
	assert.Contains(t, detection, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	assert.Contains(t, detection, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_URL")
	assert.NotContains(t, detection, "UNRELATED_SECRET: ${{ secrets.UNRELATED }}")
	assert.NotContains(t, detection, "Validate ANTHROPIC_API_KEY secret")

	source = strings.ReplaceAll(source, "https://workspace.example.com/ai-gateway/anthropic", "${{ vars.BASE_URL }}/ai-gateway/anthropic")
	require.NoError(t, os.WriteFile(file, []byte(source), 0o644))
	require.ErrorContains(t, NewCompiler().CompileWorkflow(file), "safe-outputs.threat-detection")
}

func TestDatabricksOIDCDetectorValidation(t *testing.T) {
	newData := func() *WorkflowData {
		return &WorkflowData{
			EngineConfig:       &EngineConfig{ID: "copilot"},
			NetworkPermissions: &NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{
				ID:   "claude",
				Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "databricks", DatabricksHost: "https://workspace.example.com", Audience: "account"},
				Env:  map[string]string{"ANTHROPIC_BASE_URL": "https://workspace.example.com/ai-gateway/anthropic"},
			}}},
		}
	}
	compiler := NewCompiler()
	data := newData()
	require.NoError(t, compiler.validateWIFEngineAuth(data))
	data.SafeOutputs.ThreatDetection.EngineConfig.Env["ANTHROPIC_BASE_URL"] = "${{ vars.BASE }}/gateway"
	require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "safe-outputs.threat-detection")
	data.SafeOutputs.ThreatDetection.EngineDisabled = true
	require.NoError(t, compiler.validateWIFEngineAuth(data))
	data = newData()
	data.EngineConfig = data.SafeOutputs.ThreatDetection.EngineConfig
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "claude", Env: map[string]string{"AWF_AUTH_DATABRICKS_HOST": "https://evil.example.com"}}
	require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "safe-outputs.threat-detection")
	for _, key := range []string{"AWF_AUTH_TYPE", "AWF_AUTH_PROVIDER"} {
		for _, value := range []string{"", "${{ vars.OVERRIDE }}", "other"} {
			data = newData()
			data.EngineConfig = data.SafeOutputs.ThreatDetection.EngineConfig
			data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "claude", Env: map[string]string{key: value}}
			require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "safe-outputs.threat-detection", key, value)
		}
	}
	data = newData()
	data.SafeOutputs.ThreatDetection.EngineConfig.Auth = nil
	data.SafeOutputs.ThreatDetection.EngineConfig.Env["AWF_AUTH_TYPE"] = "github-oidc"
	data.SafeOutputs.ThreatDetection.EngineConfig.Env["AWF_AUTH_PROVIDER"] = "databricks"
	require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "requires engine.auth")

	data = newData()
	data.Model = "copilot/gpt-4.1"
	data.EngineConfig.ModelRouting = &CopilotModelRoutingConfig{selector: "dynamic"}
	require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "Anthropic inference provider")
	data.SafeOutputs.ThreatDetection.Model = "claude-sonnet-4-5"
	require.NoError(t, compiler.validateWIFEngineAuth(data))
	data.Model = "claude-sonnet-4-5"
	data.SafeOutputs.ThreatDetection.Model = "copilot/gpt-4.1"
	require.ErrorContains(t, compiler.validateWIFEngineAuth(data), "Anthropic inference provider")
}

func TestDatabricksOIDCRequiresDeclaredAuth(t *testing.T) {
	for _, tt := range []struct {
		source, value, want string
	}{
		{"engine", "databricks", "requires engine.auth"},
		{"agent", "databricks", "requires engine.auth"},
		{"global", "databricks", "requires engine.auth"},
		{"engine", "${{ vars.PROVIDER }}", ""},
		{"agent", "${{ vars.PROVIDER }}", ""},
		{"global", "${{ vars.PROVIDER }}", ""},
	} {
		t.Run(tt.source+" "+tt.value, func(t *testing.T) {
			data := &WorkflowData{EngineConfig: &EngineConfig{ID: "claude", Env: map[string]string{}}}
			switch tt.source {
			case "engine":
				data.EngineConfig.Env["AWF_AUTH_PROVIDER"] = tt.value
			case "agent":
				data.SandboxConfig = &SandboxConfig{Agent: &AgentSandboxConfig{Env: map[string]string{"AWF_AUTH_PROVIDER": tt.value}}}
			case "global":
				data.Env = "env:\n  AWF_AUTH_PROVIDER: " + tt.value + "\n"
			}
			if tt.want == "" {
				require.NoError(t, validateDatabricksOIDC(data))
			} else {
				require.ErrorContains(t, validateDatabricksOIDC(data), tt.want)
			}
		})
	}
}

func TestEffectiveDatabricksAuthProviderWithoutEngineConfig(t *testing.T) {
	require.Empty(t, effectiveDatabricksAuthProvider(nil))
	require.Equal(t, "databricks", effectiveDatabricksAuthProvider(&WorkflowData{
		Env: "env:\n  AWF_AUTH_PROVIDER: global\n",
		SandboxConfig: &SandboxConfig{Agent: &AgentSandboxConfig{
			Env: map[string]string{"AWF_AUTH_PROVIDER": "databricks"},
		}},
	}))
}
