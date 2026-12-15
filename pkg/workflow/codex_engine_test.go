//go:build !integration

package workflow

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodexEngine_ResolveLLMProvider_DefaultOpenAI(t *testing.T) {
	engine := NewCodexEngine()

	asserted := engine.ResolveLLMProvider(NewMainEngineRun(&WorkflowData{EngineConfig: &EngineConfig{ID: "codex"}}))
	if asserted != LLMProviderOpenAI {
		t.Fatalf("expected default model-provider to be openai, got %q", asserted)
	}
}

func TestCodexDaybreakBlue(t *testing.T) {
	t.Setenv("GH_AW_FEATURES", "")
	engine := NewCodexEngine()
	const program = "AWF_OPENAI_CYBER_ACCESS_PROGRAM"
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "codex", Features: map[string]any{}},
		Slices: FeatureSlices{
			Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
		},
	}
	execution := func() string {
		return strings.Join(engine.GetExecutionSteps(NewMainEngineRun(data), "test-log")[0], "\n")
	}
	assert.NotContains(t, execution(), program)
	data.EngineConfig.Features["codex-daybreak-blue"] = true
	const trustedKey = "${{ secrets.OPENAI_TRUSTED_API_KEY }}"
	data.EngineConfig.Env = map[string]string{"CODEX_API_KEY": trustedKey, "OPENAI_API_KEY": trustedKey}
	step := execution()
	assert.Contains(t, step, program+": daybreak_blue")
	assert.Contains(t, step, "CODEX_API_KEY: "+trustedKey)
	assert.Contains(t, step, "OPENAI_API_KEY: "+trustedKey)
	assert.Contains(t, step, "--exclude-env CODEX_API_KEY")
	assert.Contains(t, step, "--exclude-env OPENAI_API_KEY")
	assert.NotContains(t, step, "daybreak=true")

	data.EngineConfig.Features["codex-daybreak-blue"] = "false"
	assert.NotContains(t, execution(), program)
	data.EngineConfig.Features["codex-daybreak-blue"] = false
	assert.NotContains(t, execution(), program)
	data.EngineConfig.Features["codex-daybreak-blue"] = true

	data.EngineConfig.Env = nil
	data.Slices.Network.Firewall.Enabled = false
	assert.NotContains(t, execution(), program)
	data.Slices.Network.Firewall.Enabled = true
	data.EngineConfig.LLMProvider = LLMProviderGitHub
	assert.NotContains(t, execution(), program)
}

func TestCodexEngineFeatures(t *testing.T) {
	tests := []struct {
		name       string
		engine     map[string]any
		wantSchema bool
		wantError  string
	}{
		{name: "enabled", engine: map[string]any{"id": "codex", "features": map[string]any{"codex-daybreak-blue": true}}, wantSchema: true},
		{name: "disabled", engine: map[string]any{"id": "codex", "features": map[string]any{"codex-daybreak-blue": false}}, wantSchema: true},
		{name: "string", engine: map[string]any{"id": "codex", "features": map[string]any{"codex-daybreak-blue": "false"}}, wantError: "must be a boolean"},
		{name: "expression", engine: map[string]any{"id": "codex", "features": map[string]any{"codex-daybreak-blue": "${{ false }}"}}, wantError: "must be a boolean"},
		{name: "other engine", engine: map[string]any{"id": "claude", "features": map[string]any{"codex-daybreak-blue": false}}, wantSchema: true, wantError: "requires engine.id: codex"},
		{name: "other codex feature", engine: map[string]any{"id": "copilot", "features": map[string]any{"codex-future": false}}, wantSchema: true, wantError: "requires engine.id: codex"},
		{name: "other feature", engine: map[string]any{"id": "copilot", "features": map[string]any{"other": true}}, wantSchema: true},
		{name: "invalid features", engine: map[string]any{"id": "codex", "features": "true"}, wantError: "must be an object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{"on": "workflow_dispatch", "engine": tt.engine}, "test.md")
			if tt.wantSchema {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			_, config, _ := NewCompiler().ExtractEngineConfig(map[string]any{"engine": tt.engine})
			err = validateEngineFeatures(config)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
	require.Error(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
		"on": "workflow_dispatch", "engine": "codex", "features": map[string]any{"codex-daybreak-blue": true},
	}, "test.md"))
}

func TestCodexEngineFeaturesParse(t *testing.T) {
	t.Setenv("GH_AW_FEATURES", "codex-daybreak-blue")
	for _, tt := range []struct {
		name      string
		engine    string
		wantError string
	}{
		{name: "enabled", engine: "  id: codex\n  features:\n    codex-daybreak-blue: true\n"},
		{name: "disabled", engine: "  id: codex\n  features:\n    codex-daybreak-blue: false\n"},
		{name: "wrong engine", engine: "  id: claude\n  features:\n    codex-future: false\n", wantError: "requires engine.id: codex"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := NewCompiler().ParseWorkflowString("---\non: workflow_dispatch\nengine:\n"+tt.engine+"---\nTask\n", "test.md")
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.name == "enabled", codexDaybreakBlueEnabled(data))
		})
	}
}

func TestCodexEngineFeaturesCompile(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, "---\non: workflow_dispatch\nengine:\n  id: codex\n  features:\n    codex-daybreak-blue: true\n---\nTask\n")
	assert.Contains(t, lock, "AWF_OPENAI_CYBER_ACCESS_PROGRAM: daybreak_blue")
}

func TestCodexEngine_ResolveLLMProviderFromModel(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name     string
		data     *WorkflowData
		expected LLMProvider
	}{
		{
			name:     "copilot prefix selects GitHub",
			data:     &WorkflowData{Model: "copilot/auto", EngineConfig: &EngineConfig{ID: "codex"}},
			expected: LLMProviderGitHub,
		},
		{
			name:     "concrete copilot model selects GitHub",
			data:     &WorkflowData{Model: "copilot/gpt-5.4", EngineConfig: &EngineConfig{ID: "codex"}},
			expected: LLMProviderGitHub,
		},
		{
			name:     "model matching is case insensitive",
			data:     &WorkflowData{Model: " COPILOT/AUTO ", EngineConfig: &EngineConfig{ID: "codex"}},
			expected: LLMProviderGitHub,
		},
		{
			name:     "other model keeps OpenAI default",
			data:     &WorkflowData{Model: "gpt-5-codex", EngineConfig: &EngineConfig{ID: "codex"}},
			expected: LLMProviderOpenAI,
		},
		{
			name: "explicit provider overrides model",
			data: &WorkflowData{
				Model:        "copilot/auto",
				EngineConfig: &EngineConfig{ID: "codex", LLMProvider: LLMProviderOpenAI},
			},
			expected: LLMProviderOpenAI,
		},
		{
			name:     "unprefixed model keeps OpenAI default",
			data:     &WorkflowData{Model: "copilot-large", EngineConfig: &EngineConfig{ID: "codex"}},
			expected: LLMProviderOpenAI,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if actual := engine.ResolveLLMProvider(NewMainEngineRun(tt.data)); actual != tt.expected {
				t.Fatalf("expected provider %q, got %q", tt.expected, actual)
			}
		})
	}
}

func TestCodexModelID(t *testing.T) {
	tests := map[string]string{
		"copilot/auto":          "auto",
		"copilot/gpt-5.4":       "gpt-5.4",
		"gpt-5-codex":           "gpt-5-codex",
		"openai/gpt-5.3-codex":  "gpt-5.3-codex",
		"OpenAI/gpt-5.2-codex":  "gpt-5.2-codex",
		"anthropic/claude-opus": "anthropic/claude-opus",
	}

	for model, expected := range tests {
		t.Run(model, func(t *testing.T) {
			if actual := codexModelID(model); actual != expected {
				t.Fatalf("expected model ID %q, got %q", expected, actual)
			}
		})
	}
}

