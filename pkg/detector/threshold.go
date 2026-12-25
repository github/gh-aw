package detector

import (
	"errors"
	"fmt"
	"math"

	"github.com/github/gh-aw/pkg/logger"
)

var thresholdLog = logger.New("detector:threshold")

type Mode string
type Direction string

const (
	Absolute   Mode = "absolute"
	Relative   Mode = "relative"
	Confidence Mode = "confidence"

	Above Direction = "above"
	Below Direction = "below"

	// Counts stay exact in the binary64 arithmetic used by the wire contract.
	maxCount = 1<<53 - 1
)

type Bounds struct {
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// ThresholdConfig describes a one-sided threshold on the current cohort mean.
// In confidence mode, Threshold is the minimum effect in the original unit.
type ThresholdConfig struct {
	Mode       Mode      `json:"mode"`
	Direction  Direction `json:"direction"`
	Threshold  float64   `json:"threshold"`
	MinSamples uint64    `json:"min_samples"`
	Bounds     *Bounds   `json:"bounds,omitempty"`
	Alpha      float64   `json:"alpha,omitempty"`
}

type CohortSummary struct {
	Count   uint64   `json:"count"`
	Missing uint64   `json:"missing"`
	Mean    *float64 `json:"mean"`
}

type ThresholdEvidence struct {
	Current    CohortSummary `json:"current"`
	Baseline   CohortSummary `json:"baseline"`
	Score      *float64      `json:"score"`
	LowerBound *float64      `json:"lower_bound,omitempty"`
	Reason     string        `json:"reason,omitempty"`
}

type moments struct {
	Count   uint64  `json:"count"`
	Missing uint64  `json:"missing"`
	Mean    float64 `json:"mean"`
}

type Threshold struct {
	config   ThresholdConfig
	baseline moments
	current  moments
}

var _ Mergeable = (*Threshold)(nil)

func NewThreshold(cfg ThresholdConfig) (*Threshold, error) {
	if cfg.Direction != Above && cfg.Direction != Below {
		return nil, errors.New("direction must be above or below")
	}
	if cfg.MinSamples == 0 || cfg.MinSamples > maxCount || !finite(cfg.Threshold) {
		return nil, errors.New("min_samples must be in [1, 2^53-1] and threshold must be finite")
	}
	switch cfg.Mode {
	case Absolute, Relative:
		if cfg.Bounds != nil || cfg.Alpha != 0 {
			return nil, errors.New("bounds and alpha require confidence mode")
		}
		if cfg.Mode == Relative && cfg.Threshold < 0 {
			return nil, errors.New("relative threshold must be nonnegative")
		}
	case Confidence:
		if cfg.Threshold < 0 || !(cfg.Alpha > 0 && cfg.Alpha < 1) || cfg.Bounds == nil {
			return nil, errors.New("confidence mode requires a nonnegative threshold, alpha in (0,1), and bounds")
		}
		bounds := *cfg.Bounds
		if !finite(bounds.Upper-bounds.Lower) || bounds.Upper <= bounds.Lower {
			return nil, errors.New("bounds must have positive finite width")
		}
		cfg.Bounds = &bounds
	default:
		return nil, fmt.Errorf("unsupported threshold mode %q", cfg.Mode)
	}
	thresholdLog.Printf("Created threshold: mode=%s, direction=%s, threshold=%g, minSamples=%d", cfg.Mode, cfg.Direction, cfg.Threshold, cfg.MinSamples)
	return &Threshold{config: cfg}, nil
}

func (t *Threshold) Observe(obs Observation) error {
	var m *moments
	switch {
	case obs.Cohort == Current:
		m = &t.current
	case obs.Cohort == Baseline && t.config.Mode != Absolute:
		m = &t.baseline
	default:
		thresholdLog.Printf("Rejected observation: invalid cohort=%s, mode=%s", obs.Cohort, t.config.Mode)
		return fmt.Errorf("invalid cohort %q for %s mode", obs.Cohort, t.config.Mode)
	}
	if m.Count+m.Missing == maxCount {
		thresholdLog.Printf("Rejected observation: cohort=%s reached limit of %d", obs.Cohort, maxCount)
		return errors.New("cohort observation limit exceeded")
	}
	if obs.Value == nil {
		m.Missing++
		return nil
	}
	x := *obs.Value
	if !t.accepts(x) {
		thresholdLog.Printf("Rejected observation: cohort=%s, value=%g is non-finite or outside bounds", obs.Cohort, x)
		return errors.New("observation must be finite and within configured bounds")
	}
	m.Count++
	if m.Count == 1 {
		m.Mean = x
	} else {
		m.Mean = combineMean(m.Mean, x, 1/float64(m.Count))
	}
	return nil
}

func (t *Threshold) accepts(x float64) bool {
	b := t.config.Bounds
	return finite(x) && (b == nil || x >= b.Lower && x <= b.Upper)
}

func finite(x float64) bool { return !math.IsInf(x, 0) && !math.IsNaN(x) }

func combineMean(a, b, weightB float64) float64 {
	// The usual centered update can overflow for finite means of opposite signs.
	if math.Signbit(a) != math.Signbit(b) {
		return (1-weightB)*a + weightB*b
	}
	return min(max(a, b), max(min(a, b), a+(b-a)*weightB))
}

func (m moments) summary() CohortSummary {
	s := CohortSummary{Count: m.Count, Missing: m.Missing}
	if m.Count > 0 {
		s.Mean = &m.Mean
	}
	return s
}

func (t *Threshold) Evaluate() Evaluation {
	cfg := t.config
	e := ThresholdEvidence{Current: t.current.summary(), Baseline: t.baseline.summary()}
	if t.current.Count < cfg.MinSamples || (cfg.Mode != Absolute && t.baseline.Count < cfg.MinSamples) {
		e.Reason = "minimum_samples"
		return Evaluation{Status: Insufficient, Evidence: e}
	}
	if cfg.Mode == Relative && t.baseline.Mean == 0 {
		e.Reason = "zero_baseline"
		return Evaluation{Status: Insufficient, Evidence: e}
	}
	score := t.current.Mean
	if cfg.Mode != Absolute {
		score -= t.baseline.Mean
		if cfg.Mode == Relative {
			scale := math.Abs(t.baseline.Mean)
			if !finite(score) {
				score = t.current.Mean/scale - t.baseline.Mean/scale
			} else {
				score /= scale
			}
		}
		if cfg.Direction == Below {
			score = -score
		}
	}
	if !finite(score) {
		thresholdLog.Printf("Evaluate: score not representable, mode=%s", cfg.Mode)
		e.Reason = "unrepresentable_score"
		return Evaluation{Status: Insufficient, Evidence: e}
	}
	e.Score = &score
	status := Clear
	switch cfg.Mode {
	case Confidence:
		// Each cohort spends alpha/2 across all sample sizes. Cap the
		// radius at the range, which is a deterministic bound.
		width := cfg.Bounds.Upper - cfg.Bounds.Lower
		radius := func(count uint64) float64 {
			n := float64(count)
			return math.Min(1, math.Sqrt((math.Log(4)-math.Log(cfg.Alpha)+math.Log(n)+math.Log1p(n))/(2*n)))
		}
		remaining := score - width*radius(t.baseline.Count)
		lower := math.Max(-width, remaining-width*radius(t.current.Count))
		e.LowerBound = &lower
		if lower > cfg.Threshold {
			status = Detected
		}
	case Absolute:
		if (cfg.Direction == Above && score > cfg.Threshold) || (cfg.Direction == Below && score < cfg.Threshold) {
			status = Detected
		}
	case Relative:
		if score > cfg.Threshold {
			status = Detected
		}
	}
	thresholdLog.Printf("Evaluate: status=%s, mode=%s, score=%g, threshold=%g, currentCount=%d, baselineCount=%d",
		status, cfg.Mode, score, cfg.Threshold, t.current.Count, t.baseline.Count)
	return Evaluation{Status: status, Evidence: e}
}
