//go:build !integration

package permissions

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func TestPermissionsRenderToYAML(t *testing.T) {
	tests := []struct {
		name        string
		permissions *model.Permissions
		want        string
	}{
		{
			name:        "nil permissions",
			permissions: nil,
			want:        "",
		},
		{
			name:        "read-all shorthand",
			permissions: NewReadAll(),
			want:        "permissions: read-all",
		},
		{
			name:        "write-all shorthand",
			permissions: NewWriteAll(),
			want:        "permissions: write-all",
		},
		{
			name:        "empty permissions",
			permissions: New(),
			want:        "",
		},
		{
			name: "single permission",
			permissions: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionRead,
			}),
			want: "permissions:\n      contents: read",
		},
		{
			name: "multiple permissions - sorted",
			permissions: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionIssues:       model.PermissionWrite,
				model.PermissionContents:     model.PermissionRead,
				model.PermissionPullRequests: model.PermissionWrite,
			}),
			want: "permissions:\n      contents: read\n      issues: write\n      pull-requests: write",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.permissions.RenderToYAML()
			if got != tt.want {
				t.Errorf("RenderToYAML() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPermissions_AllReadWithIdTokenWrite(t *testing.T) {
	// Test that "all: read" with "id-token: write" works as expected
	// id-token is special because it only supports write and none, not read

	// Create permissions with all: read and id-token: write
	perms := &model.Permissions{
		HasAll:   true,
		AllLevel: model.PermissionRead,
		Permissions: map[model.PermissionScope]model.PermissionLevel{
			model.PermissionIdToken: model.PermissionWrite,
		},
	}

	// Test that all normal scopes have read access
	// Note: discussions is NOT included in all: read expansion by default
	// (to support GitHub Enterprise where discussions may not be available)
	normalScopes := []model.PermissionScope{
		model.PermissionActions, model.PermissionAttestations, model.PermissionChecks, model.PermissionContents,
		model.PermissionDeployments, model.PermissionIssues, model.PermissionPackages,
		model.PermissionPages, model.PermissionPullRequests, model.PermissionRepositoryProj,
		model.PermissionSecurityEvents, model.PermissionStatuses, model.PermissionModels,
	}

	for _, scope := range normalScopes {
		level, allowed := perms.Get(scope)
		if !allowed || level != model.PermissionRead {
			t.Errorf("scope %s should have read access, got allowed=%v, level=%s", scope, allowed, level)
		}
	}

	// Test that id-token has write access (explicit override)
	level, allowed := perms.Get(model.PermissionIdToken)
	if !allowed || level != model.PermissionWrite {
		t.Errorf("id-token should have write access, got allowed=%v, level=%s", allowed, level)
	}

	// Test that id-token does NOT get read access from all: read
	// This should return false because id-token doesn't support read
	if level, allowed := perms.Get(model.PermissionIdToken); allowed && level == model.PermissionRead {
		t.Errorf("id-token should NOT have read access from all: read")
	}

	// Test YAML rendering excludes id-token: read but includes id-token: write
	yaml := perms.RenderToYAML()

	// Should contain all normal scopes with read access
	// Note: discussions is NOT included in all: read expansion by default
	expectedLines := []string{
		"      actions: read",
		"      attestations: read",
		"      checks: read",
		"      contents: read",
		"      deployments: read",
		"      issues: read",
		"      packages: read",
		"      pages: read",
		"      pull-requests: read",
		"      repository-projects: read",
		"      security-events: read",
		"      statuses: read",
		"      models: read",
		"      id-token: write", // explicit override
	}

	for _, expected := range expectedLines {
		if !strings.Contains(yaml, expected) {
			t.Errorf("YAML should contain %q, but got:\n%s", expected, yaml)
		}
	}

	// Should NOT contain id-token: read
	if strings.Contains(yaml, "id-token: read") {
		t.Errorf("YAML should NOT contain 'id-token: read', but got:\n%s", yaml)
	}

	// Should NOT contain discussions: read (not included in all: read expansion)
	if strings.Contains(yaml, "discussions: read") {
		t.Errorf("YAML should NOT contain 'discussions: read' from all:read expansion, but got:\n%s", yaml)
	}
}

func TestPermissions_AllReadRenderToYAML(t *testing.T) {
	tests := []struct {
		name        string
		perms       *model.Permissions
		contains    []string // Check that output contains these lines
		notContains []string // Check that output does NOT contain these lines
	}{
		{
			name:  "all: read expands to individual permissions",
			perms: NewAllRead(),
			contains: []string{
				"permissions:",
				"      actions: read",
				"      attestations: read",
				"      checks: read",
				"      contents: read",
				"      deployments: read",
				"      issues: read",
				"      models: read",
				"      packages: read",
				"      pages: read",
				"      pull-requests: read",
				"      repository-projects: read",
				"      security-events: read",
				"      statuses: read",
			},
			notContains: []string{
				"      discussions: read", // Should NOT be included in all: read expansion (GitHub Enterprise compatibility)
			},
		},
		{
			name: "all: read with explicit override - write overrides read",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionContents, model.PermissionWrite)
				return p
			}(),
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: write", // Overridden to write
				"      issues: read",
			},
			notContains: []string{
				"      contents: read", // Should NOT contain contents: read when explicitly set to write
			},
		},
		{
			name: "all: read with multiple explicit overrides",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionContents, model.PermissionWrite)
				p.Set(model.PermissionIssues, model.PermissionWrite)
				return p
			}(),
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: write",
				"      issues: write",
				"      packages: read",
			},
			notContains: []string{
				"      contents: read", // Should NOT contain contents: read
				"      issues: read",   // Should NOT contain issues: read
			},
		},
		{
			name: "all: read with id-token: write - id-token should be excluded from all: read expansion but included when explicitly set to write",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionIdToken, model.PermissionWrite)
				return p
			}(),
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: read",
				"      id-token: write", // Explicitly set to write
				"      issues: read",
			},
			notContains: []string{
				"      id-token: read", // Should NOT contain id-token: read (not supported)
			},
		},
		{
			name:  "all: read excludes id-token since it doesn't support read level",
			perms: NewAllRead(),
			contains: []string{
				"permissions:",
				"      actions: read",
				"      attestations: read",
				"      checks: read",
				"      contents: read",
				"      deployments: read",
				"      issues: read",
				"      models: read",
				"      packages: read",
				"      pages: read",
				"      pull-requests: read",
				"      repository-projects: read",
				"      security-events: read",
				"      statuses: read",
			},
			notContains: []string{
				"      id-token: read",    // Should NOT be included since id-token doesn't support read
				"      discussions: read", // Should NOT be included (GitHub Enterprise compatibility)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.perms.RenderToYAML()
			for _, expected := range tt.contains {
				if !strings.Contains(result, expected) {
					t.Errorf("RenderToYAML() should contain %q, but got:\n%s", expected, result)
				}
			}
			for _, notExpected := range tt.notContains {
				if strings.Contains(result, notExpected) {
					t.Errorf("RenderToYAML() should NOT contain %q, but got:\n%s", notExpected, result)
				}
			}
		})
	}
}

