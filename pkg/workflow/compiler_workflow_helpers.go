package workflow

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

var compilerWorkflowHelpersLog = logger.New("workflow:compiler_workflow_helpers")

// ContainsCheckout returns true if the given custom steps contain an actions/checkout step
func ContainsCheckout(customSteps string) bool {
	_, found := findFirstCheckoutStepIndex(customSteps)
	return found
}

type agentCheckouts struct {
	merged         checkout.Merged
	trialDefault   *resolvedCheckout
	defaultEmitted bool
	rootHasGoMod   bool
}

// Generated agent checkouts use cone mode, which keeps root files. Only
// the last static checkout at the root determines which repository supplies them.
func (cm *CheckoutManager) agentCheckouts(trial bool, trialRepo string) agentCheckouts {
	selected := agentCheckouts{merged: cm.merged, defaultEmitted: !cm.skipDefaultCheckout}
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
func customCheckoutHasRootGoMod(checkoutSteps string) bool {
	steps := parseCheckoutSteps(checkoutSteps)
	for i, step := range steps {
		if !stepContainsCheckout(step) {
			continue
		}
		// Concurrent checkouts cannot establish which root is present at setup.
		if _, parallel := step["parallel"]; parallel {
			return false
		}
		boundary := checkoutCompletionBoundary(steps, i)
		for _, pending := range steps[i+1 : boundary+1] {
			if stepContainsCheckout(pending) {
				return false
			}
		}
		with, _ := step["with"].(map[string]any)
		checkoutPath, _ := with["path"].(string)
		repository, _ := with["repository"].(string)
		ref, _ := with["ref"].(string)
		patterns, _ := with["sparse-checkout"].(string)
		coneMode, _ := with["sparse-checkout-cone-mode"].(string)
		if value, ok := with["sparse-checkout-cone-mode"].(bool); ok {
			coneMode = strconv.FormatBool(value)
		} else if with["sparse-checkout-cone-mode"] != nil && coneMode == "" {
			return false
		}
		return (checkoutPath == "" || filepath.Clean(checkoutPath) == ".") && step["if"] == nil &&
			checkoutCanSupplyGoMod(repository, ref) &&
			sparseCheckoutIncludesRootGoMod(patterns, coneMode)
	}
	return false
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

// findLastCheckoutStepIndex returns the zero-based index of the last
// actions/checkout step in customSteps and true, or (0, false) if none is found.
// It uses the same parsing strategy as findFirstCheckoutStepIndex.
func findLastCheckoutStepIndex(customSteps string) (int, bool) {
	if customSteps == "" {
		return 0, false
	}
	steps := parseCheckoutSteps(customSteps)
	if len(steps) == 0 {
		return 0, false
	}
	lastIndex := -1
	for i, step := range steps {
		if !stepContainsCheckout(step) {
			continue
		}
		lastIndex = max(lastIndex, checkoutCompletionBoundary(steps, i))
	}
	return lastIndex, lastIndex >= 0
}

// findFirstCheckoutStepIndex returns the zero-based index of the first
// actions/checkout step in customSteps and true, or (0, false) if none is found.
//
// It accepts both the wrapped form (with a "steps:" key) and the bare sequence
// form (a YAML list) that older call sites may produce.  If the YAML cannot be
// parsed in either form the function returns (0, false): the caller should not
// attempt checkout-step insertion when the step list is unparseable.
func findFirstCheckoutStepIndex(customSteps string) (int, bool) {
	if customSteps == "" {
		return 0, false
	}
	steps := parseCheckoutSteps(customSteps)
	for i, step := range steps {
		if stepContainsCheckout(step) {
			compilerWorkflowHelpersLog.Print("Detected actions/checkout in custom steps")
			return checkoutCompletionBoundary(steps, i), true
		}
	}
	return 0, false
}

func parseCheckoutSteps(customSteps string) []map[string]any {
	var wrapper map[string]any
	if err := yaml.Unmarshal([]byte(customSteps), &wrapper); err == nil {
		if raw, ok := wrapper["steps"].([]any); ok {
			steps := make([]map[string]any, 0, len(raw))
			for _, step := range raw {
				if fields, ok := step.(map[string]any); ok {
					steps = append(steps, fields)
				}
			}
			return steps
		}
	}
	var raw []any
	if err := yaml.Unmarshal([]byte(customSteps), &raw); err != nil {
		return nil
	}
	steps := make([]map[string]any, 0, len(raw))
	for _, step := range raw {
		if fields, ok := step.(map[string]any); ok {
			steps = append(steps, fields)
		}
	}
	return steps
}

func stepContainsCheckout(step map[string]any) bool {
	if uses, _ := step["uses"].(string); isCheckoutActionReference(uses) {
		return true
	}
	children, _ := step["parallel"].([]any)
	for _, raw := range children {
		if child, ok := raw.(map[string]any); ok && stepContainsCheckout(child) {
			return true
		}
	}
	return false
}

func hasOpaqueStepEnvironment(customSteps string) bool {
	var hasOpaque func(map[string]any) bool
	hasOpaque = func(step map[string]any) bool {
		if _, ok := step["env"].(string); ok {
			return true
		}
		children, _ := step["parallel"].([]any)
		for _, raw := range children {
			if child, ok := raw.(map[string]any); ok && hasOpaque(child) {
				return true
			}
		}
		return false
	}
	return slices.ContainsFunc(parseCheckoutSteps(customSteps), hasOpaque)
}

func checkoutCompletionBoundary(steps []map[string]any, index int) int {
	step := steps[index]
	if _, isGroup := step["parallel"]; isGroup {
		return index
	}
	if step["background"] != true {
		return index
	}
	id, _ := step["id"].(string)
	for i := index + 1; i < len(steps); i++ {
		wait := steps[i]
		if waitTargetsID(wait["wait"], id) {
			return i
		}
		if _, exists := wait["wait-all"]; exists && wait["wait-all"] != false {
			return i
		}
	}
	return index
}

func isCheckoutActionReference(uses string) bool {
	trimmed := strings.TrimSpace(strings.Trim(uses, `"'`))
	return strings.EqualFold(trimmed, "actions/checkout") ||
		strings.HasPrefix(strings.ToLower(trimmed), "actions/checkout@")
}

func validateAgentCheckoutCompletion(steps []any) error {
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if children, ok := step["parallel"].([]any); ok {
			for j, childRaw := range children {
				child, ok := childRaw.(map[string]any)
				if !ok {
					continue
				}
				if uses, _ := child["uses"].(string); isCheckoutActionReference(uses) && child["background"] == true {
					return fmt.Errorf("steps[%d].parallel[%d]: actions/checkout cannot run in the background inside a parallel group", i, j)
				}
				if err := validateAgentCheckoutCompletion([]any{child}); err != nil {
					return fmt.Errorf("steps[%d].parallel[%d]: %w", i, j, err)
				}
			}
			continue
		}
		uses, _ := step["uses"].(string)
		if !isCheckoutActionReference(uses) || step["background"] != true {
			continue
		}
		id, _ := step["id"].(string)
		if id == "" {
			return fmt.Errorf("steps[%d]: background actions/checkout requires an id and a later wait or wait-all before runtime setup", i)
		}
		completed := false
		for _, rawWait := range steps[i+1:] {
			wait, ok := rawWait.(map[string]any)
			if !ok {
				continue
			}
			if waitTargetsID(wait["wait"], id) || wait["wait-all"] == nil || wait["wait-all"] == true {
				if _, exists := wait["wait-all"]; exists || waitTargetsID(wait["wait"], id) {
					completed = true
					break
				}
			}
		}
		if !completed {
			return fmt.Errorf("steps[%d]: background actions/checkout %q must be followed by wait: %s or wait-all before runtime setup", i, id, id)
		}
	}
	return nil
}

func waitTargetsID(value any, id string) bool {
	if target, ok := value.(string); ok {
		return target == id
	}
	targets, ok := value.([]any)
	if !ok {
		return false
	}
	for _, target := range targets {
		if target == id {
			return true
		}
	}
	return false
}

// GetWorkflowIDFromPath extracts the workflow ID from a markdown file path.
// The workflow ID is the filename without the .md extension.
// Example: "/path/to/ai-moderator.md" -> "ai-moderator"
func GetWorkflowIDFromPath(markdownPath string) string {
	return strings.TrimSuffix(filepath.Base(markdownPath), ".md")
}
