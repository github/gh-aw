package workflow

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

// ContainsCheckout returns true if the given custom steps contain an actions/checkout step
func ContainsCheckout(customSteps stepList) bool {
	_, found := findFirstCheckoutStepIndex(customSteps)
	return found
}

type agentCheckouts struct {
	merged         checkout.Merged
	trialDefault   *resolvedCheckout
	defaultEmitted bool
	defaultRef     string
	rootHasGoMod   bool
}

// Generated agent checkouts use cone mode, which keeps root files. Only
// the last static checkout at the root determines which repository supplies them.
func (cm *CheckoutManager) agentCheckouts(trial bool, trialRepo string) agentCheckouts {
	selected := agentCheckouts{merged: cm.merged, defaultEmitted: !cm.skipDefaultCheckout, defaultRef: cm.defaultRefOverride}
	if selected.defaultEmitted {
		repo, ref := "", cm.defaultRefOverride
		if trial {
			repo = trialRepo
			// Trial emits its own default inputs, but detection still owns its credentials.
			selected.trialDefault = &resolvedCheckout{Target: checkout.Target{Repository: repo}, Token: resolveGitHubToken("")}
			if override := cm.GetDefaultCheckoutOverride(); override != nil {
				selected.trialDefault.DetectionToken, selected.trialDefault.DetectionApp = override.DetectionToken, override.DetectionApp
				// Trial skips ordinary checkout options but still fetches additional refs.
				if len(override.FetchRefs) > 0 {
					selected.trialDefault.FetchDepth = override.FetchDepth
				}
			}
		} else if override := cm.GetDefaultCheckoutOverride(); override != nil {
			repo = override.RepositoryName()
			if ref == "" {
				ref = override.Ref
			}
		}
		selected.rootHasGoMod = checkoutCanSupplyGoMod(repo, ref)
	}
	for _, entry := range cm.merged.Ordered {
		if !entry.IsDefault() && !entry.Multi && filepath.Clean(entry.Path) == "." {
			selected.rootHasGoMod = checkoutCanSupplyGoMod(entry.RepositoryName(), entry.Ref)
		}
	}
	return selected
}

func checkoutCanSupplyGoMod(repository, ref string) bool {
	repository = strings.Join(strings.Fields(repository), "")
	return ref == "" && (repository == "" || repository == "${{github.repository}}")
}

// customCheckoutHasRootGoMod checks the first checkout, where runtime setup is inserted.
func customCheckoutHasRootGoMod(steps stepList) bool {
	i, ok := findFirstCheckoutStepIndex(steps)
	if !ok {
		return false
	}
	step := steps[i]
	with, _ := step["with"].(map[string]any)
	input := func(key string) string {
		if with[key] == nil {
			return ""
		}
		return fmt.Sprint(with[key])
	}
	return filepath.Clean(input("path")) == "." && step["if"] == nil &&
		checkoutCanSupplyGoMod(input("repository"), input("ref")) &&
		sparseCheckoutIncludesRootGoMod(input("sparse-checkout"), input("sparse-checkout-cone-mode"))
}

func sparseCheckoutIncludesRootGoMod(patterns, coneMode string) bool {
	if coneMode == "" {
		return true
	}
	cone, err := strconv.ParseBool(coneMode)
	if err != nil {
		return false
	}
	if cone {
		return true
	}
	if strings.Contains(patterns, "${{") {
		return false
	}
	if patterns == "" {
		return true
	}
	included := false
	for pattern := range strings.SplitSeq(patterns, "\n") {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		// Git supports character classes that path.Match cannot interpret.
		if strings.Contains(pattern, "[:") || strings.Contains(pattern, "[!") {
			return false
		}
		excluded := strings.HasPrefix(pattern, "!")
		pattern = strings.TrimPrefix(strings.TrimPrefix(pattern, "!"), "/")
		for strings.HasPrefix(pattern, "**/") {
			pattern = strings.TrimPrefix(pattern, "**/")
		}
		matches, err := path.Match(pattern, "go.mod")
		if err != nil {
			return false
		}
		if matches {
			included = !excluded
		}
	}
	return included
}

func findFirstCheckoutStepIndex(steps stepList) (int, bool) {
	for i, step := range steps {
		if uses, _ := step["uses"].(string); isCheckoutActionReference(uses) {
			return i, true
		}
	}
	return 0, false
}

func findLastCheckoutStepIndex(steps stepList) (int, bool) {
	for i, step := range slices.Backward(steps) {
		if uses, _ := step["uses"].(string); isCheckoutActionReference(uses) {
			return i, true
		}
	}
	return 0, false
}

func isCheckoutActionReference(uses string) bool {
	trimmed := strings.TrimSpace(strings.Trim(uses, `"'`))
	return strings.EqualFold(trimmed, "actions/checkout") ||
		strings.HasPrefix(strings.ToLower(trimmed), "actions/checkout@")
}

// GetWorkflowIDFromPath extracts the workflow ID from a markdown file path.
// The workflow ID is the filename without the .md extension.
// Example: "/path/to/ai-moderator.md" -> "ai-moderator"
func GetWorkflowIDFromPath(markdownPath string) string {
	return strings.TrimSuffix(filepath.Base(markdownPath), ".md")
}