func TestCodexEngineCopilotModelUsesGitHubInference(t *testing.T) {
	engine := NewCodexEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/auto",
		EngineConfig: &EngineConfig{ID: "codex"},
		SafeOutputs:  &SafeOutputsConfig{},
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}

	stepContent := strings.Join([]string(engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")[0]), "\n")
	expected := []string{
		`GH_AW_LLM_PROVIDER: github`,
		`AWF_REFLECT_ENABLED: 1`,
		`COPILOT_GITHUB_TOKEN: ${{ secrets.COPILOT_GITHUB_TOKEN }}`,
		constants.CopilotBYOKDummyAPIKeyEnvVar + `: ` + constants.CopilotBYOKDummyAPIKey,
		`export CODEX_API_KEY="$` + constants.CopilotBYOKDummyAPIKeyEnvVar + `"`,
		`GH_AW_MODEL_AGENT_CODEX: auto`,
		`${GH_AW_MODEL_AGENT_CODEX:+ --model "$GH_AW_MODEL_AGENT_CODEX"}`,
	}
	for _, value := range expected {
		if !strings.Contains(stepContent, value) {
			t.Errorf("expected execution step to contain %q, got:\n%s", value, stepContent)
		}
	}
	if strings.Contains(stepContent, "secrets.CODEX_API_KEY") || strings.Contains(stepContent, "secrets.OPENAI_API_KEY") || strings.Contains(stepContent, `OPENAI_API_KEY:`) {
		t.Errorf("GitHub inference must not use OpenAI credentials, got:\n%s", stepContent)
	}

	secrets := engine.GetRequiredSecretNames(NewMainEngineRun(workflowData))
	if len(secrets) != 1 || secrets[0] != "COPILOT_GITHUB_TOKEN" {
		t.Fatalf("expected only COPILOT_GITHUB_TOKEN, got %v", secrets)
	}
}

func TestCodexEngineCopilotModelUsesGitHubActionsToken(t *testing.T) {
	engine := NewCodexEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/auto",
		EngineConfig: &EngineConfig{ID: "codex"},
		Permissions:  NewPermissionsFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite}),
		SafeOutputs:  &SafeOutputsConfig{},
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}

	stepContent := strings.Join([]string(engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")[0]), "\n")
	if !strings.Contains(stepContent, `COPILOT_GITHUB_TOKEN: ${{ github.token }}`) {
		t.Errorf("expected GitHub Actions token for the Copilot provider, got:\n%s", stepContent)
	}
	if !strings.Contains(stepContent, `export CODEX_API_KEY="$`+constants.CopilotBYOKDummyAPIKeyEnvVar+`"`) {
		t.Errorf("expected Codex to use the BYOK sentinel, got:\n%s", stepContent)
	}
	if secrets := engine.GetRequiredSecretNames(NewMainEngineRun(workflowData)); len(secrets) != 0 {
		t.Fatalf("expected no inference secret with copilot-requests permission, got %v", secrets)
	}
	if step := engine.GetSecretValidationStep(workflowData); len(step) != 0 {
		t.Fatalf("expected secret validation to be skipped, got:\n%s", strings.Join(step, "\n"))
	}
}

func TestCodexEngine(t *testing.T) {
	engine := NewCodexEngine()

	// Test basic properties
	if engine.GetID() != "codex" {
		t.Errorf("Expected ID 'codex', got '%s'", engine.GetID())
	}

	if engine.GetDisplayName() != "Codex" {
		t.Errorf("Expected display name 'Codex', got '%s'", engine.GetDisplayName())
	}

	if engine.IsExperimental() {
		t.Error("Codex engine should not be experimental")
	}

	if !engine.GetCapabilities().ToolsAllowlist {
		t.Error("Codex engine should support MCP tools")
	}

	// Test installation steps
	steps := engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{}))
	// Secret validation is now in the activation job; installation has Node.js setup + Install Codex = 2 steps
	expectedStepCount := 2
	if len(steps) != expectedStepCount {
		t.Errorf("Expected %d installation steps, got %d", expectedStepCount, len(steps))
	}

	// Verify first step is Node.js setup
	if len(steps) > 0 && len(steps[0]) > 0 {
		if !strings.Contains(steps[0][0], "Setup Node.js") {
			t.Errorf("Expected first step to contain 'Setup Node.js', got '%s'", steps[0][0])
		}
	}

	// Verify second step is Install Codex CLI
	if len(steps) > 1 && len(steps[1]) > 0 {
		if !strings.Contains(steps[1][0], "Install Codex CLI") {
			t.Errorf("Expected second step to contain 'Install Codex CLI', got '%s'", steps[1][0])
		}
		if !strings.Contains(strings.Join([]string(steps[1]), "\n"), "NPM_CONFIG_MIN_RELEASE_AGE: '3'") {
			t.Errorf("Expected default 3-day npm release-age cooldown for Codex install, got '%s'", strings.Join([]string(steps[1]), "\n"))
		}
	}

	// Test execution steps
	workflowData := &WorkflowData{
		Name: "test-workflow",
	}
	execSteps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	if len(execSteps) != 1 {
		t.Fatalf("Expected 1 step for Codex execution, got %d", len(execSteps))
	}

	// Check the execution step
	stepContent := strings.Join([]string(execSteps[0]), "\n")

	if !strings.Contains(stepContent, "name: Execute Codex CLI") {
		t.Errorf("Expected step name 'Execute Codex CLI' in step content:\n%s", stepContent)
	}

	if strings.Contains(stepContent, "uses:") {
		t.Errorf("Expected no action for Codex (uses command), got step with 'uses:' in:\n%s", stepContent)
	}

	if !strings.Contains(stepContent, "codex") {
		t.Errorf("Expected command to contain 'codex' in step content:\n%s", stepContent)
	}

	if !strings.Contains(stepContent, "command -v node") {
		t.Errorf("Expected command to resolve node via PATH in step content:\n%s", stepContent)
	}

	if !strings.Contains(stepContent, "node runtime missing on this runner — check runtimes.node in workflow YAML") {
		t.Errorf("Expected clear node runtime error guidance in step content:\n%s", stepContent)
	}

	if !strings.Contains(stepContent, "exec") {
		t.Errorf("Expected command to contain 'exec' in step content:\n%s", stepContent)
	}

	if !strings.Contains(stepContent, "test-log") {
		t.Errorf("Expected command to contain log file name in step content:\n%s", stepContent)
	}

	// Check that pipefail is enabled to preserve exit codes
	if !strings.Contains(stepContent, "set -o pipefail") {
		t.Errorf("Expected command to contain 'set -o pipefail' to preserve exit codes in step content:\n%s", stepContent)
	}

	// Check environment variables
	if !strings.Contains(stepContent, "CODEX_API_KEY: ${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}") {
		t.Errorf("Expected CODEX_API_KEY environment variable in step content:\n%s", stepContent)
	}
	if strings.Contains(stepContent, "--exclude-env OPENAI_API_KEY") {
		t.Errorf("OPENAI_API_KEY must remain available to Codex runtime, got:\n%s", stepContent)
	}
	if strings.Contains(stepContent, "--exclude-env CODEX_API_KEY") {
		t.Errorf("CODEX_API_KEY must remain available to Codex runtime, got:\n%s", stepContent)
	}
}

