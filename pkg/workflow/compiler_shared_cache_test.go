//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/maintenance"

	"github.com/stretchr/testify/require"
)

func TestCompilerNoEmitImportCacheRemainsWritable(t *testing.T) {
	compiler := NewFileCompiler(CompilerOptions{NoEmit: true})
	compiler.gitRoot = t.TempDir()
	cache := compiler.getSharedImportCache()
	_, err := cache.Set("owner", "repo", "shared.md", "first-sha", []byte("first"))
	require.NoError(t, err, "ordinary --no-emit must still populate imports")

	require.Same(t, cache, compiler.getSharedImportCache())
	_, err = cache.Set("owner", "repo", "shared.md", "second-sha", []byte("second"))
	require.NoError(t, err, "trusted no-emit validation must be able to cache changed refs")
}

func TestCompilerReadOnlyBeforeImportCacheInitialization(t *testing.T) {
	compiler := NewFileCompiler(CompilerOptions{ReadOnly: true})
	compiler.gitRoot = t.TempDir()
	cache := compiler.getSharedImportCache()
	_, err := cache.Set("owner", "repo", "shared.md", "sha", []byte("content"))
	require.ErrorContains(t, err, "read-only import cache")
	require.NoDirExists(t, cache.GetCacheDir())
}

func TestCompilerReadOnlyBodyIncludes(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "cached"}[cached], func(t *testing.T) {
			repoDir := t.TempDir()
			tempDir := t.TempDir()
			t.Setenv("TMPDIR", tempDir)
			workflowsDir := filepath.Join(repoDir, ".github", "workflows")
			require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
			workflowPath := filepath.Join(workflowsDir, "test.md")
			require.NoError(t, os.WriteFile(workflowPath, []byte("---\non: push\nengine: copilot\n---\n# Test\n@include owner/repo/shared.md@"+sha+"\n"), 0o600))

			if cached {
				writer := NewCompiler()
				writer.gitRoot = repoDir
				_, err := writer.getSharedImportCache().Set("owner", "repo", "shared.md", sha, []byte("Cached instructions\n"))
				require.NoError(t, err)
			}
			compiler := NewFileCompiler(CompilerOptions{NoEmit: true, ReadOnly: true})
			compiler.gitRoot = repoDir
			_, err := compiler.ParseWorkflowFile(workflowPath)
			if cached {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "is not cached")
			}
			entries, err := os.ReadDir(tempDir)
			require.NoError(t, err)
			require.Empty(t, entries, "compiler include paths must not create temporary files")
		})
	}
}

func TestFirstParseSharesValidatorActionCache(t *testing.T) {
	t.Chdir(t.TempDir())
	const sha = "0123456789abcdef0123456789abcdef01234567"
	writeWorkflowFile(t, ".", "main.md", "---\non: workflow_dispatch\nsteps:\n  - uses: example/check@v1\n---\nRun.\n")
	c := NewCompiler()
	var cache *actioncache.ActionCache
	c.configuredModelValidator = func(*WorkflowData) []string {
		cache = c.GetSharedActionCache()
		c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
		require.True(t, cache.Set("example/check", "v1", sha))
		return nil
	}
	data, err := c.ParseWorkflowFile("main.md")
	require.NoError(t, err)
	require.Same(t, cache, c.GetSharedActionCache())
	require.Contains(t, testSection(t, "steps", data.Steps), "example/check@"+sha)
}

func TestCompilerSharedActionCache(t *testing.T) {
	// Create a temporary directory for test workflows
	tmpDir := testutil.TempDir(t, "test-*")

	// Change to the temp directory so the cache path is consistent
	t.Chdir(tmpDir)

	// Create a compiler instance
	compiler := NewCompiler()

	// Get the shared action resolver (first time - should initialize)
	cache1, resolver1 := compiler.ensureSharedActionCacheAndResolver()
	if cache1 == nil {
		t.Error("Expected cache to be initialized")
	}
	if resolver1 == nil {
		t.Error("Expected resolver to be initialized")
	}

	// Add an entry to the cache
	cache1.Set("actions/checkout", "v5", "test-sha-abc")

	// Get the shared action resolver again (should be same instance)
	cache2, resolver2 := compiler.ensureSharedActionCacheAndResolver()

	// Verify it's the same instance
	if cache1 != cache2 {
		t.Error("Expected same cache instance to be returned")
	}
	if resolver1 != resolver2 {
		t.Error("Expected same resolver instance to be returned")
	}

	// Verify the cache entry is still there (proves it's shared)
	sha, found := cache2.Get("actions/checkout", "v5")
	if !found {
		t.Error("Expected to find cached entry")
	}
	if sha != "test-sha-abc" {
		t.Errorf("Expected SHA 'test-sha-abc', got '%s'", sha)
	}
}

