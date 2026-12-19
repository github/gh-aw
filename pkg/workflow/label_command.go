package workflow

import (
	"errors"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var labelCommandLog = logger.New("workflow:label_command")

// labelCommandSupportedEvents defines the GitHub Actions events that support label-command triggers
var labelCommandSupportedEvents = []string{"issues", "pull_request", "discussion"}

// FilterLabelCommandEvents returns the label-command events to use based on the specified identifiers.
// If identifiers is nil or empty, returns all supported events.
func FilterLabelCommandEvents(identifiers []string) []string {
	if len(identifiers) == 0 {
		labelCommandLog.Print("No label-command event identifiers specified, returning all events")
		return labelCommandSupportedEvents
	}

	var result []string
	for _, id := range identifiers {
		if slices.Contains(labelCommandSupportedEvents, id) {
			result = append(result, id)
		}
	}

	labelCommandLog.Printf("Filtered label-command events: %v -> %v", identifiers, result)
	return result
}

// buildLabelCommandCondition creates a condition that checks whether the triggering label
// matches one of the configured label-command names. For non-label events (e.g.
// workflow_dispatch and any other events in Slices.Commands.Label.OtherEvents), the condition
// passes unconditionally so that manual runs and other triggers still work.
func buildLabelCommandCondition(labelNames []string, labelCommandEvents []string, hasOtherEvents bool) (conditions.ConditionNode, error) {
	labelCommandLog.Printf("Building label-command condition: labels=%v, events=%v, has_other_events=%t",
		labelNames, labelCommandEvents, hasOtherEvents)

	if len(labelNames) == 0 {
		return nil, errors.New("no label names provided for label-command trigger")
	}

	filteredEvents := FilterLabelCommandEvents(labelCommandEvents)
	if len(filteredEvents) == 0 {
		return nil, errors.New("no valid events specified for label-command trigger")
	}

	// Build the label-name match condition: label1 == name OR label2 == name ...
	var labelNameChecks []conditions.ConditionNode
	for _, labelName := range labelNames {
		labelNameChecks = append(labelNameChecks, BuildEquals(
			BuildPropertyAccess("github.event.label.name"),
			BuildStringLiteral(labelName),
		))
	}
	var labelNameMatch conditions.ConditionNode
	if len(labelNameChecks) == 1 {
		labelNameMatch = labelNameChecks[0]
	} else {
		labelNameMatch = BuildDisjunction(false, labelNameChecks...)
	}

	// Build per-event checks: (event_name == 'issues' AND label matches) OR ...
	var eventChecks []conditions.ConditionNode
	for _, event := range filteredEvents {
		eventChecks = append(eventChecks, &conditions.AndNode{
			Left:  BuildEventTypeEquals(event),
			Right: labelNameMatch,
		})
	}
	labelCondition := BuildDisjunction(false, eventChecks...)

	if !hasOtherEvents {
		// No other events — the label condition is the entire condition.
		return labelCondition, nil
	}

	// When there are other events (e.g. workflow_dispatch from the expanded shorthand, or
	// user-supplied events), we allow non-label events through unconditionally and only
	// require the label-name check for label events.
	var labelEventChecks []conditions.ConditionNode
	for _, event := range filteredEvents {
		labelEventChecks = append(labelEventChecks, BuildEventTypeEquals(event))
	}
	isLabelEvent := BuildDisjunction(false, labelEventChecks...)
	isNotLabelEvent := &conditions.NotNode{Child: isLabelEvent}

	return &conditions.OrNode{
		Left:  &conditions.AndNode{Left: isLabelEvent, Right: labelNameMatch},
		Right: isNotLabelEvent,
	}, nil
}

// buildDispatchLabelCommandCondition builds label-command conditions for dispatch-routed
// workflows that trigger through workflow_dispatch.
// For workflow_dispatch events, label routing checks use aw_context fields rather than
// github.event_name/github.event.label.
func buildDispatchLabelCommandCondition(labelNames []string, labelCommandEvents []string) (conditions.ConditionNode, error) {
	if len(labelNames) == 0 {
		return nil, errors.New("no label names provided for label-command trigger")
	}
	filteredEvents := FilterLabelCommandEvents(labelCommandEvents)
	if len(filteredEvents) == 0 {
		return nil, errors.New("no valid events specified for label-command trigger")
	}

	labelExpr := BuildPropertyAccess("fromJSON(github.event.inputs.aw_context || '{}').trigger_label")
	eventExpr := BuildPropertyAccess("fromJSON(github.event.inputs.aw_context || '{}').event_type")

	var labelChecks []conditions.ConditionNode
	for _, labelName := range labelNames {
		labelChecks = append(labelChecks, BuildEquals(labelExpr, BuildStringLiteral(labelName)))
	}
	labelNameMatch := BuildDisjunction(false, labelChecks...)

	var eventChecks []conditions.ConditionNode
	for _, event := range filteredEvents {
		eventChecks = append(eventChecks, BuildEquals(eventExpr, BuildStringLiteral(event)))
	}
	isLabelSourceEvent := BuildDisjunction(false, eventChecks...)
	dispatchLabelCondition := &conditions.OrNode{
		Left:  &conditions.AndNode{Left: isLabelSourceEvent, Right: labelNameMatch},
		Right: &conditions.NotNode{Child: isLabelSourceEvent},
	}
	return dispatchLabelCondition, nil
}
