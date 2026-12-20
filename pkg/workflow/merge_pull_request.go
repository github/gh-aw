package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type MergePullRequestConfig = model.MergePullRequestConfig

// validateMergePullRequestPolicies checks merge filters and workflow-owned evidence requirements.
func validateMergePullRequestPolicies(config *SafeOutputsConfig, workflowName string) error {
	if err := validateSafeOutputsMergePullRequest(config); err != nil {
		return err
	}
	if config == nil || config.MergePullRequest == nil {
		return nil
	}
	cfg := config.MergePullRequest
	if err := validateMergePullRequestBaseBranches(cfg.AllowedBaseBranches); err != nil {
		return err
	}
	if policy := cfg.ProtectedFilesPolicy; policy != "" && policy != "blocked" && policy != "allowed" && !strings.HasPrefix(policy, "${{") {
		return errors.New("safe-outputs.merge-pull-request.protected-files must be 'blocked', 'allowed', or a GitHub Actions expression. Use 'blocked' to refuse protected-file changes")
	}
	for name, appID := range cfg.RequiredCheckApps {
		if !slices.Contains(cfg.RequiredChecks, name) {
			return fmt.Errorf("safe-outputs.merge-pull-request.required-check-apps contains check %q not listed in required-checks. Add the check to required-checks", name)
		}
		if appID <= 0 || appID > 9007199254740991 {
			return fmt.Errorf("safe-outputs.merge-pull-request.required-check-apps[%q] must be a positive GitHub App ID no greater than 9007199254740991", name)
		}
	}
	for field, values := range map[string][]string{
		"required-checks":    cfg.RequiredChecks,
		"required-approvers": cfg.RequiredApprovers,
	} {
		for i, value := range values {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("safe-outputs.merge-pull-request.%s[%d] cannot be empty. Expected a non-empty string value", field, i)
			}
		}
	}
	for _, login := range cfg.RequiredApprovers {
		if !parser.IsValidGitHubIdentifier(login) {
			return fmt.Errorf("safe-outputs.merge-pull-request.required-approvers contains invalid GitHub username %q. Expected a human account login without @ prefix", login)
		}
	}
	if config.CreateCheckRun != nil {
		checkName := config.CreateCheckRun.Name
		if checkName == "" {
			checkName = workflowName
		}
		switch checkName {
		case "":
			checkName = "Agent Check"
		case workflowName:
			checkName += " (Result)"
		}
		if slices.Contains(cfg.RequiredChecks, checkName) {
			return fmt.Errorf("safe-outputs.merge-pull-request.required-checks contains agent-controlled create-check-run name %q. Use an independent CI check name instead", checkName)
		}
	}
	return nil
}

func validateMergePullRequestBaseBranches(patterns []string) error {
	if len(patterns) == 0 {
		return errors.New("safe-outputs.merge-pull-request.allowed-base-branches is required and must contain at least one scoped base branch pattern. Declare owner-authorized non-consequential destinations. Example:\n  safe-outputs:\n    merge-pull-request:\n      allowed-base-branches: [\"agent-work/*\"]")
	}
	for i, pattern := range patterns {
		if strings.Trim(pattern, "*/") == "" {
			return fmt.Errorf("safe-outputs.merge-pull-request.allowed-base-branches[%d] cannot be an unrestricted wildcard. Expected a scoped base branch pattern such as \"agent-work/*\"", i)
		}
		if strings.ContainsAny(pattern, "!+?[]{}()\\") {
			return fmt.Errorf("invalid glob pattern %q in safe-outputs.merge-pull-request.allowed-base-branches[%d]: expected a static branch pattern with only * and ** glob operators. Expressions, negation, character classes, braces, extglobs, and escapes are unsupported. Use a scoped pattern such as \"agent-work/*\"", pattern, i)
		}
	}
	return validateGlobPatternList(patterns, validateRefGlob, func(i int, pattern string, messages []string) error {
		return fmt.Errorf("invalid glob pattern %q in safe-outputs.merge-pull-request.allowed-base-branches[%d]: %s. Expected a scoped base branch pattern such as \"agent-work/*\"", pattern, i, strings.Join(messages, "; "))
	})
}
