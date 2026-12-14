//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPiDetectionEngineSelection(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{AI: "pi", EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	require.Equal(t, "pi", compiler.getThreatDetectionEngineID(data), "bundled detection inherits the main engine")
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI}
	require.Equal(t, "pi", compiler.getThreatDetectionEngineID(data))
	data.Slices.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": false}
	require.Equal(t, "pi", compiler.getThreatDetectionEngineID(data), "deprecated flag also selects bundled detection")
}

func TestPiDetectionNestedOverrideNormalization(t *testing.T) {
	source := `---
on: push
engine:
  id: pi
  version: "2.0.0"
safe-outputs:
  noop:
  threat-detection:
    engine:
      pi:
        version: "1.2.3"
        config: '{"model":{"api":"openai-completions"}}'
---
Inspect the repository.
`
	data, err := NewCompiler().ParseWorkflowString(source, "pi-detection.md")
	require.NoError(t, err)
	data.Slices.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": true}
	detection := data.SafeOutputs.ThreatDetection
	require.Equal(t, "pi", detection.EngineConfig.ID)
	require.Contains(t, detection.engineFields, "version")
	require.NotContains(t, detection.engineFields, "pi")

	config := resolveExternalDetectorEngineConfig(data, "pi")
	require.Equal(t, "1.2.3", config.Version)
	require.JSONEq(t, `{"model":{"api":"openai-completions"}}`, config.Config)
}

func TestPiDetectionBYOKCompilation(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine:
  id: pi
  model: openrouter/vendor/model
  model-provider: openai
  model-catalog: false
  env:
    OPENAI_BASE_URL: https://openrouter.ai/api/v1
    CODEX_API_KEY: ${{ secrets.OPENROUTER_API_KEY }}
safe-outputs:
  noop:
  threat-detection:
    engine:
      id: pi
      model-provider: openai
      model-catalog: false
      context-window: 64000
      config: '{"model":{"api":"openai-completions","maxTokens":8192},"session":{"enabled":true,"resume":"stale"}}'
---
Inspect the repository.
`)
	detection := extractJobSection(lock, "detection")
	require.Contains(t, detection, "stage_threat_detection_runtime.cjs\" pi")
	require.Contains(t, detection, "GH_AW_PI_MODEL: openrouter/vendor/model")
	require.Contains(t, detection, "GH_AW_LLM_PROVIDER: openai")
	require.Contains(t, detection, "https://openrouter.ai/api/v1")
	require.Contains(t, detection, "secrets.OPENROUTER_API_KEY")
	require.NotContains(t, detection, "secrets.COPILOT_GITHUB_TOKEN")
	require.NotContains(t, detection, "Install GitHub Copilot CLI")
	require.Contains(t, detection, "Validate and publish detector candidate")
	require.Contains(t, detection, "--candidate")
	require.Contains(t, detection, "GH_AW_PI_GATEWAY_FALLBACK_PORT:")
	require.Contains(t, detection, "GH_AW_PI_CONTEXT_WINDOW: 64000")
	require.Contains(t, detection, `"api":"openai-completions"`)
	require.Contains(t, detection, `"maxTokens":8192`)
	require.NotContains(t, detection, `"resume":"stale"`)
	require.Contains(t, detection, `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:ro"`)
}

func TestPiDetectionPreservesProviderAndBoundsCalls(t *testing.T) {
	data := &WorkflowData{AI: "pi", Model: "openrouter/vendor/model", EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI,
		Command: "custom-pi", Driver: "custom-driver.cjs", Config: `{"model":{"api":"openai-completions"},"session":{"enabled":true}}`,
		Env: map[string]string{"CODEX_API_KEY": "secret", "OPENAI_BASE_URL": "https://openrouter.ai/api/v1"}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	detector := buildExternalDetectorWorkflowData(data, "pi")
	require.Equal(t, LLMProviderOpenAI, detector.EngineConfig.LLMProvider)
	require.Equal(t, data.Model, detector.Model)
	require.Equal(t, "https://openrouter.ai/api/v1", detector.EngineConfig.Env["OPENAI_BASE_URL"])
	require.Equal(t, "10000", detector.EngineConfig.Env["GH_AW_PI_GATEWAY_FALLBACK_PORT"])
	require.Equal(t, defaultThreatDetectionMaxTurns, detector.Slices.Budgets.MaxRuns)
	require.Empty(t, detector.EngineConfig.Command)
	require.Empty(t, detector.EngineConfig.Driver)
	require.JSONEq(t, `{"model":{"api":"openai-completions"}}`, detector.EngineConfig.Config)
	require.True(t, detector.EngineConfig.Bare)
	require.Equal(t, "custom-pi", data.EngineConfig.Command)
	require.NotContains(t, data.EngineConfig.Env, "GH_AW_PI_GATEWAY_SECRET_ENV")
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "pi"}
	selected := buildExternalDetectorWorkflowData(data, "pi")
	require.Equal(t, LLMProviderOpenAI, selected.EngineConfig.LLMProvider, "an omitted provider inherits from the main Pi engine")
	content := strings.Join(NewCompiler().buildExternalDetectorExecutionStep(&WorkflowData{AI: "copilot", SafeOutputs: &SafeOutputsConfig{
		ThreatDetection: &ThreatDetectionConfig{Model: "openrouter/vendor/model", EngineConfig: data.EngineConfig},
	}}), "")
	require.Contains(t, content, "GH_AW_PI_MODEL: openrouter/vendor/model")
	require.NotContains(t, content, "secrets.COPILOT_GITHUB_TOKEN")
	require.NotContains(t, data.EngineConfig.Env, "GH_AW_PI_GATEWAY_SECRET_ENV", "cross-engine overrides must not mutate the source")
}

func TestPiDetectionARCWorkspaceReadOnly(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
runs-on: arc-scale-set
runner:
  topology: arc-dind
engine: pi
safe-outputs:
  noop:
  threat-detection:
    engine: pi
---
Inspect the repository.
`)
	detection := extractJobSection(lock, "detection")
	require.Contains(t, detection, `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:ro"`)
	require.NotContains(t, detection, `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:rw"`)
	require.Contains(t, extractJobSection(lock, "agent"), `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:rw"`, "main Pi workspace remains writable")
}
