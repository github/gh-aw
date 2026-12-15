package workqueue

import "slices"

var (
	standardRepositoryRoles       = []string{"admin", "maintain", "write", "triage", "read"}
	customRoleBaseRepositoryRoles = []string{"maintain", "write", "triage", "read"}
)

// RepositoryRole is a collaborator's resolved repository role
// (GET /repos/{o}/{r}/collaborators/{u}/permission: permission, role_name).
type RepositoryRole struct {
	EffectiveRole    string
	ResolvedBaseRole string
}

func normalizeRepositoryRoleName(role string) string {
	if role == "maintainer" {
		return "maintain"
	}
	return role
}

// ResolveRepositoryRole resolves a permission response. A custom organization
// role falls back to its non-admin base permission.
func ResolveRepositoryRole(permission, roleName string) RepositoryRole {
	normalizedRole := normalizeRepositoryRoleName(roleName)
	normalizedPermission := normalizeRepositoryRoleName(permission)
	effective := normalizedRole
	if effective == "" {
		effective = normalizedPermission
	}
	base := ""
	if normalizedRole != "" && !slices.Contains(standardRepositoryRoles, normalizedRole) && slices.Contains(customRoleBaseRepositoryRoles, normalizedPermission) {
		base = normalizedPermission
	}
	return RepositoryRole{EffectiveRole: effective, ResolvedBaseRole: base}
}

// MatchesRepositoryRole reports whether the role is one of required.
func (role RepositoryRole) MatchesRepositoryRole(required []string) bool {
	for _, candidate := range required {
		candidate = normalizeRepositoryRoleName(candidate)
		if candidate != "" && candidate == role.EffectiveRole || role.ResolvedBaseRole != "" && candidate == role.ResolvedBaseRole {
			return true
		}
	}
	return false
}
