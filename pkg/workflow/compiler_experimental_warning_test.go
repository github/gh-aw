//go:build !integration

package workflow

import (
	"bytes"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
)

func TestExperimentalFeatureNoticeClassification(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
		data := &WorkflowData{
			Tools:          &ToolsConfig{LSP: lsp.Resolved{AgentServers: map[string]LSPServerConfig{"typescript": {}}}},
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": true}},
		}
		var output bytes.Buffer
		emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
		assert.Equal(t, 1, compiler.BatchReport().WarningCount)
		assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
		if batch {
			assert.Equal(t, 1, compiler.BatchReport().FeatureUsage["Using experimental feature: lsp"])
		} else {
			assert.Contains(t, output.String(), "Using experimental feature: lsp")
		}
	}
}

func TestExperimentalWarningAccounting(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
		compiler.IncrementWarningCount()
		assert.Zero(t, compiler.BatchReport().ExperimentalWarnings)
		compiler.IncrementExperimentalWarningCount()
		assert.Equal(t, 2, compiler.BatchReport().WarningCount)
		assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
		compiler.ResetWarningCount()
		assert.Zero(t, compiler.BatchReport().WarningCount)
		assert.Zero(t, compiler.BatchReport().ExperimentalWarnings)
	}
}

func TestSandboxedRunStepsExperimentalNoticeClassification(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		data *WorkflowData
		want int
	}{
		{name: "plain steps", data: &WorkflowData{}},
		{name: "top-level network only", data: &WorkflowData{Network: NetworkPermissions{Allowed: []string{"defaults"}}}},
		{name: "agent steps", data: &WorkflowData{SandboxedAgentStepCount: 2}, want: 1},
		{name: "custom job steps", data: &WorkflowData{Jobs: map[string]any{"build": map[string]any{"steps": []any{map[string]any{"run": "echo hi", "network": map[string]any{}}}}}}, want: 1},
		{name: "custom job pre-steps", data: &WorkflowData{Jobs: map[string]any{"build": map[string]any{"pre-steps": []any{map[string]any{"run": "echo hi", "sandbox": map[string]any{}}}}}}, want: 1},
		{name: "plain custom job", data: &WorkflowData{Jobs: map[string]any{"build": map[string]any{"steps": []any{map[string]any{"run": "echo hi"}}}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, batch := range []bool{false, true} {
				compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
				var output bytes.Buffer
				emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, tt.data, &output)
				assert.Equal(t, tt.want, compiler.BatchReport().ExperimentalWarnings)
				assert.Equal(t, tt.want, compiler.BatchReport().WarningCount)
				const warning = "Using experimental feature: sandboxed run steps"
				if batch {
					assert.Empty(t, output.String())
					assert.Equal(t, tt.want, compiler.BatchReport().FeatureUsage[warning])
				} else {
					assert.Equal(t, tt.want, bytes.Count(output.Bytes(), []byte(warning)))
					assert.Empty(t, compiler.BatchReport().FeatureUsage)
				}
			}
		})
	}
}

func TestSkipIfDecisionExperimentalNoticeClassification(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		for _, data := range []*WorkflowData{
			{},
			{SkipIfDecision: skipifdecision.Config{Questions: []string{}}},
		} {
			compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
			var output bytes.Buffer
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
			assert.Empty(t, output.String())
			assert.Zero(t, compiler.BatchReport().ExperimentalWarnings)
			assert.Empty(t, compiler.BatchReport().FeatureUsage)
		}
		compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
		var output bytes.Buffer
		emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, &WorkflowData{
			SkipIfDecision: skipifdecision.Config{Questions: []string{"Done?"}},
		}, &output)
		assert.Equal(t, 1, compiler.BatchReport().WarningCount)
		assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
		const warning = "Using experimental feature: skip-if-decision"
		if batch {
			assert.Empty(t, output.String())
			assert.Equal(t, map[string]int{warning: 1}, compiler.BatchReport().FeatureUsage)
		} else {
			assert.Contains(t, output.String(), warning)
			assert.Empty(t, compiler.BatchReport().FeatureUsage)
		}
	}
}

func TestDurableExperimentalNoticeClassification(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		for _, engine := range []string{"copilot", "claude", "codex", "gemini", "agy", "pi", "custom"} {
			compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
			data := &WorkflowData{Engine: &EngineConfig{ID: engine}}
			var output bytes.Buffer
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
			assert.Empty(t, output.String())
			assert.Zero(t, compiler.BatchReport().ExperimentalWarnings)
			assert.Empty(t, compiler.BatchReport().FeatureUsage)

			data.Engine.Durable = &DurableConfig{RetentionDays: 7}
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
			assert.Equal(t, 1, compiler.BatchReport().WarningCount, "engine: %s, batch: %t", engine, batch)
			assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
			const warning = "Using experimental feature: engine.durable"
			if batch {
				assert.Empty(t, output.String())
				assert.Equal(t, map[string]int{warning: 1}, compiler.BatchReport().FeatureUsage)
			} else {
				assert.Contains(t, output.String(), warning)
				assert.Empty(t, compiler.BatchReport().FeatureUsage)
			}
		}
	}
}

