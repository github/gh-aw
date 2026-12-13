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
  - githubnext/skills@main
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
			"githubnext/skills@main",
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

	newCompiler := func(t *testing.T) *Compiler {
		t.Helper()
		compiler := NewCompiler(WithVersion("dev"))
		compiler.actionCache = NewActionCache(testutil.TempDir(t, "skills-slice-cache"))
		compiler.actionCache.Set("githubnext/skills", "main", sha)
		compiler.actionResolver = NewActionResolver(compiler.actionCache)
		return compiler
	}
	verifyYAML := func(t *testing.T, yaml string) {
		t.Helper()
		assert.Contains(t, yaml, "githubnext/skills@"+sha)
		assert.NotContains(t, yaml, "githubnext/skills@main")
		assert.Contains(t, yaml, "Install frontmatter skill: skills/rig")
		assert.Contains(t, yaml, "GH_TOKEN: ${{ secrets.SKILL_PAT }}")
		assert.Contains(t, yaml, "id: frontmatter-skill-app-token-4")
		assert.Contains(t, yaml, "private-key: ${{ secrets.APP_PRIVATE_KEY }}")
	}

	t.Run("file", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skills-slice-file")
		path := filepath.Join(tmpDir, "workflow.md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0o644))

		compiler := newCompiler(t)
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		verify(t, data)
		require.NoError(t, compiler.CompileWorkflow(path))
		lock, err := os.ReadFile(filepath.Join(tmpDir, "workflow.lock.yml"))
		require.NoError(t, err)
		verifyYAML(t, string(lock))
		manifest, err := ExtractGHAWManifestFromLockFile(string(lock))
		require.NoError(t, err)
		require.NotNil(t, manifest)
		assert.ElementsMatch(t, []string{
			"githubnext/skills@" + sha,
			"skills/rig",
			"githubnext/skills/review/security@" + sha,
			"githubnext/skills/ops@" + sha,
		}, manifest.Skills)
	})

	t.Run("string", func(t *testing.T) {
		compiler := newCompiler(t)
		data, err := compiler.ParseWorkflowString(source, "workflow.md")
		require.NoError(t, err)
		verify(t, data)
		yaml, err := compiler.CompileToYAML(data, "workflow.md")
		require.NoError(t, err)
		verifyYAML(t, yaml)
	})
}

func TestSkillsSlice_CompileToYAMLHonorsCompatibilityEdits(t *testing.T) {
	const source = `---
on: workflow_dispatch
engine: copilot
skills:
  - skill: githubnext/original@1f181b37d3fe5862ab590648f25a292e345b5de6
    github-token: ${{ secrets.ORIGINAL_SKILL_TOKEN }}
---

# Workflow
`
	compiler := NewCompiler(WithVersion("dev"))
	data, err := compiler.ParseWorkflowString(source, "workflow.md")
	require.NoError(t, err)
	const editedSpec = "githubnext/replacement@139465453941988a8337a80fea277cfada933b76"
	require.Len(t, data.SkillReferences, 1)
	data.SkillReferences[0].Skill = editedSpec
	data.SkillReferences[0].GitHubToken = "${{ secrets.REPLACEMENT_SKILL_TOKEN }}"

	yaml, err := compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.Contains(t, yaml, editedSpec)
	assert.Contains(t, yaml, "GH_TOKEN: ${{ secrets.REPLACEMENT_SKILL_TOKEN }}")
	assert.NotContains(t, yaml, "githubnext/original")
	assert.Equal(t, []string{editedSpec}, data.Skills)
	assert.Equal(t, data.SkillReferences, data.Slices.Skills.References)

	data.SkillReferences = nil
	data.Skills = nil
	yaml, err = compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.NotContains(t, yaml, "Install frontmatter skill:")
	assert.Empty(t, data.Slices.Skills.References)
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
