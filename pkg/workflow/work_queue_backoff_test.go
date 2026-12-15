//go:build !integration

package workflow

import (
	"strings"
	"testing"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduleSourcesRecordFuzzyScheduleAndSeed(t *testing.T) {
	compiler := NewCompiler()
	compiler.SetWorkflowIdentifier("test-workflow.md")
	require.NoError(t, compiler.preprocessScheduleFields(map[string]any{"on": map[string]any{"schedule": "daily around 12:00"}}, "", ""))
	require.Len(t, compiler.scheduleSources, 1)
	assert.True(t, strings.HasPrefix(compiler.scheduleSources[0].fuzzyCron, "FUZZY:DAILY_AROUND:"), compiler.scheduleSources[0].fuzzyCron)
	assert.Equal(t, "dev/test-workflow.md", compiler.scheduleSources[0].seed)

	require.NoError(t, compiler.preprocessScheduleFields(map[string]any{"on": map[string]any{"schedule": []any{map[string]any{"cron": "0 9 * * 1"}}}}, "", ""))
	require.Len(t, compiler.scheduleSources, 1, "each workflow starts with no recorded entries")
	assert.Empty(t, compiler.scheduleSources[0].fuzzyCron, "a cron expression has no fuzzy source")
}

func backoffWorkerData(cfg workqueueslice.Config, sources ...scheduleSource) *WorkflowData {
	data := scheduledWorkerData()
	cfg.Enabled = true
	cfg.Worker = true
	data.Tools.WorkQueue = workqueueslice.FromConfig(cfg, workqueueslice.ParseFacts{})
	data.Triggers.scheduleSources = sources
	return data
}

func TestWorkQueueBackoffCompilesScheduleLadder(t *testing.T) {
	data := backoffWorkerData(workqueueslice.Config{BackoffSize: 2, HasBackoffSize: true, BackoffStep: 1, HasBackoffStep: true}, scheduleSource{fuzzyCron: "FUZZY:DAILY * * *", seed: "s"})
	require.NoError(t, validateWorkQueueConfiguration(data))
	require.NotNil(t, data.effectiveTools().WorkQueue.Backoff)
	assert.Equal(t, 2, data.effectiveTools().WorkQueue.Backoff.Size)
	assert.Equal(t, 1, data.effectiveTools().WorkQueue.Backoff.Step)
	patterns := []string{`^\d+ \d+ \*/2 \* \*$`, `^\d+ \d+ \*/4 \* \*$`, `^\d+ \d+ \*/8 \* \*$`, `^\d+ \d+ \*/16 \* \*$`, `^\d+ \d+ \d+ \*/2 \*$`, `^\d+ \d+ \d+ \*/4 \*$`, `^\d+ \d+ \d+ \*/8 \*$`}
	require.Len(t, data.effectiveTools().WorkQueue.Backoff.Schedules, len(patterns), "%v", data.effectiveTools().WorkQueue.Backoff.Schedules)
	for i, pattern := range patterns {
		assert.Regexp(t, pattern, data.effectiveTools().WorkQueue.Backoff.Schedules[i], "rung %d", i+1)
	}
	assert.True(t, strings.HasPrefix(data.effectiveTools().WorkQueue.Backoff.Env, `{"size":2,"step":1,"schedules":[`), data.effectiveTools().WorkQueue.Backoff.Env)
}

func TestWorkQueueBackoffOmitsUnsetStep(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{Names: []string{"schedule"}, scheduleSources: []scheduleSource{{fuzzyCron: "FUZZY:HOURLY/8 * * *", seed: "s"}}},
		Tools: &ToolsConfig{
			WorkQueue: workqueueslice.FromConfig(workqueueslice.Config{Enabled: true, BackoffSize: 3, HasBackoffSize: true}, workqueueslice.ParseFacts{}),
		},
		SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}}},
	}
	require.NoError(t, validateWorkQueueConfiguration(data))
	require.NotNil(t, data.effectiveTools().WorkQueue.Backoff)
	assert.Zero(t, data.effectiveTools().WorkQueue.Backoff.Step)
	assert.NotContains(t, data.effectiveTools().WorkQueue.Backoff.Env, "step")
}

func TestWorkQueueBackoffErrors(t *testing.T) {
	daily := scheduleSource{fuzzyCron: "FUZZY:DAILY * * *", seed: "s"}
	tests := []struct {
		name string
		data *WorkflowData
		want string
	}{
		{"step without size", backoffWorkerData(workqueueslice.Config{BackoffStep: 1, HasBackoffStep: true}, daily), "tools.work-queue.backoff-step: requires backoff-size"},
		{
			"not a scheduled producer",
			&WorkflowData{
				Triggers: TriggerSummary{Names: []string{"workflow_dispatch"}, scheduleSources: []scheduleSource{daily}},
				Tools: &ToolsConfig{
					WorkQueue: workqueueslice.FromConfig(workqueueslice.Config{Enabled: true, Worker: true, BackoffSize: 1, HasBackoffSize: true}, workqueueslice.ParseFacts{}),
				},
			},
			"tools.work-queue.backoff-size: requires on.schedule and a workflow that submits Work: worker: true, or a dispatcher with safe-outputs.dispatch-workflow.workflows",
		},
		{"two schedules", backoffWorkerData(workqueueslice.Config{BackoffSize: 1, HasBackoffSize: true}, daily, daily), "tools.work-queue.backoff-size: requires exactly one on.schedule entry, got 2"},
		{"cron schedule", backoffWorkerData(workqueueslice.Config{BackoffSize: 1, HasBackoffSize: true}, scheduleSource{}), `tools.work-queue.backoff-size: on.schedule must be a fuzzy schedule such as "daily" or "every 30m"; a cron expression cannot be doubled`},
		{"undoublable", backoffWorkerData(workqueueslice.Config{BackoffSize: 1, HasBackoffSize: true}, scheduleSource{fuzzyCron: "FUZZY:MONTHLY_INTERVAL/8 * * *", seed: "s"}), "tools.work-queue.backoff-size: on.schedule interval cannot be doubled"},
		{"unsupported fuzzy schedule", backoffWorkerData(workqueueslice.Config{BackoffSize: 1, HasBackoffSize: true}, scheduleSource{fuzzyCron: "FUZZY:BOGUS * * *", seed: "s"}), "tools.work-queue.backoff-size: unsupported fuzzy schedule type: FUZZY:BOGUS * * *"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.EqualError(t, validateWorkQueueConfiguration(tt.data), tt.want)
			assert.Nil(t, tt.data.effectiveTools().WorkQueue.Backoff)
		})
	}
}
