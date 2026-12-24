//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsFeaturesDoesNotPublishPartialResults(t *testing.T) {
	imports := &parser.ImportsResult{Frontmatters: []parser.ImportedFrontmatter{{
		Path: "shared/settings.md",
		Frontmatter: map[string]any{
			"ambient-folders": []any{".agents"},
			"plugins":         []any{map[string]any{"plugin": "org/demo@v1", "github-token": "invalid"}},
		},
	}}}
	result, err := resolveSettingsFeatures(nil, imports, NewCopilotEngine())
	require.ErrorContains(t, err, "shared/settings.md")
	require.ErrorContains(t, err, "github-token")
	require.Nil(t, result)
}

func TestResolvePluginsPreservesThreeGroupImportOrderAndCredentials(t *testing.T) {
	t.Parallel()

	frontmatter := map[string]any{
		"plugins": []any{"org/main-a@v1.0.0"},
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/first.md",
				Frontmatter: map[string]any{
					"plugins": []any{
						map[string]any{
							"plugin":       "org/shared-obj@v1.0.0",
							"github-token": "${{ secrets.SHARED_TOKEN }}",
						},
						"org/first-str@v1.0.0",
					},
				},
			},
			{
				Path: "shared/second.md",
				Frontmatter: map[string]any{
					"plugins": []any{
						"org/second-str@v1.0.0",
						map[string]any{
							"plugin":       "org/main-a@v1.2.0",
							"github-token": "${{ secrets.MAIN_A_TOKEN }}",
						},
					},
				},
			},
		},
	}

	data := &WorkflowData{}
	resolvedPlugins, resolveErr := resolvePlugins(frontmatter, importsResult, NewCopilotEngine())
	require.NoError(t, resolveErr)
	data.Plugins = resolvedPlugins

	wantSpecs := []string{
		"org/main-a@v1.2.0",
		"org/first-str@v1.0.0",
		"org/second-str@v1.0.0",
		"org/shared-obj@v1.0.0",
	}
	assert.Equal(t, wantSpecs, data.Plugins.Strings())
	refs := data.Plugins.References
	require.Len(t, refs, 4)
	assert.Equal(t, "${{ secrets.MAIN_A_TOKEN }}", refs[0].GitHubToken)
	assert.Equal(t, "${{ secrets.SHARED_TOKEN }}", refs[3].GitHubToken)
}

func TestResolvePluginsWrapsImportDecodeErrorWithPath(t *testing.T) {
	t.Parallel()

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/broken.md",
				Frontmatter: map[string]any{
					"plugins": []any{
						map[string]any{
							"plugin":       "org/private@v1",
							"github-token": "${{ inputs.bad }}",
						},
					},
				},
			},
		},
	}

	_, err := resolvePlugins(map[string]any{}, importsResult, NewCopilotEngine())
	require.ErrorContains(t, err, `import "shared/broken.md"`)
	require.ErrorContains(t, err, "plugins[0].github-token must be a valid GitHub token expression")
}

