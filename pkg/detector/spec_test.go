//go:build !integration

package detector_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/detector"
)

// TestSpec_PublicAPI_ThresholdEvaluation exercises the comparisons and sample
// requirements described in the detector README.
func TestSpec_PublicAPI_ThresholdEvaluation(t *testing.T) {
	tests := []struct {
		name         string
		config       detector.ThresholdConfig
		baseline     []float64
		current      []float64
		missing      bool
		wantStatus   detector.Status
		wantScore    *float64
		wantCurrent  uint64
		wantBaseline uint64
	}{
		{name: "absolute requires current samples", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: 3, MinSamples: 2}, current: []float64{4}, missing: true, wantStatus: detector.Insufficient, wantCurrent: 1},
		{name: "absolute above equality is clear", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: 3, MinSamples: 2}, current: []float64{2, 4}, wantStatus: detector.Clear, wantCurrent: 2},
		{name: "absolute above threshold is detected", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: 3, MinSamples: 1}, current: []float64{4}, wantStatus: detector.Detected, wantCurrent: 1},
		{name: "absolute below threshold is detected", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Below, Threshold: 3, MinSamples: 1}, current: []float64{2}, wantStatus: detector.Detected, wantCurrent: 1},
		{name: "relative requires both cohorts", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0.5, MinSamples: 2}, baseline: []float64{2}, current: []float64{4, 4}, wantStatus: detector.Insufficient, wantCurrent: 2, wantBaseline: 1},
		{name: "relative equality is clear", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0.5, MinSamples: 1}, baseline: []float64{2}, current: []float64{3}, wantStatus: detector.Clear, wantScore: new(0.5), wantCurrent: 1, wantBaseline: 1},
		{name: "relative increase is detected", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0.5, MinSamples: 1}, baseline: []float64{2}, current: []float64{4}, wantStatus: detector.Detected, wantScore: new(1.0), wantCurrent: 1, wantBaseline: 1},
		{name: "relative decrease is detected", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Below, Threshold: 0.5, MinSamples: 1}, baseline: []float64{2}, current: []float64{0}, wantStatus: detector.Detected, wantScore: new(1.0), wantCurrent: 1, wantBaseline: 1},
		{name: "relative uses absolute baseline", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0.5, MinSamples: 1}, baseline: []float64{-2}, current: []float64{0}, wantStatus: detector.Detected, wantScore: new(1.0), wantCurrent: 1, wantBaseline: 1},
		{name: "relative zero baseline is insufficient", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0, MinSamples: 1}, baseline: []float64{0}, current: []float64{1}, wantStatus: detector.Insufficient, wantCurrent: 1, wantBaseline: 1},
		{name: "relative unrepresentable score is insufficient", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: 0, MinSamples: 1}, baseline: []float64{math.SmallestNonzeroFloat64}, current: []float64{1}, wantStatus: detector.Insufficient, wantCurrent: 1, wantBaseline: 1},
		{name: "confidence requires both cohorts", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: &detector.Bounds{Lower: 0, Upper: 1}, Alpha: 0.05}, current: []float64{1}, wantStatus: detector.Insufficient, wantCurrent: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			threshold, err := detector.NewThreshold(tt.config)
			require.NoError(t, err, "documented configuration should be accepted")
			for _, v := range tt.baseline {
				require.NoError(t, threshold.Observe(detector.Observation{Cohort: detector.Baseline, Value: new(v)}), "baseline observation should be accepted")
			}
			for _, v := range tt.current {
				require.NoError(t, threshold.Observe(detector.Observation{Cohort: detector.Current, Value: new(v)}), "current observation should be accepted")
			}
			if tt.missing {
				require.NoError(t, threshold.Observe(detector.Observation{Cohort: detector.Current}), "nil value should record a missing observation")
			}
			evaluation := threshold.Evaluate()
			assert.Equal(t, tt.wantStatus, evaluation.Status, "status should match documented comparison and sample rules")
			evidence := thresholdEvidence(t, evaluation)
			assert.Equal(t, tt.wantCurrent, evidence.Current.Count, "current count should include non-missing observations only")
			assert.Equal(t, tt.wantBaseline, evidence.Baseline.Count, "baseline count should include non-missing observations only")
			if tt.missing {
				assert.Equal(t, uint64(1), evidence.Current.Missing, "missing observation should be counted separately")
			}
			if tt.wantScore != nil {
				require.NotNil(t, evidence.Score, "score should be present when the comparison is evaluated")
				assert.InDelta(t, *tt.wantScore, *evidence.Score, 1e-12, "score should follow the documented comparison")
			}
		})
	}
}

