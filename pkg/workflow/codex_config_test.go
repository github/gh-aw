//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decodeCodexBootstrap(t *testing.T, output string) map[string]any {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "GH_AW_CODEX_CONFIG_JSON:") {
			continue
		}
		var env map[string]string
		require.NoError(t, yaml.Unmarshal([]byte(strings.TrimSpace(line)), &env))
		cmd := nodejstest.Command(t, nodejstest.Fixture(t, "codex_config_decode_codex_bootstrap.cjs"))
		cmd.Dir = filepath.Join("..", "..")
		cmd.Stdin = strings.NewReader(env["GH_AW_CODEX_CONFIG_JSON"])
		content, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", content)
		var config map[string]any
		require.NoError(t, toml.Unmarshal(content, &config))
		return config
	}
	t.Fatal("Codex compiled configuration environment variable was not found")
	return nil
}

func renderCodexMCPConfigForTest(t *testing.T, engine *CodexEngine, output *strings.Builder, tools map[string]any, mcpTools []string, data *WorkflowData) error {
	t.Helper()
	step, err := engine.renderConfigurationStep(workflowEngineSettings(data), mcpTools, false)
	if err != nil {
		return err
	}
	output.WriteString(renderedSharedStep(step.typed))
	return engine.RenderMCPConfig(output, tools, mcpTools, data)
}

func TestCodexNativeConfigStructuralOverrides(t *testing.T) {
	engine := NewCodexEngine()
	data := &WorkflowData{
		DisplayName: "native-config",
		Engine: &EngineConfig{
			ID: "codex",
			Config: "model_reasoning_effort = \"high\"\n[features]\nplugins = false\nshell_tool = false\n" +
				"[mcp_servers.github]\ntool_timeout_sec = 180\n",
		},
		Tools: &ToolsConfig{ResolvedTimeout: "120"},
	}
	config, err := engine.buildNativeConfig(NewMainEngineRun(data), []string{"github"})
	require.NoError(t, err)
	payload, err := json.Marshal(config)
	require.NoError(t, err)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(configPath, payload, 0o600))
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "codex_config_codex_native_config_structural_overrides.cjs"))
	cmd.Dir = filepath.Join("..", "..")
	cmd.Env = append(os.Environ(), "GH_AW_CODEX_CONFIG="+configPath, "GH_AW_TOOL_TIMEOUT=150", "GH_AW_STARTUP_TIMEOUT=240")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var parsed map[string]any
	require.NoError(t, toml.Unmarshal(output, &parsed))
	assert.Equal(t, "high", parsed["model_reasoning_effort"])
	features := parsed["features"].(map[string]any)
	assert.Equal(t, false, features["plugins"])
	assert.Equal(t, false, features["shell_tool"])
	assert.Equal(t, "none", parsed["otel"].(map[string]any)["metrics_exporter"])
	server := parsed["mcp_servers"].(map[string]any)["github"].(map[string]any)
	assert.Equal(t, int64(180), server["tool_timeout_sec"])
	assert.Equal(t, int64(240), server["startup_timeout_sec"])
	assert.Equal(t, "http://gateway:80/mcp/github", server["url"])
	headers := server["http_headers"].(map[string]any)
	assert.Equal(t, "native-config", headers["User-Agent"])
	assert.Equal(t, "Bearer \"quoted\"\\token", headers["Authorization"])
}

func TestCodexWebFetchNativeConfigDefaults(t *testing.T) {
	data := &WorkflowData{
		Tools:   NewTools(map[string]any{"web-fetch": nil}),
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}},
		Engine:  &EngineConfig{ID: "codex", Config: "[mcp_servers.web-fetch]\ntool_timeout_sec = 240\n"},
	}
	data.Tools.ResolvedTimeout = "90"
	data.Tools.ResolvedStartupTimeout = "180"
	config, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(data), nil)
	require.NoError(t, err)
	server := config.Defaults["mcp_servers"].(map[string]any)["web-fetch"].(map[string]any)
	assert.Equal(t, 90, server["tool_timeout_sec"])
	assert.Equal(t, 180, server["startup_timeout_sec"])
	assert.Contains(t, config.Overrides["mcp_servers"], "web-fetch")

	data.Tools = NewTools(map[string]any{"web-fetch": false})
	data.Engine.Config = ""
	config, err = NewCodexEngine().buildNativeConfig(NewMainEngineRun(data), nil)
	require.NoError(t, err)
	assert.NotContains(t, config.Defaults["mcp_servers"], "web-fetch")
}

