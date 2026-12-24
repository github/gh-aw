//go:build !integration

package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompilerSetContext(t *testing.T) {
	c := NewCompiler()

	ctx := context.WithValue(context.Background(), struct{ k string }{"k"}, "v")
	c.SetContext(ctx)
	assert.Equal(t, ctx, c.ctx)
}

func TestFileInputsKeepScheduleAndRepositoryChecksTogether(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fakeGHBin requires a POSIX shell")
	}
	fakeGHBin(t, `case "$2" in
  /users/person) echo User ;;
  /users/team) echo Organization ;;
  /repos/person/one) echo '{"visibility":"public"}' ;;
  /repos/team/two) echo '{"visibility":"private"}' ;;
  *) exit 1 ;;
esac`)
	c := NewCompiler(WithWorkflowIdentifier("first.md"))
	c.release = true
	c.SetRepositorySlug("person/one")
	path := filepath.Join(t.TempDir(), "daily.md")
	require.NoError(t, os.WriteFile(path, []byte("---\non:\n  schedule: daily\n---\nRun.\n"), 0o600))
	first := c.inputsFor(c.split, path)
	c.SetWorkflowIdentifier("second.md")
	c.SetRepositorySlug("team/two")

	for _, tc := range []struct {
		file       fileInputs
		seed       string
		individual bool
		visibility string
	}{
		{first, "person/one/first.md", true, "public"},
		{c.inputsFor(c.split, path), "team/two/second.md", false, "private"},
	} {
		data, err := c.parseFile(tc.file)
		require.NoError(t, err)
		require.Len(t, data.Triggers.ScheduleSources, 1)
		assert.Equal(t, tc.seed, data.Triggers.ScheduleSources[0].Seed)
		run := c.testBuild(t, data, tc.file)
		assert.Equal(t, tc.individual, run.repositoryOwnerIsIndividualUser())
		assert.Equal(t, tc.visibility, run.computeRepositoryVisibility())
		assert.False(t, shouldSkipLocalDispatchWorkflowValidation(run.settings.repositorySlug, tc.file.repositorySlug))

	}
	assert.Equal(t, "team/two", c.GetRepositorySlug())
}

func TestCompileWorkflowKeepsRequestThroughBothOperations(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("run.md", []byte("---\non: workflow_dispatch\n---\nRun.\n"), 0o600))
	c := NewCompiler()
	c.SetContext(t.Context())
	next, cancel := context.WithCancel(t.Context())
	cancel()
	c.configuredModelValidator = func(*WorkflowData) []string {
		c.SetContext(next)
		_, err := c.ResolveEffectiveEngineID("---\nengine: copilot\n---\n", "inspected.md")
		require.NoError(t, err)
		assert.NoError(t, c.getSharedImportCache().Context().Err())
		return nil
	}
	require.NoError(t, c.CompileWorkflow("run.md"))
	require.FileExists(t, "run.lock.yml")
	require.ErrorIs(t, c.getSharedImportCache().Context().Err(), context.Canceled)
	c.configuredModelValidator = nil
	_, err := c.ParseWorkflowFile("run.md")
	require.ErrorIs(t, err, context.Canceled)
	c.SetContext(t.Context())
	_, err = c.ParseWorkflowFile("run.md")
	require.NoError(t, err)
}

func TestCompilerWarningCount(t *testing.T) {
	c := NewCompiler()

	c.IncrementWarningCount()
	assert.Equal(t, 1, c.BatchReport().WarningCount)
	c.ResetWarningCount()
	assert.Equal(t, 0, c.BatchReport().WarningCount)
}

func TestCompilerSafeUpdateWarnings(t *testing.T) {
	c := NewCompiler()

	c.AddSafeUpdateWarning("warning")
	assert.Equal(t, []string{"warning"}, c.BatchReport().SafeUpdateWarnings)
}

func TestCompilerRepositorySlugLocking(t *testing.T) {
	c := NewCompiler()

	c.SetRepositorySlug("owner/repo")
	assert.Equal(t, "owner/repo", c.GetRepositorySlug())
	assert.False(t, c.IsRepositorySlugLocked())

	c.SetRepositorySlugIfUnlocked("other/repo")
	assert.Equal(t, "other/repo", c.GetRepositorySlug())

	c.repositorySlugLocked = true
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

func TestPinServicesKeepEvidenceWithRequestingBuild(t *testing.T) {
	const repo = "example/setup"
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	c := NewCompiler()
	c.gitRoot = t.TempDir()
	resolver := c.GetSharedActionResolver()
	lookups := 0
	resolver.SetLookupForTesting(func(_ context.Context, action, _ string) (string, error) {
		if action != repo {
			return "", errors.New("offline")
		}
		lookups++
		return sha, nil
	})
	data := &WorkflowData{}
	run := c.testBuild(t, data, c.inputsFor(c.split, "first.md"))
	first := run.pinServices()
	setup := ghAwSetupStepConfig{actionRepo: repo, cliVersion: "v1", pinContext: first.pinContext(&data.Document), actionPins: first.actionReferences}
	uncached, err := resolveGhAwSetupActionRef(setup)
	require.NoError(t, err)
	require.Equal(t, repo+"@"+sha+" # v1", uncached)
	run = c.testBuild(t, data, c.inputsFor(c.split, "retry.md"))
	setup.actionPins = run.pinServices().actionReferences
	setup.pinContext = run.pinServices().pinContext(&data.Document)
	cached, err := resolveGhAwSetupActionRef(setup)
	require.NoError(t, err)
	require.Equal(t, uncached, cached)
	require.Equal(t, 1, lookups)

	// Finish work through the first build's services after the retry has started.
	_, err = resolveGhAwSetupActionRef(ghAwSetupStepConfig{
		actionRepo: "example/missing", cliVersion: "v2", pinContext: first.pinContext(&data.Document), actionPins: first.actionReferences,
	})
	require.Error(t, err)
	collectDockerImagesWithPins(map[string]any{
		"custom": map[string]any{"type": "stdio", "container": "example/first:v1"},
	}, data, ActionModeRelease, first)
	collectDockerImagesWithPins(map[string]any{
		"custom": map[string]any{"type": "stdio", "container": "example/retry:v1"},
	}, data, ActionModeRelease, run.pinServices())
	require.Equal(t, map[string]struct{}{repo + "@" + sha: {}}, run.compilerGeneratedActionRefs(data, nil))
	var header strings.Builder
	inventory := run.compileState.headerInventory(data.Document.UnresolvedActions, lockmanifest.MarkdownMetadata{})
	inventory.actions = []string{cached}

	require.NoError(t, c.standaloneSteps().generateManifestHeader(&header, data, inventory))
	manifest, err := lockmanifest.Extract(header.String())
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.Equal(t, []lockmanifest.Action{{Repo: repo, SHA: sha, Version: "v1"}}, manifest.Actions)
	require.Equal(t, []lockmanifest.Container{{Image: "example/retry:v1"}}, manifest.Containers)
	require.Empty(t, manifest.ResolutionFailures)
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

			c.noEmit = true
			cache := c.getSharedImportCache()
			path, found := cache.Get("owner", "repo", "shared.md", sha)
			require.True(t, found)
			assert.Equal(t, cachePath, path)
			assert.Same(t, cache, c.getSharedImportCache())
		})
	}
}

