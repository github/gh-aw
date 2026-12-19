//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
)

func TestEarlyToolNeeds(t *testing.T) {
	t.Parallel()
	staged := model.TemplatableBool("true")
	cfg := &model.SafeOutputsConfig{Steer: true, Staged: &staged}
	assert.False(t, SteeringEnabled(cfg))
	assert.False(t, NeedsGitCommands(cfg))
	staged = "${{ inputs.staged }}"
	assert.True(t, SteeringEnabled(cfg))
	cfg.PushToPullRequestBranch = &model.PushToPullRequestBranchConfig{}
	assert.True(t, NeedsGitCommands(cfg))
}

func TestTargetBudgets(t *testing.T) {
	t.Parallel()
	max := "${{ inputs.limit }}"
	cfg := &model.SafeOutputsConfig{
		DispatchWorkflow: &model.DispatchWorkflowConfig{
			BaseSafeOutputConfig: model.BaseSafeOutputConfig{Max: &max},
			Workflows:            []string{"z-task", "a-task"},
		},
		DispatchRepository: &model.DispatchRepositoryConfig{Tools: map[string]*model.DispatchRepositoryToolConfig{
			"z-event": {Max: &max}, "a-event": {},
		}},
		CallWorkflow: &model.CallWorkflowConfig{},
	}
	assert.Equal(t, []ToolBudget{
		{Name: "dispatch-workflow", Max: &max, Targets: []string{"z_task", "a_task"}},
		{Name: "a_event"}, {Name: "z_event", Max: &max}, {Name: "call_workflow"},
	}, TargetBudgets(cfg))
	assert.Equal(t, []string{"z-task", "a-task"}, cfg.DispatchWorkflow.Workflows)
}
