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
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadCrushSample(t *testing.T) *EngineDefinition {
	t.Helper()
	var sample struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	readConformanceFrontmatter(t, "../../.github/workflows/shared/crush.md", &sample)
	require.NotNil(t, sample.Engine.Behaviors)
	return &sample.Engine
}

func crushHarnessCommand(t *testing.T, directory string, env ...string) *exec.Cmd {
	t.Helper()
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	harness := filepath.Join(directory, "crush_harness.cjs")
	require.NoError(t, os.WriteFile(harness, []byte(loadCrushSample(t).Behaviors.HarnessScript), 0o600))
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	writeDeclarativeSelectorFixture(t, directory, actionsDir)
	encodedPath, err := json.Marshal(filepath.Join(actionsDir, "awf_reflect.cjs"))
	require.NoError(t, err)
	reflectSource := "module.exports = { ...require(" + string(encodedPath) + `),
fetchAWFReflect: async () => JSON.parse(process.env.CRUSH_TEST_REFLECT || "{}") };`
	require.NoError(t, os.WriteFile(filepath.Join(directory, "awf_reflect.cjs"), []byte(reflectSource), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, ".crush.json"), []byte(`{"mcp":{"fixture":{"type":"http","url":"http://127.0.0.1:1/mcp"}},"options":{"disable_metrics":true}}`), 0o600))
	prompt := filepath.Join(directory, "prompt with spaces.txt")
	require.NoError(t, os.WriteFile(prompt, []byte("--help $(not-a-command)\nfixture prompt"), 0o600))
	fixture := filepath.Join(directory, "capture.cjs")
	require.NoError(t, os.WriteFile(fixture, []byte(`
const fs = require("node:fs");
fs.writeFileSync("captured.json", JSON.stringify({
  args: process.argv.slice(2),
  prompt: fs.readFileSync(0, "utf8"),
  config: JSON.parse(fs.readFileSync(".crush.json", "utf8"))
}));
process.exitCode = Number(process.env.CRUSH_TEST_EXIT || 0);
`), 0o600))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	args := append([]string{harness, node, fixture}, loadCrushSample(t).Behaviors.Execution.Args...)
	cmd := exec.CommandContext(ctx, node, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	cmd.Env = append([]string{
		"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "HOME=" + directory,
		"GITHUB_WORKSPACE=" + directory, "GH_AW_PROMPT=" + prompt,
		"OPENAI_API_KEY=fixture-not-a-secret", "ANTHROPIC_API_KEY=fixture-not-a-secret",
	}, env...)
	return cmd
}

