//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetMCPCLIExcludeFromAgentConfig(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{AddComments: &AddCommentsConfig{}}
	mcpScripts := MCPScriptsConfig{
		Tools: map[string]*MCPScriptToolConfig{
			"hello": {Name: "hello", Script: "return 'ok';"},
		},
	}
	enclaveConfig := enclaves.Config{Entries: []*EnclaveConfig{{Script: &ScriptEnclaveConfig{}}}}
	customTools := map[string]any{
		"custom": map[string]any{"type": "http", "url": "http://localhost:8080"},
	}
	proxied := NewTools(customTools)
	proxied.CLIProxy = true
	infra := []string{constants.MCPScriptsMCPServerID.String(), constants.SafeOutputsMCPServerID.String()}

	tests := []struct {
		name     string
		data     *WorkflowData
		expected []string
	}{
		{name: "nil workflow"},
		{name: "empty workflow", data: &WorkflowData{}},
		{
			name: "agy no infrastructure",
			data: &WorkflowData{Engine: &EngineConfig{ID: string(constants.AgyEngine)}, Tools: &Tools{CLIProxy: false}},
		},
		{
			name: "agy empty infrastructure",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: string(constants.AgyEngine)}, Tools: &Tools{CLIProxy: false},
				SafeOutputs: &SafeOutputsConfig{},
			},
		},
		{
			name: "agy safeoutputs only",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: string(constants.AgyEngine)}, Tools: &Tools{CLIProxy: false},
				SafeOutputs: safeOutputs,
			},
		},
		{
			name: "agy mcpscripts only",
			data: &WorkflowData{
				Engine:     &EngineConfig{ID: string(constants.AgyEngine)},
				Tools:      &Tools{CLIProxy: false},
				MCPScripts: mcpScripts,
			},
		},
		{
			name: "agy both infrastructure servers",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.AgyEngine)},
				Tools:       &Tools{CLIProxy: false},
				SafeOutputs: safeOutputs,
				MCPScripts:  mcpScripts,
			},
		},
		{
			name: "agy nil parsed tools keeps native infrastructure",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.AgyEngine)},
				SafeOutputs: safeOutputs,
				MCPScripts:  mcpScripts,
			},
		},
		{
			name: "agy preserves enclave and custom without infrastructure",
			data: &WorkflowData{
				Engine:   &EngineConfig{ID: string(constants.AgyEngine)},
				Tools:    NewTools(customTools),
				Enclaves: enclaveConfig,
			},
		},
		{
			name: "agy preserves enclave and custom with infrastructure",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.AgyEngine)},
				Tools:       NewTools(customTools),
				Enclaves:    enclaveConfig,
				MCPScripts:  mcpScripts,
				SafeOutputs: safeOutputs,
			},
		},
		{
			name: "agy explicit cli proxy excludes all mounted servers",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.AgyEngine)},
				Tools:       proxied,
				Enclaves:    enclaveConfig,
				MCPScripts:  mcpScripts,
				SafeOutputs: safeOutputs,
			},
			expected: []string{enclaveMCPServerName, "custom", constants.MCPScriptsMCPServerID.String(), constants.SafeOutputsMCPServerID.String()},
		},
		{
			name: "LSP MCP is included in explicit CLI proxy selection",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: string(constants.CopilotEngine)},
				Tools: &Tools{CLIProxy: true, LSP: lsp.Resolved{MCPExtensions: map[string]string{
					".ts": "typescript",
				}}},
			},
			expected: []string{lspMCPServerName},
		},
		{
			name: "other engine without cli proxy keeps infrastructure",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.ClaudeEngine)},
				Tools:       &Tools{CLIProxy: false},
				Enclaves:    enclaveConfig,
				MCPScripts:  mcpScripts,
				SafeOutputs: safeOutputs,
			},
		},
		{
			name: "other engine explicit cli proxy excludes all mounted servers",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.ClaudeEngine)},
				Tools:       proxied,
				Enclaves:    enclaveConfig,
				MCPScripts:  mcpScripts,
				SafeOutputs: safeOutputs,
			},
			expected: []string{enclaveMCPServerName, "custom", constants.MCPScriptsMCPServerID.String(), constants.SafeOutputsMCPServerID.String()},
		},
		{
			name: "nil engine keeps infrastructure without cli proxy",
			data: &WorkflowData{Tools: &Tools{CLIProxy: false}, SafeOutputs: safeOutputs, MCPScripts: mcpScripts},
		},
		{
			name: "engine ID alone does not exclude infrastructure",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.AgyEngine)},
				SafeOutputs: safeOutputs,
				MCPScripts:  mcpScripts,
			},
		},
		{
			name: "arbitrary engine keeps native infrastructure",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "custom-capability-engine"},
				Tools:       NewTools(customTools),
				Enclaves:    enclaveConfig,
				MCPScripts:  mcpScripts,
				SafeOutputs: safeOutputs,
			},
		},
		{
			name: "native infrastructure works without engine config",
			data: &WorkflowData{SafeOutputs: safeOutputs, MCPScripts: mcpScripts},
		},
		{
			name:     "nil engine explicit cli proxy excludes infrastructure",
			data:     &WorkflowData{Tools: &Tools{CLIProxy: true}, SafeOutputs: safeOutputs, MCPScripts: mcpScripts},
			expected: infra,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(tt.data)))
		})
	}
}

