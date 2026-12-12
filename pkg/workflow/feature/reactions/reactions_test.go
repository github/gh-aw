//go:build !integration

package reactions_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/reactions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeScalar(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		wantType reactions.Type
		wantErr  string
	}{
		{name: "string +1", input: "+1", wantType: reactions.TypePlusOne},
		{name: "string -1", input: "-1", wantType: reactions.TypeMinusOne},
		{name: "string laugh", input: "laugh", wantType: reactions.TypeLaugh},
		{name: "string confused", input: "confused", wantType: reactions.TypeConfused},
		{name: "string heart", input: "heart", wantType: reactions.TypeHeart},
		{name: "string hooray", input: "hooray", wantType: reactions.TypeHooray},
		{name: "string rocket", input: "rocket", wantType: reactions.TypeRocket},
		{name: "string eyes", input: "eyes", wantType: reactions.TypeEyes},
		{name: "string none", input: "none", wantType: reactions.TypeNone},
		{name: "int 1 becomes +1", input: int(1), wantType: reactions.TypePlusOne},
		{name: "int -1 becomes -1", input: int(-1), wantType: reactions.TypeMinusOne},
		{name: "int64 1 becomes +1", input: int64(1), wantType: reactions.TypePlusOne},
		{name: "int64 -1 becomes -1", input: int64(-1), wantType: reactions.TypeMinusOne},
		{name: "uint64 1 becomes +1", input: uint64(1), wantType: reactions.TypePlusOne},
		{name: "float64 1.0 becomes +1", input: float64(1.0), wantType: reactions.TypePlusOne},
		{name: "float64 -1.0 becomes -1", input: float64(-1.0), wantType: reactions.TypeMinusOne},
		{name: "unsupported string", input: "thumbsup", wantErr: "reaction value 'thumbsup' is not supported. Valid reactions are:"},
		{name: "empty string", input: "", wantErr: "reaction value '' is not supported. Valid reactions are:"},
		{name: "random string", input: "random", wantErr: "reaction value 'random' is not supported. Valid reactions are:"},
		{name: "uppercase rejected", input: "HEART", wantErr: "reaction value 'HEART' is not supported. Valid reactions are:"},
		{name: "mixed case rejected", input: "Laugh", wantErr: "reaction value 'Laugh' is not supported. Valid reactions are:"},
		{name: "int 2 invalid", input: int(2), wantErr: "reaction value '2' is not supported, expected one of"},
		{name: "int 0 invalid", input: int(0), wantErr: "reaction value '0' is not supported, expected one of"},
		{name: "uint64 2 invalid", input: uint64(2), wantErr: "reaction value '2' is not supported, expected one of"},
		{name: "float64 2.0 invalid", input: float64(2.0), wantErr: "reaction value '2' is not supported, expected one of"},
		{name: "bool invalid", input: true, wantErr: "reaction has type bool, expected a string or integer value"},
		{name: "nil invalid", input: nil, wantErr: "reaction has type <nil>, expected a string or integer value"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := reactions.Decode(tt.input)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, cfg.Type)
			assert.True(t, cfg.Configured())
			assert.True(t, cfg.IncludesIssues())
			assert.True(t, cfg.IncludesPullRequests())
			assert.True(t, cfg.IncludesDiscussions())
			assert.False(t, cfg.RemoveOnComplete)
		})
	}
}

