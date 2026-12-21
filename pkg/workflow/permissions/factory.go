package permissions

import (
	"maps"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
)

var permissionsFactoryLog = logger.New("workflow:permissions_factory")

func New() *permission.Permissions { return permission.NewPermissions() }

// NewReadAll creates a Permissions with read-all shorthand
func NewReadAll() *permission.Permissions {
	permissionsFactoryLog.Print("Creating permissions with read-all shorthand")
	return &permission.Permissions{
		Shorthand: "read-all",
	}
}

// NewWriteAll creates a Permissions with write-all shorthand
func NewWriteAll() *permission.Permissions {
	permissionsFactoryLog.Print("Creating permissions with write-all shorthand")
	return &permission.Permissions{
		Shorthand: "write-all",
	}
}

// NewNone creates a Permissions with none shorthand
func NewNone() *permission.Permissions {
	return &permission.Permissions{
		Shorthand: "none",
	}
}

// NewEmpty creates a Permissions that explicitly renders as "permissions: {}"
func NewEmpty() *permission.Permissions {
	return &permission.Permissions{
		Permissions:   make(map[permission.PermissionScope]permission.PermissionLevel),
		ExplicitEmpty: true,
	}
}

// NewFromMap creates a Permissions from a map of scopes to levels
func NewFromMap(perms map[permission.PermissionScope]permission.PermissionLevel) *permission.Permissions {
	if permissionsFactoryLog.Enabled() {
		permissionsFactoryLog.Printf("Creating permissions from map: scope_count=%d", len(perms))
	}
	p := New()
	maps.Copy(p.Permissions, perms)
	return p
}

// NewAllRead creates a Permissions with all: read
func NewAllRead() *permission.Permissions {
	return &permission.Permissions{
		HasAll:   true,
		AllLevel: permission.PermissionRead,
	}
}

// Helper functions for common permission patterns

// NewContentsRead creates permissions with contents: read
func NewContentsRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents: permission.PermissionRead,
	})
}

// NewContentsReadIssuesWrite creates permissions with contents: read and issues: write
func NewContentsReadIssuesWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents: permission.PermissionRead,
		permission.PermissionIssues:   permission.PermissionWrite,
	})
}

// NewActionsWrite creates permissions with actions: write
// This is required for dispatching workflows via workflow_dispatch
func NewActionsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionActions: permission.PermissionWrite,
	})
}

// NewContentsWrite creates permissions with contents: write
func NewContentsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents: permission.PermissionWrite,
	})
}

// NewContentsWritePRWrite creates permissions with contents: write, pull-requests: write
// Used when create-pull-request has fallback-as-issue: false (no issue creation fallback)
func NewContentsWritePRWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:     permission.PermissionWrite,
		permission.PermissionPullRequests: permission.PermissionWrite,
	})
}

// NewContentsWriteIssuesWritePRWrite creates permissions with contents: write, issues: write, pull-requests: write
func NewContentsWriteIssuesWritePRWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:     permission.PermissionWrite,
		permission.PermissionIssues:       permission.PermissionWrite,
		permission.PermissionPullRequests: permission.PermissionWrite,
	})
}

// NewContentsReadDiscussionsWrite creates permissions with contents: read and discussions: write
func NewContentsReadDiscussionsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:    permission.PermissionRead,
		permission.PermissionDiscussions: permission.PermissionWrite,
	})
}

// NewContentsReadPRWrite creates permissions with contents: read and pull-requests: write
func NewContentsReadPRWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:     permission.PermissionRead,
		permission.PermissionPullRequests: permission.PermissionWrite,
	})
}

// NewContentsReadSecurityEventsWrite creates permissions with contents: read and security-events: write
func NewContentsReadSecurityEventsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:       permission.PermissionRead,
		permission.PermissionSecurityEvents: permission.PermissionWrite,
	})
}

