//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveSkipConditions(t *testing.T) {
	t.Run("prefers ParsedFrontmatter.On over raw frontmatter and merges imports", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			ParsedFrontmatter: &FrontmatterConfig{
				On: map[string]any{
					"skip-if-match": map[string]any{"query": "is:issue", "max": 4, "scope": "none"},
					"skip-roles":    []any{"admin"},
					"skip-bots":     []any{"dependabot[bot]"},
				},
			},
		}
		imports := &parser.ImportsResult{
			MergedSkipRoles: []string{"admin", "maintain"},
			MergedSkipBots:  []string{"copilot"},
		}
		// Raw frontmatter has an invalid on value to verify ParsedFrontmatter.On takes precedence.
		require.NoError(t, c.resolveSkipConditions(map[string]any{"on": 3}, data, imports))

		assert.Equal(t, &skipconditions.MatchConfig{Query: "is:issue", Max: 4, Scope: "none"}, data.Slices.SkipConditions.IfMatch)
		assert.Equal(t, []string{"admin", "maintain"}, data.Slices.SkipConditions.Roles)
		assert.Equal(t, []string{
			"dependabot[bot]",
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
		}, data.Slices.SkipConditions.Bots)
	})

	t.Run("scalar on still merges imported skip-roles and skip-bots", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			ParsedFrontmatter: &FrontmatterConfig{},
		}
		imports := &parser.ImportsResult{
			MergedSkipRoles: []string{"write"},
			MergedSkipBots:  []string{"renovate[bot]"},
		}
		require.NoError(t, c.resolveSkipConditions(map[string]any{"on": "push"}, data, imports))

		assert.Nil(t, data.Slices.SkipConditions.IfMatch)
		assert.Nil(t, data.Slices.SkipConditions.IfNoMatch)
		assert.Equal(t, []string{"write"}, data.Slices.SkipConditions.Roles)
		assert.Equal(t, []string{"renovate[bot]"}, data.Slices.SkipConditions.Bots)
		assert.True(t, skipConditionsRequirePreActivationJob(data))
	})

	t.Run("nil ParsedFrontmatter.On is authoritative and does not fall back to raw frontmatter", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			ParsedFrontmatter: &FrontmatterConfig{},
		}
		require.NoError(t, c.resolveSkipConditions(map[string]any{
			"on": map[string]any{
				"skip-if-match": "is:issue is:open",
			},
		}, data, nil))
		assert.Equal(t, skipconditions.Config{}, data.Slices.SkipConditions)
	})

	t.Run("skip-if-check-failing alone does not require pre_activation job", func(t *testing.T) {
		data := &WorkflowData{
			Slices: FeatureSlices{
				SkipConditions: skipconditions.Config{
					IfCheckFailing: &skipconditions.CheckFailingConfig{},
				},
			},
		}
		assert.False(t, skipConditionsRequirePreActivationJob(data))

		tmpDir := testutil.TempDir(t, "skip-check-failing-parity")
		workflowFile := filepath.Join(tmpDir, "workflow.md")
		content := "---\non:\n  pull_request:\n    types: [opened]\n  roles: all\n  skip-if-check-failing: true\nengine: claude\n---\n\nCheck failing parity test.\n"
		require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0600))

		c := NewCompiler()
		require.NoError(t, c.CompileWorkflow(workflowFile))

		lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowFile))
		require.NoError(t, err)
		assert.NotContains(t, string(lockContent), "pre_activation:")
	})

	t.Run("zero-value WorkflowData has no configured skip conditions", func(t *testing.T) {
		data := &WorkflowData{}
		assert.False(t, skipConditionsRequirePreActivationJob(data))
		assert.False(t, hasSkipConditionsSearchGate(data))
		assert.False(t, hasSkipAuthorAssociations(data))
		assert.Nil(t, applySkipConditionsPreActivationPermissions(data, nil))
		assert.Equal(t, "base", applySkipConditionsIfGuard(data, "base"))
	})
}