func TestCodexStandaloneWebSearchProvider(t *testing.T) {
	for _, test := range []struct {
		name     string
		provider LLMProvider
		policy   *HostedWebPolicy
		wantFlag bool
	}{
		{name: "OpenAI hosted web", provider: LLMProviderOpenAI, policy: &HostedWebPolicy{Enabled: true, Allowed: []string{"docs.example.com"}}, wantFlag: true},
		{name: "OpenAI without hosted web", provider: LLMProviderOpenAI},
		{name: "OpenAI disabled hosted web", provider: LLMProviderOpenAI, policy: &HostedWebPolicy{}},
		{name: "GitHub hosted web", provider: LLMProviderGitHub, policy: &HostedWebPolicy{Enabled: true, Allowed: []string{"docs.example.com"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: "codex", LLMProvider: test.provider},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}, HostedWeb: test.policy},
			}
			var output strings.Builder
			require.NoError(t, renderCodexMCPConfigForTest(t, NewCodexEngine(), &output, map[string]any{}, nil, data))
			config := decodeCodexBootstrap(t, output.String())
			proxy := config["model_providers"].(map[string]any)[codexOpenAIProxyProviderID].(map[string]any)
			if test.wantFlag {
				assert.Equal(t, true, proxy["supports_standalone_web_search"])
			} else {
				assert.NotContains(t, proxy, "supports_standalone_web_search")
			}
		})
	}
}

func TestCodexGitHubInferenceUsesDirectShellTools(t *testing.T) {
	for _, test := range []struct {
		name         string
		model        string
		provider     LLMProvider
		github       bool
		disableShell bool
	}{
		{name: "Copilot provider", model: "copilot/gpt-5.3-codex", github: true},
		{name: "Copilot code-mode model", model: "copilot/gpt-5.6-sol", github: true},
		{name: "Copilot model prefix normalization", model: " COPILOT/GPT-5.6-TERRA ", github: true},
		{name: "Explicit GitHub provider", model: "${{ vars.MODEL }}", provider: LLMProviderGitHub, github: true},
		{name: "GitHub shell disabled", model: "copilot/gpt-5.6-terra", github: true, disableShell: true},
		{name: "OpenAI provider", model: "gpt-5.3-codex"},
		{name: "OpenAI code-mode model", model: "openai/gpt-5.6-sol"},
		{name: "Explicit OpenAI provider", model: "copilot/gpt-5.6-sol", provider: LLMProviderOpenAI},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{
				DisplayName: "provider-tool-config",
				Model:       test.model,
				Engine:      &EngineConfig{ID: "codex", LLMProvider: test.provider},
				Tools:       &Tools{BashDisabled: test.disableShell},
			}
			var output strings.Builder
			require.NoError(t, renderCodexMCPConfigForTest(t, NewCodexEngine(), &output, map[string]any{}, nil, data))

			config := decodeCodexBootstrap(t, output.String())
			features := config["features"].(map[string]any)
			if test.github {
				assert.Equal(t, !test.disableShell, features["shell_tool"])
				assert.Equal(t, false, features["code_mode"])
				assert.Equal(t, false, features["code_mode_only"])
				assert.Equal(t, codexHome(workflowEngineSettings(data))+"/models.json", config["model_catalog_json"])
				assert.Contains(t, output.String(), "codex debug models --bundled |")
				assert.Contains(t, output.String(), "--direct-tools")
			} else {
				assert.NotContains(t, features, "shell_tool")
				assert.NotContains(t, features, "code_mode")
				assert.NotContains(t, features, "code_mode_only")
				assert.NotContains(t, config, "model_catalog_json")
				assert.NotContains(t, output.String(), "--direct-tools")
			}
		})
	}
}

