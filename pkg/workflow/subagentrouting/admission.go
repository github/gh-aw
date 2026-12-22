// Package subagentrouting allocates startup prompt slots for one effective run.
package subagentrouting

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxRoles      = 16
	MaxRoleLength = 128
)

var rolePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]*$`)

func ValidRole(role string) bool {
	return !strings.EqualFold(role, "main") && len(role) <= MaxRoleLength && rolePattern.MatchString(role)
}

type Kind int

const (
	Pinned Kind = iota
	Explicit
	Auto
	Size
)

type Agent struct {
	Stem, Role string
	Kind       Kind
	HasPrompt  bool
	ModelError error
}

type Inputs struct {
	MainRouted, Disabled, ImagesAvailable bool
	EligibilityError                      error
}

type Decision struct {
	Sidecar, Explicit bool
	Implicit          []Agent
	Roles             map[string]string
}

func (d Decision) Staged() bool { return d.Explicit || len(d.Implicit) != 0 }

// routedRoles includes valid auto roles beyond the staging cap. Size aliases
// only use the router when their prompts were admitted.
func (d Decision) routedRoles(agents []Agent, disabled bool) map[string]string {
	if !d.Sidecar {
		return nil
	}
	roles := make(map[string]string)
	for _, a := range d.Implicit {
		roles[a.Stem] = a.Role
	}
	for _, a := range agents {
		if a.Kind == Explicit || (a.Kind == Auto && !disabled && ValidRole(a.Role)) {
			roles[a.Stem] = a.Role
		}
	}
	return roles
}

type Problem int

const (
	Ineligible Problem = iota
	TooMany
	InvalidModel
	ReservedRole
	InvalidRole
	DuplicateRole
	MissingPrompt
)

type Rejection struct {
	Problem      Problem
	Index, Count int
}

// Decide counts all names, even pinned ones. Only an explicit request can
// fail the run; optional prompts fall back to ordinary model resolution.
func Decide(in Inputs, agents []Agent) (Decision, *Rejection) {
	d, rejection := admit(in, agents)
	d.Roles = d.routedRoles(agents, in.Disabled)
	return d, rejection
}

func admit(in Inputs, agents []Agent) (Decision, *Rejection) {
	counts := make(map[string]int, len(agents))
	explicit := 0
	for _, a := range agents {
		counts[a.Role]++
		if a.Kind == Explicit {
			explicit++
		}
	}
	d := Decision{Explicit: explicit > 0, Sidecar: in.MainRouted || explicit > 0}
	if in.EligibilityError != nil {
		if d.Explicit {
			return d, &Rejection{Problem: Ineligible}
		}
		return d, nil
	}
	if explicit > MaxRoles {
		return d, &Rejection{Problem: TooMany, Count: explicit}
	}
	var optional []Agent
	for i, a := range agents {
		if a.Kind == Pinned {
			continue
		}
		var problem Problem
		switch {
		case a.ModelError != nil:
			problem = InvalidModel
		case strings.EqualFold(a.Role, "main"):
			problem = ReservedRole
		case !ValidRole(a.Role):
			problem = InvalidRole
		case counts[a.Role] > 1:
			problem = DuplicateRole
		case !a.HasPrompt:
			problem = MissingPrompt
		default:
			if a.Kind != Explicit && !in.Disabled && (d.Sidecar || in.ImagesAvailable) {
				optional = append(optional, a)
			}
			continue
		}
		if a.Kind == Explicit {
			return d, &Rejection{Problem: problem, Index: i}
		}
	}
	slices.SortFunc(optional, func(a, b Agent) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), strings.Compare(a.Stem, b.Stem))
	})
	d.Implicit = optional[:min(len(optional), MaxRoles-explicit)]
	d.Sidecar = d.Sidecar || len(d.Implicit) > 0
	return d, nil
}
