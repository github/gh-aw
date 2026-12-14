package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/logger"
)

var permissionsFactoryLog = logger.New("workflow:permissions_factory")

// NewPermissions creates a new Permissions with an empty map
func NewPermissions() *Permissions {
	return &Permissions{
		permissions: make(map[PermissionScope]PermissionLevel),
	}
}

// NewPermissionsReadAll creates a Permissions with read-all shorthand
func NewPermissionsReadAll() *Permissions {
	permissionsFactoryLog.Print("Creating permissions with read-all shorthand")
	return &Permissions{
		shorthand: "read-all",
	}
}

// NewPermissionsWriteAll creates a Permissions with write-all shorthand
func NewPermissionsWriteAll() *Permissions {
	permissionsFactoryLog.Print("Creating permissions with write-all shorthand")
	return &Permissions{
		shorthand: "write-all",
	}
}

// NewPermissionsNone creates a Permissions with none shorthand
func NewPermissionsNone() *Permissions {
	return &Permissions{
		shorthand: "none",
	}
}

// NewPermissionsEmpty creates a Permissions that explicitly renders as "permissions: {}"
func NewPermissionsEmpty() *Permissions {
	return &Permissions{
		permissions:   make(map[PermissionScope]PermissionLevel),
		explicitEmpty: true,
	}
}

// NewPermissionsFromMap creates a Permissions from a map of scopes to levels
func NewPermissionsFromMap(perms map[PermissionScope]PermissionLevel) *Permissions {
	if permissionsFactoryLog.Enabled() {
		permissionsFactoryLog.Printf("Creating permissions from map: scope_count=%d", len(perms))
	}
	p := NewPermissions()
	maps.Copy(p.permissions, perms)
	return p
}

// NewPermissionsAllRead creates a Permissions with all: read
func NewPermissionsAllRead() *Permissions {
	return &Permissions{
		hasAll:   true,
		allLevel: PermissionRead,
	}
}

// Helper functions for common permission patterns

// NewPermissionsContentsRead creates permissions with contents: read
func NewPermissionsContentsRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents: PermissionRead,
	})
}

// NewPermissionsContentsReadIssuesWrite creates permissions with contents: read and issues: write
func NewPermissionsContentsReadIssuesWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents: PermissionRead,
		PermissionIssues:   PermissionWrite,
	})
}

// NewPermissionsActionsWrite creates permissions with actions: write
// This is required for dispatching workflows via workflow_dispatch
func NewPermissionsActionsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionActions: PermissionWrite,
	})
}

// NewPermissionsContentsWrite creates permissions with contents: write
func NewPermissionsContentsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents: PermissionWrite,
	})
}

// NewPermissionsContentsWritePRWrite creates permissions with contents: write, pull-requests: write
// Used when create-pull-request has fallback-as-issue: false (no issue creation fallback)
func NewPermissionsContentsWritePRWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:     PermissionWrite,
		PermissionPullRequests: PermissionWrite,
	})
}

// NewPermissionsContentsWriteIssuesWritePRWrite creates permissions with contents: write, issues: write, pull-requests: write
func NewPermissionsContentsWriteIssuesWritePRWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:     PermissionWrite,
		PermissionIssues:       PermissionWrite,
		PermissionPullRequests: PermissionWrite,
	})
}

// NewPermissionsContentsReadDiscussionsWrite creates permissions with contents: read and discussions: write
func NewPermissionsContentsReadDiscussionsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:    PermissionRead,
		PermissionDiscussions: PermissionWrite,
	})
}

// NewPermissionsContentsReadPRWrite creates permissions with contents: read and pull-requests: write
func NewPermissionsContentsReadPRWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:     PermissionRead,
		PermissionPullRequests: PermissionWrite,
	})
}

// NewPermissionsContentsReadSecurityEventsWrite creates permissions with contents: read and security-events: write
func NewPermissionsContentsReadSecurityEventsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:       PermissionRead,
		PermissionSecurityEvents: PermissionWrite,
	})
}

// NewPermissionsContentsReadSecurityEventsWriteActionsRead creates permissions with contents: read, security-events: write, actions: read
func NewPermissionsContentsReadSecurityEventsWriteActionsRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:       PermissionRead,
		PermissionSecurityEvents: PermissionWrite,
		PermissionActions:        PermissionRead,
	})
}

