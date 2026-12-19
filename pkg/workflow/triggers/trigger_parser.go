// Package triggers interprets authored workflow trigger shorthand without compiling a workflow.
package triggers

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
)

var triggerParserLog = logger.New("workflow:trigger_parser")

// ExpandSpecialShorthand handles compiler-only command and label forms before
// ordinary shorthand. A nil map and nil error mean the caller should continue.
func ExpandSpecialShorthand(input string) (map[string]any, error) {
	command, slash, err := parseSlashCommandShorthand(input)
	if err != nil {
		return nil, err
	}
	if slash {
		return expandSlashCommandShorthand(command), nil
	}
	if label, ok := strings.CutPrefix(input, "label-command "); ok {
		label = strings.TrimSpace(label)
		if label == "" {
			return nil, errors.New("label-command shorthand requires a label name after 'label-command'")
		}
		return expandLabelCommandShorthand(label), nil
	}
	entity, labels, matched, err := parseLabelTriggerShorthand(input)
	if err != nil || !matched {
		return nil, err
	}
	return expandLabelTriggerShorthand(entity, labels), nil
}

// Shorthand describes an event and the conditions required to filter it.
type Shorthand struct {
	// Event is the main GitHub Actions event type (e.g., "push", "pull_request", "issues")
	Event string

	// Types contains the activity types for the event (e.g., ["opened", "edited"])
	Types []string

	// Filters contains additional event filters (branches, paths, tags, labels, etc.)
	Filters map[string]any

	// Conditions contains job-level conditions for complex filtering
	Conditions []string

	// AdditionalEvents contains other events to include (e.g., workflow_dispatch)
	AdditionalEvents map[string]any
}

// ParseShorthand parses a human-readable trigger shorthand string
// and returns a structured intermediate representation that can be converted to YAML.
// Returns nil if the input is not a recognized trigger shorthand.
func ParseShorthand(input string) (*Shorthand, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, errors.New("trigger shorthand requires a non-empty string. Example: '/my-command'")
	}

	triggerParserLog.Printf("Parsing trigger shorthand: %s", input)

	// Validate special forms without applying the compiler's expansion rules.
	if _, _, err := parseSlashCommandShorthand(input); err != nil {
		return nil, err
	}
	if _, _, _, err := parseLabelTriggerShorthand(input); err != nil {
		return nil, err
	}

	if ir, err := parseSourceControlTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseIssueDiscussionTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseManualTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseCommentTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseReleaseRepositoryTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseSecurityTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseExternalTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	if ir, err := parseDeploymentTrigger(input); ir != nil || err != nil {
		return ir, err
	}

	// Not a recognized trigger shorthand
	return nil, nil
}

// ToYAMLMap converts a Shorthand to a map structure suitable for YAML generation
func (ir *Shorthand) ToYAMLMap() map[string]any {
	result := make(map[string]any)

	// Add the main event
	if ir.Event != "" {
		eventConfig := make(map[string]any)

		if len(ir.Types) > 0 {
			eventConfig["types"] = ir.Types
		}

		// Add filters
		maps.Copy(eventConfig, ir.Filters)

		result[ir.Event] = eventConfig
	}

	// Add additional events
	maps.Copy(result, ir.AdditionalEvents)

	return result
}

// parseSourceControlTrigger parses source control triggers
func parseSourceControlTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return nil, nil
	}

	switch tokens[0] {
	case "push":
		return parsePushTrigger(tokens)
	case "pull", "pull_request":
		// Normalize "pull" to "pull_request"
		normalizedTokens := append([]string{"pull_request"}, tokens[1:]...)
		return parsePullRequestTrigger(normalizedTokens)
	default:
		return nil, nil
	}
}