func TestCodexEngineWithVersion(t *testing.T) {
	engine := NewCodexEngine()

	// Test installation steps without version (should use pinned default version)
	stepsNoVersion := engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{}))
	foundNoVersionInstall := false
	expectedPackage := fmt.Sprintf("@openai/codex@%s", constants.DefaultCodexVersion)
	for _, step := range stepsNoVersion {
		for _, line := range step {
			if strings.Contains(line, "npm install") && strings.Contains(line, expectedPackage) {
				foundNoVersionInstall = true
				break
			}
		}
	}
	if !foundNoVersionInstall {
		t.Errorf("Expected npm install command with @%s when no version specified", constants.DefaultCodexVersion)
	}

	// Test installation steps with version
	engineConfig := &EngineConfig{
		ID:      "codex",
		Version: "3.0.1",
	}
	workflowData := &WorkflowData{
		EngineConfig: engineConfig,
	}
	stepsWithVersion := engine.GetInstallationSteps(NewMainEngineRun(workflowData))
	foundVersionInstall := false
	for _, step := range stepsWithVersion {
		for _, line := range step {
			if strings.Contains(line, "npm install") && strings.Contains(line, "@openai/codex@3.0.1") {
				foundVersionInstall = true
				break
			}
		}
	}
	if !foundVersionInstall {
		t.Error("Expected versioned npm install command with @openai/codex@3.0.1")
	}
}

func TestCodexEngineStableReleaseInstallation(t *testing.T) {
	// The verified official codex-npm-0.163.0.tgz manifest retains all six
	// platform aliases. A stale local mirror must not change the installer.
	for _, version := range []string{string(constants.DefaultCodexVersion), "0.162.1", "0.159.3"} {
		t.Run(version, func(t *testing.T) {
			configuredVersion := version
			if version == string(constants.DefaultCodexVersion) {
				configuredVersion = ""
			}
			data := &WorkflowData{EngineConfig: &EngineConfig{ID: "codex", Version: configuredVersion}}
			steps := NewCodexEngine().GetInstallationSteps(NewMainEngineRun(data))
			require.Len(t, steps, 2)
			assert.Contains(t, strings.Join(steps[0], "\n"), "Setup Node.js")
			assert.Contains(t, strings.Join(steps[1], "\n"), "npm install -g @openai/codex@"+version)
			assert.Contains(t, strings.Join(steps[1], "\n"), "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
			assert.Contains(t, strings.Join(steps[1], "\n"), "NPM_CONFIG_MIN_RELEASE_AGE: '3'")

			microVM := strings.Join(generateCodexMicroVMCLIInstallStep(NewMainEngineRun(data)), "\n")
			assert.Contains(t, microVM, `npm install --ignore-scripts --prefix "${RUNNER_TEMP}/gh-aw/engine-cli" @openai/codex@`+version)
			assert.Contains(t, microVM, `ln -sf "../node_modules/.bin/codex" "${RUNNER_TEMP}/gh-aw/engine-cli/bin/codex"`)
			assert.Contains(t, microVM, "NPM_CONFIG_MIN_RELEASE_AGE: '3'")
		})
	}
}

func TestCodexEngineExecutionIncludesGitHubAWPrompt(t *testing.T) {
	engine := NewCodexEngine()

	workflowData := &WorkflowData{
		Name: "test-workflow",
	}

	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/gh-aw/test.log")

	// Should have at least one step
	if len(steps) == 0 {
		t.Error("Expected at least one execution step")
		return
	}

	// Check that GH_AW_PROMPT environment variable is included
	foundPromptEnv := false
	foundMCPConfigEnv := false
	for _, step := range steps {
		stepContent := strings.Join([]string(step), "\n")
		if strings.Contains(stepContent, "GH_AW_PROMPT: /tmp/gh-aw/aw-prompts/prompt.txt") {
			foundPromptEnv = true
		}
		if strings.Contains(stepContent, "GH_AW_MCP_CONFIG: ${{ runner.temp }}/gh-aw/mcp-config/config.toml") {
			foundMCPConfigEnv = true
		}
	}

	if !foundPromptEnv {
		t.Error("Expected GH_AW_PROMPT environment variable in codex execution steps")
	}

	if !foundMCPConfigEnv {
		t.Error("Expected GH_AW_MCP_CONFIG environment variable in codex execution steps")
	}
}

func TestCodexEngineExecutionUsesWritableCodexHome(t *testing.T) {
	engine := NewCodexEngine()

	steps := engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{Name: "test-workflow"}), "/tmp/gh-aw/test.log")
	if len(steps) == 0 {
		t.Fatal("Expected at least one execution step")
	}

	stepContent := strings.Join([]string(steps[0]), "\n")
	if !strings.Contains(stepContent, "CODEX_HOME: /tmp/gh-aw/mcp-config") {
		t.Errorf("Expected CODEX_HOME to use writable /tmp path, got:\n%s", stepContent)
	}
}

func TestCodexEngineExecutionDumpsInternalLogsOnFailure(t *testing.T) {
	engine := NewCodexEngine()

	if got, want := engine.GetInternalLogsDir(), constants.TmpMcpConfigDir+"/logs"; got != want {
		t.Errorf("Expected GetInternalLogsDir() to return %q, got %q", want, got)
	}

	t.Run("without firewall", func(t *testing.T) {
		steps := engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{Name: "test-workflow"}), "/tmp/gh-aw/test.log")
		if len(steps) != 1 {
			t.Fatalf("Expected a single execution step (internal log rendering is handled by the shared detect-agent-errors step), got %d steps", len(steps))
		}
	})

	t.Run("with firewall", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:   "test-workflow",
			Slices: FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/gh-aw/test.log")
		if len(steps) != 1 {
			t.Fatalf("Expected a single execution step (internal log rendering is handled by the shared detect-agent-errors step), got %d steps", len(steps))
		}
	})
}

func TestCodexEngineErrorDetectionUsesGitHubScript(t *testing.T) {
	var yaml strings.Builder
	compiler := &Compiler{}

	compiler.generateDetectAgentErrorsStep(&yaml, &WorkflowData{}, NewCodexEngine())

	step := yaml.String()
	for _, expected := range []string{
		"uses: actions/github-script@",
		"setupGlobals(core, github, context, exec, io, getOctokit);",
		"const { main } = require('${{ runner.temp }}/gh-aw/actions/detect_agent_errors.cjs');",
		"await main();",
	} {
		if !strings.Contains(step, expected) {
			t.Errorf("Expected Detect agent errors step to contain %q, got:\n%s", expected, step)
		}
	}
	if strings.Contains(step, "run: node") {
		t.Errorf("Expected Detect agent errors step not to invoke node directly, got:\n%s", step)
	}
}

