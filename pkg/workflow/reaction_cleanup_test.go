//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
)

func TestReactionCleanupConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reaction string
		enabled  bool
		invalid  bool
	}{
		{"scalar unchanged", "eyes", false, false},
		{"object default unchanged", "{type: eyes}", false, false},
		{"enabled", "{type: eyes, remove-on-complete: true}", true, false},
		{"explicit false", "{type: eyes, remove-on-complete: false}", false, false},
		{"default eyes", "{remove-on-complete: true}", true, false},
		{"none", "{type: none, remove-on-complete: true}", false, false},
		{"invalid boolean", "{remove-on-complete: sometimes}", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "reaction.md")
			content := "---\non:\n  issues:\n    types: [opened]\n  reaction: " + tc.reaction + "\n  status-comment: false\nstrict: false\n---\nTest reaction cleanup.\n"
			require.NoError(t, os.WriteFile(file, []byte(content), 0600))
			c := NewCompiler()
			data, err := c.ParseWorkflowFile(file)
			if tc.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.enabled, reactionCleanupEnabled(data.Triggers))
			yaml, _, _, err := c.generateYAML(data, file)
			require.NoError(t, err)
			assert.Equal(t, tc.enabled, strings.Contains(yaml, "Remove trigger reaction on completion"))
			assert.Equal(t, tc.enabled, strings.Contains(yaml, "reaction_id: ${{ steps.react.outputs.reaction-id }}"))
			assert.NotContains(t, yaml, "Update reaction comment with completion status")
			if tc.enabled {
				assert.Contains(t, yaml, "GH_AW_REMOVE_REACTION_ID: ${{ needs.activation.outputs.reaction_id }}")
				assert.Contains(t, yaml, "if: always() && needs.activation.outputs.reaction_id != ''")
			}
		})
	}
}

func TestReactionCleanupConclusion(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Triggers: TriggerSummary{
			YAML:               "on:\n  issues:\n    types: [opened]",
			ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
		},
		SafeOutputs: &SafeOutputsConfig{},
	}
	c := newJobBuilderCompiler()
	job, err := c.buildConclusionJob(data, "agent", []string{"add_comment"})
	require.NoError(t, err)
	require.NotNil(t, job)
	// Cleanup must run even if the agent was skipped or a safe output posted a comment.
	assert.Contains(t, job.If, "|| always() && needs.activation.outputs.reaction_id != ''")
	assert.Contains(t, job.Permissions.RenderToYAML(), "issues: write")
	assert.NotContains(t, job.Permissions.RenderToYAML(), "discussions: write")
	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "github-token: ${{ secrets.GITHUB_TOKEN }}")
	assert.NotContains(t, steps, "Update reaction comment")

	data.Triggers.ActivationCredentials.GitHubToken = "${{ secrets.REACTION_TOKEN }}"
	steps = renderedSharedSteps(c.jobRefs().buildReactionCleanupSteps(new(appTokenOrigins), data.Triggers))
	assert.Contains(t, steps, "github-token: ${{ secrets.REACTION_TOKEN }}")
	baseline := *data
	baseline.Triggers.ActivationFeedback.Reaction.RemoveOnComplete = false
	assert.Equal(t, computeConclusionJobPermissions(&baseline).RenderToYAML(), computeConclusionJobPermissions(data).RenderToYAML())

	data.Triggers.ActivationCredentials.GitHubApp = &GitHubAppConfig{
		AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}",
	}
	steps = renderedSharedSteps(c.jobRefs().buildReactionCleanupSteps(new(appTokenOrigins), data.Triggers))
	assert.Contains(t, steps, "id: activation-app-token")
	assert.Contains(t, steps, "permission-issues: write")
	assert.Contains(t, steps, "github-token: ${{ steps.activation-app-token.outputs.token }}")
	assert.NotContains(t, steps, "permission-discussions: write")
	assert.Contains(t, steps, "skip-token-revoke: false")

	data.Triggers.YAML = "on:\n  workflow_call:"
	steps = renderedSharedSteps(c.jobRefs().buildReactionCleanupSteps(new(appTokenOrigins), data.Triggers))
	assert.Contains(t, steps, "repositories: ${{ github.event.repository.name }}")
	assert.NotContains(t, steps, "repositories: ${{ needs.activation.outputs.target_repo_name }}")
	assert.Contains(t, steps, "owner: ${{ github.repository_owner }}")
}

