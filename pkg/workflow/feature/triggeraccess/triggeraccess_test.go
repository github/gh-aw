//go:build !integration

package triggeraccess_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeRolesAndDefaults(t *testing.T) {
	t.Run("omitted roles defaults in Resolve", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{"issues": map[string]any{"types": []any{"opened"}}}, nil)
		require.NoError(t, err)
		assert.Nil(t, cfg.Roles)

		resolved := triggeraccess.Resolve(cfg, nil)
		assert.Equal(t, []string{"admin", "maintainer", "write"}, resolved.Roles)
		assert.False(t, resolved.RolesAreAll())
	})

	t.Run("scalar and list on sections return default roles on Resolve", func(t *testing.T) {
		for _, on := range []any{nil, "push", []any{"push", "issues"}, []string{"workflow_dispatch"}} {
			cfg, err := triggeraccess.Decode(on, nil)
			require.NoError(t, err)
			resolved := triggeraccess.Resolve(cfg, nil)
			assert.Equal(t, []string{"admin", "maintainer", "write"}, resolved.Roles)
		}
	})

	t.Run("single role string", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{"roles": "write"}, nil)
		require.NoError(t, err)
		resolved := triggeraccess.Resolve(cfg, nil)
		assert.Equal(t, []string{"write"}, resolved.Roles)
	})

	t.Run("roles all", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{"roles": "all"}, nil)
		require.NoError(t, err)
		resolved := triggeraccess.Resolve(cfg, nil)
		assert.Equal(t, []string{"all"}, resolved.Roles)
		assert.True(t, resolved.RolesAreAll())
	})

	t.Run("roles array", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{"roles": []any{"admin", "write"}}, nil)
		require.NoError(t, err)
		resolved := triggeraccess.Resolve(cfg, nil)
		assert.Equal(t, []string{"admin", "write"}, resolved.Roles)
	})

	t.Run("explicit empty roles slice does not revert to defaults", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{"roles": []any{}}, nil)
		require.NoError(t, err)
		resolved := triggeraccess.Resolve(cfg, nil)
		assert.NotNil(t, resolved.Roles)
		assert.Empty(t, resolved.Roles)
	})

	t.Run("rejects invalid roles types", func(t *testing.T) {
		_, err := triggeraccess.Decode(map[string]any{"roles": 42}, nil)
		require.ErrorContains(t, err, "on.roles must be a string or list of strings")

		_, err = triggeraccess.Decode(map[string]any{"roles": []any{"admin", 123}}, nil)
		require.ErrorContains(t, err, "on.roles list items must be strings")
	})

	t.Run("rejects invalid on section format", func(t *testing.T) {
		_, err := triggeraccess.Decode(123, nil)
		require.ErrorContains(t, err, "invalid on: section format")
	})
}

func TestDecodeAndResolveBots(t *testing.T) {
	t.Run("merges main and ordered imported bots with dedup and alias expansion", func(t *testing.T) {
		mainCfg, err := triggeraccess.Decode(map[string]any{
			"bots": []any{"dependabot[bot]", "", "renovate[bot]"},
		}, nil)
		require.NoError(t, err)

		imp1, err := triggeraccess.DecodeBots(map[string]any{"bots": []any{"renovate[bot]", "copilot"}})
		require.NoError(t, err)
		imp2, err := triggeraccess.DecodeBots(map[string]any{"bots": "github-actions[bot]"})
		require.NoError(t, err)

		resolved := triggeraccess.Resolve(mainCfg, [][]string{imp1, imp2})
		assert.Equal(t, []string{
			"dependabot[bot]",
			"renovate[bot]",
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
			"github-actions[bot]",
		}, resolved.Bots)
	})

	t.Run("no main or imported bots leaves Bots nil", func(t *testing.T) {
		resolved := triggeraccess.Resolve(triggeraccess.Config{}, nil)
		assert.Nil(t, resolved.Bots)
	})

	t.Run("rejects invalid bots types", func(t *testing.T) {
		_, err := triggeraccess.DecodeBots(map[string]any{"bots": 42})
		require.ErrorContains(t, err, "on.bots must be a string or list of strings")

		_, err = triggeraccess.DecodeBots(map[string]any{"bots": []any{"dependabot[bot]", true}})
		require.ErrorContains(t, err, "on.bots list items must be strings")
	})
}

