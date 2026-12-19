//go:build !integration

package permissions

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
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
		fn        func() *model.Permissions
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
	perms := map[model.PermissionScope]model.PermissionLevel{
		model.PermissionContents: model.PermissionRead,
		model.PermissionIssues:   model.PermissionWrite,
	}

	p := NewFromMap(perms)
	if p.Shorthand != "" {
		t.Errorf("expected empty shorthand, got %q", p.Shorthand)
	}
	if len(p.Permissions) != 2 {
		t.Errorf("expected 2 permissions, got %d", len(p.Permissions))
	}

	level, exists := p.Get(model.PermissionContents)
	if !exists || level != model.PermissionRead {
		t.Errorf("expected contents: read, got %v (exists: %v)", level, exists)
	}

	level, exists = p.Get(model.PermissionIssues)
	if !exists || level != model.PermissionWrite {
		t.Errorf("expected issues: write, got %v (exists: %v)", level, exists)
	}
}

func TestPermissionsSet(t *testing.T) {
	p := New()
	p.Set(model.PermissionContents, model.PermissionRead)

	level, exists := p.Get(model.PermissionContents)
	if !exists || level != model.PermissionRead {
		t.Errorf("expected contents: read, got %v (exists: %v)", level, exists)
	}

	// Test setting on shorthand converts to map
	p2 := NewReadAll()
	p2.Set(model.PermissionIssues, model.PermissionWrite)
	if p2.Shorthand != "" {
		t.Error("expected shorthand to be cleared after Set")
	}
	level, exists = p2.Get(model.PermissionIssues)
	if !exists || level != model.PermissionWrite {
		t.Errorf("expected issues: write, got %v (exists: %v)", level, exists)
	}

	p3 := NewAllRead()
	p3.Set(model.PermissionCopilotRequests, model.PermissionWrite)
	if _, exists := p3.Get(model.PermissionIdToken); exists {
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
		base            *model.Permissions
		setScope        model.PermissionScope
		setLevel        model.PermissionLevel
		checkScope      model.PermissionScope
		wantPreserved   model.PermissionLevel
		wantPreservedOK bool
	}{
		{
			name:            "read-all: adding write scope preserves contents: read",
			base:            NewReadAll(),
			setScope:        model.PermissionCopilotRequests,
			setLevel:        model.PermissionWrite,
			checkScope:      model.PermissionContents,
			wantPreserved:   model.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "read-all: adding write scope preserves issues: read",
			base:            NewReadAll(),
			setScope:        model.PermissionCopilotRequests,
			setLevel:        model.PermissionWrite,
			checkScope:      model.PermissionIssues,
			wantPreserved:   model.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "read-all: adding write scope preserves pull-requests: read",
			base:            NewReadAll(),
			setScope:        model.PermissionCopilotRequests,
			setLevel:        model.PermissionWrite,
			checkScope:      model.PermissionPullRequests,
			wantPreserved:   model.PermissionRead,
			wantPreservedOK: true,
		},
		{
			name:            "write-all: adding extra write scope preserves contents: write",
			base:            NewWriteAll(),
			setScope:        model.PermissionCopilotRequests,
			setLevel:        model.PermissionWrite,
			checkScope:      model.PermissionContents,
			wantPreserved:   model.PermissionWrite,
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
	shorthands := map[model.PermissionLevel]string{
		model.PermissionRead:  "read-all",
		model.PermissionWrite: "write-all",
		model.PermissionNone:  "none",
	}
	operations := []struct {
		name   string
		expand func(*model.Permissions, model.PermissionLevel)
	}{
		{"set shorthand", func(p *model.Permissions, level model.PermissionLevel) {
			p.Shorthand = shorthands[level]
			p.Set(model.PermissionCopilotRequests, model.PermissionWrite)
		}},
		{"set all", func(p *model.Permissions, level model.PermissionLevel) {
			p.HasAll, p.AllLevel = true, level
			p.Set(model.PermissionCopilotRequests, model.PermissionWrite)
		}},
		{"merge receiver all", func(p *model.Permissions, level model.PermissionLevel) {
			p.HasAll, p.AllLevel = true, level
			p.Merge(New())
		}},
		{"merge other all", func(p *model.Permissions, level model.PermissionLevel) {
			p.Merge(&model.Permissions{HasAll: true, AllLevel: level})
		}},
		{"merge other shorthand", func(p *model.Permissions, level model.PermissionLevel) {
			p.Merge(&model.Permissions{Shorthand: shorthands[level]})
		}},
	}

	for _, operation := range operations {
		for _, level := range []model.PermissionLevel{model.PermissionRead, model.PermissionWrite, model.PermissionNone} {
			t.Run(operation.name+"/"+string(level), func(t *testing.T) {
				p := NewFromMap(map[model.PermissionScope]model.PermissionLevel{
					model.PermissionContents: model.PermissionNone,
					model.PermissionIssues:   model.PermissionWrite,
				})
				operation.expand(p, level)

				if p.Shorthand != "" || p.HasAll || p.AllLevel != "" {
					t.Errorf("expected explicit permissions, got shorthand=%q hasAll=%v allLevel=%q", p.Shorthand, p.HasAll, p.AllLevel)
				}
				for _, scope := range TokenScopes() {
					want, wantExists := level, true
					switch scope {
					case model.PermissionContents:
						if operation.name != "merge other all" {
							want = model.PermissionNone
						}
					case model.PermissionIssues:
						want = model.PermissionWrite
					default:
						if (scope == model.PermissionIdToken && level == model.PermissionRead) ||
							(operation.name == "merge other shorthand" && level == model.PermissionNone) {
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
				p := NewFromMap(map[model.PermissionScope]model.PermissionLevel{
					model.PermissionIdToken: model.PermissionWrite,
				})
				operation.expand(p, model.PermissionRead)
				if got, exists := p.GetExplicit(model.PermissionIdToken); !exists || got != model.PermissionWrite {
					t.Errorf("expected explicit id-token: write, got %q (exists=%v)", got, exists)
				}
			})
		}
	})
}

func TestPermissionsGet(t *testing.T) {
	tests := []struct {
		name        string
		permissions *model.Permissions
		scope       model.PermissionScope
		wantLevel   model.PermissionLevel
		wantExists  bool
	}{
		{
			name:        "read-all shorthand",
			permissions: NewReadAll(),
			scope:       model.PermissionContents,
			wantLevel:   model.PermissionRead,
			wantExists:  true,
		},
		{
			name:        "write-all shorthand",
			permissions: NewWriteAll(),
			scope:       model.PermissionIssues,
			wantLevel:   model.PermissionWrite,
			wantExists:  true,
		},
		{
			name:        "none shorthand",
			permissions: NewNone(),
			scope:       model.PermissionContents,
			wantLevel:   model.PermissionNone,
			wantExists:  true,
		},
		{
			name: "specific permission",
			permissions: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionRead,
			}),
			scope:      model.PermissionContents,
			wantLevel:  model.PermissionRead,
			wantExists: true,
		},
		{
			name:        "non-existent permission",
			permissions: New(),
			scope:       model.PermissionContents,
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
		base   *model.Permissions
		merge  *model.Permissions
		want   map[model.PermissionScope]model.PermissionLevel
		wantSH string
	}{
		// Map-to-Map merges
		{
			name:  "merge two maps - write overrides read",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite},
		},
		{
			name:  "merge two maps - read doesn't override write",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite},
		},
		{
			name:  "merge two maps - different scopes",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite}),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionRead,
				model.PermissionIssues:   model.PermissionWrite,
			},
		},
		{
			name: "merge two maps - multiple scopes with conflicts",
			base: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:     model.PermissionRead,
				model.PermissionIssues:       model.PermissionWrite,
				model.PermissionPullRequests: model.PermissionRead,
			}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:    model.PermissionWrite,
				model.PermissionIssues:      model.PermissionRead,
				model.PermissionDiscussions: model.PermissionWrite,
			}),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:     model.PermissionWrite, // write wins
				model.PermissionIssues:       model.PermissionWrite, // write preserved
				model.PermissionPullRequests: model.PermissionRead,  // kept from base
				model.PermissionDiscussions:  model.PermissionWrite, // added from merge
			},
		},
		{
			name:  "merge two maps - none overrides read",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionNone}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead},
		},
		{
			name:  "merge two maps - none overrides none",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionNone}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionNone}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionNone},
		},
		{
			name:  "merge two maps - write overrides none",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionNone}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite},
		},
		{
			name: "merge two maps - all permission scopes",
			base: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionActions:     model.PermissionRead,
				model.PermissionChecks:      model.PermissionRead,
				model.PermissionContents:    model.PermissionRead,
				model.PermissionDeployments: model.PermissionRead,
				model.PermissionDiscussions: model.PermissionRead,
				model.PermissionIssues:      model.PermissionRead,
				model.PermissionPackages:    model.PermissionRead,
			}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionPages:          model.PermissionWrite,
				model.PermissionPullRequests:   model.PermissionWrite,
				model.PermissionRepositoryProj: model.PermissionWrite,
				model.PermissionSecurityEvents: model.PermissionWrite,
				model.PermissionStatuses:       model.PermissionWrite,
				model.PermissionModels:         model.PermissionWrite,
			}),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionActions:        model.PermissionRead,
				model.PermissionChecks:         model.PermissionRead,
				model.PermissionContents:       model.PermissionRead,
				model.PermissionDeployments:    model.PermissionRead,
				model.PermissionDiscussions:    model.PermissionRead,
				model.PermissionIssues:         model.PermissionRead,
				model.PermissionPackages:       model.PermissionRead,
				model.PermissionPages:          model.PermissionWrite,
				model.PermissionPullRequests:   model.PermissionWrite,
				model.PermissionRepositoryProj: model.PermissionWrite,
				model.PermissionSecurityEvents: model.PermissionWrite,
				model.PermissionStatuses:       model.PermissionWrite,
				model.PermissionModels:         model.PermissionWrite,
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
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite}),
			merge: NewReadAll(),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:            model.PermissionWrite, // preserved
				model.PermissionActions:             model.PermissionRead,  // added
				model.PermissionAttestations:        model.PermissionRead,
				model.PermissionChecks:              model.PermissionRead,
				model.PermissionCodeQuality:         model.PermissionRead,
				model.PermissionDeployments:         model.PermissionRead,
				model.PermissionDiscussions:         model.PermissionRead,
				model.PermissionDrives:              model.PermissionRead,
				model.PermissionIssues:              model.PermissionRead,
				model.PermissionMetadata:            model.PermissionRead,
				model.PermissionPackages:            model.PermissionRead,
				model.PermissionPages:               model.PermissionRead,
				model.PermissionPullRequests:        model.PermissionRead,
				model.PermissionRepositoryProj:      model.PermissionRead,
				model.PermissionSecurityEvents:      model.PermissionRead,
				model.PermissionStatuses:            model.PermissionRead,
				model.PermissionModels:              model.PermissionRead,
				model.PermissionVulnerabilityAlerts: model.PermissionRead,
				// Note: id-token is NOT included because it doesn't support read level
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge write-all shorthand into map - adds all missing scopes as write",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewWriteAll(),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:            model.PermissionRead, // preserved (not overwritten)
				model.PermissionActions:             model.PermissionWrite,
				model.PermissionAttestations:        model.PermissionWrite,
				model.PermissionChecks:              model.PermissionWrite,
				model.PermissionCodeQuality:         model.PermissionWrite,
				model.PermissionDeployments:         model.PermissionWrite,
				model.PermissionDiscussions:         model.PermissionWrite,
				model.PermissionDrives:              model.PermissionWrite,
				model.PermissionIdToken:             model.PermissionWrite, // id-token supports write
				model.PermissionIssues:              model.PermissionWrite,
				model.PermissionMetadata:            model.PermissionWrite,
				model.PermissionPackages:            model.PermissionWrite,
				model.PermissionPages:               model.PermissionWrite,
				model.PermissionPullRequests:        model.PermissionWrite,
				model.PermissionRepositoryProj:      model.PermissionWrite,
				model.PermissionSecurityEvents:      model.PermissionWrite,
				model.PermissionStatuses:            model.PermissionWrite,
				model.PermissionModels:              model.PermissionWrite,
				model.PermissionVulnerabilityAlerts: model.PermissionWrite,
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge read shorthand into map - adds all missing scopes as read",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionWrite}),
			merge: NewReadAll(),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:            model.PermissionWrite,
				model.PermissionActions:             model.PermissionRead,
				model.PermissionAttestations:        model.PermissionRead,
				model.PermissionChecks:              model.PermissionRead,
				model.PermissionCodeQuality:         model.PermissionRead,
				model.PermissionDeployments:         model.PermissionRead,
				model.PermissionDiscussions:         model.PermissionRead,
				model.PermissionDrives:              model.PermissionRead,
				model.PermissionIssues:              model.PermissionRead,
				model.PermissionMetadata:            model.PermissionRead,
				model.PermissionPackages:            model.PermissionRead,
				model.PermissionPages:               model.PermissionRead,
				model.PermissionPullRequests:        model.PermissionRead,
				model.PermissionRepositoryProj:      model.PermissionRead,
				model.PermissionSecurityEvents:      model.PermissionRead,
				model.PermissionStatuses:            model.PermissionRead,
				model.PermissionModels:              model.PermissionRead,
				model.PermissionVulnerabilityAlerts: model.PermissionRead,
				// Note: id-token is NOT included because it doesn't support read level
				// Note: organization-projects is NOT included because it's a GitHub App-only scope
			},
		},
		{
			name:  "merge write shorthand into map - adds all missing scopes as write",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionRead}),
			merge: NewWriteAll(),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionIssues:              model.PermissionRead,
				model.PermissionActions:             model.PermissionWrite,
				model.PermissionAttestations:        model.PermissionWrite,
				model.PermissionChecks:              model.PermissionWrite,
				model.PermissionCodeQuality:         model.PermissionWrite,
				model.PermissionContents:            model.PermissionWrite,
				model.PermissionDeployments:         model.PermissionWrite,
				model.PermissionDiscussions:         model.PermissionWrite,
				model.PermissionDrives:              model.PermissionWrite,
				model.PermissionIdToken:             model.PermissionWrite, // id-token supports write
				model.PermissionMetadata:            model.PermissionWrite,
				model.PermissionPackages:            model.PermissionWrite,
				model.PermissionPages:               model.PermissionWrite,
				model.PermissionPullRequests:        model.PermissionWrite,
				model.PermissionRepositoryProj:      model.PermissionWrite,
				model.PermissionSecurityEvents:      model.PermissionWrite,
				model.PermissionStatuses:            model.PermissionWrite,
				model.PermissionModels:              model.PermissionWrite,
				model.PermissionVulnerabilityAlerts: model.PermissionWrite,
			},
		},
		{
			name:  "merge none shorthand into map - no change",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewNone(),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead},
		},

		// Map-to-Shorthand merges (shorthand converts to map)
		{
			name:  "merge map into read-all shorthand - shorthand cleared, map created",
			base:  NewReadAll(),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite},
		},
		{
			name:  "merge map into write-all shorthand - shorthand cleared, map created",
			base:  NewWriteAll(),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead},
		},
		{
			name:  "merge map into none shorthand - shorthand cleared, map created",
			base:  NewNone(),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite},
		},
		{
			name: "merge complex map into read shorthand",
			base: NewReadAll(),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:     model.PermissionWrite,
				model.PermissionIssues:       model.PermissionRead,
				model.PermissionPullRequests: model.PermissionWrite,
			}),
			want: map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents:     model.PermissionWrite,
				model.PermissionIssues:       model.PermissionRead,
				model.PermissionPullRequests: model.PermissionWrite,
			},
		},

		// Nil and edge cases
		{
			name:  "merge nil into map - no change",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: nil,
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead},
		},
		{
			name:   "merge nil into shorthand - no change",
			base:   NewReadAll(),
			merge:  nil,
			wantSH: "read-all",
		},
		{
			name:  "merge empty map into map - no change",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionContents: model.PermissionRead},
		},
		{
			name:  "merge map into empty map - scopes added",
			base:  NewFromMap(map[model.PermissionScope]model.PermissionLevel{}),
			merge: NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite}),
			want:  map[model.PermissionScope]model.PermissionLevel{model.PermissionIssues: model.PermissionWrite},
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
		perms    *model.Permissions
		scope    model.PermissionScope
		expected model.PermissionLevel
		exists   bool
	}{
		{
			name:     "all: read returns read for contents",
			perms:    NewAllRead(),
			scope:    model.PermissionContents,
			expected: model.PermissionRead,
			exists:   true,
		},
		{
			name:     "all: read returns read for issues",
			perms:    NewAllRead(),
			scope:    model.PermissionIssues,
			expected: model.PermissionRead,
			exists:   true,
		},
		{
			name: "all: read with explicit override",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionContents, model.PermissionWrite)
				return p
			}(),
			scope:    model.PermissionContents,
			expected: model.PermissionWrite,
			exists:   true,
		},
		{
			name:     "all: read does not include id-token (not supported at read level)",
			perms:    NewAllRead(),
			scope:    model.PermissionIdToken,
			expected: "",    // Should be empty since the permission doesn't exist
			exists:   false, // Should not exist because id-token doesn't support read
		},
		{
			name: "all: read with explicit id-token: write override",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionIdToken, model.PermissionWrite)
				return p
			}(),
			scope:    model.PermissionIdToken,
			expected: model.PermissionWrite,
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
		perms    *model.Permissions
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
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionIssues: model.PermissionWrite,
			}),
			expected: false,
		},
		{
			name: "contents: none denies access",
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionContents: model.PermissionNone,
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
			perms: func() *model.Permissions {
				p := New()
				p.HasAll = true
				p.AllLevel = model.PermissionWrite
				return p
			}(),
			expected: true,
		},
		{
			name: "all: read with explicit contents: none denies access",
			perms: func() *model.Permissions {
				p := NewAllRead()
				p.Set(model.PermissionContents, model.PermissionNone)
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
		perms    *model.Permissions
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
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionCopilotRequests: model.PermissionWrite,
			}),
			expected: true,
		},
		{
			name: "explicit copilot requests none denies access",
			perms: NewFromMap(map[model.PermissionScope]model.PermissionLevel{
				model.PermissionCopilotRequests: model.PermissionNone,
			}),
			expected: false,
		},
		{
			name: "all write with explicit copilot requests none denies access",
			perms: func() *model.Permissions {
				p := New()
				p.HasAll = true
				p.AllLevel = model.PermissionWrite
				p.Set(model.PermissionCopilotRequests, model.PermissionNone)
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
		clone.Set(model.PermissionIssues, model.PermissionWrite)

		// Original must be unchanged
		if _, exists := original.Permissions[model.PermissionIssues]; exists {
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
		var p *model.Permissions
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
		if !clone.HasAll || clone.AllLevel != model.PermissionRead {
			t.Errorf("Clone of all:read did not preserve hasAll/allLevel: hasAll=%v allLevel=%q", clone.HasAll, clone.AllLevel)
		}
	})
}

