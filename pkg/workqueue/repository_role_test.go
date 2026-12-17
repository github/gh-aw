package workqueue

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepositoryRoleResolve(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		permission string
		roleName   string
		want       repositoryRole
	}{
		{name: "standard role name", permission: "write", roleName: "write", want: repositoryRole{EffectiveRole: "write"}},
		{name: "maintainer alias", permission: "maintainer", roleName: "maintainer", want: repositoryRole{EffectiveRole: "maintain"}},
		{name: "permission when role name absent", permission: "admin", want: repositoryRole{EffectiveRole: "admin"}},
		{name: "custom role keeps non-admin base", permission: "write", roleName: "deployer", want: repositoryRole{EffectiveRole: "deployer", ResolvedBaseRole: "write"}},
		{name: "custom role on maintainer base", permission: "maintainer", roleName: "deployer", want: repositoryRole{EffectiveRole: "deployer", ResolvedBaseRole: "maintain"}},
		{name: "custom role never inherits admin", permission: "admin", roleName: "owner-ish", want: repositoryRole{EffectiveRole: "owner-ish"}},
		{name: "nothing", want: repositoryRole{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, resolveRepositoryRole(tc.permission, tc.roleName))
		})
	}
}

func TestRepositoryRoleMatches(t *testing.T) {
	t.Parallel()
	custom := repositoryRole{EffectiveRole: "deployer", ResolvedBaseRole: "write"}
	cases := []struct {
		name     string
		role     repositoryRole
		required []string
		want     bool
	}{
		{name: "effective role", role: repositoryRole{EffectiveRole: "write"}, required: []string{"admin", "write"}, want: true},
		{name: "maintainer alias in required", role: repositoryRole{EffectiveRole: "maintain"}, required: []string{"maintainer"}, want: true},
		{name: "custom name", role: custom, required: []string{"deployer"}, want: true},
		{name: "custom base", role: custom, required: []string{"write"}, want: true},
		{name: "no match", role: custom, required: []string{"admin", "triage"}},
		{name: "empty candidate never matches empty role", role: repositoryRole{}, required: []string{""}},
		{name: "no required roles", role: custom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.role.MatchesRepositoryRole(tc.required))
		})
	}
}
