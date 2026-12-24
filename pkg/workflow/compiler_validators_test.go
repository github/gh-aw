//go:build !integration

package workflow

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateGitHubCLIProxyVersion(t *testing.T) {
	workflowData := &WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{"mode": "gh-proxy"},
		}),
	}
	require.NoError(t, validateGitHubCLIProxyVersion(workflowData))

	workflowData.Network = NetworkPermissions{
		Firewall: &FirewallConfig{Enabled: true},
	}
	require.NoError(t, validateGitHubCLIProxyVersion(workflowData))

	workflowData.Network.Firewall.Version = "v0.28.12"
	err := validateGitHubCLIProxyVersion(workflowData)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tools.github.mode: gh-proxy requires AWF v0.28.13 or newer")
	assert.Contains(t, err.Error(), "gh issue list or gh pr list")

	workflowData.Network.Firewall.Version = "v0.28.13"
	require.NoError(t, validateGitHubCLIProxyVersion(workflowData))
}

func TestBuildAWFExcludeEnvVersionError(t *testing.T) {
	tests := []struct {
		name           string
		subject        string
		credentials    string
		firewallConfig *FirewallConfig
		want           string
	}{
		{
			name:        "HTTP MCP OIDC with default version",
			subject:     "mcp-servers.<name>.auth.type: github-oidc",
			credentials: "Actions OIDC credentials",
			want:        "mcp-servers.<name>.auth.type: github-oidc requires AWF v0.25.3 or newer to keep Actions OIDC credentials out of the agent container.\n\nThe effective AWF version is " + string(constants.DefaultFirewallVersion) + ". Set firewall.version to v0.25.3 or newer",
		},
		{
			name:           "Codex with empty firewall version uses default",
			subject:        "codex with the GitHub provider",
			credentials:    "GitHub credentials",
			firewallConfig: &FirewallConfig{},
			want:           "codex with the GitHub provider requires AWF v0.25.3 or newer to keep GitHub credentials out of the agent container.\n\nThe effective AWF version is " + string(constants.DefaultFirewallVersion) + ". Set firewall.version to v0.25.3 or newer",
		},
		{
			name:           "Codex with explicit version",
			subject:        "codex with the GitHub provider",
			credentials:    "GitHub credentials",
			firewallConfig: &FirewallConfig{Version: "v0.25.2"},
			want:           "codex with the GitHub provider requires AWF v0.25.3 or newer to keep GitHub credentials out of the agent container.\n\nThe effective AWF version is v0.25.2. Set firewall.version to v0.25.3 or newer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildAWFExcludeEnvVersionError(tt.subject, tt.credentials, tt.firewallConfig)
			require.EqualError(t, got, tt.want)
		})
	}
}

// TestValidateExpressions tests expression safety and runtime-import validation.
func TestValidateExpressions(t *testing.T) {
	tests := []struct {
		name          string
		markdown      string
		shouldError   bool
		errorContains string
	}{
		{
			name:        "no expressions",
			markdown:    "# Hello\n\nNo expressions here.",
			shouldError: false,
		},
		{
			name:        "safe expression",
			markdown:    "# Hello\n\n${{ github.event.issue.number }}",
			shouldError: false,
		},
		{
			name:          "unsafe expression in markdown",
			markdown:      "# Hello\n\n${{ github.event.issue.body }}",
			shouldError:   true,
			errorContains: "invalid expressions found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "expr-test")
			markdownPath := filepath.Join(tmpDir, "test.md")

			compiler := NewCompiler()
			workflowData := &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: tt.markdown},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			err := validateExpressions(&compiler.workflowReads, &compiler.report, compiler.effectiveStrictMode(), compiler.workflowStrict(workflowData.WorkflowPolicy), workflowData, markdownPath)
			if tt.shouldError {
				require.Error(t, err, "Expected validateExpressions to return an error")
				if tt.errorContains != "" {
					require.ErrorContains(t, err, tt.errorContains, "Error should contain expected message")
				}
			} else {
				assert.NoError(t, err, "validateExpressions should not return an error")
			}
		})
	}
}

