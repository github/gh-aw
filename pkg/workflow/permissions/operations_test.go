//go:build !integration

package permissions

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/permission"
)

func TestNewPermissions(t *testing.T) {
	p := New()
	if p == nil {
		t.Fatal("New() returned nil")
	}
	if p.Shorthand != "" {
		t.Errorf("expected empty shorthand, got %q", p.Shorthand)
	}
	if p.Permissions == nil {
		t.Error("expected permissions map to be initialized")
	}
	if len(p.Permissions) != 0 {
		t.Errorf("expected empty permissions map, got %d entries", len(p.Permissions))
	}
}

func TestNewPermissionsShorthand(t *testing.T) {
	tests := []struct {
		name      string
		fn        func() *permission.Permissions
		shorthand string
	}{
		{"read-all", NewReadAll, "read-all"},
		{"write-all", NewWriteAll, "write-all"},
		{"none", NewNone, "none"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.fn()
			if p.Shorthand != tt.shorthand {
				t.Errorf("expected shorthand %q, got %q", tt.shorthand, p.Shorthand)
			}
		})
	}
}

func TestNewPermissionsFromMap(t *testing.T) {
	perms := map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionContents: permission.PermissionRead,
		permission.PermissionIssues:   permission.PermissionWrite,
	}

	p := NewFromMap(perms)
	if p.Shorthand != "" {
		t.Errorf("expected empty shorthand, got %q", p.Shorthand)
	}
	if len(p.Permissions) != 2 {
		t.Errorf("expected 2 permissions, got %d", len(p.Permissions))
	}

	level, exists := p.Get(permission.PermissionContents)
	if !exists || level != permission.PermissionRead {
		t.Errorf("expected contents: read, got %v (exists: %v)", level, exists)
	}

	level, exists = p.Get(permission.PermissionIssues)
	if !exists || level != permission.PermissionWrite {
		t.Errorf("expected issues: write, got %v (exists: %v)", level, exists)
	}
}

func TestFilterJobLevelPermissions(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectEmpty bool
		contains    []string
		excludes    []string
	}{
		{
			name:        "empty input returns empty",
			input:       "",
			expectEmpty: true,
			contains:    []string{},
			excludes:    []string{},
		},
		{
			name:  "standard permissions are preserved",
			input: "permissions:\n  contents: read\n  issues: write",
			contains: []string{
				"permissions:",
				"  contents: read",
				"  issues: write",
			},
			excludes: []string{},
		},
		{
			name:  "vulnerability-alerts is preserved (GITHUB_TOKEN scope)",
			input: "permissions:\n  contents: read\n  pull-requests: read\n  security-events: read\n  vulnerability-alerts: read",
			contains: []string{
				"permissions:",
				"  contents: read",
				"  pull-requests: read",
				"  security-events: read",
				"  vulnerability-alerts: read",
			},
			excludes: []string{},
		},
		{
			name:  "multiple GitHub App-only scopes are filtered out but vulnerability-alerts is preserved",
			input: "permissions:\n  contents: read\n  issues: write\n  administration: read\n  members: read\n  vulnerability-alerts: read",
			contains: []string{
				"permissions:",
				"  contents: read",
				"  issues: write",
				"  vulnerability-alerts: read",
			},
			excludes: []string{"administration", "members"},
		},
		{
			name:        "only GitHub App-only scopes returns empty string",
			input:       "permissions:\n  members: read",
			expectEmpty: true,
			contains:    []string{},
			excludes:    []string{"members"},
		},
		{
			name:     "shorthand read-all is preserved unchanged",
			input:    "permissions: read-all",
			contains: []string{"permissions: read-all"},
			excludes: []string{},
		},
		{
			name:     "shorthand write-all is preserved unchanged",
			input:    "permissions: write-all",
			contains: []string{"permissions: write-all"},
			excludes: []string{},
		},
		{
			name:     "shorthand none is preserved unchanged",
			input:    "permissions: none",
			contains: []string{"permissions: none"},
			excludes: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := NewParser(tt.input).ToPermissions().ForJob().RenderToYAML()
			if tt.expectEmpty && result != "" {
				t.Errorf("job permissions should return empty string, but got:\n%q", result)
			}
			for _, expected := range tt.contains {
				if !strings.Contains(result, expected) {
					t.Errorf("job permissions should contain %q, but got:\n%q", expected, result)
				}
			}
			for _, excluded := range tt.excludes {
				if strings.Contains(result, excluded) {
					t.Errorf("job permissions should NOT contain %q, but got:\n%q", excluded, result)
				}
			}
		})
	}
}
