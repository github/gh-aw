package workflow

import "slices"

// TriggerSummary keeps authored policy facts separate from the effective events
// and YAML, which can change during command, webhook and dry-run lowering.
type TriggerSummary struct {
	YAML                  string
	Names                 []string
	dispatchInputs        map[string]triggerInput
	callInputs            map[string]triggerInput
	HasDispatchItemNumber bool
	scheduleSources       []scheduleSource

	hasOn                   bool
	dispatchOnly            bool
	safeEventsOnly          bool
	workflowRun             bool
	hasPullRequest          bool
	hasPullRequestTarget    bool
	target                  pullRequestTargetPolicy
	pullRequestTargetWarned bool
	headSHAExpression       string
	LabelNames              []string
	IssueStatusFilter       *IssueStatusFilterConfig
}

type triggerInput struct {
	required bool
}

type pullRequestTargetPolicy struct {
	supportedForks    bool
	unrestrictedForks bool
	acknowledged      bool
	allowedCheckouts  []checkoutPair
}

type checkoutPair struct {
	repository, ref string
}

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

func (t *TriggerSummary) addDispatch() {
	if !slices.Contains(t.Names, "workflow_dispatch") {
		t.Names = append(slices.Clone(t.Names), "workflow_dispatch")
		slices.Sort(t.Names)
	}
}

func summarizeTriggers(frontmatter map[string]any) TriggerSummary {
	on, present := frontmatter["on"]
	mapping, _ := on.(map[string]any)
	t := TriggerSummary{
		Names:             TriggerNames(on),
		hasOn:             present,
		dispatchOnly:      isWorkflowDispatchOnlyTrigger(on),
		safeEventsOnly:    hasOnlySafeOnMapEvents(mapping),
		headSHAExpression: headSHAExpressionForTrigger(on),
		LabelNames:        parseOptionalStringSliceField(mapping["labels"], "on.labels"),
		callInputs:        triggerInputs(mapping["workflow_call"]),
		dispatchInputs:    triggerInputs(mapping["workflow_dispatch"]),
	}
	_, t.HasDispatchItemNumber = t.dispatchInputs["item_number"]
	t.hasPullRequest, t.hasPullRequestTarget = extractPullRequestEventPresenceFromOnField(on)
	// Role gating historically inspects only maps; the workflow_run guard also
	// recognizes scalar shorthand, but not lists.
	_, t.workflowRun = mapping["workflow_run"]
	t.workflowRun = t.workflowRun || on == "workflow_run"
	if t.hasPullRequestTarget {
		trigger, _ := mapping["pull_request_target"].(map[string]any)
		t.target = decodePullRequestTargetPolicy(trigger, on == "pull_request_target")
	}
	return t
}

func (t TriggerSummary) pullRequestTargetOnly() bool {
	return t.hasPullRequestTarget && !t.hasPullRequest
}

func (t TriggerSummary) acceptsAwContext() bool {
	return slices.Contains(t.Names, "workflow_dispatch") || slices.Contains(t.Names, "workflow_call")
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
		result[name] = triggerInput{required: def["required"] == true}
	}
	return result
}

func decodePullRequestTargetPolicy(trigger map[string]any, scalar bool) pullRequestTargetPolicy {
	policy := pullRequestTargetPolicy{
		supportedForks: scalar || (trigger != nil && hasSupportedPullRequestTargetForks(trigger)),
		acknowledged:   trigger["acknowledge-risk"] == true,
	}
	switch forks := trigger["forks"].(type) {
	case string:
		policy.unrestrictedForks = forks == "*"
	case []any:
		policy.unrestrictedForks = slices.Contains(forks, any("*"))
	}
	entries, _ := trigger["allowed-checkouts"].([]any)
	for _, entry := range entries {
		pair, _ := entry.(map[string]any)
		repo, repoOK := pair["repository"].(string)
		ref, refOK := pair["ref"].(string)
		if repoOK && refOK {
			policy.allowedCheckouts = append(policy.allowedCheckouts, checkoutPair{repo, ref})
		}
	}
	return policy
}
