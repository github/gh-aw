//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const scheduledWorkerOn = "on:\n  schedule:\n    - cron: \"17 9 * * *\"\n  workflow_dispatch:\n"

func scheduledWorkerData() *WorkflowData {
	return &WorkflowData{On: scheduledWorkerOn, Tools: map[string]any{"work-queue": map[string]any{"worker": true}}}
}

func TestIsScheduledWorkQueueWorker(t *testing.T) {
	assert.True(t, isScheduledWorkQueueWorker(scheduledWorkerData()))
	assert.False(t, isScheduledWorkQueueWorker(&WorkflowData{On: "on:\n  workflow_dispatch:\n", Tools: map[string]any{"work-queue": map[string]any{"worker": true}}}))
	assert.False(t, isScheduledWorkQueueWorker(&WorkflowData{On: scheduledWorkerOn}))
}

func TestScheduledWorkQueueJobRejectsCustomization(t *testing.T) {
	c := NewCompiler()
	data := scheduledWorkerData()
	data.Jobs = map[string]any{workQueueScheduleJobName: map[string]any{}}
	require.ErrorContains(t, c.addWorkQueueScheduleJob(data), "jobs.work_queue_schedule is compiler-owned")

	data.On = "on:\n  workflow_dispatch:\n"
	require.NoError(t, c.addWorkQueueScheduleJob(data))
}

func scheduleGuardCompiler(t *testing.T, extra ...*Job) *Compiler {
	t.Helper()
	c := NewCompiler()
	c.jobManager = NewJobManager()
	jobs := []*Job{
		{Name: "pre_activation"},
		{Name: "fetch", Needs: []string{"pre_activation"}},
		{Name: "activation", Needs: []string{"pre_activation", "fetch"}, If: "needs.pre_activation.outputs.activated == 'true'"},
		{Name: workQueueScheduleJobName, Needs: []string{"pre_activation", "fetch"}},
		{Name: "agent", Needs: []string{"activation"}},
		{Name: "conclusion", Needs: []string{"agent"}, If: "always()"},
	}
	for _, job := range append(jobs, extra...) {
		require.NoError(t, c.jobManager.AddJob(job))
	}
	return c
}

func TestGuardWorkQueueScheduleJobs(t *testing.T) {
	t.Run("gates every job outside the schedule job's needs", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		require.NoError(t, c.guardWorkQueueScheduleJobs(scheduledWorkerData()))

		jobs := c.jobManager.GetAllJobs()
		assert.Empty(t, jobs["pre_activation"].If)
		assert.Empty(t, jobs["fetch"].If)
		assert.Equal(t, "github.event_name == 'schedule' && (needs.pre_activation.outputs.activated == 'true')", jobs[workQueueScheduleJobName].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' && (needs.pre_activation.outputs.activated == 'true') }}", jobs["activation"].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' }}", jobs["agent"].If)
		assert.Equal(t, "${{ github.event_name != 'schedule' && (always()) }}", jobs["conclusion"].If)
		for _, name := range []string{"activation", "agent", "conclusion"} {
			assert.True(t, jobs[name].actionsCondition, name)
		}
	})

	t.Run("uses finalized activation dependencies condition and environment", func(t *testing.T) {
		c := scheduleGuardCompiler(t, &Job{Name: "authorization"})
		activation := c.jobManager.GetAllJobs()["activation"]
		activation.Needs = append(activation.Needs, "authorization")
		activation.If = "${{ needs.authorization.result == 'success' }}"
		activation.Environment = "environment: protected"
		require.NoError(t, c.guardWorkQueueScheduleJobs(scheduledWorkerData()))

		jobs := c.jobManager.GetAllJobs()
		schedule := jobs[workQueueScheduleJobName]
		assert.Contains(t, schedule.Needs, "authorization")
		assert.Contains(t, schedule.If, "needs.authorization.result == 'success'")
		assert.Equal(t, "environment: protected", schedule.Environment)
		assert.Empty(t, jobs["authorization"].If)
	})

	t.Run("keeps schedule submission disabled in dry runs", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		c.dryRun = true
		require.NoError(t, c.guardWorkQueueScheduleJobs(scheduledWorkerData()))
		assert.Contains(t, c.jobManager.GetAllJobs()[workQueueScheduleJobName].If, "!always()")
	})

	t.Run("rejects cycles introduced by activation dependencies", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		c.jobManager.GetAllJobs()["activation"].Needs = []string{workQueueScheduleJobName}
		require.ErrorContains(t, c.guardWorkQueueScheduleJobs(scheduledWorkerData()), "cycle detected")
	})

	t.Run("leaves non-scheduled workflows unchanged", func(t *testing.T) {
		c := scheduleGuardCompiler(t)
		require.NoError(t, c.guardWorkQueueScheduleJobs(&WorkflowData{On: scheduledWorkerOn}))

		jobs := c.jobManager.GetAllJobs()
		assert.Empty(t, jobs["agent"].If)
		assert.Equal(t, "always()", jobs["conclusion"].If)
		assert.False(t, jobs["conclusion"].actionsCondition)
	})

	t.Run("rejects interpolated text conditions", func(t *testing.T) {
		c := scheduleGuardCompiler(t, &Job{Name: "report", Needs: []string{"agent"}, If: "text ${{ true }}"})
		err := c.guardWorkQueueScheduleJobs(scheduledWorkerData())
		require.EqualError(t, err, "jobs.report.if must be one GitHub Actions expression, not interpolated text; use one complete ${{ }} wrapper or omit the wrapper")
	})
}
