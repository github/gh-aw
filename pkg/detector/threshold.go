package detector

import (
	"errors"
	"fmt"
	"math"
)

const maxCount = 1<<53 - 1 // Largest portable JSON safe integer.

type Config struct {
	Mode         string   `json:"mode"`
	Direction    string   `json:"direction"`
	MinSamples   uint64   `json:"minSamples"`
	BaselineSize uint64   `json:"baselineSize,omitempty"`
	Threshold    *float64 `json:"threshold,omitempty"`
	Lower        float64  `json:"lower,omitempty"`
	Upper        float64  `json:"upper,omitempty"`
	Alpha        float64  `json:"alpha,omitempty"`
	Missing      string   `json:"missing,omitempty"`
}

type Result struct {
	Status          string   `json:"status"`
	BaselineSamples uint64   `json:"baselineSamples"`
	Samples         uint64   `json:"samples"`
	Missing         uint64   `json:"missing"`
	BaselineMean    *float64 `json:"baselineMean"`
	Mean            *float64 `json:"mean"`
}

type population struct {
	Count uint64  `json:"count"`
	Mean  float64 `json:"mean"`
}

type Threshold struct {
	config   Config
	baseline population
	current  population
	missing  uint64
}

var _ Detector[*float64, Result] = (*Threshold)(nil)

func finite(x float64) bool { return !math.IsInf(x, 0) && !math.IsNaN(x) }

func NewThreshold(c Config) (*Threshold, error) {
	if c.Direction != "above" && c.Direction != "below" {
		return nil, errors.New("direction must be above or below")
	}
	if c.MinSamples == 0 || c.MinSamples > maxCount || c.BaselineSize > maxCount {
		return nil, errors.New("minSamples must be positive and sample sizes must be safe integers")
	}
	if c.Missing == "" {
		c.Missing = "skip"
	}
	if c.Missing != "skip" && c.Missing != "error" {
		return nil, errors.New("missing must be skip or error")
	}
	switch c.Mode {
	case "absolute", "relative":
		if c.Threshold == nil || !finite(*c.Threshold) {
			return nil, errors.New("a finite threshold is required")
		}
		if c.Lower != 0 || c.Upper != 0 || c.Alpha != 0 {
			return nil, errors.New("lower, upper and alpha only apply to hoeffding mode")
		}
		if c.Mode == "absolute" && c.BaselineSize != 0 {
			return nil, errors.New("absolute mode does not use a baseline")
		}
		if c.Mode == "relative" && (c.BaselineSize == 0 || *c.Threshold < 0) {
			return nil, errors.New("relative mode requires positive baselineSize and nonnegative threshold")
		}
		c.Threshold = new(*c.Threshold)
	case "hoeffding":
		if c.Threshold != nil || c.BaselineSize == 0 || !(c.Alpha > 0 && c.Alpha < 1) ||
			!(c.Upper > c.Lower) || !finite(c.Upper-c.Lower) {
			return nil, errors.New("hoeffding requires positive baselineSize, finite positive range (upper - lower), 0 < alpha < 1 and no threshold")
		}
	default:
		return nil, fmt.Errorf("unsupported threshold mode %q", c.Mode)
	}
	return &Threshold{config: c}, nil
}

func (t *Threshold) Observe(value *float64) error {
	if value == nil {
		if t.config.Missing == "error" {
			return errors.New("missing detector observation")
		}
		if t.missing == maxCount {
			return errors.New("missing count exceeds safe integer range")
		}
		t.missing++
		return nil
	}
	x := *value
	if !finite(x) || (t.config.Mode == "hoeffding" && (x < t.config.Lower || x > t.config.Upper)) {
		return errors.New("observation must be finite and within configured bounds")
	}
	p := &t.current
	if t.baseline.Count < t.config.BaselineSize {
		p = &t.baseline
	}
	if p.Count == maxCount {
		return errors.New("sample count exceeds safe integer range")
	}
	p.Count++
	n := float64(p.Count)
	delta := x - p.Mean
	if math.IsInf(delta, 0) {
		// Opposite signs: compute the same convex combination without overflow.
		p.Mean = p.Mean - p.Mean/n + x/n
	} else {
		p.Mean += delta / n
	}
	return nil
}

func (t *Threshold) Evaluate() Result {
	c, b, p := t.config, t.baseline, t.current
	r := Result{Status: "insufficient", Samples: p.Count, BaselineSamples: b.Count, Missing: t.missing}
	if b.Count > 0 {
		r.BaselineMean = &b.Mean
	}
	if p.Count > 0 {
		r.Mean = &p.Mean
	}
	if p.Count < c.MinSamples {
		return r
	}
	var difference, limit float64
	switch c.Mode {
	case "absolute":
		difference = p.Mean - *c.Threshold
	case "relative":
		if b.Mean == 0 {
			r.Status = "undefined-baseline"
			return r
		}
		delta := p.Mean - b.Mean
		difference = delta / math.Abs(b.Mean)
		if math.IsInf(delta, 0) {
			difference = p.Mean/math.Abs(b.Mean) - math.Copysign(1, b.Mean)
		}
		limit = *c.Threshold
	case "hoeffding":
		difference = (p.Mean - b.Mean) / (c.Upper - c.Lower)
		n := float64(p.Count)
		// Union bound over monitoring looks, including uncertainty in the
		// frozen reference mean. Work in log space to avoid alpha underflow.
		logRisk := math.Log(n) + math.Log1p(n) - math.Log(c.Alpha)
		limit = math.Sqrt(0.5 * (1/float64(b.Count) + 1/n) * logRisk)
	}
	if c.Direction == "below" {
		difference = -difference
	}
	r.Status = "clear"
	if difference > limit {
		r.Status = "detected"
	}
	return r
}
