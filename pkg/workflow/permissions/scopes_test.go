//go:build !integration

package permissions

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsGitHubAppOnlyScope(t *testing.T) {
	tests := []struct {
		scope    permission.PermissionScope
		expected bool
	}{
		// GitHub Actions scopes - should NOT be GitHub App-only
		{permission.PermissionActions, false},
		{permission.PermissionChecks, false},
		{permission.PermissionContents, false},
		{permission.PermissionDeployments, false},
		{permission.PermissionIssues, false},
		{permission.PermissionPackages, false},
		{permission.PermissionPages, false},
		{permission.PermissionPullRequests, false},
		{permission.PermissionSecurityEvents, false},
		{permission.PermissionStatuses, false},
		{permission.PermissionDiscussions, false},
		{permission.PermissionVulnerabilityAlerts, false},
		// organization-projects is a GitHub App-only scope (not in GitHub Actions GITHUB_TOKEN)
		{permission.PermissionOrganizationProj, true},
		// GitHub App-only scopes - should return true
		{permission.PermissionAdministration, true},
		{permission.PermissionMembers, true},
		{permission.PermissionOrganizationAdministration, true},
		{permission.PermissionEnvironments, true},
		{permission.PermissionGitSigning, true},
		{permission.PermissionTeamDiscussions, true},
		{permission.PermissionWorkflows, true},
		{permission.PermissionRepositoryHooks, true},
		{permission.PermissionOrganizationHooks, true},
		{permission.PermissionOrganizationMembers, true},
		{permission.PermissionOrganizationPackages, true},
		{permission.PermissionOrganizationSelfHostedRunners, true},
		{permission.PermissionSingleFile, true},
		{permission.PermissionCodespaces, true},
		{permission.PermissionEmailAddresses, true},
	}

	for _, tt := range tests {
		t.Run(string(tt.scope), func(t *testing.T) {
			result := IsGitHubAppOnlyScope(tt.scope)
			if result != tt.expected {
				t.Errorf("IsGitHubAppOnlyScope(%q) = %v, want %v", tt.scope, result, tt.expected)
			}
		})
	}
}

func TestGetAllGitHubAppOnlyScopes(t *testing.T) {
	scopes := GitHubAppOnlyScopes()
	if len(scopes) == 0 {
		t.Error("GitHubAppOnlyScopes should return at least one scope")
	}

	// Verify some key scopes are included
	keyScopes := []permission.PermissionScope{
		permission.PermissionAdministration,
		permission.PermissionMembers,
		permission.PermissionOrganizationAdministration,
		permission.PermissionEnvironments,
		permission.PermissionWorkflows,
		permission.PermissionOrganizationPackages,
	}

	scopeSet := make(map[permission.PermissionScope]bool)
	for _, s := range scopes {
		scopeSet[s] = true
	}

	for _, expected := range keyScopes {
		if !scopeSet[expected] {
			t.Errorf("Expected scope %q to be in GitHubAppOnlyScopes()", expected)
		}
	}

	// Verify that GitHub Actions scopes are NOT included
	actionScopes := []permission.PermissionScope{
		permission.PermissionContents,
		permission.PermissionIssues,
		permission.PermissionPullRequests,
		permission.PermissionChecks,
		permission.PermissionIdToken,
	}
	for _, notExpected := range actionScopes {
		if scopeSet[notExpected] {
			t.Errorf("Expected scope %q to NOT be in GitHubAppOnlyScopes()", notExpected)
		}
	}
}

func TestConvertStringToPermissionScope_RoundTrip(t *testing.T) {
	allScopes := append(TokenScopes(), GitHubAppOnlyScopes()...)
	for _, scope := range allScopes {
		key := string(scope)
		got := ParseScope(key)
		if got != scope {
			t.Errorf("ParseScope(%q) = %q, want %q", key, got, scope)
		}
	}
}

func TestExplicitPermissionScopeNames(t *testing.T) {
	assert.NotContains(t, TokenScopes(), permission.PermissionCopilotRequests)
	assert.True(t, IsValidScope("copilot-requests"))
	assert.Equal(t, permission.PermissionCopilotRequests, ParseScope("copilot-requests"))

	for _, key := range []string{"all", "unknown-scope"} {
		assert.False(t, IsValidScope(key), key)
		assert.Empty(t, ParseScope(key), key)
	}
}

func TestGetAllPermissionScopeNamesReturnsCopy(t *testing.T) {
	scopes := ScopeNames()
	require.NotEmpty(t, scopes)

	original := scopes[0]
	scopes[0] = "mutated-scope"

	fresh := ScopeNames()
	require.NotEmpty(t, fresh)
	require.Equal(t, original, fresh[0])
}

func TestSortPermissionScopes(t *testing.T) {
	tests := []struct {
		name     string
		input    []permission.PermissionScope
		expected []permission.PermissionScope
	}{
		{
			name:     "already sorted",
			input:    []permission.PermissionScope{"actions", "contents", "issues"},
			expected: []permission.PermissionScope{"actions", "contents", "issues"},
		},
		{
			name:     "reverse order",
			input:    []permission.PermissionScope{"pull-requests", "issues", "contents"},
			expected: []permission.PermissionScope{"contents", "issues", "pull-requests"},
		},
		{
			name:     "mixed order",
			input:    []permission.PermissionScope{"issues", "actions", "pull-requests", "contents"},
			expected: []permission.PermissionScope{"actions", "contents", "issues", "pull-requests"},
		},
		{
			name:     "empty slice",
			input:    []permission.PermissionScope{},
			expected: []permission.PermissionScope{},
		},
		{
			name:     "single element",
			input:    []permission.PermissionScope{"contents"},
			expected: []permission.PermissionScope{"contents"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Make a copy to avoid modifying the test case
			result := make([]permission.PermissionScope, len(tt.input))
			copy(result, tt.input)

			SortScopes(result)

			assert.Equal(t, tt.expected, result, "SortScopes failed for test case: %s", tt.name)
		})
	}
}

func TestSortPermissionScopes_NilSlice(t *testing.T) {
	var nilSlice []permission.PermissionScope

	// Should not panic with nil slice
	SortScopes(nilSlice)

	assert.Nil(t, nilSlice, "SortScopes should handle nil slice without panic")
}
