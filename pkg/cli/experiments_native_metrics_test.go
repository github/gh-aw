//go:build !integration

package cli

import (
	"context"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fixtureNativeMetricRunSource map[string]nativeMetricRunData

func (s fixtureNativeMetricRunSource) Load(_ context.Context, runID string) nativeMetricRunData {
	return s[runID]
}

func TestResolveNativeMetricReferences(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"style": {
			Metric:           "aic",
			SecondaryMetrics: []string{"run_duration_ms", "discussion_engagement_score"},
			GuardrailMetrics: []workflow.GuardrailMetric{
				{Name: "run_success_rate"},
				{Name: "empty_output_rate"},
			},
		},
	}

	got := resolveNativeMetricReferences(configs)

	assert.Equal(t, map[string]string{"style": "aic"}, got.Primary)
	assert.Equal(t, map[string]map[string]struct{}{
		"style": {"run_duration_ms": {}},
	}, got.Secondary)
	assert.Equal(t, map[string]map[string]struct{}{
		"style": {"run_success_rate": {}},
	}, got.Guardrails)
}

func TestNativeExperimentMetricValue(t *testing.T) {
	started := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	data := nativeMetricRunData{
		Run: WorkflowRun{
			Status: "completed", Conclusion: "success",
			StartedAt: started, UpdatedAt: started.Add(2*time.Minute + 3*time.Second),
		},
		Usage: &TokenUsageSummary{
			AICFound: true, TotalAIC: 1.25, TotalInputTokens: 100, TotalOutputTokens: 25,
		},
	}
	for _, test := range []struct {
		metric string
		want   float64
	}{
		{metric: "aic", want: 1.25},
		{metric: "ai_credits_total", want: 1.25},
		{metric: "input_token_count", want: 100},
		{metric: "token_count_per_run", want: 125},
		{metric: "run_duration_ms", want: 123000},
		{metric: "run_success_rate", want: 1},
	} {
		t.Run(test.metric, func(t *testing.T) {
			got, measured := nativeExperimentMetricValue(test.metric, data)
			require.True(t, measured)
			assert.Equal(t, test.want, got)
		})
	}

	failed := data
	failed.Run.Conclusion = "failure"
	got, measured := nativeExperimentMetricValue("run_success_rate", failed)
	require.True(t, measured)
	assert.Zero(t, got)

	withoutAIC := data
	withoutAIC.Usage = &TokenUsageSummary{TotalAIC: 1.25}
	_, measured = nativeExperimentMetricValue("aic", withoutAIC)
	assert.False(t, measured, "unconfirmed zero-cost values must remain unavailable")
}

func TestBuildNativeMetricObservationSets(t *testing.T) {
	started := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	experiments := []ExperimentVariantStats{{
		Name: "style", Variants: map[string]int{"concise": 2, "detailed": 2},
	}}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"style": "concise"}},
		{RunID: "2", Assignments: map[string]string{"style": "concise"}},
		{RunID: "3", Assignments: map[string]string{"style": "detailed"}},
		{RunID: "4", Assignments: map[string]string{"style": "detailed"}},
	}
	data := fixtureNativeMetricRunSource{
		"1": {Run: WorkflowRun{Status: "completed", Conclusion: "success", StartedAt: started, UpdatedAt: started.Add(time.Minute)}},
		"2": {Run: WorkflowRun{Status: "completed", Conclusion: "failure", StartedAt: started, UpdatedAt: started.Add(2 * time.Minute)}},
		"3": {Run: WorkflowRun{Status: "completed", Conclusion: "success", StartedAt: started, UpdatedAt: started.Add(3 * time.Minute)}},
		"4": {Run: WorkflowRun{Status: "completed", Conclusion: "success", StartedAt: started, UpdatedAt: started.Add(4 * time.Minute)}},
	}
	refs := map[string]map[string]struct{}{
		"style": {"run_success_rate": {}, "run_duration_ms": {}},
	}

	sets := buildNativeMetricObservationSetGroups(experiments, runs, refs, data)

	require.Len(t, sets["style"]["run_success_rate"].ByVariant["concise"], 2)
	assert.Equal(t, 0.5, meanGraderObservations(sets["style"]["run_success_rate"].ByVariant["concise"]))
	assert.Equal(t, "higher_is_better", sets["style"]["run_success_rate"].Direction)
	assert.Equal(t, 90_000.0, meanGraderObservations(sets["style"]["run_duration_ms"].ByVariant["concise"]))
	assert.Equal(t, "lower_is_better", sets["style"]["run_duration_ms"].Direction)
}

func TestLoadNativeMetricRunDataDeduplicatesRunIDs(t *testing.T) {
	source := fixtureNativeMetricRunSource{"1": {Run: WorkflowRun{Status: "completed"}}}
	refs := nativeMetricReferences{
		Primary: map[string]string{"style": "run_duration_ms"},
		Secondary: map[string]map[string]struct{}{
			"style": {"run_success_rate": {}},
		},
	}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"style": "concise"}},
		{RunID: "1", Assignments: map[string]string{"style": "concise"}},
	}

	got := loadNativeMetricRunData(context.Background(), runs, refs, source)

	require.Len(t, got, 1)
	assert.Equal(t, "completed", got["1"].Run.Status)
}