func TestDecodeAllowBotAuthoredTriggerComment(t *testing.T) {
	cfg, err := triggeraccess.Decode(map[string]any{
		"allow-bot-authored-trigger-comment": true,
	}, nil)
	require.NoError(t, err)
	assert.True(t, cfg.AllowBotAuthoredTriggerComment)

	resolved := triggeraccess.Resolve(cfg, nil)
	assert.True(t, resolved.AllowBotAuthoredTriggerComment)

	_, err = triggeraccess.Decode(map[string]any{
		"allow-bot-authored-trigger-comment": "yes",
	}, nil)
	require.ErrorContains(t, err, "on.allow-bot-authored-trigger-comment must be a boolean")
}

func TestDecodeUserRateLimit(t *testing.T) {
	t.Run("explicit fields", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(nil, map[string]any{
			"max-runs-per-window": 3,
			"window":              45,
			"events":              []any{"issue_comment"},
			"ignored-roles":       []any{"admin"},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.RateLimit)
		assert.Equal(t, 3, cfg.RateLimit.Max)
		assert.Equal(t, 45, cfg.RateLimit.Window)
		assert.Equal(t, 3, cfg.RateLimit.EffectiveMax())
		assert.Equal(t, 45, cfg.RateLimit.EffectiveWindow())
		assert.Equal(t, []string{"issue_comment"}, cfg.RateLimit.Events)
		assert.Equal(t, []string{"admin"}, cfg.RateLimit.IgnoredRoles)
	})

	t.Run("defaults ignored-roles and infers events from triggers", func(t *testing.T) {
		cfg, err := triggeraccess.Decode(map[string]any{
			"push":              map[string]any{},
			"issue_comment":     map[string]any{"types": []any{"created"}},
			"workflow_dispatch": nil,
		}, map[string]any{
			"max-runs-per-window": 5,
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.RateLimit)
		assert.Equal(t, []string{"issue_comment", "workflow_dispatch"}, cfg.RateLimit.Events)
		assert.Equal(t, []string{"admin", "maintain", "write"}, cfg.RateLimit.IgnoredRoles)
		assert.Equal(t, constants.DefaultRateLimitWindow, cfg.RateLimit.EffectiveWindow())
	})

	t.Run("explicit empty ignored-roles stays empty", func(t *testing.T) {
		cfg, err := triggeraccess.Decode("workflow_dispatch", map[string]any{
			"max-runs-per-window": 2,
			"ignored-roles":       []any{},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.RateLimit)
		assert.Empty(t, cfg.RateLimit.IgnoredRoles)
		assert.Equal(t, []string{"workflow_dispatch"}, cfg.RateLimit.Events)
	})

	t.Run("expression max-runs-per-window and legacy keys keep zero Max with default effective max", func(t *testing.T) {
		for _, rl := range []map[string]any{
			{"max-runs-per-window": "${{ inputs.max }}"},
			{"max-runs": 4},
			{"max": 2},
		} {
			cfg, err := triggeraccess.Decode(nil, rl)
			require.NoError(t, err)
			require.NotNil(t, cfg.RateLimit)
			assert.Zero(t, cfg.RateLimit.Max)
			assert.Equal(t, constants.DefaultRateLimitMax, cfg.RateLimit.EffectiveMax())
		}
	})

	t.Run("rejects invalid user-rate-limit types", func(t *testing.T) {
		_, err := triggeraccess.Decode(nil, "invalid")
		require.ErrorContains(t, err, "user-rate-limit must be an object")

		_, err = triggeraccess.Decode(nil, map[string]any{"max-runs-per-window": true})
		require.ErrorContains(t, err, "user-rate-limit.max-runs-per-window must be an integer")

		_, err = triggeraccess.Decode(nil, map[string]any{"max-runs-per-window": 1.5})
		require.ErrorContains(t, err, "user-rate-limit.max-runs-per-window must be an integer, got fractional number 1.5")

		_, err = triggeraccess.Decode(nil, map[string]any{"max-runs-per-window": ^uint64(0)})
		require.ErrorContains(t, err, "user-rate-limit.max-runs-per-window integer value")

		_, err = triggeraccess.Decode(nil, map[string]any{"window": "60m"})
		require.ErrorContains(t, err, "user-rate-limit.window must be an integer")

		_, err = triggeraccess.Decode(nil, map[string]any{"window": 3.5})
		require.ErrorContains(t, err, "user-rate-limit.window must be an integer, got fractional number 3.5")

		_, err = triggeraccess.Decode(nil, map[string]any{"window": float64(1 << 54)})
		require.ErrorContains(t, err, "user-rate-limit.window integer value")

		_, err = triggeraccess.Decode(nil, map[string]any{"events": 123})
		require.ErrorContains(t, err, "user-rate-limit.events must be a string or list of strings")

		_, err = triggeraccess.Decode(nil, map[string]any{"ignored-roles": []any{42}})
		require.ErrorContains(t, err, "user-rate-limit.ignored-roles list items must be strings")
	})
}

func TestInferRateLimitEvents(t *testing.T) {
	allProgrammatic := []string{
		"discussion",
		"discussion_comment",
		"issue_comment",
		"issues",
		"pull_request",
		"pull_request_review",
		"pull_request_review_comment",
		"repository_dispatch",
		"workflow_dispatch",
	}

	tests := []struct {
		name     string
		on       any
		expected []string
	}{
		{
			name:     "nil falls back to all programmatic events",
			on:       nil,
			expected: allProgrammatic,
		},
		{
			name: "map with multiple triggers",
			on: map[string]any{
				"issues":            map[string]any{"types": []any{"opened"}},
				"issue_comment":     map[string]any{"types": []any{"created"}},
				"workflow_dispatch": nil,
			},
			expected: []string{"issue_comment", "issues", "workflow_dispatch"},
		},
		{
			name: "map filters to programmatic triggers only",
			on: map[string]any{
				"push":     map[string]any{},
				"issues":   map[string]any{},
				"schedule": "daily",
			},
			expected: []string{"issues"},
		},
		{
			name:     "non-programmatic map falls back to all programmatic events",
			on:       map[string]any{"push": map[string]any{}, "schedule": "daily"},
			expected: allProgrammatic,
		},
		{
			name: "map with all programmatic triggers",
			on: map[string]any{
				"workflow_dispatch":           nil,
				"repository_dispatch":         nil,
				"issues":                      map[string]any{},
				"issue_comment":               map[string]any{},
				"pull_request":                map[string]any{},
				"pull_request_review":         map[string]any{},
				"pull_request_review_comment": map[string]any{},
				"discussion":                  map[string]any{},
				"discussion_comment":          map[string]any{},
			},
			expected: allProgrammatic,
		},
		{
			name:     "string programmatic trigger",
			on:       "issues",
			expected: []string{"issues"},
		},
		{
			name:     "string non-programmatic trigger falls back",
			on:       "push",
			expected: allProgrammatic,
		},
		{
			name:     "slice of triggers filters and sorts",
			on:       []any{"push", "workflow_dispatch", "issues"},
			expected: []string{"issues", "workflow_dispatch"},
		},
		{
			name:     "string slice filters and sorts",
			on:       []string{"repository_dispatch", "discussion"},
			expected: []string{"discussion", "repository_dispatch"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := triggeraccess.Decode(tt.on, map[string]any{})
			require.NoError(t, err)
			require.NotNil(t, cfg.RateLimit)
			assert.Equal(t, tt.expected, cfg.RateLimit.Events)
		})
	}
}

func TestDryRunNarrowing(t *testing.T) {
	rl := &triggeraccess.RateLimitConfig{Max: 3, Window: 30}

	tests := []struct {
		name          string
		roles         []string
		expectedRoles []string
	}{
		{
			name:          "keeps admin from admin and write",
			roles:         []string{"admin", "write"},
			expectedRoles: []string{"admin"},
		},
		{
			name:          "keeps maintain",
			roles:         []string{"maintain", "triage"},
			expectedRoles: []string{"maintain"},
		},
		{
			name:          "all falls back to admin and maintainer",
			roles:         []string{"all"},
			expectedRoles: []string{"admin", "maintainer"},
		},
		{
			name:          "empty falls back to admin and maintainer",
			roles:         nil,
			expectedRoles: []string{"admin", "maintainer"},
		},
		{
			name:          "preserves admin and maintainer",
			roles:         []string{"admin", "maintainer", "write"},
			expectedRoles: []string{"admin", "maintainer"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orig := triggeraccess.Config{
				Roles:                          tt.roles,
				Bots:                           []string{"dependabot[bot]"},
				AllowBotAuthoredTriggerComment: true,
				RateLimit:                      rl,
			}
			narrowed := orig.DryRun()
			assert.Equal(t, tt.expectedRoles, narrowed.Roles)
			assert.Nil(t, narrowed.Bots)
			assert.True(t, narrowed.AllowBotAuthoredTriggerComment)
			assert.Equal(t, rl, narrowed.RateLimit)
			// Original must remain untouched.
			assert.Equal(t, tt.roles, orig.Roles)
			assert.Equal(t, []string{"dependabot[bot]"}, orig.Bots)
		})
	}
}