func TestCodexEngineRenderMCPConfig(t *testing.T) {
	engine := NewCodexEngine()
	var generated strings.Builder
	err := renderCodexMCPConfigForTest(t, engine, &generated, map[string]any{"github": map[string]any{}}, []string{"github"}, &WorkflowData{Name: "test-workflow"})
	require.NoError(t, err)
	config := decodeCodexBootstrap(t, generated.String())
	assert.Equal(t, "none", config["history"].(map[string]any)["persistence"])
	assert.Equal(t, "none", config["otel"].(map[string]any)["metrics_exporter"])
	policy := config["shell_environment_policy"].(map[string]any)
	assert.Equal(t, "all", policy["inherit"])
	assert.Contains(t, policy["include_only"], "PATH")
	server := config["mcp_servers"].(map[string]any)["github"].(map[string]any)
	assert.Equal(t, int64(120), server["startup_timeout_sec"])
	assert.Equal(t, int64(60), server["tool_timeout_sec"])
	assert.Equal(t, "test-workflow", server["http_headers"].(map[string]any)["User-Agent"])
	for _, fragment := range []string{
		`"container": "ghcr.io/github/github-mcp-server:` + string(constants.DefaultGitHubMCPServerVersion),
		`"GITHUB_PERSONAL_ACCESS_TOKEN": "$GITHUB_MCP_SERVER_TOKEN"`,
		`"guard-policies"`, `"allow-only"`, `"startupTimeout": 120`,
		`start_mcp_gateway.cjs`, `GH_AW_CODEX_CONFIG=`, `convert_gateway_config_codex.cjs" --copy-config`,
	} {
		assert.Contains(t, generated.String(), fragment)
	}
}

func TestCodexEngineRenderMCPConfigOpenAIProxyProvider(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("injects openai-proxy provider when firewall is enabled", func(t *testing.T) {
		tools := map[string]any{}
		mcpTools := []string{}
		var yaml strings.Builder
		workflowData := &WorkflowData{
			Name: "test-workflow",
			Slices: FeatureSlices{Network: NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true},
			}},
		}

		if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, mcpTools, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}

		config := decodeCodexBootstrap(t, yaml.String())
		assert.Equal(t, "openai-proxy", config["model_provider"])
		proxy := config["model_providers"].(map[string]any)["openai-proxy"].(map[string]any)
		assert.Equal(t, "OpenAI AWF proxy", proxy["name"])
		assert.Equal(t, "http://"+net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CodexLLMGatewayPort)), proxy["base_url"])
		assert.Equal(t, "CODEX_API_KEY", proxy["env_key"])
		assert.Equal(t, "responses", proxy["wire_api"])
		assert.Equal(t, false, proxy["requires_openai_auth"])
		assert.Equal(t, false, proxy["supports_websockets"])
		assert.NotContains(t, yaml.String(), "awk '")
	})

	t.Run("routes copilot models through the Copilot gateway port", func(t *testing.T) {
		var yaml strings.Builder
		workflowData := &WorkflowData{
			Name:  "test-workflow",
			Model: "copilot/mai-code-1.1-flash",
			Slices: FeatureSlices{Network: NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true},
			}},
		}

		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, []string{}, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}

		config := decodeCodexBootstrap(t, yaml.String())
		proxy := config["model_providers"].(map[string]any)["openai-proxy"].(map[string]any)
		assert.Equal(t, "http://"+net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CopilotLLMGatewayPort)), proxy["base_url"])
	})

	t.Run("does not inject openai-proxy provider when firewall is disabled", func(t *testing.T) {
		tools := map[string]any{}
		mcpTools := []string{}
		var yaml strings.Builder
		workflowData := &WorkflowData{Name: "test-workflow"}

		if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, mcpTools, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}

		config := decodeCodexBootstrap(t, yaml.String())
		assert.NotContains(t, config, "model_provider")
		assert.NotContains(t, yaml.String(), "awk '")
	})
}

func TestCodexEngineOpenAIProxyProviderBaseURL(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("defaults to the OpenAI gateway port", func(t *testing.T) {
		expected := "http://" + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CodexLLMGatewayPort))
		workflowData := &WorkflowData{EngineConfig: &EngineConfig{ID: "codex"}}

		if actual := engine.getOpenAIProxyProviderBaseURL(workflowData); actual != expected {
			t.Errorf("Expected OpenAI proxy provider base URL %q, got %q", expected, actual)
		}
	})

	t.Run("uses the Copilot gateway port for copilot models", func(t *testing.T) {
		expected := "http://" + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CopilotLLMGatewayPort))
		workflowData := &WorkflowData{EngineConfig: &EngineConfig{ID: "codex"}, Model: "copilot/mai-code-1.1-flash"}

		if actual := engine.getOpenAIProxyProviderBaseURL(workflowData); actual != expected {
			t.Errorf("Expected Copilot proxy provider base URL %q, got %q", expected, actual)
		}
	})
}

func TestValidateCodexCopilotAwfVersion(t *testing.T) {
	workflowData := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "codex"},
		Model:        "copilot/auto",
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true, Version: "v0.25.2"},
		}},
	}

	if err := validateCodexCopilotAwfVersion(workflowData); err == nil || !strings.Contains(err.Error(), "requires AWF v0.25.3 or newer") {
		t.Fatalf("Expected legacy AWF version error, got %v", err)
	}

	workflowData.Slices.Network.Firewall.Version = "v0.25.3"
	if err := validateCodexCopilotAwfVersion(workflowData); err != nil {
		t.Fatalf("Expected minimum supported AWF version to pass, got %v", err)
	}
}

func TestCodexEngineExecutionAddsMountedMCPCLIPathSetup(t *testing.T) {
	engine := NewCodexEngine()
	workflowData := &WorkflowData{
		Name: "test-workflow",
		Tools: NewTools(map[string]any{
			"cli-proxy": true,
			"bash":      []any{"echo"},
			"my-mcp-cli": map[string]any{
				"command": "node",
				"args":    []any{"index.js"},
			},
		}),
		Slices: FeatureSlices{Network: NetworkPermissions{
			Allowed: []string{"defaults"},
			Firewall: &FirewallConfig{
				Enabled: true,
			},
		}},
	}

	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
	if len(steps) == 0 {
		t.Fatal("Expected execution step")
	}

	stepContent := strings.Join([]string(steps[0]), "\n")
	if !strings.Contains(stepContent, "export PATH=\"${RUNNER_TEMP}/gh-aw/mcp-cli/bin:$PATH\"") {
		t.Errorf("Expected mounted MCP CLI bin directory in AWF command, got:\n%s", stepContent)
	}
	if !strings.Contains(stepContent, "--exclude-env CODEX_API_KEY") {
		t.Errorf("Expected CODEX_API_KEY to be excluded from AWF container env, got:\n%s", stepContent)
	}
	if !strings.Contains(stepContent, "--exclude-env OPENAI_API_KEY") {
		t.Errorf("Expected OPENAI_API_KEY to be excluded from AWF container env, got:\n%s", stepContent)
	}
}

