//go:build !integration

package permissions_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSpec_Permissions_ContentsWritePRWrite validates the documented permission combination
// for permissions.NewContentsWritePRWrite as described in the workflow package README.md.
// Spec: "permissions.NewContentsWritePRWrite — contents:write + pull-requests:write"
func TestSpec_Permissions_ContentsWritePRWrite(t *testing.T) {
	p := permissions.NewContentsWritePRWrite()
	require.NotNil(t, p, "permissions.NewContentsWritePRWrite must return a non-nil Permissions")

	level, ok := p.Get(permission.PermissionContents)
	assert.True(t, ok, "contents scope must be present")
	assert.Equal(t, permission.PermissionWrite, level, "contents must be write")

	level, ok = p.Get(permission.PermissionPullRequests)
	assert.True(t, ok, "pull-requests scope must be present")
	assert.Equal(t, permission.PermissionWrite, level, "pull-requests must be write")
}

// TestSpec_Permissions_ContentsWriteIssuesWritePRWrite validates the documented permission combination.
// Spec: "permissions.NewContentsWriteIssuesWritePRWrite — contents:write + issues:write + pull-requests:write"
func TestSpec_Permissions_ContentsWriteIssuesWritePRWrite(t *testing.T) {
	p := permissions.NewContentsWriteIssuesWritePRWrite()
	require.NotNil(t, p, "permissions.NewContentsWriteIssuesWritePRWrite must return a non-nil Permissions")

	contentsLevel, ok := p.Get(permission.PermissionContents)
	assert.True(t, ok, "contents scope must be present")
	assert.Equal(t, permission.PermissionWrite, contentsLevel, "contents must be write")

	issuesLevel, ok := p.Get(permission.PermissionIssues)
	assert.True(t, ok, "issues scope must be present")
	assert.Equal(t, permission.PermissionWrite, issuesLevel, "issues must be write")

	prLevel, ok := p.Get(permission.PermissionPullRequests)
	assert.True(t, ok, "pull-requests scope must be present")
	assert.Equal(t, permission.PermissionWrite, prLevel, "pull-requests must be write")
}

// TestSpec_Permissions_ContentsReadDiscussionsWrite validates the documented permission combination.
// Spec: "permissions.NewContentsReadDiscussionsWrite — contents:read + discussions:write"
func TestSpec_Permissions_ContentsReadDiscussionsWrite(t *testing.T) {
	p := permissions.NewContentsReadDiscussionsWrite()
	require.NotNil(t, p, "permissions.NewContentsReadDiscussionsWrite must return a non-nil Permissions")

	contentsLevel, ok := p.Get(permission.PermissionContents)
	assert.True(t, ok, "contents scope must be present")
	assert.Equal(t, permission.PermissionRead, contentsLevel, "contents must be read")

	discussionsLevel, ok := p.Get(permission.PermissionDiscussions)
	assert.True(t, ok, "discussions scope must be present")
	assert.Equal(t, permission.PermissionWrite, discussionsLevel, "discussions must be write")
}

// TestSpec_Permissions_ContentsReadPRWrite validates the documented permission combination.
// Spec: "permissions.NewContentsReadPRWrite — contents:read + pull-requests:write"
func TestSpec_Permissions_ContentsReadPRWrite(t *testing.T) {
	p := permissions.NewContentsReadPRWrite()
	require.NotNil(t, p, "permissions.NewContentsReadPRWrite must return a non-nil Permissions")

	contentsLevel, ok := p.Get(permission.PermissionContents)
	assert.True(t, ok, "contents scope must be present")
	assert.Equal(t, permission.PermissionRead, contentsLevel, "contents must be read")

	prLevel, ok := p.Get(permission.PermissionPullRequests)
	assert.True(t, ok, "pull-requests scope must be present")
	assert.Equal(t, permission.PermissionWrite, prLevel, "pull-requests must be write")
}

// TestSpec_Permissions_ContentsReadSecurityEventsWrite validates the documented permission combination.
// Spec: "permissions.NewContentsReadSecurityEventsWrite — contents:read + security-events:write"
func TestSpec_Permissions_ContentsReadSecurityEventsWrite(t *testing.T) {
	p := permissions.NewContentsReadSecurityEventsWrite()
	require.NotNil(t, p, "permissions.NewContentsReadSecurityEventsWrite must return a non-nil Permissions")

	contentsLevel, ok := p.Get(permission.PermissionContents)
	assert.True(t, ok, "contents scope must be present")
	assert.Equal(t, permission.PermissionRead, contentsLevel, "contents must be read")

	secLevel, ok := p.Get(permission.PermissionSecurityEvents)
	assert.True(t, ok, "security-events scope must be present")
	assert.Equal(t, permission.PermissionWrite, secLevel, "security-events must be write")
}
