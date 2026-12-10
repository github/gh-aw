//go:build !integration

package detector

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

func threshold(t *testing.T, c Config) *Threshold {
	t.Helper()
	d, err := NewThreshold(c)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func observe(t *testing.T, d *Threshold, x *float64) {
	t.Helper()
	if err := d.Observe(x); err != nil {
		t.Fatal(err)
	}
}

func checkpoint(t *testing.T, d *Threshold) []byte {
	t.Helper()
	data, err := d.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestThresholdConformance(t *testing.T) {
	data, err := os.ReadFile("testdata/threshold-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name         string
		Config       Config
		Observations []*float64
		Statuses     []string
		Final        Result
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			d := threshold(t, tc.Config)
			for i, x := range tc.Observations {
				observe(t, d, x)
				if got := d.Evaluate().Status; got != tc.Statuses[i] {
					t.Fatalf("observation %d: got %s, want %s", i, got, tc.Statuses[i])
				}
			}
			if !reflect.DeepEqual(d.Evaluate(), tc.Final) {
				t.Errorf("got %s, want %+v", checkpoint(t, d), tc.Final)
			}
			want := checkpoint(t, d)
			for cut := 0; cut <= len(tc.Observations); cut++ {
				before, after := threshold(t, tc.Config), threshold(t, tc.Config)
				for _, x := range tc.Observations[:cut] {
					observe(t, before, x)
				}
				if err := after.Restore(checkpoint(t, before)); err != nil {
					t.Fatal(err)
				}
				for _, x := range tc.Observations[cut:] {
					observe(t, after, x)
				}
				if !bytes.Equal(checkpoint(t, after), want) {
					t.Fatalf("replay differed after restoring at %d", cut)
				}
			}
		})
	}
}

func TestThresholdAgainstBatch(t *testing.T) {
	c := Config{Mode: "hoeffding", Direction: "below", BaselineSize: 200, MinSamples: 20, Lower: 0, Upper: 1, Alpha: 0.05}
	d := threshold(t, c)
	// Alternating success/failure followed by a sustained loss of successes.
	// The oracle uses batch totals and the direct exp-tail probability.
	var b, successes int
	for i := 0; i < 10000; i++ {
		x := i % 2
		if i >= 400 {
			x = 0
		}
		observe(t, d, new(float64(x)))
		if i < 200 {
			b += x
			continue
		}
		successes += x
		n := float64(i - 199)
		r := d.Evaluate()
		gap := float64(b)/200 - float64(successes)/n
		want := n >= 20 && gap > 0 && math.Exp(-2*gap*gap/(1.0/200+1/n)) < c.Alpha/(n*(n+1))
		if math.Abs(*r.Mean-float64(successes)/n) > 1e-13 || (r.Status == "detected") != want {
			t.Fatalf("incremental/batch disagreement at %d", i)
		}
		if i == 399 && r.Status != "clear" || i == 9999 && r.Status != "detected" {
			t.Fatalf("unexpected synthetic regression status at %d: %s", i, r.Status)
		}
	}
	if n := len(checkpoint(t, d)); n > 512 {
		t.Fatalf("retained more than fixed-size sufficient statistics: %d bytes", n)
	}
}

func TestThresholdRejectsInvalidStateAtomically(t *testing.T) {
	c := Config{Mode: "hoeffding", Direction: "above", MinSamples: 1, BaselineSize: 2, Upper: 1, Alpha: 0.1, Missing: "error"}
	d := threshold(t, c)
	observe(t, d, new(0.5))
	want := checkpoint(t, d)
	for _, invalid := range []*float64{nil, new(math.NaN()), new(math.Inf(1)), new(1.1)} {
		if err := d.Observe(invalid); err == nil {
			t.Fatal("accepted invalid observation")
		}
	}
	for _, pair := range [][2]string{
		{"threshold/v1", "threshold/v2"}, {`"above"`, `"below"`}, {`"baselineSamples":1`, `"baselineSamples":3`},
		{`"baselineMean":0.5`, `"baselineMean":null`}, {`"samples":0`, `"samples":1`},
		{`"insufficient"`, `"clear"`}, {`"missing":0`, `"missing":1`},
	} {
		corrupt := bytes.Replace(want, []byte(pair[0]), []byte(pair[1]), 1)
		if err := d.Restore(corrupt); err == nil {
			t.Fatalf("accepted snapshot with %s", pair[1])
		}
	}
	if !bytes.Equal(checkpoint(t, d), want) {
		t.Fatal("rejected input mutated state")
	}
}

func TestThresholdExtremeRelativeChange(t *testing.T) {
	c := Config{Mode: "relative", Direction: "above", BaselineSize: 1, MinSamples: 1, Threshold: new(2.0)}
	d := threshold(t, c)
	*c.Threshold = 1 // Configuration and returned evaluations are caller-owned.
	observe(t, d, new(-math.MaxFloat64))
	observe(t, d, new(math.MaxFloat64))
	if d.Evaluate().Status != "clear" {
		t.Fatal("exact 200% change is not strictly above threshold")
	}
	*d.Evaluate().Mean = 0
	observe(t, d, new(-math.MaxFloat64))
	if got := *d.Evaluate().Mean; got != 0 {
		t.Fatalf("expected finite zero mean, got %v", got)
	}
}

func TestThresholdPortableCheckpoint(t *testing.T) {
	const wire = `{"version":"threshold/v1","config":{"mode":"absolute","direction":"above","threshold":2,"minSamples":2,"missing":"skip"},"state":{"status":"clear","baselineSamples":0,"samples":2,"missing":1,"baselineMean":null,"mean":2}}`
	d := threshold(t, Config{Mode: "absolute", Direction: "above", Threshold: new(2.0), MinSamples: 2})
	if err := d.Restore([]byte(wire)); err != nil {
		t.Fatal(err)
	}
	observe(t, d, new(5.0))
	if r := d.Evaluate(); r.Status != "detected" || *r.Mean != 3 || r.Missing != 1 || r.Samples != 3 {
		t.Fatalf("unexpected continuation from portable checkpoint: %s", checkpoint(t, d))
	}
}

func TestThresholdInvalidConfiguration(t *testing.T) {
	base := Config{Mode: "absolute", Direction: "above", Threshold: new(0.0), MinSamples: 1}
	for _, edit := range []func(*Config){
		func(c *Config) { c.Mode = "trend" }, func(c *Config) { c.Direction = "" },
		func(c *Config) { c.MinSamples = 0 }, func(c *Config) { c.BaselineSize = 1 },
		func(c *Config) { c.MinSamples = maxCount + 1 }, func(c *Config) { c.Missing = "impute" },
		func(c *Config) { c.Threshold = nil }, func(c *Config) { c.Alpha = 0.05 },
		func(c *Config) { c.Mode = "relative" }, func(c *Config) { c.Threshold = new(math.NaN()) },
		func(c *Config) { c.Mode, c.BaselineSize, c.Threshold = "relative", 1, new(-1.0) },
		func(c *Config) { c.Mode, c.BaselineSize, c.Upper, c.Alpha = "hoeffding", 1, 1, 0.05 },
		func(c *Config) { c.Mode, c.BaselineSize, c.Threshold, c.Upper, c.Alpha = "hoeffding", 1, nil, 1, 1 },
	} {
		c := base
		edit(&c)
		if _, err := NewThreshold(c); err == nil {
			t.Fatalf("invalid configuration accepted: %+v", c)
		}
	}
}
