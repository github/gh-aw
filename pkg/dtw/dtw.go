// Package dtw computes exact dynamic time warping dissimilarities. DTW is
// not a metric: distinct sequences can have zero cost, and the triangle
// inequality need not hold.
package dtw

import (
	"context"
	"errors"
	"math"
)

var (
	ErrBudget    = errors.New("dtw: resource budget exceeded")
	ErrNoPath    = errors.New("dtw: no admissible path")
	ErrCost      = errors.New("dtw: invalid local cost or accumulated cost overflow")
	ErrAbandoned = errors.New("dtw: raw cost exceeds threshold")
	ErrOptions   = errors.New("dtw: invalid options or nil cost function")
)

type Normalization string

const (
	SumLengths   Normalization = "sum-lengths-v1"
	Raw          Normalization = "raw-v1"
	DefaultCells               = 4_000_000
	DefaultBytes               = 32 << 20
)

// Options limits one comparison. Zero budgets select the defaults.
// MaxBytes covers slice payloads (including returned path), not caller data,
// callback allocations, allocator rounding or runtime overhead.
type Options struct {
	Window        *int // nil: unrestricted; otherwise |i-j| <= Window
	MaxCells      int
	MaxBytes      int
	MaxRawCost    *float64      // strict upper cutoff; equality is accepted
	Normalization Normalization // empty selects SumLengths
}

// WithDefaults returns a copy with zero-valued options set to their defaults.
func (o Options) WithDefaults() Options {
	if o.Normalization == "" {
		o.Normalization = SumLengths
	}
	if o.MaxCells == 0 {
		o.MaxCells = DefaultCells
	}
	if o.MaxBytes == 0 {
		o.MaxBytes = DefaultBytes
	}
	return o
}

func (o Options) Validate() error {
	if o.MaxCells < 0 || o.MaxBytes < 0 || o.Window != nil && *o.Window < 0 ||
		o.MaxRawCost != nil && !valid(*o.MaxRawCost) ||
		o.Normalization != "" && o.Normalization != SumLengths && o.Normalization != Raw {
		return ErrOptions
	}
	return nil
}

// CostFunc must be deterministic, finite and nonnegative. No upper bound
// or symmetry is assumed.
type CostFunc[T any] func(left, right T) float64

// Pair uses zero-based original sequence indices.
type Pair struct {
	Left  int `json:"left"`
	Right int `json:"right"`
}

type Result struct {
	LeftLength, RightLength, PathLength int
	RawCost, Distance                   float64
	Normalization                       Normalization
	Cells, WorkspaceBytes               int
	Path                                []Pair
}

// Distance uses O(min(n,m)) memory, including for asymmetric costs.
func Distance[T any](ctx context.Context, a, b []T, cost CostFunc[T], opts Options) (Result, error) {
	return compute(ctx, a, b, cost, opts, false)
}

// Align additionally stores one predecessor byte per admissible cell.
// Equal costs prefer diagonal, then advancing left, then advancing right.
func Align[T any](ctx context.Context, a, b []T, cost CostFunc[T], opts Options) (Result, error) {
	return compute(ctx, a, b, cost, opts, true)
}

type cell struct {
	cost   float64
	length int
}

const (
	diagonal byte = iota
	up
	across
)

func valid(v float64) bool { return v >= 0 && v <= math.MaxFloat64 }

func band(i, m, w int) (int, int) {
	return max(1, i-w), i + min(w, m-i)
}

func compute[T any](ctx context.Context, a, b []T, cost CostFunc[T], opts Options, align bool) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if cost == nil || opts.Validate() != nil {
		return Result{}, ErrOptions
	}
	opts = opts.WithDefaults()
	r := Result{LeftLength: len(a), RightLength: len(b), Normalization: opts.Normalization}
	transposed := len(a) < len(b)
	if transposed {
		a, b = b, a
	}
	n, m := len(a), len(b)
	if n == 0 {
		return r, nil
	}
	w := n
	if opts.Window != nil {
		w = min(n, *opts.Window)
	}
	if m == 0 || n-m > w {
		return Result{}, ErrNoPath
	}
	// Reserve conservatively for 64-bit cells and pairs before allocating.
	if n > opts.MaxCells || m >= opts.MaxBytes/16 || n > math.MaxInt-m {
		return Result{}, ErrBudget
	}
	r.WorkspaceBytes = (m + 1) * 16
	if align {
		if n+m-1 > (opts.MaxBytes-r.WorkspaceBytes)/16 {
			return Result{}, ErrBudget
		}
		r.WorkspaceBytes += (n + m - 1) * 16
		opts.MaxCells = min(opts.MaxCells, opts.MaxBytes-r.WorkspaceBytes)
	}
	for i := 1; i <= n; i++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		lo, hi := band(i, m, w)
		if hi-lo+1 > opts.MaxCells-r.Cells {
			return Result{}, ErrBudget
		}
		r.Cells += hi - lo + 1
	}
	var directions []byte
	if align {
		directions = make([]byte, r.Cells)
		r.WorkspaceBytes += r.Cells
	}
	row := make([]cell, m+1)
	inf := cell{cost: math.Inf(1)}
	for j := 1; j <= m; j++ {
		row[j] = inf
	}
	k := 0
	for i := 1; i <= n; i++ {
		lo, hi := band(i, m, w)
		prev := row[lo-1]
		row[lo-1] = inf
		minimum := math.Inf(1)
		for j := lo; j <= hi; j++ {
			if k%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
			}
			best, dir := prev, diagonal
			prev = row[j]
			if prev.cost < best.cost {
				best, dir = prev, up
			}
			if row[j-1].cost < best.cost || transposed && dir == up && row[j-1].cost == best.cost {
				best, dir = row[j-1], across
			}
			x, y := a[i-1], b[j-1]
			if transposed {
				x, y = y, x
			}
			c := cost(x, y)
			if !valid(c) {
				return Result{}, ErrCost
			}
			row[j] = cell{best.cost + c, best.length + 1}
			minimum = min(minimum, row[j].cost)
			if align {
				directions[k] = dir
			}
			k++
		}
		if opts.MaxRawCost != nil && minimum > *opts.MaxRawCost {
			return Result{}, ErrAbandoned
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	r.RawCost, r.PathLength = row[m].cost, row[m].length
	if !valid(r.RawCost) {
		return Result{}, ErrCost
	}
	if opts.MaxRawCost != nil && r.RawCost > *opts.MaxRawCost {
		return Result{}, ErrAbandoned
	}
	r.Distance = r.RawCost
	if r.Normalization == SumLengths {
		r.Distance /= float64(n + m)
	}
	if align {
		r.Path = make([]Pair, r.PathLength)
		end := len(directions)
		for i, j, p := n, m, r.PathLength-1; p >= 0; p-- {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			r.Path[p] = Pair{i - 1, j - 1}
			if transposed {
				r.Path[p] = Pair{j - 1, i - 1}
			}
			lo, hi := band(i, m, w)
			dir := directions[end-1-(hi-j)]
			if dir != across {
				i--
				end -= hi - lo + 1
			}
			if dir != up {
				j--
			}
		}
	}
	return r, nil
}
