// Package detector evaluates streams of numerical observations without depending
// on their source or on a storage backend.
package detector

import "encoding/json"

type Cohort string

const (
	Baseline Cohort = "baseline"
	Current  Cohort = "current"
)

// Observation belongs to one caller-selected cohort. A nil value is missing.
type Observation struct {
	Cohort Cohort   `json:"cohort"`
	Value  *float64 `json:"value"`
}

type Status string

const (
	Insufficient Status = "insufficient_data"
	Clear        Status = "not_detected"
	Detected     Status = "detected"
)

type Evaluation struct {
	Status   Status `json:"status"`
	Evidence any    `json:"evidence"`
}

// Detector is a single stream's state machine. Evaluate and Snapshot do not
// mutate it. Failed Observe and Restore calls leave its state unchanged.
type Detector interface {
	Observe(Observation) error
	Evaluate() Evaluation
	Snapshot() (json.RawMessage, error)
	Restore(json.RawMessage) error
}

// Mergeable optionally accepts a snapshot of a disjoint shard of the same
// configured stream. A failed merge leaves the receiver unchanged.
type Mergeable interface {
	Detector
	Merge(json.RawMessage) error
}
