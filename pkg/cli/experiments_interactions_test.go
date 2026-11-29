//go:build !integration

package cli

import (
	"fmt"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnalyzeExperimentInteraction(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"style":    {Variants: []string{"concise", "detailed"}, MinSamples: 2},
		"planning": {Variants: []string{"shallow", "deep"}, MinSamples: 3},
	}
	cellCounts := map[string]experimentInteractionCounts{
		interactionCellKey("concise", "shallow"):  {Assignments: 2, ObservationsA: 2, ObservationsB: 2},
		interactionCellKey("concise", "deep"):     {Assignments: 1, ObservationsA: 1, ObservationsB: 1},
		interactionCellKey("detailed", "shallow"): {Assignments: 1, ObservationsA: 1, ObservationsB: 1},
		interactionCellKey("detailed", "deep"):    {Assignments: 1, ObservationsA: 1, ObservationsB: 1},
	}

	got := analyzeExperimentInteraction("style", "planning", configs, cellCounts)

	require.Len(t, got.Cells, 4)
	assert.Equal(t, 3, got.MinSamples)
	assert.Equal(t, []ExperimentInteractionCell{
		{VariantA: "concise", VariantB: "shallow", Count: 2, Sparse: true, UsablePrimaryObservationsA: 2, UsablePrimaryObservationsB: 2, PrimarySparseA: true, PrimarySparseB: true},
		{VariantA: "concise", VariantB: "deep", Count: 1, Sparse: true, UsablePrimaryObservationsA: 1, UsablePrimaryObservationsB: 1, PrimarySparseA: true, PrimarySparseB: true},
		{VariantA: "detailed", VariantB: "shallow", Count: 1, Sparse: true, UsablePrimaryObservationsA: 1, UsablePrimaryObservationsB: 1, PrimarySparseA: true, PrimarySparseB: true},
		{VariantA: "detailed", VariantB: "deep", Count: 1, Sparse: true, UsablePrimaryObservationsA: 1, UsablePrimaryObservationsB: 1, PrimarySparseA: true, PrimarySparseB: true},
	}, got.Cells)
	assert.Equal(t, interactionRiskSparseCell, got.RiskStatus)
	require.NotNil(t, got.InteractionPValue)
	assert.Greater(t, *got.InteractionPValue, 0.0)
	assert.Less(t, *got.InteractionPValue, 1.0)
}

func TestFactorialAssignmentPValueUsesChiSquareSurvival(t *testing.T) {
	pValue := factorialAssignmentIndependencePValue(
		[]string{"A", "B"},
		[]string{"X", "Y"},
		map[string]int{
			interactionCellKey("A", "X"): 127,
			interactionCellKey("A", "Y"): 127,
			interactionCellKey("B", "X"): 127,
			interactionCellKey("B", "Y"): 128,
		},
	)

	require.NotNil(t, pValue)
	assert.InDelta(t, 0.965, *pValue, 0.002)
}

func TestApplyExperimentInteractionsPublishesCoreSignals(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"style":    {Variants: []string{"concise", "detailed"}, MinSamples: 1},
		"planning": {Variants: []string{"shallow", "deep"}, MinSamples: 1},
	}
	analyses := []ExperimentAnalysis{{ExperimentName: "style"}, {ExperimentName: "planning"}}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"style": "concise", "planning": "shallow"}},
		{RunID: "2", Assignments: map[string]string{"style": "concise", "planning": "deep"}},
		{RunID: "3", Assignments: map[string]string{"style": "detailed", "planning": "shallow"}},
		{RunID: "4", Assignments: map[string]string{"style": "detailed", "planning": "deep"}},
	}

	analyses[0].Variants = []VariantAnalysis{
		{Name: "concise", Observations: interactionTestObservations("1", "2")},
		{Name: "detailed", Observations: interactionTestObservations("3", "4")},
	}
	analyses[1].Variants = []VariantAnalysis{
		{Name: "deep", Observations: interactionTestObservations("2", "4")},
		{Name: "shallow", Observations: interactionTestObservations("1", "3")},
	}

	applyExperimentInteractions(analyses, configs, runs, nil)

	for _, analysis := range analyses {
		require.Len(t, analysis.Interactions, 1)
		assert.Equal(t, interactionRiskBounded, analysis.InteractionRiskStatus)
		require.NotNil(t, analysis.Interactions[0].InteractionPValue)
		assert.InDelta(t, 1.0, *analysis.Interactions[0].InteractionPValue, 1e-12)
	}

}

func TestApplyExperimentInteractionsRequiresUsablePrimaryObservationsPerCell(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"style":    {Variants: []string{"concise", "detailed"}, MinSamples: 1},
		"planning": {Variants: []string{"shallow", "deep"}, MinSamples: 1},
	}
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"style": "concise", "planning": "shallow"}},
		{RunID: "2", Assignments: map[string]string{"style": "concise", "planning": "deep"}},
		{RunID: "3", Assignments: map[string]string{"style": "detailed", "planning": "shallow"}},
		{RunID: "4", Assignments: map[string]string{"style": "detailed", "planning": "deep"}},
	}
	analyses := []ExperimentAnalysis{
		{
			ExperimentName: "style",
			Variants: []VariantAnalysis{
				{Name: "concise"},
				{Name: "detailed", Observations: interactionTestObservations("1", "4")},
			},
		},
		{
			ExperimentName: "planning",
			Variants: []VariantAnalysis{
				{Name: "shallow", Observations: interactionTestObservations("1")},
				{Name: "deep", Observations: interactionTestObservations("4")},
			},
		},
	}

	applyExperimentInteractions(analyses, configs, runs, nil)

	for _, analysis := range analyses {
		assert.Equal(t, interactionRiskSparseCell, analysis.InteractionRiskStatus)
		assert.Equal(t, interactionRiskSparseCell, analysis.Interactions[0].RiskStatus)
		assert.Equal(t, 0, analysis.Interactions[0].Cells[1].UsablePrimaryObservationsA)
	}
	assert.Equal(t, 0, analyses[0].Interactions[0].Cells[0].UsablePrimaryObservationsB,
		"an observation attached to a different variant must not cover this assignment cell")
	assert.Equal(t, 1, analyses[0].Interactions[0].Cells[0].UsablePrimaryObservationsA)
}

