//go:build !integration

package dtw

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"testing/quick"
)

func delta(x, y byte) float64 { return math.Abs(float64(x) - float64(y)) }

// Independent full matrix, without transposition, packed cells or backtracking.
func reference(a, b []byte, w int, c CostFunc[byte]) float64 {
	d := make([][]float64, len(a)+1)
	for i := range d {
		d[i] = make([]float64, len(b)+1)
		for j := range d[i] {
			d[i][j] = math.Inf(1)
			if i == 0 && j == 0 {
				d[i][j] = 0
			} else if i*j > 0 && i-j <= w && j-i <= w {
				d[i][j] = c(a[i-1], b[j-1]) + min(d[i-1][j], d[i][j-1], d[i-1][j-1])
			}
		}
	}
	return d[len(a)][len(b)]
}

func TestProperties(t *testing.T) {
	check := func(a, b []byte) bool {
		if len(a)*len(b) == 0 {
			return true
		}
		x, err := Distance(t.Context(), a, b, delta, Options{})
		y, reverseErr := Distance(t.Context(), b, a, delta, Options{})
		z, repeatErr := Distance(t.Context(), a, append(append([]byte{}, a[0]), a...), delta, Options{})
		return err == nil && reverseErr == nil && repeatErr == nil && x.Distance >= 0 && x.Distance == y.Distance && z.Distance == 0 && x.RawCost == reference(a, b, len(a)+len(b), delta)
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

func FuzzAlign(f *testing.F) {
	f.Add([]byte("abb"), []byte("ab"), uint8(1))
	f.Add([]byte("ab"), []byte("abca"), uint8(4))
	f.Fuzz(func(t *testing.T, a, b []byte, radius uint8) {
		if len(a)+len(b) > 128 {
			return
		}
		w := int(radius)
		c := func(x, y byte) float64 { return float64(x) + 2*float64(y) }
		opts := Options{Window: &w}
		expected := reference(a, b, w, c)
		r, err := Align(t.Context(), a, b, c, opts)
		if math.IsInf(expected, 1) {
			if !errors.Is(err, ErrNoPath) {
				t.Fatal(err)
			}
			return
		}
		d, e := Distance(t.Context(), a, b, c, opts)
		if err != nil || e != nil || r.RawCost != expected || d.RawCost != expected || r.PathLength != len(r.Path) || d.PathLength != r.PathLength || d.Path != nil {
			t.Fatal(r, d, err, e)
		}
		i, j := -1, -1
		sum := 0.0
		for _, p := range r.Path {
			if p.Left < i || p.Right < j || p.Left > i+1 || p.Right > j+1 || p.Left == i && p.Right == j || p.Left-p.Right > w || p.Right-p.Left > w {
				t.Fatal(r.Path)
			}
			i, j = p.Left, p.Right
			sum += c(a[i], b[j])
		}
		if sum != expected || i != len(a)-1 || j != len(b)-1 {
			t.Fatal(r)
		}
	})
}

func TestAlignment(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		cost float64
		path []Pair
	}{
		{"", "", 0, nil},
		{"aa", "aaa", 0, []Pair{{0, 0}, {0, 1}, {1, 2}}},
		{"ab", "ba", 2, []Pair{{0, 0}, {1, 1}}},
		{"a", "z", 25, []Pair{{0, 0}}},
	} {
		r, err := Align(t.Context(), []byte(tc.a), []byte(tc.b), delta, Options{})
		if err != nil || !reflect.DeepEqual(r.Path, tc.path) || r.RawCost != tc.cost || r.Distance != tc.cost/float64(max(1, len(tc.a)+len(tc.b))) {
			t.Fatal(r, err)
		}
	}
}

func TestLimits(t *testing.T) {
	w, cut := 0, 0.0
	a, b := []byte("abc"), []byte("bcd")
	for _, tc := range []struct {
		opts Options
		want error
	}{
		{Options{MaxCells: 8}, ErrBudget}, {Options{MaxBytes: 140}, ErrBudget},
		{Options{MaxRawCost: &cut}, ErrAbandoned}, {Options{Normalization: "bad"}, ErrOptions},
	} {
		if _, err := Align(t.Context(), a, b, delta, tc.opts); !errors.Is(err, tc.want) {
			t.Fatal(err)
		}
	}
	cut = 3
	if r, err := Align(t.Context(), a, b, delta, Options{MaxCells: 3, Window: &w, Normalization: Raw, MaxRawCost: &cut}); err != nil || r.Distance != 3 || r.Cells != 3 {
		t.Fatal(r, err)
	}
	for _, v := range []float64{-1, math.NaN(), math.Inf(1), math.MaxFloat64} {
		if _, err := Distance(t.Context(), a, b, func(byte, byte) float64 { return v }, Options{}); !errors.Is(err, ErrCost) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := Distance(ctx, a, b, func(byte, byte) float64 { cancel(); return 1 }, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func BenchmarkDTW(b *testing.B) {
	for _, n := range []int{10, 100, 1000, 10000} {
		seq := make([]byte, n)
		width := 16
		for name, fn := range map[string]func(context.Context, []byte, []byte, CostFunc[byte], Options) (Result, error){"distance": Distance[byte], "align": Align[byte]} {
			for constraint, w := range map[string]*int{"exact": nil, "band16": &width} {
				b.Run(fmt.Sprintf("%d/%s/%s", n, name, constraint), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						r, err := fn(b.Context(), seq, seq, delta, Options{Window: w, MaxCells: 100_000_000, MaxBytes: 128 << 20})
						if err != nil {
							b.Fatal(err)
						}
						b.ReportMetric(float64(r.WorkspaceBytes), "max-workspace-B")
					}
				})
			}
		}
	}
}
