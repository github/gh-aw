//go:build !integration

package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("non-map and absent on sections decode to zero config", func(t *testing.T) {
		for _, raw := range []any{nil, "push", []any{"push"}, []string{"push"}, map[string]any{"push": nil}} {
			cfg, err := Decode(raw)
			require.NoError(t, err)
			assert.False(t, cfg.HasAny())
			assert.Equal(t, Config{}, cfg)
		}
	})

	t.Run("invalid shapes return errors", func(t *testing.T) {
		_, err := Decode(42)
		require.Error(t, err)

		_, err = Decode(map[string]any{"slash_command": 123})
		require.ErrorContains(t, err, "on.slash_command")

		_, err = Decode(map[string]any{"command": true})
		require.ErrorContains(t, err, "on.command")

		_, err = Decode(map[string]any{"label_command": []any{"deploy"}})
		require.ErrorContains(t, err, "on.label_command")
	})

	t.Run("slash_command string shorthand", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"slash_command": "review"})
		require.NoError(t, err)
		assert.Equal(t, []string{"review"}, cfg.Slash.Names)
		assert.Nil(t, cfg.Slash.Events)
		assert.False(t, cfg.Slash.Centralized)
		assert.False(t, cfg.Slash.Deprecated)
		assert.Empty(t, cfg.Slash.Placeholder)
	})

	t.Run("slash_command object with strategy, events, and placeholder", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"slash_command": map[string]any{
				"name":        []any{"deploy", "rollback"},
				"events":      []any{"issue_comment", "pull_request_review_comment"},
				"strategy":    "  CENTRALIZED ",
				"placeholder": "  to deploy this branch  ",
			},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy", "rollback"}, cfg.Slash.Names)
		assert.Equal(t, []string{"issue_comment", "pull_request_review_comment"}, cfg.Slash.Events)
		assert.True(t, cfg.Slash.Centralized)
		assert.Equal(t, "to deploy this branch", cfg.Slash.Placeholder)
	})

	t.Run("slash_command whitespace placeholder is ignored", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"slash_command": map[string]any{
				"name":        "review",
				"placeholder": "   ",
			},
		})
		require.NoError(t, err)
		assert.Empty(t, cfg.Slash.Placeholder)
	})

	t.Run("deprecated command alias sets Deprecated flag and yields to slash_command", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"command": "legacy"})
		require.NoError(t, err)
		assert.True(t, cfg.Slash.Deprecated)
		assert.Equal(t, []string{"legacy"}, cfg.Slash.Names)

		both, err := Decode(map[string]any{
			"slash_command": "modern",
			"command":       "legacy",
		})
		require.NoError(t, err)
		assert.False(t, both.Slash.Deprecated)
		assert.Equal(t, []string{"modern"}, both.Slash.Names)
	})

	t.Run("label_command shorthand defaults remove_label to true", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"label_command": "triage"})
		require.NoError(t, err)
		assert.Equal(t, []string{"triage"}, cfg.Label.Names)
		assert.Nil(t, cfg.Label.Events)
		assert.False(t, cfg.Label.Decentralized)
		assert.True(t, cfg.Label.RemoveLabel)
	})

	t.Run("label_command object merges name and names, parses strategy and remove_label", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"label_command": map[string]any{
				"name":         []any{"deploy", 1},
				"names":        []any{"review", true},
				"events":       []any{"issues", "pull_request"},
				"strategy":     "decentralized",
				"remove_label": false,
			},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy", "review"}, cfg.Label.Names)
		assert.Equal(t, []string{"issues", "pull_request"}, cfg.Label.Events)
		assert.True(t, cfg.Label.Decentralized)
		assert.False(t, cfg.Label.RemoveLabel)
	})
}

