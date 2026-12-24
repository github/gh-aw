//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestConclusionReportContributions(t *testing.T) {
	disabled := noopConclusion(nil, noopConclusionFacts{})
	require.Nil(t, disabled.step)
	require.Empty(t, disabled.outputs)
	require.NotContains(t, disabled.commentEnv.rendered(), "steps.noop")
	noop := noopConclusion(&NoOpConfig{}, noopConclusionFacts{mainJob: "review", evals: true})
	require.NotNil(t, noop.step)
	require.Contains(t, noop.step.CustomEnvVars.rendered(), "needs.review.outputs.aic")
	require.Contains(t, noop.step.CustomEnvVars.rendered(), "needs.evals.outputs.aic")
	require.Contains(t, noop.commentEnv.rendered(), noop.outputs["noop_comment_body"])

	detection := detectionConclusion(true, false, nil)
	require.Nil(t, detection.step)
	require.Contains(t, detection.commentEnv.rendered(), "needs.detection.outputs.detection_reason")
	require.NotContains(t, detectionConclusion(false, false, nil).commentEnv.rendered(), "needs.detection.")

	config := &IssueReportingConfig{Labels: []string{"triage"}, CreateIssue: new("${{ inputs.file }}")}
	config.GitHubToken = "${{ secrets.REPORT_TOKEN }}"
	for _, tc := range []struct {
		report         conclusionReport
		prefix, output string
	}{
		{missingToolConclusion(config, nil), "GH_AW_MISSING_TOOL", "tools_reported"},
		{incompleteConclusion(config, nil), "GH_AW_REPORT_INCOMPLETE", "incomplete_count"},
	} {
		step := tc.report.step
		require.NotNil(t, step)
		require.Equal(t, config.GitHubToken, step.CustomToken)
		require.Contains(t, step.CustomEnvVars.rendered(), tc.prefix+"_CREATE_ISSUE: ${{ inputs.file }}")
		require.Contains(t, step.CustomEnvVars.rendered(), tc.prefix+`_LABELS: "[\"triage\"]"`)
		require.Equal(t, "${{ steps."+step.StepID+".outputs."+tc.output+" }}", tc.report.outputs[tc.output])
	}
}

func TestConclusionReportSlots(t *testing.T) {
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{
		RequestContinuation: &RequestContinuationConfig{}, NoOp: &NoOpConfig{},
		ThreatDetection: &ThreatDetectionConfig{}, MissingTool: &MissingToolConfig{}, ReportIncomplete: &ReportIncompleteConfig{},
	}}
	job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", nil)
	require.NoError(t, err)
	last := -1
	for _, id := range []string{"request_continuation", "noop", "detection_runs", "missing_tool", "report_incomplete"} {
		at := job.steps.Position(id)
		require.GreaterOrEqual(t, at, 0, id)
		require.Greater(t, at, last)
		require.Contains(t, job.stepFragments()[at], "        id: "+id+"\n")
		last = at
	}
}

func TestConclusionMemoryScopes(t *testing.T) {
	out := memoryConclusion(memory.Config{
		Repo:  &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "notes"}}},
		Cache: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: "default"}}},
	}, "review")
	require.Contains(t, out.jobEnv["GH_AW_MEMORY_SAVE_RESULTS"], "save_status_notes")
	require.NotContains(t, out.jobEnv["GH_AW_MEMORY_SAVE_RESULTS"], "validation_error")
	require.Contains(t, out.repoFailureEnv.rendered(), "needs.push_repo_memory.outputs.validation_error_notes")
	require.Contains(t, out.cacheFailureEnv.rendered(), "needs.review.outputs.cache_memory_restore_0_cache_hit")
}

func TestUsageActivityGenerationIncludesJobResults(t *testing.T) {
	for _, hasGuardrail := range []bool{false, true} {
		for _, reuseJobDurations := range []bool{false, true} {
			steps := renderedSharedStep(buildUsageActivityGenerationStep(func(action string) string { return action }, usageActivity{daily: hasGuardrail, reuseJobDurations: reuseJobDurations}))
			assert.NotContains(t, steps, "GH_AW_JOB_RESULTS:", "result-only metadata is inherited from the conclusion job environment")
			assert.Equal(t, reuseJobDurations, strings.Contains(steps, "GH_AW_JOB_DURATIONS: ${{ steps.report_failed_jobs.outputs.job_durations }}"))
			assert.Equal(t, hasGuardrail || reuseJobDurations, strings.Contains(steps, "        env:\n"))
			assert.NotContains(t, steps, "GH_AW_ADMISSION_")
			assert.Equal(t, hasGuardrail, strings.Contains(steps, "GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS:"))
			assert.NotContains(t, steps[strings.Index(steps, "          script:"):], "${{ toJSON(needs) }}")
		}
	}
}

func TestConclusionJob(t *testing.T) {
	tests := []struct {
		name               string
		addCommentConfig   bool
		aiReaction         string
		command            []string
		safeOutputJobNames []string
		expectJob          bool
		expectConditions   []string
		expectNeeds        []string
		expectUpdateStep   bool // whether to expect the "Update reaction comment" step
	}{
		{
			name:               "conclusion job created when add-comment and ai-reaction are configured",
			addCommentConfig:   true,
			aiReaction:         "eyes",
			command:            nil,
			safeOutputJobNames: []string{"add_comment", "create_issue", "missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No automatic bundling - status-comment must be explicit
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
				"!(needs.add_comment.outputs.comment_id)",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "add_comment", "create_issue", "missing_tool"},
		},
		{
			name:               "conclusion job depends on all safe output jobs",
			addCommentConfig:   true,
			aiReaction:         "eyes",
			command:            nil,
			safeOutputJobNames: []string{"add_comment", "create_issue", "missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No automatic bundling - status-comment must be explicit
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
				"!(needs.add_comment.outputs.comment_id)",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "add_comment", "create_issue", "missing_tool"},
		},
		{
			name:               "conclusion job not created when add-comment is not configured",
			addCommentConfig:   false,
			aiReaction:         "",
			command:            nil,
			safeOutputJobNames: []string{},
			expectJob:          false,
			expectUpdateStep:   false,
		},
		{
			name:               "conclusion job created when add-comment is configured but ai-reaction is not",
			addCommentConfig:   true,
			aiReaction:         "",
			command:            nil,
			safeOutputJobNames: []string{"add_comment", "missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No update step when no ai-reaction
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
				"!(needs.add_comment.outputs.comment_id)",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "add_comment", "missing_tool"},
		},
		{
			name:               "conclusion job created when reaction is explicitly set to none",
			addCommentConfig:   true,
			aiReaction:         "none",
			command:            nil,
			safeOutputJobNames: []string{"add_comment", "missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No update step when reaction is none
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
				"!(needs.add_comment.outputs.comment_id)",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "add_comment", "missing_tool"},
		},
		{
			name:               "conclusion job created when command and reaction are configured (no add-comment)",
			addCommentConfig:   false,
			aiReaction:         "eyes",
			command:            []string{"test-command"},
			safeOutputJobNames: []string{"missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No automatic bundling - status-comment must be explicit
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "missing_tool"},
		},
		{
			name:               "conclusion job created when command is configured with push-to-pull-request-branch",
			addCommentConfig:   false,
			aiReaction:         "eyes",
			command:            []string{"mergefest"},
			safeOutputJobNames: []string{"push_to_pull_request_branch", "missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No automatic bundling - status-comment must be explicit
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "push_to_pull_request_branch", "missing_tool"},
		},
		{
			name:               "conclusion job created when command is configured but reaction is none",
			addCommentConfig:   false,
			aiReaction:         "none",
			command:            []string{"test-command"},
			safeOutputJobNames: []string{"missing_tool"},
			expectJob:          true,
			expectUpdateStep:   false, // No update step when reaction is none
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "missing_tool"},
		},
		{
			name:               "conclusion job depends on custom safe-jobs",
			addCommentConfig:   true,
			aiReaction:         "eyes",
			command:            nil,
			safeOutputJobNames: []string{"add_comment", "create_issue", "my_custom_job", "another_custom_safe_job"},
			expectJob:          true,
			expectUpdateStep:   false, // No automatic bundling - status-comment must be explicit
			expectConditions: []string{
				"always()",
				"needs.agent.result != 'skipped'",
				"!(needs.add_comment.outputs.comment_id)",
			},
			expectNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName), "add_comment", "create_issue", "my_custom_job", "another_custom_safe_job"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a test workflow
			compiler := newJobBuilderCompiler()
			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers: TriggerSummary{
					ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionType(tt.aiReaction)}},
					Commands:           commands.Config{Slash: commands.SlashConfig{Names: tt.command}},
				},
			}

			if tt.addCommentConfig {
				workflowData.SafeOutputs = &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{
							Max: strPtr("1"),
						},
					},
				}
			} else if len(tt.safeOutputJobNames) > 0 {
				// If there are safe output jobs but no add-comment, create a minimal SafeOutputs config
				// This represents a scenario where other safe outputs exist (like missing_tool)
				workflowData.SafeOutputs = &SafeOutputsConfig{
					MissingTool: &MissingToolConfig{},
				}
			}

			// Build the conclusion job
			job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), tt.safeOutputJobNames)
			if err != nil {
				t.Fatalf("Failed to build conclusion job: %v", err)
			}

			if tt.expectJob {
				if job == nil {
					t.Fatal("Expected conclusion job to be created, but got nil")
				}

				// Check job name
				if job.Name != "conclusion" {
					t.Errorf("Expected job name 'conclusion', got '%s'", job.Name)
				}

				// Check conditions
				for _, expectedCond := range tt.expectConditions {
					if !strings.Contains(job.If, expectedCond) {
						t.Errorf("Expected condition '%s' to be in job.If, but it wasn't.\nActual If: %s", expectedCond, job.If)
					}
				}

				// Check needs
				if len(job.Needs) != len(tt.expectNeeds) {
					t.Errorf("Expected %d needs, got %d: %v", len(tt.expectNeeds), len(job.Needs), job.Needs)
				}
				for _, expectedNeed := range tt.expectNeeds {
					found := slices.Contains(job.Needs, expectedNeed)
					if !found {
						t.Errorf("Expected need '%s' not found in job.Needs: %v", expectedNeed, job.Needs)
					}
				}

				// Check permissions based on what safe-outputs are configured
				// When add-comment is configured by default, it requires issues permission
				// (PR comments are issue comments, so only issues: write is needed, not pull-requests: write)
				// When only missing_tool/noop is configured, minimal permissions are needed
				if tt.addCommentConfig {
					// add-comment requires issues write permission by default
					if !strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
						t.Error("Expected 'issues: write' permission when add-comment is configured")
					}
					if strings.Contains(job.Permissions.RenderToYAML(), "discussions: write") {
						t.Error("Did not expect 'discussions: write' permission when add-comment is configured by default")
					}
				}
				// No need to check for specific permissions when only noop/missing_tool is configured
				// as they don't require write permissions on their own

				// Check that the job has the update reaction step (if expected)
				stepsYAML := strings.Join(job.stepFragments(), "")
				hasUpdateStep := strings.Contains(stepsYAML, "Update reaction comment with completion status")
				if tt.expectUpdateStep {
					if !hasUpdateStep {
						t.Errorf("[%s] Expected 'Update reaction comment with completion status' step in conclusion job", tt.name)
					}
					if !strings.Contains(stepsYAML, "GH_AW_COMMENT_ID") {
						t.Errorf("[%s] Expected GH_AW_COMMENT_ID environment variable in conclusion job", tt.name)
					}
				} else {
					if hasUpdateStep {
						t.Errorf("[%s] Did not expect 'Update reaction comment with completion status' step in conclusion job", tt.name)
					}
				}
				// GH_AW_AGENT_CONCLUSION should always be present for agent failure handling
				if !strings.Contains(stepsYAML, "GH_AW_AGENT_CONCLUSION") {
					t.Errorf("[%s] Expected GH_AW_AGENT_CONCLUSION environment variable in conclusion job", tt.name)
				}
				if !strings.Contains(stepsYAML, `GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF: "true"`) {
					t.Errorf("[%s] Expected compiler metadata for the default checkout ref in conclusion job", tt.name)
				}
			} else {
				if job != nil {
					t.Errorf("Expected no conclusion job, but got one: %v", job)
				}
			}
		})
	}
}

