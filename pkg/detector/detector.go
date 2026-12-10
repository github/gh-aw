// Package detector evaluates ordered streams without retaining observations.
package detector

// Detector implementations must be deterministic, keep bounded state and
// reject incompatible snapshots without modifying the receiver. Evaluate is
// read-only. The caller owns ordering, deduplication and persistence.
type Detector[Observation, Evaluation any] interface {
	Observe(Observation) error
	Evaluate() Evaluation
	Snapshot() ([]byte, error)
	Restore([]byte) error
}

// Merger is an optional capability for algorithms that define how to combine
// disjoint partial states. Ordered baseline selection is not mergeable.
type Merger interface {
	Merge(snapshot []byte) error
}
