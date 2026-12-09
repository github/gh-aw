//go:build !integration

package workflow

import (
	"strings"
	"testing"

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

func backoffWorkerData(config map[string]any, sources ...scheduleSource) *WorkflowData {
	data := scheduledWorkerData()
	config["worker"] = true
	data.Tools["work-queue"] = config
	data.scheduleSources = sources
	return data
}

func TestWorkQueueBackoffCompilesScheduleLadder(t *testing.T) {
	data := backoffWorkerData(map[string]any{"backoff-size": 2, "backoff-step": 1}, scheduleSource{fuzzyCron: "FUZZY:DAILY * * *", seed: "s"})
	require.NoError(t, validateWorkQueueConfiguration(data))
	require.NotNil(t, data.workQueueBackoff)
	assert.Equal(t, 2, data.workQueueBackoff.Size)
	assert.Equal(t, 1, data.workQueueBackoff.Step)
	patterns := []string{`^\d+ \d+ \*/2 \* \*$`, `^\d+ \d+ \*/4 \* \*$`, `^\d+ \d+ \*/8 \* \*$`, `^\d+ \d+ \*/16 \* \*$`, `^\d+ \d+ \d+ \*/2 \*$`, `^\d+ \d+ \d+ \*/4 \*$`, `^\d+ \d+ \d+ \*/8 \*$`}
	require.Len(t, data.workQueueBackoff.Schedules, len(patterns), "%v", data.workQueueBackoff.Schedules)
	for i, pattern := range patterns {
		assert.Regexp(t, pattern, data.workQueueBackoff.Schedules[i], "rung %d", i+1)
	}
	assert.True(t, strings.HasPrefix(data.workQueueBackoff.env, `{"size":2,"step":1,"schedules":[`), data.workQueueBackoff.env)
	assert.False(t, usesPreActivationWorkQueueBackoff(data), "scheduled workers gate inside work_queue_schedule")
}

func TestWorkQueueBackoffDispatcherUsesPreActivation(t *testing.T) {
	data := &WorkflowData{
		On:              "on:\n  schedule:\n    - cron: \"17 9 * * *\"\n",
		Tools:           map[string]any{"work-queue": map[string]any{"backoff-size": 3}},
		SafeOutputs:     &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}}},
		scheduleSources: []scheduleSource{{fuzzyCron: "FUZZY:HOURLY/8 * * *", seed: "s"}},
	}
	require.NoError(t, configureWorkQueueBackoff(data, data.Tools["work-queue"].(map[string]any)))
	require.NotNil(t, data.workQueueBackoff)
	assert.Zero(t, data.workQueueBackoff.Step)
	assert.NotContains(t, data.workQueueBackoff.env, "step")
	assert.True(t, usesPreActivationWorkQueueBackoff(data))
}

func TestWorkQueueBackoffErrors(t *testing.T) {
	daily := scheduleSource{fuzzyCron: "FUZZY:DAILY * * *", seed: "s"}
	tests := []struct {
		name string
		data *WorkflowData
		want string
	}{
		{"step without size", backoffWorkerData(map[string]any{"backoff-step": 1}, daily), "tools.work-queue.backoff-step: requires backoff-size"},
		{"size zero", backoffWorkerData(map[string]any{"backoff-size": 0}, daily), "tools.work-queue.backoff-size: must be an integer in 1..4096"},
		{"size too large", backoffWorkerData(map[string]any{"backoff-size": 4097}, daily), "tools.work-queue.backoff-size: must be an integer in 1..4096"},
		{"step zero", backoffWorkerData(map[string]any{"backoff-size": 1, "backoff-step": 0}, daily), "tools.work-queue.backoff-step: must be an integer in 1..4096"},
		{
			"not a scheduled producer",
			&WorkflowData{On: "on:\n  workflow_dispatch:\n", Tools: map[string]any{"work-queue": map[string]any{"worker": true, "backoff-size": 1}}, scheduleSources: []scheduleSource{daily}},
			"tools.work-queue.backoff-size: requires on.schedule and a workflow that submits Work: worker: true, or a dispatcher with safe-outputs.dispatch-workflow.workflows",
		},
		{"two schedules", backoffWorkerData(map[string]any{"backoff-size": 1}, daily, daily), "tools.work-queue.backoff-size: requires exactly one on.schedule entry, got 2"},
		{"cron schedule", backoffWorkerData(map[string]any{"backoff-size": 1}, scheduleSource{}), `tools.work-queue.backoff-size: on.schedule must be a fuzzy schedule such as "daily" or "every 30m"; a cron expression cannot be doubled`},
		{"undoublable", backoffWorkerData(map[string]any{"backoff-size": 1}, scheduleSource{fuzzyCron: "FUZZY:MONTHLY_INTERVAL/8 * * *", seed: "s"}), "tools.work-queue.backoff-size: on.schedule interval cannot be doubled"},
		{"unsupported fuzzy schedule", backoffWorkerData(map[string]any{"backoff-size": 1}, scheduleSource{fuzzyCron: "FUZZY:BOGUS * * *", seed: "s"}), "tools.work-queue.backoff-size: unsupported fuzzy schedule type: FUZZY:BOGUS * * *"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.EqualError(t, validateWorkQueueConfiguration(tt.data), tt.want)
			assert.Nil(t, tt.data.workQueueBackoff)
		})
	}
}