func TestLSPMCPAddsRestrictedBashGrant(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: string(constants.CopilotEngine)},
		Tools: NewTools(map[string]any{
			"bash":      []any{"echo"},
			"cli-proxy": true,
		}),
	}
	data.Tools.LSP = lsp.Resolved{MCPExtensions: map[string]string{".ts": "typescript"}}

	got := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(data))

	assert.Equal(t, []any{"echo", "lsp:*"}, got["bash"])
}

func TestHasBashRestrictedAllowlist(t *testing.T) {
	tests := []struct {
		name     string
		tools    map[string]any
		expected bool
	}{
		{
			name:     "nil tools",
			tools:    nil,
			expected: false,
		},
		{
			name:     "no bash key",
			tools:    map[string]any{"edit": nil},
			expected: false,
		},
		{
			name:     "bash nil (unrestricted)",
			tools:    map[string]any{"bash": nil},
			expected: false,
		},
		{
			name:     "bash empty array",
			tools:    map[string]any{"bash": []any{}},
			expected: false,
		},
		{
			name:     "bash wildcard star",
			tools:    map[string]any{"bash": []any{"*"}},
			expected: false,
		},
		{
			name:     "bash wildcard colon-star",
			tools:    map[string]any{"bash": []any{":*"}},
			expected: false,
		},
		{
			name:     "bash with specific commands",
			tools:    map[string]any{"bash": []any{"echo", "ls"}},
			expected: true,
		},
		{
			name:     "bash with single command",
			tools:    map[string]any{"bash": []any{"git:*"}},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := len(restrictedBashCommands(tt.tools)) > 0
			assert.Equal(t, tt.expected, result, "unexpected result for hasBashRestrictedAllowlist")
		})
	}
}

