package workflow

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var filtersLog = logger.New("workflow:filters")

// applyPullRequestDraftFilter applies draft filter conditions for pull_request triggers
func (c *Compiler) applyPullRequestDraftFilter(data *WorkflowData, onMap map[string]any) {
	filtersLog.Print("Applying pull request draft filter")

	if onMap == nil {
		return
	}

	// Check if there's a pull_request section
	prValue, hasPR := onMap["pull_request"]
	if !hasPR {
		return
	}

	// Check if pull_request is an object with draft settings
	prMap, isPRMap := prValue.(map[string]any)
	if !isPRMap {
		return
	}

	// Check if draft is specified
	draftValue, hasDraft := prMap["draft"]
	if !hasDraft {
		return
	}

	// Check if draft is a boolean
	draftBool, isDraftBool := draftValue.(bool)
	if !isDraftBool {
		// If draft is not a boolean, don't add filter
		return
	}

	filtersLog.Printf("Found draft filter configuration: draft=%v", draftBool)

	// Generate conditional logic based on draft value using expression nodes
	var draftCondition conditions.ConditionNode
	if draftBool {
		// draft: true - include only draft PRs
		// The condition should be true for non-pull_request events or for draft pull_requests
		notPullRequestEvent := BuildNotEquals(
			BuildPropertyAccess("github.event_name"),
			BuildStringLiteral("pull_request"),
		)
		isDraftPR := BuildEquals(
			BuildPropertyAccess("github.event.pull_request.draft"),
			BuildBooleanLiteral(true),
		)
		draftCondition = &conditions.OrNode{
			Left:  notPullRequestEvent,
			Right: isDraftPR,
		}
	} else {
		// draft: false - exclude draft PRs
		// The condition should be true for non-pull_request events or for non-draft pull_requests
		notPullRequestEvent := BuildNotEquals(
			BuildPropertyAccess("github.event_name"),
			BuildStringLiteral("pull_request"),
		)
		isNotDraftPR := BuildEquals(
			BuildPropertyAccess("github.event.pull_request.draft"),
			BuildBooleanLiteral(false),
		)
		draftCondition = &conditions.OrNode{
			Left:  notPullRequestEvent,
			Right: isNotDraftPR,
		}
	}

	// Build condition tree and render
	existingCondition := data.If
	conditionTree := BuildConditionTree(existingCondition, draftCondition.Render())
	data.If = RenderCondition(conditionTree)
}

// applyPullRequestForkFilter applies fork filter conditions for pull_request and pull_request_target triggers.
// Supports repository patterns or an explicit author-association list.
// Without an explicit forks field, configured PR events default to same-repo PRs.
func (c *Compiler) applyPullRequestForkFilter(data *WorkflowData, onMap map[string]any) {
	filtersLog.Print("Applying pull request fork filter")

	if onMap == nil {
		return
	}

	for _, eventName := range []string{"pull_request", "pull_request_target"} {
		event, exists := onMap[eventName]
		if !exists {
			continue
		}
		prMap, ok := event.(map[string]any)
		if !ok && (eventName != "pull_request_target" || event != nil) {
			continue
		}
		c.applyPullRequestEventForkFilter(data, eventName, prMap)
	}
}

func (c *Compiler) applyPullRequestEventForkFilter(data *WorkflowData, eventName string, prMap map[string]any) {
	forksValue, hasForks := prMap["forks"]

	var allowedForks []string
	var allowedAssociations []string
	if !hasForks {
		filtersLog.Print("No forks field specified - applying default fork filter (disallow all forks)")
		allowedForks = []string{}
	} else {
		filtersLog.Print("Found forks filter configuration")

		switch forks := forksValue.(type) {
		case string, []any, []string:
			allowedForks = normalizeStringOrStringSlice(forks)
		case map[string]any:
			allowedAssociations = safeoutputs.ParseStringSliceAny(forks["author-association"], filtersLog)
		default:
			return
		}
	}

	if slices.Contains(allowedForks, "*") {
		filtersLog.Print("Wildcard fork pattern detected, allowing all forks")
		return // No fork filtering needed
	}

	notPullRequestEvent := BuildNotEquals(
		BuildPropertyAccess("github.event_name"),
		BuildStringLiteral(eventName),
	)
	allowedForksCondition := BuildFromAllowedForks(allowedForks)
	if len(allowedAssociations) > 0 {
		associationsJSON, _ := json.Marshal(allowedAssociations) //nolint:jsonmarshalignoredeerror // marshaling a string slice cannot fail
		allowedForksCondition = BuildOr(
			allowedForksCondition,
			BuildFunctionCall(
				"contains",
				BuildFunctionCall("fromJSON", BuildStringLiteral(string(associationsJSON))),
				BuildPropertyAccess("github.event.pull_request.author_association"),
			),
		)
	}

	forkCondition := &conditions.OrNode{
		Left:  notPullRequestEvent,
		Right: allowedForksCondition,
	}

	existingCondition := data.If
	conditionTree := BuildConditionTree(existingCondition, forkCondition.Render())
	data.If = RenderCondition(conditionTree)
}