func TestGeneratedActionVersions(t *testing.T) {
	actions := []string{"actions/checkout", "actions/cache/restore", "actions/cache/save", "actions/upload-artifact", "actions/download-artifact", "actions/github-script", "actions/setup-node"}
	cachedSHA, olderSHA := strings.Repeat("a", 40), strings.Repeat("b", 40)
	bundled := func(repo string) string { return latestActionVersionForRepo(t, repo) }
	for _, tt := range []struct {
		name    string
		version func(repo string) string
	}{
		{"newest cached version", func(string) string { return "v999.0.0" }},
		{"bundled version with a cached commit", bundled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			c := NewCompiler()
			cache := c.GetSharedActionCache()
			for _, repo := range actions {
				cache.Set(repo, "v1.0.0", olderSHA)
				cache.Set(repo, tt.version(repo), cachedSHA)
			}
			data, err := c.ParseWorkflowString(`---
on: workflow_dispatch
tools:
  repo-memory: true
  cache-memory: true
safe-outputs:
  create-pull-request:
---
# Test generated actions
Update the report.
`, "report.md")
			require.NoError(t, err)
			output, err := c.CompileToYAML(data, "report.md")
			require.NoError(t, err)

			for _, repo := range actions {
				prefix := "uses: " + repo + "@"
				require.Contains(t, output, prefix)
				var step string
				for line := range strings.Lines(output) {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "- name:") {
						step = line
					}
					if _, ref, found := strings.Cut(line, prefix); found {
						require.Equal(t, cachedSHA+" # "+tt.version(repo), ref, step)
					}
				}
			}
		})
	}
}

func TestMaintenanceCacheMissUsesBundledCommit(t *testing.T) {
	dir := t.TempDir()
	cache := actioncache.NewActionCache(dir)
	cache.FreezePinView()
	defer cache.UnfreezePinView()
	// An authored step added the bundled version after compilation started.
	cache.Set("actions/checkout", latestActionVersionForRepo(t, "actions/checkout"), strings.Repeat("b", 40))
	require.NoError(t, GenerateAutoUpdateWorkflow(GenerateAutoUpdateWorkflowOptions{
		WorkflowDir: dir, Enabled: true, ActionMode: ActionModeDev,
		Resolver: actioncache.NewOfflineActionResolver(cache),
	}))
	content, err := os.ReadFile(filepath.Join(dir, AutoUpdateWorkflowFileName))
	require.NoError(t, err)
	require.Contains(t, string(content), getActionPin("actions/checkout"))
}

func TestMaintenanceGeneratedActionVersions(t *testing.T) {
	dir := t.TempDir()
	cache := actioncache.NewActionCache(dir)
	sha := strings.Repeat("a", 40)
	for _, repo := range []string{"actions/checkout", "actions/github-script", "actions/setup-go", "actions/upload-artifact", appTokenAction} {
		cache.Set(repo, "v999.0.0", sha)
	}
	enabled := true
	opts := GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{{SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{Expires: 48}}}},
		WorkflowDir:      dir, Version: "dev", ActionMode: ActionModeDev, Resolver: actioncache.NewOfflineActionResolver(cache),
		RepoConfig: &RepoConfig{AutoUpgrade: &enabled}, GHESCompat: true,
	}
	require.NoError(t, GenerateMaintenanceWorkflow(t.Context(), opts))
	for _, name := range []string{"agentics-maintenance.yml", AutoUpdateWorkflowFileName} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		for _, repo := range []string{"actions/checkout", "actions/github-script", "actions/setup-go"} {
			require.Contains(t, string(content), repo+"@"+sha+" # v999.0.0")
			require.NotContains(t, string(content), getActionPin(repo))
		}
		if name == "agentics-maintenance.yml" {
			require.Contains(t, string(content), "actions/upload-artifact@c6a366c94c3e0affe28c06c8df20a878f24da3cf # v3.2.2")
		}
	}
	app := &GitHubAppConfig{AppID: "app-id", WorkloadFederation: true}
	require.Contains(t, renderedSharedSteps(maintenance.SideRepoAppTokenMintSteps(app, "org/repo", opts.Resolver)), appTokenAction+"@"+sha+" # v999.0.0")
	app.WorkloadFederation = false
	require.Contains(t, renderedSharedSteps(maintenance.SideRepoAppTokenMintSteps(app, "org/repo", opts.Resolver)), privateKeyAppTokenPin)
}

