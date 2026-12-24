package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func steeringTestData() *WorkflowData {
	return &WorkflowData{
		DisplayName: "Steering test",
		Prompt:      PromptConfig{MarkdownContent: "# Test"},
		SafeOutputs: &SafeOutputsConfig{
			Steer: true,
		},
	}
}

func TestBuildActivationJobCreatesSteeringIssue(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := steeringTestData()
	data.SafeOutputs.CreatePullRequests = &CreatePullRequestsConfig{}
	job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	require.NoError(t, err)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "id: create-steering-issue")
	assert.Contains(t, steps, "if: steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded != 'true' && steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'")
	assert.Contains(t, steps, "create_steering_issue.cjs")
	assert.Contains(t, job.Permissions.RenderToYAML(), "issues: write")
	assert.NotContains(t, job.Permissions.RenderToYAML(), "contents: write")
	assert.NotContains(t, job.Permissions.RenderToYAML(), "pull-requests: write")
	assert.NotContains(t, job.Permissions.RenderToYAML(), "checks: write")
	assert.Equal(t, "${{ steps.create-steering-issue.outputs.issue_number }}", job.Outputs["steering_issue_number"])
	assert.Equal(t, "${{ steps.create-steering-issue.outputs.issue_url }}", job.Outputs["steering_issue_url"])
	assert.Contains(t, steps, "GH_AW_NEEDS_ACTIVATION_OUTPUTS_STEERING_ISSUE_NUMBER: ${{ (steps.create-steering-issue.outputs.issue_number) }}")
	assert.NotContains(t, steps, "${{ needs.activation.outputs.steering_issue_number }}")
}

func TestBuildConclusionJobReusesAndCompletesSteeringIssue(t *testing.T) {
	compiler := newJobBuilderCompiler()
	job, err := compiler.buildConclusionJob(steeringTestData(), "agent", []string{"safe_outputs"})
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "GH_AW_STEERING_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}")
	assert.Contains(t, steps, "complete_steering_issue.cjs")
	assert.Contains(t, steps, `GH_AW_SAFE_OUTPUTS_DIR: "/tmp/gh-aw"`)
	assert.Contains(t, steps, "GH_AW_CREATED_PR_NUMBER: ${{ needs.safe_outputs.outputs.created_pr_number }}")
	assert.Contains(t, steps, "GH_AW_CREATED_PR_URL: ${{ needs.safe_outputs.outputs.created_pr_url }}")
	manifestDownload := strings.Index(steps, "id: download-safe-outputs-manifest")
	completionStep := strings.Index(steps, "id: complete_steering_issue")
	require.NotEqual(t, -1, manifestDownload)
	require.NotEqual(t, -1, completionStep)
	assert.Less(t, manifestDownload, completionStep)
	assert.Contains(t, job.If, "needs.activation.outputs.steering_issue_number")
	assert.Contains(t, job.Permissions.RenderToYAML(), "issues: write")
}

func TestWorkQueueParticipantCompletesSteeringIssue(t *testing.T) {
	for _, tc := range []struct {
		name        string
		queue       any
		dispatch    bool
		termination bool
	}{
		{name: "worker", queue: map[string]any{"worker": true}, termination: true},
		{name: "dispatcher", queue: true, dispatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := steeringTestData()
			data.Tools = &ToolsConfig{WorkQueue: mustDecodeWorkQueueTest(t, tc.queue)}
			if tc.dispatch {
				data.SafeOutputs.DispatchWorkflow = &DispatchWorkflowConfig{Workflows: []string{"worker"}}
			}
			data.SafeOutputs.GitHubApp = &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
			job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", []string{"safe_outputs"})
			require.NoError(t, err)
			steps := strings.Join(job.stepFragments(), "")
			require.Contains(t, job.Permissions.RenderToYAML(), "issues: write")
			require.NotContains(t, job.Permissions.RenderToYAML(), "pull-requests: write")
			require.Contains(t, steps, "id: safe-outputs-app-token")
			require.Contains(t, steps, "github-token: ${{ steps.safe-outputs-app-token.outputs.token }}")
			require.Contains(t, steps, "complete_steering_issue.cjs")
			require.Contains(t, steps, "GH_AW_STEERING_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}")
			require.Contains(t, steps, "GH_AW_NEEDS: ${{ toJSON(needs) }}")
			require.Contains(t, steps, `GH_AW_SAFE_OUTPUTS_DIR: "/tmp/gh-aw"`)
			require.Contains(t, steps, "GH_AW_CREATED_PR_NUMBER: ${{ needs.safe_outputs.outputs.created_pr_number }}")
			require.Contains(t, steps, "GH_AW_CREATED_PR_URL: ${{ needs.safe_outputs.outputs.created_pr_url }}")
			manifestDownload := strings.Index(steps, "id: download-safe-outputs-manifest")
			completionStep := strings.Index(steps, "id: complete_steering_issue")
			require.NotEqual(t, -1, manifestDownload)
			require.NotEqual(t, -1, completionStep)
			require.Less(t, manifestDownload, completionStep)
			require.NotContains(t, steps, "steps.handle_agent_failure.outputs")
			require.NotContains(t, steps, "id: handle_agent_failure")
			require.NotContains(t, steps, "id: report_failed_jobs")
			require.Contains(t, steps, "always() && job.status == 'success'")
			if tc.termination {
				require.Contains(t, steps, "needs.activation.outputs.work_queue_assignment_settled == 'true' || (needs.agent.result == 'success' && needs.safe_outputs.result == 'success')")
			} else {
				require.Contains(t, steps, "needs.agent.result == 'success' && needs.safe_outputs.result == 'success'")
			}
			if tc.termination {
				require.Contains(t, steps, "steps.worker_termination.outcome == 'success'")
				terminationStep := strings.Index(steps, "id: worker_termination")
				require.NotEqual(t, -1, terminationStep)
				require.Less(t, terminationStep, completionStep)
			} else {
				require.NotContains(t, steps, "steps.worker_termination.outcome")
			}
		})
	}
}

