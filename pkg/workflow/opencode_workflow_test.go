//go:build !integration

package workflow

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func loadOpenCodeSample(t *testing.T) *EngineDefinition {
	t.Helper()
	content, err := os.ReadFile("../../.github/workflows/shared/opencode.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(content), "---", 3)
	require.Len(t, parts, 3)
	var frontmatter struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))
	require.NotNil(t, frontmatter.Engine.Behaviors)
	return &frontmatter.Engine
}

func TestOpenCodeSampleInstallationAndCapabilities(t *testing.T) {
	def := loadOpenCodeSample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.True(t, engine.GetCapabilities().MCP)
	assert.True(t, engine.GetCapabilities().ToolsAllowlist, "configured MCP tools must not be discarded")
	assert.True(t, engine.GetCapabilities().MaxTurns)
	assert.False(t, engine.GetCapabilities().Plugins, "native npm plugins are not Agent Plugins")
	assert.Contains(t, engine.GetAgentManifestFiles(), "opencode.json")
	assert.Contains(t, engine.GetAgentManifestFiles(), "opencode.jsonc")
	assert.Contains(t, engine.GetAgentManifestPathPrefixes(), ".opencode/")

	data := &WorkflowData{
		DisplayName: "OpenCode",
		Model:       "copilot/auto",
		Engine:      &EngineConfig{Version: def.Version},
	}
	steps := strings.Join(flattenSteps(engine.GetInstallationSteps(NewMainEngineRun(data))), "\n")
	assert.Contains(t, steps, "@opencode/cli@"+def.Version)
	assert.Contains(t, steps, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
	assert.Contains(t, steps, "opencode --version")
	assert.NotContains(t, steps, "--ignore-scripts")
	assert.Contains(t, engine.GetMCPConfigAdapterFilename(), "opencode_mcp_config_adapter.cjs")
	assert.Contains(t, engine.GetLogParserScriptSource(), `require("./parse_opencode_log.cjs").parseOpenCodeLog`)
}

func TestOpenCodeSampleVersionOutsideCooldown(t *testing.T) {
	def := loadOpenCodeSample(t)
	require.Equal(t, "2.0.26", def.Version, "update npm publication evidence with the pin")
	publishedAt, err := time.Parse(time.RFC3339, "2026-10-08T19:43:12Z")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(publishedAt), 72*time.Hour)
}

func TestOpenCodeSampleProviderExecution(t *testing.T) {
	def := loadOpenCodeSample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	for _, test := range []struct {
		model    string
		provider string
		secret   string
	}{
		{"copilot/auto", "github", "COPILOT_GITHUB_TOKEN"},
		{"anthropic/claude-sonnet-4-5", "anthropic", "ANTHROPIC_API_KEY"},
		{"openai/gpt-5", "openai", "OPENAI_API_KEY"},
		{"codex/gpt-5", "openai", "CODEX_API_KEY"},
	} {
		t.Run(test.provider+"-"+test.model, func(t *testing.T) {
			data := &WorkflowData{
				DisplayName: "OpenCode",
				Model:       test.model,
				Engine:      &EngineConfig{Version: def.Version},
			}
			steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
			require.NotEmpty(t, steps)
			execution := strings.Join(steps[len(steps)-1], "\n")
			assert.Contains(t, execution, "opencode_harness.cjs")
			assert.Contains(t, execution, "OPENCODE_MODEL: \""+test.model+"\"")
			assert.Contains(t, execution, "GH_AW_LLM_PROVIDER: \""+test.provider+"\"")
			assert.Contains(t, execution, `AWF_REFLECT_ENABLED: "1"`)
			assert.Contains(t, execution, "GH_AW_MAX_TURNS:")
			assert.Contains(t, execution, "--format json")
			assert.Contains(t, execution, "--standalone")
			assert.Contains(t, execution, "--log-level info")
			assert.Contains(t, execution, "--exclude-env "+test.secret)
			assert.NotContains(t, execution, `"$(cat /tmp/gh-aw/aw-prompts/prompt.txt)"`)
			assert.NotContains(t, def.Behaviors.HarnessScript, "172.30.0.30")
		})
	}
}

