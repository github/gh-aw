//go:build !integration

package workflow

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCopilotDynamicWorkflowsExperimentalWarning(t *testing.T) {
	const warning = "Using experimental feature: copilot.dynamic-workflows"
	enabled, disabled := true, false

	tests := []struct {
		name   string
		data   *WorkflowData
		expect bool
	}{
		{name: "disabled by default", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot"}}},
		{name: "explicitly enabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", DynamicWorkflows: &enabled}}, expect: true},
		{name: "explicitly disabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", DynamicWorkflows: &disabled}}},
		{name: "SDK disabled by default", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true}}},
		{name: "SDK explicitly enabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true, DynamicWorkflows: &enabled}}, expect: true},
		{name: "SDK explicitly disabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true, DynamicWorkflows: &disabled}}},
		{name: "legacy engine", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot"}}},
		{name: "legacy engine enabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", DynamicWorkflows: &enabled}}, expect: true},
		{name: "legacy engine disabled", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", DynamicWorkflows: &disabled}}},
		{name: "engine config overrides legacy Copilot", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "claude", DynamicWorkflows: &enabled}}},
		{name: "engine config selects Copilot", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "copilot", DynamicWorkflows: &enabled}}, expect: true},
		{name: "Claude dynamic workflows", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "claude", DynamicWorkflows: &enabled}}},
		{name: "Codex", data: &WorkflowData{EngineConfig: &EngineConfig{ID: "codex"}}},
		{name: "no engine", data: &WorkflowData{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, batchMode := range []bool{false, true} {
				t.Run(map[bool]string{false: "single", true: "batch"}[batchMode], func(t *testing.T) {
					compiler := NewFileCompiler(CompilerOptions{BatchMode: batchMode})
					var output bytes.Buffer
					compiler.emitExperimentalFeatureWarningsTo(tt.data, &output)

					if tt.expect {
						assert.Equal(t, 1, compiler.BatchReport().WarningCount)
						if batchMode {
							assert.Empty(t, output.String())
							assert.Equal(t, 1, compiler.BatchReport().FeatureUsage[warning])
						} else {
							assert.Contains(t, output.String(), warning)
							assert.Zero(t, compiler.BatchReport().FeatureUsage[warning])
						}
					} else {
						assert.Empty(t, output.String())
						assert.Zero(t, compiler.BatchReport().WarningCount)
						assert.Zero(t, compiler.BatchReport().FeatureUsage[warning])
					}
				})
			}
		})
	}
}
