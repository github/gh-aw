//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildPreActivationActivatedExpression(t *testing.T) {
	for _, tt := range []struct {
		name string
		data WorkflowData
	}{
		{"custom steps", WorkflowData{
			Triggers: TriggerSummary{ActivationHooks: activationhooks.Config{Steps: []map[string]any{{"run": "echo gate"}}}},
		}},
		{"custom needs", WorkflowData{Triggers: TriggerSummary{ActivationHooks: activationhooks.Config{Needs: []string{"prepare"}}}}},
		{"author associations", WorkflowData{
			Triggers: TriggerSummary{SkipConditions: skipconditions.Config{AuthorAssociations: map[string][]string{"issues": {"BOT"}}}},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value, err := buildPreActivationActivatedExpression(&tt.data, nil)
			require.NoError(t, err)
			assert.Equal(t, `"true"`, value)
			var outputs map[string]any
			require.NoError(t, yaml.Unmarshal([]byte("activated: "+value), &outputs))
			assert.Equal(t, "true", outputs["activated"], "job outputs must remain strings, not YAML booleans")
		})
	}
	t.Run("conditions remain expressions", func(t *testing.T) {
		conditions := []cond.ConditionNode{
			BuildComparison(BuildPropertyAccess("steps.gate.outputs.ok"), "==", BuildStringLiteral("true")),
			BuildComparison(BuildPropertyAccess("steps.check.outputs.ok"), "==", BuildStringLiteral("true")),
		}
		for _, count := range []int{1, 2} {
			value, err := buildPreActivationActivatedExpression(&WorkflowData{}, conditions[:count])
			require.NoError(t, err)
			assert.Equal(t, "${{ "+strings.Join([]string{
				"steps.gate.outputs.ok == 'true'",
				"steps.check.outputs.ok == 'true'",
			}[:count], " && ")+" }}", value)
		}
	})
	t.Run("missing checks remain an error", func(t *testing.T) {
		_, err := buildPreActivationActivatedExpression(&WorkflowData{}, nil)
		require.ErrorContains(t, err, "without activation checks or custom steps")
	})
}

func TestBuildPreActivationPermissions(t *testing.T) {
	t.Run("release mode without optional checks keeps permissions empty", func(t *testing.T) {
		c := withTestJobs(NewFileCompiler(CompilerOptions{ActionMode: ActionModeRelease}))

		setup, permissions := c.buildPreActivationPermissions(c.engines, &WorkflowData{DisplayName: "wf"}, "./actions/setup")
		steps := setup.steps
		stepsStr := strings.Join(steps, "\n")

		require.NotEmpty(t, steps)
		assert.Contains(t, stepsStr, "Setup Scripts")
		assert.NotContains(t, stepsStr, "Checkout actions folder")
		assert.Empty(t, permissions)
	})

	t.Run("centralized command grants pull request read", func(t *testing.T) {
		c := withTestJobs(NewFileCompiler(CompilerOptions{ActionMode: ActionModeRelease}))

		_, permissions := c.buildPreActivationPermissions(c.engines, &WorkflowData{
			DisplayName: "wf",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{
						Names:       []string{"triage"},
						Centralized: true,
					},
				},
			},
		}, "./actions/setup")

		assert.Contains(t, permissions.RenderToYAML(), "pull-requests: read")
	})

	t.Run("non-centralized command keeps permissions empty", func(t *testing.T) {
		c := withTestJobs(NewFileCompiler(CompilerOptions{ActionMode: ActionModeRelease}))

		_, permissions := c.buildPreActivationPermissions(c.engines, &WorkflowData{
			DisplayName: "wf",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{Names: []string{"triage"}},
				},
			},
		}, "./actions/setup")

		assert.Empty(t, permissions)
	})

	t.Run("script mode merges inferred and explicit permissions", func(t *testing.T) {
		c := withTestJobs(NewFileCompiler(CompilerOptions{ActionMode: ActionModeScript}))

		data := &WorkflowData{
			DisplayName: "wf",
			Triggers: TriggerSummary{
				TriggerAccess: triggeraccess.Config{
					RateLimit: &triggeraccess.RateLimitConfig{},
				},
				SkipConditions: skipconditions.Config{
					IfMatch: &skipconditions.MatchConfig{Query: "is:issue is:open"},
				},
				ActivationHooks: activationhooks.Config{
					Permissions: &activationhooks.Permissions{
						Scopes: map[string]string{"issues": "write"},
					},
				},
				Commands: commands.Config{
					Label: commands.LabelConfig{
						Decentralized: true,
						Events:        []string{"pull_request"},
					},
				},
			},
		}

		setup, permissions := c.buildPreActivationPermissions(c.engines, data, "./actions/setup")
		steps := setup.steps
		stepsStr := strings.Join(steps, "\n")

		require.NotEmpty(t, steps)
		assert.Contains(t, stepsStr, "Checkout actions folder")
		assert.Contains(t, permissions.RenderToYAML(), "actions: read")
		assert.Contains(t, permissions.RenderToYAML(), "contents: read")
		assert.Contains(t, permissions.RenderToYAML(), "issues: write")
		assert.Contains(t, permissions.RenderToYAML(), "pull-requests: read")
	})
}

