//go:build !integration

package activationfeedback

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZeroConfig(t *testing.T) {
	var cfg Config
	assert.False(t, cfg.Reaction.Configured())
	assert.False(t, cfg.Reaction.Active())
	assert.True(t, cfg.Reaction.IncludesIssues())
	assert.True(t, cfg.Reaction.IncludesPullRequests())
	assert.True(t, cfg.Reaction.IncludesDiscussions())
	assert.False(t, cfg.Reaction.CleanupEnabled())
	assert.False(t, cfg.StatusComment.Configured())
	assert.False(t, cfg.StatusComment.Enabled())
	assert.False(t, cfg.StatusComment.Started())
	assert.False(t, cfg.StatusComment.FailureOnly())
	assert.True(t, cfg.StatusComment.IncludesIssues())
	assert.True(t, cfg.StatusComment.IncludesPullRequests())
	assert.True(t, cfg.StatusComment.IncludesDiscussions())
	assert.False(t, cfg.LockForAgent)
}

func TestDecodeReactionScalar(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		wantType ReactionType
		wantErr  string
	}{
		{name: "string +1", input: "+1", wantType: ReactionPlusOne},
		{name: "string -1", input: "-1", wantType: ReactionMinusOne},
		{name: "string laugh", input: "laugh", wantType: ReactionLaugh},
		{name: "string confused", input: "confused", wantType: ReactionConfused},
		{name: "string heart", input: "heart", wantType: ReactionHeart},
		{name: "string hooray", input: "hooray", wantType: ReactionHooray},
		{name: "string rocket", input: "rocket", wantType: ReactionRocket},
		{name: "string eyes", input: "eyes", wantType: ReactionEyes},
		{name: "string none", input: "none", wantType: ReactionNone},
		{name: "int 1 becomes +1", input: int(1), wantType: ReactionPlusOne},
		{name: "int -1 becomes -1", input: int(-1), wantType: ReactionMinusOne},
		{name: "int64 1 becomes +1", input: int64(1), wantType: ReactionPlusOne},
		{name: "int64 -1 becomes -1", input: int64(-1), wantType: ReactionMinusOne},
		{name: "uint64 1 becomes +1", input: uint64(1), wantType: ReactionPlusOne},
		{name: "float64 1.0 becomes +1", input: float64(1.0), wantType: ReactionPlusOne},
		{name: "float64 -1.0 becomes -1", input: float64(-1.0), wantType: ReactionMinusOne},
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
			cfg, err := Decode(map[string]any{"reaction": tt.input})
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, cfg.Reaction.Type)
			assert.True(t, cfg.Reaction.Configured())
			assert.True(t, cfg.Reaction.IncludesIssues())
			assert.True(t, cfg.Reaction.IncludesPullRequests())
			assert.True(t, cfg.Reaction.IncludesDiscussions())
			assert.False(t, cfg.Reaction.RemoveOnComplete)
		})
	}
}

