package workflow

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
)

var literalPushRepository = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)
var checkoutRepositoryWildcard = regexp.MustCompile(`\$\{\{.*?\}\}|\$\{\{.*|\*|\?|\[[^]]*\]|\[`)

// unsignedPRPushTargets excludes fork pushes and workflows with an explicit
// handler token, which takes precedence for shared PR checkout credentials.
func unsignedPRPushTargets(outputs *SafeOutputsConfig) map[string]bool {
	if outputs == nil || !usesPatchesAndCheckouts(outputs) {
		return nil
	}
	targets := make(map[string]bool)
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
				targets[repo] = targets[repo] || allowWorkflows
			}
		}
	}
	if pr := outputs.CreatePullRequests; pr != nil {
		if pr.GitHubToken != "" {
			return nil
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, isHandlerStaged(templatableBoolIsTrue(outputs.Staged), pr.Staged), pr.AllowWorkflows)
	}
	if pr := outputs.PushToPullRequestBranch; pr != nil {
		if pr.GitHubToken != "" {
			return nil
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, isHandlerStaged(templatableBoolIsTrue(outputs.Staged), pr.Staged), pr.AllowWorkflows)
	}
	return targets
}

// resolveUnsignedCheckoutPushes grants writes only for destinations we can tie
// to a specific checkout repository at compilation.
func (cm *CheckoutManager) resolveUnsignedCheckoutPushes(outputs *SafeOutputsConfig) (limitedDynamicScope, nestedCheckoutAuth bool) {
	targets := unsignedPRPushTargets(outputs)
	cm.unsignedPushRepositories = nil
	cm.unsignedPushWorkflows = nil
	selected := make(map[string]bool)
	for i, entry := range cm.ordered {
		if entry.safeOutputApp == nil || entry.key.wiki {
			continue
		}
		repo := strings.ToLower(entry.key.repository)
		if entry.key.multi {
			if len(entry.allowedRepos) != 1 || !literalPushRepository.MatchString(entry.allowedRepos[0]) {
				limitedDynamicScope = limitedDynamicScope || dynamicCheckoutMayContainTarget(entry.allowedRepos, targets)
				continue
			}
			repo = strings.ToLower(entry.allowedRepos[0])
		}
		matches, allowWorkflows := unsignedPushTargetMatches(repo, targets)
		if !matches {
			limitedDynamicScope = limitedDynamicScope || (strings.Contains(repo, "${{") && dynamicCheckoutMayContainTarget([]string{repo}, targets))
			continue
		}
		if selected[repo] {
			continue
		}
		checkoutPath, knownPath := knownCheckoutPushPath(entry)
		if !knownPath || slices.ContainsFunc(cm.ordered[i+1:], func(later *resolvedCheckout) bool {
			// Default checkout is emitted before every additional checkout,
			// regardless of its position in the authored list.
			if later.isDefault() {
				return false
			}
			laterPath, known := knownCheckoutPushPath(later)
			if !known {
				if strings.Contains(later.key.path, "${{") {
					return true
				}
				laterPath = path.Clean(later.key.path)
			}
			return laterPath == "." || laterPath == checkoutPath ||
				strings.HasPrefix(checkoutPath, laterPath+"/")
		}) {
			limitedDynamicScope = true
			continue
		}
		// actions/checkout shares its input token with submodule and LFS
		// operations. Do not supply a write token to either of those paths.
		if (entry.submodules != "" && entry.submodules != "false") || entry.lfs {
			nestedCheckoutAuth = true
			continue
		}
		if !checkoutAppIncludesPushRepository(entry.safeOutputApp, repo) {
			limitedDynamicScope = limitedDynamicScope || entry.key.multi
			continue
		}
		if cm.unsignedPushRepositories == nil {
			cm.unsignedPushRepositories = make(map[int]string)
			cm.unsignedPushWorkflows = make(map[int]bool)
		}
		cm.unsignedPushRepositories[i] = repo
		cm.unsignedPushWorkflows[i] = allowWorkflows
		selected[repo] = true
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

func unsignedPushTargetMatches(repo string, targets map[string]bool) (matches, allowWorkflows bool) {
	if !literalPushRepository.MatchString(repo) {
		return false, false
	}
	for pattern, workflows := range targets {
		if matched, _ := path.Match(pattern, repo); matched || pattern == "*" {
			matches = true
			allowWorkflows = allowWorkflows || workflows
		}
	}
	return matches, allowWorkflows
}

func dynamicCheckoutMayContainTarget(allowed []string, targets map[string]bool) bool {
	for _, value := range allowed {
		if strings.Contains(value, "${{") && strings.ContainsAny(value, ",\r\n") && len(targets) > 0 {
			return true
		}
		for _, pattern := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\r' || r == '\n' }) {
			for target := range targets {
				pattern = strings.ToLower(strings.TrimSpace(pattern))
				if checkoutRepositoryPatternsMayOverlap(pattern, target) {
					return true
				}
			}
		}
	}
	return false
}

// Expressions and glob patterns are unknown at compile time. Only rule out an
// overlap when their literal prefixes or suffixes are incompatible.
func checkoutRepositoryPatternsMayOverlap(a, b string) bool {
	bounds := func(value string) (string, string, bool) {
		matches := checkoutRepositoryWildcard.FindAllStringIndex(value, -1)
		if len(matches) == 0 {
			return value, value, false
		}
		return value[:matches[0][0]], value[matches[len(matches)-1][1]:], true
	}
	ap, as, aw := bounds(a)
	bp, bs, bw := bounds(b)
	if !aw && !bw {
		return a == b
	}
	return (strings.HasPrefix(ap, bp) || strings.HasPrefix(bp, ap)) &&
		(strings.HasSuffix(as, bs) || strings.HasSuffix(bs, as))
}

func (cm *CheckoutManager) unsignedPushCheckoutPath(index int) string {
	checkoutPath, _ := knownCheckoutPushPath(cm.ordered[index])
	return checkoutPath
}

func knownCheckoutPushPath(entry *resolvedCheckout) (string, bool) {
	if strings.Contains(entry.key.path, "${{") {
		return "", false
	}
	checkoutPath := path.Clean(entry.key.path)
	if entry.key.multi {
		if len(entry.allowedRepos) != 1 || !literalPushRepository.MatchString(entry.allowedRepos[0]) {
			return "", false
		}
		checkoutPath = path.Join(checkoutPath, strings.ToLower(entry.allowedRepos[0]))
	}
	return checkoutPath, true
}

func (cm *CheckoutManager) unsignedPushCheckoutPaths() []string {
	var paths []string
	for index := range cm.ordered {
		if cm.unsignedPushRepositories[index] != "" {
			paths = append(paths, cm.unsignedPushCheckoutPath(index))
		}
	}
	return paths
}

func (cm *CheckoutManager) unsignedPushCleanupSteps() []string {
	paths := cm.unsignedPushCheckoutPaths()
	if len(paths) == 0 {
		return nil
	}
	return []string{
		"      - name: Clean unsigned push checkout credentials\n",
		"        if: always()\n",
		"        env:\n",
		formatYAMLEnv("          ", "GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS", strings.Join(paths, "\n")),
		"        run: |\n",
		"          while IFS= read -r checkout_path; do\n",
		"            config=\"${GITHUB_WORKSPACE}/${checkout_path}/.git/config\"\n",
		"            if [ -f \"$config\" ]; then\n",
		"              bash \"${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials.sh\" \"$config\"\n",
		"            fi\n",
		"          done <<< \"$GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS\"\n",
	}
}

func (c *compilerInputs) warnUnsignedCheckoutPushScope(limitedDynamicScope, nestedCheckoutAuth bool) {
	if limitedDynamicScope {
		c.emitCountedWarning(console.FormatWarningMessageStderr(
			"Unsigned PR pushes require a known, unambiguous checkout path and an App scope that includes the destination. Multi checkouts also require checkout.allowed-repos to identify only that repository. No contents: write grant was added for unresolved or overwritten checkouts; use a separate checkout path and a literal singleton allowlist (for example, allowed-repos: [org/repo]).",
		))
	}
	if nestedCheckoutAuth {
		c.emitCountedWarning(console.FormatWarningMessageStderr(
			"Unsigned PR pushes cannot use checkout.safe-outputs-github-app on a checkout that shares its credential with submodules or LFS. No contents: write grant was added; use a separate checkout with submodules and LFS disabled.",
		))
	}
}