func TestCrushSampleProviderExecution(t *testing.T) {
	def := loadCrushSample(t)
	require.Equal(t, "0.98.1", def.Version)
	assert.Contains(t, def.Behaviors.Execution.Args, "--verbose")
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.True(t, engine.GetCapabilities().MCP)
	assert.Contains(t, strings.Join(flattenSteps(engine.GetInstallationSteps(&WorkflowData{
		Name: "Crush", EngineConfig: &EngineConfig{Version: def.Version},
	})), "\n"), "@charmland/crush@0.98.1")
	var unexpectedSelectorCalls atomic.Int32
	unexpectedSelector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unexpectedSelectorCalls.Add(1)
		http.Error(w, "selector should not be called", http.StatusInternalServerError)
	}))
	defer unexpectedSelector.Close()
	for _, test := range []struct {
		name, model, provider, providerType, prefix, key string
		withSelector                                     bool
		extraEnv                                         []string
	}{
		{name: "copilot/gpt-6.1-sol", model: "copilot/gpt-6.1-sol", provider: "github", providerType: "openai", key: "$OPENAI_API_KEY", withSelector: true},
		{name: "copilot/auto", model: "copilot/auto", provider: "github", providerType: "openai-compat", key: "$OPENAI_API_KEY"},
		{name: "copilot/auto disabled catalog", model: "copilot/auto", provider: "github", providerType: "openai-compat", key: "$OPENAI_API_KEY", withSelector: true, extraEnv: []string{"GH_AW_MODEL_CATALOG=false"}},
		{name: "copilot/auto shadowed models.auto", model: "copilot/auto", provider: "github", providerType: "openai-compat", key: "$OPENAI_API_KEY", withSelector: true, extraEnv: []string{`GH_AW_MODEL_ALIASES={"auto":["copilot/gpt-5.6-luna"]}`}},
		{name: "openai/gpt-5.4", model: "openai/gpt-5.4", provider: "openai", providerType: "openai", prefix: "/v1", key: "$OPENAI_API_KEY", withSelector: true},
		{name: "openai/gpt-4o", model: "openai/gpt-4o", provider: "openai", providerType: "openai-compat", prefix: "/v1", key: "$OPENAI_API_KEY", withSelector: true},
		{name: "openai/auto", model: "openai/auto", provider: "openai", providerType: "openai-compat", prefix: "/v1", key: "$OPENAI_API_KEY", withSelector: true},
		{name: "anthropic/claude-sonnet-4.6", model: "anthropic/claude-sonnet-4.6", provider: "anthropic", providerType: "anthropic", key: "$ANTHROPIC_API_KEY", withSelector: true},
		{name: "anthropic/auto", model: "anthropic/auto", provider: "anthropic", providerType: "anthropic", key: "$ANTHROPIC_API_KEY", withSelector: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			aliases := filepath.Join(directory, "hostaliases")
			require.NoError(t, os.WriteFile(aliases, []byte("api-proxy localhost\n"), 0o600))
			reflectData := map[string]any{"endpoints": []any{
				map[string]any{"configured": true, "provider": test.provider, "models_url": "http://api-proxy:10002" + test.prefix + "/models"},
			}}
			if test.withSelector {
				reflectData["model_selector"] = map[string]any{"endpoint": "/select-model", "method": "POST"}
			}
			reflected, err := json.Marshal(map[string]any{"ok": true, "reflectData": reflectData})
			require.NoError(t, err)
			env := append([]string{
				"CRUSH_MODEL=" + test.model, "GH_AW_LLM_PROVIDER=" + test.provider,
				"AWF_REFLECT_ENABLED=1", "GH_AW_TMP_DIR=" + directory,
				"CRUSH_TEST_REFLECT=" + string(reflected), "HOSTALIASES=" + aliases, "TEST_AWF_REFLECT_URL=" + unexpectedSelector.URL + "/reflect",
			}, test.extraEnv...)
			cmd := crushHarnessCommand(t, directory, env...)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			assert.NotContains(t, string(output), "fixture-not-a-secret")
			assert.NotContains(t, string(output), "--help $(not-a-command)")
			assert.Contains(t, string(output), "LLM endpoint discovery complete")
			assert.Contains(t, string(output), "configuration ready (provider type: "+test.providerType+"; MCP servers: 1)")
			assert.Contains(t, string(output), "prompt loaded (")
			assert.Contains(t, string(output), "starting Crush CLI")
			assert.Contains(t, string(output), "Crush CLI finished after ")
			assert.Contains(t, string(output), "(exit: 0; signal: none)")
			var captured struct {
				Args   []string `json:"args"`
				Prompt string   `json:"prompt"`
				Config struct {
					Providers map[string]struct {
						Type   string `json:"type"`
						URL    string `json:"base_url"`
						APIKey string `json:"api_key"`
						Models []struct {
							ID        string `json:"id"`
							CanReason bool   `json:"can_reason"`
						} `json:"models"`
					} `json:"providers"`
					MCP     map[string]any `json:"mcp"`
					Options map[string]any `json:"options"`
				} `json:"config"`
			}
			content, err := os.ReadFile(filepath.Join(directory, "captured.json"))
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(content, &captured))
			provider := captured.Config.Providers["awf-proxy"]
			assert.Equal(t, test.providerType, provider.Type)
			assert.Equal(t, "http://host.docker.internal:10002"+test.prefix, provider.URL)
			assert.Equal(t, test.key, provider.APIKey)
			require.Len(t, provider.Models, 1)
			_, model, ok := strings.Cut(test.model, "/")
			require.True(t, ok)
			assert.Equal(t, model, provider.Models[0].ID)
			assert.False(t, provider.Models[0].CanReason)
			assert.Contains(t, captured.Config.MCP, "fixture")
			assert.Equal(t, true, captured.Config.Options["disable_metrics"])
			assert.Equal(t, []string{"run", "--quiet", "--verbose", "--model", "awf-proxy/" + model}, captured.Args)
			assert.Equal(t, "--help $(not-a-command)\nfixture prompt", captured.Prompt)
			info, err := os.Stat(filepath.Join(directory, ".crush.json"))
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			_, statErr := os.Stat(filepath.Join(directory, "agent", "model-resolution.json"))
			assert.True(t, os.IsNotExist(statErr), "bypassed launches must not write model-resolution.json")
		})
	}
	assert.Equal(t, int32(0), unexpectedSelectorCalls.Load())
}

