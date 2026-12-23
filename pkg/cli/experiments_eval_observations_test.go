//go:build !integration

package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveEvalMetricReferences(t *testing.T) {
	t.Parallel()
	evalsCfg := evals.Config{Questions: []evals.Question{
		{ID: "quality", Question: "Is the output high quality?"},
	}}

	t.Run("normalizes canonical and dotted forms", func(t *testing.T) {
		refs, err := resolveEvalMetricReferences(map[string]*workflow.ExperimentConfig{
			"canonical": {Metric: "eval:quality"},
			"dotted":    {Metric: "evals.quality.value"},
		}, evalsCfg)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"canonical": "quality", "dotted": "quality"}, refs)
	})

	t.Run("rejects missing eval", func(t *testing.T) {
		_, err := resolveEvalMetricReferences(map[string]*workflow.ExperimentConfig{
			"test": {Metric: "eval:missing"},
		}, evalsCfg)
		require.EqualError(t, err, `experiments.test.metric: references unknown eval "missing"`)
	})

	t.Run("rejects reference when no evals declared", func(t *testing.T) {
		_, err := resolveEvalMetricReferences(map[string]*workflow.ExperimentConfig{
			"test": {Metric: "eval:quality"},
		}, evals.Config{})
		require.EqualError(t, err, `experiments.test.metric: references eval "quality" but no evals are declared`)
	})

	t.Run("rejects malformed reference", func(t *testing.T) {
		_, err := resolveEvalMetricReferences(map[string]*workflow.ExperimentConfig{
			"test": {Metric: "eval:"},
		}, evalsCfg)
		require.EqualError(t, err, "experiments.test.metric: expected eval reference format eval:<question_id> or evals.<question_id>")
	})

	t.Run("ignores non-eval metrics", func(t *testing.T) {
		refs, err := resolveEvalMetricReferences(map[string]*workflow.ExperimentConfig{
			"test": {Metric: "aic"},
		}, evalsCfg)
		require.NoError(t, err)
		assert.Empty(t, refs)
	})
}

func TestBuildEvalMetricObservationSetsJoinsAssignments(t *testing.T) {
	t.Parallel()
	experiments := []ExperimentVariantStats{{
		Name:     "prompt",
		Variants: map[string]int{"control": 3, "candidate": 3},
		Total:    6,
	}}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"prompt": "control"}},
		{RunID: "2", Assignments: map[string]string{"prompt": "candidate"}},
		{RunID: "3", Assignments: map[string]string{"prompt": "candidate"}},
		{RunID: "2", Assignments: map[string]string{"prompt": "candidate"}},
		{RunID: "4", Assignments: map[string]string{"prompt": "control"}},
	}
	evalRecords := []evalResultRecord{
		{ID: "quality", Answer: "YES", RunID: "1"},
		{ID: "quality", Answer: "NO", RunID: "2"},
		{ID: "quality", Answer: "MAYBE", RunID: "4"},
	}

	sets := buildEvalMetricObservationSets(
		experiments,
		runs,
		map[string]string{"prompt": "quality"},
		evalRecords,
	)
	set := sets["prompt"]
	require.NotNil(t, set)
	require.Len(t, set.ByVariant["control"], 1)
	assert.Equal(t, "1", set.ByVariant["control"][0].RunID)
	assert.InDelta(t, 1.0, set.ByVariant["control"][0].Value, 0.0001)
	assert.True(t, set.ByVariant["control"][0].Binary)
	require.Len(t, set.ByVariant["candidate"], 1)
	assert.Equal(t, "2", set.ByVariant["candidate"][0].RunID)
	assert.InDelta(t, 0.0, set.ByVariant["candidate"][0].Value, 0.0001)

	controlExclusions := exclusionsByReason(set.Exclusions["control"])
	assert.Equal(t, 1, controlExclusions[exclusionInvalidValue].Count)
	assert.Equal(t, []string{"4"}, controlExclusions[exclusionInvalidValue].RunIDs)

	candidateExclusions := exclusionsByReason(set.Exclusions["candidate"])
	assert.Equal(t, 1, candidateExclusions[exclusionEvalRecordUnavailable].Count)
	assert.Equal(t, []string{"3"}, candidateExclusions[exclusionEvalRecordUnavailable].RunIDs)
	assert.Equal(t, 1, candidateExclusions[exclusionDuplicateAssignment].Count)
	assert.Equal(t, []string{"2"}, candidateExclusions[exclusionDuplicateAssignment].RunIDs)
}

func TestBuildEvalMetricObservationSetsMissingRecord(t *testing.T) {
	t.Parallel()
	experiments := []ExperimentVariantStats{{
		Name:     "prompt",
		Variants: map[string]int{"control": 1},
		Total:    1,
	}}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"prompt": "control"}},
	}

	sets := buildEvalMetricObservationSets(
		experiments,
		runs,
		map[string]string{"prompt": "quality"},
		nil,
	)
	set := sets["prompt"]
	require.NotNil(t, set)
	assert.Empty(t, set.ByVariant["control"])
	controlExclusions := exclusionsByReason(set.Exclusions["control"])
	assert.Equal(t, 1, controlExclusions[exclusionEvalRecordUnavailable].Count)
}

