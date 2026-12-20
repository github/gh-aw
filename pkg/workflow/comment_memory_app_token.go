package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"
)

const (
	commentMemoryAgentAppTokenStepID      = "comment-memory-restore-app-token"
	commentMemoryActivationAppTokenStepID = "comment-memory-activation-app-token"
	commentMemoryLedgerAppTokenStepID     = "comment-memory-ledger-app-token"
)

func (c *compilation) buildCommentMemoryAppTokenMintStep(data *WorkflowData, jobName, stepID string) []string {
	comment := data.EffectiveTools().Memory.Comment
	if comment == nil || comment.GitHubApp == nil {
		return nil
	}
	fallbackRepoExpr, ownerSourceRepository := commentMemoryAppTokenRepository(data)
	return c.buildGitHubAppTokenMintStepForJob(
		jobName,
		comment.GitHubApp,
		permissions.NewIssuesWrite(),
		fallbackRepoExpr,
		ownerSourceRepository,
		"Generate GitHub App token for comment-memory",
		stepID,
	)
}

func commentMemoryAppTokenRepository(data *WorkflowData) (string, string) {
	comment := data.EffectiveTools().Memory.Comment
	if comment == nil {
		return "", ""
	}
	repository := comment.TargetRepoSlug
	if repository == "" {
		repository = inferSingleCheckoutRepositoryForGitHubAppOwner(data)
	}
	if repository == "" {
		return "", ""
	}
	if strings.Contains(repository, "${{") {
		return activationTargetRepoNameExpr, repository
	}
	_, name, ok := strings.Cut(repository, "/")
	if !ok {
		return repository, ""
	}
	return name, repository
}

func commentMemoryGitHubTokenSource(data *WorkflowData, stepID string) string {
	comment := data.EffectiveTools().Memory.Comment
	if comment == nil || comment.GitHubApp == nil {
		if comment == nil {
			return safeOutputGitHubTokenSourceForToken("")
		}
		return safeOutputGitHubTokenSourceForToken(comment.GitHubToken)
	}
	if !comment.GitHubApp.ShouldIgnoreMissingKey() {
		return `"unknown"`
	}
	fallbackSource := safeOutputGitHubTokenSourceForToken(comment.GitHubToken)
	if strings.HasPrefix(fallbackSource, "${{") {
		fallbackSource = cond.StripExpressionWrapper(fallbackSource)
	} else {
		fallbackSource = strings.Trim(fallbackSource, `"`)
		fallbackSource = "'" + fallbackSource + "'"
	}
	return wrapGitHubExpression("steps." + stepID + ".outputs.token != '' && 'unknown' || (" + fallbackSource + ")")
}

func commentMemoryGitHubToken(data *WorkflowData, stepID string) string {
	comment := data.EffectiveTools().Memory.Comment
	if comment == nil {
		return resolveSafeOutputGitHubToken("")
	}
	fallback := resolveSafeOutputGitHubToken(comment.GitHubToken)
	if comment.GitHubApp == nil {
		return fallback
	}
	token := safeoutputs.ResolveHandlerGitHubTokenWithStepID(comment.GitHubApp, stepID, fallback)
	if comment.GitHubApp.ShouldIgnoreMissingKey() {
		return combineTokenExpressions(token, fallback)
	}
	return token
}