// TestValidateFeatureConfig tests feature flag and action-mode validation.
func TestValidateFeatureConfig(t *testing.T) {
	tests := []struct {
		name          string
		features      map[string]any
		shouldError   bool
		errorContains string
	}{
		{
			name:        "no features",
			features:    nil,
			shouldError: false,
		},
		{
			name: "valid action-mode dev",
			features: map[string]any{
				"action-mode": "dev",
			},
			shouldError: false,
		},
		{
			name: "valid action-mode release",
			features: map[string]any{
				"action-mode": "release",
			},
			shouldError: false,
		},
		{
			name: "invalid action-mode",
			features: map[string]any{
				"action-mode": "invalid-mode",
			},
			shouldError:   true,
			errorContains: "invalid action-mode feature flag",
		},
		{
			name: "empty action-mode is ignored",
			features: map[string]any{
				"action-mode": "",
			},
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "feature-test")
			markdownPath := filepath.Join(tmpDir, "test.md")

			compiler := NewCompiler()
			workflowData := &WorkflowData{
				DisplayName:    "Test",
				Prompt:         PromptConfig{MarkdownContent: "# Test"},
				Engine:         &EngineConfig{ID: "copilot"},
				WorkflowPolicy: workflowpolicy.Resolved{Features: tt.features},
			}

			before := compiler.GetActionMode()
			mode, err := compiler.standaloneSteps().validateFeatureConfig(workflowData, markdownPath)
			assert.Nil(t, compiler.repoConfig, "checking dry-run features should not load repository strictness")
			assert.NoError(t, compiler.repoConfigErr)
			assert.Equal(t, before, compiler.GetActionMode(), "validation must not change the host mode")
			if tt.shouldError {
				assert.Empty(t, mode)
				require.Error(t, err, "Expected validateFeatureConfig to return an error")
				if tt.errorContains != "" {
					require.ErrorContains(t, err, tt.errorContains, "Error should contain expected message")
				}
			} else {
				require.NoError(t, err)
				value, _ := tt.features["action-mode"].(string)
				assert.Equal(t, ActionMode(value), mode)
			}
		})
	}
}

func TestCodexDaybreakBlueAWFVersionWarning(t *testing.T) {
	t.Setenv("GH_AW_FEATURES", "")
	tests := []struct {
		name        string
		version     string
		apiProxy    string
		provider    LLMProvider
		enabled     bool
		wantWarning bool
	}{
		{name: "default AWF pin", enabled: true},
		{name: "unsupported AWF pin", version: "v0.29.29", enabled: true, wantWarning: true},
		{name: "unsupported API proxy override", version: "v0.29.30", apiProxy: "ghcr.io/example/api-proxy:v0.29.29", enabled: true, wantWarning: true},
		{name: "newer AWF pin", version: "v0.29.30", enabled: true},
		{name: "feature disabled", enabled: false},
		{name: "GitHub inference", provider: LLMProviderGitHub, enabled: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			features := map[string]any{}
			if tt.enabled {
				features["codex-daybreak-blue"] = true
			}
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: "codex", LLMProvider: tt.provider, Features: features},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: tt.version}},
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Images: map[string]string{}}},
			}
			if tt.apiProxy != "" {
				data.Sandbox.Agent.Images[awfImageRoleAPIProxy] = tt.apiProxy
			}

			compiler := NewCompiler()
			_, err := compiler.standaloneSteps().validateFeatureConfig(data, "test.md")
			require.NoError(t, err)
			if tt.wantWarning {
				assert.Equal(t, 1, compiler.BatchReport().WarningCount)
			} else {
				assert.Zero(t, compiler.BatchReport().WarningCount)
			}
		})
	}
}

