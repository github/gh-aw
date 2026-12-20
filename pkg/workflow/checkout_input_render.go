package workflow

import (
	"fmt"
	"strconv"
	"strings"
)

func (cm *CheckoutManager) writeDefaultCheckoutInputs(sb *strings.Builder, override *resolvedCheckout, trialMode bool, trialRepository string) bool {
	if trialMode {
		if trialRepository != "" {
			fmt.Fprintf(sb, "          repository: %s\n", trialRepository)
		}
		fmt.Fprintf(sb, "          token: %s\n", resolveGitHubToken(""))
		return true
	}
	if override == nil {
		return false
	}
	if override.Wiki {
		fmt.Fprintf(sb, "          repository: %s\n", wikiRepository(override.Repository))
	} else if override.Repository != "" {
		fmt.Fprintf(sb, "          repository: %s\n", override.Repository)
	}
	if override.Ref != "" && cm.defaultRefOverride == "" {
		writeCheckoutRef(sb, override.Ref)
	}
	if len(override.SparsePatterns) > 0 {
		// Fetch blobs up front rather than requiring authenticated lazy fetches.
		sb.WriteString("          filter: 'blob:limit=1073741824'\n")
	}
	token := resolveCheckoutTokenExpression(override, cm.merged.DefaultIndex, false)
	if token != "" {
		fmt.Fprintf(sb, "          token: %s\n", token)
	}
	writeCheckoutDepthAndSparse(sb, override, nil)
	writeCheckoutSubmodulesAndLFS(sb, override)
	return token != ""
}

func writeCheckoutRef(sb *strings.Builder, ref string) {
	fmt.Fprintf(sb, "          ref: %s\n", strconv.Quote(ref)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
}

func writeCheckoutDepthAndSparse(sb *strings.Builder, entry *resolvedCheckout, sparseConeMode *bool) {
	if entry.FetchDepth != nil {
		fmt.Fprintf(sb, "          fetch-depth: %d\n", *entry.FetchDepth)
	}
	if sparseConeMode != nil {
		fmt.Fprintf(sb, "          sparse-checkout-cone-mode: %t\n", *sparseConeMode)
	}
	if len(entry.SparsePatterns) > 0 {
		sb.WriteString("          sparse-checkout: |\n")
		for _, pattern := range entry.SparsePatterns {
			fmt.Fprintf(sb, "            %s\n", strings.TrimSpace(pattern))
		}
	}
}

func writeCheckoutSubmodulesAndLFS(sb *strings.Builder, entry *resolvedCheckout) {
	if entry.Submodules != "" {
		fmt.Fprintf(sb, "          submodules: %s\n", entry.Submodules)
	}
	if entry.LFS {
		sb.WriteString("          lfs: true\n")
	}
}