func TestDecodeObject(t *testing.T) {
	t.Run("empty object defaults to eyes with all targets enabled", func(t *testing.T) {
		cfg, err := reactions.Decode(map[string]any{})
		require.NoError(t, err)
		assert.Equal(t, reactions.Config{Type: reactions.TypeEyes}, cfg)
		assert.True(t, cfg.Active())
		assert.True(t, cfg.IncludesIssues())
		assert.True(t, cfg.IncludesPullRequests())
		assert.True(t, cfg.IncludesDiscussions())
		assert.False(t, cfg.CleanupEnabled())
	})

	t.Run("per-event switches and remove-on-complete", func(t *testing.T) {
		cfg, err := reactions.Decode(map[string]any{
			"type":               "rocket",
			"issues":             false,
			"pull-requests":      true,
			"discussions":        false,
			"remove-on-complete": true,
		})
		require.NoError(t, err)
		assert.Equal(t, reactions.Config{
			Type:                 reactions.TypeRocket,
			RemoveOnComplete:     true,
			IssuesDisabled:       true,
			PullRequestsDisabled: false,
			DiscussionsDisabled:  true,
		}, cfg)
		assert.False(t, cfg.IncludesIssues())
		assert.True(t, cfg.IncludesPullRequests())
		assert.False(t, cfg.IncludesDiscussions())
		assert.True(t, cfg.CleanupEnabled())
	})

	t.Run("type none disables cleanup even when remove-on-complete is true", func(t *testing.T) {
		cfg, err := reactions.Decode(map[string]any{
			"type":               "none",
			"remove-on-complete": true,
		})
		require.NoError(t, err)
		assert.Equal(t, reactions.TypeNone, cfg.Type)
		assert.True(t, cfg.Configured())
		assert.False(t, cfg.Active())
		assert.True(t, cfg.RemoveOnComplete)
		assert.False(t, cfg.CleanupEnabled())
	})

	t.Run("numeric type in object", func(t *testing.T) {
		cfg, err := reactions.Decode(map[string]any{"type": 1})
		require.NoError(t, err)
		assert.Equal(t, reactions.TypePlusOne, cfg.Type)
	})

	t.Run("all targets disabled is rejected", func(t *testing.T) {
		_, err := reactions.Decode(map[string]any{
			"type":          "eyes",
			"issues":        false,
			"pull-requests": false,
			"discussions":   false,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction object has all targets disabled")
	})

	t.Run("non-boolean target fields are rejected", func(t *testing.T) {
		for _, field := range []string{"issues", "pull-requests", "discussions", "remove-on-complete"} {
			_, err := reactions.Decode(map[string]any{field: "sometimes"})
			require.Error(t, err, field)
			assert.Contains(t, err.Error(), "reaction."+field+" has type string, expected a boolean value")
		}
	})

	t.Run("invalid object type is rejected", func(t *testing.T) {
		_, err := reactions.Decode(map[string]any{"type": "thumbsup"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction value 'thumbsup' is not supported. Valid reactions are:")
	})
}

func TestResolveCommandDefault(t *testing.T) {
	t.Run("defaults to eyes when command trigger is present and reaction is omitted", func(t *testing.T) {
		resolved := reactions.Resolve(reactions.Config{}, true)
		assert.Equal(t, reactions.Config{Type: reactions.TypeEyes}, resolved)
		assert.True(t, resolved.Active())
	})

	t.Run("stays unconfigured without command trigger", func(t *testing.T) {
		resolved := reactions.Resolve(reactions.Config{}, false)
		assert.Equal(t, reactions.Config{}, resolved)
		assert.False(t, resolved.Configured())
		assert.False(t, resolved.Active())
	})

	t.Run("explicit none overrides command trigger default", func(t *testing.T) {
		resolved := reactions.Resolve(reactions.Config{Type: reactions.TypeNone}, true)
		assert.Equal(t, reactions.Config{Type: reactions.TypeNone}, resolved)
		assert.True(t, resolved.Configured())
		assert.False(t, resolved.Active())
	})

	t.Run("explicit reaction is preserved with command trigger", func(t *testing.T) {
		in := reactions.Config{Type: reactions.TypeHeart, RemoveOnComplete: true, PullRequestsDisabled: true}
		assert.Equal(t, in, reactions.Resolve(in, true))
	})
}

func TestDryRun(t *testing.T) {
	original := reactions.Config{
		Type:                 reactions.TypeEyes,
		RemoveOnComplete:     true,
		PullRequestsDisabled: true,
	}
	dry := original.DryRun()
	assert.Equal(t, reactions.TypeNone, dry.Type)
	assert.False(t, dry.RemoveOnComplete)
	assert.False(t, dry.Active())
	assert.False(t, dry.CleanupEnabled())
	assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")
	assert.Equal(t, reactions.TypeEyes, original.Type, "DryRun must not mutate receiver")
	assert.True(t, original.RemoveOnComplete)
}