func TestWithMountedCLIShellCommandsInRestrictedBash_PlaywrightCLIMode(t *testing.T) {
	t.Run("playwright cli mode adds playwright-cli:* to restricted bash", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": []any{"echo"},
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		assert.Contains(t, bash, "playwright-cli:*", "playwright-cli:* should be auto-added")
		assert.Contains(t, bash, "echo", "original command should be preserved")
	})

	t.Run("playwright cli mode with unrestricted bash (nil) does not add playwright-cli:*", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": nil,
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		// bash is nil (unrestricted), so tools map should be unchanged
		bash, hasBash := result["bash"]
		assert.True(t, hasBash, "bash key should still exist")
		assert.Nil(t, bash, "bash should remain nil (unrestricted)")
	})

	t.Run("playwright cli mode with wildcard bash does not add playwright-cli:*", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": []any{"*"},
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		// Wildcard must be preserved and playwright-cli:* must not be injected
		assert.Equal(t, []any{"*"}, bash, "bash should remain exactly [\"*\"] — wildcard preserved and nothing injected")
	})

	t.Run("playwright default mode adds playwright-cli:*", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash":       []any{"echo"},
				"playwright": true,
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		assert.Contains(t, bash, "playwright-cli:*")
	})

	t.Run("playwright-cli:* not duplicated when already present", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": []any{"echo", "playwright-cli:*"},
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		count := 0
		for _, cmd := range bash {
			if cmdStr, ok := cmd.(string); ok && cmdStr == "playwright-cli:*" {
				count++
			}
		}
		assert.Equal(t, 1, count, "playwright-cli:* should appear exactly once")
	})

	t.Run("github gh-proxy mode adds gh:* to restricted bash", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": []any{"echo"},
				"github": map[string]any{
					"mode": "gh-proxy",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		assert.Contains(t, bash, "gh:*", "gh:* should be auto-added in gh-proxy mode")
		assert.Contains(t, bash, "echo", "original command should be preserved")
	})

	t.Run("github local mode does not add gh:* to restricted bash", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash": []any{"echo"},
				"github": map[string]any{
					"mode": "local",
				},
			}),
		}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		require.NotNil(t, result, "result should not be nil")
		bash, ok := result["bash"].([]any)
		require.True(t, ok, "bash should be a []any")
		assert.NotContains(t, bash, "gh:*", "gh:* should not be auto-added outside gh-proxy mode")
	})

	t.Run("nil workflowData returns nil", func(t *testing.T) {
		result := withMountedCLIShellCommandsInRestrictedBash(nil)
		assert.Nil(t, result, "nil input should return nil")
	})

	t.Run("workflowData with nil tools returns nil tools", func(t *testing.T) {
		workflowData := &WorkflowData{Tools: nil}
		result := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(workflowData))
		assert.Nil(t, result, "nil tools should be returned unchanged")
	})
}

func TestBuildMCPCLIPromptSection_PromptFileUsesNonHeadingLabels(t *testing.T) {
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
		},
	}

	section := buildMCPCLIPromptSection(workflowEngineSettings(data))
	require.NotNil(t, section)
	assert.Equal(t, mcpCLIToolsWithSafeOutputsPromptFile, section.Content)
	// GH_AW_MCP_CLI_SERVERS_LIST must be a compile-time static value, NOT a step output
	// reference. Referencing steps.mount-mcp-clis (agent job) inside the activation job's
	// env block is out of scope and triggers actionlint errors.
	serversList := section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"]
	assert.NotEmpty(t, serversList, "server list must not be empty")
	assert.NotContains(t, serversList, "${{", "server list must not use a GitHub Actions expression (step output reference is out of scope in activation job)")
	assert.Contains(t, serversList, "safeoutputs", "server list must mention the safeoutputs server")
	assert.Contains(t, serversList, "--help", "server list must guide agents to use --help for tool signatures")
	wd, err := os.Getwd()
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Clean(filepath.Join(wd, "../../actions/setup/md", section.Content)))
	require.NoError(t, err)

	prompt := string(content)
	assert.NotRegexp(t, `(?m)^\s*(>\s*)?##\s+`, prompt, "prompt must not contain H2 Markdown headings")
	assert.NotRegexp(t, `(?m)^\s*(>\s*)?###\s+`, prompt, "prompt must not contain H3 Markdown headings")
	assert.Contains(t, prompt, "Use `<server> --help` and `<server> <tool> --help` for the same schema-derived signatures and examples before calling any command.")
}

