//go:build !integration && !windows

package workflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func loadGooseSample(t *testing.T) *EngineDefinition {
	t.Helper()
	source, err := os.ReadFile("../../.github/workflows/shared/goose.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(source), "---", 3)
	require.Len(t, parts, 3)
	var frontmatter struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))
	require.NotNil(t, frontmatter.Engine.Behaviors)
	return &frontmatter.Engine
}

func TestGooseSampleExecution(t *testing.T) {
	def := loadGooseSample(t)
	require.Equal(t, "1.54.0", def.Version)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.True(t, engine.GetCapabilities().MCP)
	assert.True(t, engine.GetCapabilities().MaxTurns)
	assert.True(t, engine.GetCapabilities().ToolsAllowlist)
	steps := engine.GetExecutionSteps(&WorkflowData{
		Name: "Goose", Model: "copilot/auto",
		EngineConfig: &EngineConfig{ID: "goose", Version: def.Version, MaxTurns: "30"},
	}, "/tmp/gh-aw/agent-stdio.log")
	execution := strings.Join(steps[len(steps)-1], "\n")
	assert.Contains(t, execution, "GH_AW_ENGINE_VERSION: 1.54.0")
	assert.Contains(t, execution, "GH_AW_MAX_TURNS: 30")
	assert.Contains(t, execution, "GOOSE_MODEL: copilot/auto")
	assert.Contains(t, execution, "GH_AW_LLM_PROVIDER: github")
	assert.Contains(t, execution, "AWF_REFLECT_ENABLED: 1")
	assert.NotContains(t, def.Behaviors.HarnessScript, "172.30.0.30")
	assert.NotContains(t, def.Behaviors.HarnessScript, `"-t", prompt`)
}

func TestGooseReleaseDownloadNetwork(t *testing.T) {
	def := loadGooseSample(t)
	require.Equal(t, []string{
		"host.docker.internal", "github.com", "raw.githubusercontent.com",
		"api.github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com",
	}, def.Behaviors.Network.Defaults)
	source, err := os.ReadFile("../../.github/workflows/shared/goose.md")
	require.NoError(t, err)
	for _, test := range []struct{ name, network string }{
		{"engine defaults", ""},
		{"workflow github ecosystem", "network:\n  allowed: [defaults, github]\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "goose.md"), source, 0o600))
			workflow := "---\non: workflow_dispatch\npermissions:\n  contents: read\n  copilot-requests: write\n" +
				"engine:\n  id: goose\nmodel: copilot/gpt-5.4\nmax-ai-credits: 5\nimports: [goose.md]\n" +
				test.network + "---\nRun the test.\n"
			path := filepath.Join(dir, "test.md")
			require.NoError(t, os.WriteFile(path, []byte(workflow), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(path))
			lock, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
			require.NoError(t, err)
			compiled := string(lock)
			configPath := `> "${RUNNER_TEMP}/gh-aw/awf-config.json"`
			configEnd := strings.Index(compiled, configPath)
			require.NotEqual(t, -1, configEnd, "compiled execution must configure AWF")
			printf := `printf '%s\n' "`
			configStart := strings.LastIndex(compiled[:configEnd], printf)
			require.NotEqual(t, -1, configStart, "compiled execution must write AWF configuration")
			config := compiled[configStart+len(printf) : configEnd]
			config = strings.ReplaceAll(config, `\"`, `"`)
			config = strings.ReplaceAll(config, `\$`, `$`)
			config = strings.TrimSuffix(strings.TrimSpace(config), `"`)
			config = strings.ReplaceAll(config, "${GH_AW_MAX_AI_CREDITS}", "5")
			var awf struct {
				Network struct {
					AllowDomains []string `json:"allowDomains"`
				} `json:"network"`
			}
			require.NoError(t, json.Unmarshal([]byte(config), &awf))
			for _, host := range []string{"github.com", "release-assets.githubusercontent.com"} {
				assert.Contains(t, awf.Network.AllowDomains, host, "both release URL and redirect destination must be explicitly allowed")
			}
			assert.NotContains(t, awf.Network.AllowDomains, "*")
			if test.network == "" {
				assert.NotContains(t, awf.Network.AllowDomains, "*.githubusercontent.com")
			}
		})
	}
}

