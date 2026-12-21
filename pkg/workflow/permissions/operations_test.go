//go:build !integration

package permissions

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/assert"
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

func TestPermissionsSet(t *testing.T) {
	p := New()
	p.Set(permission.PermissionContents, permission.PermissionRead)

	level, exists := p.Get(permission.PermissionContents)
	if !exists || level != permission.PermissionRead {
		t.Errorf("expected contents: read, got %v (exists: %v)", level, exists)
	}

	// Test setting on shorthand converts to map
	p2 := NewReadAll()
	p2.Set(permission.PermissionIssues, permission.PermissionWrite)
	if p2.Shorthand != "" {
		t.Error("expected shorthand to be cleared after Set")
	}
	level, exists = p2.Get(permission.PermissionIssues)
	if !exists || level != permission.PermissionWrite {
		t.Errorf("expected issues: write, got %v (exists: %v)", level, exists)
	}

	p3 := NewAllRead()
	p3.Set(permission.PermissionCopilotRequests, permission.PermissionWrite)
	if _, exists := p3.Get(permission.PermissionIdToken); exists {
		t.Error("expected id-token to be excluded when converting all: read to explicit map")
	}
	if yaml := p3.RenderToYAML(); strings.Contains(yaml, "id-token: read") {
		t.Errorf("RenderToYAML() should not contain id-token: read, got:\n%s", yaml)
	}
}

// TestPermissionsSetPreservesShorthandPermissions verifies that calling Set() on a Permissions
// with a shorthand value (read-all, write-all, none) preserves the shorthand-implied permissions
// instead of discarding them. This is the regression test for the bug where adding
// copilot-requests: write to a read-all workflow dropped all other read permissions.
func TestPermissionsSetPreservesShorthandPermissions(t *testing.T) {
	tests := []struct {
		name            string
		base            *permission.Permissions
		setScope        permission.PermissionScope
		setLevel        permission.PermissionLevel
		checkScope      permission.PermissionScope
		wantPreserved   permission.PermissionLevel
		wantPreservedOK bool
	}{
		{
			name:            "read-all: adding write scope preserves contents: read",
			base:            NewReadAll(),
			setScope:        permission.PermissionCopilotRequests,
			setLevel:        permission.PermissionWrite,
			checkScope:      permission.PermissionContents,
			wantPreserved:   permission.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "read-all: adding write scope preserves issues: read",
			base:            NewReadAll(),
			setScope:        permission.PermissionCopilotRequests,
			setLevel:        permission.PermissionWrite,
			checkScope:      permission.PermissionIssues,
			wantPreserved:   permission.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "read-all: adding write scope preserves pull-requests: read",
			base:            NewReadAll(),
			setScope:        permission.PermissionCopilotRequests,
			setLevel:        permission.PermissionWrite,
			checkScope:      permission.PermissionPullRequests,
			wantPreserved:   permission.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "write-all: adding extra write scope preserves contents: write",
			base:            NewWriteAll(),
			setScope:        permission.PermissionCopilotRequests,
			setLevel:        permission.PermissionWrite,
			checkScope:      permission.PermissionContents,
			wantPreserved:   permission.PermissionWrite,
			wantPreservedOK: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.base.Set(tt.setScope, tt.setLevel)

			// Verify the newly set scope
			gotNew, existsNew := tt.base.Get(tt.setScope)
			if !existsNew || gotNew != tt.setLevel {
				t.Errorf("Set scope %s: got %v (exists=%v), want %v", tt.setScope, gotNew, existsNew, tt.setLevel)
			}

			// Verify the preserved scope
			gotPrev, existsPrev := tt.base.Get(tt.checkScope)
			if existsPrev != tt.wantPreservedOK || gotPrev != tt.wantPreserved {
				t.Errorf("Preserved scope %s: got %v (exists=%v), want %v (exists=%v)",
					tt.checkScope, gotPrev, existsPrev, tt.wantPreserved, tt.wantPreservedOK)
			}
		})
	}
}