func TestCodexGitHubInferenceRejectsExecToolOverride(t *testing.T) {
	for _, config := range []string{
		"[features]\ncode_mode = true",
		"[features]\ncode_mode_only = true",
		"[features.code_mode]\nenabled = true",
		`model_catalog_json = "/custom/models.json"`,
	} {
		t.Run(config, func(t *testing.T) {
			_, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(&WorkflowData{
				Model: "copilot/gpt-5.6-sol",
				Engine: &EngineConfig{
					ID:     "codex",
					Config: config,
				},
			}), nil)
			require.ErrorContains(t, err, "exec custom tool")
		})
	}
}

func TestCodexGitHubInferenceShellOverrides(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			data := &WorkflowData{
				Model: "copilot/gpt-5.6-terra",
				Tools: &Tools{BashDisabled: disabled},
				Engine: &EngineConfig{
					ID:     "codex",
					Config: fmt.Sprintf("[features]\nshell_tool = %t", enabled),
				},
			}
			config, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(data), nil)
			if disabled && enabled {
				require.ErrorContains(t, err, "tools.bash is disabled")
			} else {
				require.NoError(t, err)
				require.Equal(t, enabled, config.Overrides["features"].(map[string]any)["shell_tool"])
			}
		}
	}
}

func TestCodexGitHubShellTransportCompilation(t *testing.T) {
	for _, test := range []struct {
		name    string
		bash    string
		cli     bool
		enabled bool
	}{
		{name: "wildcard CLI transport", bash: `["*"]`, cli: true, enabled: true},
		{name: "false native MCP transport", bash: "false"},
		{name: "empty native MCP transport", bash: "[]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			filename := filepath.Join(dir, "shell.md")
			content := fmt.Sprintf(`---
on: workflow_dispatch
strict: false
permissions:
  copilot-requests: write
  contents: read
engine:
  id: codex
  model-provider: github
model: copilot/gpt-5.6-terra
tools:
  bash: %s
  cli-proxy: %t
safe-outputs:
  noop:
---
Complete the task.
`, test.bash, test.cli)
			require.NoError(t, os.WriteFile(filename, []byte(content), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(filename))
			lock, err := os.ReadFile(filepath.Join(dir, "shell.lock.yml"))
			require.NoError(t, err)
			compiled := string(lock)
			config := decodeCodexBootstrap(t, compiled)
			features := config["features"].(map[string]any)
			require.Equal(t, test.enabled, features["shell_tool"])
			require.Equal(t, false, features["code_mode"])
			require.Equal(t, false, features["code_mode_only"])
			require.Contains(t, compiled, "--direct-tools")
			if test.enabled {
				require.Contains(t, compiled, `GH_AW_MCP_CLI_SERVERS='["github","safeoutputs"]'`)
				require.Contains(t, compiled, "github --help")
				require.Contains(t, compiled, "safeoutputs --help")
				require.NotContains(t, compiled, "-c features.shell_tool=false")
			} else {
				require.Contains(t, compiled, "-c features.shell_tool=false")
				require.NotContains(t, compiled, "safeoutputs --help")
				require.NotContains(t, compiled, "export GH_AW_MCP_CLI_SERVERS=")
				require.Contains(t, config["mcp_servers"], "safeoutputs")
				require.Contains(t, config["mcp_servers"], "github")
			}
		})
	}
}

