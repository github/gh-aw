package workflow

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var defaultActionsAdvisoryTokenPattern = regexp.MustCompile(`(?i)(github\s*(\.\s*token\b|\[\s*['"]token['"]\s*\])|secrets\s*(\.\s*github_token\b|\[\s*['"]github_token['"]\s*\]))`)

func validateSecurityAdvisoryAuthentication(config *SafeOutputsConfig, key string, handler *BaseSafeOutputConfig) error {
	if safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(config.Staged), handler.Staged) {
		return nil
	}
	token := safeoutputs.ResolveSecurityAdvisoryGitHubToken(config, key, handler)
	if strings.TrimSpace(token) != "" && !defaultActionsAdvisoryTokenPattern.MatchString(token) {
		return nil
	}
	return fmt.Errorf("safe-outputs.%s: requires an external github-token or github-app with Repository security advisories write permission; GITHUB_TOKEN cannot perform advisory writes.\n\nExample:\n  safe-outputs:\n    %s:\n      github-token: ${{ secrets.SECURITY_ADVISORY_TOKEN }}", key, key)
}
