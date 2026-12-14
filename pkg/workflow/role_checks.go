package workflow

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var roleLog = logger.New("workflow:role_checks")

// parseOptionalStringSliceField parses string-list fields that accept either
// a single string or an array. Empty strings are filtered out.
func parseOptionalStringSliceField(value any, fieldName string) []string {
	if singleValue, ok := value.(string); ok {
		if singleValue == "" {
			return nil
		}
		roleLog.Printf("Extracted single %s: %s", fieldName, singleValue)
		return []string{singleValue}
	}

	values := parseStringSliceAny(value, roleLog)
	if len(values) == 0 {
		roleLog.Printf("No valid %s found or unsupported type: %T", fieldName, value)
		return nil
	}

	result := make([]string, 0, len(values))
	for _, item := range values {
		if item != "" {
			result = append(result, item)
		}
	}
	if len(result) == 0 {
		return nil
	}

	roleLog.Printf("Extracted %d %s: %v", len(result), fieldName, result)
	return result
}

// needsRoleCheck determines if the workflow needs permission checks with full context
func (c *Compiler) needsRoleCheck(data *WorkflowData) bool {
	if data.DryRun {
		return true
	}
	if len(data.Connectors.WebhookSubscriptions) > 0 {
		roleLog.Print("Role check needed: hosted webhook trigger")
		return true
	}
	// If user explicitly specified "roles: all", no permission checks needed
	if data.Slices.TriggerAccess.RolesAreAll() {
		roleLog.Print("Role check not needed: roles set to 'all'")
		return false
	}

	// Command workflows always need permission checks
	if data.Slices.Commands.Slash.Enabled() {
		roleLog.Print("Role check needed: command workflow")
		return true
	}

	if c.hasSafeEventsOnly(data) {
		roleLog.Print("Role check not needed: workflow uses only safe events")
		return false
	}

	// Permission checks are needed by default for non-safe events
	roleLog.Print("Role check needed: workflow uses non-safe events")
	return true
}

// hasSafeEventsOnly checks if the workflow uses only safe events that don't require permission checks
func (c *Compiler) hasSafeEventsOnly(data *WorkflowData) bool {
	// If user explicitly specified "roles: all", skip permission checks
	if data.Slices.TriggerAccess.RolesAreAll() {
		return true
	}

	// Preserve existing behavior where skip-if-match and skip-if-no-match
	// (authored or imported) are treated as non-safe by role checks, even
	// though imported search gates no longer patch frontmatter["on"].
	if hasSkipConditionsSearchGate(data) {
		return false
	}

	return data.Triggers.safeEventsOnly && (!slices.Contains(data.Triggers.Names, "workflow_dispatch") || slices.Contains(data.Slices.TriggerAccess.Roles, "write"))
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

// buildWorkflowRunRepoSafetyCondition generates the if condition to ensure workflow_run is from same repo and not a fork.
// The condition uses:
// (event_name != 'workflow_run') OR (workflow_run payload exists AND repository payload exists AND repository IDs match AND not from fork).
// This allows all non-workflow_run events, but requires fail-closed repository checks for workflow_run events.
func (c *Compiler) buildWorkflowRunRepoSafetyCondition() string {
	// Check that event is NOT workflow_run
	eventNotWorkflowRun := BuildNotEquals(
		BuildPropertyAccess("github.event_name"),
		BuildStringLiteral("workflow_run"),
	)

	// Guard nested workflow_run fields explicitly so mixed-trigger workflows
	// short-circuit safely and workflow_run events fail closed if GitHub omits
	// repository metadata unexpectedly.
	workflowRunPayloadPresent := BuildNotEquals(
		BuildPropertyAccess("github.event.workflow_run"),
		BuildNullLiteral(),
	)
	workflowRunRepositoryPresent := BuildNotEquals(
		BuildPropertyAccess("github.event.workflow_run.repository"),
		BuildNullLiteral(),
	)

	// Check that repository IDs match
	repoIDCheck := BuildEquals(
		BuildPropertyAccess("github.event.workflow_run.repository.id"),
		BuildPropertyAccess("github.repository_id"),
	)

	// Check that the triggering repository is NOT a fork
	notFromForkCheck := &NotNode{
		Child: BuildPropertyAccess("github.event.workflow_run.repository.fork"),
	}

	// Combine existence, repository ID, and fork checks.
	repoSafetyCheck := BuildAnd(
		workflowRunPayloadPresent,
		BuildAnd(
			workflowRunRepositoryPresent,
			BuildAnd(repoIDCheck, notFromForkCheck),
		),
	)

	// Combine with OR: allow if NOT workflow_run OR (repository matches AND not fork)
	combinedCheck := BuildOr(eventNotWorkflowRun, repoSafetyCheck)

	// Wrap in ${{ }} for GitHub Actions
	return fmt.Sprintf("${{ %s }}", combinedCheck.Render())
}

// combineJobIfConditions combines an existing if condition with workflow_run repository safety check
// Returns the combined condition, or just one of them if the other is empty
func (c *Compiler) combineJobIfConditions(existingCondition, workflowRunRepoSafety string) string {
	// If no workflow_run safety check needed, return existing condition
	if workflowRunRepoSafety == "" {
		return existingCondition
	}

	// If no existing condition, return just the workflow_run safety check
	if existingCondition == "" {
		return workflowRunRepoSafety
	}

	// Both conditions present - combine them with AND
	// Strip ${{ }} wrapper from existingCondition if present
	unwrappedExisting := stripExpressionWrapper(existingCondition)
	unwrappedSafety := stripExpressionWrapper(workflowRunRepoSafety)

	existingNode := &ExpressionNode{Expression: unwrappedExisting}
	safetyNode := &ExpressionNode{Expression: unwrappedSafety}

	combinedExpr := BuildAnd(existingNode, safetyNode)
	return RenderCondition(combinedExpr)
}