// TestSpec_PublicAPI_NewThreshold validates the documented configuration bounds.
func TestSpec_PublicAPI_NewThreshold(t *testing.T) {
	validConfidence := detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, Threshold: 0, MinSamples: 1, Bounds: &detector.Bounds{Lower: 0, Upper: 1}, Alpha: 0.05}
	tests := []struct {
		name   string
		config detector.ThresholdConfig
		valid  bool
	}{
		{name: "valid absolute", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: -1, MinSamples: 1}, valid: true},
		{name: "valid confidence", config: validConfidence, valid: true},
		{name: "nonfinite threshold", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: math.Inf(1), MinSamples: 1}},
		{name: "zero minimum", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, MinSamples: 0}},
		{name: "minimum above exact integer limit", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, MinSamples: 1 << 53}},
		{name: "negative relative threshold", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, Threshold: -1, MinSamples: 1}},
		{name: "negative confidence threshold", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, Threshold: -1, MinSamples: 1, Bounds: validConfidence.Bounds, Alpha: 0.05}},
		{name: "confidence requires bounds", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Alpha: 0.05}},
		{name: "confidence requires positive width", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: &detector.Bounds{Lower: 1, Upper: 1}, Alpha: 0.05}},
		{name: "confidence requires finite width", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: &detector.Bounds{Lower: 0, Upper: math.Inf(1)}, Alpha: 0.05}},
		{name: "confidence alpha cannot be zero", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: validConfidence.Bounds, Alpha: 0}},
		{name: "confidence alpha cannot be one", config: detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: validConfidence.Bounds, Alpha: 1}},
		{name: "bounds require confidence mode", config: detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, MinSamples: 1, Bounds: validConfidence.Bounds}},
		{name: "alpha requires confidence mode", config: detector.ThresholdConfig{Mode: detector.Relative, Direction: detector.Above, MinSamples: 1, Alpha: 0.05}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := detector.NewThreshold(tt.config)
			if tt.valid {
				assert.NoError(t, err, "documented valid configuration should be accepted")
			} else {
				assert.Error(t, err, "configuration outside the documented bounds should be rejected")
			}
		})
	}
}

// TestSpec_PublicAPI_Observe verifies bounds, finite values, and failure
// atomicity using only the public snapshot and observation APIs.
func TestSpec_PublicAPI_Observe(t *testing.T) {
	config := detector.ThresholdConfig{Mode: detector.Confidence, Direction: detector.Above, MinSamples: 1, Bounds: &detector.Bounds{Lower: 0, Upper: 1}, Alpha: 0.05}
	threshold, err := detector.NewThreshold(config)
	require.NoError(t, err, "confidence configuration should be accepted")
	for _, v := range []float64{0, 1} {
		require.NoError(t, threshold.Observe(detector.Observation{Cohort: detector.Current, Value: new(v)}), "inclusive bounds should accept %v", v)
	}
	before, err := threshold.Snapshot()
	require.NoError(t, err, "snapshot should succeed")
	for _, v := range []float64{-1, 2, math.Inf(1), math.NaN()} {
		err := threshold.Observe(detector.Observation{Cohort: detector.Current, Value: new(v)})
		require.Error(t, err, "out-of-bounds or nonfinite observation %v should be rejected", v)
		after, err := threshold.Snapshot()
		require.NoError(t, err, "snapshot after rejected observation should succeed")
		assert.JSONEq(t, string(before), string(after), "rejected observation should not alter state")
	}

	absolute, err := detector.NewThreshold(detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, MinSamples: 1})
	require.NoError(t, err, "absolute configuration should be accepted")
	before, err = absolute.Snapshot()
	require.NoError(t, err, "snapshot should succeed")
	require.Error(t, absolute.Observe(detector.Observation{Cohort: detector.Baseline, Value: new(1.0)}), "absolute mode should reject baseline observations")
	after, err := absolute.Snapshot()
	require.NoError(t, err, "snapshot after rejected baseline should succeed")
	assert.JSONEq(t, string(before), string(after), "rejected baseline should not alter state")
}

