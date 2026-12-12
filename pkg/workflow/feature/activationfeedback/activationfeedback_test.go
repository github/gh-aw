//go:build !integration

package activationfeedback

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZeroConfig(t *testing.T) {
	var cfg Config
	assert.False(t, cfg.StatusComment.Configured())
	assert.False(t, cfg.StatusComment.Enabled())
	assert.False(t, cfg.StatusComment.Started())
	assert.False(t, cfg.StatusComment.FailureOnly())
	assert.True(t, cfg.StatusComment.IncludesIssues())
	assert.True(t, cfg.StatusComment.IncludesPullRequests())
	assert.True(t, cfg.StatusComment.IncludesDiscussions())
	assert.False(t, cfg.LockForAgent)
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
	t.Run("non-command workflow leaves unconfigured status-comment off", func(t *testing.T) {
		resolved, err := Resolve(Config{}, false)
		require.NoError(t, err)
		assert.False(t, resolved.StatusComment.Configured())
		assert.False(t, resolved.StatusComment.Enabled())
		assert.False(t, resolved.StatusComment.Started())
	})

	t.Run("command workflow defaults unconfigured status-comment to enabled", func(t *testing.T) {
		resolved, err := Resolve(Config{}, true)
		require.NoError(t, err)
		assert.True(t, resolved.StatusComment.Configured())
		assert.True(t, resolved.StatusComment.Enabled())
		assert.True(t, resolved.StatusComment.Started())
		assert.False(t, resolved.StatusComment.FailureOnly())
		assert.True(t, resolved.StatusComment.IncludesIssues())
		assert.True(t, resolved.StatusComment.IncludesPullRequests())
		assert.True(t, resolved.StatusComment.IncludesDiscussions())
	})

	t.Run("explicit false stays disabled on command workflow", func(t *testing.T) {
		resolved, err := Resolve(Config{
			StatusComment: StatusCommentConfig{Mode: StatusCommentDisabled},
		}, true)
		require.NoError(t, err)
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
		StatusComment: StatusCommentConfig{
			Mode:                 StatusCommentFailureOnly,
			PullRequestsDisabled: true,
		},
		LockForAgent: true,
	}

	dry := original.DryRun()
	assert.Equal(t, StatusCommentDisabled, dry.StatusComment.Mode)
	assert.False(t, dry.StatusComment.Enabled())
	assert.False(t, dry.StatusComment.Started())
	assert.False(t, dry.StatusComment.FailureOnly())
	assert.False(t, dry.LockForAgent)
	assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")

	// Verify original is not mutated.
	assert.Equal(t, StatusCommentFailureOnly, original.StatusComment.Mode)
	assert.True(t, original.LockForAgent)
}