func TestStableSafeOutputsNoExperimentalWarning(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{
				DispatchRepository: &DispatchRepositoryConfig{},
				ApproveWorkflowRun: &ApproveWorkflowRunConfig{},
				ReplaceLabel:       &ReplaceLabelConfig{},
				UploadCodeCoverage: &UploadCodeCoverageConfig{},
				Steer:              true,
			},
		}
		var output bytes.Buffer
		emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
		assert.Empty(t, output.String(), "batch mode: %t", batch)
		assert.Zero(t, compiler.BatchReport().WarningCount, "batch mode: %t", batch)
		assert.Zero(t, compiler.BatchReport().ExperimentalWarnings, "batch mode: %t", batch)
		assert.Empty(t, compiler.BatchReport().FeatureUsage, "batch mode: %t", batch)
	}
}

func TestMergePullRequestExperimentalNoticeClassification(t *testing.T) {
	t.Parallel()
	for _, batch := range []bool{false, true} {
		compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{MergePullRequest: &MergePullRequestConfig{}},
		}
		var output bytes.Buffer
		emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
		assert.Equal(t, 1, compiler.BatchReport().WarningCount, "batch mode: %t", batch)
		assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings, "batch mode: %t", batch)
		const warning = "Using experimental feature: merge-pull-request"
		if batch {
			assert.Empty(t, output.String())
			assert.Equal(t, 1, compiler.BatchReport().FeatureUsage[warning])
		} else {
			assert.Contains(t, output.String(), warning)
			assert.Empty(t, compiler.BatchReport().FeatureUsage)
		}
	}
}

func TestIssueIntentExperimentalNoticeClassification(t *testing.T) {
	t.Parallel()
	enabled, disabled := true, false
	tests := []struct {
		name        string
		safeOutputs func() *SafeOutputsConfig
		wantWarning bool
	}{
		{
			name: "enabled on close-issue",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{CloseIssues: &CloseIssuesConfig{}, AddLabels: &AddLabelsConfig{}}
				so.CloseIssues.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on add-labels",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{CloseIssues: &CloseIssuesConfig{}, AddLabels: &AddLabelsConfig{}}
				so.AddLabels.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on assign-to-agent",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{AssignToAgent: &AssignToAgentConfig{}}
				so.AssignToAgent.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on assign-to-user",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{AssignToUser: &AssignToUserConfig{}}
				so.AssignToUser.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on set-issue-type",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{SetIssueType: &SetIssueTypeConfig{}}
				so.SetIssueType.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on set-issue-field",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{SetIssueField: &SetIssueFieldConfig{}}
				so.SetIssueField.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "enabled on multiple outputs counts once",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{AddLabels: &AddLabelsConfig{}, AssignToUser: &AssignToUserConfig{}}
				so.AddLabels.IssueIntent = &enabled
				so.AssignToUser.IssueIntent = &enabled
				return so
			},
			wantWarning: true,
		},
		{
			name: "explicitly disabled on all outputs",
			safeOutputs: func() *SafeOutputsConfig {
				so := &SafeOutputsConfig{
					CloseIssues:   &CloseIssuesConfig{},
					AddLabels:     &AddLabelsConfig{},
					AssignToAgent: &AssignToAgentConfig{},
					AssignToUser:  &AssignToUserConfig{},
					SetIssueType:  &SetIssueTypeConfig{},
					SetIssueField: &SetIssueFieldConfig{},
				}
				so.CloseIssues.IssueIntent = &disabled
				so.AddLabels.IssueIntent = &disabled
				so.AssignToAgent.IssueIntent = &disabled
				so.AssignToUser.IssueIntent = &disabled
				so.SetIssueType.IssueIntent = &disabled
				so.SetIssueField.IssueIntent = &disabled
				return so
			},
		},
		{
			name: "omitted",
			safeOutputs: func() *SafeOutputsConfig {
				return &SafeOutputsConfig{CloseIssues: &CloseIssuesConfig{}, SetIssueField: &SetIssueFieldConfig{}}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			compiler := NewCompiler()
			data := &WorkflowData{SafeOutputs: tt.safeOutputs()}
			var output bytes.Buffer
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, data, &output)
			if tt.wantWarning {
				assert.Contains(t, output.String(), "Using experimental feature: issue-intent", "issue-intent: true should emit the experimental warning")
				assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings, "exactly one experimental warning should be counted")
			} else {
				assert.NotContains(t, output.String(), "issue-intent", "issue-intent warning should not be emitted")
				assert.Zero(t, compiler.BatchReport().ExperimentalWarnings, "no experimental warnings should be counted")
			}
		})
	}
}
