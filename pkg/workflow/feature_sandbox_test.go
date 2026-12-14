//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxSliceImportedMountsResolution(t *testing.T) {
	t.Run("unions and deduplicates imported sandbox.agent.mounts with import-first precedence", func(t *testing.T) {
		dir := t.TempDir()
		sharedDir := filepath.Join(dir, "shared")
		require.NoError(t, os.MkdirAll(sharedDir, 0o755))

		impA := filepath.Join(sharedDir, "a.md")
		require.NoError(t, os.WriteFile(impA, []byte(`---
sandbox:
  agent:
    mounts:
      - "/shared:/shared:ro"
      - "/import-a:/import-a:ro"
---
`), 0o600))

		impB := filepath.Join(sharedDir, "b.md")
		require.NoError(t, os.WriteFile(impB, []byte(`---
sandbox:
  agent:
    mounts:
      - "/import-a:/import-a:ro"
      - "/import-b:/import-b:rw"
---
`), 0o600))

		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - ./shared/a.md
  - ./shared/b.md
sandbox:
  agent:
    id: awf
    mounts:
      - "/main:/main:ro"
      - "/shared:/shared:ro"
---
Hello
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)

		expected := []string{
			"/shared:/shared:ro",
			"/import-a:/import-a:ro",
			"/import-b:/import-b:rw",
			"/main:/main:ro",
		}
		require.NotNil(t, data.Slices.Sandbox.Agent)
		assert.Equal(t, expected, data.Slices.Sandbox.Agent.Mounts)
	})

	t.Run("disabled main agent sandbox ignores imported mounts", func(t *testing.T) {
		dir := t.TempDir()
		sharedDir := filepath.Join(dir, "shared")
		require.NoError(t, os.MkdirAll(sharedDir, 0o755))

		imp := filepath.Join(sharedDir, "mounts.md")
		require.NoError(t, os.WriteFile(imp, []byte(`---
sandbox:
  agent:
    mounts:
      - "/import-a:/import-a:ro"
---
`), 0o600))

		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
features:
  dangerously-disable-sandbox-agent: true
imports:
  - ./shared/mounts.md
sandbox:
  agent: false
---
Hello
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)

		assert.True(t, data.Slices.Sandbox.AgentDisabled())
		assert.Empty(t, data.Slices.Sandbox.Agent.Mounts)
	})
	t.Run("ignores unrelated sandbox metadata in non-workflow markdown imports", func(t *testing.T) {
		dir := t.TempDir()
		docsDir := filepath.Join(dir, "docs")
		require.NoError(t, os.MkdirAll(docsDir, 0o755))

		docPath := filepath.Join(docsDir, "guide.md")
		require.NoError(t, os.WriteFile(docPath, []byte(`---
title: Guide
sandbox: true
---
Guide content.
`), 0o600))

		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - ./docs/guide.md
---
Hello
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		require.NotNil(t, data.Slices.Sandbox.Agent)
		assert.Equal(t, SandboxTypeAWF, data.Slices.Sandbox.Agent.Type)
	})

	t.Run("strict mode persists AWF agent default for legacy shorthand with imported mounts", func(t *testing.T) {
		dir := t.TempDir()
		sharedDir := filepath.Join(dir, "shared")
		require.NoError(t, os.MkdirAll(sharedDir, 0o755))

		imp := filepath.Join(sharedDir, "mounts.md")
		require.NoError(t, os.WriteFile(imp, []byte(`---
sandbox:
  agent:
    mounts:
      - "/import-a:/import-a:ro"
---
`), 0o600))

		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: true
imports:
  - ./shared/mounts.md
sandbox: awf
---
Hello
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)

		require.NotNil(t, data.Slices.Sandbox.Agent)
		assert.Equal(t, SandboxTypeAWF, data.Slices.Sandbox.Agent.Type)
		assert.Equal(t, []string{"/import-a:/import-a:ro"}, data.Slices.Sandbox.Agent.Mounts)
	})
}

func TestSandboxSliceImmutableMemoryWritePaths(t *testing.T) {
	initial := (sandbox.Config{
		Agent: &sandbox.AgentConfig{
			ID:      "awf",
			Runtime: sandbox.AgentRuntimeCloudHypervisor,
		},
	}).WithDefaults("claude")
	original := &WorkflowData{
		Slices: FeatureSlices{Sandbox: initial},
	}
	// Shallow copy simulates dry-run / derived workflow data sharing pointers.
	copied := *original

	applySandboxCacheMemoryWritePaths(&copied, &CacheMemoryConfig{
		Caches: []CacheMemoryEntry{{ID: "default"}, {ID: "session"}},
	})
	applySandboxRepoMemoryWritePaths(&copied, &RepoMemoryConfig{
		Memories: []RepoMemoryEntry{
			{ID: "notes"},
			{ID: "events", Ledger: &RepoMemoryLedgerConfig{}},
		},
	})

	expected := []string{
		sandbox.DefaultAgentWorkspaceWritePath,
		sandbox.CloudHypervisorWorkspaceWritePath,
		sandbox.CloudHypervisorAWFHomeWritePath,
		"/tmp/gh-aw/cache-memory",
		"/tmp/gh-aw/cache-memory-session",
		"/tmp/gh-aw/repo-memory/notes",
	}
	require.NotNil(t, copied.Slices.Sandbox.Agent.Config)
	require.NotNil(t, copied.Slices.Sandbox.Agent.Config.Filesystem)
	assert.Equal(t, expected, copied.Slices.Sandbox.Agent.Config.Filesystem.AllowWrite)
	// Original slice must remain unmutated.
	assert.Len(t, original.Slices.Sandbox.Agent.Config.Filesystem.AllowWrite, 3)
}

func TestSandboxSliceImmutableMCPDefaults(t *testing.T) {
	original := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			UploadAssets: &UploadAssetsConfig{},
		},
		Slices: FeatureSlices{
			Sandbox: sandbox.Config{
				MCP: &sandbox.MCPConfig{
					Version: "v1.0.0",
					Mounts:  []string{"/custom:/custom:ro"},
				},
			},
		},
	}
	// Shallow copy simulates dry-run / derived workflow data sharing pointers.
	copied := *original

	ensureDefaultMCPGatewayConfig(&copied)

	require.NotNil(t, copied.Slices.Sandbox.MCP)
	assert.Equal(t, "v1.0.0", copied.Slices.Sandbox.MCP.Version)
	assert.Equal(t, []string{"/custom:/custom:ro", safeOutputsMount}, copied.Slices.Sandbox.MCP.Mounts)
	assert.NotEmpty(t, copied.Slices.Sandbox.MCP.Container)
	assert.NotEmpty(t, copied.Slices.Sandbox.MCP.PayloadDir)

	// Original slice and its MCP mounts must remain unmutated.
	assert.Empty(t, original.Slices.Sandbox.MCP.Container)
	assert.Empty(t, original.Slices.Sandbox.MCP.PayloadDir)
	assert.Equal(t, []string{"/custom:/custom:ro"}, original.Slices.Sandbox.MCP.Mounts)
}
