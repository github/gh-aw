package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

func TestComputeAllowedDomainsForSanitizationCacheReplacesByPath(t *testing.T) {
	compiler := NewCompiler()
	compiler.markdownPath = "/tmp/workflow-a.md"

	data := &WorkflowData{
		Document: WorkflowDocument{FrontmatterHash: "hash-1"},
		Engine:   &EngineConfig{ID: "copilot"},
		Network:  NetworkPermissions{Allowed: []string{"copilot"}},
	}

	first, err := compiler.computeAllowedDomainsForSanitization(data)
	require.NoError(t, err)
	require.NotEmpty(t, first)
	require.Empty(t, compiler.compileState, "standalone queries must not populate build state")
	require.Len(t, compiler.allowedDomainsCache, 1)
	require.Equal(t, "hash-1", compiler.allowedDomainsCache["/tmp/workflow-a.md"].frontmatterHash)

	data2 := &WorkflowData{
		Document: WorkflowDocument{FrontmatterHash: "hash-2"},
		Engine:   &EngineConfig{ID: "copilot"},
		Network:  NetworkPermissions{Allowed: []string{"changed.example.org"}},
	}
	second, err := compiler.computeAllowedDomainsForSanitization(data2)
	require.NoError(t, err)
	require.Contains(t, second, "changed.example.org")
	require.NotEqual(t, first, second)
	require.Len(t, compiler.allowedDomainsCache, 1)
	require.Equal(t, "hash-2", compiler.allowedDomainsCache["/tmp/workflow-a.md"].frontmatterHash)
	require.Equal(t, second, compiler.allowedDomainsCache["/tmp/workflow-a.md"].domains)

	compiler.markdownPath = "/tmp/workflow-b.md"
	data3 := &WorkflowData{
		Document: WorkflowDocument{FrontmatterHash: "hash-2"},
		Engine:   &EngineConfig{ID: "copilot"},
		Network:  NetworkPermissions{Allowed: []string{"copilot"}},
	}
	third, err := compiler.computeAllowedDomainsForSanitization(data3)
	require.NoError(t, err)
	require.Equal(t, first, third, "a matching hash at another path must not hit the first path's cache")
	require.Len(t, compiler.allowedDomainsCache, 2)
}

func TestBuildCacheDoesNotFollowCompilerToNextBuild(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{Network: NetworkPermissions{ExplicitlyDefined: true}}
	require.NoError(t, c.resetForCompile(data, c.inputsFor("a.md")))
	domains, err := c.computeAllowedDomainsForFirewall(data)
	require.NoError(t, err)
	require.Empty(t, domains)
	first := c.pinServices()

	next := &WorkflowData{Network: NetworkPermissions{Allowed: []string{"next.example.org"}}}
	require.NoError(t, c.resetForCompile(next, c.inputsFor("b.md")))
	domains, err = c.computeAllowedDomainsForFirewall(next)
	require.NoError(t, err)
	require.Contains(t, domains, "next.example.org")
	got, ok := newMainEngineRun(data, first, nil).CachedAllowedDomains()
	require.True(t, ok, "an empty policy must still be available to the engine")
	require.Empty(t, got, "the first engine must not read the next build's policy")
}

func TestBuildCacheRetryAfterFailedValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "retry.md"
	const source = `---
on: workflow_dispatch
engine: copilot
strict: false
network:
  allowed: [retry.example.org]
steps:
  - run: python3 --version
---
Run the task.
`
	c := newHostContractCompiler(t, "file", path)
	writeWorkflowFile(t, ".", path, source)
	data, err := c.ParseWorkflowFile(path)
	require.NoError(t, err)
	bad := strings.NewReplacer("retry.example.org", "failed.example.org", "python3", "node").Replace(source)
	_, err = compileContractHost(c, "string", path, bad+strings.Repeat("x", MaxExpressionSize+1))
	require.ErrorContains(t, err, "expression size validation failed")
	require.NoFileExists(t, "retry.lock.yml")

	compile := func(compiler *Compiler) (string, []RuntimeRequirement) {
		t.Helper()
		result, err := compiler.CompileWorkflowDataWithResult(data, path)
		require.NoError(t, err)
		lock, err := os.ReadFile("retry.lock.yml")
		require.NoError(t, err)
		return string(lock), result.RuntimeRequirements
	}
	got, runtimes := compile(c)
	want, freshRuntimes := compile(newHostContractCompiler(t, "file", path))
	require.Equal(t, want, got)
	require.Contains(t, got, "retry.example.org")
	require.NotContains(t, got, "failed.example.org")
	require.Equal(t, freshRuntimes, runtimes)
	require.Len(t, runtimes, 1)
	require.Equal(t, "python", runtimes[0].Runtime.ID)
}

func TestPermissionWarningsCountAcrossCompilations(t *testing.T) {
	tmpDir := testutil.TempDir(t, "permission-warning-hash")
	testFile := filepath.Join(tmpDir, "workflow.md")

	content1 := `---
on: push
permissions:
  contents: read
tools:
  github:
    toolsets: [issues]
---

# Test workflow
`

	content2 := `---
on: push
permissions:
  contents: read
tools:
  github:
    toolsets: [pull_requests]
---

# Test workflow
`

	require.NoError(t, os.WriteFile(testFile, []byte(content1), 0o644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(testFile))
	require.Positive(t, compiler.BatchReport().WarningCount)

	compiler.ResetWarningCount()
	require.NoError(t, compiler.CompileWorkflow(testFile))
	require.Positive(t, compiler.BatchReport().WarningCount)

	require.NoError(t, os.WriteFile(testFile, []byte(content2), 0o644))
	compiler.ResetWarningCount()
	require.NoError(t, compiler.CompileWorkflow(testFile))
	require.Positive(t, compiler.BatchReport().WarningCount)
}