func TestConclusionJobRunsForSkillInstallFailures(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		Skills:      testSkills("owner/repo/skills/example@deadbeef"),
		SafeOutputs: &SafeOutputsConfig{},
	}

	condition := RenderCondition(compiler.outputInputs(compiler.settings.markdownPath).buildConclusionJobCondition(data, string(constants.AgentJobName), nil))

	if !strings.Contains(condition, "needs.activation.outputs.skill_install_failure_count != ''") ||
		!strings.Contains(condition, "needs.activation.outputs.skill_install_failure_count != '0'") {
		t.Errorf("Expected conclusion condition to include skill installation failures, got: %q", condition)
	}
}

func TestConclusionJobRunsForActivationFailuresButNotSkippedActivation(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{}}

	job, err := compiler.buildConclusionJob(data, string(constants.AgentJobName), nil)
	require.NoError(t, err)
	assert.Contains(t, job.If, "needs.activation.result == 'failure'")
	assert.NotContains(t, job.If, "needs.activation.result != 'skipped'")

	condition := RenderCondition(compiler.outputInputs(compiler.settings.markdownPath).buildConclusionJobCondition(data, string(constants.AgentJobName), nil))
	assert.Contains(t, condition, "needs.agent.result != 'skipped' ||")
	assert.Contains(t, condition, "needs.activation.result == 'failure'")
}

func TestConclusionJobRunsForCustomPrerequisiteFailures(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{},
		Jobs: map[string]any{
			"agent":       map[string]any{"needs": []any{"snapshot"}},
			"snapshot":    map[string]any{"needs": []any{"activation", "extract"}},
			"extract":     map[string]any{"needs": "activation"},
			"follow_up":   map[string]any{"needs": "agent"},
			"after_evals": map[string]any{"needs": "push_evals_state"},
		},
	}
	condition := RenderCondition(compiler.outputInputs(compiler.settings.markdownPath).buildConclusionJobCondition(data, "agent", nil))
	require.Contains(t, condition, "needs.snapshot.result == 'failure'")
	require.Contains(t, condition, "needs.extract.result == 'failure'")
	require.NotContains(t, condition, "needs.follow_up.result")
	require.NotContains(t, condition, "needs.after_evals.result")

	tests := []struct {
		name        string
		activation  string
		snapshot    string
		extract     string
		dailyStatus string
		exceeded    string
		cancelled   bool
		want        bool
	}{
		{name: "failed snapshot", activation: "success", snapshot: "failure", extract: "success", want: true},
		{name: "failed transitive prerequisite", activation: "success", snapshot: "skipped", extract: "failure", want: true},
		{name: "intentionally skipped snapshot", activation: "success", snapshot: "skipped", extract: "success"},
		{name: "cancelled snapshot", activation: "success", snapshot: "cancelled", extract: "success"},
		{name: "skipped activation", activation: "skipped", snapshot: "failure", extract: "success"},
		{name: "cancelled activation", activation: "cancelled", snapshot: "failure", extract: "success"},
		{name: "workflow cancellation", activation: "success", snapshot: "failure", extract: "success", cancelled: true},
		{name: "quota stop", activation: "success", snapshot: "failure", extract: "success", dailyStatus: "quota_blocked"},
		{name: "activation failure remains reportable", activation: "failure", snapshot: "skipped", extract: "skipped", want: true},
		{name: "budget excess remains reportable", activation: "success", snapshot: "skipped", extract: "success", exceeded: "true", want: true},
		{name: "accounting failure remains reportable", activation: "failure", snapshot: "skipped", extract: "success", dailyStatus: "structural_error", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notCancelled := "'true' == 'true'"
			if tt.cancelled {
				notCancelled = "'false' == 'true'"
			}
			expression := strings.NewReplacer("always()", "('true' == 'true')", "!cancelled()", "("+notCancelled+")").Replace(condition)
			require.Equal(t, tt.want, evaluateTestCondition(t, expression, map[string]string{
				"needs.agent.result":      "skipped",
				"needs.activation.result": tt.activation,
				"needs.activation.outputs.daily_ai_credits_guardrail_status": tt.dailyStatus,
				"needs.activation.outputs.daily_ai_credits_exceeded":         tt.exceeded,
				"needs.snapshot.result":                                      tt.snapshot,
				"needs.extract.result":                                       tt.extract,
			}))
		})
	}
}

func TestConclusionCustomPrerequisitesPreserveReportingGates(t *testing.T) {
	for _, reporting := range []string{"true", "false", "${{ inputs.report-failed-jobs }}"} {
		t.Run(reporting, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{ReportFailedJobs: templatableBoolPtr(reporting)},
				Jobs: map[string]any{
					"snapshot": map[string]any{},
				},
			}
			require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "agent", Needs: []string{"activation", "snapshot"}}))
			job, err := compiler.buildConclusionJob(data, "agent", []string{"add_comment"})
			require.NoError(t, err)
			if reporting == "false" {
				require.NotContains(t, job.If, "needs.snapshot.result")
				require.NotContains(t, strings.Join(job.stepFragments(), ""), "id: report_failed_jobs")
			} else {
				require.Contains(t, job.If, "needs.snapshot.result == 'failure'")
				require.Contains(t, strings.Join(job.stepFragments(), ""), "id: report_failed_jobs\n        if: always()")
			}
			require.Contains(t, job.If, "!(needs.add_comment.outputs.comment_id)")
			if reporting == "true" {
				data.DailyAICredits.ContinueOnError = true
				require.NotContains(t, RenderCondition(buildConclusionCustomPrerequisitesFailedCondition(compiler.jobManager, data, "agent")), "quota_blocked")
			}
		})
	}
}

func TestConclusionIssueOverridePreservesPrerequisiteDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		name        string
		on          string
		wantPRReads bool
	}{
		{name: "non-PR workflow", on: "on: workflow_dispatch"},
		{name: "PR workflow", on: "on:\n  pull_request:", wantPRReads: true},
		{name: "reusable workflow", on: "on:\n  workflow_call:", wantPRReads: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			disabled := false
			data := &WorkflowData{
				Triggers:    TriggerSummary{YAML: tt.on},
				SafeOutputs: &SafeOutputsConfig{ReportIssues: &disabled},
				Jobs:        map[string]any{"snapshot": map[string]any{}},
			}
			require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "agent", Needs: []string{"activation", "snapshot"}}))
			job, err := compiler.buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			require.Contains(t, job.If, "needs.snapshot.result == 'failure'")
			require.NotContains(t, strings.Join(job.stepFragments(), ""), "id: report_failed_jobs")
			require.Contains(t, job.Permissions.RenderToYAML(), "checks: read")
			for _, scope := range []string{"pull-requests: read", "issues: read"} {
				if tt.wantPRReads {
					require.Contains(t, job.Permissions.RenderToYAML(), scope)
				} else {
					require.NotContains(t, job.Permissions.RenderToYAML(), scope)
				}
			}
		})
	}
}

