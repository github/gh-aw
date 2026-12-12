//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/reactions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveReactionsAdapter(t *testing.T) {
	t.Run("command trigger defaults to eyes when reaction is omitted", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"slash_command": "review"}}}
		require.NoError(t, NewCompiler().resolveReactions(data, true))
		assert.Equal(t, reactions.Config{Type: reactions.TypeEyes}, data.Slices.Reactions)
	})

	t.Run("explicit none disables command trigger default", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"slash_command": "review", "reaction": "none"}}}
		require.NoError(t, NewCompiler().resolveReactions(data, true))
		assert.Equal(t, reactions.Config{Type: reactions.TypeNone}, data.Slices.Reactions)
		assert.False(t, data.Slices.Reactions.Active())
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
		require.NoError(t, NewCompiler().resolveReactions(data, false))
		assert.Equal(t, reactions.Config{
			Type:                 reactions.TypeHeart,
			RemoveOnComplete:     true,
			PullRequestsDisabled: true,
		}, data.Slices.Reactions)
		assert.True(t, data.Slices.Reactions.IncludesIssues())
		assert.False(t, data.Slices.Reactions.IncludesPullRequests())
		assert.True(t, data.Slices.Reactions.IncludesDiscussions())
		assert.True(t, reactionCleanupEnabled(data))
	})

	t.Run("explicit null reaction is an error", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: map[string]any{"reaction": nil}}}
		err := NewCompiler().resolveReactions(data, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reaction has type <nil>")
	})

	t.Run("scalar on section leaves reactions unconfigured", func(t *testing.T) {
		data := &WorkflowData{ParsedFrontmatter: &FrontmatterConfig{}}
		require.NoError(t, NewCompiler().resolveReactions(data, false))
		assert.Equal(t, reactions.Config{}, data.Slices.Reactions)
	})
}
