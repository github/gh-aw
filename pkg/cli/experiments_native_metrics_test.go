//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
			SecondaryMetrics: []string{"run_duration_ms", "success_rate", "discussion_engagement_score"},
			GuardrailMetrics: []workflow.GuardrailMetric{
				{Name: "run_success_rate"},
				{Name: "empty_output_rate"},
			},
		},
	}

	got := resolveNativeMetricReferences(configs)

	assert.Equal(t, map[string]string{"style": "aic"}, got.Primary)
	assert.Equal(t, map[string]map[string]struct{}{
		"style": {"run_duration_ms": {}, "success_rate": {}},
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
			TotalInputTokens: 100, TotalOutputTokens: 25,
			inputTokensFound: true, outputTokensFound: true,
		},
		AICUsage: &TokenUsageSummary{AICFound: true, aicComplete: true, TotalAIC: 1.25},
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
		{metric: "success_rate", want: 1},
	} {
		t.Run(test.metric, func(t *testing.T) {
			got, measured := nativeExperimentMetricValue(test.metric, data)
			require.True(t, measured)
			assert.InDelta(t, test.want, got, 1e-12)
		})
	}

	failed := data
	failed.Run.Conclusion = "failure"
	got, measured := nativeExperimentMetricValue("run_success_rate", failed)
	require.True(t, measured)
	assert.Zero(t, got)

	withoutAIC := data
	withoutAIC.AICUsage = &TokenUsageSummary{TotalAIC: 1.25}
	_, measured = nativeExperimentMetricValue("aic", withoutAIC)
	assert.False(t, measured, "unconfirmed zero-cost values must remain unavailable")

	incompleteAIC := data
	incompleteAIC.AICUsage = &TokenUsageSummary{AICFound: true, TotalAIC: 1.25}
	_, measured = nativeExperimentMetricValue("aic", incompleteAIC)
	assert.False(t, measured, "partial credit totals must remain unavailable")

	withoutTokens := data
	withoutTokens.Usage = &TokenUsageSummary{AICFound: true, TotalAIC: 1.25}
	_, measured = nativeExperimentMetricValue("input_token_count", withoutTokens)
	assert.False(t, measured, "missing input-token evidence must remain unavailable")
	_, measured = nativeExperimentMetricValue("token_count_per_run", withoutTokens)
	assert.False(t, measured, "missing token evidence must remain unavailable")
}

func TestTokenUsageSummariesTrackReportedTokenFields(t *testing.T) {
	var entry TokenUsageEntry
	require.NoError(t, json.Unmarshal([]byte(`{"input_tokens":0,"ai_credits_total":0}`), &entry))
	usage := buildTokenUsageSummary([]TokenUsageEntry{entry}, 0)
	require.NotNil(t, usage)
	assert.True(t, usage.AICFound)
	assert.True(t, usage.aicComplete, "an explicitly reported zero remains complete cost evidence")
	assert.True(t, usage.inputTokensFound, "an explicitly reported zero remains a measured input count")
	assert.False(t, usage.outputTokensFound, "an omitted output count is unavailable")

	var agentEntry agentUsageEntry
	require.NoError(t, json.Unmarshal([]byte(`{"input_tokens":0,"ai_credits":0}`), &agentEntry))
	agentUsage := buildAgentUsageSummary(agentEntry)
	assert.True(t, agentUsage.inputTokensFound)
	assert.False(t, agentUsage.outputTokensFound)
}

