//go:build !integration

package activationhooks

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeNonMappingAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   any
	}{
		{name: "nil", on: nil},
		{name: "string", on: "push"},
		{name: "list", on: []any{"push", "pull_request"}},
		{name: "empty_map", on: map[string]any{}},
		{name: "events_only", on: map[string]any{"workflow_dispatch": nil}},
		{name: "explicit_nil_fields", on: map[string]any{
			"steps":          nil,
			"permissions":    nil,
			"restore-memory": nil,
			"needs":          nil,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.on)
			require.NoError(t, err)
			assert.Equal(t, Config{}, cfg)
			assert.False(t, cfg.RequiresPreActivationJob())
		})
	}
}

func TestDecodeSteps(t *testing.T) {
	t.Run("valid_any_steps", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"steps": []any{
				map[string]any{"name": "Step 1", "id": "step1", "run": "echo ok"},
				map[string]any{"name": "Step 2", "run": "echo ok2"},
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Steps, 2)
		assert.Equal(t, "step1", cfg.Steps[0]["id"])
		assert.True(t, cfg.RequiresPreActivationJob())
	})

	t.Run("empty_steps_list", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"steps": []any{}})
		require.NoError(t, err)
		assert.Nil(t, cfg.Steps)
	})

	t.Run("invalid_type", func(t *testing.T) {
		_, err := Decode(map[string]any{"steps": "not an array"})
		require.ErrorContains(t, err, "on.steps must be an array of step objects")
	})

	t.Run("invalid_item_type", func(t *testing.T) {
		_, err := Decode(map[string]any{"steps": []any{"not a map"}})
		require.ErrorContains(t, err, "on.steps[0] must be an object")
	})

	t.Run("nil_item", func(t *testing.T) {
		_, err := Decode(map[string]any{"steps": []any{nil}})
		require.ErrorContains(t, err, "on.steps[0] must be an object")
	})
}

func TestDecodePermissions(t *testing.T) {
	tests := []struct {
		name string
		raw  any
		want *Permissions
	}{
		{
			name: "shorthand_read_all",
			raw:  "read-all",
			want: &Permissions{Shorthand: "read-all"},
		},
		{
			name: "shorthand_write_all",
			raw:  "write-all",
			want: &Permissions{Shorthand: "write-all"},
		},
		{
			name: "explicit_empty_map",
			raw:  map[string]any{},
			want: &Permissions{ExplicitEmpty: true},
		},
		{
			name: "explicit_scopes",
			raw: map[string]any{
				"issues":               "read",
				"pull-requests":        "read",
				"vulnerability-alerts": "read",
			},
			want: &Permissions{
				Scopes: map[string]string{
					"issues":               "read",
					"pull-requests":        "read",
					"vulnerability-alerts": "read",
				},
			},
		},
		{
			name: "all_read_with_override",
			raw: map[string]any{
				"all":    "read",
				"issues": "write",
			},
			want: &Permissions{
				All:    "read",
				Scopes: map[string]string{"issues": "write"},
			},
		},
		{
			name: "all_write_rejected_to_empty",
			raw: map[string]any{
				"all":    "write",
				"issues": "read",
			},
			want: &Permissions{},
		},
		{
			name: "all_read_with_none_rejected_to_empty",
			raw: map[string]any{
				"all":    "read",
				"issues": "none",
			},
			want: &Permissions{},
		},
		{
			name: "non_string_non_map_defaults_empty",
			raw:  42,
			want: &Permissions{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(map[string]any{"permissions": tc.raw})
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.Permissions)
		})
	}
}

func TestDecodeRestoreMemory(t *testing.T) {
	cfg, err := Decode(map[string]any{"restore-memory": true})
	require.NoError(t, err)
	assert.True(t, cfg.RestoreMemory)

	cfg, err = Decode(map[string]any{"restore-memory": false})
	require.NoError(t, err)
	assert.False(t, cfg.RestoreMemory)

	_, err = Decode(map[string]any{"restore-memory": "true"})
	require.ErrorContains(t, err, "on.restore-memory must be a boolean")
}