func TestEmitExperimentalFeatureWarningsGHAWDetection(t *testing.T) {
	tests := []struct {
		name            string
		features        map[string]any
		envFeatures     string
		expectedEnabled bool
	}{
		{
			name:            "explicitly enabled",
			expectedEnabled: true,
			features: map[string]any{
				"gh-aw-detection": true,
			},
		},
		{
			name:            "explicitly disabled",
			expectedEnabled: true,
			features: map[string]any{
				"gh-aw-detection": false,
			},
		},
		{
			name:            "enabled by default",
			expectedEnabled: true,
		},
		{
			name:            "enabled through environment",
			envFeatures:     "gh-aw-detection",
			expectedEnabled: true,
		},
		{
			name:            "frontmatter overrides environment",
			expectedEnabled: true,
			features: map[string]any{
				"gh-aw-detection": false,
			},
			envFeatures: "gh-aw-detection",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GH_AW_FEATURES", tt.envFeatures)
			workflowData := &WorkflowData{
				WorkflowPolicy: workflowpolicy.Resolved{Features: tt.features},
			}
			assert.Equal(t, tt.expectedEnabled, isFeatureEnabled(constants.GHAWDetectionFeatureFlag, workflowData.WorkflowPolicy.Features))

			for _, batchMode := range []bool{false, true} {
				compiler := NewFileCompiler(CompilerOptions{BatchMode: batchMode})
				var output bytes.Buffer
				emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, workflowData, &output)

				assert.Empty(t, output.String(), "batch mode: %t", batchMode)
				assert.Zero(t, compiler.BatchReport().WarningCount, "batch mode: %t", batchMode)
				assert.Zero(t, compiler.BatchReport().ExperimentalWarnings, "batch mode: %t", batchMode)
				assert.Empty(t, compiler.BatchReport().FeatureUsage, "batch mode: %t", batchMode)
			}
		})
	}
}

func TestEmitGeneralToolWarningsCloudHypervisorDoesNotWarn(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				Runtime: AgentRuntimeCloudHypervisor,
			},
		},
	}

	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	t.Cleanup(func() {
		os.Stderr = oldStderr
		_ = r.Close()
	})

	compiler.standaloneSteps().emitGeneralToolWarnings(compiler.engineBinding, workflowData, "test.md")

	require.NoError(t, w.Close())
	os.Stderr = oldStderr

	var buf bytes.Buffer
	_, err = io.Copy(&buf, r)
	require.NoError(t, err)
	stderrOutput := buf.String()

	assert.NotContains(t, stderrOutput, "sandbox.agent.runtime: cloud-hypervisor")
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

func TestEmitGeneralToolWarningsIgnoredFilesystemAllowWrite(t *testing.T) {
	tests := []struct {
		name          string
		runtime       AgentRuntime
		expectWarning bool
	}{
		{name: "docker runtime warns", runtime: AgentRuntimeDocker, expectWarning: true},
		{name: "default runtime warns", runtime: "", expectWarning: true},
		{name: "cloud-hypervisor runtime does not warn", runtime: AgentRuntimeCloudHypervisor, expectWarning: false},
	}

	const expectedMessage = "sandbox.agent.config.filesystem.allow-write is ignored for this runtime"

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			workflowData := &WorkflowData{
				Redirect: "owner/repo/workflows/new-location.md@main",
				Sandbox: SandboxConfig{
					Agent: &AgentSandboxConfig{
						Runtime: tt.runtime,
						Config: &SandboxRuntimeConfig{
							Filesystem: &SRTFilesystemConfig{AllowWrite: []string{"/tmp/gh-aw/agent"}},
						},
					},
				},
			}

			stderrOutput := testutil.CaptureStderr(t, func() {
				compiler.standaloneSteps().emitGeneralToolWarnings(compiler.engineBinding, workflowData, "test.md")
			})
			assert.Contains(t, stderrOutput, "workflow redirect configured: updates move to "+workflowData.Redirect)
			assert.Empty(t, compiler.BatchReport().Diagnostics)
			if tt.expectWarning {
				assert.Equal(t, 1, strings.Count(stderrOutput, expectedMessage))
				assert.Equal(t, 1, compiler.BatchReport().WarningCount)
			} else {
				assert.NotContains(t, stderrOutput, expectedMessage)
				assert.Zero(t, compiler.BatchReport().WarningCount)
			}

			reader, writer := io.Pipe()
			require.NoError(t, reader.Close())
			defer writer.Close()
			failing := NewCompiler(WithDiagnosticSink(writer))
			failing.standaloneSteps().emitGeneralToolWarnings(failing.engineBinding, workflowData, "test.md")
			assert.Equal(t, compiler.BatchReport().WarningCount, failing.BatchReport().WarningCount)
		})
	}
}

