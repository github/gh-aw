package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

func TestComputeAllowedDomainsForSanitizationCacheReplacesByPath(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.settings.markdownPath = "/tmp/workflow-a.md"

	data := &WorkflowData{
		Document: WorkflowDocument{FrontmatterHash: "hash-1"},
		Engine:   &EngineConfig{ID: "copilot"},
		Network:  NetworkPermissions{Allowed: []string{"copilot"}},
	}

	first, err := compiler.computeAllowedDomainsForSanitization(data)
	require.NoError(t, err)
	require.NotEmpty(t, first)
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

	compiler.settings.markdownPath = "/tmp/workflow-b.md"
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

func TestBuildDoesNotReuseDomainsForSameSource(t *testing.T) {
	host := NewCompiler()
	data := &WorkflowData{
		Document: WorkflowDocument{FrontmatterHash: "same-source"},
		Network:  NetworkPermissions{Allowed: []string{"first.example.org"}},
	}
	file := host.inputsFor(host.split, "workflow.md")
	first, err := host.testBuild(t, data, file).computeAllowedDomainsForSanitization(data)
	require.NoError(t, err)
	require.Contains(t, first, "first.example.org")
	data.Network.Allowed = []string{"second.example.org"}
	second, err := host.testBuild(t, data, file).computeAllowedDomainsForSanitization(data)
	require.NoError(t, err)
	require.Contains(t, second, "second.example.org")
	require.NotContains(t, second, "first.example.org")
}

func TestBuildCacheDoesNotFollowCompilerToNextBuild(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{Network: NetworkPermissions{ExplicitlyDefined: true}}
	run := c.testBuild(t, data, c.inputsFor(c.split, "a.md"))
	domains, err := run.computeAllowedDomainsForFirewall(data)
	require.NoError(t, err)
	require.Empty(t, domains)
	first := run.pinServices()

	next := &WorkflowData{Network: NetworkPermissions{Allowed: []string{"next.example.org"}}}
	run = c.testBuild(t, next, c.inputsFor(c.split, "b.md"))
	domains, err = run.computeAllowedDomainsForFirewall(next)
	require.NoError(t, err)
	require.Contains(t, domains, "next.example.org")
	got, ok := newMainEngineRun(data, first, nil).CachedAllowedDomains()
	require.True(t, ok, "an empty policy must still be available to the engine")
	require.Empty(t, got, "the first engine must not read the next build's policy")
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
