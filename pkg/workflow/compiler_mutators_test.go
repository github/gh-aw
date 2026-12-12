//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompilerSetSkipValidation(t *testing.T) {
	c := NewCompiler()

	c.SetSkipValidation(false)
	assert.False(t, c.skipValidation)
}

func TestCompilerSetContext(t *testing.T) {
	c := NewCompiler()

	ctx := context.WithValue(context.Background(), struct{ k string }{"k"}, "v")
	c.SetContext(ctx)
	assert.Equal(t, ctx, c.ctx)
}

func TestCompilerSetNoEmit(t *testing.T) {
	c := NewCompiler()
	assert.False(t, c.IsNoEmit())

	c.SetNoEmit(true)
	assert.True(t, c.noEmit)
	assert.True(t, c.IsNoEmit())

	c.SetNoEmit(false)
	assert.False(t, c.IsNoEmit())
}

func TestCompilerSetStrictMode(t *testing.T) {
	c := NewCompiler()

	c.SetStrictMode(true)
	assert.True(t, c.strictMode)
}

func TestCompilerSetActionTag(t *testing.T) {
	c := NewCompiler()

	c.SetActionTag("v1")
	assert.Equal(t, "v1", c.GetActionTag())
}

func TestCompilerMutatorsSetActionMode(t *testing.T) {
	c := NewCompiler()

	c.SetActionMode(ActionModeRelease)
	assert.Equal(t, ActionModeRelease, c.GetActionMode())
}

func TestCompilerWarningCount(t *testing.T) {
	c := NewCompiler()

	c.IncrementWarningCount()
	assert.Equal(t, 1, c.GetWarningCount())
	c.ResetWarningCount()
	assert.Equal(t, 0, c.GetWarningCount())
}

func TestCompilerSafeUpdateWarnings(t *testing.T) {
	c := NewCompiler()

	c.AddSafeUpdateWarning("warning")
	assert.Equal(t, []string{"warning"}, c.GetSafeUpdateWarnings())
}

func TestCompilerRepositorySlugLocking(t *testing.T) {
	c := NewCompiler()

	c.SetRepositorySlug("owner/repo")
	assert.Equal(t, "owner/repo", c.GetRepositorySlug())
	assert.False(t, c.IsRepositorySlugLocked())

	c.SetRepositorySlugIfUnlocked("other/repo")
	assert.Equal(t, "other/repo", c.GetRepositorySlug())

	c.LockRepositorySlug()
	assert.True(t, c.IsRepositorySlugLocked())

	c.SetRepositorySlugIfUnlocked("ignored/repo")
	assert.Equal(t, "other/repo", c.GetRepositorySlug())
}

func TestCompilerSharedActionCacheAndResolver(t *testing.T) {
	c := NewCompiler()

	cache := c.GetSharedActionCache()
	require.NotNil(t, cache)
	resolver := c.GetSharedActionResolver()
	require.NotNil(t, resolver)

	// Subsequent calls reuse the same shared instances
	assert.Same(t, cache, c.GetSharedActionCache())
	assert.Same(t, resolver, c.GetSharedActionResolver())
}

func TestCompilerSharedImportCacheRoot(t *testing.T) {
	for _, gitRepo := range []bool{false, true} {
		name := "working-directory-fallback"
		if gitRepo {
			name = "repository-root"
		}
		t.Run(name, func(t *testing.T) {
			cwd := t.TempDir()
			t.Chdir(cwd)
			c := NewCompiler()
			c.gitRoot = ""
			root := cwd
			if gitRepo {
				root = t.TempDir()
				c.gitRoot = root
			}
			const sha = "0123456789012345678901234567890123456789"
			cachePath := filepath.Join(root, ".github", "aw", "imports", "owner", "repo", sha, "shared.md")
			require.NoError(t, os.MkdirAll(filepath.Dir(cachePath), 0o755))
			require.NoError(t, os.WriteFile(cachePath, []byte("# Shared\n"), 0o600))

			c.SetNoEmit(true)
			cache := c.getSharedImportCache()
			path, found := cache.Get("owner", "repo", "shared.md", sha)
			require.True(t, found)
			assert.Equal(t, cachePath, path)
			assert.Same(t, cache, c.getSharedImportCache())
		})
	}
}