func TestCodexGitHubDirectToolCatalogConfiguration(t *testing.T) {
	require.NoError(t, os.MkdirAll(constants.TmpGhAwDir, 0o700))
	home, err := os.MkdirTemp(constants.TmpGhAwDir, "custom-codex-home-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	cmd := nodejstest.Command(t, "actions/setup/js/convert_gateway_config_codex.cjs", "--direct-tools")
	cmd.Dir = filepath.Join("..", "..")
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	cmd.Stdin = strings.NewReader(`{"models":[{"slug":"gpt-5.6-sol","tool_mode":"code_mode_only","context_window":400000}]}`)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	catalogPath := filepath.Join(home, "models.json")
	content, err := os.ReadFile(catalogPath)
	require.NoError(t, err)
	var catalog struct {
		Models []struct {
			Slug          string `json:"slug"`
			ToolMode      string `json:"tool_mode"`
			ContextWindow int    `json:"context_window"`
		} `json:"models"`
	}
	require.NoError(t, json.Unmarshal(content, &catalog))
	require.Len(t, catalog.Models, 1)
	assert.Equal(t, "direct", catalog.Models[0].ToolMode)
	assert.Equal(t, 400000, catalog.Models[0].ContextWindow)
	info, err := os.Stat(catalogPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	for _, configOnly := range []bool{false, true} {
		step, err := NewCodexEngine().renderConfigurationStep(testRun(testRunPhase(configOnly, false), &WorkflowData{
			Model:  "copilot/gpt-5.6-sol",
			Engine: &EngineConfig{ID: "codex", Env: map[string]string{"CODEX_HOME": home}},
		}), nil, configOnly)
		require.NoError(t, err)
		rendered := renderedSharedStep(step.typed)
		assert.Less(t, strings.Index(rendered, "--direct-tools"), strings.Index(rendered, "--bootstrap"))
		assert.Contains(t, decodeCodexBootstrap(t, rendered)["model_catalog_json"], home)
		if configOnly {
			assert.Contains(t, rendered, "--config-only")
		}
	}
}

func TestCodexHomeStaysWithinManagedTemporaryDirectory(t *testing.T) {
	tests := []struct {
		name string
		home string
		want string
	}{
		{name: "default", want: constants.TmpMcpConfigDir},
		{name: "managed path", home: constants.TmpGhAwDir + "/custom", want: constants.TmpGhAwDir + "/custom"},
		{name: "managed nested path", home: constants.TmpGhAwDir + "/repo-memory/state/codex", want: constants.TmpGhAwDir + "/repo-memory/state/codex"},
		{name: "managed root", home: constants.TmpGhAwDir, want: constants.TmpGhAwDir},
		{name: "outside path", home: "/etc", want: constants.TmpMcpConfigDir},
		{name: "path traversal", home: constants.TmpGhAwDir + "/../../etc", want: constants.TmpMcpConfigDir},
		{name: "noncanonical path", home: constants.TmpGhAwDir + "/custom/../codex", want: constants.TmpMcpConfigDir},
		{name: "relative path", home: "../codex-home", want: constants.TmpMcpConfigDir},
		{name: "expression", home: "${{ github.event.issue.title }}", want: constants.TmpMcpConfigDir},
		{name: "prefixed expression", home: constants.TmpGhAwDir + "/${{ inputs.codex_dir }}", want: constants.TmpMcpConfigDir},
		{name: "shell substitution", home: constants.TmpGhAwDir + "/$(touch marker)", want: constants.TmpMcpConfigDir},
		{name: "whitespace", home: constants.TmpGhAwDir + "/codex home", want: constants.TmpMcpConfigDir},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{Env: map[string]string{"CODEX_HOME": test.home}}}
			assert.Equal(t, test.want, codexHome(workflowEngineSettings(data)))
		})
	}
}