func TestCompileWorkflowPluginsSliceThreeGroupOrderCredentialMergeAndSHAPinning(t *testing.T) {
	t.Parallel()

	tmpDir := testutil.TempDir(t, "plugins-slice-e2e")
	shaMain := "1111111111111111111111111111111111111111"
	shaImp1Str := "2222222222222222222222222222222222222222"
	shaImp2Str := "3333333333333333333333333333333333333333"
	shaImp1Obj := "4444444444444444444444444444444444444444"

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "first.md"), []byte(`---
plugins:
  - plugin: org/imp1-obj@v1.0.0
    github-token: ${{ secrets.IMP1_OBJ_TOKEN }}
  - org/imp1-str@v1.0.0
---

First shared workflow.
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "second.md"), []byte(`---
plugins:
  - org/imp2-str@v1.0.0
  - plugin: org/main-plugin@v1.3.0
    github-token: ${{ secrets.MAIN_PLUGIN_TOKEN }}
---

Second shared workflow.
`), 0o600))

	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - org/main-plugin@v1.2.0
imports:
  - first.md
  - second.md
---

Run workflow with main and imported plugins.
`), 0o600))

	compiler := NewCompiler(WithVersion("dev"))
	cache := compiler.GetSharedActionCache()
	cache.Set("org/main-plugin", "v1.3.0", shaMain)
	cache.Set("org/imp1-str", "v1.0.0", shaImp1Str)
	cache.Set("org/imp2-str", "v1.0.0", shaImp2Str)
	cache.Set("org/imp1-obj", "v1.0.0", shaImp1Obj)

	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)

	manifest, err := lockmanifest.Extract(lockText)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	assert.Equal(t, []string{
		"org/imp1-obj@" + shaImp1Obj,
		"org/imp1-str@" + shaImp1Str,
		"org/imp2-str@" + shaImp2Str,
		"org/main-plugin@" + shaMain,
	}, manifest.Plugins)

	idxMain := strings.Index(lockText, "name: Checkout agent plugin org/main-plugin")
	idxImp1Str := strings.Index(lockText, "name: Checkout agent plugin org/imp1-str")
	idxImp2Str := strings.Index(lockText, "name: Checkout agent plugin org/imp2-str")
	idxImp1Obj := strings.Index(lockText, "name: Checkout agent plugin org/imp1-obj")
	require.Positive(t, idxMain)
	assert.Less(t, idxMain, idxImp1Str, "main plugin must precede imported string plugins")
	assert.Less(t, idxImp1Str, idxImp2Str, "imported string plugins must keep import order")
	assert.Less(t, idxImp2Str, idxImp1Obj, "imported string plugins must precede imported object plugins")

	assert.Regexp(t, `(?s)name: Checkout agent plugin org/main-plugin.*?ref: "`+shaMain+`".*?token: \$\{\{ secrets\.MAIN_PLUGIN_TOKEN \}\}`, lockText)
	assert.Regexp(t, `(?s)name: Checkout agent plugin org/imp1-obj.*?ref: "`+shaImp1Obj+`".*?token: \$\{\{ secrets\.IMP1_OBJ_TOKEN \}\}`, lockText)
}

func TestCompileToYAMLValidatesCallerSuppliedPlugins(t *testing.T) {
	t.Parallel()

	compiler := NewCompiler(WithVersion("dev"))
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: gemini\n---\nRun.\n", "workflow.md")
	require.NoError(t, err)

	data.Plugins = testPlugins("octo-org/agent-plugin@" + testPluginSHA)
	_, err = compiler.CompileToYAML(data, "workflow.md")
	require.ErrorContains(t, err, `plugins are not supported by engine "gemini"`)
}

func TestCompileToYAMLHonorsClearedPluginsAfterParse(t *testing.T) {
	t.Parallel()

	compiler := NewCompiler(WithVersion("dev"))
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\nplugins:\n  - octo-org/agent-plugin@"+testPluginSHA+"\n---\nRun.\n", "workflow.md")
	require.NoError(t, err)
	require.True(t, data.Plugins.Enabled())

	data.Plugins = plugins.Config{}

	yamlOut, err := compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.False(t, data.Plugins.Enabled())
	assert.NotContains(t, yamlOut, "Checkout agent plugin octo-org/agent-plugin")
}

func TestResolvePluginsAllowsRelaxedNonWorkflowMetadataImport(t *testing.T) {
	t.Parallel()

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:                     "docs/notes.md",
				RelaxedRuntimeValidation: true,
				Frontmatter: map[string]any{
					"plugins": map[string]any{"kind": "unrelated-doc-metadata"},
				},
			},
			{
				Path:                     "docs/empty-entry.md",
				RelaxedValidation:        true,
				RelaxedRuntimeValidation: true,
				Frontmatter: map[string]any{
					"plugins": []any{"", "octo-org/agent-plugin@" + testPluginSHA},
				},
			},
		},
	}

	data := &WorkflowData{}
	resolvedPlugins, resolveErr := resolvePlugins(map[string]any{}, importsResult, NewCopilotEngine())
	require.NoError(t, resolveErr)
	data.Plugins = resolvedPlugins
	assert.Equal(t, []string{"octo-org/agent-plugin@" + testPluginSHA}, data.Plugins.Strings())
}