func TestMetricObservationSetsIgnoreGatedAssignments(t *testing.T) {
	t.Parallel()
	experiments := []ExperimentVariantStats{{
		Name:     "prompt",
		Variants: map[string]int{"control": 1, "candidate": 0},
		Total:    1,
	}}
	runs := []ExperimentRunRecord{
		{RunID: "1", Timestamp: "2026-01-01T00:00:00Z", Assignments: map[string]string{"prompt": "control"}, ActiveAssignments: map[string]string{}},
		{RunID: "2", Timestamp: "2026-01-02T00:00:00Z", Assignments: map[string]string{"prompt": "control"}, ActiveAssignments: map[string]string{"prompt": "control"}},
	}
	refs := map[string]string{"prompt": "quality"}

	// With no run data, every counted run is reported as an exclusion naming its run ID.
	sets := map[string]*graderMetricObservationSet{
		"eval":    buildEvalMetricObservationSets(experiments, runs, refs, nil)["prompt"],
		"grader":  buildGraderMetricObservationSets(experiments, runs, refs, nil, nil)["prompt"],
		"outcome": buildOutcomeMetricObservationSets(experiments, runs, map[string]string{"prompt": "accepted"}, nil, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), nil)["prompt"],
	}
	for kind, set := range sets {
		require.NotNil(t, set, kind)
		var runIDs []string
		for _, exclusion := range set.Exclusions["control"] {
			runIDs = append(runIDs, exclusion.RunIDs...)
		}
		assert.Equal(t, []string{"2"}, runIDs, "%s observations should skip the gated run", kind)
	}
}

func TestParseEvalAnswerValue(t *testing.T) {
	t.Parallel()
	value, ok := parseEvalAnswerValue("yes")
	assert.True(t, ok)
	assert.InDelta(t, 1.0, value, 0.0001)

	value, ok = parseEvalAnswerValue(" No ")
	assert.True(t, ok)
	assert.InDelta(t, 0.0, value, 0.0001)

	_, ok = parseEvalAnswerValue("UNKNOWN")
	assert.False(t, ok)
}

// A run whose evals judge was not evaluated publishes no answer rows, so it follows the
// missing-eval exclusion path instead of the genuine-UNKNOWN invalid-value path and never
// enters answer totals.
func TestNotEvaluatedEvalsRunExcludedAsMissingRecord(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../actions/setup/js/fixtures/evals/state-claudecodeuserdocsreview.jsonl")
	require.NoError(t, err)
	// Successful judge rows from the state branch plus a synthetic genuine UNKNOWN judgment.
	data = append(data, []byte(`{"id":"docs_reviewed","question":"Did the agent review the project documentation from the perspective of a Claude Code user?","answer":"UNKNOWN","model":"evals","timestamp":"2026-10-30T09:00:00.000Z","runid":"41100000001"}`+"\n")...)
	records, err := parseEvalResultRecords(data)
	require.NoError(t, err)

	summary := summarizeMetricEvalResults(records)
	assert.Equal(t, MetricEvalResults{Total: 4, Yes: 3, Unknown: 1, LatestAnswer: "UNKNOWN", LatestRunID: "41100000001"}, summary["docs_reviewed"], "the not-evaluated run must not enter answer totals")

	experiments := []ExperimentVariantStats{{
		Name:     "prompt",
		Variants: map[string]int{"control": 3, "candidate": 2},
		Total:    5,
	}}
	runs := []ExperimentRunRecord{
		{RunID: "40873948419", Assignments: map[string]string{"prompt": "control"}},
		{RunID: "40955414354", Assignments: map[string]string{"prompt": "control"}},
		{RunID: "40977340064", Assignments: map[string]string{"prompt": "candidate"}},
		{RunID: "41055931291", Assignments: map[string]string{"prompt": "control"}},
		{RunID: "41100000001", Assignments: map[string]string{"prompt": "candidate"}},
	}
	set := buildEvalMetricObservationSets(experiments, runs, map[string]string{"prompt": "docs_reviewed"}, records)["prompt"]
	require.NotNil(t, set)
	assert.Len(t, set.ByVariant["control"], 2)
	assert.Len(t, set.ByVariant["candidate"], 1)

	controlExclusions := exclusionsByReason(set.Exclusions["control"])
	assert.Equal(t, []string{"40955414354"}, controlExclusions[exclusionEvalRecordUnavailable].RunIDs)
	assert.Zero(t, controlExclusions[exclusionInvalidValue].Count)
	candidateExclusions := exclusionsByReason(set.Exclusions["candidate"])
	assert.Equal(t, []string{"41100000001"}, candidateExclusions[exclusionInvalidValue].RunIDs, "a genuine UNKNOWN judgment keeps the invalid-value path")
}

func TestParseEvalResultRecordsReturnsScannerErrors(t *testing.T) {
	data := []byte(strings.Repeat("x", 64*1024+1))
	_, err := parseEvalResultRecords(data)
	require.ErrorContains(t, err, "failed to scan eval result records")
}
