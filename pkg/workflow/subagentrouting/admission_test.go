//go:build !integration

package subagentrouting

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdmission(t *testing.T) {
	auto := Agent{Stem: "review", Role: "review", Kind: Auto, HasPrompt: true}
	explicit := Agent{Stem: "check", Role: "check", Kind: Explicit, HasPrompt: true}
	available := Inputs{ImagesAvailable: true}
	for _, tc := range []struct {
		name   string
		input  Inputs
		agents []Agent
		want   Decision
	}{
		{"missing pins", Inputs{}, []Agent{auto}, Decision{}},
		{"cache pins", available, []Agent{auto}, Decision{Sidecar: true, Implicit: []Agent{auto}, Roles: map[string]string{"review": "review"}}},
		{"disabled", Inputs{Disabled: true, ImagesAvailable: true}, []Agent{auto}, Decision{}},
		{"explicit despite opt-out", Inputs{Disabled: true}, []Agent{auto, explicit}, Decision{Explicit: true, Sidecar: true, Roles: map[string]string{"check": "check"}}},
		{"pinned collision", available, []Agent{auto, {Role: "review"}}, Decision{}},
		{"main already active", Inputs{MainRouted: true}, []Agent{auto}, Decision{Sidecar: true, Implicit: []Agent{auto}, Roles: map[string]string{"review": "review"}}},
		{"older staging version", Inputs{MainRouted: true, EligibilityError: errors.New("unsupported")}, []Agent{auto}, Decision{Sidecar: true, Roles: map[string]string{"review": "review"}}},
		{"unsupported", Inputs{EligibilityError: errors.New("unsupported")}, []Agent{auto}, Decision{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, rejection := Decide(tc.input, tc.agents)
			require.Nil(t, rejection)
			require.Equal(t, tc.want, got)
		})
	}
	_, conflict := Decide(available, []Agent{explicit, {Role: "check"}})
	require.Equal(t, &Rejection{Problem: DuplicateRole}, conflict)
	_, unsupported := Decide(Inputs{EligibilityError: errors.New("unsupported")}, []Agent{explicit})
	require.Equal(t, &Rejection{Problem: Ineligible}, unsupported)
}

func TestAdmissionPriority(t *testing.T) {
	agents := []Agent{
		{Stem: "b", Role: "second", Kind: Size, HasPrompt: true},
		{Stem: "z", Role: "auto", Kind: Auto, HasPrompt: true},
		{Stem: "a", Role: "first", Kind: Size, HasPrompt: true},
	}
	for i := range 14 {
		agents = append(agents, Agent{Role: fmt.Sprintf("required%d", i), Kind: Explicit, HasPrompt: true})
	}
	got, rejection := Decide(Inputs{}, agents)
	require.Nil(t, rejection)
	require.Equal(t, []Agent{agents[1], agents[2]}, got.Implicit)
	require.NotContains(t, got.Roles, "b")
	require.Equal(t, "first", got.Roles["a"])
}
