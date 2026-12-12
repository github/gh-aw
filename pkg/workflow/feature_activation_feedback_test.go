//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveActivationFeedbackAdapter(t *testing.T) {
	t.Run("command trigger defaults reaction to eyes and status-comment to enabled", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"slash_command": "review"}}}
		require.NoError(t, NewCompiler().resolveActivationFeedback(data, true))
		assert.Equal(t, activationfeedback.Config{
			Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
			StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
		}, data.Slices.ActivationFeedback)
	})

	t.Run("explicit none disables command trigger reaction default while keeping status-comment", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"slash_command": "review", "reaction": "none"}}}
		require.NoError(t, NewCompiler().resolveActivationFeedback(data, true))
		assert.Equal(t, activationfeedback.ReactionConfig{Type: activationfeedback.ReactionNone}, data.Slices.ActivationFeedback.Reaction)
		assert.False(t, data.Slices.ActivationFeedback.Reaction.Active())
		assert.True(t, data.Slices.ActivationFeedback.StatusComment.Started())
	})

	t.Run("object form populates targets and cleanup", func(t *testing.T) {
		data := &WorkflowData{
			ParsedFrontmatter: &FrontmatterConfig{
				On: map[string]any{
					"reaction": map[string]any{
						"type":               "heart",
						"pull-requests":      false,
						"remove-on-complete": true,
					},
				},
			},
		}
		require.NoError(t, NewCompiler().resolveActivationFeedback(data, false))
		assert.Equal(t, activationfeedback.ReactionConfig{
			Type:                 activationfeedback.ReactionHeart,
			RemoveOnComplete:     true,
			PullRequestsDisabled: true,
		}, data.Slices.ActivationFeedback.Reaction)
		assert.True(t, data.Slices.ActivationFeedback.Reaction.IncludesIssues())
		assert.False(t, data.Slices.ActivationFeedback.Reaction.IncludesPullRequests())
		assert.True(t, data.Slices.ActivationFeedback.Reaction.IncludesDiscussions())
		assert.True(t, reactionCleanupEnabled(data))
	})

	t.Run("explicit null reaction is an error", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"reaction": nil}}}
		err := NewCompiler().resolveActivationFeedback(data, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction has type <nil>")
	})

	t.Run("scalar on section leaves activation feedback unconfigured", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{}}
		require.NoError(t, NewCompiler().resolveActivationFeedback(data, false))
		assert.Equal(t, activationfeedback.Config{}, data.Slices.ActivationFeedback)
	})
}
