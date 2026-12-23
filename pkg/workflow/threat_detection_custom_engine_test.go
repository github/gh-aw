package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeCustomEngineWorkflow writes a shared engine definition plus a workflow that uses
// it with safe outputs enabled, and returns the workflow path.
func writeCustomEngineWorkflow(t *testing.T, detectionEngineKey string) string {
	t.Helper()

	tmpDir := testutil.TempDir(t, "threat-detection-custom-engine")
	sharedContent := `---
engine:
  id: harness-engine
  display-name: Harness Engine
` + detectionEngineKey + `  behaviors:
    secret-strategy: universal-llm-consumer
    execution:
      command-name: harness-engine
      step-name: Execute Harness Engine
---

# Shared Engine Definition
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

	workflowContent := `---
on: push
engine:
  id: harness-engine
  model: copilot/gpt-5
imports:
  - shared/engine.md
safe-outputs:
  create-issue:
---

# Test Workflow
`
	workflowPath := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowContent), 0644))
	return workflowPath
}

// Bundled detection must not silently replace an incomplete imported engine.
func TestCustomEngineThreatDetectionRequiresHarness(t *testing.T) {
	for _, declaration := range []string{"", "  detection-engine: claude\n"} {
		for _, flag := range []string{"", "true", "false"} {
			workflow := writeCustomEngineWorkflow(t, declaration)
			if flag != "" {
				source, err := os.ReadFile(workflow)
				require.NoError(t, err)
				source = []byte(strings.Replace(string(source), "safe-outputs:", "features:\n  gh-aw-detection: "+flag+"\nsafe-outputs:", 1))
				require.NoError(t, os.WriteFile(workflow, source, 0644))
			}
			require.ErrorContains(t, NewCompiler().CompileWorkflow(workflow), "behaviors.harness-script")
		}
	}
}

// TestGetThreatDetectionEngineIDNormalization covers the engine-id resolution rules used by
// both values of the deprecated detection flag.
func TestGetThreatDetectionEngineIDNormalization(t *testing.T) {
	compiler := NewCompiler()
	compiler.engineCatalog.Register(&EngineDefinition{ID: "python-agent", DetectionEngine: "python-agent", Behaviors: &EngineBehaviorDefinition{HarnessScript: "/* fixture */", Execution: &EngineExecutionDefinition{CommandName: "python3"}}})
	compiler.engineCatalog.Register(&EngineDefinition{ID: "custom-declared", DetectionEngine: "codex"})
	compiler.engineCatalog.Register(&EngineDefinition{ID: "custom-invalid", DetectionEngine: "harness-engine"})

	tests := []struct {
		name     string
		data     *WorkflowData
		expected string
	}{
		{name: "built-in engine unchanged", data: &WorkflowData{Engine: &EngineConfig{ID: "claude"}}, expected: "claude"},
		{name: "pi retained", data: &WorkflowData{Engine: &EngineConfig{ID: "pi"}}, expected: "pi"},
		{name: "gemini retained", data: &WorkflowData{Engine: &EngineConfig{ID: "gemini"}}, expected: "gemini"},
		{name: "custom engine validated separately", data: &WorkflowData{Engine: &EngineConfig{ID: "harness-engine"}}, expected: "harness-engine"},
		{name: "self opt-in with bundled detector", data: &WorkflowData{Engine: &EngineConfig{ID: "python-agent"}}, expected: "python-agent"},
		{name: "deprecated flag retains imported detector", data: &WorkflowData{
			Engine:         &EngineConfig{ID: "python-agent"},
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": false}},
		}, expected: "python-agent"},
		{name: "definition fallback ignored", data: &WorkflowData{Engine: &EngineConfig{ID: "custom-declared"}}, expected: "custom-declared"},
		{name: "definition fallback ignored even if invalid", data: &WorkflowData{Engine: &EngineConfig{ID: "custom-invalid"}}, expected: "custom-invalid"},
		{
			name: "explicit threat-detection engine wins",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "harness-engine"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{ID: "claude"}},
				},
			},
			expected: "claude",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, compiler.getThreatDetectionEngineID(tt.data))
		})
	}
}

func TestImportedDetectorDoesNotInheritOtherEngineModelOrBrowsingDomains(t *testing.T) {
	for _, primary := range []string{"copilot", "pi", ""} {
		assert.Empty(t, inheritedDetectionModel(&WorkflowData{Engine: &EngineConfig{ID: primary}, Model: "primary-model"}, "my-agent"))
	}
	assert.Equal(t, "provider/model", inheritedDetectionModel(&WorkflowData{Engine: &EngineConfig{ID: "my-agent"}, Model: "provider/model"}, "my-agent"))
}

func TestImportedDetectorRejectsDirectAuth(t *testing.T) {
	for _, auth := range []string{`[{"secret":"ENGINE_TOKEN"}]`, `{"type":"github-oidc"}`} {
		_, err := parseEngineDefinitionFromJSON(`{"id":"my-agent","detection-engine":"my-agent","auth":` + auth + `,"behaviors":{"secret-strategy":"universal-llm-consumer","execution":{"command-name":"python3"},"harness-script":"fixture"}}`)
		require.ErrorContains(t, err, "direct-auth imported detectors are not supported")
	}

}

func TestImportedDetectorRejectsMissingSetupAndModel(t *testing.T) {
	c := newJobBuilderCompiler()
	require.NoError(t, c.engines.registerNamedEngineDefinitionFromJSON(`{"id":"my-agent","display-name":"My Agent","detection-engine":"my-agent","behaviors":{"secret-strategy":"universal-llm-consumer","execution":{"command-name":"python3","model-env-provider-prefix":"provider/"},"harness-script":"fixture"}}`))
	data := &WorkflowData{Engine: &EngineConfig{ID: "my-agent"}, SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}
	_, err := c.buildDetectionJob(data, activationResult{hasActivation: true})
	require.ErrorContains(t, err, "no captured runtime/setup prerequisites")
	data.EnginePrerequisites = map[string]enginePrerequisites{"my-agent": {}}
	_, err = c.buildDetectionJob(data, activationResult{hasActivation: true})
	require.ErrorContains(t, err, "requires a provider-qualified model")
}

func TestImportedDetectorExplicitReplacement(t *testing.T) {
	workflow := writeCustomEngineWorkflow(t, "")
	source, err := os.ReadFile(workflow)
	require.NoError(t, err)
	content := strings.Replace(string(source), "  create-issue:", "  threat-detection:\n    engine: claude\n  create-issue:", 1)
	require.NoError(t, os.WriteFile(workflow, []byte(content), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(workflow))
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflow))
	require.NoError(t, err)
	require.Contains(t, extractJobSection(string(lock), "detection"), "stage_threat_detection_runtime.cjs\" claude")
}

func TestImportedDetectionRequiresMatchingIDAndHarness(t *testing.T) {
	for _, field := range []string{"other-engine", "harness-engine"} {
		t.Run(field, func(t *testing.T) {
			workflow := writeCustomEngineWorkflow(t, "  detection-engine: "+field+"\n")
			require.ErrorContains(t, NewCompiler().CompileWorkflow(workflow), "definition's own id with behaviors.execution.command-name and behaviors.harness-script")
		})
	}
}
