// Package uasdtw compares ordered projections of authorized UAS events.
// It performs no I/O and never emits native identifiers or payload strings.
package uasdtw

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/dtw"
	"github.com/github/gh-aw/pkg/uas"
)

type Status string

const (
	Available      Status = "available"
	Empty          Status = "observed-empty"
	Missing        Status = "missing"
	Redacted       Status = "redacted"
	Partial        Status = "partial"
	Unsupported    Status = "unsupported"
	Incompatible   Status = "incompatible"
	BudgetExceeded Status = "budget-exceeded"
)

// Options applies the cell budget across all branches and channels. Coverage
// declarations come from the authorized caller, never from tool arguments.
type Options struct {
	MaxCells, MaxBytes          int
	Window                      *int
	IncludePath                 bool
	Shared                      bool
	LeftEvidence, RightEvidence map[string]Status
}

func (o Options) dtwOptions() dtw.Options {
	return (dtw.Options{Window: o.Window, MaxCells: o.MaxCells, MaxBytes: o.MaxBytes}).WithDefaults()
}

type Result struct {
	SchemaVersion     int                `json:"schemaVersion"`
	Algorithm         string             `json:"algorithm"`
	Profile           string             `json:"profile"`
	ProfileVersion    int                `json:"profileVersion"`
	Strategy          string             `json:"strategy"`
	Window            *int               `json:"window,omitempty"`
	Left              Trace              `json:"left"`
	Right             Trace              `json:"right"`
	Channels          map[string]Channel `json:"channels"`
	Branches          []Branch           `json:"branches,omitempty"`
	Configuration     map[string]string  `json:"configuration,omitempty"`
	Changes           []Change           `json:"changes,omitempty"`
	AdditionalDenials *int               `json:"additionalDenials,omitempty"`
	Cells             int                `json:"cells"`
}

type Trace struct {
	RunID          string             `json:"runId,omitempty"`
	Attempt        string             `json:"attempt,omitempty"`
	Events         int                `json:"events"`
	Retries        *int               `json:"retries,omitempty"`
	Denials        *int               `json:"denials,omitempty"`
	SecurityEvents *int               `json:"securityEvents,omitempty"`
	SecurityStatus Status             `json:"securityStatus"`
	NetworkStatus  Status             `json:"networkStatus"`
	Totals         map[string]float64 `json:"totals,omitempty"`
}

// Changes are multiset differences, not edits inferred from path directions.
type Change struct {
	Kind  string `json:"kind"`
	Side  string `json:"side"`
	Event int    `json:"event"`
}

type Branch struct {
	LeftEvent  *int               `json:"leftEvent,omitempty"`
	RightEvent *int               `json:"rightEvent,omitempty"`
	Channels   map[string]Channel `json:"channels,omitempty"`
}

type Channel struct {
	Version           int        `json:"version"`
	Status            Status     `json:"status"`
	LeftStatus        Status     `json:"leftStatus"`
	RightStatus       Status     `json:"rightStatus"`
	LeftLength        int        `json:"leftLength"`
	RightLength       int        `json:"rightLength"`
	LeftRepeats       int        `json:"leftRepeats,omitempty"`
	RightRepeats      int        `json:"rightRepeats,omitempty"`
	LeftUnknown       int        `json:"leftUnknownOperations,omitempty"`
	RightUnknown      int        `json:"rightUnknownOperations,omitempty"`
	LeftTransitions   int        `json:"leftModelTransitions,omitempty"`
	RightTransitions  int        `json:"rightModelTransitions,omitempty"`
	Normalization     string     `json:"normalization,omitempty"`
	Distance          *float64   `json:"distance,omitempty"`
	RawCost           *float64   `json:"rawCost,omitempty"`
	PathLength        int        `json:"pathLength,omitempty"`
	Cells             int        `json:"cells,omitempty"`
	Regions           []Region   `json:"regions,omitempty"`
	Path              []dtw.Pair `json:"path,omitempty"`
	UnattributedLeft  []int      `json:"unattributedLeft,omitempty"`
	UnattributedRight []int      `json:"unattributedRight,omitempty"`
}