func TestCodexNativeConfigShellEnvironment(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{Env: map[string]string{
			"CUSTOM_REGION": "east",
			"CUSTOM_TOKEN":  "${{ secrets.PRIVATE_TOKEN }}",
			"APP_TOKEN":     "${{ needs.auth.outputs.token }}",
			"OMITTED":       "excluded",
		}},
		ExcludedEnv: excludedenv.Config{Names: []string{"OMITTED"}},
	}

	config, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(data), nil)
	require.NoError(t, err)
	policy := config.Defaults["shell_environment_policy"].(map[string]any)
	assert.Equal(t, "all", policy["inherit"])
	assert.Equal(t, false, policy["ignore_default_excludes"])
	names := policy["include_only"].([]string)
	for _, name := range []string{"HOME", "PATH", "PLAYWRIGHT_BROWSERS_PATH", "CUSTOM_REGION", "GIT_AUTHOR_NAME"} {
		assert.Contains(t, names, name)
	}
	for _, name := range []string{"^PATH$", "CODEX_API_KEY", "OPENAI_API_KEY", "CUSTOM_TOKEN", "APP_TOKEN", "OMITTED"} {
		assert.NotContains(t, names, name)
	}
}

func TestCodexNativeConfigCanonicalFiltersAcrossSetupModes(t *testing.T) {
	for _, mode := range []string{"--bootstrap", "gateway", "--config-only"} {
		t.Run(mode, func(t *testing.T) {
			config, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(&WorkflowData{
				DisplayName: "filter-policy",
				Engine: &EngineConfig{
					Config: "[shell_environment_policy.filters]\nPATH = \"include\"\n\"PRIVATE_*\" = \"exclude\"",
				},
			}), []string{"github"})
			require.NoError(t, err)
			payload, err := json.Marshal(config)
			require.NoError(t, err)
			dir := t.TempDir()
			gatewayPath := filepath.Join(dir, "gateway.json")
			codexHome := filepath.Join(constants.TmpGhAwDir, filepath.Base(dir), "codex-home")
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(codexHome)) })
			require.NoError(t, os.WriteFile(gatewayPath, []byte(`{"mcpServers":{"github":{"headers":{"Authorization":"fixture-token"}}}}`), 0o600))
			var args []string
			if mode != "gateway" {
				args = append(args, mode)
			}
			cmd := nodejstest.Command(t, "actions/setup/js/convert_gateway_config_codex.cjs", args...)
			cmd.Dir = filepath.Join("..", "..")
			cmd.Env = append(os.Environ(),
				"GH_AW_CODEX_CONFIG_JSON="+string(payload),
				"RUNNER_TEMP="+dir,
				"CODEX_HOME="+codexHome,
				"MCP_GATEWAY_OUTPUT="+gatewayPath,
				"MCP_GATEWAY_DOMAIN=gateway",
				"MCP_GATEWAY_PORT=80",
				"GH_AW_MCP_CLI_SERVERS=[]")
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			content, err := os.ReadFile(filepath.Join(dir, "gh-aw", "mcp-config", "config.toml"))
			require.NoError(t, err)
			var parsed map[string]any
			require.NoError(t, toml.Unmarshal(content, &parsed))
			policy := parsed["shell_environment_policy"].(map[string]any)
			assert.Equal(t, map[string]any{"PATH": "include", "PRIVATE_*": "exclude"}, policy["filters"])
			assert.NotContains(t, policy, "include_only")
			assert.NotContains(t, policy, "exclude")
			assert.Equal(t, "all", policy["inherit"])
			assert.Equal(t, false, policy["ignore_default_excludes"])
			assert.Equal(t, "none", parsed["otel"].(map[string]any)["metrics_exporter"])
			if mode == "gateway" {
				server := parsed["mcp_servers"].(map[string]any)["github"].(map[string]any)
				assert.Equal(t, "fixture-token", server["http_headers"].(map[string]any)["Authorization"])
				assert.Equal(t, int64(60), server["tool_timeout_sec"])
			}
		})
	}
}

