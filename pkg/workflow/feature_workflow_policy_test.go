//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveWorkflowPolicy_RepoStrictOverridesFrontmatterAndMergesImports(t *testing.T) {
	gitRoot := t.TempDir()
	workflowsDir := filepath.Join(gitRoot, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "aw.json"), []byte(`{"strict":true}`), 0o600))

	compiler := NewCompiler()
	compiler.gitRoot = gitRoot

	frontmatter := map[string]any{
		"strict":                   false,
		"inlined-imports":          true,
		"docker-image-pull-policy": "never",
		"features": map[string]any{
			"main-flag":   true,
			"shared-flag": "from-main",
		},
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/first.md",
				Frontmatter: map[string]any{
					"features": map[string]any{
						"shared-flag":   "from-first",
						"imported-flag": true,
						"samples":       true,
					},
					"metadata": map[string]any{
						"docs": "https://docs.example.com/first",
					},
					"github-app": map[string]any{
						"client-id":   "${{ vars.FIRST_APP_ID }}",
						"private-key": "${{ secrets.FIRST_APP_KEY }}",
					},
				},
			},
			{
				Path: "shared/second.md",
				Frontmatter: map[string]any{
					"features": map[string]any{
						"imported-flag": false,
						"second-flag":   "ok",
					},
					"metadata": map[string]any{
						"docs": "https://docs.example.com/second",
					},
					"github-app": map[string]any{
						"client-id":   "${{ vars.SECOND_APP_ID }}",
						"private-key": "${{ secrets.SECOND_APP_KEY }}",
					},
				},
			},
		},
	}

	policy, err := compiler.resolveWorkflowPolicy(frontmatter, importsResult)
	require.NoError(t, err)

	assert.True(t, policy.Strict(), "aw.json strict: true must override frontmatter strict: false")
	assert.True(t, policy.InlinedImports)
	assert.Equal(t, workflowpolicy.DockerImagePullPolicyNever, policy.DockerImagePullPolicy)
	assert.Equal(t, "https://docs.example.com/first", policy.Docs)
	assert.True(t, policy.UseSamples)
	require.NotNil(t, policy.GitHubApp)
	assert.Equal(t, "${{ vars.FIRST_APP_ID }}", policy.GitHubApp.AppID)

	assert.Equal(t, map[string]any{
		"main-flag":   true,
		"shared-flag": "from-main",
	}, policy.MainFeatures, "MainFeatures must exclude imported flags")
	assert.Equal(t, map[string]any{
		"main-flag":     true,
		"shared-flag":   "from-main",
		"imported-flag": true,
		"samples":       true,
		"second-flag":   "ok",
	}, policy.Features)
}

func TestResolveWorkflowPolicy_IgnoresNonWorkflowShapesInRelaxedMarkdownImports(t *testing.T) {
	tmpDir := t.TempDir()
	docPath := filepath.Join(tmpDir, "guide.md")
	require.NoError(t, os.WriteFile(docPath, []byte(`---
metadata:
  docs:
    - guide.md
features:
  - bullet-a
github-app: not-a-map
---

# Relaxed Prompt Doc
`), 0o600))

	mainPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - guide.md
metadata:
  docs: https://docs.example.com/main
---

# Main Workflow
`), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	assert.Equal(t, "https://docs.example.com/main", data.Docs)
	assert.Equal(t, "https://docs.example.com/main", data.Slices.WorkflowPolicy.Docs)
	assert.Nil(t, data.Slices.WorkflowPolicy.GitHubApp)
}

func TestResolveWorkflowPolicy_RejectsInvalidMainPolicyFields(t *testing.T) {
	compiler := NewCompiler()
	_, err := compiler.resolveWorkflowPolicy(map[string]any{
		"docker-image-pull-policy": "if-not-present",
	}, nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, `docker-image-pull-policy must be "always" or "never"`)
}