// TestSpec_PublicAPI_SnapshotRestoreMerge verifies the documented state
// round-trip, shard merge, and failed-operation atomicity.
func TestSpec_PublicAPI_SnapshotRestoreMerge(t *testing.T) {
	config := detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: 2, MinSamples: 1}
	first, err := detector.NewThreshold(config)
	require.NoError(t, err, "first detector should be created")
	second, err := detector.NewThreshold(config)
	require.NoError(t, err, "second detector should be created")
	require.NoError(t, first.Observe(detector.Observation{Cohort: detector.Current, Value: new(1.0)}), "first shard observation should succeed")
	require.NoError(t, second.Observe(detector.Observation{Cohort: detector.Current, Value: new(5.0)}), "second shard observation should succeed")
	firstSnapshot, err := first.Snapshot()
	require.NoError(t, err, "first snapshot should succeed")
	secondSnapshot, err := second.Snapshot()
	require.NoError(t, err, "second snapshot should succeed")

	first.Evaluate()
	unchanged, err := first.Snapshot()
	require.NoError(t, err, "snapshot after evaluation should succeed")
	assert.JSONEq(t, string(firstSnapshot), string(unchanged), "evaluation and snapshot should not mutate state")

	require.NoError(t, first.Merge(secondSnapshot), "snapshot from a disjoint configured shard should merge")
	merged := first.Evaluate()
	assert.Equal(t, detector.Detected, merged.Status, "merged mean of 1 and 5 should exceed threshold 2")
	evidence := thresholdEvidence(t, merged)
	assert.Equal(t, uint64(2), evidence.Current.Count, "merge should combine shard counts")
	require.NotNil(t, evidence.Current.Mean, "merged observations should have a mean")
	assert.InDelta(t, 3, *evidence.Current.Mean, 1e-12, "merge should combine shard means")
	require.NoError(t, first.Restore(firstSnapshot), "restore should accept a matching snapshot")
	assert.Equal(t, detector.Clear, first.Evaluate().Status, "restore should replace the merged state")

	different, err := detector.NewThreshold(detector.ThresholdConfig{Mode: detector.Absolute, Direction: detector.Above, Threshold: 7, MinSamples: 1})
	require.NoError(t, err, "differently configured detector should be created")
	differentSnapshot, err := different.Snapshot()
	require.NoError(t, err, "different configuration snapshot should succeed")
	for _, tt := range []struct {
		name string
		raw  json.RawMessage
	}{
		{name: "malformed JSON", raw: json.RawMessage("{")},
		{name: "trailing data", raw: append(append(json.RawMessage(nil), firstSnapshot...), 'x')},
		{name: "snapshot over 4096 bytes", raw: append(append(json.RawMessage(nil), firstSnapshot...), strings.Repeat(" ", 4097)...)},
		{name: "different configuration", raw: differentSnapshot},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, operation := range []struct {
				name string
				run  func(json.RawMessage) error
			}{
				{name: "restore", run: first.Restore},
				{name: "merge", run: first.Merge},
			} {
				t.Run(operation.name, func(t *testing.T) {
					before, err := first.Snapshot()
					require.NoError(t, err, "snapshot before failed operation should succeed")
					require.Error(t, operation.run(tt.raw), "invalid snapshot should be rejected")
					after, err := first.Snapshot()
					require.NoError(t, err, "snapshot after failed operation should succeed")
					assert.JSONEq(t, string(before), string(after), "failed operation should not alter state")
				})
			}
		})
	}
}

func thresholdEvidence(t *testing.T, evaluation detector.Evaluation) detector.ThresholdEvidence {
	t.Helper()
	switch evidence := evaluation.Evidence.(type) {
	case detector.ThresholdEvidence:
		return evidence
	case *detector.ThresholdEvidence:
		require.NotNil(t, evidence, "threshold evaluation evidence should not be nil")
		return *evidence
	default:
		t.Fatalf("threshold evaluation should include threshold evidence, got %T", evaluation.Evidence)
		return detector.ThresholdEvidence{}
	}
}