func TestCodexEngineDetectionRunUsesStructuredOutputSchema(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name                        string
		isDetectionRun              bool
		expectStructuredOutputFlags bool
	}{
		{
			name:                        "detection run uses --output-schema and -o flags",
			isDetectionRun:              true,
			expectStructuredOutputFlags: true,
		},
		{
			name:                        "agent run does not include structured output flags",
			isDetectionRun:              false,
			expectStructuredOutputFlags: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := testRun(testRunPhase(tt.isDetectionRun, false), &WorkflowData{
				Name: "test-workflow",
				Slices: FeatureSlices{Network: NetworkPermissions{
					Allowed: []string{"defaults"},
					Firewall: &FirewallConfig{
						Enabled: true,
					},
				}},
				Tools: NewTools(map[string]any{
					"bash": []any{"*"},
				}),
			})

			steps := engine.GetExecutionSteps(workflowData, "/tmp/test.log")
			if len(steps) == 0 {
				t.Fatal("Expected execution step")
			}

			stepContent := strings.Join([]string(steps[0]), "\n")

			// Detection runs should use --output-schema and -o flags for structured output
			hasOutputSchema := strings.Contains(stepContent, "--output-schema")
			hasOutputFile := strings.Contains(stepContent, detectionResultFilePath)
			hasSchemaWrite := strings.Contains(stepContent, detectionSchemaFilePath)

			if tt.expectStructuredOutputFlags {
				if !hasOutputSchema {
					t.Errorf("Detection run: expected --output-schema in command, got:\n%s", stepContent)
				}
				if !hasOutputFile {
					t.Errorf("Detection run: expected result file path %q in command, got:\n%s", detectionResultFilePath, stepContent)
				}
				if !hasSchemaWrite {
					t.Errorf("Detection run: expected schema file path %q in command, got:\n%s", detectionSchemaFilePath, stepContent)
				}
				if !strings.Contains(stepContent, detectionResultFilePath+" --prompt-file") {
					t.Errorf("Detection run: expected space separator between -o result file and --prompt-file, got:\n%s", stepContent)
				}
			} else {
				if hasOutputSchema {
					t.Errorf("Agent run: expected no --output-schema in command, got:\n%s", stepContent)
				}
				if hasOutputFile {
					t.Errorf("Agent run: expected no result file path %q in command, got:\n%s", detectionResultFilePath, stepContent)
				}
			}

			// For detection runs, verify the schema includes required threat detection fields
			if tt.expectStructuredOutputFlags {
				for _, field := range []string{"prompt_injection", "secret_leak", "malicious_patch", "reasons"} {
					if !strings.Contains(stepContent, field) {
						t.Errorf("Detection run: expected schema to contain field %q, got:\n%s", field, stepContent)
					}
				}
			}

			// Ensure response_schema (old config flag) is never used in any mode
			if strings.Contains(stepContent, "response_schema") {
				t.Errorf("Expected no legacy response_schema config flag in command, got:\n%s", stepContent)
			}
		})
	}
}

func TestCodexEngineDetectionRunChainsSchemaWriteBeforeCodexWithoutAWF(t *testing.T) {
	engine := NewCodexEngine()

	workflowData := testRun(runPhaseDetection, &WorkflowData{
		Name: "test-workflow",
		Slices: FeatureSlices{Network: NetworkPermissions{
			Allowed: []string{"defaults"},
			Firewall: &FirewallConfig{
				Enabled: false,
			},
		}},
		Tools: NewTools(map[string]any{
			"bash": []any{"*"},
		}),
	})

	steps := engine.GetExecutionSteps(workflowData, "/tmp/test.log")
	if len(steps) == 0 {
		t.Fatal("Expected execution step")
	}

	stepContent := strings.Join([]string(steps[0]), "\n")
	if !strings.Contains(stepContent, fmt.Sprintf("> %s && ", detectionSchemaFilePath)) {
		t.Errorf("Expected non-AWF detection command to chain schema write with && before codex, got:\n%s", stepContent)
	}
}

func TestCodexEngineExecutionPassesModelEnvVarIntoAWFStep(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name             string
		isDetectionRun   bool
		isEvalsRun       bool
		expectedModelEnv string
	}{
		{
			name:             "agent job uses agent model env var",
			expectedModelEnv: constants.EnvVarModelAgentCodex,
		},
		{
			name:             "detection job uses detection model env var",
			isDetectionRun:   true,
			expectedModelEnv: constants.EnvVarModelDetectionCodex,
		},
		{
			name:             "evals job uses evals model env var",
			isEvalsRun:       true,
			expectedModelEnv: constants.EnvVarModelEvalsCodex,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := testRun(testRunPhase(tt.isDetectionRun, tt.isEvalsRun), &WorkflowData{
				Name: "test-workflow",
				Slices: FeatureSlices{Network: NetworkPermissions{
					Allowed: []string{"defaults"},
					Firewall: &FirewallConfig{
						Enabled: true,
					},
				}},
				Tools: NewTools(map[string]any{
					"bash": []any{"echo"},
				}),
			})

			steps := engine.GetExecutionSteps(workflowData, "/tmp/test.log")
			if len(steps) == 0 {
				t.Fatal("Expected execution step")
			}

			stepContent := strings.Join([]string(steps[0]), "\n")
			expectedEnvLine := tt.expectedModelEnv + ": ${{ vars." + tt.expectedModelEnv + " || vars.GH_AW_DEFAULT_MODEL_CODEX || '' }}"
			if !strings.Contains(stepContent, expectedEnvLine) {
				t.Errorf("Expected model env var to be included in AWF step env:\n%s", stepContent)
			}

			expectedModelFlag := fmt.Sprintf("${%s:+ --model \"$%s\"}", tt.expectedModelEnv, tt.expectedModelEnv)
			if !strings.Contains(stepContent, expectedModelFlag) {
				t.Errorf("Expected AWF command to use %s for --model shell expansion:\n%s", tt.expectedModelEnv, stepContent)
			}
		})
	}
}

func TestCodexEngineUserAgentIdentifierConversion(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name         string
		workflowName string
		expectedUA   string
	}{
		{
			name:         "workflow name with spaces",
			workflowName: "Test Codex Create Issue",
			expectedUA:   "test-codex-create-issue",
		},
		{
			name:         "workflow name with underscores",
			workflowName: "Test_Workflow_Name",
			expectedUA:   "test-workflow-name",
		},
		{
			name:         "already identifier format",
			workflowName: "test-workflow",
			expectedUA:   "test-workflow",
		},
		{
			name:         "empty workflow name",
			workflowName: "",
			expectedUA:   "github-agentic-workflow",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder
			workflowData := &WorkflowData{Name: tt.workflowName}

			tools := map[string]any{"github": map[string]any{}}
			mcpTools := []string{"github"}

			if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, mcpTools, workflowData); err != nil {
				t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
			}

			config := decodeCodexBootstrap(t, yaml.String())
			server := config["mcp_servers"].(map[string]any)["github"].(map[string]any)
			assert.Equal(t, tt.expectedUA, server["http_headers"].(map[string]any)["User-Agent"])
		})
	}
}

func TestCodexEngineRenderMCPConfigUserAgentFromConfig(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name         string
		workflowName string
		configuredUA string
		expectedUA   string
		description  string
	}{
		{
			name:         "configured user_agent overrides workflow name",
			workflowName: "Test Workflow Name",
			configuredUA: "my-custom-agent",
			expectedUA:   "my-custom-agent",
			description:  "When user_agent is configured, it should be used instead of the converted workflow name",
		},
		{
			name:         "configured user_agent with spaces",
			workflowName: "test-workflow",
			configuredUA: "My Custom User Agent",
			expectedUA:   "My Custom User Agent",
			description:  "Configured user_agent should be used as-is, without identifier conversion",
		},
		{
			name:         "empty configured user_agent falls back to workflow name",
			workflowName: "Test Workflow",
			configuredUA: "",
			expectedUA:   "test-workflow",
			description:  "Empty configured user_agent should fall back to workflow name conversion",
		},
		{
			name:         "no workflow name and no configured user_agent uses default",
			workflowName: "",
			configuredUA: "",
			expectedUA:   "github-agentic-workflow",
			description:  "Should use default when neither workflow name nor user_agent is configured",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder

			engineConfig := &EngineConfig{
				ID: "codex",
			}
			if tt.configuredUA != "" {
				engineConfig.UserAgent = tt.configuredUA
			}

			workflowData := &WorkflowData{
				Name:         tt.workflowName,
				EngineConfig: engineConfig,
			}

			tools := map[string]any{"github": map[string]any{}}
			mcpTools := []string{"github"}

			if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, mcpTools, workflowData); err != nil {
				t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
			}

			config := decodeCodexBootstrap(t, yaml.String())
			server := config["mcp_servers"].(map[string]any)["github"].(map[string]any)
			assert.Equal(t, tt.expectedUA, server["http_headers"].(map[string]any)["User-Agent"], tt.description)
		})
	}
}