func TestResolve(t *testing.T) {
	t.Run("defaults names from DefaultName when null or empty object", func(t *testing.T) {
		onMap := map[string]any{
			"slash_command": nil,
			"label_command": map[string]any{},
		}
		cfg, err := Decode(onMap)
		require.NoError(t, err)

		resolved, err := Resolve(cfg, ResolveOptions{
			DefaultName: "my-workflow",
			OnEvents:    onMap,
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"my-workflow"}, resolved.Slash.Names)
		assert.Equal(t, []string{"my-workflow"}, resolved.Label.Names)
		assert.True(t, resolved.Label.RemoveLabel)
		assert.True(t, resolved.HasAny())
	})

	t.Run("preserves command activation when DefaultName is empty", func(t *testing.T) {
		onMap := map[string]any{
			"slash_command": nil,
			"label_command": map[string]any{},
		}
		cfg, err := Decode(onMap)
		require.NoError(t, err)

		resolved, err := Resolve(cfg, ResolveOptions{
			DefaultName: "",
			OnEvents:    onMap,
		})
		require.NoError(t, err)
		assert.Equal(t, []string{""}, resolved.Slash.Names)
		assert.Equal(t, []string{""}, resolved.Label.Names)
		assert.True(t, resolved.HasAny())
	})

	t.Run("inline slash_command rejects conflicting events and allows non-conflicting types", func(t *testing.T) {
		for _, eventName := range []string{"issues", "issue_comment", "pull_request", "pull_request_review_comment"} {
			onMap := map[string]any{
				"slash_command": "review",
				eventName:       map[string]any{"types": []any{"opened"}},
			}
			cfg, err := Decode(onMap)
			require.NoError(t, err)
			_, err = Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: onMap})
			require.ErrorContains(t, err, "'slash_command' and '"+eventName+"' triggers are mutually exclusive")
		}

		// Deprecated command key uses 'command' in conflict error.
		deprecatedOn := map[string]any{
			"command": "review",
			"issues":  map[string]any{"types": []string{"opened"}},
		}
		cfg, err := Decode(deprecatedOn)
		require.NoError(t, err)
		_, err = Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: deprecatedOn})
		require.ErrorContains(t, err, "'command' and 'issues' triggers are mutually exclusive")

		// Non-conflicting issues/pull_request types are allowed.
		allowedOn := map[string]any{
			"slash_command": "review",
			"issues":        map[string]any{"types": []any{"labeled", "unlabeled"}},
			"pull_request":  map[string]any{"types": []string{"ready_for_review"}},
		}
		cfg, err = Decode(allowedOn)
		require.NoError(t, err)
		resolved, err := Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: allowedOn})
		require.NoError(t, err)
		assert.Equal(t, []string{"review"}, resolved.Slash.Names)
	})

	t.Run("centralized slash_command allows conflicting events", func(t *testing.T) {
		onMap := map[string]any{
			"slash_command": map[string]any{"name": "review", "strategy": "centralized"},
			"issue_comment": map[string]any{"types": []any{"created"}},
		}
		other := map[string]any{"issue_comment": map[string]any{"types": []any{"created"}}}
		cfg, err := Decode(onMap)
		require.NoError(t, err)
		resolved, err := Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: onMap, OtherEvents: other})
		require.NoError(t, err)
		assert.True(t, resolved.Slash.Centralized)
		assert.Equal(t, other, resolved.Slash.OtherEvents)
	})

	t.Run("inline label_command rejects non-label events and allows label-only types", func(t *testing.T) {
		for _, eventName := range []string{"issues", "pull_request", "discussion"} {
			onMap := map[string]any{
				"label_command": "triage",
				eventName:       map[string]any{"types": []any{"opened"}},
			}
			cfg, err := Decode(onMap)
			require.NoError(t, err)
			_, err = Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: onMap})
			require.ErrorContains(t, err, "'label_command' requires only labeled/unlabeled event types, but '"+eventName+"'")
		}

		allowedOn := map[string]any{
			"label_command": "triage",
			"issues":        map[string]any{"types": []any{"labeled", "unlabeled"}},
		}
		cfg, err := Decode(allowedOn)
		require.NoError(t, err)
		resolved, err := Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: allowedOn})
		require.NoError(t, err)
		assert.Equal(t, []string{"triage"}, resolved.Label.Names)
	})

	t.Run("decentralized label_command allows non-label events and attaches OtherEvents", func(t *testing.T) {
		onMap := map[string]any{
			"label_command": map[string]any{"name": "triage", "strategy": "decentralized"},
			"pull_request":  map[string]any{"types": []any{"opened"}},
		}
		other := map[string]any{"pull_request": map[string]any{"types": []any{"opened"}}}
		cfg, err := Decode(onMap)
		require.NoError(t, err)
		resolved, err := Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: onMap, OtherEvents: other})
		require.NoError(t, err)
		assert.True(t, resolved.Label.Decentralized)
		assert.Equal(t, other, resolved.Label.OtherEvents)
		assert.Nil(t, resolved.Slash.OtherEvents)
	})

	t.Run("when both slash and label commands exist, OtherEvents attaches to slash", func(t *testing.T) {
		onMap := map[string]any{
			"slash_command": "review",
			"label_command": "triage",
			"push":          map[string]any{"branches": []any{"main"}},
		}
		other := map[string]any{"push": map[string]any{"branches": []any{"main"}}}
		cfg, err := Decode(onMap)
		require.NoError(t, err)
		resolved, err := Resolve(cfg, ResolveOptions{DefaultName: "wf", OnEvents: onMap, OtherEvents: other})
		require.NoError(t, err)
		assert.Equal(t, other, resolved.Slash.OtherEvents)
		assert.Nil(t, resolved.Label.OtherEvents)

		// Mutating caller map does not mutate resolved OtherEvents.
		other["workflow_dispatch"] = nil
		assert.NotContains(t, resolved.Slash.OtherEvents, "workflow_dispatch")
	})
}

func TestDryRun(t *testing.T) {
	cfg := Config{
		Slash: SlashConfig{
			Names:       []string{"review"},
			Centralized: true,
			Placeholder: "hint",
		},
		Label: LabelConfig{
			Names:         []string{"triage"},
			Events:        []string{"issues"},
			Decentralized: true,
			RemoveLabel:   true,
		},
	}

	dry := cfg.DryRun()
	assert.False(t, dry.Label.RemoveLabel)
	assert.True(t, cfg.Label.RemoveLabel, "DryRun must not mutate receiver")
	assert.Equal(t, cfg.Slash, dry.Slash)
	assert.Equal(t, cfg.Label.Names, dry.Label.Names)
	assert.Equal(t, cfg.Label.Events, dry.Label.Events)
	assert.Equal(t, cfg.Label.Decentralized, dry.Label.Decentralized)
	assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")
}

func TestParseEvents(t *testing.T) {
	assert.Nil(t, ParseEvents(nil))
	assert.Nil(t, ParseEvents("*"))
	assert.Equal(t, []string{"issues"}, ParseEvents("issues"))
	assert.Equal(t, []string{"issues", "issue_comment"}, ParseEvents([]any{"issues", 123, "issue_comment"}))
	assert.Equal(t, []string{"issues", "pull_request"}, ParseEvents([]string{"issues", "pull_request"}))
	assert.Nil(t, ParseEvents([]any{}))
	assert.Nil(t, ParseEvents([]string{}))
	assert.Nil(t, ParseEvents(42))
}
