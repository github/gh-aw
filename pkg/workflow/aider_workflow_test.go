//go:build !integration && !windows

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func loadAiderSample(t *testing.T) *EngineDefinition {
	t.Helper()
	sourceContent, err := os.ReadFile("../../.github/workflows/shared/aider.md")
	require.NoError(t, err)
	var frontmatter struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	parts := strings.SplitN(string(sourceContent), "---", 3)
	require.Len(t, parts, 3)
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))
	require.NotNil(t, frontmatter.Engine.Behaviors)
	return &frontmatter.Engine
}

func writeAiderTestOrjsonShim(t *testing.T, packageDir string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(packageDir, "_meteorjson_orjson.py"), []byte("def install():\n    pass\n"), 0o600))
}

func TestAiderNetworkRequiresPackageEcosystemOptIn(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadAiderSample(t))
	require.NoError(t, err)
	for _, test := range []struct {
		name       string
		allowed    []string
		runtimes   map[string]runtimes.Entry
		wantPyPI   bool
		wantOpenAI bool
	}{
		{name: "no opt-in", allowed: []string{}},
		{name: "explicit network opt-in", allowed: []string{"python"}, wantPyPI: true},
		{
			name: "explicit runtime opt-in", allowed: []string{},
			runtimes: map[string]runtimes.Entry{"python": {Version: "3.12"}}, wantPyPI: true,
		},
		{name: "explicit provider domain opt-in", allowed: []string{"api.openai.com"}, wantOpenAI: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			domains := domainSet(t, engine.allowedDomains(NewMainEngineRun(&WorkflowData{
				Model: "openai/gpt-5", EngineConfig: &EngineConfig{},
				Slices: FeatureSlices{
					Network:  NetworkPermissions{Allowed: test.allowed},
					Runtimes: runtimes.Resolved{Merged: test.runtimes},
				},
			})))
			if test.wantOpenAI {
				assert.Contains(t, domains, "api.openai.com")
			} else {
				assert.NotContains(t, domains, "api.openai.com")
			}
			for _, registry := range packageRegistryDomains {
				allowed := false
				for rule := range domains {
					allowed = allowed || awfDomainAllowsHost(rule, registry)
				}
				assert.Equal(t, test.wantPyPI && registry != "registry.npmjs.org" && registry != "registry.npmjs.com",
					allowed, registry)
			}
		})
	}
}

func aiderHarnessCommand(t *testing.T, tempDir, command string, args ...string) *exec.Cmd {
	t.Helper()
	return aiderHarnessCommandWithSource(t, tempDir, loadAiderSample(t).Behaviors.HarnessScript, command, args...)
}

func aiderHarnessCommandWithSource(t *testing.T, tempDir, source, command string, args ...string) *exec.Cmd {
	t.Helper()
	harnessPath := filepath.Join(tempDir, "aider_harness.cjs")
	require.NoError(t, os.WriteFile(harnessPath, []byte(source), 0o600))
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(filepath.Join(actionsDir, "process_runner.cjs"), filepath.Join(tempDir, "process_runner.cjs")))
	writeDeclarativeSelectorFixture(t, tempDir, actionsDir)
	reflectPath, err := json.Marshal(filepath.Join(actionsDir, "awf_reflect.cjs"))
	require.NoError(t, err)
	reflectSource := "const reflect = require(" + string(reflectPath) + `);
module.exports = {
  ...reflect,
  fetchAWFReflect: async options => process.env.GH_AW_AIDER_TEST_REFLECT
    ? JSON.parse(process.env.GH_AW_AIDER_TEST_REFLECT)
    : reflect.fetchAWFReflect({ ...options, reflectUrl: process.env.TEST_AWF_REFLECT_URL,
        outputPath: require("path").join(process.env.GH_AW_TMP_DIR, "awf-reflect.json") }),
};`
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "awf_reflect.cjs"), []byte(reflectSource), 0o600))
	promptPath := filepath.Join(tempDir, "prompt with spaces.md")
	require.NoError(t, os.WriteFile(promptPath, []byte("test prompt"), 0o600))
	cmd := nodejstest.Command(t, harnessPath, append([]string{command}, args...)...)
	cmd.Env = append(os.Environ(),
		"GH_AW_PROMPT="+promptPath, "AIDER_MODEL=openai/test-model",
		"GH_AW_LLM_PROVIDER=openai", "OPENAI_API_KEY=test-key", "AWF_REFLECT_ENABLED=0",
		"GITHUB_WORKSPACE="+tempDir, "GH_AW_ENGINE_CWD="+tempDir, "HOME="+tempDir,
	)
	return cmd
}

