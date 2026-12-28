//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configRenderingEngine is a minimal test runtime adapter that overrides RenderConfig
// to emit a sentinel step. Used only in tests to validate that the orchestrator
// correctly prepends config steps before execution steps.
type configRenderingEngine struct {
	BaseEngine
	steps   []map[string]any
	install []GitHubActionStep
}

func newConfigRenderingEngine(steps []map[string]any) *configRenderingEngine {
	return &configRenderingEngine{
		BaseEngine: BaseEngine{
			id:          "config-renderer",
			displayName: "Config Renderer (test)",
			description: "Test engine that emits config steps via RenderConfig",
		},
		steps: steps,
	}
}

// RenderConfig returns the pre-configured steps, overriding the BaseEngine no-op.
func (e *configRenderingEngine) RenderConfig(_ *ResolvedEngineTarget) ([]map[string]any, error) {
	return e.steps, nil
}

func (e *configRenderingEngine) GetInstallationSteps(_ *EngineRun) []GitHubActionStep {
	return e.install
}

// GetExecutionSteps returns a minimal sentinel execution step so tests can verify ordering.
func (e *configRenderingEngine) GetExecutionSteps(_ *EngineRun, _ string) []GitHubActionStep {
	if len(e.install) > 0 {
		return []GitHubActionStep{{"      - name: config-renderer-exec", "        env: *install_env", "        run: echo ready"}}
	}
	return []GitHubActionStep{{"      - name: config-renderer-exec"}}
}

// TestRenderConfig_BuiltinEnginesReturnNil verifies that all four built-in engines
// return nil, nil from RenderConfig (backward-compatible no-op behaviour).
func TestRenderConfig_BuiltinEnginesReturnNil(t *testing.T) {
	registry := NewEngineRegistry()
	catalog := NewEngineCatalog(registry)

	engineIDs := []string{"claude", "codex", "copilot", "gemini"}
	for _, id := range engineIDs {
		t.Run(id, func(t *testing.T) {
			resolved, err := catalog.Resolve(id, &EngineConfig{ID: id})
			require.NoError(t, err, "should resolve %s without error", id)

			steps, err := resolved.Runtime.RenderConfig(resolved)
			require.NoError(t, err, "RenderConfig should not return an error for %s", id)
			assert.Nil(t, steps, "RenderConfig should return nil steps for built-in engine %s", id)
		})
	}
}

// TestGenerateMainJobSteps_ConfigStepsBeforeExecution verifies that steps returned
// by RenderConfig are emitted before the AI execution steps in the compiled YAML.
func TestGenerateMainJobSteps_ConfigStepsBeforeExecution(t *testing.T) {
	compiler := newJobBuilderCompiler()

	const configStepName = "Write engine config"

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine:      &EngineConfig{ID: "copilot"},
		Tools:       &ToolsConfig{},
	}
	const script = "  echo config\n\n"
	const config = "  first line\nnext line\n\n"
	engine := newConfigRenderingEngine([]map[string]any{{
		"name": configStepName,
		"run":  script,
		"env":  map[string]string{"CONFIG": config, "TOKEN": "${{ secrets.CONFIG_ONLY }}"},
	}})
	engine.install = []GitHubActionStep{{
		"      # external installer",
		"      - name: Install tools",
		"        run: |",
		"          echo ready",
		"      - name: Configure tools # keep",
		"        env: &install_env",
		"          KEY: ${{ secrets.INSTALL_ONLY }}",
		"        run: echo configured",
	}}
	require.NoError(t, compiler.engines.engineRegistry.Register(engine))
	data.Engine.ID = engine.GetID()

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), compiler.stepOrderTracker, data, nil, nil)
	require.NoError(t, err, "generateMainJobSteps should not error with config steps")

	result := renderAgentSteps(t, built)

	require.Contains(t, result, strings.Join(engine.install[0], "\n")+"\n")
	require.Contains(t, result, "env: *install_env")
	require.Contains(t, result, "SECRET_INSTALL_ONLY: ${{ secrets.INSTALL_ONLY }}")
	require.Contains(t, result, "SECRET_CONFIG_ONLY: ${{ secrets.CONFIG_ONLY }}")
	var rendered map[string]any
	for _, step := range parseGeneratedSteps(t, result) {
		if step["name"] == configStepName {
			rendered = step
			break
		}
	}
	require.NotNil(t, rendered)
	assert.Equal(t, script, rendered["run"])
	assert.Equal(t, config, rendered["env"].(map[string]any)["CONFIG"])

	// The config step must appear before the execution step.
	configIdx := strings.Index(result, configStepName)
	execIdx := strings.Index(result, "config-renderer-exec")
	require.GreaterOrEqual(t, configIdx, 0, "config step should be present in output")
	require.GreaterOrEqual(t, execIdx, 0, "execution step should be present in output")
	assert.Less(t, configIdx, execIdx,
		"engine config step must appear before the AI execution step")
}

// TestGenerateMainJobSteps_NoConfigSteps verifies that when config steps are nil
// the YAML output is unaffected (no spurious steps or errors).
func TestGenerateMainJobSteps_NoConfigSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine:      &EngineConfig{ID: "copilot"},
		Tools:       &ToolsConfig{},
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), compiler.stepOrderTracker, data, nil, nil)
	require.NoError(t, err, "generateMainJobSteps should not error without config steps")

	result := renderAgentSteps(t, built)
	assert.Contains(t, result, "Execute GitHub Copilot CLI",
		"execution step should still be present when no config steps are present")
}
