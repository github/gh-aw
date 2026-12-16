package workflow

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
)

var literalPushRepository = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)

// unsignedPRPushTargets excludes fork pushes and workflows with an explicit
// handler token, which takes precedence for shared PR checkout credentials.
func unsignedPRPushTargets(outputs *SafeOutputsConfig) (map[string]bool, bool) {
	if outputs == nil || !usesPatchesAndCheckouts(outputs) {
		return nil, false
	}
	targets := make(map[string]bool)
	runtimeTargets := false
	addTarget := func(signed *bool, target, headRepo, headToken string, allowed []string, staged bool) {
		if staged || signed == nil || *signed || headRepo != "" || headToken != "" {
			return
		}
		for _, repo := range append([]string{target}, allowed...) {
			if literalPushRepository.MatchString(repo) {
				targets[strings.ToLower(repo)] = true
			} else if strings.ContainsAny(repo, "*$") {
				runtimeTargets = true
			}
		}
	}
	if pr := outputs.CreatePullRequests; pr != nil {
		if pr.GitHubToken != "" {
			return nil, false
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, isHandlerStaged(templatableBoolIsTrue(outputs.Staged), pr.Staged))
	}
	if pr := outputs.PushToPullRequestBranch; pr != nil {
		if pr.GitHubToken != "" {
			return nil, false
		}
		addTarget(pr.SignedCommits, pr.TargetRepoSlug, pr.HeadRepoSlug, pr.HeadGitHubToken, pr.AllowedRepos, isHandlerStaged(templatableBoolIsTrue(outputs.Staged), pr.Staged))
	}
	return targets, runtimeTargets
}

// resolveUnsignedCheckoutPushes grants writes only for destinations we can tie
// to a specific checkout repository at compilation.
func (cm *CheckoutManager) resolveUnsignedCheckoutPushes(outputs *SafeOutputsConfig) (limitedDynamicScope, nestedCheckoutAuth bool) {
	targets, runtimeTargets := unsignedPRPushTargets(outputs)
	for i, entry := range cm.ordered {
		if entry.safeOutputApp == nil || entry.key.wiki {
			continue
		}
		repo := strings.ToLower(entry.key.repository)
		if entry.key.multi {
			if len(entry.allowedRepos) != 1 || !literalPushRepository.MatchString(entry.allowedRepos[0]) {
				limitedDynamicScope = limitedDynamicScope || runtimeTargets || dynamicCheckoutMayContainTarget(entry.allowedRepos, targets)
				continue
			}
			repo = strings.ToLower(entry.allowedRepos[0])
			limitedDynamicScope = limitedDynamicScope || (runtimeTargets && !targets[repo])
		}
		if !targets[repo] {
			continue
		}
		// actions/checkout shares its input token with submodule and LFS
		// operations. Do not supply a write token to either of those paths.
		if (entry.submodules != "" && entry.submodules != "false") || entry.lfs {
			nestedCheckoutAuth = true
			continue
		}
		owner, name, _ := strings.Cut(repo, "/")
		app := entry.safeOutputApp
		if (app.Owner != "" && !strings.EqualFold(app.Owner, owner)) ||
			(len(app.Repositories) != 0 && !slices.ContainsFunc(app.Repositories, func(scope string) bool {
				return (scope == "*" && len(app.Repositories) == 1) || strings.EqualFold(scope, name)
			})) {
			limitedDynamicScope = limitedDynamicScope || entry.key.multi
			continue
		}
		if cm.unsignedPushRepositories == nil {
			cm.unsignedPushRepositories = make(map[int]string)
		}
		cm.unsignedPushRepositories[i] = repo
	}
	return limitedDynamicScope, nestedCheckoutAuth
}

func dynamicCheckoutMayContainTarget(allowed []string, targets map[string]bool) bool {
	for _, value := range allowed {
		if strings.Contains(value, "${{") && len(targets) > 0 {
			return true
		}
		for _, pattern := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\r' || r == '\n' }) {
			for target := range targets {
				if matched, _ := path.Match(strings.ToLower(strings.TrimSpace(pattern)), target); matched {
					return true
				}
			}
		}
	}
	return false
}

func (cm *CheckoutManager) usesScopedPushToken(token string) bool {
	for i := range cm.unsignedPushRepositories {
		if strings.Contains(token, fmt.Sprintf("steps.checkout-safe-output-app-token-%d.outputs.token", i)) {
			return true
		}
	}
	return false
}

func (c *Compiler) warnUnsignedCheckoutPushScope(limitedDynamicScope, nestedCheckoutAuth bool) {
	if limitedDynamicScope {
		c.emitCountedWarning(console.FormatWarningMessageStderr(
			"Unsigned PR pushes cannot use checkout.safe-outputs-github-app for a runtime checkout unless checkout.allowed-repos identifies only the push repository and the App scope includes it. No contents: write grant was added to the runtime checkout token.",
		))
	}
	if nestedCheckoutAuth {
		c.emitCountedWarning(console.FormatWarningMessageStderr(
			"Unsigned PR pushes cannot use checkout.safe-outputs-github-app on a checkout that shares its credential with submodules or LFS. No contents: write grant was added; use a separate checkout with submodules and LFS disabled.",
		))
	}
}