func TestGooseHarnessReleaseDownloadContract(t *testing.T) {
	def := loadGooseSample(t)
	assert.Contains(t, def.Behaviors.HarnessScript, `"1.54.0": "ab396c95aebbd28b4d38c175234be8d4a3ea0c96e7ccb24c307e4618c9be57e1"`)
	for _, test := range []struct {
		name    string
		version string
		status  string
		message string
	}{
		{"download failure", def.Version, "60", "Goose download failed with exit code 60"},
		{"redirected corrupt archive", def.Version, "0", "Goose download checksum did not match"},
		{"unverified version", "9.9.9", "0", "No verified Goose archive for version 9.9.9"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			tracePath := filepath.Join(dir, "trace.json")
			cmd := gooseReleaseDownloadCommand(t, dir, def.Behaviors.HarnessScript)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TMPDIR=" + dir,
				"GH_AW_ENGINE_VERSION=" + test.version, "TEST_CURL_STATUS=" + test.status, "TEST_TRACE=" + tracePath}
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			assert.Contains(t, string(output), test.message)
			content, err := os.ReadFile(tracePath)
			require.NoError(t, err)
			var calls []struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			}
			require.NoError(t, json.Unmarshal(content, &calls))
			if test.version != def.Version {
				assert.Empty(t, calls, "unverified releases must fail before downloading")
				return
			}
			require.Len(t, calls, 1, "failed download or checksum must prevent extraction and execution")
			assert.Equal(t, "curl", calls[0].Command)
			require.Len(t, calls[0].Args, 7)
			assert.Equal(t, []string{"--fail", "--location", "--silent", "--show-error", "--output"}, calls[0].Args[:5],
				"follow the release redirect without disabling TLS verification")
			assert.Equal(t, "https://github.com/aaif-goose/goose/releases/download/v"+def.Version+"/goose-x86_64-unknown-linux-gnu.tar.gz", calls[0].Args[6])
			_, err = os.Stat(filepath.Dir(calls[0].Args[5]))
			assert.True(t, os.IsNotExist(err), "temporary download must be cleaned up on failure")
		})
	}
}

func gooseReleaseDownloadCommand(t *testing.T, dir, harness string) *exec.Cmd {
	t.Helper()
	harnessPath := filepath.Join(dir, "goose_harness.cjs")
	require.NoError(t, os.WriteFile(harnessPath, []byte(harness), 0o600))
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(filepath.Join(actionsDir, "awf_model_routing.cjs"), filepath.Join(dir, "awf_model_routing.cjs")))
	reflect := `exports.fetchAWFReflect = async () => { throw new Error("unexpected endpoint discovery"); };`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "awf_reflect.cjs"), []byte(reflect), 0o600))
	// Intercept the process boundary, retaining the real harness checksum and cleanup.
	runner := `const fs = require("fs");
const calls = [];
require("child_process").spawnSync = (command, args) => {
  calls.push({command, args});
  if (command !== "curl") throw new Error("unexpected extraction or binary execution");
  const status = Number(process.env.TEST_CURL_STATUS);
  if (status === 0) fs.writeFileSync(args[args.indexOf("--output") + 1], "corrupt redirected archive");
  return {status};
};
process.on("exit", () => fs.writeFileSync(process.env.TEST_TRACE, JSON.stringify(calls)));
process.argv = ["node", process.argv[1], "goose"];
require(process.argv[1]);`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return exec.CommandContext(ctx, "node", "-e", runner, harnessPath)
}