// NewPermissionsContentsReadCodeQualityWritePRRead creates permissions with contents: read,
// code-quality: write, pull-requests: read. This is the permission set required by
// actions/upload-code-coverage: code-quality: write to upload the report, and
// pull-requests: read so the action can look up an open PR for push-triggered workflows
// (per its documented requirements).
func NewPermissionsContentsReadCodeQualityWritePRRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionContents:     PermissionRead,
		PermissionCodeQuality:  PermissionWrite,
		PermissionPullRequests: PermissionRead,
	})
}

// Clone returns a deep copy of the Permissions object. The clone shares no underlying
// state with the original, so callers can safely call Set() on the clone without
// affecting the original (e.g. when reusing workflow permissions).
func (p *Permissions) Clone() *Permissions {
	if p == nil {
		return NewPermissions()
	}
	clone := &Permissions{
		shorthand:     p.shorthand,
		hasAll:        p.hasAll,
		allLevel:      p.allLevel,
		explicitEmpty: p.explicitEmpty,
		scopeErr:      p.scopeErr,
	}
	if p.permissions != nil {
		clone.permissions = make(map[PermissionScope]PermissionLevel, len(p.permissions))
		maps.Copy(clone.permissions, p.permissions)
	}
	return clone
}

// NewPermissionsIssuesWrite creates permissions with issues: write only.
// Used for output-only handlers (create-issue, close-issue, etc.) that call the
// issues API without accessing repository file contents.
func NewPermissionsIssuesWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues: PermissionWrite,
	})
}

// NewPermissionsIssuesWritePRWrite creates permissions with issues: write and pull-requests: write.
// Used for handlers such as add-labels that operate on both issues and pull requests.
func NewPermissionsIssuesWritePRWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues:       PermissionWrite,
		PermissionPullRequests: PermissionWrite,
	})
}

// NewPermissionsDiscussionsWrite creates permissions with discussions: write only.
// Used for discussion-only output handlers (update-discussion, close-discussion).
func NewPermissionsDiscussionsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionDiscussions: PermissionWrite,
	})
}

// NewPermissionsIssuesWriteDiscussionsWrite creates permissions with issues: write and discussions: write.
// Used for create-discussion which falls back to issue creation when discussion creation fails.
func NewPermissionsIssuesWriteDiscussionsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues:      PermissionWrite,
		PermissionDiscussions: PermissionWrite,
	})
}

// NewPermissionsPRWrite creates permissions with pull-requests: write only.
// Used for pull-request output handlers (add-reviewer, close-pull-request, etc.)
// that call the pull-requests API without accessing repository file contents.
func NewPermissionsPRWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionPullRequests: PermissionWrite,
	})
}

// NewPermissionsSecurityEventsWrite creates permissions with security-events: write only.
// Used for the create-code-scanning-alert handler in the safe_outputs job, which writes
// a SARIF file to disk without accessing repository file contents directly.
func NewPermissionsSecurityEventsWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionSecurityEvents: PermissionWrite,
	})
}

// NewPermissionsSecurityEventsWriteActionsRead creates permissions with security-events: write and actions: read.
// Used for the autofix-code-scanning-alert handler which triggers the GitHub code-scanning fixes API.
func NewPermissionsSecurityEventsWriteActionsRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionSecurityEvents: PermissionWrite,
		PermissionActions:        PermissionRead,
	})
}

// NewPermissionsChecksWrite creates permissions with checks: write only.
// Used for the create-check-run handler which creates check runs via the checks API.
func NewPermissionsChecksWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionChecks: PermissionWrite,
	})
}

// NewPermissionsChecksWritePRRead creates permissions with checks: write and pull-requests: read.
// Used when create-check-run has a target configured and must resolve the PR head SHA via the REST API.
func NewPermissionsChecksWritePRRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionChecks:       PermissionWrite,
		PermissionPullRequests: PermissionRead,
	})
}

// NewPermissionsOrganizationProjWriteIssuesRead creates permissions with organization-projects: write
// and issues: read. Used for project-management handlers (update-project, create-project) that read
// issue metadata when adding items to projects.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewPermissionsOrganizationProjWriteIssuesRead() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionOrganizationProj: PermissionWrite,
		PermissionIssues:           PermissionRead,
	})
}

// NewPermissionsOrganizationProjWrite creates permissions with organization-projects: write only.
// Used for create-project-status-update which only needs to write a project status update.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewPermissionsOrganizationProjWrite() *Permissions {
	return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
		PermissionOrganizationProj: PermissionWrite,
	})
}