func TestPreActivationSearchPermissions(t *testing.T) {
	for _, tc := range []struct {
		name string
		gate string
	}{
		{"skip-if-match grants issues and pull-requests read", `skip-if-match: 'is:issue is:open in:title "[airgap-guide-drift] "'`},
		{"skip-if-no-match grants issues and pull-requests read", `skip-if-no-match: "is:pr is:open"`},
		{"both gates grant issues and pull-requests read", "skip-if-match: \"is:issue is:open\"\n  skip-if-no-match: \"is:pr is:open\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workflowFile := filepath.Join(testutil.TempDir(t, "search-permissions"), "workflow.md")
			content := "---\non:\n  pull_request:\n    types: [opened]\n  " + tc.gate + "\nengine: claude\n---\n\nSearch gate workflow.\n"
			require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0600))

			compiler := NewFileCompiler(CompilerOptions{ActionMode: ActionModeRelease})
			require.NoError(t, compiler.CompileWorkflow(workflowFile))

			lockContent, err := os.ReadFile(strings.TrimSuffix(workflowFile, ".md") + ".lock.yml")
			require.NoError(t, err)
			var workflow struct {
				Permissions map[string]string `yaml:"permissions"`
				Jobs        map[string]struct {
					Permissions map[string]string `yaml:"permissions"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(lockContent, &workflow))
			assert.Empty(t, workflow.Permissions)
			job, ok := workflow.Jobs["pre_activation"]
			require.True(t, ok)
			assert.Equal(t, map[string]string{
				"issues":        "read",
				"pull-requests": "read",
			}, job.Permissions)
		})
	}
}

func TestInteractionTriggerMembership(t *testing.T) {
	c := NewCompiler()
	for _, tc := range []struct {
		on                   string
		prompt, guard, trial bool
	}{
		{"on: workflow_dispatch # issue_comment:", false, false, false},
		{`on: {workflow_dispatch: {inputs: {issue_comment: {description: "pull_request_review_comment: issues:"}}}}`, false, false, false},
		{"on: pull_request_review", true, false, false},
		{"on: [push, pull_request_review_comment]", true, true, false},
		{`"on": {"issue_comment": null}`, true, true, true},
		{"on: issues", false, false, true},
	} {
		t.Run(tc.on, func(t *testing.T) {
			data := &WorkflowData{Triggers: TriggerSummary{YAML: tc.on}}
			assert.Equal(t, tc.prompt, c.standaloneSteps().hasCommentRelatedTriggers(data))
			condition := c.standaloneSteps().applyPreActivationIfConditionGuards(data, true, "")
			assert.Equal(t, tc.guard, strings.Contains(condition, "author_association"))
			assert.Equal(t, tc.trial, hasIssueTrigger(tc.on))
		})
	}
}

func TestTrialIssueDispatchPreservesEvents(t *testing.T) {
	c := NewCompiler()
	for _, on := range []string{"on: issues", "on: [issues, push]"} {
		rendered := c.injectWorkflowDispatchForIssue(on)
		var doc map[string]map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(rendered), &doc))
		assert.Contains(t, doc["on"], "issues")
		if strings.Contains(on, "push") {
			assert.Contains(t, doc["on"], "push")
		}
		assert.Contains(t, doc["on"], "workflow_dispatch")
		assert.Contains(t, rendered, "issue_number:")
	}
}

func TestApplyPreActivationIfConditionGuards(t *testing.T) {
	baseIf := "github.ref == 'refs/heads/main'"

	t.Run("combines label and comment-author guards when eligible", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Triggers: TriggerSummary{
				LabelNames: []string{"bug"}, YAML: "issue_comment:\n  types: [created]\n",
				TriggerAccess: triggeraccess.Config{Bots: []string{"dependabot[bot]"}},
			},
		}

		result := c.standaloneSteps().applyPreActivationIfConditionGuards(data, true, baseIf)

		assert.Contains(t, result, "github.event.label == null")
		assert.Contains(t, result, "github.event.label.name == 'bug'")
		assert.Contains(t, result, "author_association")
		assert.Contains(t, result, baseIf)
	})

	t.Run("does not add comment-author guard for expression-based bot list", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Triggers: TriggerSummary{
				YAML:          "issue_comment:\n  types: [created]\n",
				TriggerAccess: triggeraccess.Config{Bots: []string{"${{ vars.ALLOWED_BOT }}"}},
			},
		}

		result := c.standaloneSteps().applyPreActivationIfConditionGuards(data, true, baseIf)

		assert.NotContains(t, result, "author_association")
		assert.Equal(t, baseIf, result)
	})

	t.Run("adds skip-author-associations guard", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Triggers: TriggerSummary{
				SkipConditions: skipconditions.Config{
					AuthorAssociations: map[string][]string{
						"issue_comment": {"OWNER", "MEMBER"},
					},
				},
			},
		}

		result := c.standaloneSteps().applyPreActivationIfConditionGuards(data, false, "")

		assert.Contains(t, result, "github.event_name")
		assert.Contains(t, result, "github.event.comment.author_association")
	})
}

func TestBuildPreActivationJob(t *testing.T) {
	c := withTestJobs(NewFileCompiler(CompilerOptions{ActionMode: ActionModeDev}))

	data := &WorkflowData{
		DisplayName: "pre-activation unit test",
		If:          "github.ref == 'refs/heads/main'",
		Triggers: TriggerSummary{
			LabelNames: []string{"bug"}, YAML: "issue_comment:\n  types: [created]\n",
			TriggerAccess: triggeraccess.Config{
				Bots: []string{"dependabot[bot]"},
			},
			ActivationHooks: activationhooks.Config{
				Needs: []string{"prepare", "prepare"},
				Steps: []map[string]any{
					{
						"id":   "gate",
						"run":  "echo gate",
						"name": "gate",
					},
				},
			},
		},
	}

	job, err := c.buildPreActivationJob(c.engines, data, true)
	require.NoError(t, err)
	require.NotNil(t, job)

	assert.Contains(t, job.If, "github.event.label == null")
	assert.Contains(t, job.If, "author_association")
	assert.Contains(t, job.If, data.If)
	assert.Equal(t, []string{"prepare"}, job.Needs)
	assert.Contains(t, job.Outputs, "gate_result")
	assert.Contains(t, job.Outputs, "matched_command")
	assert.Contains(t, job.Outputs["matched_command"], "''")
}