func TestCrushHarnessDoesNotInheritOpenStdin(t *testing.T) {
	directory := t.TempDir()
	cmd := crushHarnessCommand(t, directory, "CRUSH_MODEL=openai/test-model",
		"GH_AW_LLM_PROVIDER=openai", "OPENAI_BASE_URL=http://127.0.0.1:1/v1")
	prompt := "--help $(not-a-command)\n" + strings.Repeat("large fixture prompt\n", 20000)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "prompt with spaces.txt"), []byte(prompt), 0o600))
	stdin, writer, err := os.Pipe()
	require.NoError(t, err)
	defer stdin.Close()
	defer writer.Close()
	cmd.Stdin = stdin
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var captured struct {
		Args   []string `json:"args"`
		Prompt string   `json:"prompt"`
	}
	content, err := os.ReadFile(filepath.Join(directory, "captured.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(content, &captured))
	assert.Equal(t, prompt, captured.Prompt)
	assert.NotContains(t, strings.Join(captured.Args, " "), prompt)
	assert.NotContains(t, string(output), "$(not-a-command)")
}

func TestCrushHarnessPublishedCLI(t *testing.T) {
	command := os.Getenv("GH_AW_CRUSH_TEST_CLI")
	if command == "" {
		t.Skip("set GH_AW_CRUSH_TEST_CLI to the pinned Crush binary for local mock-provider validation")
	}
	type testCase struct {
		name, configuredModel, wantModel, wantEffort string
		failure, tierSelect                          bool
	}
	cases := []testCase{
		{name: "native MCP and inference", configuredModel: "copilot/auto", wantModel: "auto"},
		{name: "provider rejection", configuredModel: "copilot/auto", wantModel: "auto", failure: true},
	}
	for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", ""} {
		tc := testCase{name: "tier selector/omitted effort", configuredModel: "copilot/auto", wantModel: "gpt-6.1-sol", wantEffort: effort, tierSelect: true}
		if effort != "" {
			tc.name = "tier selector/" + effort
			tc.configuredModel += "?effort=" + effort
		}
		cases = append(cases, tc)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan map[string]any, 20)
			mcpCalls := make(chan string, 20)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				var request map[string]any
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("invalid fixture request: %v", err)
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				if r.URL.Path == "/select-model" {
					w.Header().Set("Content-Type", "application/json")
					var effort any
					if tc.wantEffort != "" {
						effort = tc.wantEffort
					}
					assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{
						"status":           "selected",
						"provider":         "copilot",
						"wire_model":       tc.wantModel,
						"endpoint":         "/chat/completions",
						"effort":           effort,
						"tier":             "standard",
						"selection_source": "tier_fallback",
					}))
					return
				}
				if r.URL.Path == "/mcp" {
					method, _ := request["method"].(string)
					select {
					case mcpCalls <- method:
					default:
						t.Error("offline MCP request budget exceeded")
						http.Error(w, "offline request budget exceeded", http.StatusTooManyRequests)
						return
					}
					if strings.HasPrefix(method, "notifications/") {
						w.WriteHeader(http.StatusAccepted)
						return
					}
					var result any
					switch method {
					case "initialize":
						result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "offline-fixture", "version": "1"}}
					case "tools/list":
						result = map[string]any{"tools": []any{map[string]any{"name": "fixture_check", "description": "Read the offline fixture", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
					case "tools/call":
						params, ok := request["params"].(map[string]any)
						if !assert.True(t, ok, "fixture tool call must have parameters") {
							http.Error(w, "missing tool parameters", http.StatusBadRequest)
							return
						}
						assert.Equal(t, "fixture_check", params["name"])
						assert.Equal(t, map[string]any{}, params["arguments"])
						result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "native MCP verified"}}}
					default:
						result = map[string]any{}
					}
					w.Header().Set("Content-Type", "application/json")
					assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request["id"], "result": result}))
					return
				}
				assert.Equal(t, "/v1/chat/completions", r.URL.Path)
				assert.Equal(t, "Bearer fixture-not-a-secret", r.Header.Get("Authorization"))
				select {
				case requests <- request:
				default:
					t.Error("offline inference request budget exceeded")
					http.Error(w, "offline request budget exceeded", http.StatusTooManyRequests)
					return
				}
				if tc.failure {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					_, err := w.Write([]byte(`{"error":{"message":"offline provider rejection","type":"invalid_request_error"}}`))
					assert.NoError(t, err)
					return
				}
				delta := map[string]any{"role": "assistant", "content": "Crush integration verified"}
				finish := "stop"
				messages, err := json.Marshal(request["messages"])
				if !assert.NoError(t, err) {
					http.Error(w, "invalid fixture messages", http.StatusBadRequest)
					return
				}
				if tools, ok := request["tools"].([]any); ok && !strings.Contains(string(messages), `"role":"tool"`) {
					for _, tool := range tools {
						definition, ok := tool.(map[string]any)
						if !assert.True(t, ok, "tool must be an object") {
							http.Error(w, "invalid fixture tool", http.StatusBadRequest)
							return
						}
						function, ok := definition["function"].(map[string]any)
						if !assert.True(t, ok, "tool must define a function") {
							http.Error(w, "invalid fixture function", http.StatusBadRequest)
							return
						}
						if toolName, ok := function["name"].(string); ok && strings.Contains(toolName, "fixture_check") {
							delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
								"index": 0, "id": "fixture-call", "type": "function", "function": map[string]any{"name": toolName, "arguments": "{}"},
							}}}
							finish = "tool_calls"
							break
						}
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				chunk, err := json.Marshal(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}})
				if !assert.NoError(t, err) {
					return
				}
				_, err = w.Write(append(append([]byte("data: "), chunk...), []byte("\n\ndata: [DONE]\n\n")...))
				assert.NoError(t, err)
			}))
			defer server.Close()

			directory := t.TempDir()
			reflectData := map[string]any{
				"endpoints": []any{map[string]any{"provider": "copilot", "configured": true, "models_url": server.URL + "/v1/models"}},
			}
			if tc.tierSelect {
				reflectData["model_selector"] = map[string]any{"endpoint": "/select-model", "method": "POST"}
			}
			reflectJSON, err := json.Marshal(map[string]any{"ok": true, "reflectData": reflectData})
			require.NoError(t, err)
			cmd := crushHarnessCommand(t, directory, "CRUSH_MODEL="+tc.configuredModel, "GH_AW_LLM_PROVIDER=github",
				"AWF_REFLECT_ENABLED=1", "GH_AW_TMP_DIR="+directory, "CRUSH_DISABLE_DEFAULT_PROVIDERS=1", "CRUSH_DISABLE_PROVIDER_AUTO_UPDATE=1",
				"CRUSH_DISABLE_AUTO_UPDATE=1", "HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1",
				"NO_PROXY=127.0.0.1,localhost", "CRUSH_TEST_REFLECT="+string(reflectJSON), "TEST_AWF_REFLECT_URL="+server.URL+"/reflect")
			cmd.Args = append(cmd.Args[:2], append([]string{command}, loadCrushSample(t).Behaviors.Execution.Args...)...)
			config := loadCrushSample(t).Behaviors.ConfigFile.Content
			var nativeConfig map[string]any
			require.NoError(t, json.Unmarshal([]byte(config), &nativeConfig))
			nativeConfig["mcp"] = map[string]any{"fixture": map[string]any{"type": "http", "url": server.URL + "/mcp"}}
			content, err := json.Marshal(nativeConfig)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(directory, ".crush.json"), content, 0o600))
			stdin, writer, err := os.Pipe()
			require.NoError(t, err)
			defer stdin.Close()
			defer writer.Close()
			cmd.Stdin = stdin
			output, err := cmd.CombinedOutput()
			if tc.failure {
				require.Error(t, err, "%s", output)
				assert.Contains(t, string(output), "offline provider rejection")
			} else {
				require.NoError(t, err, "%s", output)
				assert.Contains(t, string(output), "Crush integration verified")
				assert.Contains(t, string(output), "(exit: 0; signal: none)")
			}
			assert.NotContains(t, string(output), "fixture-not-a-secret")
			assert.NotContains(t, string(output), "--help $(not-a-command)")
			require.NotEmpty(t, requests)
			var transcript strings.Builder
			seenMainRequest := false
			for len(requests) > 0 {
				request := <-requests
				assert.Equal(t, tc.wantModel, request["model"])
				messages, err := json.Marshal(request["messages"])
				require.NoError(t, err)
				// Auxiliary calls can also contain the prompt; only the main agent has tools.
				tools, _ := request["tools"].([]any)
				if tc.tierSelect && len(tools) > 0 && strings.Contains(string(messages), "--help $(not-a-command)") {
					if tc.wantEffort == "" {
						assert.NotContains(t, request, "reasoning_effort")
					} else {
						assert.Equal(t, tc.wantEffort, request["reasoning_effort"])
					}
					seenMainRequest = true
				}
				transcript.Write(messages)
			}
			assert.Contains(t, transcript.String(), "--help $(not-a-command)")
			if tc.tierSelect {
				assert.True(t, seenMainRequest, "expected main inference request")
				records := collectUnifiedSessionModelResolution(t, directory, "crush")
				require.Len(t, records, 1)
				assert.Equal(t, tc.wantModel, records[0]["resolved_model"])
				if tc.wantEffort == "" {
					assert.Nil(t, records[0]["effort"])
				} else {
					assert.Equal(t, tc.wantEffort, records[0]["effort"])
				}
			}
			var methods []string
			for len(mcpCalls) > 0 {
				methods = append(methods, <-mcpCalls)
			}
			assert.Contains(t, methods, "initialize")
			assert.Contains(t, methods, "tools/list")
			if !tc.failure {
				assert.Contains(t, methods, "tools/call")
				assert.Contains(t, transcript.String(), "native MCP verified")
			}
		})
	}
}

func TestCrushHarnessRejectsInvalidConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, model, provider, reflect, want string
	}{
		{"unqualified model", "gpt-5.4", "openai", `{}`, "CRUSH_MODEL must use provider/model format"},
		{"missing provider", "openai/gpt-5.4", "", `{}`, "GH_AW_LLM_PROVIDER is required"},
		{"failed discovery", "openai/gpt-5.4", "openai", `{"ok":false,"reason":"fixture unavailable"}`, "Unable to discover"},
		{"wrong provider", "openai/gpt-5.4", "openai", `{"ok":true,"reflectData":{"endpoints":[{"provider":"anthropic","configured":true,"models_url":"http://127.0.0.1:1/models"}]}}`, "No configured /reflect endpoint found for provider openai"},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			cmd := crushHarnessCommand(t, directory, "CRUSH_MODEL="+test.model,
				"GH_AW_LLM_PROVIDER="+test.provider, "AWF_REFLECT_ENABLED=1", "CRUSH_TEST_REFLECT="+test.reflect)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			assert.Contains(t, string(output), test.want)
			_, err = os.Stat(filepath.Join(directory, "captured.json"))
			assert.True(t, os.IsNotExist(err), "invalid configuration must not launch the CLI")
		})
	}
}

func TestCrushHarnessReportsChildFailure(t *testing.T) {
	cmd := crushHarnessCommand(t, t.TempDir(), "CRUSH_MODEL=openai/gpt-4o",
		"GH_AW_LLM_PROVIDER=openai", "OPENAI_BASE_URL=http://127.0.0.1:1/v1", "CRUSH_TEST_EXIT=7")
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(output), "(exit: 7; signal: none)")
	assert.Contains(t, string(output), "Crush execution failed with exit code 7")
}