func TestSanitizeArtifactIdentifier(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple name with spaces",
			input:    "Test Codex Create Issue",
			expected: "test-codex-create-issue",
		},
		{
			name:     "name with underscores",
			input:    "Test_Workflow_Name",
			expected: "test-workflow-name",
		},
		{
			name:     "name with mixed separators",
			input:    "Test Workflow_Name With Spaces",
			expected: "test-workflow-name-with-spaces",
		},
		{
			name:     "name with special characters",
			input:    "Test@Workflow#With$Special%Characters!",
			expected: "testworkflowwithspecialcharacters",
		},
		{
			name:     "name with multiple spaces",
			input:    "Test   Multiple    Spaces",
			expected: "test-multiple-spaces",
		},
		{
			name:     "empty name",
			input:    "",
			expected: "github-agentic-workflow",
		},
		{
			name:     "name with only special characters",
			input:    "@#$%!",
			expected: "github-agentic-workflow",
		},
		{
			name:     "already lowercase with hyphens",
			input:    "already-lowercase-name",
			expected: "already-lowercase-name",
		},
		{
			name:     "name with leading/trailing spaces",
			input:    "  Test Workflow  ",
			expected: "test-workflow",
		},
		{
			name:     "name with hyphens and underscores",
			input:    "Test-Workflow_Name",
			expected: "test-workflow-name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeArtifactIdentifier(tt.input)
			if result != tt.expected {
				t.Errorf("SanitizeArtifactIdentifier(%q) = %q, expected %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestCodexEngineRenderMCPConfigUserAgentWithHyphen(t *testing.T) {
	engine := NewCodexEngine()

	// Test that "user-agent" field name works
	tests := []struct {
		name             string
		engineConfigFunc func() *EngineConfig
		expectedUA       string
		description      string
	}{
		{
			name: "user-agent field gets parsed as user_agent (hyphen)",
			engineConfigFunc: func() *EngineConfig {
				// This simulates the parsing of "user-agent" from frontmatter
				// which gets stored in the UserAgent field
				return &EngineConfig{
					ID:        "codex",
					UserAgent: "custom-agent-hyphen",
				}
			},
			expectedUA:  "custom-agent-hyphen",
			description: "user-agent field with hyphen should be parsed and work",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder

			workflowData := &WorkflowData{
				Name:         "test-workflow",
				EngineConfig: tt.engineConfigFunc(),
			}

			tools := map[string]any{"github": map[string]any{}}
			mcpTools := []string{"github"}

			if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, mcpTools, workflowData); err != nil {
				t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
			}

			config := decodeCodexBootstrap(t, yaml.String())
			server := config["mcp_servers"].(map[string]any)["github"].(map[string]any)
			assert.Equal(t, tt.expectedUA, server["http_headers"].(map[string]any)["User-Agent"], tt.description)
		})
	}
}

// TestCodexEngineMCPScriptsSecrets verifies that tool secrets stay out of agent execution.
func TestCodexEngineMCPScriptsSecrets(t *testing.T) {
	// Create workflow data with mcp-scripts that have env secrets
	workflowData := &WorkflowData{
		Name: "test-workflow-with-mcp-scripts",
		Slices: FeatureSlices{
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{
				"mcp-scripts": true, // Feature flag is optional now
			}},
			MCPScripts: MCPScriptsConfig{
				Tools: map[string]*MCPScriptToolConfig{
					"gh": {
						Name:        "gh",
						Description: "Execute gh CLI command",
						Run:         "gh $INPUT_ARGS",
						Env: map[string]string{
							"GH_TOKEN": "${{ github.token }}",
						},
					},
					"api-call": {
						Name:        "api-call",
						Description: "Call an API",
						Script:      "return fetch(url);",
						Env: map[string]string{
							"API_KEY": "${{ secrets.API_KEY }}",
						},
					},
				},
			},
		},
	}

	for _, engine := range []CodingAgentEngine{NewCodexEngine(), NewCopilotEngine(), NewClaudeEngine(), NewAgyEngine()} {
		t.Run(engine.GetID(), func(t *testing.T) {
			execSteps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
			if len(execSteps) == 0 {
				t.Fatal("Expected at least one execution step")
			}
			for _, step := range execSteps {
				stepContent := strings.Join(step, "\n")
				if strings.Contains(stepContent, "GH_TOKEN: ${{ github.token }}") {
					t.Error("MCP script GH_TOKEN must not reach the agent environment")
				}
				if strings.Contains(stepContent, "${{ secrets.API_KEY }}") || strings.Contains(stepContent, "GH_AW_MCP_SCRIPTS_ENV_") {
					t.Error("MCP script secret bindings must not reach the agent environment")
				}
			}
			for _, secret := range engine.GetRequiredSecretNames(NewMainEngineRun(workflowData)) {
				if secret == "API_KEY" || strings.HasPrefix(secret, "GH_AW_MCP_SCRIPTS_ENV_") {
					t.Error("MCP script secrets must not be authorized for agent forwarding")
				}
			}
		})
	}
}

// TestCodexEngineHttpMCPServerRendered verifies that HTTP MCP servers
// are properly rendered for the gateway and retain native client settings.
func TestCodexEngineHttpMCPServerRendered(t *testing.T) {
	engine := NewCodexEngine()

	tests := []struct {
		name          string
		tools         map[string]any
		mcpTools      []string
		shouldContain []string
	}{
		{
			name: "HTTP MCP server should be rendered with url",
			tools: map[string]any{
				"gh-aw": map[string]any{
					"type": "http",
					"url":  "http://localhost:8765",
				},
			},
			mcpTools: []string{"gh-aw"},
			// localhost URLs are rewritten to host.docker.internal when firewall is enabled (default)
			shouldContain: []string{
				`"gh-aw":`,
				`"url": "http://host.docker.internal:8765"`,
			},
		},
		{
			name: "HTTP MCP server inferred from url field",
			tools: map[string]any{
				"my-http-server": map[string]any{
					"url": "https://api.example.com/mcp",
				},
			},
			mcpTools: []string{"my-http-server"},
			shouldContain: []string{
				`"my-http-server":`,
				`"url": "https://api.example.com/mcp"`,
			},
		},
		{
			name: "HTTP MCP server with headers",
			tools: map[string]any{
				"api-server": map[string]any{
					"type": "http",
					"url":  "https://api.example.com/mcp",
					"headers": map[string]any{
						"Authorization": "Bearer token123",
						"X-Custom":      "value",
					},
				},
			},
			mcpTools: []string{"api-server"},
			shouldContain: []string{
				`"api-server":`,
				`"url": "https://api.example.com/mcp"`,
				`"headers": {`,
				"\"Authorization\" = \"Bearer token123\"",
				"\"X-Custom\" = \"value\"",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder
			workflowData := &WorkflowData{Name: "test-workflow"}
			if err := renderCodexMCPConfigForTest(t, engine, &yaml, tt.tools, tt.mcpTools, workflowData); err != nil {
				t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
			}

			result := yaml.String()

			for _, expected := range tt.shouldContain {
				expected = strings.Replace(expected, " = ", ": ", 1)
				if !strings.Contains(result, expected) {
					t.Errorf("Expected MCP config to contain %q, got:\n%s", expected, result)
				}
			}
		})
	}
}

