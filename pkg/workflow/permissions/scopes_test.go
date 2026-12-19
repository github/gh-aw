//go:build !integration

package permissions

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsGitHubAppOnlyScope(t *testing.T) {
	tests := []struct {
		scope    model.PermissionScope
		expected bool
	}{
		// GitHub Actions scopes - should NOT be GitHub App-only
		{model.PermissionActions, false},
		{model.PermissionChecks, false},
		{model.PermissionContents, false},
		{model.PermissionDeployments, false},
		{model.PermissionIssues, false},
		{model.PermissionPackages, false},
		{model.PermissionPages, false},
		{model.PermissionPullRequests, false},
		{model.PermissionSecurityEvents, false},
		{model.PermissionStatuses, false},
		{model.PermissionDiscussions, false},
		{model.PermissionVulnerabilityAlerts, false},
		// organization-projects is a GitHub App-only scope (not in GitHub Actions GITHUB_TOKEN)
		{model.PermissionOrganizationProj, true},
		// GitHub App-only scopes - should return true
		{model.PermissionAdministration, true},
		{model.PermissionMembers, true},
		{model.PermissionOrganizationAdministration, true},
		{model.PermissionEnvironments, true},
		{model.PermissionGitSigning, true},
		{model.PermissionTeamDiscussions, true},
		{model.PermissionWorkflows, true},
		{model.PermissionRepositoryHooks, true},
		{model.PermissionOrganizationHooks, true},
		{model.PermissionOrganizationMembers, true},
		{model.PermissionOrganizationPackages, true},
		{model.PermissionOrganizationSelfHostedRunners, true},
		{model.PermissionSingleFile, true},
		{model.PermissionCodespaces, true},
		{model.PermissionEmailAddresses, true},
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
	keyScopes := []model.PermissionScope{
		model.PermissionAdministration,
		model.PermissionMembers,
		model.PermissionOrganizationAdministration,
		model.PermissionEnvironments,
		model.PermissionWorkflows,
		model.PermissionOrganizationPackages,
	}

	scopeSet := make(map[model.PermissionScope]bool)
	for _, s := range scopes {
		scopeSet[s] = true
	}

	for _, expected := range keyScopes {
		if !scopeSet[expected] {
			t.Errorf("Expected scope %q to be in GitHubAppOnlyScopes()", expected)
		}
	}

	// Verify that GitHub Actions scopes are NOT included
	actionScopes := []model.PermissionScope{
		model.PermissionContents,
		model.PermissionIssues,
		model.PermissionPullRequests,
		model.PermissionChecks,
		model.PermissionIdToken,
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
	assert.NotContains(t, TokenScopes(), model.PermissionCopilotRequests)
	assert.True(t, IsValidScope("copilot-requests"))
	assert.Equal(t, model.PermissionCopilotRequests, ParseScope("copilot-requests"))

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
		input    []model.PermissionScope
		expected []model.PermissionScope
	}{
		{
			name:     "already sorted",
			input:    []model.PermissionScope{"actions", "contents", "issues"},
			expected: []model.PermissionScope{"actions", "contents", "issues"},
		},
		{
			name:     "reverse order",
			input:    []model.PermissionScope{"pull-requests", "issues", "contents"},
			expected: []model.PermissionScope{"contents", "issues", "pull-requests"},
		},
		{
			name:     "mixed order",
			input:    []model.PermissionScope{"issues", "actions", "pull-requests", "contents"},
			expected: []model.PermissionScope{"actions", "contents", "issues", "pull-requests"},
		},
		{
			name:     "empty slice",
			input:    []model.PermissionScope{},
			expected: []model.PermissionScope{},
		},
		{
			name:     "single element",
			input:    []model.PermissionScope{"contents"},
			expected: []model.PermissionScope{"contents"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Make a copy to avoid modifying the test case
			result := make([]model.PermissionScope, len(tt.input))
			copy(result, tt.input)

			SortScopes(result)

			assert.Equal(t, tt.expected, result, "SortScopes failed for test case: %s", tt.name)
		})
	}
}

func TestSortPermissionScopes_NilSlice(t *testing.T) {
	var nilSlice []model.PermissionScope

	// Should not panic with nil slice
	SortScopes(nilSlice)

	assert.Nil(t, nilSlice, "SortScopes should handle nil slice without panic")
}
