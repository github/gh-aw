//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resolveRolesForTest(t *testing.T, frontmatter map[string]any) []string {
	t.Helper()
	compiler := &Compiler{}
	data := &WorkflowData{}
	var err error
	data.Triggers.TriggerAccess, err = resolveTriggerAccess(frontmatter, nil)
	require.NoError(t, err)
	return data.Triggers.TriggerAccess.Roles
}

func TestExtractRoles_OnRoles(t *testing.T) {
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
			"roles": []any{"admin", "write"},
		},
	}

	roles := resolveRolesForTest(t, frontmatter)

	assert.Equal(t, []string{"admin", "write"}, roles)
}

func TestExtractRoles_OnRolesString(t *testing.T) {
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
			"roles": "all",
		},
	}

	roles := resolveRolesForTest(t, frontmatter)

	assert.Equal(t, []string{"all"}, roles)
}

func TestExtractRoles_TopLevelRoles_NotSupported(t *testing.T) {
	// Top-level roles is no longer supported - should return defaults
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
		},
		"roles": []any{"admin", "maintainer", "write"},
	}

	roles := resolveRolesForTest(t, frontmatter)

	// Should return defaults since top-level roles is not recognized
	assert.Equal(t, triggeraccess.DefaultRoles(), roles)
}

func TestExtractRoles_TopLevelRoles_StringArray_NotSupported(t *testing.T) {
	// Top-level roles is no longer supported - should return defaults
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
		},
		"roles": []string{"admin", "write"},
	}

	roles := resolveRolesForTest(t, frontmatter)

	// Should return defaults since top-level roles is not recognized
	assert.Equal(t, triggeraccess.DefaultRoles(), roles)
}

func TestExtractRoles_OnlyOnRolesSupported(t *testing.T) {
	// Only on.roles is supported now
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
			"roles": []any{"admin"},
		},
		"roles": []any{"admin", "maintainer", "write"},
	}

	roles := resolveRolesForTest(t, frontmatter)

	// Should use on.roles, ignoring top-level
	assert.Equal(t, []string{"admin"}, roles)
}

func TestExtractRoles_Default(t *testing.T) {
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
		},
	}

	roles := resolveRolesForTest(t, frontmatter)

	assert.Equal(t, triggeraccess.DefaultRoles(), roles)
}

func TestExtractRoles_AllValue(t *testing.T) {
	frontmatter := map[string]any{
		"on": map[string]any{
			"issues": map[string]any{
				"types": []any{"opened"},
			},
			"roles": "all",
		},
	}

	roles := resolveRolesForTest(t, frontmatter)

	assert.Equal(t, []string{"all"}, roles)
}
