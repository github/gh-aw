package permissions

import (
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
)

var permissionsLog = logger.New("workflow:permissions")

// TokenScopes returns the scopes expanded by read-all and write-all.
func TokenScopes() []permission.PermissionScope { return permission.GetAllPermissionScopes() }

// GitHubAppOnlyScopes returns the scopes that require a GitHub App token.
func GitHubAppOnlyScopes() []permission.PermissionScope {
	return permission.GetAllGitHubAppOnlyScopes()
}

// IsGitHubAppOnlyScope reports whether scope requires a GitHub App token.
func IsGitHubAppOnlyScope(scope permission.PermissionScope) bool {
	return permission.IsGitHubAppOnlyScope(scope)
}

// ScopeNames returns the recognized scope names in diagnostic order.
func ScopeNames() []string {
	token, app := TokenScopes(), GitHubAppOnlyScopes()
	names := make([]string, 0, typeutil.SafeAllocationCapacity(len(token), len(app), 1))
	for _, scope := range token {
		names = append(names, string(scope))
	}
	for _, scope := range app {
		names = append(names, string(scope))
	}
	// copilot-requests must be recognized when explicit, but not granted by read-all.
	return append(names, string(permission.PermissionCopilotRequests))
}

var validScopes = func() map[string]struct{} {
	names := ScopeNames()
	scopes := make(map[string]struct{}, len(names))
	for _, name := range names {
		scopes[name] = struct{}{}
	}
	return scopes
}()

// IsValidScope reports whether key names a token or GitHub App scope.
func IsValidScope(key string) bool {
	return setutil.Contains(validScopes, key)
}

// ParseScope returns the scope or an empty string for meta-keys and unknown names.
func ParseScope(key string) permission.PermissionScope {
	if key == "all" {
		return ""
	}
	if !IsValidScope(key) {
		permissionsLog.Printf("Unknown permission scope key: %s", key)
		return ""
	}
	return permission.PermissionScope(key)
}

// SortScopes sorts scopes alphabetically in place.
func SortScopes(scopes []permission.PermissionScope) {
	slices.Sort(scopes)
}