func TestBuildMCPCLIPromptSection_UsesBaseTemplateWithoutSafeOutputs(t *testing.T) {
	data := &WorkflowData{
		MCPScripts: MCPScriptsConfig{
			Tools: map[string]*MCPScriptToolConfig{
				"hello": {Name: "hello", Script: "return 'ok';"},
			},
		},
	}

	section := buildMCPCLIPromptSection(workflowEngineSettings(data))
	require.NotNil(t, section)
	assert.Equal(t, mcpCLIToolsPromptFile, section.Content)
}

func TestBuildMCPCLIPromptSection_StaticEnclaveBudgetGuidance(t *testing.T) {
	data := enclaveGitHubToolsWorkflowData()
	data.Engine = &EngineConfig{ID: string(constants.CopilotEngine)}
	data.SafeOutputs = &SafeOutputsConfig{AddComments: &AddCommentsConfig{}}
	data.Enclaves.Entries[0].Repos = []*EnclaveRepository{{Repo: "octo-org/private-service", Sensitivity: "confidential"}}

	section := buildMCPCLIPromptSection(workflowEngineSettings(data))
	require.NotNil(t, section)

	serversList := section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"]
	assert.Contains(t, serversList, "awf-enclave")
	assert.Contains(t, serversList, "8-bit per-run budget")
	assert.Contains(t, serversList, "response schema cardinality must be at most 8")
	assert.Contains(t, serversList, "bit-budget-exhausted")
	assert.Contains(t, serversList, "not just `max-output-bytes`")
}

func TestBuildMCPCLIPromptSection_SealedRepoGuidance(t *testing.T) {
	data := enclaveGitHubToolsWorkflowData()
	data.Engine = &EngineConfig{ID: string(constants.CopilotEngine)}
	data.SafeOutputs = &SafeOutputsConfig{AddComments: &AddCommentsConfig{}}
	data.Enclaves.Entries[0].Repos = []*EnclaveRepository{{Repo: "octo-org/sealed-service", Sensitivity: "sealed"}}

	section := buildMCPCLIPromptSection(workflowEngineSettings(data))
	require.NotNil(t, section)

	serversList := section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"]
	assert.Contains(t, serversList, "0-bit per-run budget and never launches an enclave")
	assert.Contains(t, serversList, "do not invoke `awf-enclave enclave_run_agent`")
}

func TestGetMCPCLIServerNames_CopilotIncludesManifestServersInPromptList(t *testing.T) {
	t.Run("copilot adds github and custom MCP servers when CLI mounts are active", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: string(constants.CopilotEngine)},
			Tools: NewTools(map[string]any{
				"github": true,
				"azure-devops": map[string]any{
					"command": "azure-devops-mcp",
				},
			}),
			SafeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
		}

		servers := getMCPCLIServerNames(workflowEngineSettings(data))
		assert.Equal(t,
			[]string{"azure-devops", constants.GitHubMCPServerID.String(), constants.SafeOutputsMCPServerID.String()},
			servers,
			"server list should contain all mounted servers in sorted order",
		)
	})

	t.Run("copilot with cli-proxy only and github MCP (no safeoutputs) still advertises github", func(t *testing.T) {
		// Regression: len(servers)==0 before the Copilot block because GitHub is
		// excluded from the initial collection. The activation condition must include
		// Tools.CLIProxy so this case is not silently skipped.
		tools := map[string]any{
			"github":       true,
			"cli-proxy":    true,
			"azure-devops": map[string]any{"command": "azure-devops-mcp"},
		}
		data := &WorkflowData{
			Engine: &EngineConfig{ID: string(constants.CopilotEngine)},
			Tools:  NewTools(tools),
			// No SafeOutputs, no MCPScripts → servers is empty before the Copilot block
		}

		servers := getMCPCLIServerNames(workflowEngineSettings(data))
		assert.Equal(t,
			[]string{"azure-devops", constants.GitHubMCPServerID.String()},
			servers,
			"server list should contain all mounted servers in sorted order",
		)
	})

	t.Run("copilot without any CLI mount trigger returns nil (github not added)", func(t *testing.T) {
		// Boundary condition: no safeoutputs, no mcpscripts, no cli-proxy.
		// The Copilot augmentation block must not activate and github must not appear.
		data := &WorkflowData{
			Engine: &EngineConfig{ID: string(constants.CopilotEngine)},
			Tools:  NewTools(map[string]any{"github": true}),
			// SafeOutputs intentionally nil, CLIProxy false
		}

		servers := getMCPCLIServerNames(workflowEngineSettings(data))
		assert.Nil(t, servers, "no CLI mount trigger active → Copilot block skipped, github not advertised")
	})

	t.Run("non-copilot keeps existing behavior", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: string(constants.ClaudeEngine)},
			Tools:  NewTools(map[string]any{"github": true}),
			SafeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
		}

		servers := getMCPCLIServerNames(workflowEngineSettings(data))
		assert.Equal(t, []string{constants.SafeOutputsMCPServerID.String()}, servers)
	})
}