func TestGooseMCPAdapterUsesContainerGateway(t *testing.T) {
	def := loadGooseSample(t)
	dir := t.TempDir()
	adapter := filepath.Join(dir, "adapter.cjs")
	require.NoError(t, os.WriteFile(adapter, []byte(def.Behaviors.MCP.ConfigAdapter), 0o600))
	for _, name := range []string{"convert_gateway_config_shared.cjs", "error_helpers.cjs"} {
		content, err := os.ReadFile(filepath.Join("../../actions/setup/js", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), content, 0o600))
	}
	gateway := filepath.Join(dir, "gateway.json")
	require.NoError(t, os.WriteFile(gateway, []byte(`{"mcpServers":{
		"github":{"url":"http://localhost:8080/mcp/github","headers":{"Authorization":"Bearer test-only"},"tools":["read"]},
		"local":{"command":"node","args":["server.cjs"]},
		"safeoutputs":{"url":"http://localhost:8080/mcp/safeoutputs"}
	}}`), 0o600))

	for _, domain := range []string{"awmg-mcpg", "host.docker.internal"} {
		t.Run(domain, func(t *testing.T) {
			cmd := exec.Command("node", adapter)
			cmd.Env = append(os.Environ(), "MCP_GATEWAY_OUTPUT="+gateway,
				"GITHUB_WORKSPACE="+dir, "MCP_GATEWAY_DOMAIN="+domain,
				"MCP_GATEWAY_HOST_DOMAIN=localhost", "MCP_GATEWAY_PORT=8080",
				`GH_AW_MCP_CLI_SERVERS=["safeoutputs"]`)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			configPath := filepath.Join(dir, ".goose", "mcp.json")
			content, err := os.ReadFile(configPath)
			require.NoError(t, err)
			var config struct {
				Servers map[string]map[string]any `json:"mcpServers"`
			}
			require.NoError(t, json.Unmarshal(content, &config))
			assert.Equal(t, "http://"+domain+":8080/mcp/github", config.Servers["github"]["url"])
			assert.Equal(t, "streamable_http", config.Servers["github"]["type"])
			assert.Equal(t, map[string]any{"Authorization": "Bearer test-only"}, config.Servers["github"]["headers"])
			assert.Equal(t, []any{"read"}, config.Servers["github"]["tools"])
			assert.Equal(t, "stdio", config.Servers["local"]["type"])
			assert.NotContains(t, config.Servers, "safeoutputs")
			stat, err := os.Stat(configPath)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), stat.Mode().Perm())
		})
	}
}

func setupGooseHarness(t *testing.T, dir, mcpConfig string, reflectResult map[string]any) (run func(extra ...string) ([]byte, error), prompt, outputPath string) {
	t.Helper()
	def := loadGooseSample(t)
	harness := filepath.Join(dir, "goose_harness.cjs")
	require.NoError(t, os.WriteFile(harness, []byte(def.Behaviors.HarnessScript), 0o600))
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	writeDeclarativeSelectorFixture(t, dir, actionsDir)
	reflectPath, err := json.Marshal(filepath.Join(actionsDir, "awf_reflect.cjs"))
	require.NoError(t, err)
	reflectJSON, err := json.Marshal(reflectResult)
	require.NoError(t, err)
	reflectSource := "module.exports = { ...require(" + string(reflectPath) + "), fetchAWFReflect: async () => (" + string(reflectJSON) + ") };"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "awf_reflect.cjs"), []byte(reflectSource), 0o600))
	prompt = filepath.Join(dir, "prompt.txt")
	require.NoError(t, os.WriteFile(prompt, []byte("test prompt"), 0o600))
	config := filepath.Join(dir, "mcp.json")
	require.NoError(t, os.WriteFile(config, []byte(mcpConfig), 0o600))
	outputPath = filepath.Join(dir, "output.json")
	binary := filepath.Join(dir, "test-goose")
	fixture := `#!/usr/bin/env node
const fs = require("fs");
if (process.argv.includes("--version")) { console.log("` + def.Version + `"); process.exit(0); }
const configPath = process.env.GOOSE_ADDITIONAL_CONFIG_FILES;
fs.writeFileSync(process.env.TEST_OUTPUT, JSON.stringify({
	args: process.argv.slice(2),
	model: process.env.GOOSE_MODEL,
	provider: process.env.GOOSE_PROVIDER,
	host: process.env.OPENAI_HOST,
	basePath: process.env.OPENAI_BASE_PATH,
	root: process.env.GOOSE_PATH_ROOT,
	keyring: process.env.GOOSE_DISABLE_KEYRING,
	env: {
		GOOSE_THINKING_EFFORT: process.env.GOOSE_THINKING_EFFORT,
		CLAUDE_THINKING_TYPE: process.env.CLAUDE_THINKING_TYPE,
		CLAUDE_THINKING_ENABLED: process.env.CLAUDE_THINKING_ENABLED,
		GEMINI3_THINKING_LEVEL: process.env.GEMINI3_THINKING_LEVEL
	},
	config: JSON.parse(fs.readFileSync(configPath, "utf8")),
	mode: fs.statSync(configPath).mode & 0o777
}));
process.exit(Number(process.env.TEST_EXIT || 0));
`
	require.NoError(t, os.WriteFile(binary, []byte(fixture), 0o700))
	run = func(extra ...string) ([]byte, error) {
		cmd := exec.Command("node", harness, binary)
		cmd.Env = append(os.Environ(),
			"GH_AW_ENGINE_VERSION="+def.Version,
			"GH_AW_MCP_CONFIG="+config,
			"GH_AW_PROMPT="+prompt,
			"GH_AW_TMP_DIR="+dir,
			"AWF_REFLECT_ENABLED=1",
			"GH_AW_LLM_PROVIDER=github",
			"TEST_OUTPUT="+outputPath,
		)
		cmd.Env = append(cmd.Env, extra...)
		return cmd.CombinedOutput()
	}
	return run, prompt, outputPath
}

