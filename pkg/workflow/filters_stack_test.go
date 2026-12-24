package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func TestApplyPullRequestStackFilter_DefaultMaxStack(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": map[string]any{
			"pull_request": map[string]any{
				"types": []any{"opened"},
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Contains(t, workflowData.If, "github.event.pull_request.stack == null")
	// max-stack: 1 (default) uses equality (== size) rather than arithmetic (+ N > size)
	// GitHub Actions expressions do not support arithmetic operators.
	assert.Contains(t, workflowData.If, "github.event.pull_request.stack.position == github.event.pull_request.stack.size")
	assert.NotContains(t, workflowData.If, "+", "job-level if must not contain arithmetic operators")
}

func TestApplyPullRequestStackFilter_ConfiguredMaxStack(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": map[string]any{
			"pull_request": map[string]any{
				"types":     []any{"opened"},
				"max-stack": 3,
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	// For max-stack: N > 1, the arithmetic check must be in a PreStep, not in job-level if:
	assert.Empty(t, workflowData.If, "job-level if should not contain arithmetic for max-stack > 1")
	preSteps := workflowyaml.SharedSteps(stackGateStep(workflowData.Triggers.PullRequestMaxStack))
	assert.Contains(t, preSteps, "Stack position gate (max-stack: 3)")
	assert.Contains(t, preSteps, "max_stack=3")
	assert.Contains(t, preSteps, "STACK_POSITION + max_stack <= STACK_SIZE")
	assert.NotContains(t, workflowData.If, "+", "job-level if must not contain arithmetic operators")
}

func TestApplyPullRequestStackFilter_ConfiguredMaxStackInArrayTriggerForm(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": []any{
			map[string]any{
				"pull_request": map[string]any{
					"types":     []any{"opened"},
					"max-stack": 2,
				},
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Empty(t, workflowData.If, "job-level if should not contain arithmetic for max-stack > 1")
	assert.Contains(t, workflowyaml.SharedSteps(stackGateStep(workflowData.Triggers.PullRequestMaxStack)), "Stack position gate (max-stack: 2)")
}

func TestApplyPullRequestStackFilter_Disabled(t *testing.T) {
	workflowData := &WorkflowData{If: "github.actor != 'dependabot[bot]'"}
	frontmatter := map[string]any{
		"on": map[string]any{
			"pull_request": map[string]any{
				"types":     []any{"opened"},
				"max-stack": -1,
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Equal(t, "github.actor != 'dependabot[bot]'", workflowData.If)
	assert.Empty(t, workflowData.PreSteps)
}

func TestApplyPullRequestStackFilter_SimplePullRequestTrigger(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": "pull_request",
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	// String trigger form — max-stack defaults to 1, so equality expression is used
	assert.Contains(t, workflowData.If, "github.event.pull_request.stack.position == github.event.pull_request.stack.size")
	assert.NotContains(t, workflowData.If, "+", "job-level if must not contain arithmetic operators")
}

func TestApplyPullRequestStackFilter_SimplePullRequestReviewTrigger(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": "pull_request_review",
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Contains(t, workflowData.If, "github.event_name != 'pull_request_review'")
	assert.Contains(t, workflowData.If, "github.event.pull_request.stack.position == github.event.pull_request.stack.size")
	assert.NotContains(t, workflowData.If, "+", "job-level if must not contain arithmetic operators")
}

func TestApplyPullRequestStackFilter_PullRequestReviewConfiguredMaxStack(t *testing.T) {
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{
		"on": map[string]any{
			"pull_request_review": map[string]any{
				"types":     []any{"submitted"},
				"max-stack": 2,
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Empty(t, workflowData.If, "job-level if should not contain arithmetic for max-stack > 1")
	preSteps := workflowyaml.SharedSteps(stackGateStep(workflowData.Triggers.PullRequestMaxStack))
	assert.Contains(t, preSteps, "Stack position gate (max-stack: 2)")
	assert.Contains(t, preSteps, "max_stack=2")
	// Intermediate positions are gated via inequality: skip when position + N <= size
	assert.Contains(t, preSteps, "STACK_POSITION + max_stack <= STACK_SIZE")
	assert.Contains(t, preSteps, "github.event_name == 'pull_request_review'")
	assert.NotContains(t, workflowData.If, "+", "job-level if must not contain arithmetic operators")
}

func TestApplyPullRequestStackFilter_NoPullRequestTrigger(t *testing.T) {
	workflowData := &WorkflowData{If: "github.actor != 'dependabot[bot]'"}
	frontmatter := map[string]any{
		"on": map[string]any{
			"push": map[string]any{
				"branches": []any{"main"},
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Equal(t, "github.actor != 'dependabot[bot]'", workflowData.If)
	assert.Empty(t, workflowData.PreSteps)
}

func TestApplyPullRequestStackFilter_ExistingPreStepsAppended(t *testing.T) {
	workflowData := &WorkflowData{
		PreSteps: testSteps(t, "pre-steps:\n- name: existing-step\n  run: |\n    echo hello\n"),
	}
	frontmatter := map[string]any{
		"on": map[string]any{
			"pull_request": map[string]any{
				"types":     []any{"opened"},
				"max-stack": 2,
			},
		},
	}

	part, limit := pullRequestStackFilter(frontmatter)
	workflowData.Triggers.PullRequestMaxStack = limit
	workflowData.If = combineTriggerConditions(workflowData.If, part)

	assert.Contains(t, testSection(t, "steps", workflowData.PreSteps), "existing-step")
	assert.NotContains(t, testSection(t, "steps", workflowData.PreSteps), "Stack position gate")
	assert.Contains(t, workflowyaml.SharedSteps(stackGateStep(workflowData.Triggers.PullRequestMaxStack)), "Stack position gate (max-stack: 2)")
	var generated strings.Builder
	var result agentResult
	require.NoError(t, result.writeAgentSection(&generated, workflowData, "pre-steps", workflowData.PreSteps))
	rendered := strings.Join(testPrepared(preparedJobSteps{steps: []string{generated.String()}, stepSlots: result.generatedSlots(0)}), "")
	idx1 := strings.Index(rendered, "existing-step")
	idx2 := strings.Index(rendered, "Stack position gate")
	require.NotEqual(t, -1, idx1)
	assert.Greater(t, idx2, idx1, "stack gate step should appear after existing pre-steps")
}
