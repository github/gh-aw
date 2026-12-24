package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func ledgerCredentials(token, source string) scriptEnv {
	return scriptEnv{{"GH_AW_COMMENT_MEMORY_TOKEN", token}, {"GH_AW_COMMENT_MEMORY_TOKEN_SOURCE", strings.Trim(source, `"`)}}
}

func ledgerScript(ref, script string, env scriptEnv) actions.ActionStep {
	step := runnerTempScriptStep(ref, workflowyaml.GitHubScriptSetupBody(false)+script+"\n")
	step.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
	for _, v := range env {
		step.SetEnv(v.key, actions.Literal(v.value))
	}
	return step
}

func ledgerPersistenceSteps(refs actionrefs.References, config string, env scriptEnv) []actions.Step {
	download := actions.ActionStep{Uses: refs.StrictPin("actions/download-artifact")}
	download.Name = "Download validated ledger transactions"
	download.SetWith("name", actions.Literal(ledgerTransactionsArtifactName))
	download.SetWith("path", actions.Literal(ledgerTransactionsArtifactDir))
	checkout := actions.ActionStep{Uses: refs.StrictPin("actions/checkout")}
	checkout.Name = "Checkout repository"
	checkout.SetWith("persist-credentials", actions.Boolean(false))
	vars := scriptEnv{
		{"GH_AW_LEDGER_TRANSACTIONS", ledgerTransactionsArtifactPath},
		{"GH_AW_LEDGER_TRANSACTIONS_ARTIFACT_NAME", ledgerTransactionsArtifactName},
		{"GH_AW_LEDGER_CONFIG_BASE64", config},
	}
	push := ledgerScript(refs.Pin("actions/github-script"), "const { main } = require('"+SetupActionDestination+"/push_ledger_changes.cjs');\nawait main();", append(vars, env...))
	push.Name = "Reconcile and push ledger changes"
	push.ID = "push_ledger_changes"
	return []actions.Step{download, checkout, push}
}

func ledgerPersistencePolicy(config *LedgerToolConfig, comment *CommentMemoryConfig, queue bool) (*Permissions, string) {
	permissions := tokenperms.NewContentsWrite()
	concurrency := ""
	if config.HasCommentStorage() {
		permissions.Set(PermissionContents, PermissionRead)
		permissions.Set(PermissionIssues, PermissionWrite)
		permissions.Set(PermissionPullRequests, PermissionWrite)
		for _, ledger := range config.Ledgers {
			if ledger.Storage != "comment-memory" {
				permissions.Set(PermissionContents, PermissionWrite)
				break
			}
		}
		target := comment.Target
		targetExpression := "(github.event.issue != null && github.event.issue.number) || (github.event.pull_request != null && github.event.pull_request.number)"
		if target != "" && target != "triggering" && target != "*" {
			targetExpression = "'" + strings.ReplaceAll(target, "'", "''") + "'"
		}
		repoExpression := "github.repository"
		if repo := comment.TargetRepoSlug; repo != "" {
			repoExpression = "'" + strings.ReplaceAll(strings.ToLower(repo), "'", "''") + "'"
		}
		concurrency = fmt.Sprintf("concurrency:\n      group: ${{ format('gh-aw-comment-ledger-{0}-{1}', %s, %s) }}\n      cancel-in-progress: false", repoExpression, targetExpression)
		if queue {
			concurrency += "\n      queue: max"
		}
	}
	return permissions, concurrency
}
