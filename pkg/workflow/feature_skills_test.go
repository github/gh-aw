//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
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
		require.True(t, data.Skills.Enabled())
		require.Len(t, data.Skills.References, 4)

		expectedSpecs := []string{
			"githubnext/skills@main",
			"skills/rig",
			"githubnext/skills/review/security@" + sha,
			"githubnext/skills/ops@" + sha,
		}
		assert.Equal(t, expectedSpecs, data.Skills.Specs())
		assert.Equal(t, "${{ secrets.SKILL_PAT }}", data.Skills.References[2].GitHubToken)
		require.NotNil(t, data.Skills.References[3].GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", data.Skills.References[3].GitHubApp.AppID)
	}

	newCompiler := func(t *testing.T) *Compiler {
		t.Helper()
		compiler := NewCompiler(WithVersion("dev"))
		compiler.actionCache = actioncache.NewActionCache(testutil.TempDir(t, "skills-slice-cache"))
		compiler.actionCache.Set("githubnext/skills", "main", sha)
		compiler.actionResolver = actioncache.NewActionResolver(compiler.actionCache)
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
		manifest, err := lockmanifest.Extract(string(lock))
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

func TestSkillsSlice_CompileToYAMLHonorsSliceEdits(t *testing.T) {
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
	require.Len(t, data.Skills.References, 1)
	data.Skills.References[0].Skill = editedSpec
	data.Skills.References[0].GitHubToken = "${{ secrets.REPLACEMENT_SKILL_TOKEN }}"

	yaml, err := compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.Equal(t, `["`+editedSpec+`"]`, stepEnv(t, lockJobs(t, yaml)["activation"], "generate_aw_info")["GH_AW_INFO_SKILLS"])
	assert.Contains(t, yaml, "Install frontmatter skill: githubnext/replacement")
	assert.Contains(t, yaml, "GH_TOKEN: ${{ secrets.REPLACEMENT_SKILL_TOKEN }}")
	assert.NotContains(t, yaml, "githubnext/original")

	data.Skills = skills.Config{}
	yaml, err = compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.NotContains(t, yaml, "Install frontmatter skill:")
	assert.NotContains(t, yaml, "GH_AW_INFO_SKILLS:")
}

func TestSkillConditions(t *testing.T) {
	const prefix = `---
on: workflow_dispatch
engine: copilot
experiments:
  review: [control, treatment]
skills:
  - skill: skills/review
    enabled: `
	for _, expression := range []string{"true", "false", "${{ !(experiments.review != 'treatment') && true }}"} {
		compiler := NewCompiler(WithVersion("dev"))
		data, err := compiler.ParseWorkflowString(prefix+expression+"\n---\n# Review", "workflow.md")
		require.NoError(t, err)
		result, err := compiler.CompileToYAML(data, "workflow.md")
		require.NoError(t, err)
		assert.Contains(t, result, "if: steps.resolve-skills.outputs.skill_1 == 'true'")
		assert.NotContains(t, result, "${{ experiments.review")
	}
	for _, invalid := range []string{"${{ experiments.review }}", "${{ experiments.other == 'control' }}", "${{ experiments.review == 'typo' }}", "${{ secrets.KEY == 'x' }}", "${{ true }} || ${{ false }}", "${{ true && }}", "42"} {
		_, err := NewCompiler().ParseWorkflowString(prefix+invalid+"\n---\n# Review", "workflow.md")
		require.Error(t, err, invalid)
	}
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

func TestResolveFrontmatterSkillRefs_PreservesAuthAndOriginalReferences(t *testing.T) {
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	tmpDir := testutil.TempDir(t, "skill-slice-pin")
	cache := actioncache.NewActionCache(tmpDir)
	resolver := actioncache.NewActionResolver(cache)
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

	data := &WorkflowData{Skills: decoded}

	data.Skills = resolveFrontmatterSkillRefs(compiler.requestContext(compiler.ctx), compiler.actionResolver, &compiler.report, data.Skills, "workflow.md")

	assert.Equal(t, []string{"githubnext/skills@" + sha, "skills/rig"}, data.Skills.Specs())
	require.Len(t, data.Skills.References, 2)
	assert.Equal(t, "${{ secrets.SKILL_PAT }}", data.Skills.References[0].GitHubToken)
	// Original decoded slice must remain untouched (clone safety for dry-run shallow copies).
	assert.Equal(t, "githubnext/skills@main", decoded.References[0].Skill)
}
