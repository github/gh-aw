//go:build !integration

package cli

import (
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
	runs := []ExperimentRunRecord{
		{RunID: "1", Assignments: map[string]string{"style": "concise", "planning": "shallow"}},
		{RunID: "2", Assignments: map[string]string{"style": "concise", "planning": "shallow"}},
		{RunID: "3", Assignments: map[string]string{"style": "concise", "planning": "deep"}},
		{RunID: "4", Assignments: map[string]string{"style": "detailed", "planning": "shallow"}},
		{RunID: "5", Assignments: map[string]string{"style": "detailed", "planning": "deep"}},
		{RunID: "5", Assignments: map[string]string{"style": "detailed", "planning": "deep"}},
	}

	got := analyzeExperimentInteraction("style", "planning", configs, runs)

	require.Len(t, got.Cells, 4)
	assert.Equal(t, 3, got.MinSamples)
	assert.Equal(t, []ExperimentInteractionCell{
		{VariantA: "concise", VariantB: "shallow", Count: 2, Sparse: true},
		{VariantA: "concise", VariantB: "deep", Count: 1, Sparse: true},
		{VariantA: "detailed", VariantB: "shallow", Count: 1, Sparse: true},
		{VariantA: "detailed", VariantB: "deep", Count: 1, Sparse: true},
	}, got.Cells)
	assert.Equal(t, interactionRiskSparseCell, got.RiskStatus)
	require.NotNil(t, got.InteractionPValue)
	assert.Greater(t, *got.InteractionPValue, 0.0)
	assert.Less(t, *got.InteractionPValue, 1.0)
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

	applyExperimentInteractions(analyses, configs, runs)

	for _, analysis := range analyses {
		require.Len(t, analysis.Interactions, 1)
		assert.Equal(t, interactionRiskBounded, analysis.ExperimentDecisionResult.InteractionRiskStatus)
		require.NotNil(t, analysis.Interactions[0].InteractionPValue)
		assert.Equal(t, 1.0, *analysis.Interactions[0].InteractionPValue)
	}
}

func TestDecideExperimentHoldsPromotionForSparseInteractionCells(t *testing.T) {
	pValue := 0.01
	analysis := readyDecisionTestAnalysis("max", 0.2, &pValue, nil, 0.05, nil)
	analysis.Interactions = []ExperimentInteraction{{
		ExperimentA: "style",
		ExperimentB: "planning",
		RiskStatus:  interactionRiskSparseCell,
	}}

	got := DecideExperiment(analysis)

	assert.Equal(t, ExperimentDecisionExtend, got.Decision)
	assert.Equal(t, ExperimentDecisionReasonInteractionUnderpowered, got.ReasonCode)
	assert.Equal(t, interactionRiskSparseCell, got.InteractionRiskStatus)
}
