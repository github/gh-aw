package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/model"
)

type (
	TriggerSummary          = model.TriggerSummary
	triggerInput            = model.TriggerInput
	pullRequestTargetPolicy = model.PullRequestTargetPolicy
	checkoutPair            = model.CheckoutPair
)

// TriggerNames returns the sorted on: keys, including gh-aw options for forecast
// compatibility. Scalar shorthand contributes a single name.
func TriggerNames(on any) []string {
	names := rawOnSectionTriggerNames(on)
	slices.Sort(names)
	return names
}

func triggerMapping(on any) map[string]any {
	if name, ok := on.(string); ok {
		return map[string]any{name: nil}
	}
	mapping, _ := on.(map[string]any)
	return mapping
}

func summarizeTriggers(frontmatter map[string]any) TriggerSummary {
	on, present := frontmatter["on"]
	mapping, _ := on.(map[string]any)
	t := TriggerSummary{
		Names:          TriggerNames(on),
		HasOn:          present,
		SafeEventsOnly: hasOnlySafeOnMapEvents(mapping),
		LabelNames:     parseOptionalStringSliceField(mapping["labels"], "on.labels"),
		CallInputs:     triggerInputs(mapping["workflow_call"]),
		DispatchInputs: triggerInputs(mapping["workflow_dispatch"]),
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

func triggerInputs(event any) map[string]triggerInput {
	config, _ := event.(map[string]any)
	inputs, _ := config["inputs"].(map[string]any)
	if len(inputs) == 0 {
		return nil
	}
	result := make(map[string]triggerInput, len(inputs))
	for name, value := range inputs {
		def, _ := value.(map[string]any)
		result[name] = triggerInput{Required: def["required"] == true}
	}
	return result
}

func decodePullRequestTargetPolicy(trigger map[string]any, scalar bool) pullRequestTargetPolicy {
	policy := pullRequestTargetPolicy{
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
			policy.AllowedCheckouts = append(policy.AllowedCheckouts, checkoutPair{Repository: repo, Ref: ref})
		}
	}
	return policy
}
