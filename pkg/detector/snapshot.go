package detector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

type snapshot struct {
	Version string  `json:"version"`
	Config  Config  `json:"config"`
	State   *Result `json:"state"`
}

const snapshotVersion = "threshold/v1"

func (t *Threshold) Snapshot() ([]byte, error) {
	r := t.Evaluate()
	return json.Marshal(snapshot{snapshotVersion, t.config, &r})
}

func (t *Threshold) Restore(data []byte) error {
	if !json.Valid(data) {
		return errors.New("invalid detector snapshot JSON")
	}
	var s snapshot
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return fmt.Errorf("decode detector snapshot: %w", err)
	}
	if s.Version != snapshotVersion || s.State == nil {
		return errors.New("incompatible detector snapshot version or missing state")
	}
	candidate, err := NewThreshold(s.Config)
	if err != nil {
		return fmt.Errorf("invalid snapshot config: %w", err)
	}
	// Threshold is a pointer to distinguish an omitted limit from zero.
	a, b := t.config, candidate.config
	if a.Threshold != nil && b.Threshold != nil && *a.Threshold == *b.Threshold {
		a.Threshold = b.Threshold
	}
	if a != b {
		return errors.New("detector snapshot configuration mismatch")
	}
	r := s.State
	if r.Missing > maxCount || (a.Missing == "error" && r.Missing != 0) ||
		r.BaselineSamples > a.BaselineSize || (r.Samples > 0 && r.BaselineSamples != a.BaselineSize) {
		return errors.New("inconsistent detector snapshot counts")
	}
	read := func(n uint64, mean *float64) (population, error) {
		if n == 0 && mean == nil {
			return population{}, nil
		}
		if n == 0 || n > maxCount || mean == nil || !finite(*mean) ||
			(a.Mode == "hoeffding" && (*mean < a.Lower || *mean > a.Upper)) {
			return population{}, errors.New("inconsistent detector snapshot mean or count")
		}
		return population{n, *mean}, nil
	}
	if candidate.baseline, err = read(r.BaselineSamples, r.BaselineMean); err != nil {
		return err
	}
	if candidate.current, err = read(r.Samples, r.Mean); err != nil {
		return err
	}
	candidate.missing = r.Missing
	if candidate.Evaluate().Status != r.Status {
		return errors.New("inconsistent detector snapshot status")
	}
	*t = *candidate
	return nil
}