func TestCrushMCPAdapter(t *testing.T) {
	directory := t.TempDir()
	gateway := filepath.Join(directory, "gateway.json")
	require.NoError(t, os.WriteFile(gateway, []byte(`{"mcpServers":{
		"github":{"url":"http://old:1/mcp/github","headers":{"Authorization":"Bearer fixture"},"tools":["get_me"]},
		"stdio":{"command":"fixture-server","args":["--fixture"]},
		"safeoutputs":{"url":"http://old:1/mcp/safeoutputs"}
	}}`), 0o600))
	script := loadCrushSample(t).Behaviors.MCP.ConfigAdapter
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", script)
	cmd.Env = []string{"MCP_GATEWAY_OUTPUT=" + gateway, "GITHUB_WORKSPACE=" + directory,
		"MCP_GATEWAY_PORT=1234", `GH_AW_MCP_CLI_SERVERS=["safeoutputs"]`}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	content, err := os.ReadFile(filepath.Join(directory, ".crush.json"))
	require.NoError(t, err)
	var config struct {
		MCP map[string]map[string]any `json:"mcp"`
	}
	require.NoError(t, json.Unmarshal(content, &config))
	assert.Len(t, config.MCP, 2)
	assert.Equal(t, "http://host.docker.internal:1234/mcp/github", config.MCP["github"]["url"])
	assert.Equal(t, "http", config.MCP["github"]["type"])
	assert.Equal(t, map[string]any{"Authorization": "Bearer fixture"}, config.MCP["github"]["headers"])
	assert.NotContains(t, config.MCP["github"], "tools")
	assert.Equal(t, "stdio", config.MCP["stdio"]["type"])
	assert.Equal(t, "fixture-server", config.MCP["stdio"]["command"])
	info, err := os.Stat(filepath.Join(directory, ".crush.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

type capturedCrushLaunch struct {
	Args   []string `json:"args"`
	Config struct {
		Providers map[string]struct {
			Type   string `json:"type"`
			URL    string `json:"base_url"`
			APIKey string `json:"api_key"`
			Models []struct {
				ID                     string   `json:"id"`
				CanReason              bool     `json:"can_reason"`
				ReasoningLevels        []string `json:"reasoning_levels"`
				DefaultReasoningEffort string   `json:"default_reasoning_effort"`
			} `json:"models"`
		} `json:"providers"`
		Models map[string]map[string]any `json:"models"`
	} `json:"config"`
}

func readCapturedCrushLaunch(t *testing.T, directory string) capturedCrushLaunch {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(directory, "captured.json"))
	require.NoError(t, err)
	var captured capturedCrushLaunch
	require.NoError(t, json.Unmarshal(content, &captured))
	return captured
}

func TestCrushHarnessTierSelector(t *testing.T) {
	t.Run("binds selected /chat/completions endpoint even for Responses-capable model ID and records aw_session.jsonl", func(t *testing.T) {
		type selectorRequest struct {
			method, path string
			body         map[string]any
			decodeErr    error
		}
		var received atomic.Pointer[selectorRequest]
		var callCount atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount.Add(1)
			request := selectorRequest{method: r.Method, path: r.URL.Path}
			request.decodeErr = json.NewDecoder(r.Body).Decode(&request.body)
			received.Store(&request)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":           "selected",
				"provider":         "copilot",
				"wire_model":       "gpt-6.1-sol",
				"endpoint":         "/chat/completions",
				"effort":           "high",
				"tier":             "standard",
				"selection_source": "tier_fallback",
			})
		}))
		defer srv.Close()

		dir := t.TempDir()
		reflectJSON, err := json.Marshal(map[string]any{
			"ok": true,
			"reflectData": map[string]any{
				"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
				"endpoints": []any{
					map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
				},
			},
		})
		require.NoError(t, err)
		cmd := crushHarnessCommand(t, dir,
			"CRUSH_MODEL=copilot/auto?effort=high",
			"GH_AW_LLM_PROVIDER=github",
			"AWF_REFLECT_ENABLED=1",
			"GH_AW_TMP_DIR="+dir,
			"CRUSH_TEST_REFLECT="+string(reflectJSON),
			"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.Equal(t, int32(1), callCount.Load())
		request := received.Load()
		require.NotNil(t, request)
		require.Equal(t, http.MethodPost, request.method)
		require.Equal(t, "/select-model", request.path)
		require.NoError(t, request.decodeErr)
		assert.Equal(t, "copilot", request.body["provider"])
		assert.Equal(t, []any{"/chat/completions"}, request.body["endpoints"])
		assert.Equal(t, []any{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, request.body["supported_efforts"])
		assert.Equal(t, "high", request.body["effort_override"])

		captured := readCapturedCrushLaunch(t, dir)
		providerCfg := captured.Config.Providers["awf-proxy"]
		// gpt-6.1-sol also exists on /responses, but the selected /chat/completions endpoint must win over model-name heuristics.
		assert.Equal(t, "openai-compat", providerCfg.Type)
		assert.Equal(t, "http://localhost:43123", providerCfg.URL)
		assert.Equal(t, "$OPENAI_API_KEY", providerCfg.APIKey)
		require.Len(t, providerCfg.Models, 1)
		assert.Equal(t, "gpt-6.1-sol", providerCfg.Models[0].ID)
		assert.True(t, providerCfg.Models[0].CanReason)
		assert.Equal(t, []string{"high"}, providerCfg.Models[0].ReasoningLevels)
		assert.Equal(t, "high", providerCfg.Models[0].DefaultReasoningEffort)
		assert.Equal(t, map[string]any{
			"provider":         "awf-proxy",
			"model":            "gpt-6.1-sol",
			"reasoning_effort": "high",
		}, captured.Config.Models["large"])
		assert.Equal(t, []string{"run", "--quiet", "--verbose", "--model", "awf-proxy/gpt-6.1-sol", "--reasoning-effort", "high"}, captured.Args)

		records := collectUnifiedSessionModelResolution(t, dir, "crush")
		require.Len(t, records, 1)
		assert.Equal(t, map[string]any{
			"engine":           "crush",
			"role":             "main",
			"configured_model": "copilot/auto?effort=high",
			"resolved_model":   "gpt-6.1-sol",
			"provider":         "copilot",
			"status":           "resolved",
			"cause":            nil,
			"effort":           "high",
			"tier":             "standard",
			"selection_source": "tier_fallback",
		}, records[0])
	})

	t.Run("omits reasoning effort cleanly when selector returns null effort", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":           "selected",
				"provider":         "copilot",
				"wire_model":       "gpt-5.4-mini",
				"endpoint":         "/chat/completions",
				"effort":           nil,
				"tier":             "lightweight",
				"selection_source": "tier_fallback",
			})
		}))
		defer srv.Close()

		dir := t.TempDir()
		reflectJSON, err := json.Marshal(map[string]any{
			"ok": true,
			"reflectData": map[string]any{
				"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
				"endpoints": []any{
					map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
				},
			},
		})
		require.NoError(t, err)
		cmd := crushHarnessCommand(t, dir,
			"CRUSH_MODEL=copilot/auto",
			"GH_AW_LLM_PROVIDER=github",
			"AWF_REFLECT_ENABLED=1",
			"GH_AW_TMP_DIR="+dir,
			"CRUSH_TEST_REFLECT="+string(reflectJSON),
			"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
		)
		// Seed a stale reasoning_effort in .crush.json to verify the harness replaces models.large cleanly.
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".crush.json"), []byte(`{"mcp":{"fixture":{"type":"http","url":"http://127.0.0.1:1/mcp"}},"models":{"large":{"provider":"awf-proxy","model":"stale","reasoning_effort":"high"}}}`), 0o600))
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)

		captured := readCapturedCrushLaunch(t, dir)
		providerCfg := captured.Config.Providers["awf-proxy"]
		assert.Equal(t, "openai-compat", providerCfg.Type)
		require.Len(t, providerCfg.Models, 1)
		assert.Equal(t, "gpt-5.4-mini", providerCfg.Models[0].ID)
		assert.False(t, providerCfg.Models[0].CanReason)
		assert.Empty(t, providerCfg.Models[0].ReasoningLevels)
		assert.Empty(t, providerCfg.Models[0].DefaultReasoningEffort)
		assert.Equal(t, map[string]any{"provider": "awf-proxy", "model": "gpt-5.4-mini"}, captured.Config.Models["large"])
		assert.Equal(t, []string{"run", "--quiet", "--verbose", "--model", "awf-proxy/gpt-5.4-mini"}, captured.Args)

		records := collectUnifiedSessionModelResolution(t, dir, "crush")
		require.Len(t, records, 1)
		assert.Equal(t, "gpt-5.4-mini", records[0]["resolved_model"])
		assert.Nil(t, records[0]["effort"])
	})

	t.Run("fails closed and records failed provenance on out-of-constraint endpoint or empty pool", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			response  map[string]any
			wantCause string
		}{
			{
				name: "out-of-constraint endpoint",
				response: map[string]any{
					"status":           "selected",
					"provider":         "copilot",
					"wire_model":       "gpt-6.2-sol",
					"endpoint":         "/responses",
					"effort":           "medium",
					"tier":             "standard",
					"selection_source": "tier_fallback",
				},
				wantCause: "unsupported_endpoint",
			},
			{
				name: "empty eligible pool",
				response: map[string]any{
					"status":   "no_eligible_candidate",
					"provider": "copilot",
				},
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
				reflectJSON, err := json.Marshal(map[string]any{
					"ok": true,
					"reflectData": map[string]any{
						"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
						"endpoints": []any{
							map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
						},
					},
				})
				require.NoError(t, err)
				cmd := crushHarnessCommand(t, dir,
					"CRUSH_MODEL=copilot/auto",
					"GH_AW_LLM_PROVIDER=github",
					"AWF_REFLECT_ENABLED=1",
					"GH_AW_TMP_DIR="+dir,
					"CRUSH_TEST_REFLECT="+string(reflectJSON),
					"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
				)
				output, err := cmd.CombinedOutput()
				require.Error(t, err, "%s", output)
				_, statErr := os.Stat(filepath.Join(dir, "captured.json"))
				assert.True(t, os.IsNotExist(statErr), "failed tier selection must not launch Crush CLI")

				records := collectUnifiedSessionModelResolution(t, dir, "crush")
				require.Len(t, records, 1)
				assert.Equal(t, "failed", records[0]["status"])
				assert.Equal(t, tc.wantCause, records[0]["cause"])
				assert.Nil(t, records[0]["resolved_model"])
			})
		}
	})
}