func TestBuildMCPCLIPromptSection_OmittedWhenBashDisabled(t *testing.T) {
	data := &WorkflowData{
		Tools: &Tools{BashDisabled: true},
		SafeOutputs: &SafeOutputsConfig{
			AddLabels: &AddLabelsConfig{},
		},
	}

	require.NotEmpty(t, getMCPCLIServerNames(workflowEngineSettings(data)), "safeoutputs is still CLI-mounted")
	assert.Nil(t, buildMCPCLIPromptSection(workflowEngineSettings(data)), "CLI-only instructions must be omitted when the agent has no shell")
}

func TestMCPCLIMountEngineCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name         string
		capabilities EngineCapabilitiesDefinition
		cliProxy     bool
		wantGitHub   bool
		wantCustom   bool
	}{
		{"native default", EngineCapabilitiesDefinition{}, true, false, true},
		{"explicit GitHub proxy", EngineCapabilitiesDefinition{GitHubCLIProxy: true}, true, true, true},
		{"GitHub proxy needs opt-in", EngineCapabilitiesDefinition{GitHubCLIProxy: true}, false, false, false},
		{"automatic augmentation", EngineCapabilitiesDefinition{AutoMCPCLI: true}, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := map[string]any{
				"github":    map[string]any{"mode": "local"},
				"cli-proxy": tc.cliProxy,
				"custom":    map[string]any{"command": "custom-server"},
			}
			data := &WorkflowData{
				Engine: &EngineConfig{ID: "custom-read-engine"},
				EngineDefinitions: EngineDefinitions{ByID: map[string]*EngineDefinition{"custom-read-engine": {
					ID: "custom-read-engine",
					Behaviors: &EngineBehaviorDefinition{
						Capabilities: tc.capabilities,
					},
				}}},
				Tools:       NewTools(tools),
				SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
			}
			servers := getMCPCLIServerNames(workflowEngineSettings(data))
			assert.Equal(t, tc.wantGitHub, slices.Contains(servers, "github"))
			assert.Equal(t, tc.wantCustom, slices.Contains(servers, "custom"))
			assert.Equal(t, tc.wantGitHub && tc.cliProxy, slices.Contains(getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "github"))
		})
	}
}