func TestGooseHarnessCLIContract(t *testing.T) {
	dir := t.TempDir()
	mcpConfig := `{"mcpServers":{
		"github":{"url":"http://awmg-mcpg:8080/mcp/github","headers":{"Authorization":"Bearer test-only"},"tools":["pull_request_read"]},
		"probe":{"url":"http://awmg-mcpg:8080/mcp/probe","tools":["echo"]},
		"local":{"command":"node","args":["a b","quote'","$(not-a-command)"],"env":{"TEST":"a b"}}
	}}`
	baseRun, prompt, outputPath := setupGooseHarness(t, dir, mcpConfig, map[string]any{
		"ok": true,
		"reflectData": map[string]any{
			"endpoints": []any{
				map[string]any{"provider": "copilot", "configured": true, "models_url": "http://test-proxy:10002/models"},
			},
		},
	})
	run := func(extra ...string) ([]byte, error) {
		return baseRun(append([]string{"GOOSE_MODEL=copilot/org/model", "GH_AW_MAX_TURNS=30"}, extra...)...)
	}
	t.Run("headless invocation", func(t *testing.T) {
		output, err := run()
		require.NoError(t, err, "%s", output)
		assert.NotContains(t, string(output), "Bearer test-only")
		content, err := os.ReadFile(outputPath)
		require.NoError(t, err)
		var result struct {
			Args     []string       `json:"args"`
			Model    string         `json:"model"`
			Provider string         `json:"provider"`
			Host     string         `json:"host"`
			BasePath string         `json:"basePath"`
			Root     string         `json:"root"`
			Keyring  string         `json:"keyring"`
			Config   map[string]any `json:"config"`
			Mode     int            `json:"mode"`
		}
		require.NoError(t, json.Unmarshal(content, &result))
		assert.Equal(t, []string{"run", "--no-session", "--with-builtin", "developer", "--output-format", "stream-json", "--max-turns", "30", "--instructions", prompt}, result.Args)
		assert.Equal(t, "org/model", result.Model)
		assert.Equal(t, "openai", result.Provider)
		assert.Equal(t, "http://test-proxy:10002", result.Host)
		assert.Equal(t, "chat/completions", result.BasePath)
		assert.Equal(t, "1", result.Keyring)
		assert.Equal(t, 0o600, result.Mode)
		extensions := result.Config["extensions"].(map[string]any)
		http := extensions["github"].(map[string]any)
		assert.Equal(t, "http://awmg-mcpg:8080/mcp/github", http["uri"])
		assert.Equal(t, map[string]any{"Authorization": "Bearer test-only"}, http["headers"])
		assert.Equal(t, []any{"pull_request_read"}, http["available_tools"])
		probe := extensions["probe"].(map[string]any)
		assert.Equal(t, []any{"echo"}, probe["available_tools"])
		assert.NotContains(t, probe["available_tools"], "excluded", "the runtime probe's excluded tool must not be available")
		local := extensions["local"].(map[string]any)
		assert.Equal(t, "stdio", local["type"])
		assert.Equal(t, []any{"a b", "quote'", "$(not-a-command)"}, local["args"])
		assert.Equal(t, map[string]any{"TEST": "a b"}, local["envs"])
		_, err = os.Stat(filepath.Dir(result.Root))
		assert.True(t, os.IsNotExist(err), "temporary config must be removed")
	})
	t.Run("exit status", func(t *testing.T) {
		output, err := run("TEST_EXIT=7")
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, 7, exit.ExitCode())
		assert.Contains(t, string(output), "Goose execution failed with exit code 7")
	})
	for _, turns := range []string{"0", "-1", "NaN", "4294967296"} {
		t.Run("invalid turns "+turns, func(t *testing.T) {
			output, err := run("GH_AW_MAX_TURNS=" + turns)
			require.Error(t, err)
			assert.Contains(t, string(output), "GH_AW_MAX_TURNS must be a positive 32-bit integer")
		})
	}
	t.Run("missing model", func(t *testing.T) {
		output, err := run("GOOSE_MODEL=")
		require.Error(t, err)
		assert.Contains(t, string(output), "GOOSE_MODEL is required")
	})
	t.Run("version mismatch", func(t *testing.T) {
		output, err := run("GH_AW_ENGINE_VERSION=9.9.9")
		require.Error(t, err)
		assert.Contains(t, string(output), "Goose binary version does not match")
	})
}