// TestValidatePermissions tests permission parsing and MCP tool constraint validation.
func TestValidatePermissions(t *testing.T) {
	tests := []struct {
		name            string
		workflowData    *WorkflowData
		strictMode      bool
		shouldError     bool
		errorContains   string
		wantPermissions bool // whether the returned *Permissions should be non-nil
	}{
		{
			name: "no permissions returns empty Permissions",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: nil,
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "valid permissions parses successfully",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewContentsRead(),
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "engine auth github-oidc requires id-token write",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Permissions: tokenperms.NewContentsRead(),
				Engine: &EngineConfig{
					ID: "copilot",
					Auth: &EngineAuthConfig{
						Type: "github-oidc",
					},
				},
			},
			shouldError:     true,
			errorContains:   "engine.auth.type: github-oidc requires permissions.id-token: write",
			wantPermissions: false,
		},
		{
			name: "engine auth github-oidc with id-token write succeeds",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionIdToken: PermissionWrite}),
				Engine: &EngineConfig{
					ID: "copilot",
					Auth: &EngineAuthConfig{
						Type: "github-oidc",
					},
				},
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "observability otlp github-app requires id-token write",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewContentsRead(),
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					GitHubApp: &observability.GitHubAppAuth{},
				},
			},
			shouldError:     true,
			errorContains:   "observability.otlp.github-app requires permissions.id-token: write",
			wantPermissions: false,
		},
		{
			name: "observability otlp github-app with id-token write succeeds",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionIdToken: PermissionWrite}),
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					GitHubApp: &observability.GitHubAppAuth{},
				},
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "http mcp github-oidc requires id-token write",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewContentsRead(),
				Tools: NewTools(map[string]any{
					"oidc-server": map[string]any{
						"type": "http",
						"url":  "https://my-server.example.com/mcp",
						"auth": map[string]any{
							"type": "github-oidc",
						},
					},
				}),
			},
			shouldError:     true,
			errorContains:   "mcp-servers.<name>.auth.type: github-oidc requires permissions.id-token: write",
			wantPermissions: false,
		},
		{
			name: "http mcp github-oidc with id-token write succeeds",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionIdToken: PermissionWrite}),
				Tools: NewTools(map[string]any{
					"oidc-server": map[string]any{
						"type": "http",
						"url":  "https://my-server.example.com/mcp",
						"auth": map[string]any{
							"type":     "github-oidc",
							"audience": "https://my-server.example.com",
						},
					},
				}),
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "http mcp github-oidc with legacy AWF version is rejected",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionIdToken: PermissionWrite}),
				Tools: NewTools(map[string]any{
					"oidc-server": map[string]any{
						"type": "http",
						"url":  "https://my-server.example.com/mcp",
						"auth": map[string]any{
							"type": "github-oidc",
						},
					},
				}),
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled: true,
						Version: "v0.25.2", // older than AWFExcludeEnvMinVersion (v0.25.3)
					},
				},
			},
			shouldError:     true,
			errorContains:   "mcp-servers.<name>.auth.type: github-oidc requires AWF v0.25.3 or newer",
			wantPermissions: false,
		},
		{
			name: "http mcp github-oidc with minimum required AWF version succeeds",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionIdToken: PermissionWrite}),
				Tools: NewTools(map[string]any{
					"oidc-server": map[string]any{
						"type": "http",
						"url":  "https://my-server.example.com/mcp",
						"auth": map[string]any{
							"type": "github-oidc",
						},
					},
				}),
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled: true,
						Version: "v0.25.3", // exactly AWFExcludeEnvMinVersion
					},
				},
			},
			shouldError:     false,
			wantPermissions: true,
		},
		{
			name: "observability otlp GitHub App credentials do not require id-token write",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Permissions: tokenperms.NewContentsRead(),
				Observability: observability.Resolved{
					State: observability.StateConfigured,
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			shouldError:     false,
			wantPermissions: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "perms-test")
			markdownPath := filepath.Join(tmpDir, "test.md")

			compiler := newJobBuilderCompiler()
			compiler.settings.strictMode = tt.strictMode

			perms, err := compiler.validatePermissions(tt.workflowData, markdownPath)
			if tt.shouldError {
				require.Error(t, err, "Expected validatePermissions to return an error")
				if tt.errorContains != "" {
					require.ErrorContains(t, err, tt.errorContains, "Error should contain expected message")
				}
			} else {
				require.NoError(t, err, "validatePermissions should not return an error")
				if tt.wantPermissions {
					assert.NotNil(t, perms, "validatePermissions should return a non-nil *Permissions")
				}
			}
		})
	}
}