func TestPermissionsScopeExpansion(t *testing.T) {
	shorthands := map[permission.PermissionLevel]string{
		permission.PermissionRead:  "read-all",
		permission.PermissionWrite: "write-all",
		permission.PermissionNone:  "none",
	}
	operations := []struct {
		name   string
		expand func(*permission.Permissions, permission.PermissionLevel)
	}{
		{"set shorthand", func(p *permission.Permissions, level permission.PermissionLevel) {
			p.Shorthand = shorthands[level]
			p.Set(permission.PermissionCopilotRequests, permission.PermissionWrite)
		}},
		{"set all", func(p *permission.Permissions, level permission.PermissionLevel) {
			p.HasAll, p.AllLevel = true, level
			p.Set(permission.PermissionCopilotRequests, permission.PermissionWrite)
		}},
		{"merge receiver all", func(p *permission.Permissions, level permission.PermissionLevel) {
			p.HasAll, p.AllLevel = true, level
			p.Merge(New())
		}},
		{"merge other all", func(p *permission.Permissions, level permission.PermissionLevel) {
			p.Merge(&permission.Permissions{HasAll: true, AllLevel: level})
		}},
		{"merge other shorthand", func(p *permission.Permissions, level permission.PermissionLevel) {
			p.Merge(&permission.Permissions{Shorthand: shorthands[level]})
		}},
	}

	for _, operation := range operations {
		for _, level := range []permission.PermissionLevel{permission.PermissionRead, permission.PermissionWrite, permission.PermissionNone} {
			t.Run(operation.name+"/"+string(level), func(t *testing.T) {
				p := NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
					permission.PermissionContents: permission.PermissionNone,
					permission.PermissionIssues:   permission.PermissionWrite,
				})
				operation.expand(p, level)

				if p.Shorthand != "" || p.HasAll || p.AllLevel != "" {
					t.Errorf("expected explicit permissions, got shorthand=%q hasAll=%v allLevel=%q", p.Shorthand, p.HasAll, p.AllLevel)
				}
				for _, scope := range TokenScopes() {
					want, wantExists := level, true
					switch scope {
					case permission.PermissionContents:
						if operation.name != "merge other all" {
							want = permission.PermissionNone
						}
					case permission.PermissionIssues:
						want = permission.PermissionWrite
					default:
						if (scope == permission.PermissionIdToken && level == permission.PermissionRead) ||
							(operation.name == "merge other shorthand" && level == permission.PermissionNone) {
							want, wantExists = "", false
						}
					}
					if got, exists := p.GetExplicit(scope); got != want || exists != wantExists {
						t.Errorf("%s: got %q (exists=%v), want %q (exists=%v)", scope, got, exists, want, wantExists)
					}
				}
			})
		}
	}

	t.Run("preserve explicit id-token during read expansion", func(t *testing.T) {
		for _, operation := range operations {
			t.Run(operation.name, func(t *testing.T) {
				p := NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
					permission.PermissionIdToken: permission.PermissionWrite,
				})
				operation.expand(p, permission.PermissionRead)
				if got, exists := p.GetExplicit(permission.PermissionIdToken); !exists || got != permission.PermissionWrite {
					t.Errorf("expected explicit id-token: write, got %q (exists=%v)", got, exists)
				}
			})
		}
	})
}

func TestPermissionsGet(t *testing.T) {
	tests := []struct {
		name        string
		permissions *permission.Permissions
		scope       permission.PermissionScope
		wantLevel   permission.PermissionLevel
		wantExists  bool
	}{
		{
			name:        "read-all shorthand",
			permissions: NewReadAll(),
			scope:       permission.PermissionContents,
			wantLevel:   permission.PermissionRead,
			wantExists:  true,
		},
		{
			name:        "write-all shorthand",
			permissions: NewWriteAll(),
			scope:       permission.PermissionIssues,
			wantLevel:   permission.PermissionWrite,
			wantExists:  true,
		},
		{
			name:        "none shorthand",
			permissions: NewNone(),
			scope:       permission.PermissionContents,
			wantLevel:   permission.PermissionNone,
			wantExists:  true,
		},
		{
			name: "specific permission",
			permissions: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents: permission.PermissionRead,
			}),
			scope:      permission.PermissionContents,
			wantLevel:  permission.PermissionRead,
			wantExists: true,
		},
		{
			name:        "non-existent permission",
			permissions: New(),
			scope:       permission.PermissionContents,
			wantLevel:   "",
			wantExists:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			level, exists := tt.permissions.Get(tt.scope)
			if exists != tt.wantExists {
				t.Errorf("Get() exists = %v, want %v", exists, tt.wantExists)
			}
			if level != tt.wantLevel {
				t.Errorf("Get() level = %v, want %v", level, tt.wantLevel)
			}
		})
	}
}