// NewContentsReadSecurityEventsWriteActionsRead creates permissions with contents: read, security-events: write, actions: read
func NewContentsReadSecurityEventsWriteActionsRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:       permission.PermissionRead,
		permission.PermissionSecurityEvents: permission.PermissionWrite,
		permission.PermissionActions:        permission.PermissionRead,
	})
}

// NewContentsReadCodeQualityWritePRRead creates permissions with contents: read,
// code-quality: write, pull-requests: read. This is the permission set required by
// actions/upload-code-coverage: code-quality: write to upload the report, and
// pull-requests: read so the action can look up an open PR for push-triggered workflows
// (per its documented requirements).
func NewContentsReadCodeQualityWritePRRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents:     permission.PermissionRead,
		permission.PermissionCodeQuality:  permission.PermissionWrite,
		permission.PermissionPullRequests: permission.PermissionRead,
	})
}

// NewIssuesWrite creates permissions with issues: write only.
// Used for output-only handlers (create-issue, close-issue, etc.) that call the
// issues API without accessing repository file contents.
func NewIssuesWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionIssues: permission.PermissionWrite,
	})
}

// NewIssuesWritePRWrite creates permissions with issues: write and pull-requests: write.
// Used for handlers such as add-labels that operate on both issues and pull requests.
func NewIssuesWritePRWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionIssues:       permission.PermissionWrite,
		permission.PermissionPullRequests: permission.PermissionWrite,
	})
}

// NewDiscussionsWrite creates permissions with discussions: write only.
// Used for discussion-only output handlers (update-discussion, close-discussion).
func NewDiscussionsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionDiscussions: permission.PermissionWrite,
	})
}

// NewIssuesWriteDiscussionsWrite creates permissions with issues: write and discussions: write.
// Used for create-discussion which falls back to issue creation when discussion creation fails.
func NewIssuesWriteDiscussionsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionIssues:      permission.PermissionWrite,
		permission.PermissionDiscussions: permission.PermissionWrite,
	})
}

// NewPRWrite creates permissions with pull-requests: write only.
// Used for pull-request output handlers (add-reviewer, close-pull-request, etc.)
// that call the pull-requests API without accessing repository file contents.
func NewPRWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionPullRequests: permission.PermissionWrite,
	})
}

// NewSecurityEventsWrite creates permissions with security-events: write only.
// Used for the create-code-scanning-alert handler in the safe_outputs job, which writes
// a SARIF file to disk without accessing repository file contents directly.
func NewSecurityEventsWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionSecurityEvents: permission.PermissionWrite,
	})
}

// NewSecurityEventsWriteActionsRead creates permissions with security-events: write and actions: read.
// Used for the autofix-code-scanning-alert handler which triggers the GitHub code-scanning fixes API.
func NewSecurityEventsWriteActionsRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionSecurityEvents: permission.PermissionWrite,
		permission.PermissionActions:        permission.PermissionRead,
	})
}

// NewChecksWrite creates permissions with checks: write only.
// Used for the create-check-run handler which creates check runs via the checks API.
func NewChecksWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionChecks: permission.PermissionWrite,
	})
}

// NewChecksWritePRRead creates permissions with checks: write and pull-requests: read.
// Used when create-check-run has a target configured and must resolve the PR head SHA via the REST API.
func NewChecksWritePRRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionChecks:       permission.PermissionWrite,
		permission.PermissionPullRequests: permission.PermissionRead,
	})
}

// NewOrganizationProjWriteIssuesRead creates permissions with organization-projects: write
// and issues: read. Used for project-management handlers (update-project, create-project) that read
// issue metadata when adding items to projects.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewOrganizationProjWriteIssuesRead() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionOrganizationProj: permission.PermissionWrite,
		permission.PermissionIssues:           permission.PermissionRead,
	})
}

// NewOrganizationProjWrite creates permissions with organization-projects: write only.
// Used for create-project-status-update which only needs to write a project status update.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewOrganizationProjWrite() *permission.Permissions {
	return NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionOrganizationProj: permission.PermissionWrite,
	})
}
