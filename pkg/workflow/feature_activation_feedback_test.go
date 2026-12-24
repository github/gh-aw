//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
)

func TestResolveActivationFeedbackAdapter(t *testing.T) {
	t.Run("command trigger defaults reaction to eyes and status-comment to enabled", func(t *testing.T) {
		data := &WorkflowData{}
		on := map[string]any{"slash_command": "review"}
		var err error
		data.Triggers.ActivationFeedback, err = resolveActivationFeedback(on, true)
		require.NoError(t, err)
		assert.Equal(t, activationfeedback.Config{
			Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
			StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
		}, data.Triggers.ActivationFeedback)
	})

	t.Run("explicit none disables command trigger reaction default while keeping status-comment", func(t *testing.T) {
		data := &WorkflowData{}
		on := map[string]any{"slash_command": "review", "reaction": "none"}
		var err error
		data.Triggers.ActivationFeedback, err = resolveActivationFeedback(on, true)
		require.NoError(t, err)
		assert.Equal(t, activationfeedback.ReactionConfig{Type: activationfeedback.ReactionNone}, data.Triggers.ActivationFeedback.Reaction)
		assert.False(t, data.Triggers.ActivationFeedback.Reaction.Active())
		assert.True(t, data.Triggers.ActivationFeedback.StatusComment.Started())
	})

	t.Run("object form populates targets and cleanup", func(t *testing.T) {
		data := &WorkflowData{}
		on := map[string]any{
			"reaction": map[string]any{
				"type":               "heart",
				"pull-requests":      false,
				"remove-on-complete": true,
			},
		}
		var err error
		data.Triggers.ActivationFeedback, err = resolveActivationFeedback(on, false)
		require.NoError(t, err)
		assert.Equal(t, activationfeedback.ReactionConfig{
			Type:                 activationfeedback.ReactionHeart,
			RemoveOnComplete:     true,
			PullRequestsDisabled: true,
		}, data.Triggers.ActivationFeedback.Reaction)
		assert.True(t, data.Triggers.ActivationFeedback.Reaction.IncludesIssues())
		assert.False(t, data.Triggers.ActivationFeedback.Reaction.IncludesPullRequests())
		assert.True(t, data.Triggers.ActivationFeedback.Reaction.IncludesDiscussions())
		assert.True(t, reactionCleanupEnabled(data.Triggers))
	})

	t.Run("explicit null reaction is an error", func(t *testing.T) {
		data := &WorkflowData{}
		on := map[string]any{"reaction": nil}
		var err error
		data.Triggers.ActivationFeedback, err = resolveActivationFeedback(on, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction has type <nil>")
	})

	t.Run("scalar on section leaves activation feedback unconfigured", func(t *testing.T) {
		data := &WorkflowData{}
		var err error
		data.Triggers.ActivationFeedback, err = resolveActivationFeedback(nil, false)
		require.NoError(t, err)
		assert.Equal(t, activationfeedback.Config{}, data.Triggers.ActivationFeedback)
	})
}
