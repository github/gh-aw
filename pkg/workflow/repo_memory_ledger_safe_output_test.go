package workflow

import (
	"encoding/json"

	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLedgerMutationSafeOutputConfig(t *testing.T) {
	withLedger := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "events", Ledger: &RepoMemoryLedgerConfig{}}}}
	withoutLedger := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "notes"}}}

	assert.Nil(t, buildLedgerMutationHandlerConfig(nil))
	assert.Nil(t, buildLedgerMutationHandlerConfig(withoutLedger))
	assert.Equal(t, map[string]any{"max": safeoutputs.LedgerMutationDefaultMax}, buildLedgerMutationHandlerConfig(withLedger))

	configJSON, err := generateSafeOutputsConfig(&WorkflowData{
		SafeOutputs: &SafeOutputsConfig{},
		Tools:       &ToolsConfig{Memory: memory.Config{Repo: withLedger}},
	}, nil)
	require.NoError(t, err)
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	assert.Contains(t, config, "ledger_mutation")

	configJSON, err = generateSafeOutputsConfig(&WorkflowData{
		SafeOutputs: &SafeOutputsConfig{},
		Tools:       &ToolsConfig{Memory: memory.Config{Repo: withoutLedger}},
	}, nil)
	require.NoError(t, err)
	config = map[string]any{}
	if configJSON != "" {
		require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	}
	assert.NotContains(t, config, "ledger_mutation")
}

func TestLedgerMutationHandlerManagerConfig(t *testing.T) {
	compiler := NewCompiler()
	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{},
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "events", Ledger: &RepoMemoryLedgerConfig{}}}}},
		},
	})
	require.NotEmpty(t, steps)
	assert.Contains(t, steps[0], "ledger_mutation")
}

func TestLedgerMutationValidationConfig(t *testing.T) {
	config, ok := safeoutputs.ValidationConfig["ledger_mutation"]
	require.True(t, ok)
	assert.Equal(t, safeoutputs.LedgerMutationDefaultMax, config.DefaultMax)
	assert.True(t, config.Fields["operation"].Required)
	assert.Equal(t, []string{"append"}, config.Fields["operation"].Enum)
	assert.True(t, config.Fields["record"].Required)

	configJSON, err := safeoutputs.GetValidationConfigJSONWithDataSchema([]string{"ledger_mutation"}, nil, false, nil)
	require.NoError(t, err)
	assert.Contains(t, configJSON, "ledger_mutation")
}

func TestLedgerAuditMergeStepGeneration(t *testing.T) {
	compiler := withTestJobs(&Compiler{})
	withLedger := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "events", Ledger: &RepoMemoryLedgerConfig{}}}}

	enabled := renderedSharedSteps(ledgerAuditMergeSteps(withLedger, compiler.getCachedActionPin))
	assert.Contains(t, enabled, "Merge ledger audit entries")
	assert.Contains(t, enabled, "merge_ledger_transactions.cjs")
	assert.Contains(t, enabled, "if: always()")
	withoutLedger := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "notes"}}}
	assert.Empty(t, ledgerAuditMergeSteps(withoutLedger, compiler.getCachedActionPin))
}

func TestLedgerOnlyEnablesAuditWithoutIssueCreation(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "events", Ledger: &RepoMemoryLedgerConfig{}}}}},
		},
	}
	data.SafeOutputs = applyDefaultCreateIssue(data.SafeOutputs, data.WorkflowID, data.EffectiveTools())
	require.NotNil(t, data.SafeOutputs)
	assert.Nil(t, data.SafeOutputs.CreateIssues)
	assert.NotNil(t, data.SafeOutputs.NoOp)
	assert.True(t, HasSafeOutputsEnabled(data.SafeOutputs))
	assert.NotNil(t, data.SafeOutputs.ThreatDetection)
	config, err := generateSafeOutputsConfigIfEnabled(data, nil)
	require.NoError(t, err)
	assert.Contains(t, config, "ledger_mutation")
}
