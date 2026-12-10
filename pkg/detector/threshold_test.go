package detector

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThresholdConformance(t *testing.T) {
	t.Parallel()
	var fixtures struct {
		Version int
		Cases   []struct {
			Name         string
			Config       ThresholdConfig
			Observations []struct {
				Observation
				Repeat int
			}
			Expected struct {
				Status   Status
				Evidence ThresholdEvidence
			}
			Snapshot json.RawMessage
		}
	}
	raw, err := os.ReadFile("../../specs/graders/threshold-detector-v1.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &fixtures))
	require.Equal(t, 1, fixtures.Version)
	require.NotEmpty(t, fixtures.Cases)
	for _, fixture := range fixtures.Cases {
		t.Run(fixture.Name, func(t *testing.T) {
			t.Parallel()
			d, err := NewThreshold(fixture.Config)
			require.NoError(t, err)
			for _, segment := range fixture.Observations {
				for range max(segment.Repeat, 1) {
					require.NoError(t, d.Observe(segment.Observation))
				}
			}
			got := d.Evaluate()
			assert.Equal(t, fixture.Expected.Status, got.Status)
			e := got.Evidence.(ThresholdEvidence)
			want := fixture.Expected.Evidence
			if want.LowerBound != nil {
				require.NotNil(t, e.LowerBound)
				assert.InDelta(t, *want.LowerBound, *e.LowerBound, 1e-12)
				e.LowerBound, want.LowerBound = nil, nil
			}
			assert.Equal(t, want, e)
			if fixture.Snapshot != nil {
				raw, err := d.Snapshot()
				require.NoError(t, err)
				assert.JSONEq(t, string(fixture.Snapshot), string(raw))
				restored, err := NewThreshold(fixture.Config)
				require.NoError(t, err)
				require.NoError(t, restored.Restore(fixture.Snapshot))
				assert.Equal(t, got, restored.Evaluate())
			}
		})
	}
}

func TestThresholdIncrementalBatchReplayAndMerge(t *testing.T) {
	t.Parallel()
	cfg := ThresholdConfig{Mode: Relative, Direction: Above, Threshold: 0.5, MinSamples: 20}
	newDetector := func() *Threshold {
		d, err := NewThreshold(cfg)
		require.NoError(t, err)
		return d
	}
	all, resumed, left, right := newDetector(), newDetector(), newDetector(), newDetector()
	rng := rand.New(rand.NewPCG(37, 97))
	counts, sums := map[Cohort]int{}, map[Cohort]float64{}
	for i := range 20000 {
		cohort := Baseline
		x := float64(rng.IntN(21))
		if i%2 == 1 {
			cohort = Current
			x += 10
		}
		obs := Observation{Cohort: cohort}
		if i%7 != 0 {
			obs.Value = &x
			counts[cohort]++
			sums[cohort] += x
		}
		require.NoError(t, all.Observe(obs))
		if i < 10000 {
			require.NoError(t, left.Observe(obs))
			if i == 9999 {
				state, err := all.Snapshot()
				require.NoError(t, err)
				require.NoError(t, resumed.Restore(state))
			}
		} else {
			require.NoError(t, right.Observe(obs))
			require.NoError(t, resumed.Observe(obs))
		}
	}
	state, err := all.Snapshot()
	require.NoError(t, err)
	resumedState, err := resumed.Snapshot()
	require.NoError(t, err)
	assert.Equal(t, state, resumedState)
	assert.Less(t, len(state), 512)
	rightState, err := right.Snapshot()
	require.NoError(t, err)
	require.NoError(t, left.Merge(rightState))
	for _, d := range []*Threshold{all, resumed, left} {
		result := d.Evaluate()
		assert.Equal(t, Detected, result.Status)
		e := result.Evidence.(ThresholdEvidence)
		baseMean := sums[Baseline] / float64(counts[Baseline])
		currentMean := sums[Current] / float64(counts[Current])
		assert.InDelta(t, baseMean, *e.Baseline.Mean, 1e-12)
		assert.InDelta(t, currentMean, *e.Current.Mean, 1e-12)
		assert.InDelta(t, (currentMean-baseMean)/baseMean, *e.Score, 1e-12)
		assert.Equal(t, uint64(10000-counts[Baseline]), e.Baseline.Missing)
		assert.Equal(t, uint64(10000-counts[Current]), e.Current.Missing)
	}
}

func TestThresholdStateRejectsIncompatibleOrInvalidInputs(t *testing.T) {
	t.Parallel()
	cfg := ThresholdConfig{Mode: Confidence, Direction: Above, MinSamples: 1, Alpha: 0.05, Bounds: &Bounds{0, 1}}
	d, err := NewThreshold(cfg)
	require.NoError(t, err)
	cfg.Bounds.Upper = 10
	x := 2.0
	require.Error(t, d.Observe(Observation{Current, &x}))
	require.Error(t, d.Observe(Observation{"bogus", nil}))
	before, err := d.Snapshot()
	require.NoError(t, err)
	other, err := NewThreshold(cfg)
	require.NoError(t, err)
	raw, err := other.Snapshot()
	require.NoError(t, err)
	require.ErrorContains(t, d.Merge(raw), "configuration")
	require.Error(t, d.Restore(append(slices.Clone(before), '{', '}')))
	for _, field := range []string{`"count":0`, `"missing":0`, `"mean":0`, `"threshold":0`, `"lower":0`} {
		withNull := bytes.Replace(before, []byte(field), []byte(field[:len(field)-1]+"null"), 1)
		require.Error(t, d.Restore(withNull), field)
	}
	unsupported := json.RawMessage(`{"version":2,"kind":"threshold"}`)
	require.ErrorContains(t, d.Restore(unsupported), "version")
	after, err := d.Snapshot()
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestThresholdSnapshotRequiresCohortMeanWithPositiveCount(t *testing.T) {
	t.Parallel()
	d, err := NewThreshold(ThresholdConfig{Mode: Confidence, Direction: Above, MinSamples: 1, Alpha: 0.05, Bounds: &Bounds{0, 1}})
	require.NoError(t, err)
	baseline, current := 0.25, 0.75
	require.NoError(t, d.Observe(Observation{Cohort: Baseline, Value: &baseline}))
	require.NoError(t, d.Observe(Observation{Cohort: Current, Value: &current}))
	snapshot, err := d.Snapshot()
	require.NoError(t, err)
	for _, invalid := range [][]byte{
		bytes.Replace(snapshot, []byte(`"mean":0.25`), []byte(`"mean":null`), 1),
		bytes.Replace(snapshot, []byte(`"mean":0.75`), []byte(`"mean":null`), 1),
		bytes.Replace(snapshot, []byte(`,"mean":0.25`), nil, 1),
		bytes.Replace(snapshot, []byte(`,"mean":0.75`), nil, 1),
	} {
		require.Error(t, d.Restore(invalid))
		require.Error(t, d.Merge(invalid))
	}
}

func TestThresholdExtremeFiniteMeans(t *testing.T) {
	t.Parallel()
	d, err := NewThreshold(ThresholdConfig{Mode: Relative, Direction: Above, Threshold: 1, MinSamples: 1})
	require.NoError(t, err)
	for _, obs := range []struct {
		c Cohort
		x float64
	}{{Baseline, -math.MaxFloat64}, {Current, math.MaxFloat64}} {
		require.NoError(t, d.Observe(Observation{obs.c, &obs.x}))
	}
	result := d.Evaluate()
	assert.Equal(t, Detected, result.Status)
	assert.InDelta(t, 2.0, *result.Evidence.(ThresholdEvidence).Score, 1e-15)
}
