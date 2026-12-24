package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

func (cm *CheckoutManager) writeDefaultCheckoutInputs(step *actions.ActionStep, override *resolvedCheckout, trialMode bool, trialRepository string) bool {
	if trialMode {
		if trialRepository != "" {
			step.SetWith("repository", actions.Literal(trialRepository))
		}
		step.SetWith("token", actions.Literal(resolveGitHubToken("")))
		return true
	}
	if override == nil {
		return false
	}
	if repo := override.RepositoryName(); repo != "" {
		step.SetWith("repository", actions.Literal(repo))
	}
	if override.Ref != "" && cm.defaultRefOverride == "" {
		step.SetWith("ref", actions.Literal(override.Ref))
	}
	if len(override.SparsePatterns) > 0 {
		// Fetch blobs up front rather than requiring authenticated lazy fetches.
		step.SetWith("filter", actions.Literal("blob:limit=1073741824"))
	}
	token := resolveCheckoutTokenExpression(override, cm.merged.DefaultIndex, false)
	if token != "" {
		step.SetWith("token", actions.Literal(token))
	}
	writeCheckoutDepthAndSparse(step, override, nil)
	writeCheckoutSubmodulesAndLFS(step, override)
	return token != ""
}

func writeCheckoutDepthAndSparse(step *actions.ActionStep, entry *resolvedCheckout, sparseConeMode *bool) {
	if entry.FetchDepth != nil {
		step.SetWith("fetch-depth", actions.Number(*entry.FetchDepth))
	}
	if sparseConeMode != nil {
		step.SetWith("sparse-checkout-cone-mode", actions.Boolean(*sparseConeMode))
	}
	if len(entry.SparsePatterns) > 0 {
		var sparse strings.Builder
		for _, pattern := range entry.SparsePatterns {
			fmt.Fprintln(&sparse, strings.TrimSpace(pattern))
		}
		step.SetWith("sparse-checkout", actions.Literal(sparse.String()))
	}
}

func writeCheckoutSubmodulesAndLFS(step *actions.ActionStep, entry *resolvedCheckout) {
	if entry.Submodules != "" {
		step.SetWith("submodules", actions.Literal(entry.Submodules))
	}
	if entry.LFS {
		step.SetWith("lfs", actions.Boolean(true))
	}
}