func TestAiderHarnessPreservesProcessFailureDetails(t *testing.T) {
	runHarness := func(t *testing.T, command string, exitCode int) string {
		t.Helper()
		cmd := aiderHarnessCommand(t, t.TempDir(), command)
		output, err := cmd.CombinedOutput()
		var exitError *exec.ExitError
		require.ErrorAs(t, err, &exitError)
		assert.Equal(t, exitCode, exitError.ExitCode())
		return string(output)
	}

	tempDir := t.TempDir()
	t.Run("spawn error", func(t *testing.T) {
		assert.Contains(t, runHarness(t, filepath.Join(tempDir, "missing-aider"), 1), "ENOENT")
	})
	exitPath := filepath.Join(tempDir, "exit-aider")
	require.NoError(t, os.WriteFile(exitPath, []byte("#!/bin/sh\nexit 7\n"), 0o700))
	t.Run("exit code", func(t *testing.T) {
		assert.Contains(t, runHarness(t, exitPath, 7), "Aider execution failed with exit code 7")
	})
	signalPath := filepath.Join(tempDir, "signal-aider")
	require.NoError(t, os.WriteFile(signalPath, []byte("#!/bin/sh\nkill -TERM $$\n"), 0o700))
	t.Run("signal", func(t *testing.T) {
		assert.Contains(t, runHarness(t, signalPath, 143), "signal=SIGTERM")
	})
	liteLLMPath := filepath.Join(tempDir, "litellm-aider")
	require.NoError(t, os.WriteFile(liteLLMPath, []byte("#!/bin/sh\necho 'litellm.APIError: unavailable' >&2\n"), 0o700))
	t.Run("LiteLLM error", func(t *testing.T) {
		assert.Contains(t, runHarness(t, liteLLMPath, 1), "Aider execution reported a LiteLLM error")
	})
}

func TestAiderCommandOutputBoundedForModel(t *testing.T) {
	args := loadAiderSample(t).Behaviors.Execution.Args
	require.GreaterOrEqual(t, len(args), 2)
	source := args[1]
	start := strings.Index(source, "def workflow_run_cmd(")
	end := strings.Index(source, "\naider_main.InputOutput =")
	require.GreaterOrEqual(t, start, 0)
	require.Greater(t, end, start)

	script := `import time
from uuid import uuid4

events = []
command_results = []
def emit(kind, data):
    events.append((kind, data))

result = None
def original_run_cmd(*args, **kwargs):
    return result
` + source[start:end] + `
result = (0, "")
assert workflow_run_cmd("empty") == result
assert command_results[-1].endswith("Output: (empty)")

result = (0, "short output")
assert workflow_run_cmd("short") == result
assert events[-1][1]["output"] == result[1]

result = (0, "x" * 4096)
assert workflow_run_cmd("at limit") == result
result = (0, "x" * 4097)
assert "command output truncated" in workflow_run_cmd("over limit")[1]

full = "α" * 2048 + "middle" * 10000 + "ω" * 2048
result = (7, full)
code, output = workflow_run_cmd("large")
assert code == 7
assert output.startswith("α" * 2048)
assert output.endswith("ω" * 2048)
assert "command output truncated" in output
assert "do not treat as complete" in output
assert str(len(full)) in output
assert len(output) < 4200
assert events[-1][1]["output"] == full
assert events[-1][1]["exitCode"] == 7
assert events[-1][1]["success"] is False
`
	output, err := exec.Command("python3", "-c", script).CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func TestAiderCompiledHarnesses(t *testing.T) {
	for _, path := range []string{
		"../../.github/workflows/shared/aider.md",
		"../../.github/workflows/smoke-aider.lock.yml",
		"../../.github/workflows/daily-code-debt-aider.lock.yml",
		"../../.github/workflows/daily-go-test-stubs-aider.lock.yml",
		"../../.github/workflows/engine-conformance-aider.lock.yml",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read Aider workflow file %s: %v", path, err)
		}
		config := string(content)

		for _, expected := range []string{
			`require("./process_runner.cjs")`,
			`require("./awf_model_routing.cjs")`,
			"selectDeclarativeModelFromAWF",
			"fetchAWFReflect({ logger: log })",
			"process.exitCode = result.exitCode",
			"onStdoutLine: observeLine",
			"Aider execution reported a LiteLLM error",
			"base_coder.Coder.get_chat_files_messages = workflow_get_chat_files_messages",
			"No editable files have been added yet. This is expected for this unattended workflow",
		} {
			if !strings.Contains(config, expected) {
				t.Errorf("expected %s to preserve Aider failure detail %q", path, expected)
			}
		}
	}
}

