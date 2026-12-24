package workflow

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestConclusionFailureAnnotationAppPermissions(t *testing.T) {
	for _, steering := range []bool{false, true} {
		for _, enabled := range []string{"false", "true"} {
			t.Run("steering_"+strconv.FormatBool(steering)+"_reporting_"+enabled, func(t *testing.T) {
				reporting := TemplatableBool(enabled)
				data := &WorkflowData{
					SafeOutputs: &SafeOutputsConfig{
						Steer:                steering,
						ReportFailureAsIssue: &reporting,
						GitHubApp: &GitHubAppConfig{
							AppID:      "${{ vars.APP_ID }}",
							PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
						},
					},
				}
				compiler := newJobBuilderCompiler()
				steps := testSetupSteps(compiler.buildConclusionSetupSteps(new(appTokenOrigins), compiler.engines, data, compiler.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)))
				if steering {
					tokenSteps, token := compiler.jobRefs().buildConclusionSteeringIssueTokenSteps(new(appTokenOrigins), data.SafeOutputs)
					require.Empty(t, tokenSteps)
					require.Contains(t, token, "steps.safe-outputs-app-token.outputs.token")
				}
				require.Equal(t, enabled == "true", strings.Contains(strings.Join(steps, ""), "permission-checks: read"))
			})
		}
	}
}

func TestConclusionJobDurationPermissions(t *testing.T) {
	for _, failedJobsEnabled := range []string{"false", "true"} {
		for _, failureIssueEnabled := range []string{"false", "true"} {
			t.Run("failed_jobs_"+failedJobsEnabled+"_failure_issue_"+failureIssueEnabled, func(t *testing.T) {
				failedJobs := TemplatableBool(failedJobsEnabled)
				failureIssue := TemplatableBool(failureIssueEnabled)
				data := &WorkflowData{
					SafeOutputs: &SafeOutputsConfig{
						ReportFailedJobs:     &failedJobs,
						ReportFailureAsIssue: &failureIssue,
					},
				}

				perms := computeConclusionJobPermissions(data)
				actions, ok := perms.Get(PermissionActions)
				require.True(t, ok)
				require.Equal(t, PermissionRead, actions, "duration collection is independent of failure reporting")
				_, pullRequests := perms.Get(PermissionPullRequests)
				require.Equal(t, failureIssueEnabled == "true", pullRequests, "duration collection must not broaden PR access")
				checks, hasChecks := perms.Get(PermissionChecks)
				require.Equal(t, failureIssueEnabled == "true", hasChecks, "timeout annotation access is only needed for agent failure reporting")
				if hasChecks {
					require.Equal(t, PermissionRead, checks)
				}

				data.SafeOutputs.DispatchWorkflow = &DispatchWorkflowConfig{}
				actions, ok = computeConclusionJobPermissions(data).Get(PermissionActions)
				require.True(t, ok)
				require.Equal(t, PermissionWrite, actions, "duration collection must preserve existing Actions write access")
				data.SafeOutputs.CreateCheckRun = &CreateCheckRunConfig{}
				checks, ok = computeConclusionJobPermissions(data).Get(PermissionChecks)
				require.True(t, ok)
				require.Equal(t, PermissionWrite, checks, "timeout annotation access must preserve existing Checks write access")
			})
		}
	}
}

