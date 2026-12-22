package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
)

var githubAppOwnerDerivationLog = logger.New("workflow:github_app_owner_derivation")

const (
	activationTargetRepoExpr     = "${{ needs.activation.outputs.target_repo || github.repository }}"
	activationTargetRepoNameExpr = "${{ needs.activation.outputs.target_repo_name || github.event.repository.name }}"
)

// inferSingleCheckoutRepositoryForGitHubAppOwner returns the single explicit checkout.repository
// value when the workflow targets exactly one distinct repository. It ignores the default checkout
// of the current repository and returns an empty string when multiple distinct repositories are
// configured.
func inferSingleCheckoutRepositoryForGitHubAppOwner(data *WorkflowData) string {
	if data == nil {
		return ""
	}

	merged := data.Checkout.Merge()
	var repository string
	for _, entry := range merged.Ordered {
		if entry.Repository == "" {
			continue
		}
		if repository == "" {
			githubAppOwnerDerivationLog.Printf("Using checkout.repository %q as GitHub App owner source candidate", entry.Repository)
			repository = entry.Repository
			continue
		}
		if entry.Repository != repository {
			githubAppOwnerDerivationLog.Printf("Cannot infer a single GitHub App owner source: found multiple checkout repositories (%q, %q)", repository, entry.Repository)
			return ""
		}
	}

	if repository == "" && hasWorkflowCallTrigger(data.Triggers.YAML) {
		githubAppOwnerDerivationLog.Print("No explicit checkout.repository found for workflow_call; using needs.activation.outputs.target_repo as owner source")
		return activationTargetRepoExpr
	}

	if repository == "" {
		githubAppOwnerDerivationLog.Print("No explicit checkout.repository found; GitHub App owner will fall back to github.repository_owner")
	}

	return repository
}