func TestGooseStructuredLogParser(t *testing.T) {
	def := loadGooseSample(t)
	script := def.Behaviors.LogParser + `
const fs = require("fs");
console.log(JSON.stringify(parseLog(fs.readFileSync(0, "utf8"))));
`
	log := `[INFO] infrastructure
Warning: Failed to start extension 'broken' (connection error)
{"type":"message","message":{"id":"a","role":"assistant","content":[{"type":"text","text":"Checking"},{"type":"toolRequest","id":"t","toolCall":{"status":"success","value":{"name":"github__pull_request_read","arguments":{"method":"get","pullNumber":42}}}}]}}
{"type":"message","message":{"id":"b","role":"user","content":[{"type":"toolResponse","id":"t","toolResult":{"status":"success","value":{"content":[{"type":"text","text":"PR 42"}]}}}]}}
{"type":"message","message":{"id":"c","role":"assistant","content":[{"type":"text","text":"Done"}]}}
{"type":"complete","input_tokens":123,"output_tokens":45,"cache_read_input_tokens":67}
`
	cmd := exec.Command("node", "-e", script)
	cmd.Dir = "../../actions/setup/js"
	cmd.Stdin = strings.NewReader(log)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var result struct {
		LogEntries  []map[string]any `json:"logEntries"`
		MCPFailures []string         `json:"mcpFailures"`
		MaxTurnsHit bool             `json:"maxTurnsHit"`
	}
	require.NoError(t, json.Unmarshal(output, &result))
	assert.Equal(t, []string{"broken"}, result.MCPFailures)
	assert.False(t, result.MaxTurnsHit)
	require.Len(t, result.LogEntries, 7)
	assert.Contains(t, string(output), `"toolName":"github__pull_request_read"`)
	assert.Contains(t, string(output), `"toolCallId":"t"`)
	data := result.LogEntries[6]["data"].(map[string]any)
	assert.Equal(t, map[string]any{"input_tokens": float64(123), "output_tokens": float64(45), "cache_read_input_tokens": float64(67), "input_tokens_include_cache": true}, data["usage"])
	for _, event := range result.LogEntries {
		assert.Contains(t, event["type"], ".")
		assert.Contains(t, event, "data")
	}
}