func TestIssueOnlyAddCommentPermissions(t *testing.T) {
	disabled := false
	for _, tt := range []struct {
		name        string
		on          string
		target      string
		wantPRReads bool
	}{
		{"reusable explicit issue", "on: workflow_call", "${{ inputs.issue_number }}", true},
		{"issue event or reusable", "on:\n  issues:\n  workflow_call:", "triggering", true},
		{"issue event", "on: issues", "triggering", false},
		{"dispatch explicit issue", "on: workflow_dispatch", "123", false},
		{"reusable unknown target", "on: workflow_call", "triggering", true},
		{"reusable wildcard target", "on: workflow_call", "*", true},
		{"pull request caller", "on: pull_request", "123", true},
		{"issue or PR comment", "on: issue_comment", "123", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				Triggers: TriggerSummary{YAML: tt.on},
				SafeOutputs: &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{Target: tt.target, PullRequests: &disabled},
				},
			}
			jobPerms, _ := safeOutputsJobPermissions(data)
			appPerms := safeoutputs.PermissionsForTarget(data.SafeOutputs, true)
			addPRLifecycleReadPermission(data, appPerms)
			for name, perms := range map[string]*Permissions{
				"safe outputs job": jobPerms,
				"safe outputs app": appPerms,
				"conclusion job":   computeConclusionJobPermissions(data),
				"conclusion app":   conclusionSafeOutputAppPermissions(data),
			} {
				_, hasPR := perms.Get(PermissionPullRequests)
				require.Equal(t, tt.wantPRReads, hasPR, name)
				issues, ok := perms.Get(PermissionIssues)
				require.True(t, ok, name)
				require.Equal(t, PermissionWrite, issues, name)
			}
			conclusionPerms := computeConclusionJobPermissions(data)
			for _, scope := range []PermissionScope{PermissionActions, PermissionChecks} {
				level, ok := conclusionPerms.Get(scope)
				require.True(t, ok)
				require.Equal(t, PermissionRead, level, "independent reporting must retain its permissions")
			}

			data.SafeOutputs.CreatePullRequests = &CreatePullRequestsConfig{}
			for _, perms := range []*Permissions{safeoutputs.ComputePermissionsForSafeOutputs(data.SafeOutputs), computeConclusionJobPermissions(data)} {
				level, ok := perms.Get(PermissionPullRequests)
				require.True(t, ok)
				require.Equal(t, PermissionWrite, level, "independent PR outputs must retain their permissions")
			}
		})
	}
}

func TestIssueOnlyAddCommentBrokeredPROutput(t *testing.T) {
	disabled := false
	for _, withPROutput := range []bool{false, true} {
		t.Run(strconv.FormatBool(withPROutput), func(t *testing.T) {
			data := &WorkflowData{
				Triggers: TriggerSummary{YAML: "on: workflow_dispatch"},
				SafeOutputs: &SafeOutputsConfig{
					TokenBroker: true,
					AddComments: &AddCommentsConfig{Target: "123", PullRequests: &disabled},
				},
			}
			if withPROutput {
				data.SafeOutputs.ClosePullRequests = &ClosePullRequestsConfig{}
			}

			require.Equal(t, !withPROutput, addCommentHasKnownIssueTarget(data))
			require.True(t, data.SafeOutputs.TokenBroker)
			level, ok := computeConclusionJobPermissions(data).Get(PermissionPullRequests)
			require.Equal(t, withPROutput, ok)
			if ok {
				require.Equal(t, PermissionRead, level)
			}
			compiler := newJobBuilderCompiler()
			env := map[string]string{}
			addJobLevelSafeOutputConfig(compiler.settings.trialMode, compiler.settings.trialLogicalRepoSlug, env, data)
			_, issueOnly := env["GH_AW_ISSUE_ONLY"]
			require.Equal(t, !withPROutput, issueOnly)
			steps, err := compiler.buildAgentFailureStep(compiler.outputInputs(compiler.settings.markdownPath), data, "agent", conclusionFailureInputs{})
			require.NoError(t, err)
			require.Equal(t, !withPROutput, strings.Contains(renderedSharedStep(steps), "GH_AW_ISSUE_ONLY"))
		})
	}
}