// --- mergeInferred ---

// TestMergeInferredPermissions_AddsNewScope verifies that a new inferred scope
// is added when the existing permissions block does not include it.
func TestMergeInferredPermissions_AddsNewScope(t *testing.T) {
	existing := NewContentsRead()
	inferred := map[model.PermissionScope]model.PermissionLevel{
		model.PermissionPullRequests: model.PermissionRead,
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.Contains(t, result, "pull-requests: read")
	assert.Contains(t, result, "contents: read")
}

// TestMergeInferredPermissions_DoesNotOverride verifies that an explicitly
// declared scope is never overridden by inferred values.
func TestMergeInferredPermissions_DoesNotOverride(t *testing.T) {
	existing := NewFromMap(map[model.PermissionScope]model.PermissionLevel{model.PermissionPullRequests: model.PermissionRead})
	inferred := map[model.PermissionScope]model.PermissionLevel{
		model.PermissionPullRequests: model.PermissionWrite,
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.Contains(t, result, "pull-requests: read")
	assert.NotContains(t, result, "pull-requests: write")
}

// TestMergeInferredPermissions_EmptyInputUnchanged verifies that an empty
// permissions block stays omitted (no implicit block is created).
func TestMergeInferredPermissions_EmptyInputUnchanged(t *testing.T) {
	inferred := map[model.PermissionScope]model.PermissionLevel{
		model.PermissionPullRequests: model.PermissionRead,
	}
	existing := New()
	existing.MergeInferred(inferred)
	assert.Empty(t, existing.RenderToYAML())
}

// TestMergeInferredPermissions_SkipsAppOnlyScopes verifies that GitHub
// App-only scopes are not added to the job-level permissions block.
func TestMergeInferredPermissions_SkipsAppOnlyScopes(t *testing.T) {
	existing := NewContentsRead()
	inferred := map[model.PermissionScope]model.PermissionLevel{
		model.PermissionCodespaces: model.PermissionRead, // GitHub App-only
	}
	existing.MergeInferred(inferred)
	result := existing.RenderToYAML()
	assert.NotContains(t, result, "codespaces")
}
