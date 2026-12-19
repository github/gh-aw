package permissions

import (
	"maps"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var permissionsFactoryLog = logger.New("workflow:permissions_factory")

func New() *model.Permissions { return model.NewPermissions() }

// NewReadAll creates a Permissions with read-all shorthand
func NewReadAll() *model.Permissions {
	permissionsFactoryLog.Print("Creating permissions with read-all shorthand")
	return &model.Permissions{
		Shorthand: "read-all",
	}
}

// NewWriteAll creates a Permissions with write-all shorthand
func NewWriteAll() *model.Permissions {
	permissionsFactoryLog.Print("Creating permissions with write-all shorthand")
	return &model.Permissions{
		Shorthand: "write-all",
	}
}

// NewNone creates a Permissions with none shorthand
func NewNone() *model.Permissions {
	return &model.Permissions{
		Shorthand: "none",
	}
}

// NewEmpty creates a Permissions that explicitly renders as "permissions: {}"
func NewEmpty() *model.Permissions {
	return &model.Permissions{
		Permissions:   make(map[model.PermissionScope]model.PermissionLevel),
		ExplicitEmpty: true,
	}
}

// NewFromMap creates a Permissions from a map of scopes to levels
func NewFromMap(perms map[model.PermissionScope]model.PermissionLevel) *model.Permissions {
	if permissionsFactoryLog.Enabled() {
		permissionsFactoryLog.Printf("Creating permissions from map: scope_count=%d", len(perms))
	}
	p := New()
	maps.Copy(p.Permissions, perms)
	return p
}

// NewAllRead creates a Permissions with all: read
func NewAllRead() *model.Permissions {
	return &model.Permissions{
		HasAll:   true,
		AllLevel: model.PermissionRead,
	}
}

// Helper functions for common permission patterns

// NewContentsRead creates permissions with contents: read
func NewContentsRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents: model.PermissionRead,
	})
}

// NewContentsReadIssuesWrite creates permissions with contents: read and issues: write
func NewContentsReadIssuesWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents: model.PermissionRead,
		model.PermissionIssues:   model.PermissionWrite,
	})
}

// NewActionsWrite creates permissions with actions: write
// This is required for dispatching workflows via workflow_dispatch
func NewActionsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionActions: model.PermissionWrite,
	})
}

// NewContentsWrite creates permissions with contents: write
func NewContentsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents: model.PermissionWrite,
	})
}

// NewContentsWritePRWrite creates permissions with contents: write, pull-requests: write
// Used when create-pull-request has fallback-as-issue: false (no issue creation fallback)
func NewContentsWritePRWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:     model.PermissionWrite,
		model.PermissionPullRequests: model.PermissionWrite,
	})
}

// NewContentsWriteIssuesWritePRWrite creates permissions with contents: write, issues: write, pull-requests: write
func NewContentsWriteIssuesWritePRWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:     model.PermissionWrite,
		model.PermissionIssues:       model.PermissionWrite,
		model.PermissionPullRequests: model.PermissionWrite,
	})
}

// NewContentsReadDiscussionsWrite creates permissions with contents: read and discussions: write
func NewContentsReadDiscussionsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:    model.PermissionRead,
		model.PermissionDiscussions: model.PermissionWrite,
	})
}

// NewContentsReadPRWrite creates permissions with contents: read and pull-requests: write
func NewContentsReadPRWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:     model.PermissionRead,
		model.PermissionPullRequests: model.PermissionWrite,
	})
}

// NewContentsReadSecurityEventsWrite creates permissions with contents: read and security-events: write
func NewContentsReadSecurityEventsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:       model.PermissionRead,
		model.PermissionSecurityEvents: model.PermissionWrite,
	})
}

// NewContentsReadSecurityEventsWriteActionsRead creates permissions with contents: read, security-events: write, actions: read
func NewContentsReadSecurityEventsWriteActionsRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:       model.PermissionRead,
		model.PermissionSecurityEvents: model.PermissionWrite,
		model.PermissionActions:        model.PermissionRead,
	})
}

