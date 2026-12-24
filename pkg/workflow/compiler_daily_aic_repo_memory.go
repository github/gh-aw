package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
)

type dailyAICLedger struct {
	steps  []actions.Step
	writer string
	tokens appTokenOrigins
}

type usageArtifacts struct {
	prefix           string
	detection, evals bool
}

func prepareDailyAICLedger(refs jobActionRefs, entry RepoMemoryEntry, workflowID string, limit *string, artifacts usageArtifacts) dailyAICLedger {

	var tokens appTokenOrigins
	prefix := artifacts.prefix
	steps := buildAgentOutputDownloadSteps(prefix, refs.StrictPin)
	if artifacts.detection {
		steps = append(steps, buildDetectionArtifactDownloadSteps(prefix, refs.StrictPin)...)
	}
	steps = append(steps, buildUsageArtifactInputDownloadSteps(prefix, artifacts.evals, "", refs.StrictPin)...)

	ledgerDir := dailyAICRepoMemoryDir(entry)
	hydrationDir := dailyAICLedgerHydrationDir(entry)
	if entry.GitHubAppForRead() != nil {
		mint, origins := repoMemoryMint(entry, PermissionRead, pushRepoMemoryJobName, refs.federatedPin, "always()")
		tokens = origins
		steps = append(steps, mint...)
	}
	steps = append(steps, buildDailyAICRepoMemoryHydrationSteps(entry, ledgerDir, hydrationDir)...)
	steps = append(steps, buildDailyAICRepoMemoryAppendStep(refs.References, workflowID, limit, ledgerDir))
	return dailyAICLedger{steps: steps, writer: entry.ID, tokens: tokens}
}

func buildDailyAICRepoMemoryHydrationSteps(entry RepoMemoryEntry, ledgerDir, hydrationDir string) []actions.Step {
	always := actions.Context("always()")
	var collect actions.RunStep
	collect.Name = "Collect daily AIC repo-memory usage files"
	collect.If, collect.ContinueOnError = always, actions.Boolean(true)
	collect.Run = `bash "` + SetupActionDestinationShell + `/collect_usage_artifact_files.sh"`
	clone := dailyAICRepoMemoryCloneStep(entry, hydrationDir, "always()", false)
	clone.Name, clone.ID = "Clone daily AIC repo-memory ledger for hydration", ""
	clone.ContinueOnError = actions.Boolean(true)
	var reset actions.RunStep
	reset.Name, reset.ID = "Reset untrusted daily AIC repo-memory ledger artifact", "daily-aic-repo-memory-reset"
	reset.If = always
	reset.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_DIR", actions.Literal(ledgerDir))
	reset.Run = `rm -rf "$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger"`
	var hydrate actions.RunStep
	hydrate.Name = "Hydrate daily AIC repo-memory ledger from trusted branch"
	hydrate.If, hydrate.ContinueOnError = always, actions.Boolean(true)
	hydrate.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_DIR", actions.Literal(ledgerDir))
	hydrate.SetEnv("GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR", actions.Literal(hydrationDir))
	hydrate.Run = `mkdir -p "$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger"
if [ -d "$GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR/daily-aic-ledger" ]; then
  cp -a "$GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR/daily-aic-ledger/." "$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger/"
fi
`
	return []actions.Step{collect, clone, reset, hydrate}
}

func buildDailyAICRepoMemoryAppendStep(refs actionrefs.References, workflowID string, limit *string, ledgerDir string) actions.ActionStep {
	script := workflowyaml.GitHubScriptSetupBody(false) + "const { appendCurrentRunLedgerEntry } = require('" + SetupActionDestination + "/daily_aic_repo_memory_ledger.cjs');\nappendCurrentRunLedgerEntry();\n"
	step := actions.GitHubScript(refs.Pin("actions/github-script"), workflowyaml.RunnerTempScript(script))
	step.Name = "Append daily AIC repo-memory ledger"
	step.If, step.ContinueOnError = actions.Context("always()"), actions.Boolean(true)
	if limit != nil {
		step.SetEnv(maxDailyAICreditsEnvVar, actions.Literal(*limit))
	}
	step.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal(workflowID))
	step.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_DIR", actions.Literal(ledgerDir))
	step.SetEnv("GH_AW_RUN_URL", actions.Literal(dailyAICRunURL))
	return step
}