func TestCompilerSetPriorManifestsNilResetsMap(t *testing.T) {
	c := NewCompiler()

	c.SetPriorManifests(nil)
	assert.NotNil(t, c.priorManifests)
	assert.Empty(t, c.priorManifests)
}

func TestCompilerSetContext_PropagatesCancellationDuringBatchCompile(t *testing.T) {
	const resolvedSHA = "abcdef0123456789abcdef0123456789abcdef01"
	logFile := filepath.Join(t.TempDir(), "gh-calls.log")
	fakeGHBin(t, "echo \"$*\" >> '"+logFile+"'\nprintf '%s\\tcommit\\n' '"+resolvedSHA+"'\n")

	c := NewCompiler(WithVersion("dev"))
	c.gitRoot = t.TempDir()
	c.SetNoEmit(true)
	c.SetSkipValidation(true)

	activeWorkflow := `---
on: workflow_dispatch
engine: copilot
steps:
  - uses: octo-org/active-action@v1
---
Body
`
	c.SetContext(t.Context())
	activeData, err := c.ParseWorkflowString(activeWorkflow, "active.md")
	require.NoError(t, err)
	assert.Contains(t, activeData.CustomSteps, "octo-org/active-action@"+resolvedSHA)

	logAfterActive, err := os.ReadFile(logFile)
	require.NoError(t, err)
	activeCallCount := len(strings.Split(strings.TrimSpace(string(logAfterActive)), "\n"))
	require.GreaterOrEqual(t, activeCallCount, 1, "active context should invoke gh to resolve uncached action pin")

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	c.SetContext(canceledCtx)

	canceledWorkflow := `---
on: workflow_dispatch
engine: copilot
steps:
  - uses: octo-org/canceled-action@v1
---
Body
`
	canceledData, err := c.ParseWorkflowString(canceledWorkflow, "canceled.md")
	require.NoError(t, err)
	assert.NotContains(t, canceledData.CustomSteps, resolvedSHA, "canceled context must not resolve uncached action pin")
	assert.Contains(t, canceledData.CustomSteps, "octo-org/canceled-action@v1")
	require.NotEmpty(t, canceledData.ActionResolutionFailures, "failed pin resolution under canceled context should be recorded")

	// Plugin resolution reads the compiler context directly and returns the cancellation error.
	pluginData := &WorkflowData{
		Plugins:        []string{"octo-org/canceled-plugin@v1"},
		ActionResolver: c.GetSharedActionResolver(),
	}
	err = c.resolveFrontmatterPluginRefs(pluginData)
	require.ErrorIs(t, err, context.Canceled)

	// Skill resolution reads the compiler context directly and warns without invoking gh.
	skillData := newTestSkillWorkflowData([]string{"octo-org/canceled-skill@v1"})
	skillData.ActionResolver = c.GetSharedActionResolver()
	stderr := withCapturedStderr(t, func() {
		c.resolveFrontmatterSkillRefs(skillData, "canceled.md")
	})
	assert.Equal(t, "octo-org/canceled-skill@v1", skillData.Skills[0])
	assert.Contains(t, stderr, context.Canceled.Error())

	// Artifact retention mapping resolution propagates the caller context.
	retentionCfg := &RepoConfig{ActionPins: map[string]string{"actions/upload-artifact@v4": "internal/canceled-upload@v1"}}
	retentionData := &WorkflowData{
		ActionPinMappings: retentionCfg.ActionPins,
		ActionResolver:    c.GetSharedActionResolver(),
	}
	_, err = resolvedArtifactRetentionConfig(canceledCtx, retentionCfg, retentionData)
	require.Error(t, err)

	logAfterCanceled, err := os.ReadFile(logFile)
	require.NoError(t, err)
	canceledCallCount := len(strings.Split(strings.TrimSpace(string(logAfterCanceled)), "\n"))
	assert.Equal(t, activeCallCount, canceledCallCount, "canceled context must prevent additional gh invocations")
}