func TestPermissionsMerge(t *testing.T) {
	tests := []struct {
		name   string
		base   *permission.Permissions
		merge  *permission.Permissions
		want   map[permission.PermissionScope]permission.PermissionLevel
		wantSH string
	}{
		// Map-to-Map merges
		{
			name:  "merge two maps - write overrides read",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite},
		},
		{
			name:  "merge two maps - read doesn't override write",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite},
		},
		{
			name:  "merge two maps - different scopes",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite}),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents: permission.PermissionRead,
				permission.PermissionIssues:   permission.PermissionWrite,
			},
		},
		{
			name: "merge two maps - multiple scopes with conflicts",
			base: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:     permission.PermissionRead,
				permission.PermissionIssues:       permission.PermissionWrite,
				permission.PermissionPullRequests: permission.PermissionRead,
			}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:    permission.PermissionWrite,
				permission.PermissionIssues:      permission.PermissionRead,
				permission.PermissionDiscussions: permission.PermissionWrite,
			}),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:     permission.PermissionWrite, // write wins
				permission.PermissionIssues:       permission.PermissionWrite, // write preserved
				permission.PermissionPullRequests: permission.PermissionRead,  // kept from base
				permission.PermissionDiscussions:  permission.PermissionWrite, // added from merge
			},
		},
		{
			name:  "merge two maps - none overrides read",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionNone}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead},
		},
		{
			name:  "merge two maps - none overrides none",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionNone}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionNone}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionNone},
		},
		{
			name:  "merge two maps - write overrides none",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionNone}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite},
		},
		{
			name: "merge two maps - all permission scopes",
			base: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionActions:     permission.PermissionRead,
				permission.PermissionChecks:      permission.PermissionRead,
				permission.PermissionContents:    permission.PermissionRead,
				permission.PermissionDeployments: permission.PermissionRead,
				permission.PermissionDiscussions: permission.PermissionRead,
				permission.PermissionIssues:      permission.PermissionRead,
				permission.PermissionPackages:    permission.PermissionRead,
			}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionPages:          permission.PermissionWrite,
				permission.PermissionPullRequests:   permission.PermissionWrite,
				permission.PermissionRepositoryProj: permission.PermissionWrite,
				permission.PermissionSecurityEvents: permission.PermissionWrite,
				permission.PermissionStatuses:       permission.PermissionWrite,
				permission.PermissionModels:         permission.PermissionWrite,
			}),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionActions:        permission.PermissionRead,
				permission.PermissionChecks:         permission.PermissionRead,
				permission.PermissionContents:       permission.PermissionRead,
				permission.PermissionDeployments:    permission.PermissionRead,
				permission.PermissionDiscussions:    permission.PermissionRead,
				permission.PermissionIssues:         permission.PermissionRead,
				permission.PermissionPackages:       permission.PermissionRead,
				permission.PermissionPages:          permission.PermissionWrite,
				permission.PermissionPullRequests:   permission.PermissionWrite,
				permission.PermissionRepositoryProj: permission.PermissionWrite,
				permission.PermissionSecurityEvents: permission.PermissionWrite,
				permission.PermissionStatuses:       permission.PermissionWrite,
				permission.PermissionModels:         permission.PermissionWrite,
			},
		},

		// Shorthand-to-Shorthand merges
		{
			name:   "merge shorthand - write-all wins over read-all",
			base:   NewReadAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over read",
			base:   NewReadAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over write",
			base:   NewWriteAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over none",
			base:   NewNone(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over read-all",
			base:   NewReadAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over read-all (duplicate for coverage)",
			base:   NewReadAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - write-all wins over none",
			base:   NewNone(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - read-all wins over read-all",
			base:   NewReadAll(),
			merge:  NewReadAll(),
			wantSH: "read-all",
		},
		{
			name:   "merge shorthand - read-all wins over none",
			base:   NewNone(),
			merge:  NewReadAll(),
			wantSH: "read-all",
		},
		{
			name:   "merge shorthand - read-all wins over none (duplicate for coverage)",
			base:   NewNone(),
			merge:  NewReadAll(),
			wantSH: "read-all",
		},
		{
			name:   "merge shorthand - read-all preserved when merging read",
			base:   NewReadAll(),
			merge:  NewReadAll(),
			wantSH: "read-all",
		},
		{
			name:   "merge shorthand - write-all preserved when merging write",
			base:   NewWriteAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - same shorthand preserved (read-all)",
			base:   NewReadAll(),
			merge:  NewReadAll(),
			wantSH: "read-all",
		},
		{
			name:   "merge shorthand - same shorthand preserved (write-all)",
			base:   NewWriteAll(),
			merge:  NewWriteAll(),
			wantSH: "write-all",
		},
		{
			name:   "merge shorthand - same shorthand preserved (none)",
			base:   NewNone(),
			merge:  NewNone(),
			wantSH: "none",
		},

		// Shorthand-to-Map merges
		{
			name:  "merge read-all shorthand into map - adds all missing scopes as read",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite}),
			merge: NewReadAll(),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:            permission.PermissionWrite, // preserved
				permission.PermissionActions:             permission.PermissionRead,  // added
				permission.PermissionAttestations:        permission.PermissionRead,
				permission.PermissionChecks:              permission.PermissionRead,
				permission.PermissionCodeQuality:         permission.PermissionRead,
				permission.PermissionDeployments:         permission.PermissionRead,
				permission.PermissionDiscussions:         permission.PermissionRead,
				permission.PermissionDrives:              permission.PermissionRead,
				permission.PermissionIssues:              permission.PermissionRead,
				permission.PermissionMetadata:            permission.PermissionRead,
				permission.PermissionPackages:            permission.PermissionRead,
				permission.PermissionPages:               permission.PermissionRead,
				permission.PermissionPullRequests:        permission.PermissionRead,
				permission.PermissionRepositoryProj:      permission.PermissionRead,
				permission.PermissionSecurityEvents:      permission.PermissionRead,
				permission.PermissionStatuses:            permission.PermissionRead,
				permission.PermissionModels:              permission.PermissionRead,
				permission.PermissionVulnerabilityAlerts: permission.PermissionRead,
				// Note: id-token is NOT included because it doesn't support read level
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge write-all shorthand into map - adds all missing scopes as write",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewWriteAll(),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:            permission.PermissionRead, // preserved (not overwritten)
				permission.PermissionActions:             permission.PermissionWrite,
				permission.PermissionAttestations:        permission.PermissionWrite,
				permission.PermissionChecks:              permission.PermissionWrite,
				permission.PermissionCodeQuality:         permission.PermissionWrite,
				permission.PermissionDeployments:         permission.PermissionWrite,
				permission.PermissionDiscussions:         permission.PermissionWrite,
				permission.PermissionDrives:              permission.PermissionWrite,
				permission.PermissionIdToken:             permission.PermissionWrite, // id-token supports write
				permission.PermissionIssues:              permission.PermissionWrite,
				permission.PermissionMetadata:            permission.PermissionWrite,
				permission.PermissionPackages:            permission.PermissionWrite,
				permission.PermissionPages:               permission.PermissionWrite,
				permission.PermissionPullRequests:        permission.PermissionWrite,
				permission.PermissionRepositoryProj:      permission.PermissionWrite,
				permission.PermissionSecurityEvents:      permission.PermissionWrite,
				permission.PermissionStatuses:            permission.PermissionWrite,
				permission.PermissionModels:              permission.PermissionWrite,
				permission.PermissionVulnerabilityAlerts: permission.PermissionWrite,
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge read shorthand into map - adds all missing scopes as read",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionWrite}),
			merge: NewReadAll(),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:            permission.PermissionWrite,
				permission.PermissionActions:             permission.PermissionRead,
				permission.PermissionAttestations:        permission.PermissionRead,
				permission.PermissionChecks:              permission.PermissionRead,
				permission.PermissionCodeQuality:         permission.PermissionRead,
				permission.PermissionDeployments:         permission.PermissionRead,
				permission.PermissionDiscussions:         permission.PermissionRead,
				permission.PermissionDrives:              permission.PermissionRead,
				permission.PermissionIssues:              permission.PermissionRead,
				permission.PermissionMetadata:            permission.PermissionRead,
				permission.PermissionPackages:            permission.PermissionRead,
				permission.PermissionPages:               permission.PermissionRead,
				permission.PermissionPullRequests:        permission.PermissionRead,
				permission.PermissionRepositoryProj:      permission.PermissionRead,
				permission.PermissionSecurityEvents:      permission.PermissionRead,
				permission.PermissionStatuses:            permission.PermissionRead,
				permission.PermissionModels:              permission.PermissionRead,
				permission.PermissionVulnerabilityAlerts: permission.PermissionRead,
				// Note: id-token is NOT included because it doesn't support read level
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge write shorthand into map - adds all missing scopes as write",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}),
			merge: NewWriteAll(),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionIssues:              permission.PermissionRead,
				permission.PermissionActions:             permission.PermissionWrite,
				permission.PermissionAttestations:        permission.PermissionWrite,
				permission.PermissionChecks:              permission.PermissionWrite,
				permission.PermissionCodeQuality:         permission.PermissionWrite,
				permission.PermissionContents:            permission.PermissionWrite,
				permission.PermissionDeployments:         permission.PermissionWrite,
				permission.PermissionDiscussions:         permission.PermissionWrite,
				permission.PermissionDrives:              permission.PermissionWrite,
				permission.PermissionIdToken:             permission.PermissionWrite, // id-token supports write
				permission.PermissionMetadata:            permission.PermissionWrite,
				permission.PermissionPackages:            permission.PermissionWrite,
				permission.PermissionPages:               permission.PermissionWrite,
				permission.PermissionPullRequests:        permission.PermissionWrite,
				permission.PermissionRepositoryProj:      permission.PermissionWrite,
				permission.PermissionSecurityEvents:      permission.PermissionWrite,
				permission.PermissionStatuses:            permission.PermissionWrite,
				permission.PermissionModels:              permission.PermissionWrite,
				permission.PermissionVulnerabilityAlerts: permission.PermissionWrite,
			},
		},
		{
			name:  "merge none shorthand into map - no change",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewNone(),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead},
		},

		// Map-to-Shorthand merges (shorthand converts to map)
		{
			name:  "merge map into read-all shorthand - shorthand cleared, map created",
			base:  NewReadAll(),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite},
		},
		{
			name:  "merge map into write-all shorthand - shorthand cleared, map created",
			base:  NewWriteAll(),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead},
		},
		{
			name:  "merge map into none shorthand - shorthand cleared, map created",
			base:  NewNone(),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite},
		},
		{
			name: "merge complex map into read shorthand",
			base: NewReadAll(),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:     permission.PermissionWrite,
				permission.PermissionIssues:       permission.PermissionRead,
				permission.PermissionPullRequests: permission.PermissionWrite,
			}),
			want: map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents:     permission.PermissionWrite,
				permission.PermissionIssues:       permission.PermissionRead,
				permission.PermissionPullRequests: permission.PermissionWrite,
			},
		},

		// Nil and edge cases
		{
			name:  "merge nil into map - no change",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: nil,
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead},
		},
		{
			name:   "merge nil into shorthand - no change",
			base:   NewReadAll(),
			merge:  nil,
			wantSH: "read-all",
		},
		{
			name:  "merge empty map into map - no change",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionContents: permission.PermissionRead},
		},
		{
			name:  "merge map into empty map - scopes added",
			base:  NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{}),
			merge: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite}),
			want:  map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionWrite},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.base.Merge(tt.merge)

			if tt.wantSH != "" {
				if tt.base.Shorthand != tt.wantSH {
					t.Errorf("after merge, shorthand = %q, want %q", tt.base.Shorthand, tt.wantSH)
				}
				return
			}

			if len(tt.want) != len(tt.base.Permissions) {
				t.Errorf("after merge, got %d permissions, want %d", len(tt.base.Permissions), len(tt.want))
			}

			for scope, wantLevel := range tt.want {
				gotLevel, exists := tt.base.Get(scope)
				if !exists {
					t.Errorf("after merge, scope %s not found", scope)
					continue
				}
				if gotLevel != wantLevel {
					t.Errorf("after merge, scope %s = %v, want %v", scope, gotLevel, wantLevel)
				}
			}
		})
	}
}