// parsePushTrigger parses push-related triggers
func parsePushTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) == 1 {
		// Simple "push" trigger - leave as simple string, don't convert
		// GitHub Actions supports simple event names as strings: on: push
		return nil, nil
	}

	if len(tokens) >= 3 && tokens[1] == "to" {
		// "push to <branch>"
		branch := strings.Join(tokens[2:], " ")
		triggerParserLog.Printf("Parsed push-to-branch trigger: branch=%s", branch)
		return &Shorthand{
			Event: "push",
			Filters: map[string]any{
				"branches": []string{branch},
			},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	if len(tokens) >= 3 && tokens[1] == "tags" {
		// "push tags <pattern>"
		pattern := strings.Join(tokens[2:], " ")
		triggerParserLog.Printf("Parsed push-tags trigger: pattern=%s", pattern)
		return &Shorthand{
			Event: "push",
			Filters: map[string]any{
				"tags": []string{pattern},
			},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	return nil, fmt.Errorf("invalid push trigger format: '%s'. Expected format: 'push to <branch>' or 'push tags <pattern>'. Example: 'push to main' or 'push tags v*'", strings.Join(tokens, " "))
}

// parsePullRequestTrigger parses pull request triggers
func parsePullRequestTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) == 1 {
		// Simple "pull_request" trigger - leave as simple string
		// GitHub Actions supports: on: pull_request
		return nil, nil
	}

	// Check for activity type: "pull_request opened", "pull_request merged", etc.
	activityType := tokens[1]

	// Map common activity types
	validTypes := map[string]struct {
	}{
		"opened":           {},
		"edited":           {},
		"closed":           {},
		"reopened":         {},
		"synchronize":      {},
		"assigned":         {},
		"unassigned":       {},
		"labeled":          {},
		"unlabeled":        {},
		"review_requested": {},
	}

	// Special case: "merged" is not a real type, it's a condition on "closed"
	if activityType == "merged" {
		triggerParserLog.Print("Parsed pull_request merged trigger (maps to closed with merge condition)")
		return &Shorthand{
			Event:      "pull_request",
			Types:      []string{"closed"},
			Conditions: []string{"github.event.pull_request.merged == true"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	if setutil.Contains(validTypes, activityType) {
		ir := &Shorthand{
			Event: "pull_request",
			Types: []string{activityType},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}

		// Check for path filter: "pull_request opened affecting <path>"
		if len(tokens) >= 4 && tokens[2] == "affecting" {
			path := strings.Join(tokens[3:], " ")
			ir.Filters = map[string]any{
				"paths": []string{path},
			}
		}

		return ir, nil
	}

	// Check for "affecting" without activity type: "pull_request affecting <path>"
	if activityType == "affecting" && len(tokens) >= 3 {
		path := strings.Join(tokens[2:], " ")
		return &Shorthand{
			Event: "pull_request",
			Types: []string{"opened", "synchronize", "reopened"},
			Filters: map[string]any{
				"paths": []string{path},
			},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	return nil, fmt.Errorf("invalid pull_request trigger format: '%s'. Expected format: 'pull_request <type>' or 'pull_request affecting <path>'. Valid types: opened, edited, closed, reopened, synchronize, merged, labeled, unlabeled. Example: 'pull_request opened' or 'pull_request affecting src/**'", strings.Join(tokens, " "))
}

// parseIssueDiscussionTrigger parses issue and discussion triggers
func parseIssueDiscussionTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) < 2 {
		return nil, nil
	}

	switch tokens[0] {
	case "issue":
		return parseIssueTrigger(tokens)
	case "discussion":
		return parseDiscussionTrigger(tokens)
	default:
		return nil, nil
	}
}

// parseIssueTrigger parses issue triggers
func parseIssueTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) < 2 {
		return nil, errors.New("issue trigger requires an activity type. Expected format: 'issue <type>'. Valid types: opened, edited, closed, reopened, assigned, unassigned, labeled, unlabeled, deleted, transferred. Example: 'issue opened'")
	}

	activityType := tokens[1]

	// Map common activity types
	validTypes := map[string]struct {
	}{
		"opened":      {},
		"edited":      {},
		"closed":      {},
		"reopened":    {},
		"assigned":    {},
		"unassigned":  {},
		"labeled":     {},
		"unlabeled":   {},
		"deleted":     {},
		"transferred": {},
	}

	if !setutil.Contains(validTypes, activityType) {
		return nil, fmt.Errorf("invalid issue activity type: '%s'. Valid types: opened, edited, closed, reopened, assigned, unassigned, labeled, unlabeled, deleted, transferred. Example: 'issue opened'", activityType)
	}

	ir := &Shorthand{
		Event: "issues",
		Types: []string{activityType},
		AdditionalEvents: map[string]any{
			"workflow_dispatch": nil,
		},
	}

	// Check for label filter: "issue opened labeled <label>"
	if len(tokens) >= 4 && tokens[2] == "labeled" {
		label := strings.Join(tokens[3:], " ")
		triggerParserLog.Printf("Parsed issue trigger with label filter: type=%s, label=%s", activityType, label)
		ir.Conditions = []string{
			fmt.Sprintf("contains(github.event.issue.labels.*.name, '%s')", label),
		}
	} else {
		triggerParserLog.Printf("Parsed issue trigger: type=%s", activityType)
	}

	return ir, nil
}

// parseDiscussionTrigger parses discussion triggers
func parseDiscussionTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) < 2 {
		return nil, errors.New("discussion trigger requires an activity type. Expected format: 'discussion <type>'. Valid types: created, edited, deleted, transferred, pinned, unpinned, labeled, unlabeled, locked, unlocked, category_changed, answered, unanswered. Example: 'discussion created'")
	}

	activityType := tokens[1]

	// Map common activity types
	validTypes := map[string]struct {
	}{
		"created":          {},
		"edited":           {},
		"deleted":          {},
		"transferred":      {},
		"pinned":           {},
		"unpinned":         {},
		"labeled":          {},
		"unlabeled":        {},
		"locked":           {},
		"unlocked":         {},
		"category_changed": {},
		"answered":         {},
		"unanswered":       {},
	}

	if !setutil.Contains(validTypes, activityType) {
		return nil, fmt.Errorf("invalid discussion activity type: '%s'. Valid types: created, edited, deleted, transferred, pinned, unpinned, labeled, unlabeled, locked, unlocked, category_changed, answered, unanswered. Example: 'discussion created'", activityType)
	}

	return &Shorthand{
		Event: "discussion",
		Types: []string{activityType},
		AdditionalEvents: map[string]any{
			"workflow_dispatch": nil,
		},
	}, nil
}