func TestCompilerSetContext_PropagatesCancellationDuringBatchCompile(t *testing.T) {
	const resolvedSHA = "abcdef0123456789abcdef0123456789abcdef01"
	logFile := filepath.Join(t.TempDir(), "gh-calls.log")
	fakeGHBin(t, "echo \"$*\" >> '"+logFile+"'\nprintf '%s\\tcommit\\n' '"+resolvedSHA+"'\n")

	c := NewCompiler(WithVersion("dev"))
	c.gitRoot = t.TempDir()
	c.noEmit = true
	c.skipValidation = true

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
	assert.Contains(t, activeData.Steps[0]["uses"], "octo-org/active-action@"+resolvedSHA)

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
	assert.NotContains(t, canceledData.Steps[0]["uses"], resolvedSHA, "canceled context must not resolve uncached action pin")
	assert.Contains(t, canceledData.Steps[0]["uses"], "octo-org/canceled-action@v1")
	require.NotEmpty(t, canceledData.Document.UnresolvedActions, "failed pin resolution under canceled context should be recorded")

	// Plugin resolution reads the compiler context directly and returns the cancellation error.
	pluginData := &WorkflowData{
		Plugins: testPlugins("octo-org/canceled-plugin@v1"),
	}
	_, err = c.resolveFrontmatterPluginRefs(c.requestContext(c.ctx), c.actionResolver, pluginData.Plugins, ResolveEngineID(pluginData))
	require.ErrorIs(t, err, context.Canceled)

	// Skill resolution reads the compiler context directly and warns without invoking gh.
	skillData := &WorkflowData{Skills: testSkills("octo-org/canceled-skill@v1")}
	stderr := withCapturedStderr(t, func() {
		resolveFrontmatterSkillRefs(c.requestContext(c.ctx), c.actionResolver, &c.report, skillData.Skills, "canceled.md")
	})
	assert.Equal(t, "octo-org/canceled-skill@v1", skillData.Skills.References[0].Skill)
	assert.Contains(t, stderr, context.Canceled.Error())

	// Artifact retention mapping resolution propagates the caller context.
	retentionCfg := &RepoConfig{ActionPins: map[string]string{"actions/upload-artifact@v4": "internal/canceled-upload@v1"}}
	retentionData := &WorkflowData{}
	c.repositoryPins.actions = retentionCfg.ActionPins
	_, err = resolvedArtifactRetentionConfigWithPins(retentionCfg, retentionData, c.pinServices())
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
	c.noEmit = true
	c.skipValidation = true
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
	activeCompiler.noEmit = true
	activeCompiler.skipValidation = true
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
	c.noEmit = true
	c.skipValidation = true
	c.SetContext(canceledCtx)

	canceledData, err := c.ParseWorkflowString(workflow, "unversioned-branch-pin.md")
	require.NoError(t, err)
	assert.NotContains(t, canceledData.Steps[0]["uses"], "actions/gh-drives-preview/checkout@"+resolvedSHA, "canceled context must not resolve branch-based embedded pin via gh")
	assert.Contains(t, canceledData.Steps[0]["uses"], getActionPin("actions/gh-drives-preview/checkout"))

	_, statErr := os.Stat(logFile)
	require.ErrorIs(t, statErr, os.ErrNotExist, "canceled context must prevent gh invocations for branch-based embedded pins")

	// Control check: an active context resolves the branch-based embedded pin via fake gh.
	activeCompiler := NewCompiler(WithVersion("dev"))
	activeCompiler.gitRoot = t.TempDir()
	activeCompiler.noEmit = true
	activeCompiler.skipValidation = true
	activeCompiler.SetContext(t.Context())

	activeData, err := activeCompiler.ParseWorkflowString(workflow, "unversioned-branch-pin.md")
	require.NoError(t, err)
	assert.Contains(t, activeData.Steps[0]["uses"], "actions/gh-drives-preview/checkout@"+resolvedSHA)
}