func TestPermissions_AllRead(t *testing.T) {
	tests := []struct {
		name     string
		perms    *permission.Permissions
		scope    permission.PermissionScope
		expected permission.PermissionLevel
		exists   bool
	}{
		{
			name:     "all: read returns read for contents",
			perms:    NewAllRead(),
			scope:    permission.PermissionContents,
			expected: permission.PermissionRead,
			exists:   true,
		},
		{
			name:     "all: read returns read for issues",
			perms:    NewAllRead(),
			scope:    permission.PermissionIssues,
			expected: permission.PermissionRead,
			exists:   true,
		},
		{
			name: "all: read with explicit override",
			perms: func() *permission.Permissions {
				p := NewAllRead()
				p.Set(permission.PermissionContents, permission.PermissionWrite)
				return p
			}(),
			scope:    permission.PermissionContents,
			expected: permission.PermissionWrite,
			exists:   true,
		},
		{
			name:     "all: read does not include id-token (not supported at read level)",
			perms:    NewAllRead(),
			scope:    permission.PermissionIdToken,
			expected: "",    // Should be empty since the permission doesn't exist
			exists:   false, // Should not exist because id-token doesn't support read
		},
		{
			name: "all: read with explicit id-token: write override",
			perms: func() *permission.Permissions {
				p := NewAllRead()
				p.Set(permission.PermissionIdToken, permission.PermissionWrite)
				return p
			}(),
			scope:    permission.PermissionIdToken,
			expected: permission.PermissionWrite,
			exists:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			level, exists := tt.perms.Get(tt.scope)
			if exists != tt.exists {
				t.Errorf("Get(%s) exists = %v, want %v", tt.scope, exists, tt.exists)
			}
			if level != tt.expected {
				t.Errorf("Get(%s) = %v, want %v", tt.scope, level, tt.expected)
			}
		})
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

func TestPermissions_HasContentsReadAccess(t *testing.T) {
	tests := []struct {
		name     string
		perms    *permission.Permissions
		expected bool
	}{
		{
			name:     "nil permissions returns false",
			perms:    nil,
			expected: false,
		},
		{
			name:     "read-all shorthand grants contents read",
			perms:    NewReadAll(),
			expected: true,
		},
		{
			name:     "write-all shorthand grants contents read",
			perms:    NewWriteAll(),
			expected: true,
		},
		{
			name:     "none shorthand denies contents read",
			perms:    NewNone(),
			expected: false,
		},
		{
			name:     "empty permissions denies contents read",
			perms:    New(),
			expected: false,
		},
		{
			name:     "contents: read grants access",
			perms:    NewContentsRead(),
			expected: true,
		},
		{
			name:     "contents: write grants access (write implies read)",
			perms:    NewContentsWrite(),
			expected: true,
		},
		{
			name: "no contents permission denies access",
			perms: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionIssues: permission.PermissionWrite,
			}),
			expected: false,
		},
		{
			name: "contents: none denies access",
			perms: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionContents: permission.PermissionNone,
			}),
			expected: false,
		},
		{
			name:     "all: read grants contents read",
			perms:    NewAllRead(),
			expected: true,
		},
		{
			name: "all: write grants contents read (write implies read)",
			perms: func() *permission.Permissions {
				p := New()
				p.HasAll = true
				p.AllLevel = permission.PermissionWrite
				return p
			}(),
			expected: true,
		},
		{
			name: "all: read with explicit contents: none denies access",
			perms: func() *permission.Permissions {
				p := NewAllRead()
				p.Set(permission.PermissionContents, permission.PermissionNone)
				return p
			}(),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.perms.HasContentsReadAccess()
			if result != tt.expected {
				t.Errorf("HasContentsReadAccess() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestPermissions_HasCopilotRequestsWrite(t *testing.T) {
	tests := []struct {
		name     string
		perms    *permission.Permissions
		expected bool
	}{
		{
			name:     "nil permissions returns false",
			perms:    nil,
			expected: false,
		},
		{
			name:     "write-all grants copilot requests write",
			perms:    NewWriteAll(),
			expected: true,
		},
		{
			name:     "read-all does not grant copilot requests write",
			perms:    NewReadAll(),
			expected: false,
		},
		{
			name: "explicit copilot requests write grants access",
			perms: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionCopilotRequests: permission.PermissionWrite,
			}),
			expected: true,
		},
		{
			name: "explicit copilot requests none denies access",
			perms: NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
				permission.PermissionCopilotRequests: permission.PermissionNone,
			}),
			expected: false,
		},
		{
			name: "all write with explicit copilot requests none denies access",
			perms: func() *permission.Permissions {
				p := New()
				p.HasAll = true
				p.AllLevel = permission.PermissionWrite
				p.Set(permission.PermissionCopilotRequests, permission.PermissionNone)
				return p
			}(),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.perms.HasCopilotRequestsWrite()
			if result != tt.expected {
				t.Errorf("HasCopilotRequestsWrite() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestPermissions_Clone(t *testing.T) {
	t.Run("clone is independent - mutations do not affect original", func(t *testing.T) {
		original := NewContentsRead()
		clone := original.Clone()

		// Mutate the clone
		clone.Set(permission.PermissionIssues, permission.PermissionWrite)

		// Original must be unchanged
		if _, exists := original.Permissions[permission.PermissionIssues]; exists {
			t.Error("Clone.Set() mutated the original Permissions object")
		}
	})

	t.Run("clone of shorthand is independent", func(t *testing.T) {
		original := NewReadAll()
		clone := original.Clone()

		if clone.Shorthand != original.Shorthand {
			t.Errorf("Clone shorthand mismatch: got %q, want %q", clone.Shorthand, original.Shorthand)
		}

		// Mutating clone should not affect original
		clone.Shorthand = "none"
		if original.Shorthand != "read-all" {
			t.Errorf("Clone mutation affected original shorthand: %q", original.Shorthand)
		}
	})

	t.Run("clone of nil returns empty permissions", func(t *testing.T) {
		var p *permission.Permissions
		clone := p.Clone()
		if clone == nil {
			t.Fatal("Clone of nil should return non-nil empty Permissions")
		}
		if len(clone.Permissions) != 0 || clone.Shorthand != "" {
			t.Error("Clone of nil should return empty Permissions")
		}
	})

	t.Run("clone of all:read preserves hasAll flag", func(t *testing.T) {
		original := NewAllRead()
		clone := original.Clone()
		if !clone.HasAll || clone.AllLevel != permission.PermissionRead {
			t.Errorf("Clone of all:read did not preserve hasAll/allLevel: hasAll=%v allLevel=%q", clone.HasAll, clone.AllLevel)
		}
	})
}

// --- mergeInferred ---

// TestMergeInferredPermissions_AddsNewScope verifies that a new inferred scope
// is added when the existing permissions block does not include it.
func TestMergeInferredPermissions_AddsNewScope(t *testing.T) {
	existing := NewContentsRead()
	inferred := map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionPullRequests: permission.PermissionRead,
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.Contains(t, result, "pull-requests: read")
	assert.Contains(t, result, "contents: read")
}

// TestMergeInferredPermissions_DoesNotOverride verifies that an explicitly
// declared scope is never overridden by inferred values.
func TestMergeInferredPermissions_DoesNotOverride(t *testing.T) {
	existing := NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead})
	inferred := map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionPullRequests: permission.PermissionWrite,
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.Contains(t, result, "pull-requests: read")
	assert.NotContains(t, result, "pull-requests: write")
}

// TestMergeInferredPermissions_EmptyInputUnchanged verifies that an empty
// permissions block stays omitted (no implicit block is created).
func TestMergeInferredPermissions_EmptyInputUnchanged(t *testing.T) {
	inferred := map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionPullRequests: permission.PermissionRead,
	}
	existing := New()
	existing.MergeInferred(inferred)
	assert.Empty(t, existing.RenderToYAML())
}

// TestMergeInferredPermissions_SkipsAppOnlyScopes verifies that GitHub
// App-only scopes are not added to the job-level permissions block.
func TestMergeInferredPermissions_SkipsAppOnlyScopes(t *testing.T) {
	existing := NewContentsRead()
	inferred := map[permission.PermissionScope]permission.PermissionLevel{
		permission.PermissionCodespaces: permission.PermissionRead, // GitHub App-only
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.NotContains(t, result, "codespaces")
}