func TestCodexEngineSkipInstallationWithCommand(t *testing.T) {
	engine := NewCodexEngine()

	// Test with custom command - should skip installation
	workflowData := &WorkflowData{
		EngineConfig: &EngineConfig{Command: "/usr/local/bin/custom-codex"},
	}
	steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

	if len(steps) != 0 {
		t.Errorf("Expected 0 installation steps when command is specified, got %d", len(steps))
	}
}

func TestCodexEngineEnvOverridesTokenExpression(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("engine env overrides default token expression", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			EngineConfig: &EngineConfig{
				Env: map[string]string{
					"CODEX_API_KEY": "${{ secrets.MY_ORG_CODEX_KEY }}",
				},
			},
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/gh-aw/test.log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}

		stepContent := strings.Join([]string(steps[0]), "\n")

		// engine.env override should replace the default token expression
		if !strings.Contains(stepContent, "CODEX_API_KEY: ${{ secrets.MY_ORG_CODEX_KEY }}") {
			t.Errorf("Expected engine.env to override CODEX_API_KEY, got:\n%s", stepContent)
		}
		if strings.Contains(stepContent, "CODEX_API_KEY: ${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}") {
			t.Errorf("Default CODEX_API_KEY expression should be replaced by engine.env override, got:\n%s", stepContent)
		}
	})

	t.Run("engine env adds extra environment variables", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			EngineConfig: &EngineConfig{
				Env: map[string]string{
					"CUSTOM_VAR": "custom-value",
				},
			},
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/gh-aw/test.log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}

		stepContent := strings.Join([]string(steps[0]), "\n")

		if !strings.Contains(stepContent, "CUSTOM_VAR: custom-value") {
			t.Errorf("Expected engine.env to add CUSTOM_VAR, got:\n%s", stepContent)
		}
	})
}

func TestCodexEngineWebSearch(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("web search disabled by default when tool not specified", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		if !strings.Contains(stepContent, `-c web_search="disabled"`) {
			t.Errorf(`Expected -c web_search="disabled" config when web-search tool is not specified, got:\n%s`, stepContent)
		}
		if strings.Contains(stepContent, "--no-search") {
			t.Errorf("Expected no --no-search flag (it does not exist), got:\n%s", stepContent)
		}
		if strings.Contains(stepContent, "--search") {
			t.Errorf("Expected no --search flag (it does not exist), got:\n%s", stepContent)
		}
	})

	t.Run("web search enabled when tool is specified", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			Tools: &ToolsConfig{
				WebSearch: &WebSearchToolConfig{},
			},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		if strings.Contains(stepContent, `-c web_search="disabled"`) {
			t.Errorf(`Expected no -c web_search="disabled" config when web-search tool is specified, got:\n%s`, stepContent)
		}
		if strings.Contains(stepContent, "--no-search") {
			t.Errorf("Expected no --no-search flag (it does not exist), got:\n%s", stepContent)
		}
		if strings.Contains(stepContent, "--search") {
			t.Errorf("Expected no --search flag (it does not exist), got:\n%s", stepContent)
		}
	})
}

func TestCodexEngineBashDisabled(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("shell_tool not disabled by default when bash is not fully disabled", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		if strings.Contains(stepContent, "features.shell_tool=false") {
			t.Errorf("Expected no features.shell_tool=false config when bash is not disabled, got:\n%s", stepContent)
		}
	})

	t.Run("adds features.shell_tool=false when BashDisabled is set", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:  "test-workflow",
			Tools: &Tools{bashDisabled: true},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		if !strings.Contains(stepContent, `-c features.shell_tool=false`) {
			t.Errorf(`Expected -c features.shell_tool=false config when bash is fully disabled, got:\n%s`, stepContent)
		}
	})
}

func TestCodexEnginePluginConfig(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("disables plugins when none are declared", func(t *testing.T) {
		workflowData := &WorkflowData{Name: "test-workflow"}
		var yaml strings.Builder
		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, nil, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}
		config := decodeCodexBootstrap(t, yaml.String())
		assert.Equal(t, false, config["features"].(map[string]any)["plugins"])
	})

	t.Run("keeps plugins enabled when one is declared", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:   "test-workflow",
			Slices: testPluginSlices("octo-org/example@main"),
		}
		var yaml strings.Builder
		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, nil, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}
		if config := yaml.String(); strings.Contains(config, "plugins = false") {
			t.Errorf("Expected generated Codex TOML to keep plugins enabled when one is declared, got:\n%s", config)
		}
	})

	t.Run("merges plugin setting into a custom features table", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			EngineConfig: &EngineConfig{
				Config: "[features]\n shell_tool = false\n",
			},
		}
		var yaml strings.Builder
		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, nil, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}
		config := decodeCodexBootstrap(t, yaml.String())
		features := config["features"].(map[string]any)
		assert.Equal(t, false, features["plugins"])
		assert.Equal(t, false, features["shell_tool"])
	})

	t.Run("indents custom config inside run block heredoc", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			EngineConfig: &EngineConfig{
				Config: "model_reasoning_effort = \"high\"\n\n[profiles.demo]\napproval_policy = \"never\"",
			},
		}
		var yaml strings.Builder
		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, nil, workflowData); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}

		config := decodeCodexBootstrap(t, yaml.String())
		assert.Equal(t, "high", config["model_reasoning_effort"])
		assert.Equal(t, "never", config["profiles"].(map[string]any)["demo"].(map[string]any)["approval_policy"])
		assert.Contains(t, yaml.String(), "GH_AW_CODEX_CONFIG_JSON:")
	})

	t.Run("accepts nil workflow data", func(t *testing.T) {
		var yaml strings.Builder
		if err := renderCodexMCPConfigForTest(t, engine, &yaml, map[string]any{}, nil, nil); err != nil {
			t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
		}
	})
}

func TestCodexEngineWebFetch(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("disables fetch by default when web-fetch tool not specified", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		assert.Contains(t, stepContent, `-c web_search="disabled"`)
		assert.NotContains(t, stepContent, `-c fetch=`)
	})

	t.Run("fetch tool enabled when web-fetch tool is specified", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name: "test-workflow",
			Tools: &ToolsConfig{
				WebFetch: &WebFetchToolConfig{},
			},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
		if len(steps) != 1 {
			t.Fatalf("Expected 1 step, got %d", len(steps))
		}
		stepContent := strings.Join([]string(steps[0]), "\n")
		assert.NotContains(t, stepContent, `-c web_search="disabled"`)
		assert.NotContains(t, stepContent, `-c fetch=`)
	})
}

func TestCodexEngineWithExpressionVersion(t *testing.T) {
	engine := NewCodexEngine()

	expressionVersion := "${{ inputs.engine-version }}"
	workflowData := &WorkflowData{
		Name: "test-workflow",
		EngineConfig: &EngineConfig{
			ID:      "codex",
			Version: expressionVersion,
		},
	}

	installSteps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

	// Find the npm install step
	var installStep string
	for _, step := range installSteps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "npm install") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find npm install step")
	}

	// Should use ENGINE_VERSION env var for injection safety
	if !strings.Contains(installStep, "ENGINE_VERSION: "+expressionVersion) {
		t.Errorf("Expected ENGINE_VERSION env var in install step, got:\n%s", installStep)
	}

	// Should reference env var in command
	if !strings.Contains(installStep, `"${ENGINE_VERSION}"`) {
		t.Errorf(`Expected "$ENGINE_VERSION" in npm install command, got:\n%s`, installStep)
	}

	// Should NOT embed expression directly in npm install command
	if strings.Contains(installStep, "@openai/codex@"+expressionVersion) {
		t.Errorf("Expression should NOT be embedded directly in npm install command, got:\n%s", installStep)
	}
}

