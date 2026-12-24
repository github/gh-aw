package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var checkoutPathValidationLog = logger.New("workflow:checkout_path_validation")

// deriveCrossRepoCheckoutPaths returns warnings for delivery after permission
// checks. A rejected checkout must not also suggest an automatic path.
//
// When a checkout entry targets a different repository (repository: != "") without
// an explicit path:, the compiler auto-derives one using the repository-name portion
// of the "owner/repo" slug (e.g. "githubnext/gh-aw-side-repo" → "gh-aw-side-repo").
// This mirrors what actions/checkout itself recommends when checking out multiple
// repositories simultaneously.
//
// Dynamic repository expressions (those containing "${{") are skipped: the compiler
// cannot determine the selected repositories at compile time. These entries
// require an allowlist and path prefix only when multi: true is enabled.
//
// NOTE: This pass intentionally mutates the provided CheckoutConfig entries before
// YAML generation. It also intentionally remains warning-only, even in strict mode,
// to preserve backward compatibility with existing workflows.
func deriveCrossRepoCheckoutPaths(checkoutConfigs []*CheckoutConfig, markdownPath string) []string {
	var warnings []string
	for _, cfg := range checkoutConfigs {
		if cfg == nil || cfg.Repository == "" || cfg.Path != "" || cfg.PathExplicit {
			continue
		}

		// Dynamic expression: skip — cannot determine at compile time whether it
		// targets a different repository.
		repository := strings.TrimSpace(cfg.Repository)
		if repository == "" || strings.Contains(repository, "${{") {
			continue
		}

		repository = strings.TrimRight(repository, "/")
		if repository == "" {
			continue
		}

		checkoutPathValidationLog.Printf("cross-repo checkout %q has no explicit path", cfg.Repository)
		// Static repository slug: auto-derive path from the repository-name portion.
		repoName := repository
		if slash := strings.LastIndex(repository, "/"); slash >= 0 {
			repoName = repository[slash+1:]
		}
		if repoName == "" {
			checkoutPathValidationLog.Printf("skipping auto-derivation for cross-repo checkout %q: empty repository name", cfg.Repository)
			continue
		}

		checkoutPathValidationLog.Printf("auto-deriving path %q for cross-repo checkout %q", repoName, cfg.Repository)
		cfg.Path = repoName

		msg := strings.Join([]string{
			fmt.Sprintf("checkout: repository %q has no explicit path: field.", cfg.Repository),
			fmt.Sprintf("The compiler has auto-derived path: %q from the repository name.", repoName),
			"Add an explicit path: field to silence this warning. Auto-derivation may become an error in a future release:",
			"",
			"  checkout:",
			"    - repository: " + cfg.Repository,
			"      path: " + repoName,
		}, "\n")
		warnings = append(warnings, formatCompilerMessage(markdownPath, "warning", msg))
	}
	return warnings
}