// applyPullRequestStackFilter applies stacked pull request protection.
// Default behavior: run only for the latest PR in a stack (max-stack = 1).
// Set on.pull_request.max-stack or on.pull_request_review.max-stack to -1 to disable this protection.
func (c *Compiler) applyPullRequestStackFilter(data *WorkflowData, frontmatter map[string]any) {
	filtersLog.Print("Applying pull request stack filter")

	onValue, hasOn := frontmatter["on"]
	if !hasOn || !hasStackFilterTrigger(onValue) {
		return
	}

	maxStack := 1
	if configuredMaxStack, ok := extractStackMaxStack(onValue); ok {
		maxStack = configuredMaxStack
	}

	if maxStack == -1 {
		filtersLog.Print("Pull request stack filter disabled via max-stack: -1")
		return
	}

	if maxStack == 1 {
		// For max-stack: 1 (the default), use a job-level if: condition with the supported
		// equality operator. This gates the entire job (shows as "skipped") for non-top PRs.
		// GitHub Actions expressions do not support arithmetic (+, -, etc.), so we use
		// position == size to check that this PR is at the top of the stack.
		stackCondition := "(github.event_name != 'pull_request' && github.event_name != 'pull_request_review') || github.event.pull_request.stack == null || github.event.pull_request.stack.position == github.event.pull_request.stack.size"

		existingCondition := data.If
		conditionTree := BuildConditionTree(existingCondition, stackCondition)
		data.If = RenderCondition(conditionTree)
	} else {
		// For max-stack: N > 1, GitHub Actions expressions do not support arithmetic
		// operators (+, -, etc.), so emission injects a PreStep that uses bash arithmetic
		// instead. Record the resolved max-stack limit on Triggers so pre-steps are
		// rendered during job building without storing generated YAML on WorkflowData.
		data.Triggers.PullRequestMaxStack = maxStack
	}
}

// generatedPreSteps builds compiler-owned pre-steps for the current workflow during
// emission so WorkflowData carries only resolved trigger settings, never generated YAML.
func generatedPreSteps(data *WorkflowData) string {
	if data == nil || data.Triggers.PullRequestMaxStack <= 1 {
		return ""
	}
	maxStack := data.Triggers.PullRequestMaxStack
	stackGateStep := fmt.Sprintf(
		"- name: \"Stack position gate (max-stack: %d)\"\n"+
			"  if: (github.event_name == 'pull_request' || github.event_name == 'pull_request_review') && github.event.pull_request.stack != null\n"+
			"  env:\n"+
			"    STACK_POSITION: ${{ github.event.pull_request.stack.position }}\n"+
			"    STACK_SIZE: ${{ github.event.pull_request.stack.size }}\n"+
			"  run: |\n"+
			"    max_stack=%d\n"+
			"    if (( STACK_POSITION + max_stack <= STACK_SIZE )); then\n"+
			"      printf '## Stack gate\\n\\nRun skipped: stack position %%s is not in the top %%s of %%s.\\n' \\\n"+
			"        \"$STACK_POSITION\" \"$max_stack\" \"$STACK_SIZE\" >> \"$GITHUB_STEP_SUMMARY\"\n"+
			"      exit 1\n"+
			"    fi\n",
		maxStack, maxStack,
	)
	return "pre-steps:\n" + stackGateStep
}

func hasStackFilterTrigger(onValue any) bool {
	switch on := onValue.(type) {
	case string:
		return on == "pull_request" || on == "pull_request_review"
	case []any:
		for _, item := range on {
			if item == "pull_request" || item == "pull_request_review" {
				return true
			}
			if eventMap, ok := item.(map[string]any); ok {
				if _, exists := eventMap["pull_request"]; exists {
					return true
				}
				if _, exists := eventMap["pull_request_review"]; exists {
					return true
				}
			}
		}
	case map[string]any:
		if _, exists := on["pull_request"]; exists {
			return true
		}
		if _, exists := on["pull_request_review"]; exists {
			return true
		}
	}
	return false
}

func extractStackMaxStack(onValue any) (int, bool) {
	switch on := onValue.(type) {
	case map[string]any:
		return extractStackMaxStackFromMap(on)
	case []any:
		for _, item := range on {
			eventMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if maxStack, ok := extractStackMaxStackFromMap(eventMap); ok {
				return maxStack, true
			}
		}
	}

	return 0, false
}

func extractStackMaxStackFromMap(onMap map[string]any) (int, bool) {
	for _, triggerName := range []string{"pull_request", "pull_request_review"} {
		triggerValue, hasTrigger := onMap[triggerName]
		if !hasTrigger {
			continue
		}
		triggerMap, ok := triggerValue.(map[string]any)
		if !ok {
			continue
		}
		maxStackValue, hasMaxStack := triggerMap["max-stack"]
		if !hasMaxStack {
			continue
		}
		switch v := maxStackValue.(type) {
		case int:
			return v, true
		case int64:
			return int(v), true
		case uint:
			return int(v), true
		case uint64:
			return int(v), true
		case float64:
			if v == float64(int(v)) {
				return int(v), true
			}
		}
	}

	return 0, false
}

