//go:build !integration && !windows

package workflow

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const langGraphSamplePath = "../../.github/workflows/shared/langgraph.md"

func loadLangGraphSample(t *testing.T) *EngineDefinition {
	t.Helper()
	var frontmatter struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	readConformanceFrontmatter(t, langGraphSamplePath, &frontmatter)
	return &frontmatter.Engine
}

// runPipInstallationStep executes the rendered pip installation step and returns its site-packages directory.
func runPipInstallationStep(t *testing.T, engine *BehaviorDefinedEngine) string {
	t.Helper()
	install := engine.pipInstallation()
	require.NotNil(t, install)
	rendered := engine.buildPipInstallationSteps(install, NewMainEngineRun(&WorkflowData{})).actions()
	require.NotEmpty(t, rendered)
	var steps []struct {
		Run string            `yaml:"run"`
		Env map[string]string `yaml:"env"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(rendered[0], "\n")), &steps))
	require.Len(t, steps, 1)
	cmd := exec.Command("bash", "-c", steps[0].Run)
	cmd.Env = os.Environ()
	cmd.Env = append(cmd.Env, "RUNNER_TEMP="+t.TempDir())
	for name, value := range steps[0].Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	return steps[0].Env["GH_AW_PYTHON_PACKAGES"]
}

func TestLangGraphSampleLock(t *testing.T) {
	def := loadLangGraphSample(t)
	install := def.Behaviors.Installation
	require.NotNil(t, install)
	assert.Equal(t, "pip", install.PackageManager)
	assert.Equal(t, "langgraph", install.PackageName)
	pinned := make(map[string]string)
	for _, requirement := range install.Requirements {
		pinned[normalizePythonPackageName(requirement.Name)] = requirement.Version
	}
	assert.Equal(t, def.Version, pinned["langgraph"])
	for _, pkg := range []string{"langchain-openai", "langchain-anthropic", "langchain-core", "zstandard"} {
		assert.Contains(t, pinned, pkg, "lock must pin %s", pkg)
	}
	_, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
}

func TestLangGraphSampleExecution(t *testing.T) {
	def := loadLangGraphSample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.True(t, def.Experimental)
	assert.False(t, engine.GetCapabilities().MCP)
	assert.True(t, engine.GetCapabilities().MaxTurns)
	args := strings.Join(def.Behaviors.Execution.Args, "\n")
	assert.Contains(t, args, "including any terminal safe output required by")
	assert.Contains(t, args, "workflow's requested incomplete output instead.")
	assert.Contains(t, args, "If already complete, do not repeat any safe output")
	var installation strings.Builder
	for _, step := range engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{})) {
		installation.WriteString(strings.Join(step, "\n") + "\n")
	}
	assert.Contains(t, installation.String(), "--require-hashes")
	assert.Contains(t, installation.String(), "langgraph==1.2.23 --hash=sha256:")
	for _, test := range []struct{ model, provider string }{
		{"copilot/claude-haiku-5.5", "github"},
		{"openai/gpt-4o", "openai"},
		{"anthropic/claude-sonnet-4-5", "anthropic"},
	} {
		t.Run(test.model, func(t *testing.T) {
			data := &WorkflowData{DisplayName: "LangGraph", Model: test.model, Engine: &EngineConfig{Version: def.Version}}
			steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
			require.NotEmpty(t, steps)
			execution := strings.Join(steps[len(steps)-1], "\n")
			assert.Contains(t, execution, "GH_AW_LANGGRAPH_SELECTED_MODEL: \""+test.model+"\"")
			assert.Contains(t, execution, "GH_AW_LLM_PROVIDER: \""+test.provider+"\"")
			assert.Contains(t, execution, `AWF_REFLECT_ENABLED: "1"`)
			assert.Contains(t, execution, "langgraph_harness.cjs")
			assert.Contains(t, execution, "StateGraph(MessagesState)")
			assert.NotContains(t, execution, "print(json.dumps(snapshot)")
		})
	}
}

func langGraphHarnessCommand(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	harness := filepath.Join(dir, "langgraph_harness.cjs")
	require.NoError(t, os.WriteFile(harness, []byte(loadLangGraphSample(t).Behaviors.HarnessScript), 0o600))
	reflectPath, err := filepath.Abs("../../actions/setup/js/awf_reflect.cjs")
	require.NoError(t, err)
	encodedPath, err := json.Marshal(reflectPath)
	require.NoError(t, err)
	source := "module.exports = { ...require(" + string(encodedPath) + `),
fetchAWFReflect: async options => {
  const response = JSON.parse(process.env.LANGGRAPH_TEST_REFLECT);
  if (options.outputPath) require("node:fs").writeFileSync(options.outputPath, JSON.stringify(response.reflectData));
  return response;
} };`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "awf_reflect.cjs"), []byte(source), 0o600))
	cmd := nodejstest.Command(t, harness, args...)
	cmd.Env = append(os.Environ(),
		"GH_AW_LANGGRAPH_SELECTED_MODEL=copilot/test-model", "GH_AW_LLM_PROVIDER=github",
		"GH_AW_MAX_TURNS=20", "AWF_REFLECT_ENABLED=1",
		"GH_AW_PROMPT="+filepath.Join(dir, "prompt with spaces.md"), "GH_AW_ENGINE_CWD=",
		"GITHUB_WORKSPACE="+dir,
		`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"http://localhost:1234/v1/models"}]}}`,
	)
	return cmd
}

func TestLangGraphHarnessRouting(t *testing.T) {
	for _, test := range []struct{ model, provider, client, mapped, base string }{
		{"copilot/claude-haiku-5.5", "github", "openai", "claude-haiku-5.5", "http://localhost:1234/v1"},
		{"openai/gpt-4o", "openai", "openai", "gpt-4o", "http://localhost:1234/v1"},
		{"codex/gpt-5", "openai", "openai", "gpt-5", "http://localhost:1234/v1"},
		{"anthropic/claude-sonnet-4-5", "anthropic", "anthropic", "claude-sonnet-4-5", "http://localhost:1234"},
	} {
		t.Run(test.model, func(t *testing.T) {
			cmd := langGraphHarnessCommand(t, t.TempDir(), "node", "-e",
				`const e=process.env;console.log(JSON.stringify({client:e.GH_AW_LANGGRAPH_CLIENT,model:e.GH_AW_LANGGRAPH_MODEL,base:e.GH_AW_LANGGRAPH_API_BASE,limit:e.GH_AW_LANGGRAPH_STEP_LIMIT,tracing:e.LANGSMITH_TRACING,args:process.argv.slice(1)}))`,
				"literal argument; not a shell command")
			reflection, err := json.Marshal(map[string]any{
				"ok": true, "reflectData": map[string]any{"endpoints": []map[string]any{
					{"provider": test.provider, "configured": true, "models_url": "http://localhost:1234/v1/models"},
				}},
			})
			require.NoError(t, err)
			cmd.Env = append(cmd.Env, "GH_AW_LANGGRAPH_SELECTED_MODEL="+test.model, "GH_AW_LLM_PROVIDER="+test.provider,
				"LANGGRAPH_TEST_REFLECT="+string(reflection))
			output, err := cmd.Output()
			require.NoError(t, err)
			var result struct {
				Client, Model, Base, Limit, Tracing string
				Args                                []string
			}
			require.NoError(t, json.Unmarshal(output, &result))
			assert.Equal(t, test.client, result.Client)
			assert.Equal(t, test.mapped, result.Model)
			assert.Equal(t, test.base, result.Base)
			assert.Equal(t, "20", result.Limit)
			assert.Equal(t, "false", result.Tracing)
			assert.Equal(t, []string{"literal argument; not a shell command"}, result.Args)
		})
	}
}

func TestLangGraphHarnessFailures(t *testing.T) {
	for _, test := range []struct{ name, env, message string }{
		{"no AWF", "AWF_REFLECT_ENABLED=0", "requires the AWF sandbox"},
		{"invalid model", "GH_AW_LANGGRAPH_SELECTED_MODEL=unqualified", "provider/model"},
		{"invalid limit", "GH_AW_MAX_TURNS=0", "positive safe integer"},
		{"unsupported provider", "GH_AW_LLM_PROVIDER=google", "supports copilot"},
		{"reflection failure", `LANGGRAPH_TEST_REFLECT={"ok":false,"reason":"unavailable"}`, "unavailable"},
		{"unconfigured provider", `LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":false,"models_url":"http://localhost:1234/v1/models"}]}}`, "No configured"},
		{"authenticated proxy", "HTTP_PROXY=http://user:do-not-inherit@proxy:3128", "credential-free"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := langGraphHarnessCommand(t, t.TempDir(), "node", "-e", "process.exit(0)")
			cmd.Env = append(cmd.Env, test.env)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			assert.Contains(t, string(output), test.message)
			assert.NotContains(t, string(output), "do-not-inherit")
		})
	}

	t.Run("child exit preserved", func(t *testing.T) {
		cmd := langGraphHarnessCommand(t, t.TempDir(), "node", "-e", "process.exit(7)")
		output, err := cmd.CombinedOutput()
		var exitError *exec.ExitError
		require.ErrorAs(t, err, &exitError)
		assert.Equal(t, 7, exitError.ExitCode())
		assert.Contains(t, string(output), "exit code 7")
	})
}