func TestOpenCodeTierSelectorCompilerWiring(t *testing.T) {
	def := loadOpenCodeSample(t)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	shadowedAuto := BuiltinModelAliases()
	shadowedAuto["auto"] = []string{"copilot/claude-haiku-5.5"}

	data := &WorkflowData{
		DisplayName: "OpenCode Tier Selector",
		Model:       "copilot/auto",
		Engine:      &EngineConfig{ID: "opencode", Version: def.Version, ModelCatalogDisabled: true},
		ModelPolicy: modelpolicy.Resolved{Aliases: shadowedAuto},
	}
	steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
	execStep := strings.Join(steps[len(steps)-1], "\n")
	env := renderedStepEnvByID(t, execStep, "agentic_execution")
	assert.Equal(t, "false", env["GH_AW_MODEL_CATALOG"])
	assert.JSONEq(t, `{"auto":["copilot/claude-haiku-5.5"]}`, env["GH_AW_MODEL_ALIASES"])

	compiler := newJobBuilderCompiler()
	artifacts := compiler.collectPostAgentOutputs(data, engine, "/tmp/gh-aw/agent-stdio.log", nil).artifactPaths
	assert.Contains(t, artifacts, "/tmp/gh-aw/agent/model-resolution.json")
}

func TestOpenCodeTaskRoutingCompiler(t *testing.T) {
	definition, err := os.ReadFile("../../.github/workflows/shared/opencode.md")
	require.NoError(t, err)
	const workflow = "---\non: workflow_dispatch\npermissions:\n  contents: read\n  copilot-requests: write\n" +
		"imports: [shared/opencode.md]\nmodel: router\nengine:\n  id: opencode\n"
	for _, tc := range []struct {
		name, engineFields, wantError string
		oldImport                     bool
	}{
		{name: "supported"},
		{name: "older import", oldImport: true, wantError: "routing-capable OpenCode definition"},
		{name: "native provider", engineFields: "  model-provider: openai\n", wantError: "requires GitHub Copilot inference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := string(definition)
			if tc.oldImport {
				source = strings.Replace(source, "      task-model-routing: true\n", "", 1)
			}
			compiled := compileDefaultRoutingFiles(t, map[string]string{
				"main.md":            workflow + tc.engineFields + "---\nFix the failing test.\n",
				"shared/opencode.md": source,
			})
			if tc.wantError != "" {
				require.ErrorContains(t, compiled.err, tc.wantError)
				return
			}
			require.NoError(t, compiled.err)
			proxy := agentAWFConfigFromLock(t, []byte(compiled.lock))["apiProxy"].(map[string]any)
			routing := proxy["routing"].(map[string]any)
			assert.Equal(t, []any{"/chat/completions"}, routing["endpoints"])
			assert.Equal(t, []any{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, routing["supportedEfforts"])
			env := agentExecutionEnv(t, compiled.lock)
			assert.Equal(t, "1", env["GH_AW_MODEL_ROUTING"])
			assert.Equal(t, "1", env["AWF_REFLECT_ENABLED"])
			assert.Equal(t, "github", env["GH_AW_LLM_PROVIDER"])
			assert.NotContains(t, env, "OPENCODE_MODEL")
		})
	}
}

type openCodeSelectionCase struct {
	name, endpoint, wireModel, wantError string
	effort                               any
	rosterIncludesLead                   bool
}

func TestOpenCodeHarnessModelSelectionUnifiedSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("OpenCode harness fixture invokes an executable script without a shell")
	}
	for _, tc := range []openCodeSelectionCase{
		{name: "tier selector", wireModel: "claude-sonnet-5.5", effort: "medium"},
		{name: "routed effort", endpoint: "/chat/completions", wireModel: "claude-sonnet-5.5", effort: "high", rosterIncludesLead: true},
		{name: "routed omission", endpoint: "/chat/completions", wireModel: "claude-haiku-4.5"},
		{name: "incompatible route", endpoint: "/responses", wireModel: "gpt-6.2-sol", effort: "medium", wantError: "not supported by this engine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testOpenCodeHarnessModelSelection(t, tc)
		})
	}
}

