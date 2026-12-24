package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// repoMemoryLedgerEnabled reports whether any repo-memory entry enables the ledger.
func repoMemoryLedgerEnabled(repoMemoryConfig *RepoMemoryConfig) bool {
	if repoMemoryConfig == nil {
		return false
	}
	for _, memory := range repoMemoryConfig.Memories {
		if memory.Ledger != nil {
			return true
		}
	}
	return false
}

// buildLedgerMutationHandlerConfig returns the log-only handler configuration for
// ledger audit entries, or nil when no repo-memory ledger is configured.
func buildLedgerMutationHandlerConfig(repoMemoryConfig *RepoMemoryConfig) map[string]any {
	if !repoMemoryLedgerEnabled(repoMemoryConfig) {
		return nil
	}
	return map[string]any{"max": safeoutputs.LedgerMutationDefaultMax}
}

// The audit log is ingested even after a failed agent run.
func ledgerAuditMergeSteps(repo *RepoMemoryConfig, pin func(string) string) []actions.Step {
	if !repoMemoryLedgerEnabled(repo) {
		return nil
	}
	step := runnerTempScriptStep(pin("actions/github-script"), workflowyaml.GitHubScriptSetupBody(false)+
		"const { main } = require('${{ runner.temp }}/gh-aw/actions/merge_ledger_transactions.cjs');\nawait main();\n")
	step.Name = "Merge ledger audit entries"
	step.If = actions.Context("always()")
	step.SetEnv("GH_AW_SAFE_OUTPUTS", actions.Literal("${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}"))
	return []actions.Step{step}
}
