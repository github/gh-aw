package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type dailyAICLedger struct {
	downloads jobsteps.Slot
	steps     []string
	writer    string
	tokens    appTokenOrigins
}

type usageArtifacts struct {
	prefix           string
	detection, evals bool
}

func prepareDailyAICLedger(refs jobActionRefs, entry RepoMemoryEntry, workflowID string, limit *string, artifacts usageArtifacts) dailyAICLedger {
	var steps []string
	var tokens appTokenOrigins
	prefix := artifacts.prefix
	inputs := buildAgentOutputDownloadSteps(prefix, refs.StrictPin)
	if artifacts.detection {
		inputs = append(inputs, buildDetectionArtifactDownloadSteps(prefix, refs.StrictPin)...)
	}
	inputs = append(inputs, buildUsageArtifactInputDownloadSteps(prefix, artifacts.evals, "", refs.StrictPin)...)
	downloads := generatedAt(0, inputs...)
	ledgerDir := dailyAICRepoMemoryDir(entry)
	hydrationDir := dailyAICLedgerHydrationDir(entry)
	if entry.GitHubAppForRead() != nil {
		mint, origins := repoMemoryMint(entry, PermissionRead, pushRepoMemoryJobName, refs.federatedPin, "always()")
		tokens = origins
		downloads.Steps = append(downloads.Steps, mint...)
	}
	steps = append(steps, buildDailyAICRepoMemoryHydrationSteps(entry, ledgerDir, hydrationDir)...)
	steps = append(steps, buildDailyAICRepoMemoryAppendStep(refs.References, workflowID, limit, ledgerDir))
	return dailyAICLedger{downloads: downloads, steps: steps, writer: entry.ID, tokens: tokens}
}

func buildDailyAICRepoMemoryHydrationSteps(entry RepoMemoryEntry, ledgerDir, hydrationDir string) []string {
	token := "${{ github.token }}"
	if entry.GitHubAppForRead() != nil {
		token = repoMemoryAppToken(entry, PermissionRead)
	}
	condition := "always()"
	if targetCondition := repoMemoryAppTargetCondition(entry, PermissionRead); targetCondition != "" {
		condition = combineGitHubIfExpressions(condition, targetCondition)
	}
	return []string{
		"      - name: Collect daily AIC repo-memory usage files\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        run: bash \"%s/collect_usage_artifact_files.sh\"\n", SetupActionDestinationShell),
		"      - name: Clone daily AIC repo-memory ledger for hydration\n",
		fmt.Sprintf("        if: %s\n", condition),
		"        continue-on-error: true\n",
		"        env:\n",
		fmt.Sprintf("          GH_TOKEN: %s\n", token),
		"          GITHUB_SERVER_URL: ${{ github.server_url }}\n",
		fmt.Sprintf("          BRANCH_NAME: %s\n", entry.BranchName),
		fmt.Sprintf("          TARGET_REPO: %s\n", dailyAICRepoMemoryTargetRepo(entry)),
		fmt.Sprintf("          MEMORY_DIR: %s\n", hydrationDir),
		"          CREATE_ORPHAN: false\n",
		fmt.Sprintf("        run: bash \"%s/clone_repo_memory_branch.sh\"\n", SetupActionDestinationShell),
		"      - name: Reset untrusted daily AIC repo-memory ledger artifact\n",
		"        id: daily-aic-repo-memory-reset\n",
		"        if: always()\n",
		"        env:\n",
		fmt.Sprintf("          GH_AW_DAILY_AIC_REPO_MEMORY_DIR: %s\n", ledgerDir),
		"        run: rm -rf \"$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger\"\n",
		"      - name: Hydrate daily AIC repo-memory ledger from trusted branch\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		"        env:\n",
		fmt.Sprintf("          GH_AW_DAILY_AIC_REPO_MEMORY_DIR: %s\n", ledgerDir),
		fmt.Sprintf("          GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR: %s\n", hydrationDir),
		"        run: |\n" +
			"          mkdir -p \"$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger\"\n" +
			"          if [ -d \"$GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR/daily-aic-ledger\" ]; then\n" +
			"            cp -a \"$GH_AW_DAILY_AIC_LEDGER_SOURCE_DIR/daily-aic-ledger/.\" \"$GH_AW_DAILY_AIC_REPO_MEMORY_DIR/daily-aic-ledger/\"\n" +
			"          fi\n",
	}
}

func buildDailyAICRepoMemoryAppendStep(refs actionrefs.References, workflowID string, limit *string, ledgerDir string) string {
	var builder strings.Builder
	builder.WriteString("      - name: Append daily AIC repo-memory ledger\n")
	builder.WriteString("        if: always()\n")
	builder.WriteString("        continue-on-error: true\n")
	fmt.Fprintf(&builder, "        uses: %s\n", refs.Pin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	builder.WriteString("        env:\n")
	for _, line := range buildTemplatableIntEnvVar(maxDailyAICreditsEnvVar, limit) {
		builder.WriteString(line)
	}
	fmt.Fprintf(&builder, "          GH_AW_WORKFLOW_ID: %q\n", workflowID)              //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&builder, "          GH_AW_DAILY_AIC_REPO_MEMORY_DIR: %s\n", ledgerDir) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	builder.WriteString("          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	builder.WriteString("        with:\n")
	builder.WriteString("          script: |\n")
	builder.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	builder.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	builder.WriteString("            const { appendCurrentRunLedgerEntry } = require('" + SetupActionDestination + "/daily_aic_repo_memory_ledger.cjs');\n")
	builder.WriteString("            appendCurrentRunLedgerEntry();\n")
	return builder.String()
}
