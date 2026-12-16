//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/stretchr/testify/require"
)

func TestConclusionWorkQueueSummary(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(map[bool]string{true: "enabled", false: "disabled"}[enabled], func(t *testing.T) {
			data := &WorkflowData{
				DisplayName: "Work queue worker",
				SafeOutputs: &SafeOutputsConfig{},
			}
			if enabled {
				data.Tools = &ToolsConfig{WorkQueue: workQueueObserverSlice()}
			}
			compiler := newJobBuilderCompiler()
			job, err := compiler.buildConclusionJob(data, "agent", []string{"safe_outputs"})
			require.NoError(t, err)
			require.NotNil(t, job)
			steps := strings.Join(job.Steps, "")
			if !enabled {
				require.NotContains(t, steps, "work-queue step summary")
				require.NotContains(t, steps, "setup-cli")
				require.NotContains(t, steps, "Download activation artifact for work queue summary")
				return
			}
			require.Contains(t, job.Permissions.RenderToYAML(), "contents: read")
			require.Contains(t, job.Needs, "safe_outputs")
			require.Contains(t, steps, "Download activation artifact for work queue summary\n        if: always()")
			require.Contains(t, steps, "Summarize work queue activity\n        if: always()")
			require.Contains(t, steps, "Summarize work queue activity\n        if: always()\n        continue-on-error: true")
			require.Contains(t, steps, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step summary`)
			require.Contains(t, steps, "path: ${{ runner.temp }}/gh-aw-activation\n")
			require.Contains(t, steps, `--snapshot "${RUNNER_TEMP}/gh-aw-activation/work-queue.snapshot.json"`)
			require.Less(t, strings.Index(steps, "name: Copy gh-aw binary for MCP Server"), strings.Index(steps, "work-queue step summary"))
			require.Less(t, strings.Index(steps, "Download activation artifact for work queue summary"), strings.Index(steps, "Summarize work queue activity"))
		})
	}
}

func TestConclusionWorkQueueTerminationUsesOnlyQueuePermissions(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		SafeOutputs: &SafeOutputsConfig{
			CreatePullRequests: &CreatePullRequestsConfig{},
		},
	}
	level, ok := computeConclusionJobPermissions(data).Get(PermissionContents)
	require.True(t, ok)
	require.Equal(t, PermissionWrite, level)
	_, hasPullRequests := computeConclusionJobPermissions(data).Get(PermissionPullRequests)
	require.False(t, hasPullRequests)
	actions, ok := computeConclusionJobPermissions(data).Get(PermissionActions)
	require.True(t, ok)
	require.Equal(t, PermissionRead, actions)
	data.Observability = observability.Resolved{State: observability.StateConfigured, GitHubApp: &observability.GitHubAppAuth{Audience: "https://otel.example.com"}}
	oidc, ok := computeConclusionJobPermissions(data).Get(PermissionIdToken)
	require.True(t, ok)
	require.Equal(t, PermissionWrite, oidc)
	data.Tools.WorkQueue = workqueueslice.Resolved{}
	level, ok = computeConclusionJobPermissions(data).Get(PermissionContents)
	require.True(t, ok)
	require.Equal(t, PermissionWrite, level)
}

func TestConclusionWorkerTerminationIsInlineAndAlwaysRuns(t *testing.T) {
	for _, required := range []bool{true, false} {
		data := &WorkflowData{
			Tools:       &ToolsConfig{WorkQueue: mustDecodeWorkQueueTest(t, map[string]any{"worker": required, "issues": true})},
			SafeOutputs: &SafeOutputsConfig{},
		}
		compiler := newJobBuilderCompiler()
		job, err := compiler.buildConclusionJob(data, "agent", []string{"safe_outputs"})
		require.NoError(t, err)
		steps := strings.Join(job.Steps, "")
		if !required {
			require.NotContains(t, steps, "work-queue step terminate")
			continue
		}
		require.Equal(t, "always()", job.If)
		require.Contains(t, job.Needs, "safe_outputs")
		require.Contains(t, steps, "id: worker_termination\n        if: always()")
		require.NotContains(t, steps, "worker_termination\n        if: always()\n        continue-on-error")
		require.Contains(t, steps, "work-queue step terminate")
		require.NotContains(t, steps, "work_queue_issues.cjs")
		require.Less(t, strings.Index(steps, "work-queue step terminate"), strings.Index(steps, "work-queue step summary"))
		require.Contains(t, job.Permissions.RenderToYAML(), "issues: write")
	}
}

func TestConclusionWorkQueueReferencesOnlyGeneratedSteps(t *testing.T) {
	for _, tc := range []struct {
		name        string
		queue       workqueueslice.Resolved
		dispatch    bool
		participant bool
	}{
		{name: "ordinary"},
		{name: "observer", queue: workQueueObserverSlice()},
		{name: "worker", queue: workQueueWorkerSlice(), participant: true},
		{name: "dispatcher", queue: workQueueObserverSlice(), dispatch: true, participant: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Triggers: TriggerSummary{RunGating: rungating.Resolved{Admission: true}},
				Tools:    &ToolsConfig{WorkQueue: tc.queue},
				Document: WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
				SafeOutputs: &SafeOutputsConfig{
					NoOp:             &NoOpConfig{},
					MissingTool:      &MissingToolConfig{},
					ReportIncomplete: &ReportIncompleteConfig{},
				},
			}
			if tc.dispatch {
				data.SafeOutputs.DispatchWorkflow = &DispatchWorkflowConfig{Workflows: []string{"worker"}}
			}
			job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			require.NotNil(t, job)
			steps := strings.Join(job.Steps, "")
			for _, id := range []string{"noop", "missing_tool", "report_incomplete", "report_failed_jobs"} {
				require.Equal(t, !tc.participant, strings.Contains(steps, "        id: "+id+"\n"), id)
			}
			for _, key := range []string{"noop_message", "noop_comment_body", "tools_reported", "total_count", "incomplete_count"} {
				_, exists := job.Outputs[key]
				require.Equal(t, !tc.participant, exists, key)
			}
			require.Equal(t, !tc.participant, strings.Contains(steps, "steps.report_failed_jobs.outputs.job_durations"))
			require.NotContains(t, job.Outputs, "admission_compact_session")
			require.NotContains(t, job.Outputs, "usage_artifact_id")
			require.NotContains(t, job.Outputs, "usage_artifact_retry_id")
			require.Contains(t, steps, "conclusion_admission.cjs")
		})
	}
}

func TestConclusionWorkQueueObserverPreservesOrdinaryPermissions(t *testing.T) {
	for _, tc := range []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		contents    PermissionLevel
	}{
		{"summary only", &SafeOutputsConfig{}, PermissionRead},
		{"ordinary pull request", &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}}, PermissionWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
				SafeOutputs: tc.safeOutputs,
			}
			require.False(t, isWorkQueueParticipant(data))
			level, ok := computeConclusionJobPermissions(data).Get(PermissionContents)
			require.True(t, ok)
			require.Equal(t, tc.contents, level)
		})
	}
}

func TestConclusionWorkQueueSummaryArtifactPrefix(t *testing.T) {
	for _, tc := range []struct {
		trigger      string
		artifactName string
	}{
		{trigger: "workflow_dispatch", artifactName: "activation"},
		{trigger: "workflow_call", artifactName: "${{ needs.activation.outputs.artifact_prefix }}activation"},
	} {
		t.Run(tc.trigger, func(t *testing.T) {
			data := &WorkflowData{
				Triggers:    TriggerSummary{YAML: tc.trigger},
				Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
				SafeOutputs: &SafeOutputsConfig{},
			}
			job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", []string{"safe_outputs"})
			require.NoError(t, err)
			require.NotNil(t, job)
			require.Contains(t, job.Needs, "activation")
			steps := strings.Join(job.Steps, "")
			require.Contains(t, steps, "          name: "+tc.artifactName+"\n")
			require.NotContains(t, steps, "steps.artifact-prefix.outputs.prefix")
		})
	}
}
