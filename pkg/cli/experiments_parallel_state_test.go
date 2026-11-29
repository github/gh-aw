//go:build !integration

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseParallelExperimentState(t *testing.T) {
	state := parseParallelExperimentState([]byte(`{
		"version": 1,
		"total_runs": 3,
		"counts": {
			"style": {
				"concise": {"configured": 3, "admitted": 2, "executed": 2, "completed": 1, "failed": 1, "skipped": 1},
				"detailed": {"configured": 3, "admitted": 1, "executed": 1, "completed": 1, "failed": 0, "skipped": 2}
			}
		}
	}`))

	require.Equal(t, 3, state.TotalRuns)
	assert.Equal(t, []ParallelExperimentVariantStats{
		{Name: "style", Variant: "concise", Configured: 3, Admitted: 2, Executed: 2, Completed: 1, Failed: 1, Skipped: 1},
		{Name: "style", Variant: "detailed", Configured: 3, Admitted: 1, Executed: 1, Completed: 1, Skipped: 2},
	}, parallelExperimentStats(state))
}

func TestParseParallelExperimentStateRejectsInvalidDocument(t *testing.T) {
	for _, input := range []string{
		`{}`,
		`{"version":2,"total_runs":1,"counts":{}}`,
		`{"version":1,"total_runs":-1,"counts":{}}`,
		`{"version":1,"total_runs":1,"counts":{"style":{"concise":{"executed":-1}}}}`,
	} {
		t.Run(input, func(t *testing.T) {
			assert.Empty(t, parseParallelExperimentState([]byte(input)).Counts)
		})
	}
}

func TestExperimentDetailsKeepParallelCountsSeparate(t *testing.T) {
	production := &ExperimentState{
		Counts: map[string]map[string]int{"style": {"production": 4}},
	}
	parallel := &ParallelExperimentState{
		Version:   1,
		TotalRuns: 2,
		Counts: map[string]map[string]ParallelExperimentCounts{
			"style": {"experimental": {Configured: 2, Admitted: 2, Executed: 1, Completed: 1, Skipped: 1}},
		},
	}

	info := experimentInfoWithParallelState("demo", "experiments/demo", production, parallel)
	assert.Equal(t, 2, info.ParallelRuns)
	assert.Equal(t, 1, info.ParallelExecutions)

	details := experimentDetailsWithParallelState("demo", "experiments/demo", production, parallel)

	require.Equal(t, 4, details.Experiments[0].Variants["production"])
	require.Equal(t, 2, details.ParallelRuns)
	require.Equal(t, []ParallelExperimentVariantStats{
		{Name: "style", Variant: "experimental", Configured: 2, Admitted: 2, Executed: 1, Completed: 1, Skipped: 1},
	}, details.ParallelExperiments)
}