// Region describes consecutive nonzero-cost pairs using UAS array indices.
type Region struct {
	Start       dtw.Pair `json:"start"`
	End         dtw.Pair `json:"end"`
	Left        string   `json:"left"`
	Right       string   `json:"right"`
	Reconverged bool     `json:"reconverged"`
}

var profiles = map[string][]string{
	"behavior": {"behavior"}, "model": {"model"}, "network": {"network"},
	"security": {"security"}, "efficiency": {"resources"}, "execution": {"execution"},
	"full": {"behavior", "model", "network", "security", "resources", "execution", "outcome"},
}

func Profiles() []string { return slices.Sorted(maps.Keys(profiles)) }

// Compare uses the supplied order. A nil slice means unavailable, not empty.
func Compare(ctx context.Context, left, right []uas.Event, profile string, opts Options) (Result, error) {
	names, ok := profiles[profile]
	if !ok {
		return Result{}, fmt.Errorf("unknown UAS DTW profile %q", profile)
	}
	if opts.Shared && profile != "full" {
		return Result{}, errors.New("shared alignment requires the full profile")
	}
	limits := opts.dtwOptions()
	if err := limits.Validate(); err != nil {
		return Result{}, err
	}
	maxCells := limits.MaxCells
	a, err := project(ctx, left, opts.LeftEvidence, names, opts.Shared, "left")
	if err != nil {
		return Result{}, err
	}
	b, err := project(ctx, right, opts.RightEvidence, names, opts.Shared, "right")
	if err != nil {
		return Result{}, err
	}
	r := Result{SchemaVersion: 1, Algorithm: "uas-dtw", Profile: profile, ProfileVersion: 1, Strategy: "independent", Window: opts.Window, Left: a.trace, Right: b.trace}
	for _, name := range names {
		r.ProfileVersion = max(r.ProfileVersion, registry[name].version)
	}
	if opts.Shared {
		r.Strategy = "shared"
	}
	r.Configuration = compareStatic(a.static, b.static)
	r.Changes = append(differences(a.security, b.security, "left"), differences(b.security, a.security, "right")...)
	if a.trace.Denials != nil && b.trace.Denials != nil && !a.maskedDenial && !b.maskedDenial {
		count := 0
		for _, c := range r.Changes {
			if c.Side == "right" && c.Kind == "network.denied" {
				count++
			}
		}
		r.AdditionalDenials = &count
	}
	for _, key := range branchOrder(a, b) {
		x, y := a.branches[key], b.branches[key]
		var branch Branch
		if x != nil {
			branch.LeftEvent = &x.first
		}
		if y != nil {
			branch.RightEvent = &y.first
		}
		if x != nil && y != nil {
			branch.Channels = make(map[string]Channel)
			var primary []dtw.Pair
			for _, name := range names {
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
				limits.MaxCells = maxCells - r.Cells
				c, path, err := compareChannel(ctx, name, x, y, limits, opts.Shared, primary)
				if err != nil {
					return Result{}, err
				}
				r.Cells += c.Cells
				if name == "behavior" {
					primary = path
				} else if opts.Shared && c.Status == Incompatible && branch.Channels["behavior"].Status == BudgetExceeded && !registry[name].direct {
					c.Status = BudgetExceeded
				}
				if !opts.IncludePath {
					c.Path = nil
				}
				branch.Channels[name] = c
			}
		}
		if key == (branchKey{}) {
			r.Channels = branch.Channels
		} else {
			r.Branches = append(r.Branches, branch)
		}
	}
	return r, ctx.Err()
}

func observed(s Status) bool { return s == Available || s == Empty || s == Partial }