func TestGooseDetectionDoesNotInheritCLIVersion(t *testing.T) {
	compiler := NewCompiler()
	compiler.engineCatalog.Register(loadGooseSample(t))
	data := &WorkflowData{
		AI: "goose", Model: "copilot/auto",
		EngineConfig: &EngineConfig{ID: "goose", Version: "1.53.0"},
		SafeOutputs:  &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	for name, steps := range map[string][]string{
		"inline":   compiler.buildDetectionEngineExecutionStep(data),
		"external": compiler.buildInstallDetectionEngineForExternalDetectorStep(data),
	} {
		t.Run(name, func(t *testing.T) {
			content := strings.Join(steps, "")
			assert.Contains(t, content, "Install GitHub Copilot CLI")
			assert.NotContains(t, content, "1.53.0")
		})
	}
	assert.Equal(t, "1.53.0", data.EngineConfig.Version)
}

func TestGooseHarnessTierSelector(t *testing.T) {
	t.Run("selects compatible Chat Completions model over Responses-only model and records aw_session.jsonl", func(t *testing.T) {
		var receivedReq map[string]any
		var receivedMethod, receivedPath string
		var decodeErr error
		var callCount atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount.Add(1)
			receivedMethod = r.Method
			receivedPath = r.URL.Path
			decodeErr = json.NewDecoder(r.Body).Decode(&receivedReq)
			endpoints, _ := receivedReq["endpoints"].([]any)
			// Simulate AWF skipping an ineligible Responses-only first candidate (gpt-6.2-sol)
			// and selecting the highest compatible /chat/completions model with effort omitted.
			w.Header().Set("Content-Type", "application/json")
			for _, ep := range endpoints {
				if ep == "/chat/completions" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status":           "selected",
						"provider":         "copilot",
						"wire_model":       "claude-sonnet-5.5",
						"endpoint":         "/chat/completions",
						"effort":           nil,
						"tier":             "standard",
						"selection_source": "tier_fallback",
					})
					return
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "no_eligible_candidate", "provider": "copilot"})
		}))
		defer srv.Close()

		dir := t.TempDir()
		run, _, outputPath := setupGooseHarness(t, dir, `{"mcpServers":{}}`, map[string]any{
			"ok": true,
			"reflectData": map[string]any{
				"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
				"endpoints": []any{
					map[string]any{"provider": "copilot", "configured": true, "models_url": "http://test-proxy:10002/models"},
				},
			},
		})
		output, err := run(
			"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
			"GOOSE_MODEL=copilot/auto",
			"GOOSE_THINKING_EFFORT=high",
			"CLAUDE_THINKING_TYPE=adaptive",
			"CLAUDE_THINKING_ENABLED=1",
			"GEMINI3_THINKING_LEVEL=high",
		)
		require.NoError(t, err, "%s", output)
		require.Equal(t, int32(1), callCount.Load())
		require.Equal(t, http.MethodPost, receivedMethod)
		require.Equal(t, "/select-model", receivedPath)
		require.NoError(t, decodeErr)
		assert.Equal(t, "copilot", receivedReq["provider"])
		assert.Equal(t, []any{"/chat/completions"}, receivedReq["endpoints"])
		assert.Equal(t, []any{}, receivedReq["supported_efforts"])

		content, err := os.ReadFile(outputPath)
		require.NoError(t, err)
		var result struct {
			Model    string            `json:"model"`
			Provider string            `json:"provider"`
			Host     string            `json:"host"`
			BasePath string            `json:"basePath"`
			Env      map[string]string `json:"env"`
		}
		require.NoError(t, json.Unmarshal(content, &result))
		assert.Equal(t, "claude-sonnet-5.5", result.Model)
		assert.Equal(t, "openai", result.Provider)
		assert.Equal(t, "http://test-proxy:10002", result.Host)
		assert.Equal(t, "chat/completions", result.BasePath)
		for _, key := range []string{"GOOSE_THINKING_EFFORT", "CLAUDE_THINKING_TYPE", "CLAUDE_THINKING_ENABLED", "GEMINI3_THINKING_LEVEL"} {
			assert.NotContains(t, result.Env, key, "tier-selected Goose runs must clear %s", key)
		}

		records := collectUnifiedSessionModelResolution(t, dir, "goose")
		require.Len(t, records, 1)
		assert.Equal(t, map[string]any{
			"engine":           "goose",
			"role":             "main",
			"configured_model": "copilot/auto",
			"resolved_model":   "claude-sonnet-5.5",
			"provider":         "copilot",
			"status":           "resolved",
			"cause":            nil,
			"effort":           nil,
			"tier":             "standard",
			"selection_source": "tier_fallback",
		}, records[0])
	})

	t.Run("fails closed without launching on empty eligible pool, unsupported endpoint, non-null effort, or effort override", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			model     string
			response  map[string]any
			wantCause string
		}{
			{
				name:      "empty eligible pool",
				model:     "copilot/auto",
				response:  map[string]any{"status": "no_eligible_candidate", "provider": "copilot"},
				wantCause: "no_eligible_candidate",
			},
			{
				name:  "out-of-constraint endpoint",
				model: "copilot/auto",
				response: map[string]any{
					"status":           "selected",
					"provider":         "copilot",
					"wire_model":       "gpt-6.2-sol",
					"endpoint":         "/responses",
					"effort":           nil,
					"tier":             "standard",
					"selection_source": "tier_fallback",
				},
				wantCause: "unsupported_endpoint",
			},
			{
				name:  "unexpected non-null effort",
				model: "copilot/auto",
				response: map[string]any{
					"status":           "selected",
					"provider":         "copilot",
					"wire_model":       "gpt-5.4",
					"endpoint":         "/chat/completions",
					"effort":           "medium",
					"tier":             "standard",
					"selection_source": "tier_fallback",
				},
				wantCause: "no_eligible_candidate",
			},
			{
				name:      "explicit effort override rejected",
				model:     "copilot/auto?effort=high",
				response:  map[string]any{"status": "no_eligible_candidate", "provider": "copilot"},
				wantCause: "no_eligible_candidate",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(tc.response)
				}))
				defer srv.Close()

				dir := t.TempDir()
				run, _, outputPath := setupGooseHarness(t, dir, `{"mcpServers":{}}`, map[string]any{
					"ok": true,
					"reflectData": map[string]any{
						"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
						"endpoints": []any{
							map[string]any{"provider": "copilot", "configured": true, "models_url": "http://test-proxy:10002/models"},
						},
					},
				})
				output, err := run("GOOSE_MODEL="+tc.model, "TEST_AWF_REFLECT_URL="+srv.URL+"/reflect")
				require.Error(t, err, "expected failure for %s", tc.name)
				assert.NotEmpty(t, string(output))
				_, statErr := os.Stat(outputPath)
				assert.True(t, os.IsNotExist(statErr), "Goose CLI must not be spawned on selector failure")

				records := collectUnifiedSessionModelResolution(t, dir, "goose")
				require.Len(t, records, 1)
				assert.Equal(t, "goose", records[0]["engine"])
				assert.Equal(t, "failed", records[0]["status"])
				assert.Equal(t, tc.wantCause, records[0]["cause"])
				assert.Nil(t, records[0]["resolved_model"])
			})
		}
	})

	t.Run("bypasses selector for explicit pin, older AWF, disabled catalog, shadowed auto, and non-Copilot provider", func(t *testing.T) {
		var callCount atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount.Add(1)
			http.Error(w, "selector should not be called", http.StatusInternalServerError)
		}))
		defer srv.Close()

		for _, tc := range []struct {
			name        string
			provider    string
			epProvider  string
			modelsURL   string
			model       string
			hasSelector bool
			extraEnv    []string
			wantModel   string
			wantBase    string
		}{
			{
				name: "explicit pin", provider: "github", epProvider: "copilot",
				modelsURL: "http://test-proxy:10002/models", model: "copilot/claude-haiku-5.5",
				hasSelector: true, wantModel: "claude-haiku-5.5", wantBase: "chat/completions",
			},
			{
				name: "older AWF without model_selector", provider: "github", epProvider: "copilot",
				modelsURL: "http://test-proxy:10002/models", model: "copilot/auto",
				hasSelector: false, wantModel: "auto", wantBase: "chat/completions",
			},
			{
				name: "disabled model catalog", provider: "github", epProvider: "copilot",
				modelsURL: "http://test-proxy:10002/models", model: "copilot/auto",
				hasSelector: true, extraEnv: []string{"GH_AW_MODEL_CATALOG=false"}, wantModel: "auto", wantBase: "chat/completions",
			},
			{
				name: "shadowed models.auto", provider: "github", epProvider: "copilot",
				modelsURL: "http://test-proxy:10002/models", model: "copilot/auto",
				hasSelector: true, extraEnv: []string{`GH_AW_MODEL_ALIASES={"auto":["copilot/claude-haiku-5.5"]}`}, wantModel: "auto", wantBase: "chat/completions",
			},
			{
				name: "non-Copilot openai provider", provider: "openai", epProvider: "openai",
				modelsURL: "http://test-proxy:10003/v1/models", model: "openai/auto",
				hasSelector: true, wantModel: "auto", wantBase: "v1/chat/completions",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				reflectData := map[string]any{
					"endpoints": []any{
						map[string]any{"provider": tc.epProvider, "configured": true, "models_url": tc.modelsURL},
					},
				}
				if tc.hasSelector {
					reflectData["model_selector"] = map[string]any{"endpoint": "/select-model", "method": "POST"}
				}
				run, _, outputPath := setupGooseHarness(t, dir, `{"mcpServers":{}}`, map[string]any{
					"ok":          true,
					"reflectData": reflectData,
				})
				output, err := run(append([]string{"GH_AW_LLM_PROVIDER=" + tc.provider, "GOOSE_MODEL=" + tc.model, "TEST_AWF_REFLECT_URL=" + srv.URL + "/reflect"}, tc.extraEnv...)...)
				require.NoError(t, err, "%s", output)
				content, err := os.ReadFile(outputPath)
				require.NoError(t, err)
				var result struct {
					Model    string `json:"model"`
					BasePath string `json:"basePath"`
				}
				require.NoError(t, json.Unmarshal(content, &result))
				assert.Equal(t, tc.wantModel, result.Model)
				assert.Equal(t, tc.wantBase, result.BasePath)
			})
		}
		assert.Equal(t, int32(0), callCount.Load())
	})
}

