package workflow

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var literalPushRepository = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)

type unsignedPushTarget struct {
	allowWorkflows bool
}

// unsignedPRPushTargets excludes fork pushes and workflows with an explicit
// handler token, which takes precedence for shared PR checkout credentials.
func unsignedPRPushTargets(outputs *SafeOutputsConfig) map[string]unsignedPushTarget {
	if outputs == nil || !usesPatchesAndCheckouts(outputs) {
		return nil
	}
	targets := make(map[string]unsignedPushTarget)
	addTarget := func(signed *bool, target, headRepo, headToken string, allowed []string, staged, allowWorkflows bool) {
		if staged || signed == nil || *signed || headRepo != "" || headToken != "" {
			return
		}
		repositories := allowed
		if target != "*" || len(allowed) == 0 {
			repositories = append([]string{target}, allowed...)
		}
		for _, repo := range repositories {
			repo = strings.ToLower(repo)
			if literalPushRepository.MatchString(repo) || strings.ContainsAny(repo, "*?$[") {
				target := targets[repo]
				target.allowWorkflows = target.allowWorkflows || allowWorkflows
				targets[repo] = target
			}
		}
	}
	if pr := outputs.CreatePullRequests; pr != nil {
		if pr.GitHubToken != "" {
			return nil
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(outputs.Staged), pr.Staged), pr.AllowWorkflows)
	}
	if pr := outputs.PushToPullRequestBranch; pr != nil {
		if pr.GitHubToken != "" {
			return nil
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(outputs.Staged), pr.Staged), pr.AllowWorkflows)
	}
	return targets
}

// resolveUnsignedCheckoutPushes grants writes only for destinations we can tie
// to a specific checkout repository at compilation.
func (cm *CheckoutManager) resolveUnsignedCheckoutPushes(outputs *SafeOutputsConfig) (limitedDynamicScope, nestedCheckoutAuth bool) {
	targets := unsignedPRPushTargets(outputs)
	cm.unsignedPushRepositories = nil
	cm.unsignedPushWorkflows = nil
	selected := make(map[string]struct{})
	for i, entry := range cm.merged.Ordered {
		if entry.SafeOutputApp == nil || entry.Wiki {
			continue
		}
		repo := strings.ToLower(entry.Repository)
		if entry.Multi {
			if len(entry.AllowedRepos) != 1 || !literalPushRepository.MatchString(entry.AllowedRepos[0]) {
				continue
			}
			repo = strings.ToLower(entry.AllowedRepos[0])
		}
		matches, allowWorkflows := unsignedPushTargetMatches(repo, targets)
		if !matches {
			continue
		}
		if _, exists := selected[repo]; exists {
			continue
		}
		checkoutPath, knownPath := knownCheckoutPushPath(entry)
		if !knownPath || slices.ContainsFunc(cm.merged.Ordered[i+1:], func(later *resolvedCheckout) bool {
			// Default checkout is emitted before every additional checkout,
			// regardless of its position in the authored list.
			if later.IsDefault() {
				return false
			}
			laterPath, known := knownCheckoutPushPath(later)
			if !known {
				if strings.Contains(later.Path, "${{") {
					return true
				}
				laterPath = path.Clean(later.Path)
			}
			return laterPath == "." || laterPath == checkoutPath ||
				strings.HasPrefix(checkoutPath, laterPath+"/")
		}) {
			limitedDynamicScope = true
			continue
		}
		// actions/checkout shares its input token with submodule and LFS
		// operations. Do not supply a write token to either of those paths.
		if (entry.Submodules != "" && entry.Submodules != "false") || entry.LFS {
			nestedCheckoutAuth = true
			continue
		}
		if !checkoutAppIncludesPushRepository(entry.SafeOutputApp, repo) {
			limitedDynamicScope = limitedDynamicScope || entry.Multi
			continue
		}
		if cm.unsignedPushRepositories == nil {
			cm.unsignedPushRepositories = make(map[int]string)
			cm.unsignedPushWorkflows = make(map[int]bool)
		}
		cm.unsignedPushRepositories[i] = repo
		cm.unsignedPushWorkflows[i] = allowWorkflows
		selected[repo] = struct{}{}
	}
	return limitedDynamicScope, nestedCheckoutAuth
}

func checkoutAppIncludesPushRepository(app *GitHubAppConfig, repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return (app.Owner == "" || strings.EqualFold(app.Owner, owner)) &&
		(len(app.Repositories) == 0 || slices.ContainsFunc(app.Repositories, func(scope string) bool {
			return (scope == "*" && len(app.Repositories) == 1) || strings.EqualFold(scope, name)
		}))
}

func unsignedPushTargetMatches(repo string, targets map[string]unsignedPushTarget) (matches, allowWorkflows bool) {
	if !literalPushRepository.MatchString(repo) {
		return false, false
	}
	for pattern, target := range targets {
		if matched, _ := path.Match(pattern, repo); matched || pattern == "*" {
			matches = true
			allowWorkflows = allowWorkflows || target.allowWorkflows
		}
	}
	return matches, allowWorkflows
}

func (cm *CheckoutManager) unsignedPushCheckoutPath(index int) string {
	checkoutPath, _ := knownCheckoutPushPath(cm.merged.Ordered[index])
	return checkoutPath
}

func knownCheckoutPushPath(entry *resolvedCheckout) (string, bool) {
	if strings.Contains(entry.Path, "${{") {
		return "", false
	}
	checkoutPath := path.Clean(entry.Path)
	if entry.Multi {
		if len(entry.AllowedRepos) != 1 || !literalPushRepository.MatchString(entry.AllowedRepos[0]) {
			return "", false
		}
		checkoutPath = path.Join(checkoutPath, strings.ToLower(entry.AllowedRepos[0]))
	}
	return checkoutPath, true
}

func (cm *CheckoutManager) unsignedPushCheckoutPaths() []string {
	var paths []string
	for index := range cm.merged.Ordered {
		if cm.unsignedPushRepositories[index] != "" {
			paths = append(paths, cm.unsignedPushCheckoutPath(index))
		}
	}
	return paths
}

func (cm *CheckoutManager) unsignedPushCleanupSteps() []actions.Step {
	paths := cm.unsignedPushCheckoutPaths()
	if len(paths) == 0 {
		return nil
	}
	step := actions.RunStep{Run: `while IFS= read -r checkout_path; do
  config="${GITHUB_WORKSPACE}/${checkout_path}/.git/config"
  if [ -f "$config" ]; then
    bash "${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials.sh" "$config"
  fi
done <<< "$GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS"
`}
	step.Name = "Clean unsigned push checkout credentials"
	step.If = actions.Context("always()")
	step.SetEnv("GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS", actions.Literal(strings.Join(paths, "\n")))
	return []actions.Step{step}
}

func warnUnsignedCheckoutPushScope(warn func(string), limitedDynamicScope, nestedCheckoutAuth bool) {
	if limitedDynamicScope {
		warn(console.FormatWarningMessageStderr(
			"Retaining an App write credential for unsigned PR pushes requires a known, unambiguous checkout path and an App scope that includes the destination. No contents: write grant was added for unresolved or overwritten checkouts.",
		))
	}
	if nestedCheckoutAuth {
		warn(console.FormatWarningMessageStderr(
			"Unsigned PR pushes cannot use checkout.safe-outputs-github-app on a checkout that shares its credential with submodules or LFS. No contents: write grant was added; use a separate checkout with submodules and LFS disabled.",
		))
	}
}