func TestApplyExperimentInteractionsOmitsPairsWithoutJointlyActiveRuns(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"early": {Variants: []string{"control", "candidate"}, MinSamples: 1, StartDate: "2026-01-01", EndDate: "2026-01-02"},
		"late":  {Variants: []string{"control", "candidate"}, MinSamples: 1, StartDate: "2026-01-03", EndDate: "2026-01-04"},
	}
	runs := []ExperimentRunRecord{
		{RunID: "1", Timestamp: "2026-01-01T10:00:00Z", Assignments: map[string]string{"early": "control", "late": "control"}},
		{RunID: "2", Timestamp: "2026-01-04T10:00:00Z", Assignments: map[string]string{"early": "control", "late": "candidate"}},
	}
	analyses := []ExperimentAnalysis{{ExperimentName: "early"}, {ExperimentName: "late"}}

	applyExperimentInteractions(analyses, configs, runs, nil)

	assert.Empty(t, analyses[0].Interactions)
	assert.Empty(t, analyses[1].Interactions)
	assert.Empty(t, analyses[0].InteractionRiskStatus)
	assert.Empty(t, analyses[1].InteractionRiskStatus)
}

func TestApplyExperimentInteractionsUsesCompactedBaselineCounts(t *testing.T) {
	configs := map[string]*workflow.ExperimentConfig{
		"style":    {Variants: []string{"concise", "detailed"}, MinSamples: 2},
		"planning": {Variants: []string{"shallow", "deep"}, MinSamples: 2},
	}
	analyses := []ExperimentAnalysis{{ExperimentName: "style"}, {ExperimentName: "planning"}}
	baselineCounts := []ExperimentInteractionCount{
		{Date: "2026-01-01", ExperimentA: "planning", ExperimentB: "style", VariantA: "shallow", VariantB: "concise", Count: 2},
	}

	applyExperimentInteractions(analyses, configs, nil, baselineCounts)

	require.Len(t, analyses[0].Interactions, 1)
	cell := analyses[0].Interactions[0].Cells[0]
	assert.Equal(t, 2, cell.Count)
	assert.False(t, cell.Sparse)
	assert.Equal(t, 0, analyses[0].Interactions[0].Cells[1].Count)
	assert.True(t, analyses[0].Interactions[0].Cells[1].Sparse, "undeclared historical cells remain zero-count and sparse")
	assert.Equal(t, interactionRiskSparseCell, analyses[0].InteractionRiskStatus,
		"compacted assignment counts do not fabricate usable outcome observations")
}

func TestApplyExperimentInteractionsStopsAtCellBudget(t *testing.T) {
	variantsA := make([]string, 101)
	variantsB := make([]string, 101)
	for i := range variantsA {
		variantsA[i] = fmt.Sprintf("a-%d", i)
		variantsB[i] = fmt.Sprintf("b-%d", i)
	}
	configs := map[string]*workflow.ExperimentConfig{
		"first":  {Variants: variantsA, MinSamples: 1},
		"second": {Variants: variantsB, MinSamples: 1},
	}
	analyses := []ExperimentAnalysis{{ExperimentName: "first"}, {ExperimentName: "second"}}
	runs := []ExperimentRunRecord{{
		RunID: "1", Assignments: map[string]string{"first": variantsA[0], "second": variantsB[0]},
	}}

	applyExperimentInteractions(analyses, configs, runs, nil)

	for _, analysis := range analyses {
		assert.Equal(t, interactionRiskUnavailable, analysis.InteractionRiskStatus)
		assert.Equal(t, ExperimentDecisionExtend, analysis.Decision)
		assert.NotEqual(t, ExperimentDecisionPromote, analysis.Decision)
	}
}

func interactionTestObservations(runIDs ...string) []GraderMetricObservation {
	observations := make([]GraderMetricObservation, 0, len(runIDs))
	for _, runID := range runIDs {
		observations = append(observations, GraderMetricObservation{RunID: runID})
	}
	return observations
}

func TestDecideExperimentHoldsPromotionForSparseInteractionCells(t *testing.T) {
	pValue := 0.01
	analysis := readyDecisionTestAnalysis("max", 0.2, &pValue, nil, 0.05, nil)
	analysis.Interactions = []ExperimentInteraction{{
		ExperimentA: "prompt_v2",
		ExperimentB: "planning",
		RiskStatus:  interactionRiskSparseCell,
		Cells:       []ExperimentInteractionCell{{PrimarySparseA: true}},
	}}

	got := DecideExperiment(analysis)

	assert.Equal(t, ExperimentDecisionExtend, got.Decision)
	assert.Equal(t, ExperimentDecisionReasonInteractionUnderpowered, got.ReasonCode)
	assert.Equal(t, interactionRiskSparseCell, got.InteractionRiskStatus)
}