// parseManualTrigger parses manual invocation triggers
func parseManualTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return nil, nil
	}

	if tokens[0] == "manual" {
		ir := &Shorthand{
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}

		// Check for input specification: "manual with input <name>"
		if len(tokens) >= 4 && tokens[1] == "with" && tokens[2] == "input" {
			inputName := tokens[3]
			triggerParserLog.Printf("Parsed manual trigger with input: %s", inputName)
			ir.AdditionalEvents["workflow_dispatch"] = map[string]any{
				"inputs": map[string]any{
					inputName: map[string]any{
						"description": "Input for " + inputName,
						"required":    false,
						"type":        "string",
					},
				},
			}
		} else {
			triggerParserLog.Print("Parsed manual trigger (workflow_dispatch)")
		}

		return ir, nil
	}

	if len(tokens) >= 3 && tokens[0] == "workflow" && tokens[1] == "completed" {
		// "workflow completed <workflow-name>"
		workflowName := strings.Join(tokens[2:], " ")
		return &Shorthand{
			Event: "workflow_run",
			Types: []string{"completed"},
			Filters: map[string]any{
				"workflows": []string{workflowName},
			},
		}, nil
	}

	return nil, nil
}

// parseCommentTrigger parses comment triggers
func parseCommentTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) < 2 {
		return nil, nil
	}

	if tokens[0] == "comment" && tokens[1] == "created" {
		// "comment created" - supports both issue and PR comments
		return &Shorthand{
			Event: "issue_comment",
			Types: []string{"created"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	return nil, nil
}

// parseReleaseRepositoryTrigger parses release and repository lifecycle triggers
func parseReleaseRepositoryTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) < 2 {
		return nil, nil
	}

	switch tokens[0] {
	case "release":
		return parseReleaseTrigger(tokens)
	case "repository":
		return parseRepositoryTrigger(tokens)
	default:
		return nil, nil
	}
}

// parseReleaseTrigger parses release triggers
func parseReleaseTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) < 2 {
		return nil, errors.New("release trigger requires an activity type. Expected format: 'release <type>'. Valid types: published, unpublished, created, edited, deleted, prereleased, released. Example: 'release published'")
	}

	activityType := tokens[1]

	validTypes := map[string]struct {
	}{
		"published":   {},
		"unpublished": {},
		"created":     {},
		"edited":      {},
		"deleted":     {},
		"prereleased": {},
		"released":    {},
	}

	if !setutil.Contains(validTypes, activityType) {
		return nil, fmt.Errorf("invalid release activity type: '%s'. Valid types: published, unpublished, created, edited, deleted, prereleased, released. Example: 'release published'", activityType)
	}

	return &Shorthand{
		Event: "release",
		Types: []string{activityType},
		AdditionalEvents: map[string]any{
			"workflow_dispatch": nil,
		},
	}, nil
}