func TestUsageFileRejectionsClearCompletenessButDuplicatesDoNot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_usage.jsonl")
	record := `{"event":"token_usage","request_id":"r1","input_tokens":10,"output_tokens":5,"ai_credits_total":1}`
	require.NoError(t, os.WriteFile(path, []byte(record+"\ninvalid\n"), 0o600))

	partial, _, err := summarizeUsageJSONLFilesWithSeen([]string{path}, nil)
	require.NoError(t, err)
	require.NotNil(t, partial)
	assert.False(t, partial.inputTokensFound)
	assert.False(t, partial.outputTokensFound)
	assert.False(t, partial.aicComplete)

	require.NoError(t, os.WriteFile(path, []byte(record+"\n"+record+"\n"), 0o600))
	deduplicated, _, err := summarizeUsageJSONLFilesWithSeen([]string{path}, nil)
	require.NoError(t, err)
	require.NotNil(t, deduplicated)
	assert.True(t, deduplicated.inputTokensFound)
	assert.True(t, deduplicated.outputTokensFound)
	assert.True(t, deduplicated.aicComplete, "harmless deduplication does not invalidate complete evidence")

	secondDir := filepath.Join(dir, "mirror")
	require.NoError(t, os.MkdirAll(secondDir, 0o700))
	secondPath := filepath.Join(secondDir, "token_usage.jsonl")
	require.NoError(t, os.WriteFile(secondPath, []byte(record+"\n"), 0o600))
	deduplicated, _, err = summarizeUsageJSONLFilesWithSeen([]string{path, secondPath}, nil)
	require.NoError(t, err)
	assert.InDelta(t, 1, deduplicated.TotalAIC, 1e-12)
	assert.Equal(t, 10, deduplicated.TotalInputTokens)
}

