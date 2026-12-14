//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
)

func TestClaudeRestrictivePermissions(t *testing.T) {
	data := &WorkflowData{
		Tools:       NewTools(map[string]any{"bash": false, "edit": false, "web-fetch": false, "web-search": false}),
		SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
	}
	step := strings.Join(NewClaudeEngine().GetExecutionSteps(NewMainEngineRun(data), "/tmp/log")[0], "\n")
	assert.Contains(t, step, "--permission-mode dontAsk")
	assert.Contains(t, step, "--disallowed-tools AskUserQuestion,Bash,WebFetch,WebSearch,Edit,Write,MultiEdit,NotebookEdit")
	assert.NotContains(t, step, "# - Write\n")
	assert.NotContains(t, step, "# - Bash\n")
	assert.Contains(t, step, "mcp__safeoutputs")
}

func TestClaudeWebFetchOnlyAllowedTools(t *testing.T) {
	data := &WorkflowData{
		Tools:        NewTools(map[string]any{"web-fetch": nil}),
		Slices:       FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}}},
		EngineConfig: &EngineConfig{ID: "claude", LLMProvider: LLMProviderAnthropic},
	}
	_, _, allowed := NewClaudeEngine().buildClaudeCliArgs(NewMainEngineRun(data), "/tmp/log")
	assert.Contains(t, strings.Split(allowed, ","), "WebFetch")
	assert.Contains(t, strings.Split(allowed, ","), "mcp__web-fetch__web_fetch")
	assert.NotContains(t, strings.Split(allowed, ","), "")
}

func TestClaudeScopedMemoryPermissions(t *testing.T) {
	data := &WorkflowData{
		Tools:  NewTools(map[string]any{"edit": false, "cache-memory": true}),
		Slices: FeatureSlices{Memory: memory.Config{Cache: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: ""}}}}},
	}

	allowed := NewClaudeEngine().computeAllowedClaudeToolsStringWithDynamicWorkflows(data.Tools.ToMap(), false, data.Slices.Memory.Cache, nil, nil, nil, false)
	assert.Contains(t, allowed, "Edit(//tmp/gh-aw/cache-memory/**)")
	assert.NotContains(t, allowed, "Write(")
	assert.NotContains(t, allowed, "MultiEdit(")
	assert.Equal(t, []string{"AskUserQuestion", "WebFetch", "WebSearch", "Write", "MultiEdit", "NotebookEdit"}, claudeDisabledTools(NewMainEngineRun(data), allowed))
	assert.NotContains(t, claudeDisabledTools(NewMainEngineRun(data), allowed), "Edit")
	for _, tool := range []string{"Write", "MultiEdit", "NotebookEdit"} {
		assert.Contains(t, claudeDisabledTools(NewMainEngineRun(data), allowed), tool)
	}
}

func TestClaudeEditorGrantsAreIndependent(t *testing.T) {
	for _, tt := range []struct {
		name    string
		allowed string
		denied  []string
	}{
		{name: "no editors", denied: []string{"Edit", "Write", "MultiEdit", "NotebookEdit"}},
		{name: "scoped edit only", allowed: "Edit(//tmp/memory/**)", denied: []string{"Write", "MultiEdit", "NotebookEdit"}},
		{name: "write only", allowed: "Write", denied: []string{"Edit", "MultiEdit", "NotebookEdit"}},
		{name: "all explicit editors", allowed: "Edit,Write,MultiEdit,NotebookEdit"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			denied := claudeDisabledTools(NewMainEngineRun(&WorkflowData{}), tt.allowed)
			for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit"} {
				if strings.Contains(","+tt.allowed+",", ","+tool+",") || tool == "Edit" && strings.Contains(tt.allowed, "Edit(") {
					assert.NotContains(t, denied, tool)
				} else {
					assert.Contains(t, denied, tool)
				}
			}
			for _, tool := range tt.denied {
				assert.Contains(t, denied, tool)
			}
		})
	}
}

func TestClaudeMemoryOnlyWorkflowDeniesOtherEditorsWithPermissionOverrides(t *testing.T) {
	for _, mode := range []string{"dontAsk", "acceptEdits", "bypassPermissions"} {
		t.Run(mode, func(t *testing.T) {
			data := &WorkflowData{
				Tools:        NewTools(map[string]any{"edit": false, "cache-memory": true}),
				EngineConfig: &EngineConfig{PermissionMode: mode},
				Slices:       FeatureSlices{Memory: memory.Config{Cache: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: "default"}}}}},
			}
			step := strings.Join(NewClaudeEngine().GetExecutionSteps(NewMainEngineRun(data), "/tmp/log")[0], "\n")
			assert.Contains(t, step, "Edit(//tmp/gh-aw/cache-memory/**)")
			assert.Contains(t, step, "--disallowed-tools AskUserQuestion,WebFetch,WebSearch,Write,MultiEdit,NotebookEdit")
			assert.Contains(t, step, "--permission-mode "+mode)
			assert.Contains(t, step, "GH_AW_CLAUDE_DISABLE_REPO_EDITS: true")
		})
	}
}

func TestClaudePermissionModeSchema(t *testing.T) {
	for _, mode := range []string{"dontAsk", "default", "acceptEdits", "auto", "plan", "bypassPermissions"} {
		t.Run(mode, func(t *testing.T) {
			_, err := NewCompiler(WithSkipValidation(true)).ParseWorkflowString("---\non: workflow_dispatch\nengine:\n  id: claude\n  permission-mode: "+mode+"\n---\nTask", "workflow.md")
			assert.NoError(t, err)
		})
	}

}

func TestClaudeUsesNativeCLIRetryControl(t *testing.T) {
	data := &WorkflowData{
		Name:         "claude-cli-retries",
		EngineConfig: &EngineConfig{ID: "claude"},
	}
	step := strings.Join(NewClaudeEngine().GetExecutionSteps(NewMainEngineRun(data), "/tmp/log")[0], "\n")
	assert.Contains(t, step, "CLAUDE_CODE_MAX_RETRIES: 0")
	assert.NotContains(t, step, "ANTHROPIC_MAX_RETRIES:")

	data.EngineConfig.Env = map[string]string{"CLAUDE_CODE_MAX_RETRIES": "2"}
	override := strings.Join(NewClaudeEngine().GetExecutionSteps(NewMainEngineRun(data), "/tmp/log")[0], "\n")
	assert.Contains(t, override, "CLAUDE_CODE_MAX_RETRIES: 2")
}