// NewContentsReadCodeQualityWritePRRead creates permissions with contents: read,
// code-quality: write, pull-requests: read. This is the permission set required by
// actions/upload-code-coverage: code-quality: write to upload the report, and
// pull-requests: read so the action can look up an open PR for push-triggered workflows
// (per its documented requirements).
func NewContentsReadCodeQualityWritePRRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents:     model.PermissionRead,
		model.PermissionCodeQuality:  model.PermissionWrite,
		model.PermissionPullRequests: model.PermissionRead,
	})
}

// NewIssuesWrite creates permissions with issues: write only.
// Used for output-only handlers (create-issue, close-issue, etc.) that call the
// issues API without accessing repository file contents.
func NewIssuesWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionIssues: model.PermissionWrite,
	})
}

// NewIssuesWritePRWrite creates permissions with issues: write and pull-requests: write.
// Used for handlers such as add-labels that operate on both issues and pull requests.
func NewIssuesWritePRWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionIssues:       model.PermissionWrite,
		model.PermissionPullRequests: model.PermissionWrite,
	})
}

// NewDiscussionsWrite creates permissions with discussions: write only.
// Used for discussion-only output handlers (update-discussion, close-discussion).
func NewDiscussionsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionDiscussions: model.PermissionWrite,
	})
}

// NewIssuesWriteDiscussionsWrite creates permissions with issues: write and discussions: write.
// Used for create-discussion which falls back to issue creation when discussion creation fails.
func NewIssuesWriteDiscussionsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionIssues:      model.PermissionWrite,
		model.PermissionDiscussions: model.PermissionWrite,
	})
}

// NewPRWrite creates permissions with pull-requests: write only.
// Used for pull-request output handlers (add-reviewer, close-pull-request, etc.)
// that call the pull-requests API without accessing repository file contents.
func NewPRWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionPullRequests: model.PermissionWrite,
	})
}

// NewSecurityEventsWrite creates permissions with security-events: write only.
// Used for the create-code-scanning-alert handler in the safe_outputs job, which writes
// a SARIF file to disk without accessing repository file contents directly.
func NewSecurityEventsWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionSecurityEvents: model.PermissionWrite,
	})
}

// NewSecurityEventsWriteActionsRead creates permissions with security-events: write and actions: read.
// Used for the autofix-code-scanning-alert handler which triggers the GitHub code-scanning fixes API.
func NewSecurityEventsWriteActionsRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionSecurityEvents: model.PermissionWrite,
		model.PermissionActions:        model.PermissionRead,
	})
}

// NewChecksWrite creates permissions with checks: write only.
// Used for the create-check-run handler which creates check runs via the checks API.
func NewChecksWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionChecks: model.PermissionWrite,
	})
}

// NewChecksWritePRRead creates permissions with checks: write and pull-requests: read.
// Used when create-check-run has a target configured and must resolve the PR head SHA via the REST API.
func NewChecksWritePRRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionChecks:       model.PermissionWrite,
		model.PermissionPullRequests: model.PermissionRead,
	})
}

// NewOrganizationProjWriteIssuesRead creates permissions with organization-projects: write
// and issues: read. Used for project-management handlers (update-project, create-project) that read
// issue metadata when adding items to projects.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewOrganizationProjWriteIssuesRead() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionOrganizationProj: model.PermissionWrite,
		model.PermissionIssues:           model.PermissionRead,
	})
}

// NewOrganizationProjWrite creates permissions with organization-projects: write only.
// Used for create-project-status-update which only needs to write a project status update.
// Note: organization-projects is only valid for GitHub App tokens, not workflow permissions.
func NewOrganizationProjWrite() *model.Permissions {
	return NewFromMap(map[model.PermissionScope]model.PermissionLevel{
		model.PermissionOrganizationProj: model.PermissionWrite,
	})
}
