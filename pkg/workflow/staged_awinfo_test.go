//go:build !integration

package workflow

import (
	"strings"
	"testing"
)

func (c *jobBuilder) renderAwInfo(data *WorkflowData, engine CodingAgentEngine) string {
	ctx := activationJobBuildContext{data: data, engine: engine, inputs: jobInputs{engineBinding: c.engines}}
	return renderedSharedStep(ctx.awInfoStep(awInfoSettings{
		build: c.settings.compilerBuild, pin: c.getCachedActionPin("actions/github-script"),
		workflowContext: c.settings.executingWorkflowContext(data.Triggers.YAML),
		cache:           c.settings.actionCache, strict: c.settings.workflowStrict(data.WorkflowPolicy), dryRun: c.settings.dryRun,
	}))
}

func TestGenerateCreateAwInfoWithStaged(t *testing.T) {
	// Create a compiler instance
	c := newJobBuilderCompiler()

	// Test with staged: true
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")}},
			Staged:       templatableBoolPtr("true"),
		},
	}

	// Create a test engine
	engine := NewClaudeEngine()

	result := c.renderAwInfo(workflowData, engine)

	// Check that GH_AW_INFO_STAGED: "true" is included in the step env when staged is true
	if !strings.Contains(result, `GH_AW_INFO_STAGED: "true"`) {
		t.Error("Expected 'GH_AW_INFO_STAGED: \"true\"' to be included in aw_info step env when staged is true")
	}

	// Test with staged: false
	workflowData.SafeOutputs.Staged = templatableBoolPtr("false")

	result = c.renderAwInfo(workflowData, engine)

	// Check that GH_AW_INFO_STAGED: "false" is included in the step env when staged is false
	if !strings.Contains(result, `GH_AW_INFO_STAGED: "false"`) {
		t.Error("Expected 'GH_AW_INFO_STAGED: \"false\"' to be included in aw_info step env when staged is false")
	}

	// Test with no SafeOutputs config
	workflowData.SafeOutputs = nil

	result = c.renderAwInfo(workflowData, engine)

	// Check that GH_AW_INFO_STAGED: "false" is included in the step env when SafeOutputs is nil
	if !strings.Contains(result, `GH_AW_INFO_STAGED: "false"`) {
		t.Error("Expected 'GH_AW_INFO_STAGED: \"false\"' to be included in aw_info step env when SafeOutputs is nil")
	}
}