func TestCrushTierSelectorCompilerIntegration(t *testing.T) {
	def := loadCrushSample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	data := &WorkflowData{
		Name:          "Crush Auto",
		Model:         "copilot/auto",
		EngineConfig:  &EngineConfig{ID: "crush", Version: def.Version, ModelCatalogDisabled: true},
		ModelMappings: map[string][]string{"auto": {"copilot/gpt-5.6-luna"}},
	}
	steps := engine.GetExecutionSteps(data, "/tmp/gh-aw/agent-stdio.log")
	require.NotEmpty(t, steps)
	execution := strings.Join(steps[len(steps)-1], "\n")
	assert.Contains(t, execution, "GH_AW_MODEL_CATALOG:")
	assert.Contains(t, execution, "GH_AW_MODEL_ALIASES:")

	compiler := NewCompiler()
	artifactPaths := compiler.collectArtifactPaths(data, engine, "/tmp/gh-aw/agent-stdio.log", nil)
	assert.Contains(t, artifactPaths, "/tmp/gh-aw/agent/model-resolution.json")
}

func TestCrushTaskRoutingCompileToLaunch(t *testing.T) {
	definition, err := os.ReadFile("../../.github/workflows/shared/crush.md")
	require.NoError(t, err)
	const workflow = `---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write
imports: [shared/crush.md]
engine:
  id: crush
model: router
`
	compile := func(t *testing.T, source, extra string) defaultRoutingCompilation {
		t.Helper()
		return compileDefaultRoutingFiles(t, map[string]string{
			"main.md":         workflow + extra + "---\nFix the failing test.\n",
			"shared/crush.md": source,
		})
	}
	compiled := compile(t, string(definition), "")
	require.NoError(t, compiled.err)
	proxy := agentAWFConfigFromLock(t, []byte(compiled.lock))["apiProxy"].(map[string]any)
	routing := proxy["routing"].(map[string]any)
	assert.Equal(t, []any{"/chat/completions"}, routing["endpoints"])
	assert.Equal(t, []any{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, routing["supportedEfforts"])
	env := agentExecutionEnv(t, compiled.lock)
	assert.Equal(t, "1", env["GH_AW_MODEL_ROUTING"])
	assert.NotContains(t, env, "CRUSH_MODEL")

	t.Run("rejects incompatible workflows", func(t *testing.T) {
		legacy := strings.Replace(string(definition), "    capabilities:\n      task-model-routing: true\n", "", 1)
		require.ErrorContains(t, compile(t, legacy, "").err, "routing-capable Crush definition")
		require.ErrorContains(t, compile(t, string(definition), "env:\n  GH_AW_LLM_PROVIDER: openai\n").err, "requires GitHub Copilot inference")
		require.ErrorContains(t, compile(t, string(definition), "sandbox:\n  agent:\n    id: awf\n    version: v0.29.21\n").err, "AWF and an apiProxy image at v0.29.22 or newer")
	})

	for _, tc := range []struct {
		name, endpoint, wantError string
		effort                    any
	}{
		{name: "binds Chat rather than Responses for a GPT model", endpoint: "/chat/completions", effort: "high"},
		{name: "omits effort when AWF leaves it unset", endpoint: "/chat/completions"},
		{name: "rejects a Responses choice", endpoint: "/responses", wantError: "not supported by this engine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var selectorCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				selectorCalls.Add(1)
				http.Error(w, "unexpected request for a routed launch", http.StatusBadRequest)
			}))
			defer server.Close()
			const model = "gpt-6.1-sol"
			reflected, err := json.Marshal(map[string]any{
				"ok": true, "reflectData": map[string]any{
					"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
					"endpoints": []any{map[string]any{
						"provider": "copilot", "configured": true, "models_url": server.URL + "/v1/models",
						"models": []string{model},
					}},
					"routing": map[string]any{"status": "selected", "selection": map[string]any{
						"provider": "copilot", "model": "github-copilot/" + model,
						"wire_model": model, "effort": tc.effort, "endpoint": tc.endpoint,
					}},
				},
			})
			require.NoError(t, err)
			dir := t.TempDir()
			cmd := crushHarnessCommand(t, dir,
				"GH_AW_MODEL_ROUTING="+env["GH_AW_MODEL_ROUTING"],
				"GH_AW_LLM_PROVIDER="+env["GH_AW_LLM_PROVIDER"],
				"AWF_REFLECT_ENABLED="+env["AWF_REFLECT_ENABLED"],
				"GH_AW_TMP_DIR="+dir, "CRUSH_TEST_REFLECT="+string(reflected),
				"TEST_AWF_REFLECT_URL="+server.URL+"/reflect",
			)
			output, err := cmd.CombinedOutput()
			require.Zero(t, selectorCalls.Load())
			if tc.wantError != "" {
				require.Error(t, err, "%s", output)
				require.Contains(t, string(output), tc.wantError)
				require.NoFileExists(t, filepath.Join(dir, "captured.json"))
				return
			}
			require.NoError(t, err, "%s", output)

			launch := readCapturedCrushLaunch(t, dir)
			provider := launch.Config.Providers["awf-proxy"]
			assert.Equal(t, "openai-compat", provider.Type)
			assert.Equal(t, server.URL+"/v1", provider.URL)
			require.Len(t, provider.Models, 1)
			assert.Equal(t, model, provider.Models[0].ID)
			assert.Equal(t, tc.effort != nil, provider.Models[0].CanReason)
			wantArgs := []string{"run", "--quiet", "--verbose", "--model", "awf-proxy/" + model}
			wantLarge := map[string]any{"provider": "awf-proxy", "model": model}
			if effort, ok := tc.effort.(string); ok {
				wantArgs = append(wantArgs, "--reasoning-effort", effort)
				wantLarge["reasoning_effort"] = effort
				assert.Equal(t, []string{effort}, provider.Models[0].ReasoningLevels)
			}
			assert.Equal(t, wantArgs, launch.Args)
			assert.Equal(t, wantLarge, launch.Config.Models["large"])

			outcomes := collectUnifiedSessionEventData(t, dir, "crush", "model_routing.outcome")
			require.Len(t, outcomes, 1)
			assert.Equal(t, "selected", outcomes[0]["status"])
			assert.Equal(t, model, outcomes[0]["wireModel"])
			assert.Equal(t, tc.endpoint, outcomes[0]["effectiveEndpoint"])
			assert.Equal(t, tc.effort, outcomes[0]["appliedEffort"])
		})
	}
}
