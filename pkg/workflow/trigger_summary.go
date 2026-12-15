package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

// TriggerSummary keeps authored policy facts separate from the effective events
// and YAML, which can change during command, webhook and dry-run lowering.
type TriggerSummary struct {
	SkipConditions        skipconditions.Config
	ActivationFeedback    activationfeedback.Config
	ActivationChecks      activationchecks.Config // Also owns check-for-updates.
	ActivationCredentials activationcredentials.Config
	ActivationHooks       activationhooks.Config
	RunGating             rungating.Resolved
	TriggerAccess         triggeraccess.Config // Also owns user-rate-limit.
	Commands              commands.Config

	YAML                  string
	Names                 []string
	dispatchInputs        map[string]triggerInput // authored inputs for command and reserved-name validation
	hasDispatchInputs     bool                    // includes compiler-generated inputs for concurrency warnings
	callInputs            map[string]triggerInput
	HasDispatchItemNumber bool
	scheduleSources       []scheduleSource

	hasOn                bool
	dispatchOnly         bool
	safeEventsOnly       bool
	workflowRun          bool
	workflowRunFilter    string
	hasPullRequest       bool
	hasPullRequestTarget bool
	pullRequestMaxStack  int
	target               pullRequestTargetPolicy
	headSHAExpression    string
	LabelNames           []string
	labelFilters         []labelFilter
	IssueStatusFilter    *IssueStatusFilterConfig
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
		Names:          TriggerNames(on),
		hasOn:          present,
		safeEventsOnly: hasOnlySafeOnMapEvents(mapping),
		LabelNames:     parseOptionalStringSliceField(mapping["labels"], "on.labels"),
		callInputs:     triggerInputs(mapping["workflow_call"]),
		dispatchInputs: triggerInputs(mapping["workflow_dispatch"]),
	}
	_, t.HasDispatchItemNumber = t.dispatchInputs["item_number"]
	t.hasDispatchInputs = len(t.dispatchInputs) > 0
	t.hasPullRequest = slices.Contains(t.Names, "pull_request")
	t.hasPullRequestTarget = slices.Contains(t.Names, "pull_request_target")
	// Only scalar and mapping forms participate in enclave dispatch-only
	// checks, the workflow_run guard, and head-SHA selection.
	if _, scalar := on.(string); scalar || mapping != nil {
		t.dispatchOnly = len(t.Names) == 1 && t.Names[0] == "workflow_dispatch"
		t.workflowRun = slices.Contains(t.Names, "workflow_run")
		switch {
		case t.workflowRun:
			t.headSHAExpression = "${{ github.event.workflow_run.head_sha }}"
		case t.hasPullRequest || t.hasPullRequestTarget:
			t.headSHAExpression = "${{ github.event.pull_request.head.sha }}"
		}
	}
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