func TestCodexGitHubCLIReadTransport(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cliProxy   bool
		github     any
		wantBridge bool
	}{
		{"local MCP with CLI proxy", true, map[string]any{"mode": "local", "min-integrity": "approved"}, true},
		{"native MCP without CLI proxy", false, map[string]any{"mode": "local"}, false},
		{"gh proxy remains separate", true, map[string]any{"mode": "gh-proxy"}, false},
		{"disabled GitHub", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := map[string]any{"github": tc.github, "cli-proxy": tc.cliProxy}
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: string(constants.CodexEngine)},
				Tools:       NewTools(tools),
				SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
			}
			githubPolicy := data.Tools.ToMap()["github"]
			servers := getMCPCLIServerNames(workflowEngineSettings(data))
			section := buildMCPCLIPromptSection(workflowEngineSettings(data))
			require.NotNil(t, section)
			if tc.wantBridge {
				assert.Contains(t, servers, "github")
				assert.Contains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "github")
				assert.Contains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "`github --help`")
			} else {
				assert.NotContains(t, servers, "github")
				assert.NotContains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "github")
				assert.NotContains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "`github --help`")
			}
			assert.Equal(t, githubPolicy, data.Tools.ToMap()["github"], "transport selection must not alter GitHub policy")
		})
	}
}

func TestDailyReadWorkflowsExposeCLITransport(t *testing.T) {
	for _, name := range []string{"daily-doc-updater", "daily-spending-forecast"} {
		t.Run(name, func(t *testing.T) {
			compiler := NewCompiler()
			compiler.SetWorkflowIdentifier(name)
			data, err := compiler.ParseWorkflowFile(filepath.Join(workflowsDir, name+".md"))
			require.NoError(t, err)
			require.True(t, data.Tools.CLIProxy)
			section := buildMCPCLIPromptSection(workflowEngineSettings(data))
			require.NotNil(t, section)
			assert.Contains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "`github --help`")
			assert.Contains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "github")
			if name == "daily-spending-forecast" {
				assert.Contains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "`agenticworkflows --help`")
				assert.Contains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "agenticworkflows")
			} else {
				assert.Equal(t, "approved", data.Tools.ToMap()["github"].(map[string]any)["min-integrity"])
				assert.Contains(t, data.Tools.ToMap()["github"].(map[string]any)["approval-labels"], "cookie")
				assert.Contains(t, data.Tools.ToMap()["github"].(map[string]any)["approval-labels"], "community")
				source, err := os.ReadFile(filepath.Join(workflowsDir, name+".md"))
				require.NoError(t, err)
				assert.Contains(t, string(source), "Omit the `fields` parameter from all four searches")
				assert.Contains(t, string(source), "Report mandatory unreadable activity or steering comments with `report_incomplete`, not `noop`")
			}
		})
	}
}

func TestWorkQueueCLIMountSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		engine   string
		enabled  any
		cliProxy bool
		expected []string
	}{
		{"copilot enabled", "copilot", true, false, []string{"safeoutputs", "work-queue"}},
		{"copilot implicit", "copilot", nil, false, []string{"safeoutputs", "work-queue"}},
		{"copilot disabled", "copilot", false, false, []string{"safeoutputs"}},
		{"claude MCP", "claude", true, false, []string{"safeoutputs"}},
		{"claude CLI", "claude", true, true, []string{"safeoutputs", "work-queue"}},
		{"copilot CLI deduplicated", "copilot", true, true, []string{"safeoutputs", "work-queue"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := map[string]any{
				"work-queue": tc.enabled,
				"cli-proxy":  tc.cliProxy,
				"bash":       []any{"echo"},
			}
			data := &WorkflowData{
				Tools:       NewTools(tools),
				Engine:      &EngineConfig{ID: tc.engine},
				SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
			}
			if tc.enabled != false {
				data.Tools.WorkQueue = mustDecodeWorkQueueTest(t, tc.enabled)
			}
			require.Equal(t, tc.expected, getMCPCLIServerNames(workflowEngineSettings(data)))

			section := buildMCPCLIPromptSection(workflowEngineSettings(data))
			require.NotNil(t, section)
			commands := withMountedCLIShellCommandsInRestrictedBash(workflowEngineSettings(data))["bash"]
			if len(tc.expected) == 2 {
				require.Contains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "`work-queue --help`")
				require.Contains(t, commands, "work-queue:*")
			} else {
				require.NotContains(t, section.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "work-queue")
				require.NotContains(t, commands, "work-queue:*")
			}
		})
	}
}
