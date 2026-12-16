package workflow

import (
	_ "embed"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

//go:embed prompts/checkouts_no_credentials_warning.md
var checkoutsNoCredentialsWarning string

// ParseCheckoutConfigs converts a raw frontmatter value (single map or array of maps)
// into a slice of CheckoutConfig entries via the checkout feature slice.
func ParseCheckoutConfigs(raw any) ([]*CheckoutConfig, error) {
	return checkout.DecodeEntries(raw)
}

func checkoutConfigFromMap(m map[string]any) (*CheckoutConfig, error) {
	return checkout.DecodeEntry(m)
}

// buildCheckoutsPromptContent builds markdown guidance describing configured
// Returns an empty string when no checkouts are configured.
//
// Each checkout is shown with its full absolute path using the runtime github.workspace value.
// The root checkout (path == "") is annotated as "(cwd)" since that is the working
// directory of the agent process. The generated content may include
// "${{ github.repository }}" for any checkout that does not have an explicit repository
// configured; callers must ensure these expressions are processed by an ExpressionExtractor
// so the placeholder substitution step can resolve them at runtime.
func buildCheckoutsPromptContent(checkouts []*CheckoutConfig) string { //nolint:largefunc // Checkout annotations are emitted together for consistent prompt guidance.
	if len(checkouts) == 0 {
		checkoutManagerLog.Print("buildCheckoutsPromptContent: no checkouts configured, returning empty content")
		return ""
	}
	checkoutManagerLog.Printf("Building checkouts prompt content for %d checkout(s)", len(checkouts))

	var sb strings.Builder
	sb.WriteString("- **checkouts**: The following repositories have been checked out and are available in the workspace:\n")

	for _, cfg := range checkouts {
		if cfg == nil {
			continue
		}
		if cfg.Multi {
			line := fmt.Sprintf("  - Runtime-selected repositories are checked out under `${{ github.workspace }}/%s/<owner>/<repo>`. Read `${{ runner.temp }}/gh-aw/safeoutputs/checkout-manifest.json` for their exact repository names, paths, and default branches.\n", cfg.Path)
			sb.WriteString(line)
			continue
		}

		// Build the full absolute path using the runtime workspace as root.
		// Normalize the path: strip "./" prefix; bare "." and "" both mean root.
		relPath := strings.TrimPrefix(cfg.Path, "./")
		if relPath == "." {
			relPath = ""
		}
		isRoot := relPath == ""
		absPath := "${{ github.workspace }}"
		if !isRoot {
			absPath = path.Join(absPath, relPath)
		}

		// Determine repo: use configured value or fall back to the triggering repository expression.
		// For wiki checkouts, append the ".wiki" suffix so the prompt accurately reflects what was checked out.
		repo := cfg.Repository
		if repo == "" {
			repo = "${{ github.repository }}"
		}
		if cfg.Wiki {
			if !strings.HasSuffix(repo, ".wiki") {
				repo += ".wiki"
			}
		}

		line := fmt.Sprintf("  - repo `%s` → `%s`", repo, absPath)
		if isRoot {
			line += " (cwd)"
		}
		if cfg.Wiki {
			line += " (wiki)"
		}
		if cfg.Current {
			line += " (**current** - this is the repository you are working on; use this as the target for all GitHub operations unless otherwise specified)"
		}

		// Annotate fetch-depth so the agent knows how much history is available
		if cfg.FetchDepth != nil && *cfg.FetchDepth == 0 {
			line += " [full history, all branches available as remote-tracking refs]"
		} else if cfg.FetchDepth != nil {
			line += fmt.Sprintf(" [shallow clone, fetch-depth=%d]", *cfg.FetchDepth)
		} else {
			line += " [shallow clone, fetch-depth=1 (default)]"
		}

		// Annotate additionally fetched refs
		if len(cfg.Fetch) > 0 {
			line += fmt.Sprintf(" [additional refs fetched: %s]", strings.Join(cfg.Fetch, ", "))
		}
		if strings.TrimSpace(cfg.SparseCheckout) != "" {
			line += " [sparse checkout enabled]"
		}

		sb.WriteString(line + "\n")
	}

	// General guidance about the workspace root and unavailable branches
	sb.WriteString("  - **Note**: The workspace path reported above may contain a separate shallow, credential-free checkout of the host repository. " +
		"Use the exact checkout path shown for the repository you need. Before concluding that a branch is unavailable, confirm your working directory matches that path and inspect refs there. " +
		"If the branch is not present in that checkout and is not listed as an additional fetched ref, it has NOT been checked out. For private repositories you cannot fetch it. " +
		"If the branch is required and not available, exit with an error and ask the user to add it to the " +
		"`fetch:` option of the `checkout:` configuration (e.g., `fetch: [\"refs/pulls/open/*\"]` for all open PR refs, " +
		"or `fetch: [\"main\", \"feature/my-branch\"]` for specific branches).\n")

	// Credential warning — always present for any checkout-enabled workflow.
	sb.WriteString(checkoutsNoCredentialsWarning)

	return sb.String()
}