// TestValidateToolConfiguration tests safe-outputs, GitHub tools, and dispatch validation.
func TestValidateToolConfiguration(t *testing.T) {
	tests := []struct {
		name          string
		workflowData  *WorkflowData
		permissions   string // raw permissions YAML to parse
		shouldError   bool
		errorContains string
	}{
		{
			name: "minimal workflow passes",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
			},
			permissions: "",
			shouldError: false,
		},
		{
			name: "agentic-workflows tool requires actions read permission",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Tools: NewTools(map[string]any{
					"agentic-workflows": map[string]any{},
				}),
				Permissions: nil,
			},
			permissions:   "",
			shouldError:   true,
			errorContains: "Missing required permission for agentic-workflows tool",
		},
		{
			name: "agentic-workflows tool with actions read succeeds",
			workflowData: &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: "# Test"},
				Engine:      &EngineConfig{ID: "copilot"},
				Tools: NewTools(map[string]any{
					"agentic-workflows": map[string]any{},
				}),
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionActions: PermissionRead}),
			},
			permissions: "permissions:\n  actions: read\n",
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "tool-test")
			markdownPath := filepath.Join(tmpDir, "test.md")

			compiler := NewCompiler()
			parsedPermissions := tokenperms.NewParser(tt.permissions).ToPermissions()

			err := compiler.standaloneSteps().validateToolConfiguration(compiler.engineBinding, tt.workflowData, markdownPath, parsedPermissions)
			if tt.shouldError {
				require.Error(t, err, "Expected validateToolConfiguration to return an error")
				if tt.errorContains != "" {
					require.ErrorContains(t, err, tt.errorContains, "Error should contain expected message")
				}
			} else {
				assert.NoError(t, err, "validateToolConfiguration should not return an error")
			}
		})
	}
}

func TestValidatePermissions_RejectsProgrammaticScopeTypo(t *testing.T) {
	data := &WorkflowData{Permissions: tokenperms.NewContentsRead()}
	data.Permissions.Set(PermissionScope("contnts"), PermissionRead)

	_, err := newJobBuilderCompiler().validatePermissions(data, filepath.Join(t.TempDir(), "test.md"))
	require.ErrorContains(t, err, `unknown permission scope "contnts"`)
	require.ErrorContains(t, err, "Did you mean: contents")
}