func TestCompilerSetContext_PropagatesCancellationToNpmEngineNodeOverride(t *testing.T) {
	const resolvedSHA = "abcdef0123456789abcdef0123456789abcdef01"
	logFile := filepath.Join(t.TempDir(), "gh-calls.log")
	fakeGHBin(t, "echo \"$*\" >> '"+logFile+"'\nprintf '%s\\tcommit\\n' '"+resolvedSHA+"'\n")

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()

	c := NewCompiler(WithVersion("dev"))
	c.gitRoot = t.TempDir()
	c.SetNoEmit(true)
	c.SetSkipValidation(true)
	c.SetContext(canceledCtx)

	// Custom Setup Node.js step causes runtime deduplication to skip the top-level
	// runtime setup lookup, so resolution happens inside npm engine installation.
	workflow := `---
on: workflow_dispatch
engine:
  id: codex
  cooldown: 0
runtimes:
  node:
    action-repo: octo-org/custom-setup-node
    action-version: v9
steps:
  - name: Setup Node.js
    uses: actions/setup-node@v6
---
Body
`
	data, err := c.ParseWorkflowString(workflow, "npm-node-override.md")
	require.NoError(t, err)
	yamlOut, err := c.CompileToYAML(data, "npm-node-override.md")
	require.NoError(t, err)
	assert.NotContains(t, yamlOut, "octo-org/custom-setup-node@"+resolvedSHA, "canceled context must not resolve uncached node override in npm engine installation")
	assert.Contains(t, yamlOut, "uses: octo-org/custom-setup-node@v9")

	_, statErr := os.Stat(logFile)
	require.ErrorIs(t, statErr, os.ErrNotExist, "canceled context must prevent gh invocations during npm engine installation")

	// Control check: the same workflow with an active context resolves via fake gh.
	activeCompiler := NewCompiler(WithVersion("dev"))
	activeCompiler.gitRoot = t.TempDir()
	activeCompiler.SetNoEmit(true)
	activeCompiler.SetSkipValidation(true)
	activeCompiler.SetContext(t.Context())

	activeData, err := activeCompiler.ParseWorkflowString(workflow, "npm-node-override.md")
	require.NoError(t, err)
	activeYAML, err := activeCompiler.CompileToYAML(activeData, "npm-node-override.md")
	require.NoError(t, err)
	assert.Contains(t, activeYAML, "uses: octo-org/custom-setup-node@"+resolvedSHA)
}

func TestCompilerSetContext_PropagatesCancellationToUnversionedBranchPin(t *testing.T) {
	const resolvedSHA = "abcdef0123456789abcdef0123456789abcdef01"
	logFile := filepath.Join(t.TempDir(), "gh-calls.log")
	fakeGHBin(t, "echo \"$*\" >> '"+logFile+"'\nprintf '%s\\tcommit\\n' '"+resolvedSHA+"'\n")

	workflow := `---
on: workflow_dispatch
engine: copilot
steps:
  - uses: actions/gh-drives-preview/checkout
---
Body
`
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()

	c := NewCompiler(WithVersion("dev"))
	c.gitRoot = t.TempDir()
	c.SetNoEmit(true)
	c.SetSkipValidation(true)
	c.SetContext(canceledCtx)

	canceledData, err := c.ParseWorkflowString(workflow, "unversioned-branch-pin.md")
	require.NoError(t, err)
	assert.NotContains(t, canceledData.CustomSteps, "actions/gh-drives-preview/checkout@"+resolvedSHA, "canceled context must not resolve branch-based embedded pin via gh")
	assert.Contains(t, canceledData.CustomSteps, getActionPin("actions/gh-drives-preview/checkout"))

	_, statErr := os.Stat(logFile)
	require.ErrorIs(t, statErr, os.ErrNotExist, "canceled context must prevent gh invocations for branch-based embedded pins")

	// Control check: an active context resolves the branch-based embedded pin via fake gh.
	activeCompiler := NewCompiler(WithVersion("dev"))
	activeCompiler.gitRoot = t.TempDir()
	activeCompiler.SetNoEmit(true)
	activeCompiler.SetSkipValidation(true)
	activeCompiler.SetContext(t.Context())

	activeData, err := activeCompiler.ParseWorkflowString(workflow, "unversioned-branch-pin.md")
	require.NoError(t, err)
	assert.Contains(t, activeData.CustomSteps, "actions/gh-drives-preview/checkout@"+resolvedSHA)
}