func TestAICUsageFallbackSuppliesCompleteCreditsWithoutLosingTokenEvidence(t *testing.T) {
	dir := t.TempDir()
	usagePath := filepath.Join(dir, "usage", "agent", "token_usage.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(usagePath), 0o700))
	priced := `{"event":"token_usage","ai_credits_this_response":1,"ai_credits_total":1}`
	unpriced := `{"event":"token_usage","input_tokens":10}`
	require.NoError(t, os.WriteFile(usagePath, []byte(priced+"\n"+unpriced+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "agent_usage.json"), []byte(`{"ai_credits":2.5}`), 0o600))

	aicUsage, err := analyzeTokenUsageAICOnly(dir, false)

	require.NoError(t, err)
	require.NotNil(t, aicUsage)
	assert.InDelta(t, 2.5, aicUsage.TotalAIC, 1e-12)
	assert.True(t, aicUsage.aicComplete, "the complete aggregate fallback replaces the partial agent stream")
	assert.NotEmpty(t, aicUsage.Warnings, "source warnings remain visible")

	tokenUsage, err := analyzeTokenUsage(dir, false)
	require.NoError(t, err)
	require.NotNil(t, tokenUsage)
	assert.Equal(t, 10, tokenUsage.TotalInputTokens)
	assert.False(t, tokenUsage.outputTokensFound, "token completeness remains separate from credit fallback")
}

func TestTokenUsageSummaryExcludesPartialTokenRecords(t *testing.T) {
	usage := buildTokenUsageSummary([]TokenUsageEntry{
		{
			TokenCoreMetrics:   TokenCoreMetrics{InputTokens: 10, OutputTokens: 5},
			inputTokensPresent: true, outputTokensPresent: true,
		},
		{
			TokenCoreMetrics:    TokenCoreMetrics{OutputTokens: 5},
			outputTokensPresent: true,
		},
	}, 0)

	require.NotNil(t, usage)
	assert.False(t, usage.inputTokensFound, "all usage records must include input-token data")
	assert.True(t, usage.outputTokensFound, "all usage records include output-token data")
	_, measured := nativeExperimentMetricValue("input_token_count", nativeMetricRunData{Usage: usage})
	assert.False(t, measured)
	_, measured = nativeExperimentMetricValue("token_count_per_run", nativeMetricRunData{Usage: usage})
	assert.False(t, measured)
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

	sets := buildNativeMetricObservationSetGroups(
		experiments, runs, refs, map[string]nativeMetricRunData(data), nil,
	)

	require.Len(t, sets["style"]["run_success_rate"].ByVariant["concise"], 2)
	assert.InDelta(t, 0.5, meanGraderObservations(sets["style"]["run_success_rate"].ByVariant["concise"]), 1e-12)
	assert.Equal(t, "higher_is_better", sets["style"]["run_success_rate"].Direction)
	assert.InDelta(t, 90_000.0, meanGraderObservations(sets["style"]["run_duration_ms"].ByVariant["concise"]), 1e-12)
	assert.Equal(t, "lower_is_better", sets["style"]["run_duration_ms"].Direction)
}

func TestBuildNativeMetricObservationSetsKeepRunMetricsWithoutUsage(t *testing.T) {
	experiments := []ExperimentVariantStats{{Name: "style", Variants: map[string]int{"concise": 1}}}
	runs := []ExperimentRunRecord{{
		RunID: "1", Assignments: map[string]string{"style": "concise"},
	}}
	data := fixtureNativeMetricRunSource{
		"1": {Run: WorkflowRun{Status: "completed", Conclusion: "success"}},
	}
	refs := map[string]map[string]struct{}{
		"style": {"aic": {}, "run_success_rate": {}},
	}

	sets := buildNativeMetricObservationSetGroups(
		experiments, runs, refs, map[string]nativeMetricRunData(data), nil,
	)

	require.Len(t, sets["style"]["run_success_rate"].ByVariant["concise"], 1)
	assert.Empty(t, sets["style"]["aic"].ByVariant["concise"])
	require.Len(t, sets["style"]["aic"].Exclusions["concise"], 1)
	assert.Equal(t, exclusionArtifactUnavailable, sets["style"]["aic"].Exclusions["concise"][0].Reason)
}

func TestBuildNativeMetricObservationSetsExcludeIncompleteRunsAndOutOfWindowRuns(t *testing.T) {
	experiments := []ExperimentVariantStats{{
		Name: "style", Variants: map[string]int{"concise": 1, "detailed": 1},
	}}
	configs := map[string]*workflow.ExperimentConfig{
		"style": {
			Variants:  []string{"concise", "detailed"},
			StartDate: "2026-01-02", EndDate: "2026-01-03",
		},
	}
	runs := []ExperimentRunRecord{
		{RunID: "outside", Timestamp: "2026-01-01T23:59:59Z", Assignments: map[string]string{"style": "concise"}},
		{RunID: "incomplete", Timestamp: "2026-01-02T10:00:00Z", Assignments: map[string]string{"style": "concise"}},
		{RunID: "complete", Timestamp: "2026-01-03T10:00:00Z", Assignments: map[string]string{"style": "detailed"}},
	}
	usage := &TokenUsageSummary{
		AICFound: true, TotalAIC: 1, aicComplete: true,
		inputTokensFound: true, outputTokensFound: true,
	}
	data := map[string]nativeMetricRunData{
		"incomplete": {Run: WorkflowRun{Status: "in_progress", Conclusion: ""}, Usage: usage, AICUsage: usage},
		"complete":   {Run: WorkflowRun{Status: "completed", Conclusion: "success"}, Usage: usage, AICUsage: usage},
	}
	refs := map[string]map[string]struct{}{
		"style": {"aic": {}, "run_success_rate": {}},
	}

	sets := buildNativeMetricObservationSetGroups(experiments, runs, refs, data, configs)

	for _, metric := range []string{"aic", "run_success_rate"} {
		set := sets["style"][metric]
		assert.Empty(t, set.ByVariant["concise"])
		assert.Len(t, set.Exclusions["concise"], 1)
		assert.Equal(t, exclusionRunIncomplete, set.Exclusions["concise"][0].Reason)
		assert.Len(t, set.ByVariant["detailed"], 1)
	}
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

	got := loadNativeMetricRunData(context.Background(), runs, refs, nil, source)

	require.Len(t, got, 1)
	assert.Equal(t, "completed", got["1"].Run.Status)
}