func TestAiderSampleProviderExecution(t *testing.T) {
	def := loadAiderSample(t)
	require.Equal(t, "0.86.2", def.Version)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	assert.False(t, engine.GetCapabilities().MCP)
	assert.Nil(t, def.Behaviors.ConfigFile, "repository Aider configuration must not be overwritten")
	assert.NotContains(t, def.Behaviors.HarnessScript, "172.30.0.30")
	assert.Equal(t, "aider_log_parser", engine.GetLogParserScriptId())
	assert.Contains(t, engine.GetLogParserScriptSource(), "sourceEngine")
	for _, test := range []struct{ model, provider string }{
		{"copilot/auto", "github"},
		{"openai/gpt-5", "openai"},
		{"codex/gpt-5", "openai"},
		{"anthropic/claude-sonnet-4-5", "anthropic"},
	} {
		t.Run(test.model, func(t *testing.T) {
			data := &WorkflowData{Name: "Aider", Model: test.model, EngineConfig: &EngineConfig{Version: def.Version}}
			steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
			require.NotEmpty(t, steps)
			execution := strings.Join(steps[len(steps)-1], "\n")
			assert.Contains(t, execution, "AIDER_MODEL: "+test.model)
			assert.Contains(t, execution, "GH_AW_LLM_PROVIDER: "+test.provider)
			assert.Contains(t, execution, "AWF_REFLECT_ENABLED: 1")
			assert.Contains(t, execution, "aider_harness.cjs")
			assert.NotContains(t, execution, "--openai-api-base")
		})
	}
}

func TestAiderHarnessStreamsLargeOutput(t *testing.T) {
	for _, reportedError := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "early LiteLLM error"}[reportedError], func(t *testing.T) {
			dir := t.TempDir()
			fixture := filepath.Join(dir, "output.cjs")
			source := `process.stdout.write(("x".repeat(1023) + "\n").repeat(2048)); process.stderr.write("stderr preserved\n");`
			if reportedError {
				source = `process.stdout.write("litellm.APIError: unavailable\n");` + source
			}
			require.NoError(t, os.WriteFile(fixture, []byte(source), 0o600))
			cmd := aiderHarnessCommand(t, dir, "node", fixture)
			output, err := cmd.CombinedOutput()
			if reportedError {
				require.Error(t, err)
				assert.Contains(t, string(output), "Aider execution reported a LiteLLM error")
			} else {
				require.NoError(t, err, "%s", output)
			}
			assert.Greater(t, len(output), 2*1024*1024)
			assert.Contains(t, string(output), "stderr preserved")
			assert.NotContains(t, string(output), "ENOBUFS")
		})
	}
}

func TestAiderWorkflowsUseSafeoutputsCLI(t *testing.T) {
	for _, path := range []string{
		"../../.github/workflows/daily-code-debt-aider.md",
		"../../.github/workflows/daily-go-test-stubs-aider.md",
		"../../.github/workflows/smoke-aider.md",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read Aider workflow %s: %v", path, err)
		}
		workflow := string(content)
		if !strings.Contains(workflow, "safeoutputs ") {
			t.Errorf("expected workflow %s to use the safeoutputs CLI", path)
		}
		if strings.Contains(workflow, "GH_AW_SAFE_OUTPUTS") {
			t.Errorf("workflow %s must not write directly to GH_AW_SAFE_OUTPUTS", path)
		}

		lockPath := strings.TrimSuffix(path, ".md") + ".lock.yml"
		lockContent, err := os.ReadFile(lockPath)
		if err != nil {
			t.Fatalf("failed to read Aider lock file %s: %v", lockPath, err)
		}
		lock := string(lockContent)
		_, encoded, found := strings.Cut(lock, "export GH_AW_MCP_CLI_SERVERS='")
		require.True(t, found, "missing MCP CLI mounts in %s", path)
		encoded, _, found = strings.Cut(encoded, "'\n")
		require.True(t, found, "unterminated MCP CLI server list in %s", path)
		var mounted []string
		require.NoError(t, json.Unmarshal([]byte(encoded), &mounted), "invalid MCP CLI server list in %s", path)
		assert.Contains(t, mounted, "safeoutputs", "expected safeoutputs MCP CLI to be mounted for %s", path)
		if strings.Contains(lock, `--mount "${RUNNER_TEMP}/gh-aw/safeoutputs:${RUNNER_TEMP}/gh-aw/safeoutputs:rw"`) {
			t.Errorf("Aider execution must not mount the safe-output directory read-write for %s", path)
		}
	}
}

