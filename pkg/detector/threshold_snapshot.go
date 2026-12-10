package detector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type thresholdSnapshot struct {
	Version  int             `json:"version"`
	Kind     string          `json:"kind"`
	Config   ThresholdConfig `json:"config"`
	Baseline *moments        `json:"baseline"`
	Current  *moments        `json:"current"`
}

func (m *moments) UnmarshalJSON(raw []byte) error {
	var wire struct {
		Count   *uint64  `json:"count"`
		Missing *uint64  `json:"missing"`
		Mean    *float64 `json:"mean"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if wire.Count == nil || wire.Missing == nil || wire.Mean == nil {
		return errors.New("threshold snapshot cohort requires count, missing, and mean")
	}
	*m = moments{Count: *wire.Count, Missing: *wire.Missing, Mean: *wire.Mean}
	return nil
}

func (t *Threshold) Snapshot() (json.RawMessage, error) {
	return json.Marshal(thresholdSnapshot{1, "threshold", t.config, &t.baseline, &t.current})
}

func (t *Threshold) Restore(raw json.RawMessage) error {
	state, err := t.decodeSnapshot(raw)
	if err != nil {
		return err
	}
	t.baseline, t.current = *state.Baseline, *state.Current
	return nil
}

func (t *Threshold) Merge(raw json.RawMessage) error {
	state, err := t.decodeSnapshot(raw)
	if err != nil {
		return err
	}
	baseline, err := mergeMoments(t.baseline, *state.Baseline)
	if err != nil {
		return err
	}
	current, err := mergeMoments(t.current, *state.Current)
	if err != nil {
		return err
	}
	t.baseline, t.current = baseline, current
	return nil
}

func (t *Threshold) decodeSnapshot(raw json.RawMessage) (thresholdSnapshot, error) {
	if len(raw) > 4096 {
		return thresholdSnapshot{}, errors.New("threshold snapshot exceeds 4096 bytes")
	}
	var state thresholdSnapshot
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return state, fmt.Errorf("decode threshold snapshot: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return state, errors.New("unexpected trailing threshold snapshot data")
	}
	if state.Version != 1 || state.Kind != "threshold" {
		return state, errors.New("unsupported threshold snapshot version or kind")
	}
	var required struct {
		Config struct {
			Threshold *float64 `json:"threshold"`
			Bounds    *struct {
				Lower *float64 `json:"lower"`
				Upper *float64 `json:"upper"`
			} `json:"bounds"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &required); err != nil {
		return state, err
	}
	bounds := required.Config.Bounds
	if required.Config.Threshold == nil || (bounds != nil && (bounds.Lower == nil || bounds.Upper == nil)) {
		return state, errors.New("threshold snapshot requires an explicit threshold and both configured bounds")
	}
	if !sameThresholdConfig(t.config, state.Config) {
		return state, errors.New("threshold snapshot configuration does not match")
	}
	if state.Baseline == nil || state.Current == nil || !t.validMoments(*state.Baseline) || !t.validMoments(*state.Current) ||
		(t.config.Mode == Absolute && *state.Baseline != (moments{})) {
		return state, errors.New("invalid threshold snapshot cohort state")
	}
	return state, nil
}

func sameThresholdConfig(a, b ThresholdConfig) bool {
	if (a.Bounds == nil) != (b.Bounds == nil) || (a.Bounds != nil && *a.Bounds != *b.Bounds) {
		return false
	}
	a.Bounds, b.Bounds = nil, nil
	return a == b
}

func (t *Threshold) validMoments(m moments) bool {
	if m.Count > maxCount || m.Missing > maxCount-m.Count {
		return false
	}
	if m.Count == 0 {
		return m.Mean == 0
	}
	return t.accepts(m.Mean)
}

func mergeMoments(a, b moments) (moments, error) {
	if a.Count+a.Missing+b.Count+b.Missing > maxCount {
		return moments{}, errors.New("merged cohort exceeds observation limit")
	}
	a.Missing += b.Missing
	if b.Count != 0 {
		if a.Count == 0 {
			a.Count, a.Mean = b.Count, b.Mean
			return a, nil
		}
		a.Count += b.Count
		a.Mean = combineMean(a.Mean, b.Mean, float64(b.Count)/float64(a.Count))
	}
	return a, nil
}
