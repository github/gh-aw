//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
)

// Helper functions for test data creation

// createTestCompiler creates a new compiler for testing
func createTestCompiler(t *testing.T) *Compiler {
	t.Helper()
	return NewCompiler()
}

// createTestWorkflowData creates test workflow data with threat detection config
func createTestWorkflowData(t *testing.T, threatConfig *ThreatDetectionConfig) *WorkflowData {
	t.Helper()
	return &WorkflowData{
		DisplayName: "Test Workflow",
		Description: "Test Description",
		Prompt:      PromptConfig{MarkdownContent: "Test markdown content"},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{
			"gh-aw-detection": false,
		}},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: threatConfig,
		},
	}
}

// TestThreatDetectionSteps_UseFilePathReferences verifies that threat detection
// uses file path references instead of inline content
func TestThreatDetectionSteps_UseFilePathReferences(t *testing.T) {
	compiler := createTestCompiler(t)
	data := createTestWorkflowData(t, &ThreatDetectionConfig{})

	steps := compiler.standaloneSteps().buildDetectionJobSteps(data, activationResult{hasActivation: true})
	stepsString := strings.Join(steps, "")

	tests := []struct {
		name        string
		shouldExist bool
		substring   string
		message     string
	}{
		{
			name:        "requires setup script",
			shouldExist: true,
			substring:   "stage_threat_detection_runtime.cjs",
			message:     "threat detection steps should include stage_threat_detection_runtime.cjs for script execution",
		},
		{
			name:        "no inline template",
			shouldExist: false,
			substring:   "const templateContent = `# Threat Detection Analysis",
			message:     "threat detection should read template from file, not pass it inline",
		},
		{
			name:        "calls main without parameters",
			shouldExist: true,
			substring:   "await main()",
			message:     "threat detection should call main function without parameters",
		},
		{
			name:        "no environment variable for agent output",
			shouldExist: false,
			substring:   "AGENT_OUTPUT: ${{ needs.agent.outputs.output }}",
			message:     "threat detection should not pass agent output via environment variable to avoid CLI argument length overflow",
		},
		{
			name:        "no old AGENT_OUTPUT replacement",
			shouldExist: false,
			substring:   ".replace(/{AGENT_OUTPUT}/g, process.env.AGENT_OUTPUT",
			message:     "threat detection should not replace {AGENT_OUTPUT} with environment variable content",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.shouldExist {
				assert.Contains(t, stepsString, tt.substring, tt.message)
			} else {
				assert.NotContains(t, stepsString, tt.substring, tt.message)
			}
		})
	}
}

// TestBundledThreatDetectionConfiguresContextEnvironment tests threat analysis step generation
func TestBundledThreatDetectionConfiguresContextEnvironment(t *testing.T) {
	tests := []struct {
		name      string
		data      *WorkflowData
		checkStep func(*testing.T, string)
	}{
		{
			name: "basic threat detection without custom prompt",
			data: createTestWorkflowData(t, &ThreatDetectionConfig{}),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, "Execute threat detection with AWF", "should have setup step")
				assert.Contains(t, stepsString, "stage_threat_detection_runtime.cjs", "should require setup script")
				assert.NotContains(t, stepsString, "CUSTOM_PROMPT:", "should not have custom prompt env var")
			},
		},
		{
			name: "with custom prompt",
			data: createTestWorkflowData(t, &ThreatDetectionConfig{
				Prompt: "Focus on SQL injection vulnerabilities",
			}),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, "CUSTOM_PROMPT: \"Focus on SQL injection vulnerabilities\"", "should include custom prompt")
			},
		},
		{
			name: "includes workflow context env vars",
			data: createTestWorkflowData(t, &ThreatDetectionConfig{}),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, "WORKFLOW_NAME: \"Test Workflow\"", "should include workflow name")
				assert.Contains(t, stepsString, "WORKFLOW_DESCRIPTION: \"Test Description\"", "should include workflow description")
			},
		},
		{
			name: "includes HAS_PATCH env var",
			data: createTestWorkflowData(t, &ThreatDetectionConfig{}),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, "HAS_PATCH: ${{ needs.agent.outputs.has_patch }}", "should include HAS_PATCH env var from agent job output")
			},
		},
		{
			name: "includes GH_AW_DETECTION_CONTINUE_ON_ERROR env var with default (true)",
			data: createTestWorkflowData(t, &ThreatDetectionConfig{}),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, "GH_AW_DETECTION_CONTINUE_ON_ERROR:", "should include GH_AW_DETECTION_CONTINUE_ON_ERROR env var in setup step")
				assert.Contains(t, stepsString, `GH_AW_DETECTION_CONTINUE_ON_ERROR: "true"`, "default should be true")
			},
		},
		{
			name: "includes GH_AW_DETECTION_CONTINUE_ON_ERROR env var when strict mode",
			data: func() *WorkflowData {
				f := false
				return createTestWorkflowData(t, &ThreatDetectionConfig{ContinueOnError: &f})
			}(),
			checkStep: func(t *testing.T, stepsString string) {
				assert.Contains(t, stepsString, `GH_AW_DETECTION_CONTINUE_ON_ERROR: "false"`, "strict mode should emit false")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := createTestCompiler(t)
			steps := compiler.standaloneSteps().buildExternalDetectorExecutionStep(tt.data)
			stepsString := strings.Join(steps, "")

			tt.checkStep(t, stepsString)
		})
	}
}
