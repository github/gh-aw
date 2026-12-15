//go:build !integration

package workflow

import (
	"fmt"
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

	assert.False(t, policy.Strict(), "workflowpolicy.Resolve must preserve pure authored strict: false")
	assert.True(t, compiler.workflowStrict(&WorkflowData{Slices: FeatureSlices{WorkflowPolicy: policy}}), "aw.json strict: true must override frontmatter strict: false at compile time")
	assert.True(t, policy.InlinedImports)
	assert.Equal(t, workflowpolicy.DockerImagePullPolicyNever, policy.DockerImagePullPolicy)
	assert.Equal(t, "https://docs.example.com/first", policy.Docs)
	assert.True(t, policy.SamplesEnabled())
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

func TestPullRequestTargetUnrestrictedForksCannotBeEnabledByImport(t *testing.T) {
	tmpDir := t.TempDir()
	sharedPath := filepath.Join(tmpDir, "shared-flags.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
features:
  dangerously-allow-pull-request-target-forks-all: true
---

Shared import instructions.
`), 0o600))

	mainPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
strict: true
imports:
  - shared-flags.md
on:
  pull_request_target:
    forks: ["*"]
    acknowledge-risk: true
checkout: false
tools:
  github: false
---

Review the contribution.
`), 0o600))

	compiler := NewCompiler(WithNoEmit(true))
	err := compiler.CompileWorkflow(mainPath)
	require.ErrorContains(t, err, "pull_request_target.forks contains '*'")
}

func TestCompileWorkflowDataAppliesCompileTimeStrictOverrides(t *testing.T) {
	tmpDir := t.TempDir()
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
strict: false
on: workflow_dispatch
engine: copilot
sandbox:
  agent: false
features:
  dangerously-disable-sandbox-agent: true
tools:
  github: false
---

Run task.
`), 0o600))

	parseCompiler := NewCompiler(WithNoEmit(true))
	data, err := parseCompiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)
	require.False(t, data.Slices.WorkflowPolicy.Strict())

	// Enabling strict mode after parsing must still be enforced by CompileWorkflowData
	// without mutating the caller-owned WorkflowData.
	parseCompiler.strictMode = true
	err = parseCompiler.CompileWorkflowData(data, workflowPath)
	require.ErrorContains(t, err, "sandbox.agent: false")
	assert.False(t, data.Slices.WorkflowPolicy.Strict(), "CompileWorkflowData must not mutate caller-owned WorkflowPolicy")

	// A separate compiler backed by aw.json strict: true must also enforce strict mode.
	repoRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repoRoot, ".github", "workflows"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, ".github", "workflows", "aw.json"), []byte(`{"strict":true}`), 0o600))
	repoStrictCompiler := NewCompiler(WithNoEmit(true))
	repoStrictCompiler.gitRoot = repoRoot
	err = repoStrictCompiler.CompileWorkflowData(data, workflowPath)
	require.ErrorContains(t, err, "sandbox.agent: false")
	assert.False(t, data.Slices.WorkflowPolicy.Strict())
}

func TestCompileStrictOverridesPreserveParsedPolicyAndCompileOutputs(t *testing.T) {
	const content = `---
strict: false
on: workflow_dispatch
engine: copilot
tools:
  github: false
---
Run task.
`
	root := t.TempDir()
	writeAWJSON(t, root, `{"protected_files":{"exclude":["README.md"]}}`)
	path := filepath.Join(root, "workflow.md")

	for _, compileStrict := range []bool{false, true} {
		for _, stringAPI := range []bool{false, true} {
			t.Run(fmt.Sprintf("strict=%t/string=%t", compileStrict, stringAPI), func(t *testing.T) {
				parser := NewCompiler(WithNoEmit(true))
				parser.strictMode = !compileStrict
				data, err := parser.ParseWorkflowString(content, path)
				require.NoError(t, err)
				require.False(t, data.Slices.WorkflowPolicy.Strict(), "parsed WorkflowPolicy must preserve authored strict: false")

				compiler := NewCompiler(WithNoEmit(true))
				compiler.gitRoot = root
				compiler.strictMode = compileStrict
				if stringAPI {
					yaml, err := compiler.CompileToYAML(data, path)
					require.NoError(t, err)
					assert.Contains(t, yaml, fmt.Sprintf(`GH_AW_COMPILED_STRICT: "%t"`, compileStrict))
				} else {
					require.NoError(t, compiler.CompileWorkflowData(data, path))
				}
				assert.False(t, data.Slices.WorkflowPolicy.Strict())
				assert.Equal(t, []string{"README.md"}, compiler.protectedFileExclusions())
			})
		}
	}
}

func TestResolveEffectiveEngineIDIgnoresUnrelatedInvalidPolicyFields(t *testing.T) {
	tmpDir := t.TempDir()
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	content := `---
on: workflow_dispatch
engine: copilot
docker-image-pull-policy: if-not-present
---

Run task.
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o600))

	engineID, err := NewCompiler().ResolveEffectiveEngineID(content, workflowPath)
	require.NoError(t, err)
	assert.Equal(t, "copilot", engineID)

	_, err = NewCompiler().ParseWorkflowFile(workflowPath)
	require.ErrorContains(t, err, "'always', 'never'")
}