func compareChannel(ctx context.Context, name string, x, y *projection, limits dtw.Options, shared bool, primary []dtw.Pair) (Channel, []dtw.Pair, error) {
	a, b := x.steps[name], y.steps[name]
	def := registry[name]
	c := Channel{Version: def.version, LeftLength: len(a), RightLength: len(b), LeftStatus: x.status(name), RightStatus: y.status(name)}
	if name != "resources" {
		c.LeftRepeats, c.LeftTransitions, c.LeftUnknown = counts(a)
		c.RightRepeats, c.RightTransitions, c.RightUnknown = counts(b)
	}
	c.Status = Available
	for _, state := range []Status{Redacted, Unsupported, Missing, Incompatible, Empty, Partial} {
		if c.LeftStatus == state || c.RightStatus == state {
			c.Status = state
			break
		}
	}
	if shared && name != "behavior" && !def.direct {
		if name == "resources" && !compatibleResources(a, b) {
			primary = nil
		}
		c.shared(a, b, x.steps["behavior"], y.steps["behavior"], primary, def.cost)
		return c, nil, nil
	}
	if len(a) == 0 || len(b) == 0 {
		if c.Status == Empty && len(a) != len(b) {
			c.Status = Incompatible
		}
		return c, nil, nil
	}
	if !observed(c.Status) {
		return c, nil, nil
	}
	if def.direct {
		c.Normalization = "ordered-equality-v1"
		c.Distance = new(float64)
		if !slices.EqualFunc(a, b, func(l, r step) bool { return def.cost(l, r) == 0 }) {
			*c.Distance = 1
		}
		return c, nil, nil
	}
	if name == "resources" && !compatibleResources(a, b) {
		c.Status = Incompatible
		return c, nil, nil
	}
	d, err := alignWithinBudget(ctx, a, b, def.cost, limits)
	switch {
	case errors.Is(err, dtw.ErrBudget):
		c.Status = BudgetExceeded
	case errors.Is(err, dtw.ErrNoPath):
		c.Status = Incompatible
	case err != nil:
		return Channel{}, nil, err
	default:
		c.RawCost, c.Distance, c.Normalization = &d.RawCost, &d.Distance, string(d.Normalization)
		c.PathLength, c.Cells = d.PathLength, d.Cells
		c.Path = make([]dtw.Pair, 0, d.PathLength)
		for _, p := range d.Path {
			l, r := a[p.Left], b[p.Right]
			c.explain(l, r, def.cost(l, r))
		}
	}
	return c, d.Path, nil
}

func alignWithinBudget(ctx context.Context, a, b []step, cost dtw.CostFunc[step], limits dtw.Options) (dtw.Result, error) {
	// DTW treats zero as a default, but here it means the shared budget is exhausted.
	if limits.MaxCells == 0 {
		return dtw.Result{}, dtw.ErrBudget
	}
	return dtw.Align(ctx, a, b, cost, limits)
}

func counts(seq []step) (repeats, transitions, unknown int) {
	var previous string
	for i, s := range seq {
		if s.label == "unknown" {
			unknown++
		}
		if i > 0 && s.identity == seq[i-1].identity {
			repeats++
		}
		if s.model != "" {
			if previous != "" && s.model != previous {
				transitions++
			}
			previous = s.model
		}
	}
	return
}

func (c *Channel) explain(l, r step, cost float64) {
	p := dtw.Pair{Left: l.index, Right: r.index}
	c.Path = append(c.Path, p)
	if n := len(c.Regions); n > 0 && !c.Regions[n-1].Reconverged {
		if cost == 0 {
			c.Regions[n-1].Reconverged = true
		} else {
			c.Regions[n-1].End = p
		}
	} else if cost != 0 {
		// Explain a compound call at its first differing operation or connector.
		if len(l.shell) > 0 && len(r.shell) > 0 {
			for i := range max(len(l.shell), len(r.shell)) {
				if a, b := l.shellLabel(i), r.shellLabel(i); a != b {
					l.label, r.label = a, b
					break
				}
			}
		}
		c.Regions = append(c.Regions, Region{Start: p, End: p, Left: l.label, Right: r.label})
	}
}