func testOpenCodeHarnessModelSelection(t *testing.T, tc openCodeSelectionCase) {
	t.Helper()
	routed := tc.endpoint != ""
	var receivedReq map[string]any
	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		if routed || r.Method != http.MethodPost || r.URL.Path != "/select-model" {
			http.Error(w, "unexpected proxy request", http.StatusBadRequest)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&receivedReq)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":           "selected",
			"provider":         "copilot",
			"wire_model":       tc.wireModel,
			"endpoint":         "/chat/completions",
			"effort":           tc.effort,
			"tier":             "standard",
			"selection_source": "tier_fallback",
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	writeShim := func(name string) {
		target, err := json.Marshal(filepath.Join(actionsDir, name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("module.exports = require("+string(target)+");\n"), 0o600))
	}
	writeShim("process_runner.cjs")
	writeShim("parse_opencode_log.cjs")
	writeDeclarativeSelectorFixture(t, dir, actionsDir)
	reflectTarget, err := json.Marshal(filepath.Join(actionsDir, "awf_reflect.cjs"))
	require.NoError(t, err)
	reflectStub := "module.exports = { ...require(" + string(reflectTarget) + `),
fetchAWFReflect: async () => JSON.parse(process.env.GH_AW_OPENCODE_TEST_REFLECT || "{}") };`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "awf_reflect.cjs"), []byte(reflectStub), 0o600))

	harnessPath := filepath.Join(dir, "opencode_harness.cjs")
	require.NoError(t, os.WriteFile(harnessPath, []byte(loadOpenCodeSample(t).Behaviors.HarnessScript), 0o600))
	promptPath := filepath.Join(dir, "prompt.md")
	require.NoError(t, os.WriteFile(promptPath, []byte("test prompt"), 0o600))
	capturePath := filepath.Join(dir, "captured.json")
	fakeCLI := filepath.Join(dir, "fake_opencode.cjs")
	require.NoError(t, os.WriteFile(fakeCLI, []byte(`#!/usr/bin/env node
const fs = require("fs");
const args = process.argv.slice(2);
if (args[0] === "session" && args[1] === "export") {
  process.stdout.write(JSON.stringify({ info: { id: "ses" }, messages: [{ type: "assistant", id: "m1", finish: "stop", time: { completed: 1000 } }] }));
  process.exit(0);
}
fs.writeFileSync(process.env.GH_AW_TEST_CAPTURE, JSON.stringify({ args, config: JSON.parse(process.env.OPENCODE_CONFIG_CONTENT) }));
process.stdout.write(JSON.stringify({ type: "step_finish", sessionID: "ses", part: { id: "p1", messageID: "m1", reason: "stop" } }) + "\n");
`), 0o700))

	reflectData := map[string]any{
		"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
		"endpoints": []any{
			map[string]any{"provider": "copilot", "configured": true, "models_url": srv.URL + "/v1/models", "models": []string{tc.wireModel}},
		},
	}
	routingFlag, configuredModel := "0", "copilot/auto"
	if routed {
		routingFlag, configuredModel = "1", ""
		reflectData["routing"] = map[string]any{"status": "selected", "selection": map[string]any{
			"provider": "copilot", "model": "github-copilot/" + tc.wireModel,
			"wire_model": tc.wireModel, "effort": tc.effort, "endpoint": tc.endpoint,
		}}
	}
	reflectJSON, err := json.Marshal(map[string]any{"ok": true, "reflectData": reflectData})
	require.NoError(t, err)

	rosterModels := "fast, helper"
	if tc.rosterIncludesLead {
		rosterModels += ", " + tc.wireModel
	}
	cmd := nodejstest.Command(t, harnessPath, fakeCLI, "run", "--standalone")
	cmd.Env = append(os.Environ(),
		"AWF_REFLECT_ENABLED=1",
		"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
		"GH_AW_TMP_DIR="+dir,
		"GH_AW_PROMPT="+promptPath,
		"GH_AW_MCP_CONFIG=",
		"GH_AW_SAFE_OUTPUTS=",
		"GH_AW_TEST_CAPTURE="+capturePath,
		"GH_AW_OPENCODE_TEST_REFLECT="+string(reflectJSON),
		"GH_AW_MODEL_ROUTING="+routingFlag,
		"OPENCODE_MODEL="+configuredModel,
		"GH_AW_OPENCODE_MODELS="+rosterModels,
		"GH_AW_LLM_PROVIDER=github",
		"GITHUB_WORKSPACE="+dir,
		"GH_AW_ENGINE_CWD="+dir,
	)
	out, err := cmd.CombinedOutput()
	if routed {
		require.Zero(t, callCount.Load(), "task routing must not call /select-model")
	}
	if tc.wantError != "" {
		require.Error(t, err)
		require.Contains(t, string(out), tc.wantError)
		require.NoFileExists(t, capturePath, "must reject before spawning OpenCode")
		return
	}
	require.NoError(t, err, "%s", out)

	capturedBytes, err := os.ReadFile(capturePath)
	require.NoError(t, err)
	var captured struct {
		Args   []string       `json:"args"`
		Config map[string]any `json:"config"`
	}
	require.NoError(t, json.Unmarshal(capturedBytes, &captured))
	leadModel := captured.Config["model"].(string)
	leadProvider, leadWireModel, ok := strings.Cut(leadModel, "/")
	require.True(t, ok)
	assert.Equal(t, tc.wireModel, leadWireModel)
	assert.Equal(t, []string{"run", "--standalone", "--model", leadModel}, captured.Args)
	providers := captured.Config["providers"].(map[string]any)
	awfProxy := providers["awf-proxy"].(map[string]any)
	leadConfig := providers[leadProvider].(map[string]any)
	assert.Equal(t, "@opencode/ai/providers/openai-compatible", leadConfig["package"])
	leadBinding := map[string]any{
		"name":     tc.wireModel,
		"modelID":  tc.wireModel,
		"package":  "@opencode/ai/providers/openai-compatible",
		"settings": map[string]any{"reasoningEffort": tc.effort},
	}
	roster := map[string]any{
		"fast":   map[string]any{"name": "fast"},
		"helper": map[string]any{"name": "helper"},
	}

	if routed {
		assert.NotEqual(t, "awf-proxy", leadProvider, "the route must not inherit repository overrides for awf-proxy")
		assert.Equal(t, map[string]any{tc.wireModel: leadBinding}, leadConfig["models"])
		if tc.rosterIncludesLead {
			roster[tc.wireModel] = map[string]any{"name": tc.wireModel}
		}
		assert.Equal(t, roster, awfProxy["models"])
		outcomes := collectUnifiedSessionEventData(t, dir, "opencode", "model_routing.outcome")
		require.Len(t, outcomes, 1)
		assert.Equal(t, "selected", outcomes[0]["status"])
		assert.Equal(t, tc.wireModel, outcomes[0]["wireModel"])
		assert.Equal(t, tc.endpoint, outcomes[0]["effectiveEndpoint"])
		assert.Equal(t, tc.effort, outcomes[0]["appliedEffort"])
		return
	}
	assert.Equal(t, "awf-proxy", leadProvider)
	roster[tc.wireModel] = leadBinding
	assert.Equal(t, roster, awfProxy["models"])
	require.Equal(t, int32(1), callCount.Load())
	assert.Equal(t, "copilot", receivedReq["provider"])
	assert.Equal(t, []any{"/chat/completions"}, receivedReq["endpoints"])
	resolutionRecords := collectUnifiedSessionModelResolution(t, dir, "opencode")
	require.Len(t, resolutionRecords, 1)
	assert.Equal(t, map[string]any{
		"engine":           "opencode",
		"role":             "main",
		"configured_model": "copilot/auto",
		"resolved_model":   tc.wireModel,
		"provider":         "copilot",
		"status":           "resolved",
		"cause":            nil,
		"effort":           tc.effort,
		"tier":             "standard",
		"selection_source": "tier_fallback",
	}, resolutionRecords[0])
}