func TestSteeringIssueKeepsConclusionRunnableAfterComment(t *testing.T) {
	data := steeringTestData()
	data.SafeOutputs.AddComments = &AddCommentsConfig{}
	data.SafeOutputs.NoOp = &NoOpConfig{}
	data.SafeOutputs.MissingTool = &MissingToolConfig{}
	data.SafeOutputs.ReportIncomplete = &ReportIncompleteConfig{}
	data.SafeOutputs.RequestContinuation = &RequestContinuationConfig{}
	data.SafeOutputs.ThreatDetection = &ThreatDetectionConfig{}
	data.Triggers.ActivationFeedback.StatusComment.Mode = activationfeedback.StatusCommentEnabled
	job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", []string{"add_comment", "safe_outputs"})
	require.NoError(t, err)
	require.Contains(t, job.If, "!(needs.add_comment.outputs.comment_id)")
	require.Contains(t, job.If, "needs.activation.outputs.steering_issue_number != ''")
	require.NotContains(t, RenderCondition(buildConclusionCommentCondition(data.SafeOutputs)), "steering_issue_number")
	steps := strings.Join(job.stepFragments(), "")
	for _, stepID := range []string{"noop", "missing_tool", "report_incomplete", "request_continuation"} {
		require.Contains(t, steps, "id: "+stepID+"\n        if: success() && !(needs.add_comment.outputs.comment_id)")
	}
	for _, stepID := range []string{"handle_agent_failure", "report_failed_jobs", "conclusion"} {
		require.Contains(t, steps, "id: "+stepID+"\n        if: always() && !(needs.add_comment.outputs.comment_id)")
	}
	require.Contains(t, steps, "id: detection_runs\n        if: success() && (!(needs.add_comment.outputs.comment_id) || needs.detection.result != 'skipped'")

	job, err = newJobBuilderCompiler().buildConclusionJob(data, "agent", []string{"safe_outputs"})
	require.NoError(t, err)
	require.NotContains(t, strings.Join(job.stepFragments(), ""), "needs.add_comment.outputs.comment_id")
}

func TestActivationSteeringIssueWithoutDailyGuardrail(t *testing.T) {
	for _, name := range []string{"disabled", "dry-run"} {
		t.Run(name, func(t *testing.T) {
			data := steeringTestData()
			if name == "disabled" {
				data.DailyAICredits.Disabled = true
			} else {
				data.DailyAICredits = data.DailyAICredits.DryRun()
			}
			ctx := &activationJobBuildContext{data: data, outputs: make(map[string]string)}
			generated, err := newJobBuilderCompiler().jobRefs().activationSteeringIssueSteps(ctx)
			require.NoError(t, err)
			steps := renderedSharedSteps(generated)
			assert.Contains(t, steps, "id: create-steering-issue")
			assert.NotContains(t, steps, "daily-ai-credits-workflow-guardrail")
		})
	}
}