func TestReactionCleanupRunsAfterConclusionReporting(t *testing.T) {
	for _, tc := range []struct {
		name      string
		workQueue bool
	}{
		{name: "standard conclusion"},
		{name: "work queue conclusion", workQueue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				Triggers: TriggerSummary{
					YAML:               "on:\n  issues:\n    types: [opened]",
					ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
				},
				SafeOutputs: &SafeOutputsConfig{},
			}
			if tc.workQueue {
				data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
			}
			job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			allSteps := strings.Join(job.stepFragments(), "")
			cleanupIndex := strings.Index(allSteps, "Remove trigger reaction on completion")
			require.NotEqual(t, -1, cleanupIndex)
			assert.Greater(t, cleanupIndex, strings.Index(allSteps, "Retry upload usage artifact"))
		})
	}
}

func TestReactionCleanupTargetPermissions(t *testing.T) {
	for _, tc := range []struct {
		trigger string
		scope   PermissionScope
	}{
		{"issues", PermissionIssues},
		{"issue_comment", PermissionIssues},
		{"pull_request", PermissionPullRequests},
		{"pull_request_review_comment", PermissionPullRequests},
		{"discussion", PermissionDiscussions},
		{"discussion_comment", PermissionDiscussions},
	} {
		t.Run(tc.trigger, func(t *testing.T) {
			data := &WorkflowData{
				Triggers: TriggerSummary{
					YAML:               "on:\n  " + tc.trigger + ":\n    types: [created]",
					ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
				},
				SafeOutputs: &SafeOutputsConfig{},
			}
			level, ok := computeConclusionJobPermissions(data).Get(tc.scope)
			require.True(t, ok)
			assert.Equal(t, PermissionWrite, level)
		})
	}
}

func TestReactionCleanupDryRun(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
		},
		SafeOutputs: &SafeOutputsConfig{},
	}
	c := newJobBuilderCompiler()
	c.settings.dryRun = true
	dry := c.dryRunWorkflowData(data)
	assert.False(t, dry.Triggers.ActivationFeedback.Reaction.RemoveOnComplete)
	assert.Equal(t, activationfeedback.ReactionNone, dry.Triggers.ActivationFeedback.Reaction.Type)
	assert.Empty(t, c.jobRefs().buildReactionCleanupSteps(new(appTokenOrigins), dry.Triggers))
	assert.True(t, data.Triggers.ActivationFeedback.Reaction.RemoveOnComplete)
	assert.Equal(t, activationfeedback.ReactionEyes, data.Triggers.ActivationFeedback.Reaction.Type)
}

func TestReactionCleanupDoesNotExpandSafeOutputAppToken(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{
			YAML:               "on:\n  discussion:\n    types: [created]",
			ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
		},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID: "${{ vars.SAFE_OUTPUT_APP_ID }}", PrivateKey: "${{ secrets.SAFE_OUTPUT_APP_KEY }}",
			},
		},
	}
	c := newJobBuilderCompiler()
	assert.Contains(t, computeConclusionJobPermissions(data).RenderToYAML(), "discussions: write")
	setup := strings.Join(c.buildConclusionSetupSteps(new(appTokenOrigins), c.engines, data, c.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)).fragments(), "")
	assert.NotContains(t, setup, "permission-discussions:")
	cleanup := renderedSharedSteps(c.jobRefs().buildReactionCleanupSteps(new(appTokenOrigins), data.Triggers))
	assert.Contains(t, cleanup, "github-token: ${{ secrets.GITHUB_TOKEN }}")
	assert.NotContains(t, cleanup, "safe-outputs-app-token")
}