type labelFilter = model.LabelFilter

func decodeLabelFilters(on map[string]any) []labelFilter {
	var filters []labelFilter
	for _, event := range []string{"issues", "pull_request", "discussion"} {
		config, _ := on[event].(map[string]any)
		if config["__gh_aw_native_label_filter__"] == true {
			continue
		}
		names := normalizeStringOrStringSlice(config["names"])
		types := safeoutputs.ParseStringSliceAny(config["types"], filtersLog)
		labeled, unlabeled := slices.Contains(types, "labeled"), slices.Contains(types, "unlabeled")
		if len(names) > 0 && (labeled || unlabeled) {
			filters = append(filters, labelFilter{Event: event, Names: names, Labeled: labeled, Unlabeled: unlabeled})
		}
	}
	return filters
}

func (c *Compiler) applyLabelFilter(data *WorkflowData) {
	var labelConditions []conditions.ConditionNode
	for _, filter := range data.Triggers.LabelFilters {
		// Build condition for this event section
		// The condition should be:
		// (event_name != 'issues' OR action != 'labeled' OR label.name in names) AND
		// (event_name != 'issues' OR action != 'unlabeled' OR label.name in names)

		// For each label name, create a condition
		var labelNameConditions []conditions.ConditionNode
		for _, labelName := range filter.Names {
			labelNameConditions = append(labelNameConditions, BuildEquals(
				BuildPropertyAccess("github.event.label.name"),
				BuildStringLiteral(labelName),
			))
		}

		// Combine label name conditions with OR
		var labelNameMatch conditions.ConditionNode
		if len(labelNameConditions) == 1 {
			labelNameMatch = labelNameConditions[0]
		} else {
			labelNameMatch = &conditions.DisjunctionNode{Terms: labelNameConditions}
		}

		// Build conditions for labeled and unlabeled
		var sectionCondition conditions.ConditionNode

		if filter.Labeled && filter.Unlabeled {
			// Both labeled and unlabeled: check for either action
			notThisEvent := BuildNotEquals(
				BuildPropertyAccess("github.event_name"),
				BuildStringLiteral(filter.Event),
			)

			notLabeledAction := BuildNotEquals(
				BuildPropertyAccess("github.event.action"),
				BuildStringLiteral("labeled"),
			)

			notUnlabeledAction := BuildNotEquals(
				BuildPropertyAccess("github.event.action"),
				BuildStringLiteral("unlabeled"),
			)

			// (event_name != 'issues') OR (action != 'labeled' AND action != 'unlabeled') OR (label.name matches)
			notLabelAction := &conditions.AndNode{Left: notLabeledAction, Right: notUnlabeledAction}
			sectionCondition = &conditions.OrNode{
				Left: notThisEvent,
				Right: &conditions.OrNode{
					Left:  notLabelAction,
					Right: labelNameMatch,
				},
			}
		} else if filter.Labeled {
			// Only labeled
			notThisEvent := BuildNotEquals(
				BuildPropertyAccess("github.event_name"),
				BuildStringLiteral(filter.Event),
			)

			notLabeledAction := BuildNotEquals(
				BuildPropertyAccess("github.event.action"),
				BuildStringLiteral("labeled"),
			)

			// (event_name != 'issues') OR (action != 'labeled') OR (label.name matches)
			sectionCondition = &conditions.OrNode{
				Left: notThisEvent,
				Right: &conditions.OrNode{
					Left:  notLabeledAction,
					Right: labelNameMatch,
				},
			}
		} else if filter.Unlabeled {
			// Only unlabeled
			notThisEvent := BuildNotEquals(
				BuildPropertyAccess("github.event_name"),
				BuildStringLiteral(filter.Event),
			)

			notUnlabeledAction := BuildNotEquals(
				BuildPropertyAccess("github.event.action"),
				BuildStringLiteral("unlabeled"),
			)

			// (event_name != 'issues') OR (action != 'unlabeled') OR (label.name matches)
			sectionCondition = &conditions.OrNode{
				Left: notThisEvent,
				Right: &conditions.OrNode{
					Left:  notUnlabeledAction,
					Right: labelNameMatch,
				},
			}
		}

		if sectionCondition != nil {
			labelConditions = append(labelConditions, sectionCondition)
		}
	}

	// If we have label conditions, combine them and apply to the workflow
	if len(labelConditions) > 0 {
		filtersLog.Printf("Applying label name filters: %d conditions found", len(labelConditions))
		var finalCondition conditions.ConditionNode
		if len(labelConditions) == 1 {
			finalCondition = labelConditions[0]
		} else {
			// Combine all conditions with AND
			finalCondition = labelConditions[0]
			for i := 1; i < len(labelConditions); i++ {
				finalCondition = &conditions.AndNode{
					Left:  finalCondition,
					Right: labelConditions[i],
				}
			}
		}

		// Build condition tree and render
		existingCondition := data.If
		conditionTree := BuildConditionTree(existingCondition, finalCondition.Render())
		data.If = RenderCondition(conditionTree)
	}
}