func TestStatusCommentUpdateAfterAgentFailure(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on:
  slash_command:
    name: repro
    events: [pull_request_comment]
  status-comment: true
permissions:
  contents: read
  pull-requests: read
engine: copilot
---

# Repro

Say hello.
`)

	failureStep := strings.Index(lock, "      - name: Handle agent failure\n")
	require.NotEqual(t, -1, failureStep)
	const updateStep = "      - name: Update reaction comment with completion status\n        id: conclusion\n"
	updateIndex := strings.Index(lock, updateStep)
	require.Greater(t, updateIndex, failureStep)
	// The failure handler can fail on report_incomplete even when the agent job succeeded.
	update := strings.SplitN(lock[updateIndex:], "\n      - name:", 2)[0]
	assert.True(t, strings.HasPrefix(update, updateStep+"        if: always()\n"), "status update must run after a failed step")
	assert.Contains(t, update, "GH_AW_AGENT_CONCLUSION: ${{ (needs.agent.result == 'success' && steps.handle_agent_failure.outcome == 'failure') && 'failure' || needs.agent.result }}")
}

func TestConclusionHandlerReceivesActivationResult(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}

	expected := "GH_AW_ACTIVATION_RESULT: ${{ needs.activation.result }}"
	coreVars, _, err := compiler.buildAgentFailureCoreVars(compiler.outputInputs(compiler.settings.markdownPath), data, string(constants.AgentJobName))
	require.NoError(t, err)
	assert.Contains(t, coreVars.rendered(), expected)
	assert.Contains(t, coreVars.rendered(), "GH_AW_AWF_RUNTIME_INVOCATION_ID: ${{ needs.agent.outputs.awf_agent_runtime_invocation_id }}")
}

func TestAgentFailureNotificationReceivesDetectionModelEvidence(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}

	coreVars, _, err := compiler.buildAgentFailureCoreVars(compiler.outputInputs(compiler.settings.markdownPath), data, string(constants.AgentJobName))
	require.NoError(t, err)
	vars := coreVars.rendered()
	assert.Contains(t, vars, "GH_AW_DETECTION_MODELS: ${{ needs.detection.outputs.detection_models || '[]' }}")
	assert.Contains(t, vars, "GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE: ${{ needs.detection.outputs.detection_model_names_unavailable || 'false' }}")
	assert.Contains(t, vars, "GH_AW_RUN_DETECTION: ${{ needs.detection.outputs.run_detection }}")
}

func TestDefaultCheckoutUsesTriggerRef(t *testing.T) {
	tests := []struct {
		name     string
		data     *WorkflowData
		trial    bool
		expected bool
	}{
		{name: "default checkout", data: &WorkflowData{}, expected: true},
		{name: "checkout ref override", data: &WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{Ref: "main"}}}}},
		{name: "additional repository checkout", data: &WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{Repository: "owner/other"}}}}, expected: true},
		{name: "wiki checkout", data: &WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{Wiki: true}}}}},
		{name: "disabled checkout", data: &WorkflowData{Checkout: checkout.Resolved{Disabled: true}}},
		{name: "custom checkout", data: &WorkflowData{Steps: testSteps(t, "      - uses: actions/checkout@v4\n")}},
		{name: "trial checkout", data: &WorkflowData{}, trial: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			compiler.trialMode = tt.trial
			assert.Equal(t, tt.expected, compiler.standaloneSteps().defaultCheckoutUsesTriggerRef(tt.data))
		})
	}
}

func TestConclusionJobIntegration(t *testing.T) {
	// Test that the job is properly integrated with activation job outputs
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
		},
	}

	// Build the conclusion job with sample safe output job names
	safeOutputJobNames := []string{"add_comment", "missing_tool"}
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), safeOutputJobNames)
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")
	assert.Contains(t, jobYAML, "id: conclusion\n        if: always() && !(needs.add_comment.outputs.comment_id)\n")

	// Check that environment variables reference activation outputs
	if !strings.Contains(jobYAML, "needs.activation.outputs.comment_id") {
		t.Error("Expected GH_AW_COMMENT_ID to reference activation.outputs.comment_id")
	}
	if !strings.Contains(jobYAML, "needs.activation.outputs.comment_repo") {
		t.Error("Expected GH_AW_COMMENT_REPO to reference activation.outputs.comment_repo")
	}

	// Check that agent result is referenced
	if !strings.Contains(jobYAML, "needs.agent.result") {
		t.Error("Expected GH_AW_AGENT_CONCLUSION to reference needs.agent.result")
	}

	// Check expected conditions are present
	if !strings.Contains(job.If, "always()") {
		t.Error("Expected always() in conclusion condition")
	}
	if !strings.Contains(job.If, "needs.agent.result != 'skipped'") {
		t.Error("Expected agent not skipped check in conclusion condition")
	}
	if !strings.Contains(job.If, "!(needs.add_comment.outputs.comment_id)") {
		t.Error("Expected NOT add_comment.outputs.comment_id check in conclusion condition")
	}

	// Verify job depends on the safe output jobs
	for _, expectedNeed := range safeOutputJobNames {
		found := slices.Contains(job.Needs, expectedNeed)
		if !found {
			t.Errorf("Expected conclusion job to depend on '%s'", expectedNeed)
		}
	}
}

func TestConclusionJobSafeOutputsResult(t *testing.T) {
	// Test that GH_AW_SAFE_OUTPUTS_RESULT env var is emitted when safe_outputs is in safeOutputJobNames
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
		},
	}

	tests := []struct {
		name               string
		safeOutputJobNames []string
		expectEnvVar       bool
	}{
		{
			name:               "GH_AW_SAFE_OUTPUTS_RESULT present when safe_outputs is in job list",
			safeOutputJobNames: []string{"safe_outputs", "add_comment"},
			expectEnvVar:       true,
		},
		{
			name:               "GH_AW_SAFE_OUTPUTS_RESULT absent when safe_outputs is not in job list",
			safeOutputJobNames: []string{"add_comment"},
			expectEnvVar:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), tt.safeOutputJobNames)
			if err != nil {
				t.Fatalf("Failed to build conclusion job: %v", err)
			}
			if job == nil {
				t.Fatal("Expected conclusion job to be created")
			}

			jobYAML := strings.Join(job.stepFragments(), "")
			envVarDeclaration := "GH_AW_SAFE_OUTPUTS_RESULT: ${{ needs.safe_outputs.result }}"
			hasEnvVar := strings.Contains(jobYAML, envVarDeclaration)

			if tt.expectEnvVar && !hasEnvVar {
				t.Errorf("Expected GH_AW_SAFE_OUTPUTS_RESULT env var when safe_outputs is in job list, but it was missing")
			}
			if !tt.expectEnvVar && hasEnvVar {
				t.Errorf("Did not expect GH_AW_SAFE_OUTPUTS_RESULT env var when safe_outputs is not in job list, but it was present")
			}
		})
	}
}

func TestConclusionJobActivationCommentLinks(t *testing.T) {
	// The conclusion job re-renders the activation comment, so it must receive the links
	// (e.g. created pull requests) that the safe_outputs job appended to that comment.
	compiler := newJobBuilderCompiler()
	envVarDeclaration := "GH_AW_ACTIVATION_COMMENT_LINKS: ${{ needs.safe_outputs.outputs.activation_comment_links }}"

	tests := []struct {
		name         string
		safeOutputs  *SafeOutputsConfig
		expectEnvVar bool
	}{
		{
			name:         "present with create-pull-request",
			safeOutputs:  &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}},
			expectEnvVar: true,
		},
		{
			name:         "present with push-to-pull-request-branch",
			safeOutputs:  &SafeOutputsConfig{PushToPullRequestBranch: &PushToPullRequestBranchConfig{}},
			expectEnvVar: true,
		},
		{
			name:         "absent without PR-related safe outputs",
			safeOutputs:  &SafeOutputsConfig{AddComments: &AddCommentsConfig{}},
			expectEnvVar: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers: TriggerSummary{
					ActivationFeedback: activationfeedback.Config{
						Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
						StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
					},
				},
				SafeOutputs: tt.safeOutputs,
			}
			job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{"safe_outputs"})
			if err != nil {
				t.Fatalf("Failed to build conclusion job: %v", err)
			}
			if job == nil {
				t.Fatal("Expected conclusion job to be created")
			}
			hasEnvVar := strings.Contains(strings.Join(job.stepFragments(), ""), envVarDeclaration)
			if hasEnvVar != tt.expectEnvVar {
				t.Errorf("Expected env var presence %v, got %v", tt.expectEnvVar, hasEnvVar)
			}
		})
	}
}

func TestConclusionJobWithMessages(t *testing.T) {
	// Test that the conclusion job includes custom messages when configured
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
			Messages: &SafeOutputMessagesConfig{
				Footer:     "> Custom footer message",
				RunSuccess: "✅ Custom success: [{workflow_name}]({run_url})",
				RunFailure: "❌ Custom failure: [{workflow_name}]({run_url}) {status}",
			},
		},
	}

	// Build the conclusion job
	safeOutputJobNames := []string{"add_comment", "missing_tool"}
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), safeOutputJobNames)
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")

	// Check that GH_AW_SAFE_OUTPUT_MESSAGES environment variable is declared in env section
	envVarDeclaration := "          GH_AW_SAFE_OUTPUT_MESSAGES: "
	if !strings.Contains(jobYAML, envVarDeclaration) {
		t.Error("Expected GH_AW_SAFE_OUTPUT_MESSAGES environment variable to be declared when messages are configured")
	}

	// Check that the messages contain expected values
	if !strings.Contains(jobYAML, "Custom footer message") {
		t.Error("Expected custom footer message to be included in the conclusion job")
	}
	if !strings.Contains(jobYAML, "Custom success") {
		t.Error("Expected custom success message to be included in the conclusion job")
	}
	if !strings.Contains(jobYAML, "Custom failure") {
		t.Error("Expected custom failure message to be included in the conclusion job")
	}
}

func TestConclusionJobWithoutMessages(t *testing.T) {
	// Test that the conclusion job does NOT include messages env var when not configured
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes}},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
			// Messages intentionally nil
		},
	}

	// Build the conclusion job
	safeOutputJobNames := []string{"add_comment", "missing_tool"}
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), safeOutputJobNames)
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")

	// Check that GH_AW_SAFE_OUTPUT_MESSAGES environment variable is NOT set in env section
	// Note: The script itself contains references to GH_AW_SAFE_OUTPUT_MESSAGES (for parsing),
	// but the env: section should not have it when messages are not configured
	// We look for the env var declaration pattern which has a colon followed by a value
	// The bundled script has references like "process.env.GH_AW_SAFE_OUTPUT_MESSAGES" which we don't want to match
	envVarDeclaration := "          GH_AW_SAFE_OUTPUT_MESSAGES: "
	if strings.Contains(jobYAML, envVarDeclaration) {
		t.Error("Expected GH_AW_SAFE_OUTPUT_MESSAGES environment variable to NOT be declared when messages are not configured")
	}
}

func TestActivationJobWithMessages(t *testing.T) {
	// Test that the activation job includes custom messages when configured
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
			Messages: &SafeOutputMessagesConfig{
				Footer:     "> Custom footer message",
				RunStarted: "🚀 [{workflow_name}]({run_url}) starting on {event_type}",
				RunSuccess: "✅ Custom success: [{workflow_name}]({run_url})",
				RunFailure: "❌ Custom failure: [{workflow_name}]({run_url}) {status}",
			},
		},
	}

	// Build the activation job
	job, _, err := compiler.buildActivationJob(workflowData, false, "", "test.lock.yml")
	if err != nil {
		t.Fatalf("Failed to build activation job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected activation job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")

	// Check that GH_AW_SAFE_OUTPUT_MESSAGES environment variable is declared
	envVarDeclaration := "          GH_AW_SAFE_OUTPUT_MESSAGES: "
	if !strings.Contains(jobYAML, envVarDeclaration) {
		t.Error("Expected GH_AW_SAFE_OUTPUT_MESSAGES environment variable to be declared when messages are configured")
	}

	// Check that the messages contain expected values
	if !strings.Contains(jobYAML, "Custom footer message") {
		t.Error("Expected custom footer message to be included in the activation job")
	}
	if !strings.Contains(jobYAML, "starting on") {
		t.Error("Expected custom run-started message to be included in the activation job")
	}
}

func TestActivationJobWithoutMessages(t *testing.T) {
	// Test that the activation job does NOT include messages env var when not configured
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes}},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
			// Messages intentionally nil
		},
	}

	// Build the activation job
	job, _, err := compiler.buildActivationJob(workflowData, false, "", "test.lock.yml")
	if err != nil {
		t.Fatalf("Failed to build activation job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected activation job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")

	// Check that GH_AW_SAFE_OUTPUT_MESSAGES environment variable is NOT declared
	// Note: The script itself contains references to GH_AW_SAFE_OUTPUT_MESSAGES (for parsing),
	// but the env: section should not have it when messages are not configured
	envVarDeclaration := "          GH_AW_SAFE_OUTPUT_MESSAGES: "
	if strings.Contains(jobYAML, envVarDeclaration) {
		t.Error("Expected GH_AW_SAFE_OUTPUT_MESSAGES environment variable to NOT be declared when messages are not configured")
	}
}

// TestConclusionJobWithGeneratedAssets tests that the conclusion job includes environment variables
// for safe output job URLs when safe output jobs are present
func TestConclusionJobWithGeneratedAssets(t *testing.T) {
	compiler := newJobBuilderCompiler()

	// Create workflow data with safe outputs configuration
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
			},
			NoOp: &NoOpConfig{},
		},
	}

	// Define safe output jobs that should have URL outputs
	safeOutputJobNames := []string{
		"create_issue",
		"add_comment",
		"create_pull_request",
		"create_discussion",
	}

	// Build the conclusion job
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), safeOutputJobNames)
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}

	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	// Convert job to YAML string for checking
	jobYAML := strings.Join(job.stepFragments(), "")

	// Check that GH_AW_SAFE_OUTPUT_JOBS environment variable is declared with JSON mapping
	if !strings.Contains(jobYAML, "GH_AW_SAFE_OUTPUT_JOBS:") {
		t.Error("Expected GH_AW_SAFE_OUTPUT_JOBS environment variable to be declared")
	}

	// Check that individual URL output environment variables are declared
	expectedEnvVars := []string{
		"GH_AW_OUTPUT_CREATE_ISSUE_ISSUE_URL: ${{ needs.create_issue.outputs.issue_url }}",
		"GH_AW_OUTPUT_ADD_COMMENT_COMMENT_URL: ${{ needs.add_comment.outputs.comment_url }}",
		"GH_AW_OUTPUT_CREATE_PULL_REQUEST_PULL_REQUEST_URL: ${{ needs.create_pull_request.outputs.pull_request_url }}",
		"GH_AW_OUTPUT_CREATE_DISCUSSION_DISCUSSION_URL: ${{ needs.create_discussion.outputs.discussion_url }}",
	}

	for _, expectedVar := range expectedEnvVars {
		if !strings.Contains(jobYAML, expectedVar) {
			t.Errorf("Expected environment variable not found: %s", expectedVar)
		}
	}
}

func TestConclusionJobActionFailureIssueExpiration_DefaultFromRepoConfig(t *testing.T) {
	gitRoot := t.TempDir()

	compiler := newJobBuilderCompiler()
	compiler.settings.gitRoot = gitRoot
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	jobYAML := strings.Join(job.stepFragments(), "")
	if !strings.Contains(jobYAML, `GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS: "168"`) {
		t.Error("Expected default action failure issue expiration env var (168 hours) in conclusion job")
	}
}

func TestConclusionJobActionFailureIssueExpiration_DisabledWhenFailureReportingIsOff(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			NoOp:                 &NoOpConfig{},
			ReportFailureAsIssue: templatableBoolPtr("false"),
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	jobYAML := strings.Join(job.stepFragments(), "")
	if !strings.Contains(jobYAML, `GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS: "0"`) {
		t.Error("Expected disabled action failure issue expiration env var when failure reporting is disabled")
	}
}

func TestConclusionJobActionFailureIssueExpiration_UsesAWJSONConfig(t *testing.T) {
	gitRoot := t.TempDir()
	workflowsDir := filepath.Join(gitRoot, ".github", "workflows")
	if err := os.MkdirAll(workflowsDir, 0o755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workflowsDir, "aw.json"), []byte(`{"maintenance":{"action_failure_issue_expires":48}}`), 0o600); err != nil {
		t.Fatalf("Failed to write aw.json: %v", err)
	}

	compiler := newJobBuilderCompiler()
	compiler.settings.gitRoot = gitRoot
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	jobYAML := strings.Join(job.stepFragments(), "")
	if !strings.Contains(jobYAML, `GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS: "48"`) {
		t.Error("Expected action failure issue expiration env var from aw.json in conclusion job")
	}
}

// TestBuildSafeOutputJobsEnvVars tests the helper function that creates environment variables
// for safe output job URLs
func TestBuildSafeOutputJobsEnvVars(t *testing.T) {
	tests := []struct {
		name          string
		jobNames      []string
		expectJSON    bool
		expectEnvVars int
		checkEnvVars  []string
		checkJSONKeys []string
	}{
		{
			name:          "creates env vars for safe_outputs job",
			jobNames:      []string{"create_issue"},
			expectJSON:    true,
			expectEnvVars: 1,
			checkEnvVars: []string{
				"GH_AW_OUTPUT_CREATE_ISSUE_ISSUE_URL: ${{ needs.create_issue.outputs.issue_url }}",
			},
			checkJSONKeys: []string{"create_issue"},
		},
		{
			name:          "creates env vars for multiple jobs",
			jobNames:      []string{"create_issue", "add_comment", "create_pull_request"},
			expectJSON:    true,
			expectEnvVars: 3,
			checkEnvVars: []string{
				"GH_AW_OUTPUT_CREATE_ISSUE_ISSUE_URL: ${{ needs.create_issue.outputs.issue_url }}",
				"GH_AW_OUTPUT_ADD_COMMENT_COMMENT_URL: ${{ needs.add_comment.outputs.comment_url }}",
				"GH_AW_OUTPUT_CREATE_PULL_REQUEST_PULL_REQUEST_URL: ${{ needs.create_pull_request.outputs.pull_request_url }}",
			},
			checkJSONKeys: []string{"create_issue", "add_comment", "create_pull_request"},
		},
		{
			name:          "creates env vars for push_to_pull_request_branch job",
			jobNames:      []string{"push_to_pull_request_branch"},
			expectJSON:    true,
			expectEnvVars: 1,
			checkEnvVars: []string{
				"GH_AW_OUTPUT_PUSH_TO_PULL_REQUEST_BRANCH_COMMIT_URL: ${{ needs.push_to_pull_request_branch.outputs.commit_url }}",
			},
			checkJSONKeys: []string{"push_to_pull_request_branch"},
		},
		{
			name:          "includes custom jobs and skips system jobs",
			jobNames:      []string{"create_issue", "safe_outputs", "some_custom_job"},
			expectJSON:    true,
			expectEnvVars: 1,
			checkEnvVars: []string{
				"GH_AW_OUTPUT_CREATE_ISSUE_ISSUE_URL: ${{ needs.create_issue.outputs.issue_url }}",
			},
			checkJSONKeys: []string{"create_issue", "some_custom_job"},
		},
		{
			name:          "custom-only jobs produce JSON without URL env vars",
			jobNames:      []string{"safe_outputs", "send_slack_message"},
			expectJSON:    true,
			expectEnvVars: 0,
			checkJSONKeys: []string{"send_slack_message"},
		},
		{
			name:          "system jobs are excluded from JSON",
			jobNames:      []string{"safe_outputs", "upload_assets"},
			expectJSON:    false,
			expectEnvVars: 0,
		},
		{
			name:          "handles empty job list",
			jobNames:      []string{},
			expectJSON:    false,
			expectEnvVars: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonStr, envVars := buildSafeOutputJobsEnvVars(tt.jobNames)

			// Check JSON output
			if tt.expectJSON {
				if jsonStr == "" {
					t.Error("Expected non-empty JSON string")
				}

				// Check that expected keys are in JSON
				for _, key := range tt.checkJSONKeys {
					if !strings.Contains(jsonStr, key) {
						t.Errorf("Expected JSON to contain key: %s", key)
					}
				}
			} else {
				if jsonStr != "" {
					t.Errorf("Expected empty JSON string, got: %s", jsonStr)
				}
			}

			// Check env vars count
			if len(envVars) != tt.expectEnvVars {
				t.Errorf("Expected %d env vars, got %d", tt.expectEnvVars, len(envVars))
			}

			// Check expected env var strings
			if len(tt.checkEnvVars) > 0 {
				envVarsStr := envVars.rendered()
				for _, expectedVar := range tt.checkEnvVars {
					if !strings.Contains(envVarsStr, expectedVar) {
						t.Errorf("Expected env var not found: %s", expectedVar)
					}
				}
			}
		})
	}
}

// TestStatusCommentDecoupling tests the decoupling of status-comment from ai-reaction
func TestStatusCommentDecoupling(t *testing.T) {
	tests := []struct {
		name                     string
		aiReaction               string
		statusComment            activationfeedback.StatusCommentMode
		expectActivationComment  bool
		expectConclusionUpdate   bool
		expectActivationReaction bool
		safeOutputJobNames       []string
	}{
		{
			name:                     "ai-reaction without status-comment",
			aiReaction:               "eyes",
			statusComment:            activationfeedback.StatusCommentUnset,
			expectActivationComment:  false,
			expectConclusionUpdate:   false,
			expectActivationReaction: true,
			safeOutputJobNames:       []string{"missing_tool"},
		},
		{
			name:                     "both ai-reaction and status-comment enabled",
			aiReaction:               "eyes",
			statusComment:            activationfeedback.StatusCommentEnabled,
			expectActivationComment:  true,
			expectConclusionUpdate:   true,
			expectActivationReaction: true,
			safeOutputJobNames:       []string{"missing_tool"},
		},
		{
			name:                     "ai-reaction with explicit status-comment: false",
			aiReaction:               "eyes",
			statusComment:            activationfeedback.StatusCommentDisabled,
			expectActivationComment:  false,
			expectConclusionUpdate:   false,
			expectActivationReaction: true,
			safeOutputJobNames:       []string{"missing_tool"},
		},
		{
			name:                     "neither ai-reaction nor status-comment",
			aiReaction:               "",
			statusComment:            activationfeedback.StatusCommentUnset,
			expectActivationComment:  false,
			expectConclusionUpdate:   false,
			expectActivationReaction: false,
			safeOutputJobNames:       []string{"missing_tool"},
		},
		{
			name:                     "status-comment without ai-reaction",
			aiReaction:               "",
			statusComment:            activationfeedback.StatusCommentEnabled,
			expectActivationComment:  true,
			expectConclusionUpdate:   true,
			expectActivationReaction: false,
			safeOutputJobNames:       []string{"missing_tool"},
		},
		{
			name:                     "status-comment with ai-reaction: none",
			aiReaction:               "none",
			statusComment:            activationfeedback.StatusCommentEnabled,
			expectActivationComment:  true,
			expectConclusionUpdate:   true,
			expectActivationReaction: false,
			safeOutputJobNames:       []string{"missing_tool"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			// Test activation job
			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers: TriggerSummary{
					ActivationFeedback: activationfeedback.Config{
						Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionType(tt.aiReaction)},
						StatusComment: activationfeedback.StatusCommentConfig{Mode: tt.statusComment},
					},
				},
				SafeOutputs: &SafeOutputsConfig{
					MissingTool: &MissingToolConfig{},
				},
			}

			activationJob, _, err := compiler.buildActivationJob(workflowData, false, "", "test.lock.yml")
			if err != nil {
				t.Fatalf("Failed to build activation job: %v", err)
			}

			activationSteps := strings.Join(activationJob.stepFragments(), "")

			// Check for activation comment step
			hasActivationComment := strings.Contains(activationSteps, "Add comment with workflow run link")
			if hasActivationComment != tt.expectActivationComment {
				t.Errorf("Expected activation comment step: %v, got: %v", tt.expectActivationComment, hasActivationComment)
			}

			// Test conclusion job
			conclusionJob, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), tt.safeOutputJobNames)
			if err != nil {
				t.Fatalf("Failed to build conclusion job: %v", err)
			}

			if conclusionJob == nil {
				t.Fatal("Expected conclusion job to be created")
			}

			conclusionSteps := strings.Join(conclusionJob.stepFragments(), "")

			// Check for conclusion update step
			hasConclusionUpdate := strings.Contains(conclusionSteps, "Update reaction comment with completion status")
			if hasConclusionUpdate != tt.expectConclusionUpdate {
				t.Errorf("Expected conclusion update step: %v, got: %v", tt.expectConclusionUpdate, hasConclusionUpdate)
			}

			// Note: Reaction is added in pre-activation job, not activation job
			// We're just checking that the workflow is correctly configured
		})
	}
}

// TestConclusionJobConcurrencyGroup tests that the conclusion job has a concurrency group
// based on the workflow ID to prevent concurrent agents on the same workflow from interfering.
func TestConclusionJobConcurrencyGroup(t *testing.T) {
	tests := []struct {
		name              string
		workflowID        string
		discriminator     string
		features          map[string]any
		reportFailure     *TemplatableBool
		reportIssues      *bool
		tools             map[string]any
		steer             bool
		expectConcurrency bool
		expectQueue       bool
		expectedGroup     string
	}{
		{
			name:              "concurrency group set when workflow ID is present",
			workflowID:        "my-workflow",
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "no concurrency group when workflow ID is empty",
			workflowID:        "",
			expectConcurrency: false,
		},
		{
			name:              "default failure reporting keeps conclusion workflow scoped",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.event.issue.number || github.run_id }}",
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "disabled failure reporting preserves job discriminator",
			workflowID:        "pentest-triage",
			discriminator:     "${{ github.run_id }}",
			reportFailure:     templatableBoolPtr("false"),
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-pentest-triage-${{ github.run_id }}",
		},
		{
			name:              "enabled failure reporting keeps conclusion workflow scoped",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			reportFailure:     templatableBoolPtr("true"),
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "expression failure reporting keeps conclusion workflow scoped",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			reportFailure:     templatableBoolPtr("${{ inputs.report-failure-as-issue }}"),
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "disabled issue reporting preserves job discriminator",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			reportIssues:      boolPtr(false),
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow-${{ github.run_id }}",
		},
		{
			name:              "work queue worker without failure handler preserves job discriminator",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			tools:             map[string]any{"work-queue": map[string]any{"worker": true}},
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow-${{ github.run_id }}",
		},
		{
			name:              "work queue observer with failure handler stays workflow scoped",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			tools:             map[string]any{"work-queue": map[string]any{}},
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "steering with failure handler stays workflow scoped",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			steer:             true,
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
		{
			name:              "queue can be disabled with feature flag",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			features:          map[string]any{"group-concurrency-queue": false},
			expectConcurrency: true,
			expectQueue:       false,
			expectedGroup:     "gh-aw-conclusion-my-workflow-${{ github.run_id }}",
		},
		{
			name:              "queue can be disabled with string false feature flag",
			workflowID:        "my-workflow",
			discriminator:     "${{ github.run_id }}",
			features:          map[string]any{"group-concurrency-queue": "false"},
			expectConcurrency: true,
			expectQueue:       false,
			expectedGroup:     "gh-aw-conclusion-my-workflow-${{ github.run_id }}",
		},
		{
			name:              "empty string feature value keeps queue enabled",
			workflowID:        "my-workflow",
			features:          map[string]any{"group-concurrency-queue": ""},
			expectConcurrency: true,
			expectQueue:       true,
			expectedGroup:     "gh-aw-conclusion-my-workflow",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			workflowData := &WorkflowData{
				DisplayName:                 "Test Workflow",
				WorkflowID:                  tt.workflowID,
				ConcurrencyJobDiscriminator: tt.discriminator,
				WorkflowPolicy:              workflowpolicy.Resolved{Features: tt.features},
				Tools:                       NewTools(tt.tools),
				SafeOutputs: &SafeOutputsConfig{
					MissingTool:          &MissingToolConfig{},
					ReportFailureAsIssue: tt.reportFailure,
					ReportIssues:         tt.reportIssues,
					Steer:                tt.steer,
				},
			}
			if tt.tools != nil {
				wq, err := decodeWorkQueue(nil, tt.tools)
				if err != nil {
					t.Fatalf("Failed to decode work-queue: %v", err)
				}
				workflowData.Tools.WorkQueue = wq
			}

			job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
			if err != nil {
				t.Fatalf("Failed to build conclusion job: %v", err)
			}
			if job == nil {
				t.Fatal("Expected conclusion job to be created")
			}

			if tt.expectConcurrency {
				if job.Concurrency == nil {
					t.Error("Expected conclusion job to have a concurrency group, but it was empty")
				}
				if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), fmt.Sprintf("group: %q\n", tt.expectedGroup)) {
					t.Errorf("Expected concurrency group %q, got: %s", tt.expectedGroup, job.Concurrency)
				}
				if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: false") {
					t.Errorf("Expected concurrency group to have cancel-in-progress: false, got: %s", job.Concurrency)
				}
				if tt.expectQueue && !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "queue: max") {
					t.Errorf("Expected concurrency group to have queue: max, got: %s", job.Concurrency)
				}
				if !tt.expectQueue && strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "queue: max") {
					t.Errorf("Expected concurrency group to not include queue: max, got: %s", job.Concurrency)
				}
			} else {
				if job.Concurrency != nil {
					t.Errorf("Expected no concurrency group, but got: %s", job.Concurrency)
				}
			}
		})
	}
}

// TestConclusionJobPushRepoMemoryResult verifies that when repo-memory is configured,
// GH_AW_PUSH_REPO_MEMORY_RESULT is passed to the conclusion job so the failure handler
// can report push_repo_memory job-level failures.
func TestConclusionJobPushRepoMemoryResult(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			MissingTool: &MissingToolConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{
				Memories: []RepoMemoryEntry{
					{ID: "default", BranchName: "memory/default"},
				},
			}},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")
	if !strings.Contains(allSteps, "GH_AW_PUSH_REPO_MEMORY_RESULT") {
		t.Error("Expected conclusion job to include GH_AW_PUSH_REPO_MEMORY_RESULT env var for push job failure reporting")
	}
	if !strings.Contains(allSteps, "${{ needs.push_repo_memory.result }}") {
		t.Error("Expected GH_AW_PUSH_REPO_MEMORY_RESULT to reference needs.push_repo_memory.result")
	}
}

// TestConclusionJobNoPushRepoMemoryResult verifies that when repo-memory is NOT configured,
// GH_AW_PUSH_REPO_MEMORY_RESULT is not added to the conclusion job (no unnecessary env vars).
func TestConclusionJobNoPushRepoMemoryResult(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			MissingTool: &MissingToolConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")
	if strings.Contains(allSteps, "GH_AW_PUSH_REPO_MEMORY_RESULT") {
		t.Error("Expected conclusion job to NOT include GH_AW_PUSH_REPO_MEMORY_RESULT when repo-memory is not configured")
	}
}

// TestConclusionJobWorkflowCallArtifactPrefix verifies that the conclusion job uses the
// prefixed artifact name in workflow_call context to match the upload step.
func TestConclusionJobWorkflowCallArtifactPrefix(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "workflow_call"},
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")

	// In workflow_call context, the artifact download must use the prefixed name
	// to match the upload step which uses needs.activation.outputs.artifact_prefix.
	prefixedArtifactName := "${{ needs.activation.outputs.artifact_prefix }}agent"
	if !strings.Contains(allSteps, prefixedArtifactName) {
		t.Errorf("Expected conclusion job download step to use prefixed artifact name %q in workflow_call context, but it was not found.\nGenerated steps:\n%s", prefixedArtifactName, allSteps)
	}
	prefixedUsageArtifactName := "${{ needs.activation.outputs.artifact_prefix }}usage"
	if !strings.Contains(allSteps, prefixedUsageArtifactName) {
		t.Errorf("Expected conclusion job usage artifact upload to use prefixed artifact name %q in workflow_call context, but it was not found.\nGenerated steps:\n%s", prefixedUsageArtifactName, allSteps)
	}

	// Ensure the unprefixed artifact name is not used
	if strings.Contains(allSteps, "name: agent\n") {
		t.Errorf("Expected conclusion job NOT to use unprefixed artifact name 'agent' in workflow_call context.\nGenerated steps:\n%s", allSteps)
	}
}

// TestConclusionJobNonWorkflowCallNoArtifactPrefix verifies that the conclusion job uses
// the unprefixed artifact name for non-workflow_call workflows.
func TestConclusionJobNonWorkflowCallNoArtifactPrefix(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "issues"},
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")

	// In non-workflow_call context, the artifact download should use the plain (unprefixed) name.
	if strings.Contains(allSteps, "needs.activation.outputs.artifact_prefix") {
		t.Errorf("Expected conclusion job NOT to use artifact_prefix in non-workflow_call context.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "name: usage") {
		t.Errorf("Expected conclusion job to upload unprefixed usage artifact name in non-workflow_call context.\nGenerated steps:\n%s", allSteps)
	}
}

// TestConclusionJobCategoriesFilterQuoting verifies that category names containing
// special characters (particularly single quotes) are safely embedded as double-quoted
// YAML scalars, preventing YAML injection via the GH_AW_FAILURE_CATEGORIES_FILTER and
// GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER env vars.
func TestConclusionJobCategoriesFilterQuoting(t *testing.T) {
	t.Run("included categories with single quote", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				NoOp:                           &NoOpConfig{},
				ReportFailureAsIssue:           templatableBoolPtr("true"),
				ReportFailureAsIssueCategories: []string{"it's-a-category", "normal-category"},
			},
		}

		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("Failed to build conclusion job: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be created")
		}

		jobYAML := strings.Join(job.stepFragments(), "")
		// Must use double-quoted YAML scalar (produced by %q), not single-quoted
		if !strings.Contains(jobYAML, `GH_AW_FAILURE_CATEGORIES_FILTER: "[\"it's-a-category\",\"normal-category\"]"`) {
			t.Errorf("Expected GH_AW_FAILURE_CATEGORIES_FILTER to be a safe double-quoted YAML scalar.\nGenerated YAML:\n%s", jobYAML)
		}
		if strings.Contains(jobYAML, "GH_AW_FAILURE_CATEGORIES_FILTER: '") {
			t.Error("GH_AW_FAILURE_CATEGORIES_FILTER must not use single-quoted YAML scalar (injection risk)")
		}
	})

	t.Run("excluded categories with single quote", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				NoOp:                                   &NoOpConfig{},
				ReportFailureAsIssue:                   templatableBoolPtr("true"),
				ReportFailureAsIssueExcludedCategories: []string{"it's-excluded", "other-excluded"},
			},
		}

		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("Failed to build conclusion job: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be created")
		}

		jobYAML := strings.Join(job.stepFragments(), "")
		// Must use double-quoted YAML scalar (produced by %q), not single-quoted
		if !strings.Contains(jobYAML, `GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER: "[\"it's-excluded\",\"other-excluded\"]"`) {
			t.Errorf("Expected GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER to be a safe double-quoted YAML scalar.\nGenerated YAML:\n%s", jobYAML)
		}
		if strings.Contains(jobYAML, "GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER: '") {
			t.Error("GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER must not use single-quoted YAML scalar (injection risk)")
		}
	})
}

func TestConclusionJobReportFailureAsIssueTemplatableExpression(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			NoOp:                           &NoOpConfig{},
			ReportFailureAsIssue:           templatableBoolPtr("${{ inputs.report-failure-as-issue }}"),
			ReportFailureAsIssueCategories: []string{"agent_failure"},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	jobYAML := strings.Join(job.stepFragments(), "")
	if !strings.Contains(jobYAML, "GH_AW_FAILURE_REPORT_AS_ISSUE:") || !strings.Contains(jobYAML, "${{ inputs.report-failure-as-issue }}") {
		t.Errorf("Expected templatable GH_AW_FAILURE_REPORT_AS_ISSUE env var in generated conclusion job YAML.\nGenerated YAML:\n%s", jobYAML)
	}
	if strings.Contains(jobYAML, "GH_AW_FAILURE_CATEGORIES_FILTER:") {
		t.Errorf("Expected category filters to be omitted when report-failure-as-issue is templatable.\nGenerated YAML:\n%s", jobYAML)
	}
}

func TestConclusionUsageArtifactIncludesDetectionOutcome(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}
	job, err := compiler.buildConclusionJob(data, string(constants.AgentJobName), nil)
	require.NoError(t, err)
	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "Download detection artifact")
	assert.Contains(t, steps, "/tmp/gh-aw/usage/detection/detection_result.json")

	beforeGeneration, generationAndFollowing, found := strings.Cut(steps, "      - name: Generate usage activity summary and unified session\n")
	require.True(t, found, "the conclusion must generate the unified session")
	generation, _, _ := strings.Cut(generationAndFollowing, "\n      - name:")
	_, collection, found := strings.Cut(beforeGeneration, "      - name: Collect usage artifact files\n")
	require.True(t, found, "the conclusion must collect usage files before generating the unified session")
	for _, expected := range []string{
		"GH_AW_DETECTION_JOB_RESULT: ${{ needs.detection.result }}",
		"GH_AW_DETECTION_CONCLUSION: ${{ needs.detection.outputs.detection_conclusion }}",
		"GH_AW_DETECTION_REASON: ${{ needs.detection.outputs.detection_reason }}",
	} {
		assert.Contains(t, generation, expected)
		assert.NotContains(t, collection, expected)
	}
}

func TestConclusionJobIncludesUsageArtifactSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "issues"},
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")

	// Read the shell script that implements the collection logic.
	scriptPath := filepath.Join("..", "..", "actions", "setup", "sh", "collect_usage_artifact_files.sh")
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("Failed to read collect_usage_artifact_files.sh: %v", err)
	}
	script := string(scriptBytes)
	assert.Contains(t, allSteps, "/tmp/gh-aw/usage/aw_session.jsonl")
	assert.NotRegexp(t, `(?m)^\s*node(?:\s|$)|[;&|]\s*node(?:\s|$)`, script)
	assert.Contains(t, script, "if ! command -v node >/dev/null 2>&1; then")
	assert.NotRegexp(t, `(?m)(?:^|[;&|]\s*)(?:if\s+)?(?:!\s*)?node\s`, script)
	assert.Less(t, strings.Index(allSteps, "Process no-op messages"), strings.Index(allSteps, "Collect usage artifact files"), "collect after conclusion handlers")
	generatorPath := filepath.Join("..", "..", "actions", "setup", "js", "generate_usage_activity_summary.cjs")
	generatorBytes, err := os.ReadFile(generatorPath)
	if err != nil {
		t.Fatalf("Failed to read generate_usage_activity_summary.cjs: %v", err)
	}
	generator := string(generatorBytes)

	// --- YAML assertions: step names, script invocation, and upload artifact paths ---

	if !strings.Contains(allSteps, "Collect usage artifact files") {
		t.Errorf("Expected conclusion job to collect usage artifact files.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "name: Generate usage activity summary and unified session") ||
		!strings.Contains(allSteps, "uses: actions/github-script@") {
		t.Errorf("Expected conclusion job to generate usage summaries with actions/github-script.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "require(path.join(actionsDir, 'generate_usage_artifacts.cjs'))") {
		t.Errorf("Expected conclusion job to load usage artifact generation from the setup action directory.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "setupGlobals(core, github, context, exec, io, getOctokit)") {
		t.Errorf("Expected conclusion job to initialize GitHub Actions globals for required generators.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, `collect_usage_artifact_files.sh`) {
		t.Errorf("Expected 'Collect usage artifact files' step to invoke collect_usage_artifact_files.sh.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "Upload usage artifact") {
		t.Errorf("Expected conclusion job to upload usage artifact.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "id: upload-usage-artifact\n") {
		t.Errorf("Expected initial usage artifact upload step ID.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "name: Wait before retrying usage artifact upload\n") ||
		!strings.Contains(allSteps, "run: sleep 10\n") {
		t.Errorf("Expected delayed usage artifact upload retry.\nGenerated steps:\n%s", allSteps)
	}
	const usageArtifactUploadFailureCondition = "if: always() && steps.upload-usage-artifact.outcome == 'failure'\n"
	if strings.Count(allSteps, usageArtifactUploadFailureCondition) != 2 {
		t.Errorf("Expected both usage artifact retry steps to be gated on initial upload failure.\nGenerated steps:\n%s", allSteps)
	}
	retryUploadSteps := allSteps[strings.Index(allSteps, "name: Retry upload usage artifact"):]
	if !strings.Contains(retryUploadSteps, "name: usage\n") ||
		!strings.Contains(retryUploadSteps, "overwrite: true\n") {
		t.Errorf("Expected usage artifact retry to overwrite the initial artifact.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/aw_info.json") {
		t.Errorf("Expected usage artifact to include aw_info.json path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/aw-info.jsonl") {
		t.Errorf("Expected usage artifact to include aw-info.jsonl path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent_usage.jsonl") {
		t.Errorf("Expected usage artifact to include agent_usage.jsonl path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent_usage.json") {
		t.Errorf("Expected usage artifact to include agent_usage.json path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/detection_usage.jsonl") {
		t.Errorf("Expected usage artifact to include detection_usage.jsonl path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/github_rate_limits.jsonl") {
		t.Errorf("Expected usage artifact to include GitHub API rate limit usage path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent/token_usage.jsonl") {
		t.Errorf("Expected usage artifact to include agent token usage path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent/model-routing.jsonl") {
		t.Errorf("Expected usage artifact to include agent model-routing path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent/model-routing.jsonl") {
		t.Errorf("Expected usage artifact to include agent model-routing path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/agent/execution.json") {
		t.Errorf("Expected usage artifact to include agent execution evidence path.\nGenerated steps:\n%s", allSteps)
	}
	for _, component := range []string{"agent", "detection"} {
		if !strings.Contains(allSteps, "/tmp/gh-aw/usage/"+component+"/harness_retry.json") {
			t.Errorf("Expected usage artifact to include %s harness retry telemetry.\nGenerated steps:\n%s", component, allSteps)
		}
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/detection/token_usage.jsonl") {
		t.Errorf("Expected usage artifact to include detection token usage path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/detection/execution.json") {
		t.Errorf("Expected usage artifact to include detection execution evidence path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/evals/execution.json") {
		t.Errorf("Expected usage artifact to include evals execution evidence path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/activity/summary.json") {
		t.Errorf("Expected usage artifact to include activity summary path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "Download Safe Outputs Items Manifest") {
		t.Errorf("Expected conclusion job to download safe outputs items manifest before generating usage summary.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "safe-outputs-items") {
		t.Errorf("Expected safe-outputs-items artifact name to appear in the download step.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "pattern: safe-outputs-items") {
		t.Errorf("Expected safe-outputs-items download to use a best-effort pattern instead of exact name.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "merge-multiple: true") {
		t.Errorf("Expected best-effort artifact downloads to merge matches into the target path.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "id: download-safe-outputs-manifest") {
		t.Errorf("Expected download step to have an id field for observability.\nGenerated steps:\n%s", allSteps)
	}
	if strings.Contains(allSteps, "name: safe-outputs-items") {
		t.Errorf("Expected safe-outputs-items download not to use exact artifact name downloads.\nGenerated steps:\n%s", allSteps)
	}
	// Verify downloads and collection precede summary generation so inputs are available.
	downloadIdx := strings.Index(allSteps, "Download Safe Outputs Items Manifest")
	collectIdx := strings.Index(allSteps, "Collect usage artifact files")
	if downloadIdx == -1 || collectIdx == -1 || downloadIdx >= collectIdx {
		t.Errorf("Expected 'Download Safe Outputs Items Manifest' to appear before 'Collect usage artifact files'.\ndownloadIdx=%d collectIdx=%d\nGenerated steps:\n%s", downloadIdx, collectIdx, allSteps)
	}
	generationIdx := strings.Index(allSteps, "Generate usage activity summary and unified session")
	if generationIdx == -1 || collectIdx >= generationIdx {
		t.Errorf("Expected usage generation to run after file collection.\ncollectIdx=%d generationIdx=%d\nGenerated steps:\n%s", collectIdx, generationIdx, allSteps)
	}
	uploadIdx := strings.Index(allSteps, "Upload usage artifact")
	if generationIdx == -1 || uploadIdx == -1 || generationIdx >= uploadIdx || !strings.Contains(allSteps[generationIdx:uploadIdx], "continue-on-error: true") {
		t.Errorf("Expected unavailable working-set data not to fail the conclusion job.\nGenerated steps:\n%s", allSteps)
	}

	// --- Script assertions: verify collection logic inside collect_usage_artifact_files.sh ---

	if !strings.Contains(script, "safe_copy /tmp/gh-aw/aw_info.json /tmp/gh-aw/usage/aw_info.json") {
		t.Errorf("Expected collect script to include aw_info.json copy command.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/agent_usage.json /tmp/gh-aw/usage/agent_usage.json") {
		t.Errorf("Expected collect script to copy agent_usage.json.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "if [ -f /tmp/gh-aw/threat-detection/detection_usage.jsonl ]; then") ||
		!strings.Contains(script, "elif [ -f /tmp/gh-aw/detection_usage.jsonl ]; then") {
		t.Errorf("Expected collect script to prefer detection_usage.jsonl from the downloaded detection artifact with a legacy fallback.\nScript:\n%s", script)
	}
	if strings.Contains(script, "/agent/graders/") {
		t.Errorf("Graders must be computed from the collected session, not copied from agent artifacts.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl") {
		t.Errorf("Expected collect script to include firewall audit token usage path for agent.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl /tmp/gh-aw/usage/agent/model-routing.jsonl") {
		t.Errorf("Expected collect script to copy agent model-routing logs into the compact usage artifact.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl /tmp/gh-aw/usage/agent/model-routing.jsonl") {
		t.Errorf("Expected collect script to copy agent model-routing logs into the compact usage artifact.\nScript:\n%s", script)
	}
	// Verify the authoritative source is copied even when empty so its presence is
	// distinguishable from missing accounting.
	if !strings.Contains(script, "[ -f /tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl ]") {
		t.Errorf("Expected collect script to preserve empty firewall/logs token-usage accounting.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "[ -s /tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl ]") {
		t.Errorf("Expected collect script to use non-empty (-s) check for firewall/audit token-usage copy.\nScript:\n%s", script)
	}
	// Verify firewall/logs/ copy appears after firewall/audit/ copy so the authoritative source wins.
	logsIdx := strings.Index(script, "[ -f /tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl ]")
	auditIdx := strings.Index(script, "[ -s /tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl ]")
	if logsIdx > 0 && auditIdx > 0 && logsIdx <= auditIdx {
		t.Errorf("Expected firewall/logs token-usage copy to appear AFTER firewall/audit copy (logs = higher priority).\nScript:\n%s", script)
	}
	if !strings.Contains(script, "/tmp/gh-aw/threat-detection/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl") {
		t.Errorf("Expected collect script to include firewall audit token usage path for detection.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "Usage artifact source file status:") {
		t.Errorf("Expected collect script to log source file status for diagnostics.\nScript:\n%s", script)
	}
	if strings.Contains(script, ": > /tmp/gh-aw/usage/agent/token_usage.jsonl") {
		t.Errorf("Expected collect script not to synthesize missing agent token usage.\nScript:\n%s", script)
	}
	if !strings.Contains(script, ": > /tmp/gh-aw/usage/detection/token_usage.jsonl") {
		t.Errorf("Expected collect script to ensure detection token usage file exists.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/agent_execution.json /tmp/gh-aw/usage/agent/execution.json") {
		t.Errorf("Expected collect script to copy agent execution evidence into usage artifact staging.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/threat-detection/execution.json /tmp/gh-aw/usage/detection/execution.json") {
		t.Errorf("Expected collect script to copy detection execution evidence into usage artifact staging.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/evals/execution.json /tmp/gh-aw/usage/evals/execution.json") ||
		!strings.Contains(script, "safe_copy /tmp/gh-aw/evals/evals/execution.json /tmp/gh-aw/usage/evals/execution.json") {
		t.Errorf("Expected collect script to copy evals execution evidence into usage artifact staging.\nScript:\n%s", script)
	}
	if !strings.Contains(generator, "calculateWorkingSetFromJSONL") || !strings.Contains(generator, "summary.working_set = workingSet") {
		t.Errorf("Expected usage activity generator to calculate and persist working-set rebuild metrics.\nGenerator:\n%s", generator)
	}
	if !strings.Contains(generator, "module.exports = {\n  main,") {
		t.Errorf("Expected usage activity generator to export its main function for github-script.\nGenerator:\n%s", generator)
	}
}

func TestConclusionJobIncludesEvalsInUsageArtifact(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "issues"},
		SafeOutputs: &SafeOutputsConfig{
			NoOp: &NoOpConfig{},
		},
		Evals: evals.Config{
			Questions: []evals.Question{
				{ID: "builds", Question: "Does it build?"},
			},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")
	if !strings.Contains(allSteps, "Download evals artifact") {
		t.Errorf("Expected conclusion job to download the evals artifact.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "id: download-evals-artifact") {
		t.Errorf("Expected evals artifact download step to have an id field.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "pattern: evals") {
		t.Errorf("Expected evals artifact download step to use a best-effort pattern.\nGenerated steps:\n%s", allSteps)
	}
	if strings.Contains(allSteps, "name: evals") {
		t.Errorf("Expected evals artifact download step not to use exact artifact name downloads.\nGenerated steps:\n%s", allSteps)
	}

	// The evals copy command lives in the shared script file.
	scriptPath := filepath.Join("..", "..", "actions", "setup", "sh", "collect_usage_artifact_files.sh")
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("Failed to read collect_usage_artifact_files.sh: %v", err)
	}
	if !strings.Contains(string(scriptBytes), "safe_copy /tmp/gh-aw/evals/evals.jsonl /tmp/gh-aw/usage/evals.jsonl") {
		t.Errorf("Expected collect script to copy evals results.\nScript:\n%s", string(scriptBytes))
	}

	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/evals.jsonl") {
		t.Errorf("Expected usage artifact upload to include evals results.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/graders/grader_manifest.json") {
		t.Errorf("Expected usage artifact upload to include grader manifest.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "/tmp/gh-aw/usage/graders/grader_results.json") {
		t.Errorf("Expected usage artifact upload to include grader results.\nGenerated steps:\n%s", allSteps)
	}
}

func TestConclusionJobIncludesExperimentsInUsageArtifact(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		WorkflowID:  "my-workflow",
		Triggers:    TriggerSummary{YAML: "issues"},
		SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
		Experiments: testExperiment("style", "concise", "detailed"),
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}

	allSteps := strings.Join(job.stepFragments(), "\n")
	if !strings.Contains(allSteps, "id: download-experiment-artifact") {
		t.Errorf("Expected conclusion job to download the experiment artifact.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "pattern: "+experimentArtifactDownloadName(workflowData)) {
		t.Errorf("Expected experiment artifact download to use the experiment artifact name.\nGenerated steps:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "path: /tmp/gh-aw/experiments/") {
		t.Errorf("Expected experiment artifact to be downloaded into the experiments directory.\nGenerated steps:\n%s", allSteps)
	}
	downloadIdx := strings.Index(allSteps, "Download experiment artifact")
	collectIdx := strings.Index(allSteps, "Collect usage artifact files")
	if downloadIdx == -1 || collectIdx == -1 || downloadIdx > collectIdx {
		t.Errorf("Expected experiment artifact download before usage collection.\nGenerated steps:\n%s", allSteps)
	}
	for _, path := range []string{
		"/tmp/gh-aw/usage/experiment/state.jsonl",
		"/tmp/gh-aw/usage/experiment/state.json",
		"/tmp/gh-aw/usage/experiment/assignments.json",
	} {
		if !strings.Contains(allSteps, path) {
			t.Errorf("Expected usage artifact upload to include %s.\nGenerated steps:\n%s", path, allSteps)
		}
	}

	scriptBytes, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", "sh", "collect_usage_artifact_files.sh"))
	if err != nil {
		t.Fatalf("Failed to read collect_usage_artifact_files.sh: %v", err)
	}
	script := string(scriptBytes)
	if !strings.Contains(script, `safe_copy "/tmp/gh-aw/experiments/$file" "/tmp/gh-aw/usage/experiment/$file"`) {
		t.Errorf("Expected collect script to stage experiment files into the usage artifact.\nScript:\n%s", script)
	}
	if !strings.Contains(script, "safe_copy /tmp/gh-aw/evals/evals/execution.json /tmp/gh-aw/usage/evals/execution.json") {
		t.Errorf("Expected collect script to stage nested evals execution evidence.\nScript:\n%s", script)
	}
}

func TestConclusionJobOmitsExperimentDownloadWithoutExperiments(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "issues"},
		SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
	}
	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
	if err != nil {
		t.Fatalf("Failed to build conclusion job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected conclusion job to be created")
	}
	if strings.Contains(strings.Join(job.stepFragments(), "\n"), "download-experiment-artifact") {
		t.Errorf("Expected no experiment artifact download when no experiments are declared")
	}
}

func TestUsageArtifactDownloadsUseExactNamesWithDownloadArtifactV3(t *testing.T) {
	steps := strings.Join(buildUsageArtifactUploadSteps("", true, "", false, func(string) string {
		return "actions/download-artifact@a9bc5e6ef2cb54c177f32aa5726adaa15e7e2d59 # v3.1.0"
	}), "")

	for _, artifactName := range []string{constants.SafeOutputItemsArtifactName.String(), constants.EvalsArtifactName.String()} {
		if !strings.Contains(steps, "name: "+artifactName) {
			t.Errorf("Expected download-artifact v3 usage download to use exact name for %q.\nGenerated steps:\n%s", artifactName, steps)
		}
		if strings.Contains(steps, "pattern: "+artifactName) {
			t.Errorf("Expected download-artifact v3 usage download not to use pattern for %q.\nGenerated steps:\n%s", artifactName, steps)
		}
	}
	if strings.Contains(steps, "merge-multiple: true") {
		t.Errorf("Expected download-artifact v3 usage downloads not to use merge-multiple.\nGenerated steps:\n%s", steps)
	}
}

func TestUsageArtifactPublishGenerationIncludesDetectionEnvironment(t *testing.T) {
	generated := buildUsageActivityGenerationStep(func(action string) string { return action }, usageActivity{env: buildUsageDetectionEnv(true)})
	steps := parseGeneratedSteps(t, renderedSharedStep(generated))
	generation := slices.IndexFunc(steps, func(step map[string]any) bool {
		return step["name"] == "Generate usage activity summary and unified session"
	})
	require.NotEqual(t, -1, generation, "usage artifact publishing must generate the unified session")
	assert.Subset(t, steps[generation]["env"], map[string]any{
		"GH_AW_DETECTION_JOB_RESULT": "${{ needs.detection.result }}",
		"GH_AW_DETECTION_CONCLUSION": "${{ needs.detection.outputs.detection_conclusion }}",
		"GH_AW_DETECTION_REASON":     "${{ needs.detection.outputs.detection_reason }}",
	})
}

func TestUsageArtifactDoesNotReceiveAgentLedgerCompaction(t *testing.T) {
	steps := strings.Join(buildUsageArtifactUploadSteps("", false, "", false, func(action string) string { return action }), "")
	if strings.Contains(steps, "GH_AW_LEDGER_COMPACTION") {
		t.Fatalf("expected agent workflows not to wire ledger compaction (owned by agentic maintenance):\n%s", steps)
	}
}

// TestConclusionJobNeedsPreActivationFromMessages tests that pre_activation is automatically
// added to the conclusion job's needs when any message template references
// needs.pre_activation.outputs.*, and that it is not duplicated.
func TestConclusionJobNeedsPreActivationFromMessages(t *testing.T) {
	tests := []struct {
		name              string
		messages          *SafeOutputMessagesConfig
		registerPreAct    bool
		expectPreActNeeds bool
	}{
		{
			name: "adds pre_activation when Footer references its outputs",
			messages: &SafeOutputMessagesConfig{
				Footer: "Skill: ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    true,
			expectPreActNeeds: true,
		},
		{
			name: "adds pre_activation when RunFailure references its outputs",
			messages: &SafeOutputMessagesConfig{
				RunFailure: "Failed in ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    true,
			expectPreActNeeds: true,
		},
		{
			name: "does not add pre_activation when messages have no reference",
			messages: &SafeOutputMessagesConfig{
				Footer: "No expression here",
			},
			registerPreAct:    true,
			expectPreActNeeds: false,
		},
		{
			name: "does not add pre_activation when job is not registered",
			messages: &SafeOutputMessagesConfig{
				Footer: "Skill: ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    false,
			expectPreActNeeds: false,
		},
		{
			name:              "does not add pre_activation when messages is nil",
			messages:          nil,
			registerPreAct:    true,
			expectPreActNeeds: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			if tt.registerPreAct {
				preActJob := &Job{Name: string(constants.PreActivationJobName)}
				if err := compiler.jobManager.AddJob(preActJob); err != nil {
					t.Fatalf("Failed to register pre_activation job: %v", err)
				}
			}

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					},
					Messages: tt.messages,
				},
			}

			job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
			if err != nil {
				t.Fatalf("buildConclusionJob returned error: %v", err)
			}
			if job == nil {
				t.Fatal("Expected conclusion job to be non-nil")
			}

			preActName := string(constants.PreActivationJobName)
			env := buildRenderedJobEnv(job)
			assert.Equal(t, tt.expectPreActNeeds, strings.Contains(env["GH_AW_JOB_RESULTS"], "${{ needs.pre_activation.result }}"))
			if tt.expectPreActNeeds {
				if !slices.Contains(job.Needs, preActName) {
					t.Errorf("Expected pre_activation in conclusion job needs, got: %v", job.Needs)
				}
				// Ensure no duplicate
				count := 0
				for _, n := range job.Needs {
					if n == preActName {
						count++
					}
				}
				if count != 1 {
					t.Errorf("pre_activation appears %d times in conclusion job needs (expected 1): %v", count, job.Needs)
				}
			} else {
				if slices.Contains(job.Needs, preActName) {
					t.Errorf("Did not expect pre_activation in conclusion job needs, got: %v", job.Needs)
				}
			}
		})
	}
}

// TestConclusionJobActionsWritePermissionForDailyAICCache verifies that scan
// artifacts do not require extra writable GITHUB_TOKEN scopes in conclusion.
func TestConclusionJobActionsWritePermissionForDailyAICCache(t *testing.T) {
	compiler := newJobBuilderCompiler()

	t.Run("does not add actions: write for daily AIC observations", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			WorkflowID:  "my-workflow",
			SafeOutputs: &SafeOutputsConfig{},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "actions: write") {
			t.Errorf("daily-AIC observations must not require 'actions: write', got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("no actions: write when another writable scope already exists", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			WorkflowID:  "my-workflow",
			SafeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "actions: write") {
			t.Errorf("conclusion job should reuse existing writable scopes instead of adding 'actions: write', got: %q", job.Permissions.RenderToYAML())
		}
		if !strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should preserve existing 'issues: write' permission, got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("no actions: write when WorkflowID is empty", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			WorkflowID:  "", // no WorkflowID → no daily-AIC cache steps
			SafeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "actions: write") {
			t.Errorf("conclusion job should NOT have 'actions: write' when WorkflowID is empty, got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("no actions: write when guardrail is explicitly disabled", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName:    "Test Workflow",
			WorkflowID:     "my-workflow",
			DailyAICredits: disabledDailyAICredits(),
			SafeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "actions: write") {
			t.Errorf("conclusion job should NOT have 'actions: write' when the daily-AIC guardrail is disabled, got: %q", job.Permissions.RenderToYAML())
		}
	})
}

// TestConclusionJobIssuesWritePermissionDerivedFromConfig verifies that the conclusion job's
// issues: write permissions are derived from the resolved safe-outputs
// configuration rather than emitted unconditionally. See github/gh-aw#54548.
func TestConclusionJobIssuesWritePermissionDerivedFromConfig(t *testing.T) {
	falseVal := "false"
	falseTemplatable := TemplatableBool("false")

	t.Run("no issues: write but actions: read for durations when issue-writing paths are disabled", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		falseReportFailedJobs := TemplatableBool("false")
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				ReportFailedJobs:     &falseReportFailedJobs,
				ReportFailureAsIssue: &falseTemplatable,
				MissingTool: &MissingToolConfig{
					CreateIssue: &falseVal,
				},
			},
		}

		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should NOT have 'issues: write' when every issue-creating mechanism is disabled, got: %q", job.Permissions.RenderToYAML())
		}
		assert.Contains(t, job.Permissions.RenderToYAML(), "actions: read")
		assert.NotContains(t, strings.Join(job.stepFragments(), ""), "GH_AW_JOB_DURATIONS:")
	})

	t.Run("no issues: write when threat detection is enabled but issue reporting is disabled", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		falseReportFailedJobs := TemplatableBool("false")
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				UpdateRelease:        &UpdateReleaseConfig{},
				ReportFailedJobs:     &falseReportFailedJobs,
				ReportFailureAsIssue: &falseTemplatable,
				MissingTool: &MissingToolConfig{
					CreateIssue: &falseVal,
				},
				ThreatDetection: &ThreatDetectionConfig{ReportAsIssue: new(false)},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should NOT have 'issues: write' when only threat detection is enabled, got: %q", job.Permissions.RenderToYAML())
		}
		assert.Contains(t, job.Permissions.RenderToYAML(), "actions: read")
		if !strings.Contains(job.Permissions.RenderToYAML(), "contents: write") {
			t.Errorf("conclusion job should preserve update-release permissions, got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("issues: write present when report-failed-jobs remains enabled by default", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				ReportFailureAsIssue: &falseTemplatable,
				MissingTool: &MissingToolConfig{
					CreateIssue: &falseVal,
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if !strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should have 'issues: write' when report-failed-jobs defaults to enabled, got: %q", job.Permissions.RenderToYAML())
		}
		if !strings.Contains(job.Permissions.RenderToYAML(), "actions: read") {
			t.Errorf("conclusion job should have 'actions: read' when report-failed-jobs defaults to enabled, got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("issues: read from safe-outputs is upgraded to issues: write when a conclusion issue path is enabled", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		falseReportFailedJobs := TemplatableBool("false")
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				ReportFailedJobs: &falseReportFailedJobs,
				CreateProjects: &CreateProjectsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if !strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should upgrade from 'issues: read' to 'issues: write' when report-failure-as-issue is enabled, got: %q", job.Permissions.RenderToYAML())
		}
	})

	t.Run("issues: write present when missing-tool issue reporting is enabled", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		falseReportFailedJobs := TemplatableBool("false")
		trueVal := "true"
		workflowData := &WorkflowData{
			DisplayName: "Test Workflow",
			SafeOutputs: &SafeOutputsConfig{
				ReportFailedJobs:     &falseReportFailedJobs,
				ReportFailureAsIssue: &falseTemplatable,
				MissingTool: &MissingToolConfig{
					CreateIssue: &trueVal,
				},
			},
		}
		job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), []string{})
		if err != nil {
			t.Fatalf("buildConclusionJob returned error: %v", err)
		}
		if job == nil {
			t.Fatal("Expected conclusion job to be non-nil")
		}
		if !strings.Contains(job.Permissions.RenderToYAML(), "issues: write") {
			t.Errorf("conclusion job should have 'issues: write' when missing-tool issue reporting is enabled, got: %q", job.Permissions.RenderToYAML())
		}
	})
}

func TestConclusionGitHubAppTokenUsesConclusionPermissions(t *testing.T) {
	tests := []struct {
		name                 string
		reportFailedJobs     *TemplatableBool
		reportFailureAsIssue *TemplatableBool
		threatDetection      *ThreatDetectionConfig
		worker               bool
		statusComment        bool
		wantIssuesWrite      bool
	}{
		{
			name:            "includes issue reporting permissions by default with status comments",
			statusComment:   true,
			wantIssuesWrite: true,
		},
		{
			name:                 "omits issue permission when issue reporting is disabled",
			reportFailedJobs:     templatableBoolPtr("false"),
			reportFailureAsIssue: templatableBoolPtr("false"),
		},
		{
			name:                 "status comment fallback is best effort without issue reporting permissions",
			reportFailedJobs:     templatableBoolPtr("false"),
			reportFailureAsIssue: templatableBoolPtr("false"),
			statusComment:        true,
		},
		{
			name:                 "detection reporting only",
			reportFailedJobs:     templatableBoolPtr("false"),
			reportFailureAsIssue: templatableBoolPtr("false"),
			threatDetection:      &ThreatDetectionConfig{},
			wantIssuesWrite:      true,
		},
		{
			name:                 "detection issue reporting disabled",
			reportFailedJobs:     templatableBoolPtr("false"),
			reportFailureAsIssue: templatableBoolPtr("false"),
			threatDetection:      &ThreatDetectionConfig{ReportAsIssue: new(false)},
		},
		{
			name:                 "detection not runnable",
			reportFailedJobs:     templatableBoolPtr("false"),
			reportFailureAsIssue: templatableBoolPtr("false"),
			threatDetection:      &ThreatDetectionConfig{EngineDisabled: true},
		},
		{
			name:            "worker detection reporting",
			worker:          true,
			threatDetection: &ThreatDetectionConfig{},
			wantIssuesWrite: true,
		},
		{
			name:            "worker detection issue reporting disabled",
			worker:          true,
			threatDetection: &ThreatDetectionConfig{ReportAsIssue: new(false)},
		},
		{
			name:            "worker detection not runnable",
			worker:          true,
			threatDetection: &ThreatDetectionConfig{EngineDisabled: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{},
					ReportFailedJobs:                tt.reportFailedJobs,
					ReportFailureAsIssue:            tt.reportFailureAsIssue,
					ThreatDetection:                 tt.threatDetection,
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			}
			if tt.worker {
				workflowData.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
			}
			if tt.statusComment {
				workflowData.Triggers.ActivationFeedback.StatusComment.Mode = activationfeedback.StatusCommentEnabled
			}

			job, err := newJobBuilderCompiler().buildConclusionJob(workflowData, string(constants.AgentJobName), nil)
			if err != nil {
				t.Fatalf("buildConclusionJob returned error: %v", err)
			}
			if job == nil {
				t.Fatal("Expected conclusion job to be non-nil")
			}

			steps := strings.Join(job.stepFragments(), "")
			stepIDs := []string{"handle_agent_failure", "report_failed_jobs"}
			if tt.statusComment {
				stepIDs = append(stepIDs, "conclusion")
			}
			for _, stepID := range stepIDs {
				if tt.worker ||
					(stepID == "report_failed_jobs" && tt.reportFailedJobs != nil && tt.reportFailedJobs.String() == "false") {
					continue
				}
				step := strings.SplitN(steps, "id: "+stepID+"\n", 2)
				if len(step) != 2 {
					t.Fatalf("missing conclusion step %s", stepID)
				}
				stepContent := strings.SplitN(step[1], "\n      - name:", 2)[0]
				assert.Contains(t, stepContent, "if: always()", "%s must run after token minting fails", stepID)
				assert.Contains(t, stepContent, "github-token: ${{ steps.safe-outputs-app-token.outputs.token || github.token }}", "%s must have a runtime token fallback", stepID)
			}
			assert.Equal(t, tt.wantIssuesWrite, strings.Contains(job.Permissions.RenderToYAML(), "issues: write"))
			_, safeOutputIssues := safeoutputs.ComputePermissionsForSafeOutputs(workflowData.SafeOutputs).Get(PermissionIssues)
			assert.False(t, safeOutputIssues, "conclusion reports must not broaden safe-output execution permissions")
			if tt.threatDetection != nil {
				assert.Equal(t, tt.wantIssuesWrite, strings.Contains(steps, "id: detection_runs"))
			}
			if !strings.Contains(steps, "permission-actions: read") {
				t.Errorf("conclusion App token should include 'permission-actions: read', got:\n%s", steps)
			}
			if tt.wantIssuesWrite {
				if !strings.Contains(steps, "permission-issues: write") {
					t.Errorf("conclusion App token should include 'permission-issues: write', got:\n%s", steps)
				}
			} else if strings.Contains(steps, "permission-issues:") {
				t.Errorf("conclusion App token should omit issue permissions when issue reporting is disabled, got:\n%s", steps)
			}
		})
	}
}

func TestConclusionReportFailedJobsExpression(t *testing.T) {
	compiler := newJobBuilderCompiler()
	reportFailedJobs := TemplatableBool("${{ inputs.report-failed-jobs }}")
	steps, err := compiler.buildConclusionReportFailedJobsStep(compiler.settings.markdownPath, &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			ReportFailedJobs: &reportFailedJobs,
		},
	}, string(constants.AgentJobName), false)
	if err != nil {
		t.Fatalf("Failed to build failed-job reporting step: %v", err)
	}

	output := renderedSharedStep(steps)
	assert.NotContains(t, output, "GH_AW_JOB_RESULTS:", "failed-job reporting inherits result-only metadata from the conclusion job environment")
	assert.NotContains(t, output, "GH_AW_JOB_DISPLAY_NAMES:", "failed-job reporting inherits the final emitted-name inventory from the conclusion job environment")
	if !strings.Contains(output, "GH_AW_REPORT_FAILED_JOBS: ${{ inputs.report-failed-jobs }}") {
		t.Errorf("report-failed-jobs expression was not emitted unquoted: %q", output)
	}
	if strings.Contains(output, `GH_AW_REPORT_FAILED_JOBS: "${{ inputs.report-failed-jobs }}"`) {
		t.Errorf("report-failed-jobs expression was emitted quoted: %q", output)
	}
}
