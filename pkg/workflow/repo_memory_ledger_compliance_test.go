//go:build !integration

package workflow

import (
	"bytes"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
)

func TestRepoMemoryLedgerDoesNotEmitExperimentalWarning(t *testing.T) {
	tests := []struct {
		name   string
		config *RepoMemoryConfig
	}{
		{
			name: "enabled ledger",
			config: &RepoMemoryConfig{Memories: []RepoMemoryEntry{
				{ID: "events", Ledger: &RepoMemoryLedgerConfig{}},
			}},
		},
		{
			name: "ledger disabled",
			config: &RepoMemoryConfig{Memories: []RepoMemoryEntry{
				{ID: "plain"},
			}},
		},
		{name: "repo memory disabled"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			var output bytes.Buffer
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, &WorkflowData{Tools: &ToolsConfig{Memory: memory.Config{Repo: tt.config}}}, &output)

			assert.Empty(t, output.String())
			assert.Zero(t, compiler.BatchReport().WarningCount)
		})
	}
}

func TestRepoMemoryLedgerDoesNotTrackExperimentalUsageInBatchMode(t *testing.T) {
	compiler := NewFileCompiler(CompilerOptions{BatchMode: true})
	var output bytes.Buffer
	emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, &WorkflowData{
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{
				{ID: "events", Ledger: &RepoMemoryLedgerConfig{}},
			}}},
		},
	}, &output)

	assert.Empty(t, output.String())
	assert.Zero(t, compiler.BatchReport().WarningCount)
	assert.Empty(t, compiler.BatchReport().FeatureUsage)
}

func TestRepoMemoryLedgerPreservesOtherExperimentalWarnings(t *testing.T) {
	for _, mode := range []struct {
		name  string
		batch bool
	}{
		{name: "normal"},
		{name: "batch", batch: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			compiler := NewFileCompiler(CompilerOptions{BatchMode: mode.batch})
			var output bytes.Buffer
			emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, &WorkflowData{
				Tools: &ToolsConfig{
					LSP: lsp.Resolved{AgentServers: map[string]LSPServerConfig{"typescript": {}}},
					Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{
						{ID: "events", Ledger: &RepoMemoryLedgerConfig{}},
					}}},
				},
			}, &output)

			assert.Equal(t, 1, compiler.BatchReport().WarningCount)
			assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
			const warning = "Using experimental feature: lsp"
			if mode.batch {
				assert.Empty(t, output.String())
				assert.Equal(t, map[string]int{warning: 1}, compiler.BatchReport().FeatureUsage)
			} else {
				assert.Contains(t, output.String(), warning)
				assert.NotContains(t, output.String(), "ledger")
				assert.Empty(t, compiler.BatchReport().FeatureUsage)
			}
		})
	}
}