func TestDecodeReactionObject(t *testing.T) {
	t.Run("empty object defaults to eyes with all targets enabled", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"reaction": map[string]any{}})
		require.NoError(t, err)
		assert.Equal(t, ReactionConfig{Type: ReactionEyes}, cfg.Reaction)
		assert.True(t, cfg.Reaction.Active())
		assert.True(t, cfg.Reaction.IncludesIssues())
		assert.True(t, cfg.Reaction.IncludesPullRequests())
		assert.True(t, cfg.Reaction.IncludesDiscussions())
		assert.False(t, cfg.Reaction.CleanupEnabled())
	})

	t.Run("per-event switches and remove-on-complete", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"reaction": map[string]any{
				"type":               "rocket",
				"issues":             false,
				"pull-requests":      true,
				"discussions":        false,
				"remove-on-complete": true,
			},
		})
		require.NoError(t, err)
		assert.Equal(t, ReactionConfig{
			Type:                 ReactionRocket,
			RemoveOnComplete:     true,
			IssuesDisabled:       true,
			PullRequestsDisabled: false,
			DiscussionsDisabled:  true,
		}, cfg.Reaction)
		assert.False(t, cfg.Reaction.IncludesIssues())
		assert.True(t, cfg.Reaction.IncludesPullRequests())
		assert.False(t, cfg.Reaction.IncludesDiscussions())
		assert.True(t, cfg.Reaction.CleanupEnabled())
	})

	t.Run("type none disables cleanup even when remove-on-complete is true", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"reaction": map[string]any{
				"type":               "none",
				"remove-on-complete": true,
			},
		})
		require.NoError(t, err)
		assert.Equal(t, ReactionNone, cfg.Reaction.Type)
		assert.True(t, cfg.Reaction.Configured())
		assert.False(t, cfg.Reaction.Active())
		assert.True(t, cfg.Reaction.RemoveOnComplete)
		assert.False(t, cfg.Reaction.CleanupEnabled())
	})

	t.Run("numeric type in object", func(t *testing.T) {
		cfg, err := Decode(map[string]any{"reaction": map[string]any{"type": 1}})
		require.NoError(t, err)
		assert.Equal(t, ReactionPlusOne, cfg.Reaction.Type)
	})

	t.Run("all targets disabled is rejected", func(t *testing.T) {
		_, err := Decode(map[string]any{
			"reaction": map[string]any{
				"type":          "eyes",
				"issues":        false,
				"pull-requests": false,
				"discussions":   false,
			},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction object has all targets disabled")
	})

	t.Run("non-boolean target fields are rejected", func(t *testing.T) {
		for _, field := range []string{"issues", "pull-requests", "discussions", "remove-on-complete"} {
			_, err := Decode(map[string]any{"reaction": map[string]any{field: "sometimes"}})
			require.Error(t, err, field)
			assert.Contains(t, err.Error(), "reaction."+field+" has type string, expected a boolean value")
		}
	})

	t.Run("invalid object type is rejected", func(t *testing.T) {
		_, err := Decode(map[string]any{"reaction": map[string]any{"type": "thumbsup"}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction value 'thumbsup' is not supported. Valid reactions are:")
	})
}

func TestDecodeEmptyOrNilOnMap(t *testing.T) {
	for _, input := range []map[string]any{nil, {}} {
		cfg, err := Decode(input)
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
	}
}

func TestDecodeStatusComment(t *testing.T) {
	tests := []struct {
		name    string
		on      map[string]any
		want    StatusCommentConfig
		wantErr string
	}{
		{
			name: "absent",
			on:   map[string]any{"issues": map[string]any{"types": []any{"opened"}}},
			want: StatusCommentConfig{},
		},
		{
			name: "boolean true",
			on:   map[string]any{"status-comment": true},
			want: StatusCommentConfig{Mode: StatusCommentEnabled},
		},
		{
			name: "boolean false",
			on:   map[string]any{"status-comment": false},
			want: StatusCommentConfig{Mode: StatusCommentDisabled},
		},
		{
			name: "failure-only",
			on:   map[string]any{"status-comment": "failure-only"},
			want: StatusCommentConfig{Mode: StatusCommentFailureOnly},
		},
		{
			name: "empty object enables all targets",
			on:   map[string]any{"status-comment": map[string]any{}},
			want: StatusCommentConfig{Mode: StatusCommentEnabled},
		},
		{
			name: "object disabling issues",
			on:   map[string]any{"status-comment": map[string]any{"issues": false}},
			want: StatusCommentConfig{Mode: StatusCommentEnabled, IssuesDisabled: true},
		},
		{
			name: "object disabling pull-requests and discussions",
			on: map[string]any{
				"status-comment": map[string]any{
					"pull-requests": false,
					"discussions":   false,
				},
			},
			want: StatusCommentConfig{
				Mode:                 StatusCommentEnabled,
				PullRequestsDisabled: true,
				DiscussionsDisabled:  true,
			},
		},
		{
			name: "object with all targets disabled fails",
			on: map[string]any{
				"status-comment": map[string]any{
					"issues":        false,
					"pull-requests": false,
					"discussions":   false,
				},
			},
			wantErr: "status-comment object requires at least one target to be enabled (issues, pull-requests, or discussions)",
		},
		{
			name:    "unsupported string fails",
			on:      map[string]any{"status-comment": "always"},
			wantErr: "status-comment expects a boolean, failure-only, or an object, got string",
		},
		{
			name:    "explicit nil fails",
			on:      map[string]any{"status-comment": nil},
			wantErr: "status-comment expects a boolean, failure-only, or an object, got <nil>",
		},
		{
			name:    "invalid issues target type fails",
			on:      map[string]any{"status-comment": map[string]any{"issues": "yes"}},
			wantErr: "status-comment.issues expects a boolean value, got string",
		},
		{
			name:    "invalid pull-requests target type fails",
			on:      map[string]any{"status-comment": map[string]any{"pull-requests": 1}},
			wantErr: "status-comment.pull-requests expects a boolean value, got int",
		},
		{
			name:    "invalid discussions target type fails",
			on:      map[string]any{"status-comment": map[string]any{"discussions": []string{}}},
			wantErr: "status-comment.discussions expects a boolean value, got []string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode(tt.on)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.StatusComment)
		})
	}
}

func TestDecodeLockForAgent(t *testing.T) {
	tests := []struct {
		name    string
		on      map[string]any
		want    bool
		wantErr string
	}{
		{
			name: "issues lock-for-agent true",
			on:   map[string]any{"issues": map[string]any{"lock-for-agent": true}},
			want: true,
		},
		{
			name: "issue_comment lock-for-agent true",
			on:   map[string]any{"issue_comment": map[string]any{"lock-for-agent": true}},
			want: true,
		},
		{
			name: "issues true overridden by issue_comment false preserves trigger order",
			on: map[string]any{
				"issues":        map[string]any{"lock-for-agent": true},
				"issue_comment": map[string]any{"lock-for-agent": false},
			},
			want: false,
		},
		{
			name: "issues false overridden by issue_comment true",
			on: map[string]any{
				"issues":        map[string]any{"lock-for-agent": false},
				"issue_comment": map[string]any{"lock-for-agent": true},
			},
			want: true,
		},
		{
			name: "pull_request lock-for-agent ignored",
			on:   map[string]any{"pull_request": map[string]any{"lock-for-agent": true}},
			want: false,
		},
		{
			name: "non-map issues trigger ignored",
			on:   map[string]any{"issues": nil},
			want: false,
		},
		{
			name:    "non-boolean issues lock-for-agent fails",
			on:      map[string]any{"issues": map[string]any{"lock-for-agent": "yes"}},
			wantErr: "on.issues.lock-for-agent expects a boolean value, got string",
		},
		{
			name:    "non-boolean issue_comment lock-for-agent fails",
			on:      map[string]any{"issue_comment": map[string]any{"lock-for-agent": 1}},
			wantErr: "on.issue_comment.lock-for-agent expects a boolean value, got int",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode(tt.on)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.LockForAgent)
		})
	}
}