func TestLangGraphHarnessEnvironment(t *testing.T) {
	cmd := langGraphHarnessCommand(t, t.TempDir(), "node", "-e", `console.log(JSON.stringify(process.env))`)
	cmd.Env = append(cmd.Env,
		"GH_AW_PHASE=agent", "GH_AW_LANGGRAPH_TRAJECTORY=/tmp/gh-aw/agent/langgraph.traj.json",
		"AWF_CLI_PROXY_URL=http://cli-proxy:11000",
		"GH_TOKEN=do-not-inherit", "OPENAI_API_KEY=do-not-inherit", "LANGSMITH_API_KEY=do-not-inherit",
		"FUTURE_SECRET=do-not-inherit", "PYTHONPATH=do-not-inherit")
	output, err := cmd.Output()
	require.NoError(t, err)
	var env map[string]string
	require.NoError(t, json.Unmarshal(output, &env))
	assert.Equal(t, "http://cli-proxy:11000", env["AWF_CLI_PROXY_URL"])
	assert.Equal(t, "/tmp/gh-aw/agent/langgraph.traj.json", env["GH_AW_LANGGRAPH_TRAJECTORY"])
	for _, name := range []string{"GH_TOKEN", "OPENAI_API_KEY", "LANGSMITH_API_KEY", "FUTURE_SECRET", "PYTHONPATH"} {
		assert.NotContains(t, env, name)
	}
}

