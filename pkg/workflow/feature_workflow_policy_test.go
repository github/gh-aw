//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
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
		"strict": false,
		"features": map[string]any{
			"main-flag":   true,
			"shared-flag": "from-main",
		},
	}
	imports := []parser.ImportedFrontmatter{
		{
			Path: "shared/first.md",
			Frontmatter: map[string]any{
				"features": map[string]any{
					"shared-flag":   "from-first",
					"imported-flag": true,
					"samples":       true,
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
			},
		},
	}

	policy, err := resolveWorkflowPolicy(frontmatter, imports)
	require.NoError(t, err)

	assert.False(t, policy.Strict(), "workflowpolicy.Resolve must preserve pure authored strict: false")
	assert.True(t, compiler.workflowStrict(&WorkflowData{Slices: FeatureSlices{WorkflowPolicy: policy}}), "aw.json strict: true must override frontmatter strict: false at compile time")
	assert.True(t, policy.SamplesEnabled())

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
	assert.Equal(t, "https://docs.example.com/main", data.Metadata.Docs)
	assert.Nil(t, data.GitHubApp)
}

func TestWorkflowSettingsImportPrecedence(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
metadata:
  docs: https://docs.example.com/shared
inlined-imports: true
docker-image-pull-policy: always
---
Shared instructions.
`), 0o600))
	for _, tc := range []struct {
		name, settings, docs string
		inlined              bool
		pull                 sandbox.DockerImagePullPolicy
	}{
		{"imported docs only", "", "https://docs.example.com/shared", false, sandbox.DockerImagePullPolicyDefault},
		{"main settings", "metadata:\n  docs: '  https://docs.example.com/main  '\ninlined-imports: true\ndocker-image-pull-policy: never\n", "https://docs.example.com/main", true, sandbox.DockerImagePullPolicyNever},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "workflow.md")
			source := "---\non: workflow_dispatch\nimports: [shared.md]\n" + tc.settings + "---\nRun task.\n"
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			data, err := NewCompiler().ParseWorkflowFile(path)
			require.NoError(t, err)
			assert.Equal(t, tc.docs, data.Metadata.Docs)
			assert.Equal(t, tc.inlined, data.Prompt.InlinedImports)
			assert.Equal(t, tc.pull, data.Slices.Sandbox.WithAgentMounts("extra").DockerImagePullPolicy)
		})
	}
}

func TestWorkflowSettingsFirstUsableImport(t *testing.T) {
	imports := []parser.ImportedFrontmatter{
		{Frontmatter: map[string]any{"metadata": "unrelated", "github-app": map[string]any{"client-id": "incomplete"}}},
		{Frontmatter: map[string]any{
			"metadata":   map[string]string{"docs": "  first  "},
			"github-app": map[string]string{"app-id": "12345", "private-key": "example"},
		}},
		{Frontmatter: map[string]any{
			"metadata":   map[string]any{"docs": "second"},
			"github-app": map[string]any{"client-id": "second", "private-key": "example"},
		}},
	}
	metadata, err := resolveWorkflowMetadata(map[string]any{"docs": "  "}, imports)
	require.NoError(t, err)
	assert.Equal(t, "first", metadata.Docs)
	app, err := resolveTopLevelGitHubApp(map[string]any{"client-id": "incomplete"}, imports)
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, "12345", app.AppID)
}

func TestWorkflowSettingsInvalidMainFields(t *testing.T) {
	_, err := decodePromptConfig("true")
	require.ErrorContains(t, err, "inlined-imports must be a boolean")
	_, err = resolveWorkflowMetadata([]string{"docs"}, nil)
	require.ErrorContains(t, err, "metadata must be an object")
	_, err = resolveWorkflowMetadata(map[string]any{"docs": 42}, nil)
	require.ErrorContains(t, err, "metadata.docs must be a string")
	_, err = resolveTopLevelGitHubApp("not-an-object", nil)
	require.ErrorContains(t, err, "github-app has an unsupported type")
	_, err = sandbox.DecodeDockerImagePullPolicy(true)
	require.ErrorContains(t, err, "docker-image-pull-policy must be a string")
	_, err = sandbox.DecodeDockerImagePullPolicy("if-not-present")
	require.ErrorContains(t, err, `docker-image-pull-policy must be "always" or "never"`)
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