func TestConclusionJobPermissionsIndependentOfAdmission(t *testing.T) {
	for _, worker := range []bool{false, true} {
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{}}
		if worker {
			data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
		}

		permissions := computeConclusionJobPermissions(data)
		level, ok := permissions.Get(PermissionIdToken)
		require.True(t, ok)
		require.Equal(t, PermissionWrite, level)
		data.Triggers.RunGating.Admission = true
		require.Equal(t, permissions.RenderToYAML(), computeConclusionJobPermissions(data).RenderToYAML())

		data.Observability = observability.Resolved{
			State:     observability.StateConfigured,
			GitHubApp: &observability.GitHubAppAuth{Audience: "https://otel.example.com"},
		}

		level, ok = computeConclusionJobPermissions(data).Get(PermissionIdToken)
		require.True(t, ok)
		require.Equal(t, PermissionWrite, level)
	}
}

func TestConclusionIssueReportingDiagnosticPermissions(t *testing.T) {
	disabled := false
	for _, tt := range []struct {
		name        string
		on          string
		wantPRReads bool
	}{
		{"dispatch", "on: workflow_dispatch", false},
		{"pull request", "on: pull_request", true},
		{"pull request target", "on:\n  pull_request_target:", true},
		{"reusable workflow", "on: workflow_call", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Triggers: TriggerSummary{YAML: tt.on}, SafeOutputs: &SafeOutputsConfig{ReportIssues: &disabled}}
			perms := computeConclusionJobPermissions(data)
			checks, ok := perms.Get(PermissionChecks)
			require.True(t, ok)
			require.Equal(t, PermissionRead, checks)
			for _, scope := range []PermissionScope{PermissionIssues, PermissionPullRequests} {
				level, ok := perms.Get(scope)
				require.Equal(t, tt.wantPRReads, ok)
				if ok {
					require.Equal(t, PermissionRead, level)
				}
			}
			appPerms := conclusionSafeOutputAppPermissions(data)
			require.Equal(t, perms.RenderToYAML(), appPerms.RenderToYAML())
		})
	}
}

func TestLimitConclusionIssuePermissionsPreservesOtherScopes(t *testing.T) {
	disabled := false
	data := &WorkflowData{Triggers: TriggerSummary{YAML: "on: workflow_dispatch"}, SafeOutputs: &SafeOutputsConfig{ReportIssues: &disabled}}
	perms := tokenperms.New()
	perms.Set(PermissionIssues, PermissionWrite)
	perms.Set(PermissionChecks, PermissionWrite)
	limitConclusionIssuePermissions(data, perms)
	issues, ok := perms.Get(PermissionIssues)
	require.True(t, ok)
	require.Equal(t, PermissionRead, issues)
	checks, ok := perms.Get(PermissionChecks)
	require.True(t, ok)
	require.Equal(t, PermissionWrite, checks)
	_, ok = perms.Get(PermissionPullRequests)
	require.False(t, ok)
}

func TestConclusionIssueReportingCompatibility(t *testing.T) {
	disabled := false
	enabled := true
	tests := []struct {
		name string
		data WorkflowData
		want string
	}{
		{"steering", WorkflowData{SafeOutputs: &SafeOutputsConfig{Steer: true}}, "steer"},
		{"issue queue worker", WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
			Tools:       &ToolsConfig{WorkQueue: mustDecodeWorkQueueTest(t, map[string]any{"worker": true, "issues": true})},
		}, "work queue"},
		{"queue without issues", WorkflowData{SafeOutputs: &SafeOutputsConfig{}, Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}}, ""},
		{"issue status", WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
			Triggers: TriggerSummary{
				YAML:               "issues:\n  types: [opened]",
				ActivationFeedback: activationfeedback.Config{StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled}},
			},
		}, "status comments"},
		{"issue reaction", WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
			Triggers: TriggerSummary{
				YAML:               "issues:\n  types: [opened]",
				ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, RemoveOnComplete: true}},
			},
		}, "reaction cleanup"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.data.SafeOutputs.ReportIssues = &disabled
			err := validateConclusionIssueReporting(&tt.data)
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.want)
				require.ErrorContains(t, err, "report-issues: false")
			}
			tt.data.SafeOutputs.ReportIssues = &enabled
			require.NoError(t, validateConclusionIssueReporting(&tt.data))
		})
	}
}