func TestValidatePermissions_EmitsCopilotRequestsTipOncePerCompiler(t *testing.T) {
	tmpDir := testutil.TempDir(t, "perms-tip-once-test")
	markdownPath := filepath.Join(tmpDir, "test.md")

	workflowData := &WorkflowData{
		DisplayName: "Test",
		Permissions: tokenperms.NewContentsRead(),
		Engine: &EngineConfig{
			ID: "copilot",
		},
	}

	compiler := newJobBuilderCompiler()

	stderr := testutil.CaptureStderr(t, func() {
		_, err := compiler.validatePermissions(workflowData, markdownPath)
		require.NoError(t, err)
		_, err = compiler.validatePermissions(workflowData, markdownPath)
		require.NoError(t, err)
		compiler.settings.report.ResetWarningCount()
		_, err = compiler.validatePermissions(workflowData, filepath.Join(tmpDir, "another.md"))
		require.NoError(t, err)
	})

	const tipText = "Tip: set permissions.copilot-requests: write to use GitHub Actions token-based inference"
	assert.Equal(t, 1, strings.Count(stderr, tipText), "copilot-requests tip should be emitted only once across workflows")
	assert.Contains(t, stderr, "To suppress this tip when using a PAT, set permissions.copilot-requests: none")

	stderr = testutil.CaptureStderr(t, func() {
		_, err := newJobBuilderCompiler().validatePermissions(workflowData, markdownPath)
		require.NoError(t, err)
	})
	assert.Equal(t, 1, strings.Count(stderr, tipText), "a new compiler should emit the tip again")
}

func TestValidatePermissions_BatchCollectsCopilotRequestsTip(t *testing.T) {
	workflowData := &WorkflowData{
		Permissions: tokenperms.NewContentsRead(),
		Engine:      &EngineConfig{ID: "copilot"},
	}
	compiler := NewFileCompiler(CompilerOptions{BatchMode: true, Quiet: true})

	stderr := testutil.CaptureStderr(t, func() {
		for _, path := range []string{"first.md", "second.md"} {
			_, err := compiler.standaloneSteps().validatePermissions(workflowData, path)
			require.NoError(t, err)
		}
	})

	assert.Empty(t, stderr)
	assert.True(t, compiler.BatchReport().CopilotTipNeeded)
}

func TestValidatePermissions_QuietSuppressesCopilotRequestsTip(t *testing.T) {
	workflowData := &WorkflowData{
		DisplayName: "Test",
		Permissions: tokenperms.NewContentsRead(),
		Engine: &EngineConfig{
			ID: "copilot",
		},
	}
	compiler := withTestJobs(NewFileCompiler(CompilerOptions{Quiet: true}))

	stderr := testutil.CaptureStderr(t, func() {
		_, err := compiler.validatePermissions(workflowData, "test.md")
		require.NoError(t, err)
	})

	assert.NotContains(t, stderr, "Tip: set permissions.copilot-requests: write")
}

func TestEmitGeneralToolWarnings_PiDoesNotFallbackToCopilot(t *testing.T) {
	tests := []struct {
		name string
		data *WorkflowData
	}{
		{
			name: "Pi without Copilot authentication",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "pi"},
				Permissions: tokenperms.NewContentsRead(),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
		},
		{
			name: "does not warn with copilot requests permission",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "pi"},
				Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionCopilotRequests: PermissionWrite}),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
		},
		{
			name: "Pi with token configured only on main engine",
			data: &WorkflowData{
				Engine: &EngineConfig{
					ID: "pi",
					Env: map[string]string{
						"COPILOT_GITHUB_TOKEN": "${{ secrets.DETECTION_COPILOT_TOKEN }}",
					},
				},
				Permissions: tokenperms.NewContentsRead(),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
		},
		{
			name: "does not warn with explicit detection Copilot token",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "pi"},
				Permissions: tokenperms.NewContentsRead(),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							ID: "copilot",
							Env: map[string]string{
								"COPILOT_GITHUB_TOKEN": "${{ secrets.DETECTION_COPILOT_TOKEN }}",
							},
						},
					},
				},
			},
		},
		{
			name: "does not warn with Copilot BYOK credentials",
			data: &WorkflowData{
				Engine: &EngineConfig{
					ID: "pi",
				},
				Permissions: tokenperms.NewContentsRead(),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							Env: map[string]string{
								constants.CopilotProviderBaseURL:     "https://provider.example.com/v1",
								constants.CopilotProviderAPIKey:      "${{ secrets.PROVIDER_API_KEY }}",
								constants.CopilotProviderBearerToken: "",
							},
						},
					},
				},
			},
		},
		{
			name: "does not warn when threat detection is disabled",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "pi"},
				Permissions: tokenperms.NewContentsRead(),
			},
		},
		{
			name: "does not warn for a non-Copilot detection override",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "pi"},
				Permissions: tokenperms.NewContentsRead(),
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{ID: "codex"},
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.data.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": false}
			compiler := NewCompiler()
			stderr := testutil.CaptureStderr(t, func() {
				compiler.standaloneSteps().emitGeneralToolWarnings(compiler.engineBinding, tt.data, "test.md")
			})

			const warning = "Threat detection for engine: pi runs on the GitHub Copilot CLI."
			assert.NotContains(t, stderr, warning)
			assert.Zero(t, compiler.BatchReport().WarningCount)
		})
	}
}