func TestCodexNativeConfigExcludesEnvironmentWithoutOverrides(t *testing.T) {
	for _, env := range []map[string]string{nil, {}, {"CUSTOM_REGION": "east", "CUSTOM_MODE": "test", "PATH": "/custom/bin"}} {
		t.Run(fmt.Sprintf("overrides-%d", len(env)), func(t *testing.T) {
			names := codexShellEnvironmentVars(NewMainEngineRun(&WorkflowData{
				Engine:      &EngineConfig{Env: env},
				ExcludedEnv: excludedenv.Config{Names: []string{"PATH", "HOME", "CUSTOM_REGION"}},
			}))
			assert.NotContains(t, names, "PATH")
			assert.NotContains(t, names, "HOME")
			assert.NotContains(t, names, "CUSTOM_REGION")
			assert.Contains(t, names, "SHELL")
		})
	}
}

func TestCodexModelArgumentsDoNotDuplicateCompilerModel(t *testing.T) {
	for _, args := range [][]string{{"-m", "gpt-5.4"}, {"--model=gpt-5.4"}, {"--model", "gpt-5.4"}, {"-m=gpt-5.4"}, {"-mgpt-5.4"}} {
		data := &WorkflowData{Engine: &EngineConfig{Args: args}}
		command := NewCodexEngine().buildCodexCommand(NewMainEngineRun(data), "codex", "codex_harness.cjs", false, "MODEL")
		assert.NotContains(t, command, `${MODEL:+ --model "$MODEL"}`)
		assert.Contains(t, command, strings.Join(args, " "))
	}
	assert.False(t, codexArgsSelectModel([]string{"--", "-m=prompt-text"}))
}

func TestCodexExplicitProviderMarker(t *testing.T) {
	for _, provider := range []LLMProvider{"", LLMProviderOpenAI, LLMProviderGitHub} {
		env := NewCodexEngine().buildCodexExecutionEnv(NewMainEngineRun(&WorkflowData{
			Engine: &EngineConfig{ID: "codex", LLMProvider: provider},
		}), true, false, "MODEL")
		if provider == "" {
			assert.NotContains(t, env, "GH_AW_LLM_PROVIDER_EXPLICIT")
		} else {
			assert.Equal(t, "1", env["GH_AW_LLM_PROVIDER_EXPLICIT"])
		}
	}
}

func TestCodexExecutionEnvKeepsValidatedCodexHomeAfterOverrides(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{
			ID:  "codex",
			Env: map[string]string{"CODEX_HOME": "/tmp/outside-codex"},
		},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{Env: map[string]string{"CODEX_HOME": constants.TmpGhAwDir + "/agent-codex"}},
		},
	}

	env := NewCodexEngine().buildCodexExecutionEnv(NewMainEngineRun(data), false, false, "MODEL")

	assert.Equal(t, constants.TmpMcpConfigDir, env["CODEX_HOME"])
}

func TestCodexNativeConfigValidation(t *testing.T) {
	for _, config := range []string{
		"[features]\nplugins = false\nplugins = true",
		"model = \"${{ inputs.model }}\"",
		"threshold = inf",
		"threshold = 9007199254740992",
		"date = 2026-10-02",
		"[shell_environment_policy]\ninclude_only = [\"PATH\"]\n[shell_environment_policy.filters]\nPATH = \"include\"",
		"[shell_environment_policy]\nexclude = [\"TOKEN\"]\n[shell_environment_policy.filters]\nPATH = \"include\"",
	} {
		t.Run(config, func(t *testing.T) {
			_, err := parseCodexConfig(config)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "engine.config")
		})
	}
	for _, config := range []string{
		"[mcp_servers.unknown]\ntool_timeout_sec = 30",
		"[mcp_servers.github]\nurl = \"https://example.com\"",
		"model_provider = \"custom\"",
		"[model_providers.openai-proxy]\nbase_url = \"https://example.com\"",
	} {
		t.Run(config, func(t *testing.T) {
			_, err := NewCodexEngine().buildNativeConfig(NewMainEngineRun(&WorkflowData{
				Engine:  &EngineConfig{Config: config},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			}), []string{"github"})
			require.Error(t, err)
		})
	}
}