func TestResolve(t *testing.T) {
	t.Run("non-command workflow leaves unconfigured reaction and status-comment off", func(t *testing.T) {
		resolved, err := Resolve(Config{}, false)
		require.NoError(t, err)
		assert.False(t, resolved.Reaction.Configured())
		assert.False(t, resolved.Reaction.Active())
		assert.False(t, resolved.StatusComment.Configured())
		assert.False(t, resolved.StatusComment.Enabled())
		assert.False(t, resolved.StatusComment.Started())
	})

	t.Run("command workflow defaults unconfigured reaction to eyes and status-comment to enabled", func(t *testing.T) {
		resolved, err := Resolve(Config{}, true)
		require.NoError(t, err)
		assert.Equal(t, ReactionConfig{Type: ReactionEyes}, resolved.Reaction)
		assert.True(t, resolved.Reaction.Active())
		assert.True(t, resolved.StatusComment.Configured())
		assert.True(t, resolved.StatusComment.Enabled())
		assert.True(t, resolved.StatusComment.Started())
		assert.False(t, resolved.StatusComment.FailureOnly())
		assert.True(t, resolved.StatusComment.IncludesIssues())
		assert.True(t, resolved.StatusComment.IncludesPullRequests())
		assert.True(t, resolved.StatusComment.IncludesDiscussions())
	})

	t.Run("explicit reaction none overrides command default without suppressing status-comment", func(t *testing.T) {
		resolved, err := Resolve(Config{
			Reaction: ReactionConfig{Type: ReactionNone},
		}, true)
		require.NoError(t, err)
		assert.Equal(t, ReactionConfig{Type: ReactionNone}, resolved.Reaction)
		assert.True(t, resolved.Reaction.Configured())
		assert.False(t, resolved.Reaction.Active())
		assert.True(t, resolved.StatusComment.Started())
	})

	t.Run("explicit reaction is preserved with command trigger", func(t *testing.T) {
		in := ReactionConfig{Type: ReactionHeart, RemoveOnComplete: true, PullRequestsDisabled: true}
		resolved, err := Resolve(Config{Reaction: in}, true)
		require.NoError(t, err)
		assert.Equal(t, in, resolved.Reaction)
	})

	t.Run("explicit false stays disabled on command workflow", func(t *testing.T) {
		resolved, err := Resolve(Config{
			StatusComment: StatusCommentConfig{Mode: StatusCommentDisabled},
		}, true)
		require.NoError(t, err)
		assert.Equal(t, ReactionEyes, resolved.Reaction.Type)
		assert.True(t, resolved.StatusComment.Configured())
		assert.False(t, resolved.StatusComment.Enabled())
		assert.False(t, resolved.StatusComment.Started())
	})

	t.Run("failure-only requires command trigger", func(t *testing.T) {
		_, err := Resolve(Config{
			StatusComment: StatusCommentConfig{Mode: StatusCommentFailureOnly},
		}, false)
		require.EqualError(t, err, "status-comment: failure-only requires a slash_command or label_command trigger")
	})

	t.Run("failure-only succeeds with command trigger", func(t *testing.T) {
		resolved, err := Resolve(Config{
			StatusComment: StatusCommentConfig{Mode: StatusCommentFailureOnly},
			LockForAgent:  true,
		}, true)
		require.NoError(t, err)
		assert.Equal(t, ReactionEyes, resolved.Reaction.Type)
		assert.True(t, resolved.StatusComment.Configured())
		assert.True(t, resolved.StatusComment.Enabled())
		assert.False(t, resolved.StatusComment.Started())
		assert.True(t, resolved.StatusComment.FailureOnly())
		assert.True(t, resolved.LockForAgent)
	})

	t.Run("object form preserves target filters on command workflow", func(t *testing.T) {
		resolved, err := Resolve(Config{
			StatusComment: StatusCommentConfig{
				Mode:                 StatusCommentEnabled,
				PullRequestsDisabled: true,
			},
		}, true)
		require.NoError(t, err)
		assert.True(t, resolved.StatusComment.Started())
		assert.True(t, resolved.StatusComment.IncludesIssues())
		assert.False(t, resolved.StatusComment.IncludesPullRequests())
		assert.True(t, resolved.StatusComment.IncludesDiscussions())
	})
}

