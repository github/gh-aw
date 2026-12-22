package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func (c *compilation) buildPushLedgerChangesJob(data *WorkflowData, threatDetectionEnabled bool) (*Job, error) {
	ledgerConfig, err := encodeLedgerConfigBase64(data.EffectiveTools().Memory.Ledger)
	if err != nil {
		return nil, fmt.Errorf("failed to encode ledger persistence configuration: %w", err)
	}
	needs := []string{string(constants.AgentJobName), string(constants.ActivationJobName), "safe_outputs"}
	if IsDetectionJobEnabled(data.SafeOutputs) && threatDetectionEnabled {
		needs = append(needs, string(constants.DetectionJobName))
	}
	steps, tokens := c.prepareCommentMemoryToken(data, pushLedgerChangesJobName, commentMemoryLedgerAppTokenStepID)
	checkout := c.generateCheckoutActionsFolder(data)
	setup := c.generateSetupStepForJob(checkout, "push_ledger_changes", data, c.resolveActionReference("./actions/setup", data), SetupActionDestination, false, "", "", "")
	steps = append(steps, setup.steps...)
	if data.EffectiveTools().Memory.Ledger.HasCommentStorage() {
		lines, _ := c.generateCommentMemoryEarlyConfigLines(data)
		steps = append(steps, lines...)
	}
	env := ledgerCommentMemoryCredentialEnv(data, commentMemoryLedgerAppTokenStepID)
	env = append(env, c.ledgerPersistenceStagedEnv(data)...)
	permissions, concurrency := ledgerPersistencePolicy(data)
	prepared := ledgerSetup{setupResult: setupResult{steps: steps, requirements: setup.requirements}, tokens: tokens, env: env}
	policy := ledgerPolicy{permissions: permissions, concurrency: concurrency}
	job, origins := buildPushLedgerChangesJob(c.references().generated, prepared, ledgerConfig, policy, needs, c.formatFrameworkJobRunsOn(data))
	c.compileState.wildcardAppTokenSteps.merge(origins)
	return job, nil
}

type ledgerSetup struct {
	setupResult
	tokens appTokenOrigins
	env    []string
}

type ledgerPolicy struct {
	permissions *Permissions
	concurrency string
}

func buildPushLedgerChangesJob(refs actionrefs.References, setup ledgerSetup, ledgerConfig string, policy ledgerPolicy, needs []string, runsOn string) (*Job, appTokenOrigins) {
	steps := append(setup.steps,
		"      - name: Download validated ledger transactions\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/download-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %s\n", ledgerTransactionsArtifactName),
		fmt.Sprintf("          path: %s\n", ledgerTransactionsArtifactDir),
	)
	steps = append(steps,
		"      - name: Checkout repository\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/checkout")),
		"        with:\n",
		"          persist-credentials: false\n",
		"      - name: Reconcile and push ledger changes\n",
		"        id: push_ledger_changes\n",
		fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")),
		"        env:\n",
		"          GH_TOKEN: ${{ github.token }}\n",
		fmt.Sprintf("          GH_AW_LEDGER_TRANSACTIONS: %s\n", ledgerTransactionsArtifactPath),
		fmt.Sprintf("          GH_AW_LEDGER_TRANSACTIONS_ARTIFACT_NAME: %s\n", ledgerTransactionsArtifactName),
		fmt.Sprintf("          GH_AW_LEDGER_CONFIG_BASE64: %s\n", ledgerConfig),
	)
	steps = append(steps, setup.env...)
	steps = append(steps, "        with:\n")
	steps = append(steps,
		"          script: |\n",
		"            const { setupGlobals } = require('"+SetupActionDestination+"/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('"+SetupActionDestination+"/push_ledger_changes.cjs');\n",
		"            await main();\n",
	)

	return &Job{
		Name:        pushLedgerChangesJobName,
		RunsOn:      runsOn,
		If:          "always() && needs.safe_outputs.result == 'success'",
		Permissions: policy.permissions,
		Concurrency: policy.concurrency,
		Needs:       needs,
		steps:       jobsteps.LegacyText(steps, nil),
		setup:       setup.requirements,
	}, setup.tokens
}

func ledgerCommentMemoryCredentialEnv(data *WorkflowData, stepID string) []string {
	if !data.EffectiveTools().Memory.Ledger.HasCommentStorage() {
		return nil
	}
	return []string{
		fmt.Sprintf("          GH_AW_COMMENT_MEMORY_TOKEN: %s\n", commentMemoryGitHubToken(data, stepID)),
		fmt.Sprintf("          GH_AW_COMMENT_MEMORY_TOKEN_SOURCE: %s\n", commentMemoryGitHubTokenSource(data, stepID)),
	}
}

func (c *compilation) ledgerPersistenceStagedEnv(data *WorkflowData) []string {
	if !data.EffectiveTools().Memory.Ledger.HasCommentStorage() {
		return nil
	}
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	if value := resolveSafeOutputsStagedValue(c.settings.trialMode, staged); value != nil {
		return []string{fmt.Sprintf("          GH_AW_SAFE_OUTPUTS_STAGED: %q\n", *value)}
	}
	return nil
}

func ledgerPersistencePolicy(data *WorkflowData) (*Permissions, string) {
	permissions := tokenperms.NewContentsWrite()
	concurrency := ""
	if data.EffectiveTools().Memory.Ledger.HasCommentStorage() {
		permissions.Set(PermissionContents, PermissionRead)
		permissions.Set(PermissionIssues, PermissionWrite)
		permissions.Set(PermissionPullRequests, PermissionWrite)
		for _, ledger := range data.EffectiveTools().Memory.Ledger.Ledgers {
			if ledger.Storage != "comment-memory" {
				permissions.Set(PermissionContents, PermissionWrite)
				break
			}
		}
		target := data.EffectiveTools().Memory.Comment.Target
		targetExpression := "(github.event.issue != null && github.event.issue.number) || (github.event.pull_request != null && github.event.pull_request.number)"
		if target != "" && target != "triggering" && target != "*" {
			targetExpression = "'" + strings.ReplaceAll(target, "'", "''") + "'"
		}
		repoExpression := "github.repository"
		if repo := data.EffectiveTools().Memory.Comment.TargetRepoSlug; repo != "" {
			repoExpression = "'" + strings.ReplaceAll(strings.ToLower(repo), "'", "''") + "'"
		}
		concurrency = fmt.Sprintf("concurrency:\n      group: ${{ format('gh-aw-comment-ledger-{0}-{1}', %s, %s) }}\n      cancel-in-progress: false", repoExpression, targetExpression)
		if isGroupConcurrencyQueueEnabled(data) {
			concurrency += "\n      queue: max"
		}
	}
	return permissions, concurrency
}
