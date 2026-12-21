package triggers

import (
	"regexp"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/goccy/go-yaml"
)

var boundedForkPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/([A-Za-z0-9_.-]+|\*)$`)

// RawNames extracts the top-level trigger key(s) from a workflow's
// "on" frontmatter value, which may be a string, a list of strings, or a mapping of
// trigger name to trigger configuration.
func RawNames(onValue any) []string {
	var names []string
	switch value := onValue.(type) {
	case string:
		names = append(names, value)
	case []any:
		for _, item := range value {
			if name, ok := item.(string); ok {
				names = append(names, name)
			}
		}
	case map[string]any:
		for name := range value {
			names = append(names, name)
		}
	}
	return names
}

// HasAny tests exact names in a decoded on: value, not their options.
func HasAny(on any, events ...string) bool {
	for _, name := range RawNames(on) {
		if slices.Contains(events, name) {
			return true
		}
	}
	return false
}

// SectionHasAny checks the current rendered events, which may differ from the
// authored summary after lowering. Callers may also supply the on: value alone.
func SectionHasAny(section string, events ...string) bool {
	var on any
	if err := yaml.Unmarshal([]byte(section), &on); err != nil {
		triggerParserLog.Debug("Failed to parse rendered on section for event lookup", "events", events)
		return false
	}
	if mapping, ok := on.(map[string]any); ok {
		if value, wrapped := mapping["on"]; wrapped {
			on = value
		}
	}
	return HasAny(on, events...)
}

// Names returns the sorted on: keys, including gh-aw options for forecast
// compatibility. Scalar shorthand contributes a single name.
func Names(on any) []string {
	names := RawNames(on)
	slices.Sort(names)
	return names
}

// Summarize captures authored trigger facts before command and webhook lowering.
func Summarize(frontmatter map[string]any) model.TriggerSummary {
	on, present := frontmatter["on"]
	mapping, _ := on.(map[string]any)
	t := model.TriggerSummary{
		Names:          Names(on),
		HasOn:          present,
		SafeEventsOnly: hasOnlySafeOnMapEvents(mapping),
		LabelNames:     labelNames(mapping["labels"]),
		CallInputs:     Inputs(mapping["workflow_call"]),
		DispatchInputs: Inputs(mapping["workflow_dispatch"]),
	}
	_, t.HasDispatchItemNumber = t.DispatchInputs["item_number"]
	t.HasDispatchInputs = len(t.DispatchInputs) > 0
	t.HasPullRequest = slices.Contains(t.Names, "pull_request")
	t.HasPullRequestTarget = slices.Contains(t.Names, "pull_request_target")
	// Only scalar and mapping forms participate in enclave dispatch-only
	// checks, the workflow_run guard, and head-SHA selection.
	if _, scalar := on.(string); scalar || mapping != nil {
		t.DispatchOnly = len(t.Names) == 1 && t.Names[0] == "workflow_dispatch"
		t.WorkflowRun = slices.Contains(t.Names, "workflow_run")
		switch {
		case t.WorkflowRun:
			t.HeadSHAExpression = "${{ github.event.workflow_run.head_sha }}"
		case t.HasPullRequest || t.HasPullRequestTarget:
			t.HeadSHAExpression = "${{ github.event.pull_request.head.sha }}"
		}
	}
	if t.HasPullRequestTarget {
		trigger, _ := mapping["pull_request_target"].(map[string]any)
		t.Target = decodePullRequestTargetPolicy(trigger, on == "pull_request_target")
	}
	return t
}

func labelNames(value any) []string {
	var labels []string
	switch v := value.(type) {
	case string:
		labels = []string{v}
	case []string:
		labels = v
	case []any:
		labels = RawNames(v)
	}
	var names []string
	for _, label := range labels {
		if label != "" {
			names = append(names, label)
		}
	}
	return names
}

// Inputs reads input requirements from a workflow_call or workflow_dispatch event.
func Inputs(event any) map[string]model.TriggerInput {
	config, _ := event.(map[string]any)
	inputs, _ := config["inputs"].(map[string]any)
	if len(inputs) == 0 {
		return nil
	}
	result := make(map[string]model.TriggerInput, len(inputs))
	for name, value := range inputs {
		def, _ := value.(map[string]any)
		result[name] = model.TriggerInput{Required: def["required"] == true}
	}
	return result
}

func decodePullRequestTargetPolicy(trigger map[string]any, scalar bool) model.PullRequestTargetPolicy {
	policy := model.PullRequestTargetPolicy{
		SupportedForks: scalar || (trigger != nil && hasSupportedPullRequestTargetForks(trigger)),
		Acknowledged:   trigger["acknowledge-risk"] == true,
	}
	switch forks := trigger["forks"].(type) {
	case string:
		policy.UnrestrictedForks = forks == "*"
	case []any:
		policy.UnrestrictedForks = slices.Contains(forks, any("*"))
	}
	entries, _ := trigger["allowed-checkouts"].([]any)
	for _, entry := range entries {
		pair, _ := entry.(map[string]any)
		repo, repoOK := pair["repository"].(string)
		ref, refOK := pair["ref"].(string)
		if repoOK && refOK {
			policy.AllowedCheckouts = append(policy.AllowedCheckouts, model.CheckoutPair{Repository: repo, Ref: ref})
		}
	}
	return policy
}

func hasSupportedPullRequestTargetForks(trigger map[string]any) bool {
	if _, hasForks := trigger["forks"]; !hasForks {
		return true
	}
	switch forks := trigger["forks"].(type) {
	case string:
		return forks == "*" || boundedForkPattern.MatchString(forks)
	case []any:
		for _, fork := range forks {
			pattern, ok := fork.(string)
			if !ok || (pattern != "*" && !boundedForkPattern.MatchString(pattern)) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func hasOnlySafeOnMapEvents(onMap map[string]any) bool {
	hasEvent := false
	for eventName := range onMap {
		if isRoleCheckConfigKey(eventName) {
			continue
		}
		if !slices.Contains(constants.SafeWorkflowEvents, eventName) {
			return false
		}
		hasEvent = true
	}
	return hasEvent
}

func isRoleCheckConfigKey(key string) bool {
	switch key {
	case "activation-context", "allow-bot-authored-trigger-comment", "bots", "command", "cooldown", "labels", "reaction", "roles", "stop-after":
		return true
	default:
		return false
	}
}