func TestCodexCompatibilityValidation(t *testing.T) {
	compiler := NewCompiler()
	for _, test := range []struct {
		name     string
		provider LLMProvider
		model    string
		firewall bool
		wantErr  string
	}{
		{"OpenAI without sandbox", LLMProviderOpenAI, "gpt-5.4", false, ""},
		{"GitHub with sandbox", LLMProviderGitHub, "gpt-5.3-codex", true, ""},
		{"GitHub requires sandbox", "", "copilot/gpt-5.3-codex", false, "requires the AWF sandbox"},
		{"Anthropic requires a bridge", LLMProviderAnthropic, "claude-sonnet", true, "Responses-compatible"},
		{"Runtime model keeps default provider", "", "${{ inputs.model }}", true, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateCodexCompatibility(compiler.report.Warning, compiler.engineBinding, workflowEngineSettings(&WorkflowData{
				Engine:  &EngineConfig{ID: "codex", LLMProvider: test.provider},
				Model:   test.model,
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: test.firewall}},
			}))
			if test.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.wantErr)
			}
		})
	}
}

func TestCodexCommandExpressionBoundInBootstrapAndPluginSteps(t *testing.T) {
	const command = "${{ inputs.codex_command }}"
	engine := NewCodexEngine()
	run := workflowEngineSettings(&WorkflowData{
		Engine:  &EngineConfig{ID: "codex", LLMProvider: LLMProviderGitHub, Command: command},
		Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
	})
	config, err := engine.renderConfigurationStep(run, nil, false)
	require.NoError(t, err)
	require.Contains(t, stepsToString(installation{config}.actions()), `"${GH_AW_LAUNCH_VALUE_0}" debug models --bundled`)
	steps := engine.postConfigPluginInstallation(run).actions()
	require.Len(t, steps, 1)
	require.Contains(t, strings.Join(steps[0], "\n"), `"${GH_AW_LAUNCH_VALUE_0}" plugin marketplace add`)
	require.Contains(t, strings.Join(steps[0], "\n"), "GH_AW_LAUNCH_VALUE_0: "+command)
}

func TestCodexPluginsRegisterAfterConfiguration(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	data := &WorkflowData{
		DisplayName: "plugins-order",
		Engine:      &EngineConfig{ID: "codex"},
		Plugins:     testPlugins("octo-org/agent-plugin@" + testPluginSHA),
	}
	var generated strings.Builder
	built := new(agentResult)
	_, err := compiler.generateEngineInstallAndPreAgentSteps(built, new(appTokenOrigins), compiler.builderInputs(), &generated, data, data.Steps, data.PreAgentSteps, false, nil)
	require.NoError(t, err)
	output := renderAgentSteps(t, built, generated.String())
	checkout := strings.Index(output, "name: Checkout agent plugin")
	config := strings.Index(output, "name: Configure Codex")
	registration := strings.Index(output, "name: Install agent plugin")
	require.GreaterOrEqual(t, checkout, 0)
	require.GreaterOrEqual(t, config, 0)
	require.GreaterOrEqual(t, registration, 0)
	assert.Less(t, checkout, config)
	assert.Less(t, config, registration)
	assert.Contains(t, output[registration:], `CODEX_HOME: "/tmp/gh-aw/mcp-config"`)
}

func TestCodexAPITargetUsesEffectiveProvider(t *testing.T) {
	for _, provider := range []LLMProvider{LLMProviderOpenAI, LLMProviderGitHub} {
		t.Run(string(provider), func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{
				ID: "codex", LLMProvider: provider, APITarget: "llm.example.test",
			}}
			serialized, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "codex", Run: NewMainEngineRun(data)})
			require.NoError(t, err)
			var config AWFConfigFile
			require.NoError(t, json.Unmarshal([]byte(serialized), &config))
			target := "openai"
			if provider == LLMProviderGitHub {
				target = "copilot"
			}
			require.Contains(t, config.APIProxy.Targets, target)
			assert.Equal(t, "llm.example.test", config.APIProxy.Targets[target].Host)
			assert.Len(t, config.APIProxy.Targets, 1)
		})
	}
}
