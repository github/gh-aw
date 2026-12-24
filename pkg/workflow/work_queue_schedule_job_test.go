//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const scheduledWorkerOn = "on:\n  schedule:\n    - cron: \"17 9 * * *\"\n  workflow_dispatch:\n"

func scheduledWorkerData() *WorkflowData {
	return &WorkflowData{
		Triggers: TriggerSummary{YAML: scheduledWorkerOn, Names: []string{"schedule", "workflow_dispatch"}},
		Tools:    &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
	}
}

func TestScheduledWorkerOTLPMintPrecedesSetup(t *testing.T) {
	c := newJobBuilderCompiler()
	data := scheduledWorkerData()
	data.Observability = observability.Resolved{
		State:     observability.StateConfigured,
		GitHubApp: &observability.GitHubAppAuth{Audience: "https://example.com/collector"},
	}
	require.NoError(t, c.addWorkQueueScheduleJob(c.jobManager, data))
	job := c.jobManager.GetAllJobs()[workQueueScheduleJobName]
	assertStepOrderInSection(t, strings.Join(job.stepFragments(), ""), "id: mint-otlp-oidc-token", "otlp-oidc-token: ${{ steps.mint-otlp-oidc-token.outputs.token }}")
}

func TestIsScheduledWorkQueueWorker(t *testing.T) {
	assert.True(t, isScheduledWorkQueueWorker(scheduledWorkerData()))
	assert.False(t, isScheduledWorkQueueWorker(&WorkflowData{
		Triggers: TriggerSummary{YAML: "on:\n  workflow_dispatch:\n"},
		Tools:    &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
	}))
	assert.False(t, isScheduledWorkQueueWorker(&WorkflowData{Triggers: TriggerSummary{YAML: scheduledWorkerOn, Names: []string{"schedule", "workflow_dispatch"}}}))
}

func scheduleGuardCompiler(t *testing.T, extra ...*Job) *jobBuilder {
	t.Helper()
	c := newJobBuilderCompiler()

	jobs := []*Job{
		{Name: "pre_activation"},
		{Name: "fetch", Needs: []string{"pre_activation"}},
		{Name: "activation", Needs: []string{"pre_activation", "fetch"}, If: "needs.pre_activation.outputs.activated == 'true'", Environment: "    environment: approvers"},
		{Name: workQueueScheduleJobName},
		{Name: "agent", Needs: []string{"activation"}},
		{Name: "conclusion", Needs: []string{"agent"}, If: "always()"},
	}
	for _, job := range append(jobs, extra...) {
		require.NoError(t, c.jobManager.AddJob(job))
	}
	return c
}

func TestGuardWorkQueueScheduleJobs(t *testing.T) {
	t.Run("syncs the schedule job from activation and gates every job outside its needs", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		require.NoError(t, c.jobManager.guardWorkQueueScheduleJobs(scheduledWorkerData()))

		jobs := c.jobManager.GetAllJobs()
		schedule := jobs[workQueueScheduleJobName]
		assert.Equal(t, []string{"pre_activation", "fetch"}, schedule.Needs)
		assert.Equal(t, "${{ github.event_name == 'schedule' && (needs.pre_activation.outputs.activated == 'true') }}", schedule.If)
		assert.Equal(t, "    environment: approvers", schedule.Environment, "manual approval and protected environments must gate enqueueing")
		assert.Empty(t, jobs["pre_activation"].If)
		assert.Empty(t, jobs["fetch"].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' && (needs.pre_activation.outputs.activated == 'true') }}", jobs["activation"].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' }}", jobs["agent"].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' && (always()) }}", jobs["conclusion"].If)
		for _, name := range []string{"activation", "agent", "conclusion"} {
			assert.True(t, jobs[name].actionsCondition, name)
		}
	})

	t.Run("leaves non-scheduled workflows unchanged", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		require.NoError(t, c.jobManager.guardWorkQueueScheduleJobs(&WorkflowData{Triggers: TriggerSummary{YAML: scheduledWorkerOn, Names: []string{"schedule", "workflow_dispatch"}}}))

		jobs := c.jobManager.GetAllJobs()
		assert.Empty(t, jobs["agent"].If)
		assert.Equal(t, "always()", jobs["conclusion"].If)
		assert.False(t, jobs["conclusion"].actionsCondition)
	})

	t.Run("rejects interpolated text conditions", func(t *testing.T) {
		c := scheduleGuardCompiler(t, &Job{Name: "report", Needs: []string{"agent"}, If: "text ${{ true }}"})
		err := c.jobManager.guardWorkQueueScheduleJobs(scheduledWorkerData())
		require.EqualError(t, err, "jobs.report.if must be one GitHub Actions expression, not interpolated text; use one complete ${{ }} wrapper or omit the wrapper")
	})

	t.Run("rejects activation needs that make the schedule job depend on itself", func(t *testing.T) {
		c := scheduleGuardCompiler(t, &Job{Name: "gate", Needs: []string{workQueueScheduleJobName}})
		activation := c.jobManager.GetAllJobs()["activation"]
		activation.Needs = append(activation.Needs, "gate")
		err := c.jobManager.guardWorkQueueScheduleJobs(scheduledWorkerData())
		require.ErrorContains(t, err, "jobs.work_queue_schedule copies the activation job's needs")
		require.ErrorContains(t, err, "cycle")
	})
}
