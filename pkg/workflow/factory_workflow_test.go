//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

var factoryExcludedEnv = []string{
	"FACTORY_API_KEY", "SECRET_FACTORY_API_KEY", "COPILOT_GITHUB_TOKEN",
	"OPENAI_API_KEY", "CODEX_API_KEY", "ANTHROPIC_API_KEY",
	"GITHUB_TOKEN", "GH_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_ENTERPRISE_TOKEN",
	"GH_AW_GITHUB_TOKEN", "GH_AW_AGENT_TOKEN",
}

func loadFactorySample(t *testing.T) *EngineDefinition {
	t.Helper()
	content, err := os.ReadFile("../../.github/workflows/shared/factory.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(content), "---", 3)
	require.Len(t, parts, 3)
	var frontmatter struct {
		Engine      EngineDefinition `yaml:"engine"`
		ExcludedEnv []string         `yaml:"excluded-env"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))
	require.NotNil(t, frontmatter.Engine.Behaviors)
	assert.ElementsMatch(t, factoryExcludedEnv, frontmatter.ExcludedEnv)
	return &frontmatter.Engine
}

func TestFactorySampleExecution(t *testing.T) {
	def := loadFactorySample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.Equal(t, "factory", engine.GetID())
	assert.True(t, def.Experimental)
	assert.Empty(t, def.Auth, "provider credentials must be owned by AWF, not passed through engine auth bindings")
	assert.Equal(t, "universal-llm-consumer", def.Behaviors.SecretStrategy)
	assert.Empty(t, engine.GetLogParserScriptId(), "text output must not imply structured session support")
	assert.Equal(t, []string{"exec", "--auto", "high", "--output-format", "text"}, def.Behaviors.Execution.Args)
	assert.False(t, def.Behaviors.Installation.PostInstallScripts)

	data := &WorkflowData{
		Name:         "factory-test",
		Model:        "copilot/gpt-5.2",
		EngineConfig: &EngineConfig{ID: "factory", Version: def.Version},
		Slices:       FeatureSlices{ExcludedEnv: excludedenv.Config{Names: factoryExcludedEnv}},
	}
	var installation strings.Builder
	for _, step := range engine.GetInstallationSteps(NewMainEngineRun(data)) {
		installation.WriteString(strings.Join(step, "\n"))
	}
	assert.Contains(t, installation.String(), "@factory/cli@"+def.Version)
	assert.Contains(t, installation.String(), "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	assert.Contains(t, installation.String(), "droid --version")
	assert.Contains(t, strings.Join(engine.GetSecretValidationStep(data), "\n"), "COPILOT_GITHUB_TOKEN")

	var execution strings.Builder
	for _, step := range engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/factory.log") {
		execution.WriteString(strings.Join(step, "\n"))
	}
	assert.Contains(t, execution.String(), "factory_harness.cjs")
	assert.Contains(t, execution.String(), "FACTORY_MODEL: copilot/gpt-5.2")
	assert.NotContains(t, execution.String(), "FACTORY_API_KEY: ${{ secrets.FACTORY_API_KEY }}")
	for _, name := range data.Slices.ExcludedEnv.Names {
		assert.Contains(t, execution.String(), "--exclude-env "+name)
	}
	assert.Contains(t, execution.String(), "GH_AW_ENGINE_VERSION: "+def.Version)
	assert.Equal(t, "copilot", def.DetectionEngine)
	assert.Empty(t, def.Behaviors.Network.Defaults, "the engine must not add unrelated network defaults")
	assert.NotContains(t, def.Behaviors.Network.ProviderDomains, "factory")
}

func TestFactorySmokeContract(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/smoke-factory.md")
	require.NoError(t, err)
	assert.Contains(t, string(source), "shared/factory.md")
	assert.Contains(t, string(source), "Use native GitHub MCP tools")
	assert.Contains(t, string(source), "droid --version")
	assert.Contains(t, string(source), "make build")
	assert.NotContains(t, string(source), "schedule:")

	lock, err := os.ReadFile("../../.github/workflows/smoke-factory.lock.yml")
	require.NoError(t, err)
	for _, expected := range []string{
		"npm install -g @factory/cli@" + loadFactorySample(t).Version,
		"NPM_CONFIG_IGNORE_SCRIPTS: 'true'",
		"GH_AW_ENGINE_VERSION: " + loadFactorySample(t).Version,
		"FACTORY_MODEL: copilot/gpt-5.3-codex",
		"GH_AW_MCP_CONFIG: .factory/mcp.json",
		"factory_mcp_config_adapter.cjs",
		"proxy.golang.org",
		`"GITHUB_READ_ONLY": "1"`,
	} {
		assert.Contains(t, string(lock), expected)
	}
	assert.NotContains(t, string(lock), "--enable-gh-proxy")
	assert.NotContains(t, string(lock), "${{ secrets.FACTORY_API_KEY }}")
	assert.NotContains(t, string(lock), "*.factory.ai")
	for _, name := range factoryExcludedEnv {
		assert.Contains(t, string(lock), "--exclude-env "+name)
	}
}

func TestFactoryHarness(t *testing.T) {
	def := loadFactorySample(t)
	harness := filepath.Join(t.TempDir(), "factory_harness.cjs")
	require.NoError(t, os.WriteFile(harness, []byte(def.Behaviors.HarnessScript), 0o600))
	excludedEnvJSON, err := json.Marshal(factoryExcludedEnv)
	require.NoError(t, err)
	for _, scenario := range []string{
		"success", "copilot-chat-completions", "copilot-responses", "anthropic", "openai", "codex", "whitespace-model", "working-directory", "missing-model", "wrong-provider",
		"empty-model", "missing-prompt", "empty-prompt", "unreadable-prompt",
		"execution-failure", "signal", "spawn-error", "no-awf", "reflect-failure", "missing-endpoint", "missing-models-url", "wrong-endpoint",
	} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd, err := nodejs.Command(ctx, nodejstest.Fixture(t, "factory_harness_test_driver.cjs"), harness, scenario, string(excludedEnvJSON))
			require.NoError(t, err)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
		})
	}
}

func TestFactoryMCPAdapter(t *testing.T) {
	adapter := loadFactorySample(t).Behaviors.MCP.ConfigAdapter
	for _, scenario := range []string{"success", "invalid-json", "non-http-server", "missing-workspace"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			gateway := `{"mcpServers":{
				"github":{"url":"http://localhost:8080/mcp/github","headers":{"Authorization":"fixture-secret"},"tools":["search"]},
				"safeoutputs":{"url":"http://localhost:8080/mcp/safeoutputs"}
			}}`
			switch scenario {
			case "invalid-json":
				gateway = "{"
			case "non-http-server":
				gateway = `{"mcpServers":{"local":{"command":"node","args":["server.cjs"]}}}`
			}
			gatewayPath := filepath.Join(dir, "gateway.json")
			require.NoError(t, os.WriteFile(gatewayPath, []byte(gateway), 0o600))
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd, err := nodejs.Command(ctx, nodejstest.Inline(t, adapter))
			require.NoError(t, err)
			cmd.Dir = "../../actions/setup/js"
			cmd.Env = []string{
				"PATH=" + os.Getenv("PATH"), "MCP_GATEWAY_OUTPUT=" + gatewayPath,
				"MCP_GATEWAY_DOMAIN=host.docker.internal", "MCP_GATEWAY_PORT=8080",
				`GH_AW_MCP_CLI_SERVERS=["safeoutputs"]`,
			}
			if scenario != "missing-workspace" {
				cmd.Env = append(cmd.Env, "GITHUB_WORKSPACE="+dir)
			}
			output, err := cmd.CombinedOutput()
			assert.NotContains(t, string(output), "fixture-secret")
			if scenario != "success" {
				require.Error(t, err, "%s", output)
				_, statErr := os.Stat(filepath.Join(dir, ".factory", "mcp.json"))
				require.True(t, os.IsNotExist(statErr))
				return
			}
			require.NoError(t, err, "%s", output)
			assert.Empty(t, output)
			configPath := filepath.Join(dir, ".factory", "mcp.json")
			content, err := os.ReadFile(configPath)
			require.NoError(t, err)
			var config struct {
				Servers map[string]map[string]any `json:"mcpServers"`
			}
			require.NoError(t, json.Unmarshal(content, &config))
			require.Len(t, config.Servers, 1)
			assert.Equal(t, map[string]any{
				"type": "http", "url": "http://host.docker.internal:8080/mcp/github",
				"oauth": false, "headers": map[string]any{"Authorization": "fixture-secret"},
			}, config.Servers["github"])
			info, err := os.Stat(configPath)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		})
	}
}