// parseRepositoryTrigger parses repository lifecycle triggers
func parseRepositoryTrigger(tokens []string) (*Shorthand, error) {
	if len(tokens) < 2 {
		return nil, errors.New("repository trigger requires an activity type. Expected format: 'repository <type>'. Valid types: starred, forked. Example: 'repository starred'")
	}

	activityType := tokens[1]

	// Map activity types to events
	switch activityType {
	case "starred":
		// GitHub Actions uses "watch" event for starring
		return &Shorthand{
			Event: "watch",
			Types: []string{"started"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	case "forked":
		return &Shorthand{
			Event:   "fork",
			Filters: map[string]any{}, // Empty map to avoid null in YAML
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	default:
		return nil, fmt.Errorf("invalid repository activity type: '%s'. Valid types: starred, forked. Example: 'repository starred'", activityType)
	}
}

// parseSecurityTrigger parses security-related triggers
func parseSecurityTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) < 2 {
		return nil, nil
	}

	if tokens[0] == "dependabot" && len(tokens) >= 3 && tokens[1] == "pull" && tokens[2] == "request" {
		// "dependabot pull request" - filter pull requests by Dependabot author.
		// Guard against the Dependabot Confused Deputy attack (@dependabot recreate) by
		// requiring the PR author to also be dependabot[bot], not just the current actor.
		// Reference: https://labs.boostsecurity.io/articles/weaponizing-dependabot-pwn-request-at-its-finest/
		return &Shorthand{
			Event:      "pull_request",
			Types:      []string{"opened", "synchronize", "reopened"},
			Conditions: []string{"github.actor == 'dependabot[bot]' && github.event.pull_request.user.login == 'dependabot[bot]'"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	if tokens[0] == "security" && tokens[1] == "alert" {
		// "security alert" - code scanning alert
		return &Shorthand{
			Event: "code_scanning_alert",
			Types: []string{"created", "reopened", "fixed"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	if len(tokens) >= 3 && tokens[0] == "code" && tokens[1] == "scanning" && tokens[2] == "alert" {
		// "code scanning alert" - explicit code scanning alert
		return &Shorthand{
			Event: "code_scanning_alert",
			Types: []string{"created", "reopened", "fixed"},
			AdditionalEvents: map[string]any{
				"workflow_dispatch": nil,
			},
		}, nil
	}

	return nil, nil
}

// parseExternalTrigger parses external integration triggers
func parseExternalTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) < 3 {
		return nil, nil
	}

	if tokens[0] == "api" && tokens[1] == "dispatch" {
		// "api dispatch <event-type>"
		eventType := strings.Join(tokens[2:], " ")
		return &Shorthand{
			Event: "repository_dispatch",
			Filters: map[string]any{
				"types": []string{eventType},
			},
		}, nil
	}

	return nil, nil
}

// parseDeploymentTrigger parses deployment status triggers with optional state filtering.
// Supported patterns:
//   - "deployment failed"          → deployment_status filtered to failure
//   - "deployment error"           → deployment_status filtered to error
//   - "deployment failed or error" → deployment_status filtered to failure or error
//   - "deployment_status"          → deployment_status (all states, no filter)
func parseDeploymentTrigger(input string) (*Shorthand, error) {
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return nil, nil
	}

	// Only handle "deployment" or "deployment_status" prefix
	if tokens[0] != "deployment" && tokens[0] != "deployment_status" {
		return nil, nil
	}

	// Bare "deployment_status" with no further args - let it fall through as a simple string
	if len(tokens) == 1 {
		return nil, nil
	}

	// Map common words to GitHub deployment_status state values
	stateAliases := map[string]string{
		"failed":    "failure",
		"failure":   "failure",
		"error":     "error",
		"errored":   "error",
		"success":   "success",
		"succeeded": "success",
		"pending":   "pending",
		"inactive":  "inactive",
	}

	// Parse remaining tokens to collect states, skipping conjunctions
	var states []string
	seenStates := make(map[string]struct {
	})
	conjunctions := map[string]struct {
	}{"or": {}, "and": {}}
	for _, tok := range tokens[1:] {
		tok = strings.ToLower(strings.TrimRight(tok, ","))
		if setutil.Contains(conjunctions, tok) {
			continue
		}
		if state, ok := stateAliases[tok]; ok {
			if !setutil.Contains(seenStates, state) {
				states = append(states, state)
				seenStates[state] = struct {
				}{}
			}
		} else {
			// Unknown token - not a deployment shorthand we can handle
			return nil, nil
		}
	}

	if len(states) == 0 {
		return nil, nil
	}

	// Build the if condition expression
	parts := make([]string, 0, len(states))
	for _, s := range states {
		parts = append(parts, "github.event.deployment_status.state == '"+s+"'")
	}
	stateExpr := strings.Join(parts, " || ")

	// Guard with event_name so the condition is transparent when the workflow is
	// triggered by other events (e.g. workflow_dispatch combined with deployment_status).
	condition := "github.event_name != 'deployment_status' || (" + stateExpr + ")"

	triggerParserLog.Printf("Parsed deployment trigger with states %v, condition: %s", states, condition)

	return &Shorthand{
		Event:      "deployment_status",
		Conditions: []string{condition},
	}, nil
}
