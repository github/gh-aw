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
)

var compilerWorkflowHelpersLog = logger.New("workflow:compiler_workflow_helpers")

// ContainsCheckout returns true if the given custom steps contain an actions/checkout step
func ContainsCheckout(customSteps string) bool {
	_, found := findFirstCheckoutStepIndex(customSteps)
	return found
}

// customCheckoutHasRootGoMod checks the first checkout, where runtime setup is inserted.
func customCheckoutHasRootGoMod(customSteps string) bool {
	return checkoutStepsHaveRootGoMod(customSteps, true)
}

func checkoutStepsHaveRootGoMod(checkoutSteps string, firstCheckoutOnly bool) bool {
	steps := parseCheckoutSteps(checkoutSteps)
	if len(steps) == 0 {
		return false
	}
	checkouts := collectCheckoutFields(steps)
	hasRootGoMod := false
	for _, step := range checkouts {
		with, _ := step["with"].(map[string]any)
		path, _ := with["path"].(string)
		repository, _ := with["repository"].(string)
		ref, _ := with["ref"].(string)
		patterns, _ := with["sparse-checkout"].(string)
		coneMode, _ := with["sparse-checkout-cone-mode"].(string)
		condition := step["if"]
		atRoot := path == "" || filepath.Clean(path) == "."
		if atRoot || firstCheckoutOnly {
			repository = strings.Join(strings.Fields(repository), "")
			hasRootGoMod = atRoot &&
				(repository == "" || repository == "${{github.repository}}") &&
				condition == nil && ref == "" &&
				sparseCheckoutIncludesRootGoMod(patterns, coneMode)
		}
		if firstCheckoutOnly {
			break
		}
	}
	return hasRootGoMod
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
		lastIndex = checkoutCompletionBoundary(steps, i)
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

func collectCheckoutFields(steps []map[string]any) []map[string]any {
	var result []map[string]any
	for _, step := range steps {
		if uses, _ := step["uses"].(string); isCheckoutActionReference(uses) {
			result = append(result, step)
		}
		children, _ := step["parallel"].([]any)
		for _, raw := range children {
			if child, ok := raw.(map[string]any); ok {
				result = append(result, collectCheckoutFields([]map[string]any{child})...)
			}
		}
	}
	return result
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

func validateNoPersistedAgentCheckoutCredentials(steps []any) error {
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if children, ok := step["parallel"].([]any); ok {
			if err := validateNoPersistedAgentCheckoutCredentials(children); err != nil {
				return fmt.Errorf("parallel[%d]: %w", i, err)
			}
			continue
		}
		uses, _ := step["uses"].(string)
		if !isCheckoutActionReference(uses) {
			continue
		}
		with, ok := step["with"].(map[string]any)
		if !ok {
			continue
		}
		if value, exists := with["persist-credentials"]; exists && value != false {
			return fmt.Errorf("steps[%d]: strict mode requires actions/checkout with persist-credentials: false", i)
		}
	}
	return nil
}

// GetWorkflowIDFromPath extracts the workflow ID from a markdown file path.
// The workflow ID is the filename without the .md extension.
// Example: "/path/to/ai-moderator.md" -> "ai-moderator"
func GetWorkflowIDFromPath(markdownPath string) string {
	return strings.TrimSuffix(filepath.Base(markdownPath), ".md")
}