// TestLangGraphPinnedPackageSmoke installs the real hash-locked wheels and runs
// the agent graph end-to-end against a local OpenAI-compatible mock.
func TestLangGraphPinnedPackageSmoke(t *testing.T) {
	if os.Getenv("GH_AW_LANGGRAPH_REAL_SMOKE") != "1" {
		t.Skip("set GH_AW_LANGGRAPH_REAL_SMOKE=1 to install the hash-locked wheels and exercise a local mock LLM")
	}
	def := loadLangGraphSample(t)
	dir := t.TempDir()
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	packages := runPipInstallationStep(t, engine)

	prompt := "Local LangGraph smoke: print LANGGRAPH_LOCAL_SMOKE and finish."
	require.NoError(t, os.WriteFile(filepath.Join(dir, "prompt with spaces.md"), []byte(prompt), 0o600))
	var mu sync.Mutex
	var bodies []string
	var stopAfterCheck bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		encoded, _ := json.Marshal(request)
		mu.Lock()
		bodies = append(bodies, string(encoded))
		call := len(bodies)
		stop := stopAfterCheck
		mu.Unlock()
		message := map[string]any{"role": "assistant", "content": "Done: LANGGRAPH_LOCAL_SMOKE printed."}
		finish := "stop"
		if call == 1 {
			message = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
				"id": "call_1", "type": "function",
				"function": map[string]string{"name": "run_shell", "arguments": `{"command":"printf 'LANGGRAPH_LOCAL_SMOKE\\n'"}`},
			}}}
			finish = "tool_calls"
		} else if call == 2 {
			message = map[string]any{"role": "assistant", "content": "I'll continue investigating."}
		} else if call == 3 && !stop {
			message = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
				"id": "call_2", "type": "function",
				"function": map[string]string{"name": "run_shell", "arguments": `{"command":"printf 'CONTINUED\\n'"}`},
			}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": fmt.Sprintf("langgraph-%d", call), "object": "chat.completion", "created": 1, "model": "test-model",
			"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": message}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 10, "total_tokens": 20},
		})
	}))
	defer server.Close()

	trajectory := filepath.Join(dir, "agent", "trajectory.json")
	cmd := langGraphHarnessCommand(t, dir, append([]string{"python3"}, def.Behaviors.Execution.Args...)...)
	cmd.Env = append(cmd.Env,
		"GH_AW_ENGINE_VERSION="+def.Version,
		"GH_AW_PYTHON_PACKAGES="+packages,
		"GH_AW_LANGGRAPH_TRAJECTORY="+trajectory,
		fmt.Sprintf(`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"%s/v1/models"}]}}`, server.URL))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	assert.Contains(t, string(output), "LangGraph exit status: Completed")
	assert.NotContains(t, string(output), prompt)
	assert.NotContains(t, string(output), `"messages"`)
	assert.NotContains(t, string(output), "exit code: 0")

	mu.Lock()
	require.Len(t, bodies, 4)
	assert.Contains(t, bodies[0], prompt)
	assert.Contains(t, bodies[0], `"run_shell"`)
	assert.Contains(t, bodies[1], "LANGGRAPH_LOCAL_SMOKE")
	assert.Contains(t, bodies[2], "If already complete, do not repeat any safe output")
	assert.Contains(t, bodies[3], "CONTINUED")
	mu.Unlock()

	info, err := os.Stat(trajectory)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	contents, err := os.ReadFile(trajectory)
	require.NoError(t, err)
	assert.Contains(t, string(contents), `"exit_status": "Completed"`)
	assert.Contains(t, string(contents), "exit code: 0")

	t.Run("max turns enforced", func(t *testing.T) {
		mu.Lock()
		bodies = nil
		mu.Unlock()
		cmd := langGraphHarnessCommand(t, dir, append([]string{"python3"}, def.Behaviors.Execution.Args...)...)
		cmd.Env = append(cmd.Env,
			"GH_AW_MAX_TURNS=1",
			"GH_AW_ENGINE_VERSION="+def.Version,
			"GH_AW_PYTHON_PACKAGES="+packages,
			"GH_AW_LANGGRAPH_TRAJECTORY="+trajectory,
			fmt.Sprintf(`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"%s/v1/models"}]}}`, server.URL))
		output, err := cmd.CombinedOutput()
		require.Error(t, err, "%s", output)
		assert.Contains(t, string(output), "LangGraph exit status: LimitsExceeded")
		mu.Lock()
		assert.Len(t, bodies, 1)
		mu.Unlock()
	})

	t.Run("completion check respects remaining turns", func(t *testing.T) {
		mu.Lock()
		bodies = nil
		mu.Unlock()
		cmd := langGraphHarnessCommand(t, dir, append([]string{"python3"}, def.Behaviors.Execution.Args...)...)
		cmd.Env = append(cmd.Env,
			"GH_AW_MAX_TURNS=3",
			"GH_AW_ENGINE_VERSION="+def.Version,
			"GH_AW_PYTHON_PACKAGES="+packages,
			"GH_AW_LANGGRAPH_TRAJECTORY="+trajectory,
			fmt.Sprintf(`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"%s/v1/models"}]}}`, server.URL))
		output, err := cmd.CombinedOutput()
		require.Error(t, err, "%s", output)
		assert.Contains(t, string(output), "LangGraph exit status: LimitsExceeded")
		mu.Lock()
		assert.Len(t, bodies, 3)
		mu.Unlock()
	})

	t.Run("tool-free completion without safe output is incomplete", func(t *testing.T) {
		mu.Lock()
		bodies = nil
		stopAfterCheck = true
		mu.Unlock()
		safeOutputs := filepath.Join(dir, "safeoutputs.jsonl")
		cmd := langGraphHarnessCommand(t, dir, append([]string{"python3"}, def.Behaviors.Execution.Args...)...)
		cmd.Env = append(cmd.Env,
			"GH_AW_SAFE_OUTPUTS="+safeOutputs,
			"GH_AW_ENGINE_VERSION="+def.Version,
			"GH_AW_PYTHON_PACKAGES="+packages,
			"GH_AW_LANGGRAPH_TRAJECTORY="+trajectory,
			fmt.Sprintf(`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"%s/v1/models"}]}}`, server.URL))
		output, err := cmd.CombinedOutput()
		require.Error(t, err, "%s", output)
		assert.Contains(t, string(output), "LangGraph exit status: Incomplete")
		mu.Lock()
		require.Len(t, bodies, 3)
		assert.Contains(t, bodies[2], "terminal safe output")
		mu.Unlock()
		contents, err := os.ReadFile(trajectory)
		require.NoError(t, err)
		assert.Contains(t, string(contents), `"exit_status": "Incomplete"`)
	})
}