func TestBuildActivationSteeringIssueAttribution(t *testing.T) {
	data := steeringTestData()
	data.WorkflowID = "steering-test"
	data.TrackerID = "tracker-123"
	data.Source = "owner/repo/steering.md@main"
	data.Engine = &EngineConfig{ID: "copilot", Version: "1.0.0"}
	data.SafeOutputs.Messages = &SafeOutputMessagesConfig{Footer: "> Generated by {workflow_name}"}

	compiler := newJobBuilderCompiler()
	job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	require.NoError(t, err)

	steps := strings.Join(job.stepFragments(), "")
	start := strings.Index(steps, "      - name: Create steering issue\n")
	require.NotEqual(t, -1, start)
	step := strings.SplitN(steps[start:], "\n      - ", 2)[0]
	assert.Contains(t, step, `GH_AW_WORKFLOW_NAME: "Steering test"`)
	assert.Contains(t, step, `GH_AW_WORKFLOW_ID: "steering-test"`)
	assert.Contains(t, step, `GH_AW_TRACKER_ID: "tracker-123"`)
	assert.Contains(t, step, `GH_AW_WORKFLOW_SOURCE: "owner/repo/steering.md@main"`)
	assert.Contains(t, step, `GH_AW_WORKFLOW_SOURCE_URL: ${{ github.server_url }}/owner/repo/blob/main/steering.md`)
	assert.Contains(t, step, "GH_AW_ENGINE_ID: ${{ steps.generate_aw_info.outputs.engine_id }}")
	assert.Contains(t, step, "GH_AW_ENGINE_MODEL: ${{ steps.generate_aw_info.outputs.model }}")
	assert.Contains(t, step, `GH_AW_ENGINE_VERSION: "1.0.0"`)
	assert.Contains(t, step, "GH_AW_SAFE_OUTPUT_MESSAGES:")
	assert.NotContains(t, step, "needs.agent")
	assert.Less(t, strings.Index(steps, "id: generate_aw_info"), start)
}

func TestActivationSteeringIssueOmitsUnresolvedRoutedModel(t *testing.T) {
	data := steeringTestData()
	data.Engine = &EngineConfig{ID: "copilot", ModelRouting: &CopilotModelRoutingConfig{}}
	ctx := &activationJobBuildContext{data: data, outputs: make(map[string]string)}
	generated, err := newJobBuilderCompiler().jobRefs().activationSteeringIssueSteps(ctx)
	require.NoError(t, err)

	steps := renderedSharedSteps(generated)
	assert.Contains(t, steps, "GH_AW_ENGINE_ID: ${{ steps.generate_aw_info.outputs.engine_id }}")
	assert.NotContains(t, steps, "GH_AW_ENGINE_MODEL:")
	assert.NotContains(t, steps, "needs.agent")
}

func TestValidateSteeringIssue(t *testing.T) {
	expression := TemplatableBool("${{ inputs.staged }}")
	tests := []struct {
		name    string
		data    *WorkflowData
		wantErr string
	}{
		{name: "valid", data: steeringTestData()},
		{
			name: "supports normal pull request options",
			data: &WorkflowData{
				Checkout: checkout.Resolved{Disabled: true},
				SafeOutputs: &SafeOutputsConfig{
					Steer: true,
					CreatePullRequests: &CreatePullRequestsConfig{
						TargetRepoSlug:      "owner/repo",
						AllowedBranches:     []string{"feature/*"},
						AllowedBaseBranches: []string{"release/*"},
					},
				},
			},
		},
		{
			name: "failure issue repo",
			data: &WorkflowData{SafeOutputs: &SafeOutputsConfig{
				Steer:            true,
				FailureIssueRepo: "owner/repo",
			}},
			wantErr: "failure-issue-repo",
		},
		{
			name: "expression staged",
			data: &WorkflowData{SafeOutputs: &SafeOutputsConfig{
				Steer:  true,
				Staged: &expression,
			}},
			wantErr: "expression-valued staged option",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSteeringIssue(tt.data)
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestValidateSteeringIssuePermissions(t *testing.T) {
	data := steeringTestData()
	require.ErrorContains(t, validateSteeringIssuePermissions(data, permissions.NewContentsRead()), "requires issues: read")
	require.NoError(t, validateSteeringIssuePermissions(data, permissions.NewFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues: PermissionRead,
	})))
	require.NoError(t, validateSteeringIssuePermissions(data, permissions.NewFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues: PermissionWrite,
	})))
}

func TestSteeringIssueDisabledWhenStaged(t *testing.T) {
	staged := TemplatableBool("true")
	data := steeringTestData()
	data.SafeOutputs.Staged = &staged

	assert.False(t, isSteeringIssueEnabled(data))
}