func TestDryRun(t *testing.T) {
	original := Config{
		Reaction: ReactionConfig{
			Type:                 ReactionEyes,
			RemoveOnComplete:     true,
			PullRequestsDisabled: true,
		},
		StatusComment: StatusCommentConfig{
			Mode:                 StatusCommentFailureOnly,
			PullRequestsDisabled: true,
		},
		LockForAgent: true,
	}

	dry := original.DryRun()
	assert.Equal(t, ReactionNone, dry.Reaction.Type)
	assert.False(t, dry.Reaction.RemoveOnComplete)
	assert.False(t, dry.Reaction.Active())
	assert.False(t, dry.Reaction.CleanupEnabled())
	assert.Equal(t, StatusCommentDisabled, dry.StatusComment.Mode)
	assert.False(t, dry.StatusComment.Enabled())
	assert.False(t, dry.StatusComment.Started())
	assert.False(t, dry.StatusComment.FailureOnly())
	assert.False(t, dry.LockForAgent)
	assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")

	// Verify original is not mutated.
	assert.Equal(t, ReactionEyes, original.Reaction.Type)
	assert.True(t, original.Reaction.RemoveOnComplete)
	assert.Equal(t, StatusCommentFailureOnly, original.StatusComment.Mode)
	assert.True(t, original.LockForAgent)
}
