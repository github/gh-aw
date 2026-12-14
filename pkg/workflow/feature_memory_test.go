//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveMemorySliceAndCompatFields(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "schemas"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "workflows"), 0755))
	require.NoError(t, os.WriteFile(
		filepath.Join(root, ".github", "schemas", "events.json"),
		[]byte(`{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`),
		0600,
	))

	workflowPath := filepath.Join(root, ".github", "workflows", "memory-slice.md")
	source := `---
on: workflow_dispatch
strict: false
engine: copilot
sandbox:
  agent:
    runtime: cloud-hypervisor
permissions:
  contents: read
tools:
  cache-memory:
    - id: scratch
      key: memory-scratch
      scope: repo
  drive-memory:
    drive-name: agent-state
    disk-size: 100m
  comment-memory:
    target: 42
    target-repo: github/gh-aw
    memory-id: notes
  repo-memory: true
  ledger:
    events:
      type: log
      schema: .github/schemas/events.json
    notes:
      storage: comment-memory
      type: map
---
Test memory slice resolution.
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0600))

	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	data, err := compiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)

	// Slice state is populated.
	require.NotNil(t, data.Slices.Memory.Cache)
	require.Len(t, data.Slices.Memory.Cache.Caches, 1)
	assert.Equal(t, "scratch", data.Slices.Memory.Cache.Caches[0].ID)

	require.NotNil(t, data.Slices.Memory.Drive)
	require.Len(t, data.Slices.Memory.Drive.Drives, 1)
	assert.Equal(t, "100M", data.Slices.Memory.Drive.Drives[0].DiskSize)

	require.NotNil(t, data.Slices.Memory.Comment)
	assert.Equal(t, "42", data.Slices.Memory.Comment.Target)
	assert.Equal(t, "notes", data.Slices.Memory.Comment.MemoryID)

	require.NotNil(t, data.Slices.Memory.Repo)
	require.Len(t, data.Slices.Memory.Repo.Memories, 1)
	assert.Equal(t, "memory/memory-slice", data.Slices.Memory.Repo.Memories[0].BranchName)

	require.NotNil(t, data.Slices.Memory.Ledger)
	require.Len(t, data.Slices.Memory.Ledger.Ledgers, 2)
	assert.Equal(t, "object", data.Slices.Memory.Ledger.Ledgers[0].Schema["type"])

	// Compatibility fields stay populated and aligned.
	assert.Equal(t, data.Slices.Memory.Cache, data.CacheMemoryConfig)
	assert.Equal(t, data.Slices.Memory.Drive, data.DriveMemoryConfig)
	require.NotNil(t, data.CommentMemoryConfig)
	assert.Equal(t, "42", data.CommentMemoryConfig.Target)
	require.NotNil(t, data.RepoMemoryConfig)
	assert.Equal(t, "memory/memory-slice", data.RepoMemoryConfig.Memories[0].BranchName)
	require.NotNil(t, data.LedgerConfig)
	assert.Equal(t, "object", data.LedgerConfig.Ledgers[0].Schema["type"])

	// Sandbox write paths were added by the adapter.
	require.True(t, data.Slices.Sandbox.Configured())
	require.NotNil(t, data.Slices.Sandbox.Agent)
	require.NotNil(t, data.Slices.Sandbox.Agent.Config)
	require.NotNil(t, data.Slices.Sandbox.Agent.Config.Filesystem)
	assert.Contains(t, data.Slices.Sandbox.Agent.Config.Filesystem.AllowWrite, "/tmp/gh-aw/cache-memory-scratch")
	assert.Contains(t, data.Slices.Sandbox.Agent.Config.Filesystem.AllowWrite, "/tmp/gh-aw/repo-memory/default")

	// Dry-run updates both slice and compatibility fields without mutating original.
	compiler.SetDryRun(true)
	dry := compiler.dryRunWorkflowData(data)
	assert.True(t, dry.Slices.Memory.Cache.Caches[0].RestoreOnly)
	assert.True(t, dry.Slices.Memory.Drive.Drives[0].RestoreOnly)
	assert.True(t, dry.CacheMemoryConfig.Caches[0].RestoreOnly)
	assert.True(t, dry.DriveMemoryConfig.Drives[0].RestoreOnly)
	assert.False(t, data.Slices.Memory.Cache.Caches[0].RestoreOnly)
	assert.False(t, data.Slices.Memory.Drive.Drives[0].RestoreOnly)
	assert.False(t, data.CacheMemoryConfig.Caches[0].RestoreOnly)
	assert.False(t, data.DriveMemoryConfig.Drives[0].RestoreOnly)
}

func TestResolveMemoryCrossFeatureChecks(t *testing.T) {
	t.Run("ledger requires checkout and contents read", func(t *testing.T) {
		dir := t.TempDir()
		workflowPath := filepath.Join(dir, "ledger-no-checkout.md")
		source := `---
on: workflow_dispatch
strict: false
engine: copilot
checkout: false
tools:
  ledger:
    type: log
---
Test ledger checkout guard.
`
		require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0600))
		compiler := NewCompiler()
		compiler.SetSkipValidation(true)
		_, err := compiler.ParseWorkflowFile(workflowPath)
		require.ErrorContains(t, err, "tools.ledger requires the workflow repository checkout and contents: read permission")
	})

	t.Run("ledger checkout check precedes missing comment-memory check", func(t *testing.T) {
		dir := t.TempDir()
		workflowPath := filepath.Join(dir, "ledger-double-fault.md")
		source := `---
on: workflow_dispatch
strict: false
engine: copilot
checkout: false
tools:
  ledger:
    storage: comment-memory
    type: map
---
Test checkout vs comment-memory error precedence.
`
		require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0600))
		compiler := NewCompiler()
		compiler.SetSkipValidation(true)
		_, err := compiler.ParseWorkflowFile(workflowPath)
		require.ErrorContains(t, err, "tools.ledger requires the workflow repository checkout and contents: read permission")
	})

	t.Run("dry-run seeds slice from compatibility fields when Slices.Memory is empty", func(t *testing.T) {
		data := &WorkflowData{
			ParsedFrontmatter: &FrontmatterConfig{},
			CacheMemoryConfig: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: "default"}}},
			DriveMemoryConfig: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{ID: "default"}}},
		}
		compiler := NewCompiler()
		compiler.SetDryRun(true)
		dry := compiler.dryRunWorkflowData(data)
		require.NotNil(t, dry.CacheMemoryConfig)
		require.NotNil(t, dry.DriveMemoryConfig)
		assert.True(t, dry.CacheMemoryConfig.Caches[0].RestoreOnly)
		assert.True(t, dry.DriveMemoryConfig.Drives[0].RestoreOnly)
		assert.True(t, dry.Slices.Memory.Cache.Caches[0].RestoreOnly)
		assert.True(t, dry.Slices.Memory.Drive.Drives[0].RestoreOnly)
		assert.False(t, data.CacheMemoryConfig.Caches[0].RestoreOnly)
		assert.False(t, data.DriveMemoryConfig.Drives[0].RestoreOnly)
	})

	t.Run("repo-memory reserved branch error preserves WorkflowValidationError", func(t *testing.T) {
		dir := t.TempDir()
		workflowPath := filepath.Join(dir, "reserved-branch.md")
		source := `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  repo-memory:
    branch-name: memory/adaptive-routing/custom
---
Test reserved branch check.
`
		require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0600))
		compiler := NewCompiler()
		compiler.SetSkipValidation(true)
		_, err := compiler.ParseWorkflowFile(workflowPath)
		require.ErrorContains(t, err, memory.RoutingHistoryBranchPrefix)
	})
}