func TestShouldEmitCopilotRequestsEnableTip(t *testing.T) {
	tests := []struct {
		name     string
		engine   *EngineConfig
		perms    *Permissions
		expected bool
	}{
		{
			name:     "nil engine",
			engine:   nil,
			perms:    tokenperms.New(),
			expected: false,
		},
		{
			name:     "non copilot engine",
			engine:   &EngineConfig{ID: "claude"},
			perms:    tokenperms.New(),
			expected: false,
		},
		{
			name:     "copilot engine without permission emits tip",
			engine:   &EngineConfig{ID: "copilot"},
			perms:    tokenperms.NewContentsRead(),
			expected: true,
		},
		{
			name:   "copilot engine with permission suppresses tip",
			engine: &EngineConfig{ID: "copilot"},
			perms: func() *Permissions {
				p := tokenperms.NewContentsRead()
				p.Set(PermissionCopilotRequests, PermissionWrite)
				return p
			}(),
			expected: false,
		},
		{
			name:   "explicit none suppresses tip",
			engine: &EngineConfig{ID: "copilot"},
			perms: func() *Permissions {
				p := tokenperms.NewContentsRead()
				p.Set(PermissionCopilotRequests, PermissionNone)
				return p
			}(),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldEmitCopilotRequestsEnableTip(tt.engine, tt.perms)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestValidateToolConfiguration_DoesNotWarnForDisabledSandbox(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tool-warning-test")
	markdownPath := filepath.Join(tmpDir, "test.md")

	compiler := NewFileCompiler(CompilerOptions{StrictMode: false})

	workflowData := &WorkflowData{
		DisplayName:    "Test",
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"dangerously-disable-sandbox-agent": true}},
		Sandbox:        SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	initialWarnings := compiler.BatchReport().WarningCount
	var validateErr error
	stderr := testutil.CaptureStderr(t, func() {
		validateErr = compiler.standaloneSteps().validateToolConfiguration(compiler.engineBinding, workflowData, markdownPath, &Permissions{})
	})

	require.Error(t, validateErr)
	require.ErrorContains(t, validateErr, "threat detection requires sandbox.agent")
	assert.NotContains(t, stderr, "sandbox.agent: false")
	assert.Equal(t, initialWarnings, compiler.BatchReport().WarningCount)

	samples := NewFileCompiler(CompilerOptions{UseSamples: true})
	build := samples.standaloneSteps()
	effective, err := bindWorkflow(build, workflowData, markdownPath, policyBinding)
	require.NoError(t, err)
	require.NoError(t, build.validateToolConfiguration(samples.engineBinding, effective, markdownPath, &Permissions{}))
	require.NotNil(t, workflowData.SafeOutputs.ThreatDetection)
}

// TestWarnPromptTmpPaths tests the /tmp path heuristic used by the compiler.
func TestWarnPromptTmpPaths(t *testing.T) {
	tests := []struct {
		name          string
		content       string
		expectWarning bool
	}{
		{
			name:          "no tmp reference",
			content:       "# Workflow\n\nDo some work.",
			expectWarning: false,
		},
		{
			name:          "correct path /tmp/gh-aw/agent/ only",
			content:       "Store output in /tmp/gh-aw/agent/result.txt",
			expectWarning: false,
		},
		{
			name:          "correct path /tmp/gh-aw/agent/ subdirectory",
			content:       "Write to /tmp/gh-aw/agent/logs/output.log for later inspection.",
			expectWarning: false,
		},
		{
			name:          "bare /tmp/ reference",
			content:       "Save the file to /tmp/myfile.txt",
			expectWarning: true,
		},
		{
			name:          "/tmp/gh-aw/ subpath is safe",
			content:       "Write your output to /tmp/gh-aw/result.json",
			expectWarning: false,
		},
		{
			name:          "/tmp/ root only",
			content:       "Use /tmp/ for temporary storage.",
			expectWarning: true,
		},
		{
			name:          "mix of correct and raw /tmp/ reference",
			content:       "Prefer /tmp/gh-aw/agent/ but avoid plain /tmp/foo paths.",
			expectWarning: true,
		},
		{
			name:          "cache-memory path is safe",
			content:       "Read state from /tmp/gh-aw/cache-memory/my-workflow/state.json",
			expectWarning: false,
		},
		{
			name:          "named cache-memory path is safe",
			content:       "Use /tmp/gh-aw/cache-memory-focus-areas/ for storage.",
			expectWarning: false,
		},
		{
			name:          "repo-memory path is safe",
			content:       "Access shared memory at /tmp/gh-aw/repo-memory/default/metrics.json",
			expectWarning: false,
		},
		{
			name:          "comment-memory path is safe",
			content:       "Append haiku to /tmp/gh-aw/comment-memory/notes.md",
			expectWarning: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := warnPromptTmpPaths(tt.content)
			if tt.expectWarning {
				assert.NotEmpty(t, msg, "expected a warning message")
				assert.Contains(t, msg, "/tmp/gh-aw/agent/", "warning should suggest /tmp/gh-aw/agent/")
			} else {
				assert.Empty(t, msg, "expected no warning message")
			}
		})
	}
}

// TestValidatePromptTmpPaths tests that validatePromptTmpPaths increments the
// warning counter and emits a message when the markdown body has problematic /tmp paths.
func TestValidatePromptTmpPaths(t *testing.T) {
	tests := []struct {
		name       string
		markdown   string
		expectWarn bool
	}{
		{
			name:       "no tmp reference â€” no warning",
			markdown:   "# Hello\n\nDo some work.",
			expectWarn: false,
		},
		{
			name:       "correct /tmp/gh-aw/agent/ â€” no warning",
			markdown:   "Store results in /tmp/gh-aw/agent/output.txt",
			expectWarn: false,
		},
		{
			name:       "bare /tmp/ reference â€” warning",
			markdown:   "Save artifacts to /tmp/data.json",
			expectWarn: true,
		},
		{
			name:       "/tmp/gh-aw/ subpath â€” no warning",
			markdown:   "Write summary to /tmp/gh-aw/summary.txt",
			expectWarn: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "tmp-path-test")
			markdownPath := filepath.Join(tmpDir, "workflow.md")

			compiler := NewCompiler()
			workflowData := &WorkflowData{
				DisplayName: "Test",
				Prompt:      PromptConfig{MarkdownContent: tt.markdown},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			before := compiler.BatchReport().WarningCount
			validatePromptTmpPaths(&compiler.report, workflowData.Prompt.MarkdownContent, markdownPath)
			after := compiler.BatchReport().WarningCount

			if tt.expectWarn {
				assert.Greater(t, after, before, "warning count should have increased")
			} else {
				assert.Equal(t, before, after, "warning count should not have changed")
			}
		})
	}
}
