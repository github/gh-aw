//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSkillsSlice_PopulatesWorkflowDataFromFileAndString(t *testing.T) {
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	source := `---
on: workflow_dispatch
engine: copilot
skills:
  - githubnext/skills@` + sha + `
  - skills/rig
  - skill: githubnext/skills/review/security@` + sha + `
    github-token: ${{ secrets.SKILL_PAT }}
  - skill: githubnext/skills/ops@` + sha + `
    github-app:
      client-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
---

# Workflow
`

	verify := func(t *testing.T, data *WorkflowData) {
		t.Helper()
		require.True(t, data.Slices.Skills.Enabled())
		require.Len(t, data.Slices.Skills.References, 4)

		expectedSpecs := []string{
			"githubnext/skills@" + sha,
			"skills/rig",
			"githubnext/skills/review/security@" + sha,
			"githubnext/skills/ops@" + sha,
		}
		assert.Equal(t, expectedSpecs, data.Slices.Skills.Specs())
		assert.Equal(t, expectedSpecs, data.Skills)
		assert.Equal(t, data.Slices.Skills.References, data.SkillReferences)
		assert.Equal(t, "${{ secrets.SKILL_PAT }}", data.Slices.Skills.References[2].GitHubToken)
		require.NotNil(t, data.Slices.Skills.References[3].GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", data.Slices.Skills.References[3].GitHubApp.AppID)
	}

	t.Run("ParseWorkflowFile", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skills-slice-file")
		path := filepath.Join(tmpDir, "workflow.md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0o644))

		data, err := NewCompiler().ParseWorkflowFile(path)
		require.NoError(t, err)
		verify(t, data)
	})

	t.Run("ParseWorkflowString", func(t *testing.T) {
		data, err := NewCompiler().ParseWorkflowString(source, "workflow.md")
		require.NoError(t, err)
		verify(t, data)
	})
}

func TestSkillsSlice_RejectsTruncatedSHAInFileAndString(t *testing.T) {
	source := `---
on: workflow_dispatch
engine: copilot
skills:
  - githubnext/skills@1f181b3
---

# Workflow
`

	t.Run("ParseWorkflowFile", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skills-truncated-sha")
		path := filepath.Join(tmpDir, "workflow.md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0o644))

		_, err := NewCompiler().ParseWorkflowFile(path)
		require.Error(t, err)
		require.ErrorContains(t, err, "truncated or malformed commit SHA")
	})

	t.Run("ParseWorkflowString", func(t *testing.T) {
		_, err := NewCompiler().ParseWorkflowString(source, "workflow.md")
		require.Error(t, err)
		require.ErrorContains(t, err, "truncated or malformed commit SHA")
	})
}

func TestResolveFrontmatterSkillRefs_UpdatesSliceAndCompatFields(t *testing.T) {
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	tmpDir := testutil.TempDir(t, "skill-slice-pin")
	cache := NewActionCache(tmpDir)
	resolver := NewActionResolver(cache)
	cache.Set("githubnext/skills", "main", sha)

	compiler := NewCompiler(WithVersion("dev"))
	compiler.actionCache = cache
	compiler.actionResolver = resolver

	decoded, err := skills.Decode([]any{
		map[string]any{
			"skill":        "githubnext/skills@main",
			"github-token": "${{ secrets.SKILL_PAT }}",
		},
		"skills/rig",
	})
	require.NoError(t, err)

	data := &WorkflowData{}
	applySkillsSlice(data, decoded)

	compiler.resolveFrontmatterSkillRefs(data, "workflow.md")

	assert.Equal(t, []string{"githubnext/skills@" + sha, "skills/rig"}, data.Slices.Skills.Specs())
	assert.Equal(t, []string{"githubnext/skills@" + sha, "skills/rig"}, data.Skills)
	require.Len(t, data.SkillReferences, 2)
	assert.Equal(t, "githubnext/skills@"+sha, data.SkillReferences[0].Skill)
	assert.Equal(t, "${{ secrets.SKILL_PAT }}", data.SkillReferences[0].GitHubToken)
	// Original decoded slice must remain untouched (clone safety for dry-run shallow copies).
	assert.Equal(t, "githubnext/skills@main", decoded.References[0].Skill)
}