func TestDecodeNeeds(t *testing.T) {
	t.Run("valid_and_deduplicated", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"needs": []any{"prepare", "config_loader", "prepare"},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"prepare", "config_loader"}, cfg.Needs)
		assert.True(t, cfg.RequiresPreActivationJob())
	})

	t.Run("empty_needs_list", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"needs": []any{}})
		require.NoError(t, err)
		assert.Nil(t, cfg.Needs)
	})

	t.Run("wrong_type", func(t *testing.T) {
		_, err := Decode(map[string]any{"needs": "prepare"})
		require.ErrorContains(t, err, "on.needs must be an array of job names")
	})

	t.Run("wrong_element_type", func(t *testing.T) {
		_, err := Decode(map[string]any{"needs": []any{"prepare", 123}})
		require.ErrorContains(t, err, "on.needs[1] must be a string job name")
	})
}

func TestConfigMethods(t *testing.T) {
	allStores := MemoryStores{Cache: true, Drive: true, Repo: true, Comment: true}

	t.Run("memory_restore_plan", func(t *testing.T) {
		disabled := Config{Steps: []map[string]any{{"run": "echo hi"}}}
		assert.Equal(t, MemoryStores{}, disabled.MemoryRestorePlan(allStores))

		noSteps := Config{RestoreMemory: true}
		assert.Equal(t, MemoryStores{}, noSteps.MemoryRestorePlan(allStores))

		enabled := Config{
			RestoreMemory: true,
			Steps:         []map[string]any{{"run": "echo hi"}},
		}
		assert.Equal(t, allStores, enabled.MemoryRestorePlan(allStores))
		assert.Equal(t, MemoryStores{Cache: true}, enabled.MemoryRestorePlan(MemoryStores{Cache: true}))
	})

	t.Run("requires_ubuntu_latest_runner", func(t *testing.T) {
		assert.False(t, (Config{RestoreMemory: false}).RequiresUbuntuLatestRunner(true))
		assert.False(t, (Config{RestoreMemory: true}).RequiresUbuntuLatestRunner(false))
		assert.True(t, (Config{RestoreMemory: true}).RequiresUbuntuLatestRunner(true))
	})

	t.Run("with_steps_does_not_mutate_original", func(t *testing.T) {
		orig := Config{
			Steps:         []map[string]any{{"run": "echo old"}},
			RestoreMemory: true,
			Needs:         []string{"prepare"},
		}
		updatedSteps := []map[string]any{{"run": "echo new"}}
		updated := orig.WithSteps(updatedSteps)
		updatedSteps[0] = map[string]any{"run": "echo mutated"}

		assert.Equal(t, "echo old", orig.Steps[0]["run"])
		assert.Equal(t, "echo new", updated.Steps[0]["run"])
		assert.True(t, updated.RestoreMemory)
		assert.Equal(t, []string{"prepare"}, updated.Needs)
	})

	t.Run("grants_id_token_write", func(t *testing.T) {
		var nilPerms *Permissions
		assert.False(t, nilPerms.GrantsIDTokenWrite())
		assert.False(t, (&Permissions{Shorthand: "read-all"}).GrantsIDTokenWrite())
		assert.True(t, (&Permissions{Shorthand: "write-all"}).GrantsIDTokenWrite())
		assert.False(t, (&Permissions{Scopes: map[string]string{"issues": "write"}}).GrantsIDTokenWrite())
		assert.False(t, (&Permissions{Scopes: map[string]string{"id-token": "read"}}).GrantsIDTokenWrite())
		assert.True(t, (&Permissions{Scopes: map[string]string{"id-token": "write"}}).GrantsIDTokenWrite())
		assert.True(t, (&Permissions{All: "read", Scopes: map[string]string{"id-token": "write"}}).GrantsIDTokenWrite())
	})
}