func TestAiderTierSelectorCompilerWiring(t *testing.T) {
	aiderDef := loadAiderSample(t)
	aiderEngine, err := NewBehaviorDefinedEngine(aiderDef)
	require.NoError(t, err)

	otherEngine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)

	shadowedAuto := BuiltinModelAliases()
	shadowedAuto["auto"] = []string{"copilot/claude-haiku-5.5"}

	data := &WorkflowData{
		Name:         "Aider Tier Selector",
		Model:        "copilot/auto",
		EngineConfig: &EngineConfig{ID: "aider", Version: aiderDef.Version, ModelCatalogDisabled: true},
		Slices:       FeatureSlices{ModelPolicy: modelpolicy.Resolved{Aliases: shadowedAuto}},
	}
	aiderSteps := aiderEngine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
	aiderExec := strings.Join(aiderSteps[len(aiderSteps)-1], "\n")
	assert.Contains(t, aiderExec, "GH_AW_MODEL_CATALOG: false")
	assert.Contains(t, aiderExec, `GH_AW_MODEL_ALIASES: '{"auto":["copilot/claude-haiku-5.5"]}'`)

	// Non-opted-in declarative engines remain unchanged.
	otherData := &WorkflowData{
		Name:         "Other Declarative",
		Model:        "copilot/auto",
		EngineConfig: &EngineConfig{ID: "testharness", ModelCatalogDisabled: true},
		Slices:       FeatureSlices{ModelPolicy: modelpolicy.Resolved{Aliases: shadowedAuto}},
	}
	otherSteps := otherEngine.GetExecutionSteps(NewMainEngineRun(otherData), "/tmp/gh-aw/agent-stdio.log")
	otherExec := strings.Join(otherSteps[len(otherSteps)-1], "\n")
	assert.NotContains(t, otherExec, "GH_AW_MODEL_CATALOG")
	assert.NotContains(t, otherExec, "GH_AW_MODEL_ALIASES")

	compiler := NewCompiler()
	aiderArtifacts := compiler.collectPostAgentOutputs(data, aiderEngine, "/tmp/gh-aw/agent-stdio.log", nil).artifactPaths
	assert.Contains(t, aiderArtifacts, "/tmp/gh-aw/agent/model-resolution.json")
	otherArtifacts := compiler.collectPostAgentOutputs(otherData, otherEngine, "/tmp/gh-aw/agent-stdio.log", nil).artifactPaths
	assert.NotContains(t, otherArtifacts, "/tmp/gh-aw/agent/model-resolution.json")
}

func compileAiderRoutingFixture(t *testing.T, model, engineFields, workflowFields string, legacyImport bool) defaultRoutingCompilation {
	t.Helper()
	definition, err := os.ReadFile("../../.github/workflows/shared/aider.md")
	require.NoError(t, err)
	if legacyImport {
		definition = []byte(strings.Replace(string(definition), "    capabilities:\n      task-model-routing: true\n", "", 1))
	}
	source := "---\non: workflow_dispatch\npermissions:\n  contents: read\n  copilot-requests: write\n" +
		"imports: [shared/aider.md]\nengine:\n  id: aider\n" + engineFields + workflowFields
	if model != "" {
		source += "model: " + model + "\n"
	}
	return compileDefaultRoutingFiles(t, map[string]string{
		"main.md":         source + "---\nFix the failing test.\n",
		"shared/aider.md": string(definition),
	})
}

func TestAiderTaskRoutingCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, model, engineFields, workflowFields, wantError string
		legacyImport                                         bool
	}{
		{name: "older import", model: "router", legacyImport: true, wantError: "routing-capable Aider definition"},
		{name: "non-Copilot", model: "router", engineFields: "  model-provider: openai\n", wantError: "requires GitHub Copilot inference"},
		{name: "provider env override", model: "router", engineFields: "  env:\n    GH_AW_LLM_PROVIDER: openai\n", wantError: "requires GitHub Copilot inference"},
		{name: "provider via workflow env", model: "router", workflowFields: "env:\n  GH_AW_LLM_PROVIDER: openai\n", wantError: "requires GitHub Copilot inference"},
		{name: "custom target", model: "router", engineFields: "  api-target: llm.example.com\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom target via engine env", model: "router", engineFields: "  env:\n    COPILOT_API_TARGET: llm.example.com\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom target via workflow env", model: "router", workflowFields: "env:\n  COPILOT_API_TARGET: llm.example.com\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom base path via workflow env", model: "router", workflowFields: "env:\n  COPILOT_API_BASE_PATH: /custom\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom target via AWF flag", model: "router", workflowFields: "strict: false\nsandbox:\n  agent:\n    args: [--copilot-api-target=custom.example.com]\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom provider URL via workflow env", model: "router", workflowFields: "env:\n  COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\n", wantError: "does not support custom Copilot inference targets"},
		{name: "custom provider URL via sandbox env", model: "router", workflowFields: "strict: false\nsandbox:\n  agent:\n    id: awf\n    env:\n      COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\n", wantError: "does not support custom Copilot inference targets"},
		{name: "disabled catalogue", model: "router", engineFields: "  model-catalog: false\n", wantError: "requires the live model catalogue"},
		{name: "no sandbox", model: "router", workflowFields: "strict: false\nsandbox:\n  agent: false\n", wantError: "requires the AWF firewall"},
		{name: "old AWF", model: "router", workflowFields: "sandbox:\n  agent:\n    id: awf\n    version: v0.29.21\n", wantError: "AWF and an apiProxy image at v0.29.22 or newer"},
		{name: "old proxy", model: "router", workflowFields: "sandbox:\n  agent:\n    id: awf\n    images:\n      api-proxy: ghcr.io/github/gh-aw-firewall/api-proxy:0.29.21@sha256:" + strings.Repeat("0", 64) + "\n", wantError: "AWF and an apiProxy image at v0.29.22 or newer"},
		{name: "nested routing", model: "copilot/auto", engineFields: "  model-routing:\n    goal: cost\n    mode: balanced\n", wantError: "requires an explicit router model"},
		{name: "fixed model ignores routing env override", model: "copilot/claude-sonnet-5.5", engineFields: "  env:\n    GH_AW_MODEL_ROUTING: '1'\n"},
		{name: "old import auto model", model: "copilot/auto", legacyImport: true},
		{name: "auto model", model: "copilot/auto"},
		{name: "omitted model", wantError: "engine.model is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileAiderRoutingFixture(t, tc.model, tc.engineFields, tc.workflowFields, tc.legacyImport)
			if tc.wantError != "" {
				require.ErrorContains(t, compiled.err, tc.wantError)
				return
			}
			require.NoError(t, compiled.err)
			env := agentExecutionEnv(t, compiled.lock)
			require.Equal(t, tc.model, env["AIDER_MODEL"])
			if tc.legacyImport {
				require.NotContains(t, env, "GH_AW_MODEL_ROUTING")
			} else {
				require.Equal(t, "0", env["GH_AW_MODEL_ROUTING"])
			}
			require.NotContains(t, agentAWFConfigFromLock(t, []byte(compiled.lock))["apiProxy"], "routing")
		})
	}
}

func compiledDeclarativeHarness(t *testing.T, lock, filename string) string {
	t.Helper()
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string
			}
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	for _, step := range workflow.Jobs["agent"].Steps {
		if _, heredoc, ok := strings.Cut(step.Run, "/"+filename+"\"\n"); ok {
			source, _, ok := strings.Cut(heredoc, "\n"+harnessScriptHeredocDelimiter)
			require.True(t, ok)
			return source
		}
	}
	t.Fatalf("agent job has no write step for %s", filename)
	return ""
}