func TestCodexEngineGetHarnessScriptName(t *testing.T) {
	engine := NewCodexEngine()
	if engine.GetHarnessScriptName() != "codex_harness.cjs" {
		t.Errorf("Expected 'codex_harness.cjs', got '%s'", engine.GetHarnessScriptName())
	}
}

func TestCodexEngineExecutionUsesHarness(t *testing.T) {
	engine := NewCodexEngine()

	workflowData := &WorkflowData{
		Name: "test-workflow",
	}
	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	if len(steps) != 1 {
		t.Fatalf("Expected 1 step for Codex execution, got %d", len(steps))
	}

	stepContent := strings.Join([]string(steps[0]), "\n")

	// Default execution should use the codex_harness.cjs
	if !strings.Contains(stepContent, "codex_harness.cjs") {
		t.Errorf("Expected codex_harness.cjs in execution step, got:\n%s", stepContent)
	}

	// Harness should appear before the prompt file argument
	harnessIdx := strings.Index(stepContent, "codex_harness.cjs")
	promptFileIdx := strings.Index(stepContent, "--prompt-file")
	if harnessIdx == -1 {
		t.Fatal("Could not find codex_harness.cjs in step")
	}
	if promptFileIdx == -1 {
		t.Fatal("Could not find --prompt-file in step")
	}
	if harnessIdx > promptFileIdx {
		t.Error("Expected codex_harness.cjs to appear before --prompt-file")
	}

	// Should use --prompt-file instead of $INSTRUCTION when harness is active
	if !strings.Contains(stepContent, "--prompt-file") {
		t.Errorf("Expected --prompt-file in harness-wrapped execution step, got:\n%s", stepContent)
	}
	if strings.Contains(stepContent, "\"$INSTRUCTION\"") {
		t.Errorf("Expected no $INSTRUCTION variable when harness is active, got:\n%s", stepContent)
	}
}

func TestCodexEngineExecutionCustomHarness(t *testing.T) {
	engine := NewCodexEngine()

	workflowData := &WorkflowData{
		Name: "test-workflow",
		EngineConfig: &EngineConfig{
			ID:            "codex",
			HarnessScript: "custom_codex_harness.cjs",
		},
	}
	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	if len(steps) != 1 {
		t.Fatalf("Expected 1 step for Codex execution, got %d", len(steps))
	}

	stepContent := strings.Join([]string(steps[0]), "\n")

	// Should use custom harness script
	if !strings.Contains(stepContent, "custom_codex_harness.cjs") {
		t.Errorf("Expected custom_codex_harness.cjs in execution step, got:\n%s", stepContent)
	}

	// Should NOT use the default harness path
	if strings.Contains(stepContent, "actions/codex_harness.cjs") {
		t.Errorf("Expected default harness path to be overridden, got:\n%s", stepContent)
	}
}

// TestCodexEngineForwardsSafeOutputsInputEnvVars verifies that GH_AW_INPUT_* variables
// from the safe-outputs config are included in the Codex execution step env.
// Codex uses the TOML-based MCP setup; the TOML env_vars list references these vars
// so the safe-outputs container can resolve ${GH_AW_INPUT_…} placeholders in config.json.
// AWF passes them into the sandbox via --env-all, enabling the forwarding chain.
func TestCodexEngineForwardsSafeOutputsInputEnvVars(t *testing.T) {
	engine := NewCodexEngine()
	workflowData := &WorkflowData{
		Name: "test-workflow",
		SafeOutputs: &SafeOutputsConfig{
			CreatePullRequests: &CreatePullRequestsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				TargetRepoSlug:       "${{ inputs.owner }}/${{ inputs.repo }}",
			},
		},
	}
	pins := actionPinServices{
		safeOutputsInputEnvVars: map[string]string{
			"GH_AW_INPUT_OWNER": "${{ inputs.owner }}",
			"GH_AW_INPUT_REPO":  "${{ inputs.repo }}",
		},
	}

	steps := engine.GetExecutionSteps(newMainEngineRun(workflowData, pins), "test-log")
	if len(steps) != 1 {
		t.Fatalf("Expected 1 execution step, got %d", len(steps))
	}
	stepContent := strings.Join([]string(steps[0]), "\n")

	if !strings.Contains(stepContent, "GH_AW_INPUT_OWNER: ${{ inputs.owner }}") {
		t.Errorf("Expected GH_AW_INPUT_OWNER in step env for TOML env_vars forwarding, got:\n%s", stepContent)
	}
	if !strings.Contains(stepContent, "GH_AW_INPUT_REPO: ${{ inputs.repo }}") {
		t.Errorf("Expected GH_AW_INPUT_REPO in step env for TOML env_vars forwarding, got:\n%s", stepContent)
	}
}

// TestCodexEngineHttpMCPHeaderSecretsUseEnvVars verifies that secret and env expressions
// in HTTP MCP headers are rendered as shell environment variable references in the TOML
// config instead of being interpolated directly into the run block (RGS-008).
func TestCodexEngineHttpMCPHeaderSecretsUseEnvVars(t *testing.T) {
	engine := NewCodexEngine()

	tools := map[string]any{
		"datadog": map[string]any{
			"type": "http",
			"url":  "https://mcp.datadoghq.com/api/unstable/mcp-server/mcp",
			"headers": map[string]any{
				"DD_API_KEY":         "${{ secrets.DD_API_KEY }}",
				"DD_APPLICATION_KEY": "${{ secrets.DD_APPLICATION_KEY || secrets.DD_APP_KEY }}",
				"DD_SITE":            "${{ secrets.DD_SITE || 'datadoghq.com' }}",
			},
		},
	}

	var yaml strings.Builder
	workflowData := &WorkflowData{Name: "test-workflow"}
	if err := renderCodexMCPConfigForTest(t, engine, &yaml, tools, []string{"datadog"}, workflowData); err != nil {
		t.Fatalf("RenderMCPConfig returned unexpected error: %v", err)
	}

	result := yaml.String()

	if strings.Contains(result, "${{ secrets.") {
		t.Errorf("Expected no secret expressions in MCP config, got:\n%s", result)
	}

	expected := []string{
		`"DD_API_KEY": "\${DD_API_KEY}"`,
		`"DD_APPLICATION_KEY": "\${DD_APPLICATION_KEY}"`,
		`"DD_SITE": "\${DD_SITE}"`,
	}
	for _, want := range expected {
		if !strings.Contains(result, want) {
			t.Errorf("Expected MCP config to contain %q, got:\n%s", want, result)
		}
	}
}

func TestCodexEngineModelRoutingExecutionStep(t *testing.T) {
	workflowData := &WorkflowData{
		Name:  "routed-workflow",
		Model: "gpt-5.6-sol",
		EngineConfig: &EngineConfig{
			ID:          "codex",
			LLMProvider: LLMProviderGitHub,
			ModelRouting: &CopilotModelRoutingConfig{
				Goal: "cost", Mode: "balanced", AllowedModels: []string{"gpt-5.6-sol"},
			},
		},
		Slices: FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		Tools:  NewTools(map[string]any{}),
	}

	step := strings.Join([]string(NewCodexEngine().GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")[0]), "\n")
	require.Contains(t, step, "GH_AW_MODEL_ROUTING")
	require.Contains(t, step, "candidateModels")
	require.NotContains(t, step, "GH_AW_MODEL_AGENT_CODEX:")
	require.NotContains(t, step, "${GH_AW_MODEL_AGENT_CODEX:+ --model")
}
