package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var pushToPullRequestBranchLog = logger.New("workflow:push_to_pull_request_branch")

type PushToPullRequestBranchConfig = model.PushToPullRequestBranchConfig

// buildCheckoutRepository generates a checkout step with optional target repository and custom token
// Parameters:
//   - steps: existing steps to append to
//   - c: compiler instance for trialMode checks
//   - targetRepoSlug: optional target repository (e.g., "org/repo") for cross-repo operations
//     If empty, checks out the source repository (github.repository)
//     If set, checks out the specified target repository
//   - customToken: optional custom GitHub token for authentication
//     If empty, uses default GH_AW_GITHUB_TOKEN || GITHUB_TOKEN fallback
func buildCheckoutRepository(steps []string, c *compilation, targetRepoSlug string, customToken string) []string {
	pushToPullRequestBranchLog.Printf("Building checkout repository step: targetRepo=%s, trialMode=%t", targetRepoSlug, c.trialMode)

	steps = append(steps, "      - name: Checkout repository\n")
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/checkout")))
	steps = append(steps, "        with:\n")

	// Determine which repository to check out
	// Priority: targetRepoSlug > trialLogicalRepoSlug > default (source repo)
	effectiveTargetRepo := targetRepoSlug
	if c.trialMode && c.trialLogicalRepoSlug != "" {
		effectiveTargetRepo = c.trialLogicalRepoSlug
		pushToPullRequestBranchLog.Printf("Trial mode: using logical repo slug: %s", effectiveTargetRepo)
	}

	// Set repository parameter if we're checking out a different repo
	if effectiveTargetRepo != "" {
		pushToPullRequestBranchLog.Printf("Checking out non-default repository: %s", effectiveTargetRepo)
		steps = append(steps, fmt.Sprintf("          repository: %s\n", effectiveTargetRepo))
	}

	steps = append(steps, "          persist-credentials: false\n")
	steps = append(steps, "          fetch-depth: 0\n")

	// Add token for trial mode or when checking out a different repository
	if c.trialMode || targetRepoSlug != "" {
		// Use custom token if provided, otherwise use default fallback
		token := customToken
		if token == "" {
			token = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
		}
		pushToPullRequestBranchLog.Printf("Adding authentication token to checkout step (customToken=%t)", customToken != "")
		steps = append(steps, fmt.Sprintf("          token: %s\n", token))
	}

	return steps
}