func TestGooseTierSelectorWorkflowCompilation(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/shared/goose.md")
	require.NoError(t, err)
	workflow := "---\non: workflow_dispatch\npermissions:\n  contents: read\n  copilot-requests: write\n" +
		"engine:\n  id: goose\nmodel: copilot/auto\nmax-ai-credits: 5\nimports: [goose.md]\n---\nRun the test.\n"
	for _, name := range []string{"current definition", "older definition without model-selection"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			enginePath := filepath.Join(dir, "goose.md")
			require.NoError(t, os.WriteFile(enginePath, source, 0o600))
			if name == "older definition without model-selection" {
				require.NoError(t, parser.UpdateWorkflowFrontmatter(enginePath, func(frontmatter map[string]any) error {
					engine, ok := frontmatter["engine"].(map[string]any)
					require.True(t, ok)
					options, ok := engine["options"].(map[string]any)
					require.True(t, ok)
					require.Contains(t, options, "model-selection")
					delete(options, "model-selection")
					if len(options) == 0 {
						delete(engine, "options")
					}
					return nil
				}, false))
			}
			path := filepath.Join(dir, "test.md")
			require.NoError(t, os.WriteFile(path, []byte(workflow), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(path))
			lock, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
			require.NoError(t, err)
			compiled := string(lock)
			assert.Contains(t, compiled, "selectDeclarativeModelFromAWF")
			assert.Contains(t, compiled, "GOOSE_MODEL: copilot/auto")
			assert.Contains(t, compiled, "/tmp/gh-aw/agent/model-resolution.json")
			assert.NotContains(t, compiled, "GH_AW_MODEL_ROUTING")
		})
	}
}