func TestPermissions_MetadataExcluded(t *testing.T) {
	tests := []struct {
		name        string
		perms       *model.Permissions
		contains    []string
		notContains []string
	}{
		{
			name: "metadata permission should be excluded from YAML output",
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionRead,
				model.PermissionMetadata: model.PermissionRead,
				model.PermissionIssues:   model.PermissionWrite,
			}),
			contains: []string{
				"permissions:",
				"      contents: read",
				"      issues: write",
			},
			notContains: []string{
				"metadata",
			},
		},
		{
			name:  "all: read should expand without metadata",
			perms: NewAllRead(),
			contains: []string{
				"permissions:",
				"      contents: read",
				"      issues: read",
			},
			notContains: []string{
				"metadata",
			},
		},
		{
			name: "metadata: write should also be excluded",
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionRead,
				model.PermissionMetadata: model.PermissionWrite,
			}),
			contains: []string{
				"permissions:",
				"      contents: read",
			},
			notContains: []string{
				"metadata",
			},
		},
		{
			name: "only metadata permission should render empty permissions",
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionMetadata: model.PermissionRead,
			}),
			contains:    []string{},
			notContains: []string{"metadata"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.perms.RenderToYAML()
			for _, expected := range tt.contains {
				if !strings.Contains(result, expected) {
					t.Errorf("RenderToYAML() should contain %q, but got:\n%s", expected, result)
				}
			}
			for _, notExpected := range tt.notContains {
				if strings.Contains(result, notExpected) {
					t.Errorf("RenderToYAML() should NOT contain %q, but got:\n%s", notExpected, result)
				}
			}
		})
	}
}

func TestGitHubAppOnlyPermissionsRenderToYAML(t *testing.T) {
	tests := []struct {
		name          string
		permissions   *model.Permissions
		expectEmpty   bool
		shouldContain []string
		shouldSkip    []string
	}{
		{
			name: "members permission is skipped in GitHub Actions YAML",
			permissions: func() *model.Permissions {
				p := New()
				p.Set(model.PermissionMembers, model.PermissionRead)
				return p
			}(),
			shouldSkip: []string{"members: read"},
		},
		{
			name: "administration permission is skipped in GitHub Actions YAML",
			permissions: func() *model.Permissions {
				p := New()
				p.Set(model.PermissionAdministration, model.PermissionRead)
				return p
			}(),
			shouldSkip: []string{"administration: read"},
		},
		{
			name: "only App-only scopes returns empty string (not bare 'permissions:')",
			permissions: func() *model.Permissions {
				p := New()
				p.Set(model.PermissionMembers, model.PermissionRead)
				p.Set(model.PermissionAdministration, model.PermissionRead)
				return p
			}(),
			expectEmpty: true,
			shouldSkip:  []string{"members: read", "administration: read", "permissions:"},
		},
		{
			name: "contents permission IS included in GitHub Actions YAML",
			permissions: func() *model.Permissions {
				p := New()
				p.Set(model.PermissionContents, model.PermissionRead)
				return p
			}(),
			shouldContain: []string{"contents: read"},
		},
		{
			name: "mixed permissions - only Actions scopes rendered",
			permissions: func() *model.Permissions {
				p := New()
				p.Set(model.PermissionContents, model.PermissionRead)
				p.Set(model.PermissionIssues, model.PermissionRead)
				p.Set(model.PermissionMembers, model.PermissionRead)
				p.Set(model.PermissionAdministration, model.PermissionRead)
				return p
			}(),
			shouldContain: []string{"contents: read", "issues: read"},
			shouldSkip:    []string{"members: read", "administration: read"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			yaml := tt.permissions.RenderToYAML()

			if tt.expectEmpty && yaml != "" {
				t.Errorf("Expected empty YAML output but got:\n%s", yaml)
			}

			for _, expected := range tt.shouldContain {
				if !strings.Contains(yaml, expected) {
					t.Errorf("Expected YAML to contain %q, but got:\n%s", expected, yaml)
				}
			}

			for _, notExpected := range tt.shouldSkip {
				if strings.Contains(yaml, notExpected) {
					t.Errorf("Expected YAML to NOT contain %q, but got:\n%s", notExpected, yaml)
				}
			}
		})
	}
}