func TestCompilerSharedCacheAcrossWorkflows(t *testing.T) {
	// Create a temporary directory for test
	tmpDir := testutil.TempDir(t, "test-*")

	// Change to the temp directory
	t.Chdir(tmpDir)

	// Create test workflow files
	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	err := os.MkdirAll(workflowsDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	workflow1Content := `---
on: push
engine: copilot
---
# Test Workflow 1
Test content
`

	workflow2Content := `---
on: pull_request
engine: copilot
---
# Test Workflow 2
Test content
`

	workflow1Path := filepath.Join(workflowsDir, "workflow1.md")
	workflow2Path := filepath.Join(workflowsDir, "workflow2.md")

	if err := os.WriteFile(workflow1Path, []byte(workflow1Content), 0644); err != nil {
		t.Fatalf("Failed to write workflow1: %v", err)
	}
	if err := os.WriteFile(workflow2Path, []byte(workflow2Content), 0644); err != nil {
		t.Fatalf("Failed to write workflow2: %v", err)
	}

	// Create a compiler
	compiler := NewFileCompiler(CompilerOptions{NoEmit: true})

	// Parse the first workflow
	if _, err := compiler.ParseWorkflowFile(workflow1Path); err != nil {
		t.Fatalf("Failed to parse workflow1: %v", err)
	}

	// Manually add a cache entry via the compiler's shared cache
	cacheAfterFirst := compiler.GetSharedActionCache()
	cacheAfterFirst.Set("actions/checkout", "v5", "shared-sha-123")

	// Parse the second workflow
	if _, err := compiler.ParseWorkflowFile(workflow2Path); err != nil {
		t.Fatalf("Failed to parse workflow2: %v", err)
	}

	// Verify the second workflow uses the same cache instance on the compiler
	cacheAfterSecond := compiler.GetSharedActionCache()
	if cacheAfterFirst != cacheAfterSecond {
		t.Error("Expected both workflows to share the same cache instance")
	}

	// Verify the cache entry is still present after parsing the second workflow
	sha, found := cacheAfterSecond.Get("actions/checkout", "v5")
	if !found {
		t.Error("Expected to find cached entry in second workflow")
	}
	if sha != "shared-sha-123" {
		t.Errorf("Expected SHA 'shared-sha-123', got '%s'", sha)
	}
}

func TestCompilerForceRefreshResolvesAgain(t *testing.T) {
	c := NewCompiler()
	c.gitRoot = t.TempDir()
	resolver := c.GetSharedActionResolver()
	upstream := strings.Repeat("a", 40)
	resolver.SetLookupForTesting(func(context.Context, string, string) (string, error) {
		return upstream, nil
	})
	resolve := func() string {
		t.Helper()
		sha, err := c.GetSharedActionResolver().ResolveSHA(t.Context(), "example/check", "v1")
		require.NoError(t, err)
		return sha
	}
	require.Equal(t, upstream, resolve())
	c.forceRefreshActionPins = true
	upstream = strings.Repeat("b", 40)
	require.Equal(t, upstream, resolve())
	refreshed := upstream
	upstream = strings.Repeat("c", 40)
	c.StartBatch()
	require.Equal(t, refreshed, resolve())
}

func TestCompilerForceRefreshClearsOnlyOnce(t *testing.T) {
	// Create a temporary directory for test
	tmpDir := testutil.TempDir(t, "test-*")

	// Change to the temp directory
	t.Chdir(tmpDir)

	// Create a compiler with forceRefreshActionPins enabled
	compiler := NewFileCompiler(CompilerOptions{ForceRefreshActionPins: true})

	// Get the shared action resolver (first time - should initialize empty)
	cache1, _ := compiler.ensureSharedActionCacheAndResolver()
	if cache1 == nil {
		t.Fatal("Expected cache to be initialized")
	}

	// Verify cache is empty (not loaded from disk)
	if len(cache1.Entries) != 0 {
		t.Error("Expected cache to be empty on initialization with forceRefreshActionPins")
	}

	// Add some entries to the cache (simulating resolution during compilation)
	cache1.Set("actions/checkout", "v5", "sha-abc-123")
	cache1.Set("actions/setup-node", "v4", "sha-def-456")

	// Verify entries were added
	if len(cache1.Entries) != 2 {
		t.Errorf("Expected 2 entries in cache, got %d", len(cache1.Entries))
	}

	// Get the shared action resolver again (second workflow in same run)
	cache2, _ := compiler.ensureSharedActionCacheAndResolver()

	// Verify it's the same instance
	if cache1 != cache2 {
		t.Error("Expected same cache instance to be returned")
	}

	// Verify the cache still has the entries (NOT cleared again)
	if len(cache2.Entries) != 2 {
		t.Errorf("Expected cache to still have 2 entries, got %d", len(cache2.Entries))
	}

	// Verify specific entries are still there
	sha, found := cache2.Get("actions/checkout", "v5")
	if !found {
		t.Error("Expected to find cached entry for actions/checkout")
	}
	if sha != "sha-abc-123" {
		t.Errorf("Expected SHA 'sha-abc-123', got '%s'", sha)
	}

	sha, found = cache2.Get("actions/setup-node", "v4")
	if !found {
		t.Error("Expected to find cached entry for actions/setup-node")
	}
	if sha != "sha-def-456" {
		t.Errorf("Expected SHA 'sha-def-456', got '%s'", sha)
	}

	// Get the resolver a third time (third workflow in same run)
	cache3, _ := compiler.ensureSharedActionCacheAndResolver()

	// Verify it's still the same instance with entries intact
	if cache1 != cache3 {
		t.Error("Expected same cache instance on third call")
	}
	if len(cache3.Entries) != 2 {
		t.Errorf("Expected cache to still have 2 entries on third call, got %d", len(cache3.Entries))
	}
}

func TestAWFFallbackValidationSharesContainerMappingWarnings(t *testing.T) {
	compiler := NewCompiler()
	compiler.gitRoot = t.TempDir()
	data := &WorkflowData{
		Engine:  &EngineConfig{ID: "copilot", FallbackModels: []string{"secondary"}},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}
	image := defaultAWFImageForRole(awfImageRoleAPIProxy, getAWFImageTag(effectiveFirewallConfig(data.Sandbox, data.Network)))
	compiler.repositoryPins.containers = map[string]string{
		image: "ghcr.io/octo-org/proxy:9.9.9@sha256:" + strings.Repeat("a", 64),
	}
	config := (AWFCommandConfig{EngineName: "copilot", Run: newMainEngineRun(data, compiler.pinServices(), nil)}).WithCompilerActionPins(compiler)

	stderr := captureStderrOutput(t, func() {
		pins := compiler.pinServices()
		require.NoError(t, validateEngineFallbackModelsWithPins(pins.settings(data), pins))
		_, err := BuildAWFConfigJSON(config)
		require.NoError(t, err)
	})
	require.Equal(t, 1, strings.Count(stderr, "Container pin mapping applied: "+image), stderr)
}

func TestCompilerSharedActionCache_ModelRoutingAndSubAgentCacheOnlyPins(t *testing.T) {
	const syntheticTag = "9.9.9"
	seedAWFRouterPins := func(c *Compiler) {
		cache := c.GetSharedActionCache()
		for i, role := range []string{awfImageRoleSquid, awfImageRoleAgent, awfImageRoleAPIProxy, awfImageRoleCliProxy, awfImageRoleRouter} {
			img := defaultAWFImageForRole(role, syntheticTag)
			digest := "sha256:" + strings.Repeat(string(rune('a'+i)), 64)
			cache.SetContainerPin(img, digest, img+"@"+digest)
		}
	}

	t.Run("first file parse and fresh compile use cache-only routing pins", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "cache-only-main-routing")
		wfPath := filepath.Join(tmpDir, "routed.md")
		content := "---\non: workflow_dispatch\nengine: copilot\nmodel: router\npermissions:\n  copilot-requests: write\nsandbox:\n  agent:\n    id: awf\n    version: v" + syntheticTag + "\n---\n\nRun main task.\n"
		require.NoError(t, os.WriteFile(wfPath, []byte(content), 0o600))

		seed := NewCompiler()
		seed.gitRoot = tmpDir
		seedAWFRouterPins(seed)
		require.NoError(t, seed.GetSharedActionCache().Save())

		compiler := NewCompiler()
		compiler.gitRoot = tmpDir
		compiler.skipValidation = true

		data, err := compiler.ParseWorkflowFile(wfPath)
		require.NoError(t, err)
		require.True(t, isModelRoutingEnabled(workflowEngineSettings(data)))

		compiler = NewCompiler()
		compiler.gitRoot = tmpDir
		compiler.skipValidation = true
		yamlOut, err := compiler.CompileToYAML(data, wfPath)
		require.NoError(t, err)
		configs := defaultRoutingCompilation{lock: yamlOut}.awfConfigs(t)
		require.NotEmpty(t, configs)
		require.Equal(t, true, configs[0]["experimental"].(map[string]any)["modelRouting"])
		images := configs[0]["container"].(map[string]any)["images"].(map[string]any)
		require.Contains(t, images[awfImageRoleAPIProxy], defaultAWFImageForRole(awfImageRoleAPIProxy, syntheticTag)+"@sha256:")
		require.Contains(t, images[awfImageRoleRouter], defaultAWFImageForRole(awfImageRoleRouter, syntheticTag)+"@sha256:")

		standalone := NewCompiler()
		standalone.gitRoot = tmpDir
		config := (AWFCommandConfig{EngineName: "copilot", Run: NewMainEngineRun(data)}).WithCompilerActionPins(standalone)
		rawConfig, err := BuildAWFConfigJSON(config)
		require.NoError(t, err)
		require.Contains(t, rawConfig, defaultAWFImageForRole(awfImageRoleAPIProxy, syntheticTag)+"@sha256:")
	})

	t.Run("sub-agent-only auto routing activates router sidecar with cache-only pins", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "cache-only-subagent-routing")
		wfPath := filepath.Join(tmpDir, "subagent.md")
		content := "---\non: workflow_dispatch\nengine:\n  id: copilot\n  model: gpt-5.2\npermissions:\n  copilot-requests: write\nsandbox:\n  agent:\n    id: awf\n    version: v" + syntheticTag + "\n---\n\nDelegate review.\n\n## agent: `reviewer`\n---\nname: diff-review\nmodel: auto\ndescription: Reviews diffs\n---\nReview the changes.\n"
		require.NoError(t, os.WriteFile(wfPath, []byte(content), 0o600))

		compiler := NewCompiler()
		compiler.gitRoot = tmpDir
		compiler.skipValidation = true
		seedAWFRouterPins(compiler)

		data, err := compiler.ParseWorkflowFile(wfPath)
		require.NoError(t, err)
		require.False(t, isModelRoutingEnabled(workflowEngineSettings(data)))
		require.True(t, hasAWFRouterSidecarWithCache(workflowEngineSettings(data), compiler.GetSharedActionCache()),
			"sub-agent-only auto routing should activate the router sidecar using cache-only pins")

		yamlOut, err := compiler.CompileToYAML(data, wfPath)
		require.NoError(t, err)
		configs := defaultRoutingCompilation{lock: yamlOut}.awfConfigs(t)
		require.Len(t, configs, 1)
		require.Equal(t, true, configs[0]["experimental"].(map[string]any)["modelRouting"])
		images := configs[0]["container"].(map[string]any)["images"].(map[string]any)
		require.Contains(t, images[awfImageRoleRouter], defaultAWFImageForRole(awfImageRoleRouter, syntheticTag)+"@sha256:")
		require.Contains(t, yamlOut, `GH_AW_ROUTING_SUBAGENTS_AUTO: "reviewer"`)
		require.Contains(t, yamlOut, `\"name\":\"diff-review\"`)

		fresh := NewCompiler()
		fresh.gitRoot = testutil.TempDir(t, "fresh-subagent-routing")
		fresh.skipValidation = true
		plain, err := fresh.CompileToYAML(data, wfPath)
		require.NoError(t, err)
		require.NotContains(t, plain, "GH_AW_ROUTING_SUBAGENTS_AUTO")
		require.Contains(t, plain, `\"name\":\"reviewer\"`)
		require.NotContains(t, plain, defaultAWFImageForRole(awfImageRoleRouter, syntheticTag))
	})
}
