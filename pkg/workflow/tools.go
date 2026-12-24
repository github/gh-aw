package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/goccy/go-yaml"
)

var toolsLog = logger.New("workflow:tools")

type resolvedDefaults struct {
	commandGenerated         bool
	discriminator            string
	runName, timeout, runsOn string
	permissions              *Permissions
	tools                    *ToolsConfig
	outputs                  *SafeOutputsConfig
	checkouts                []*CheckoutConfig
	activation               activationcredentials.Config
	broker                   tokenbroker.Resolved
}

// applyDefaults resolves shared settings after command lowering.
func applyDefaults(ctx *workflowBuildContext, resolved *triggerResult, outputs *SafeOutputsConfig) (*resolvedDefaults, error) {
	data := ctx.workflowData
	cfg, err := decodeSection(ctx.frontmatter.Frontmatter, "token-broker", tokenbroker.Decode)
	if err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	d := &resolvedDefaults{
		commandGenerated: resolved.commandGenerated,
		discriminator:    data.ConcurrencyJobDiscriminator,
		runName:          data.RunName,
		timeout:          data.TimeoutMinutes,
		runsOn:           data.RunsOn,
		permissions:      data.Permissions,
		tools:            toolsForDefaults(data.EffectiveTools()),
		outputs:          outputs,
		checkouts:        data.Checkout.Entries,
		activation:       resolved.summary.ActivationCredentials,
	}
	if d.discriminator == "" {
		d.discriminator = resolveImportedConcurrencyJobDiscriminator(ctx.engineSetup.importsResult.Frontmatters)
	}
	if d.runName == "" {
		d.runName = fmt.Sprintf("run-name: %q", data.DisplayName)
	}

	if d.timeout == "" {
		defaultTimeoutMinutes := int(constants.DefaultAgenticWorkflowTimeout / time.Minute)
		d.timeout = "timeout-minutes: " + compilerenv.BuildTimeoutMinutesExpression(compilerenv.DefaultTimeoutMinutes, defaultTimeoutMinutes)
	}

	if d.runsOn == "" {
		d.runsOn = "runs-on: ubuntu-latest"
	}
	if d.permissions == nil {
		d.permissions = permissions.NewContentsRead()
	}
	if err := d.tools.ParseError(); err != nil {
		return nil, err
	}
	// Only a declared GitHub tool inherits the App, not the implicit read-only tool.
	d.applyTopLevelGitHubAppFallbacks(data.GitHubApp)
	d.broker = tokenbroker.Resolve(cfg, d.tools.GitHub != nil && d.tools.GitHub.TokenBroker, d.outputs != nil && d.outputs.TokenBroker)
	applyToolsDefaults(d.tools, d.outputs, isSandboxEnabled(&data.Sandbox, &data.Network))
	return d, nil
}

// Only GitHub, Bash and the refusal sets can be edited by tool defaults.
func toolsForDefaults(src *ToolsConfig) *ToolsConfig {
	t := *src
	t.Disabled = maps.Clone(src.Disabled)
	t.ExplicitlyDisabledTools = maps.Clone(src.ExplicitlyDisabledTools)
	if src.GitHub != nil {
		g := *src.GitHub
		g.Allowed = slices.Clone(g.Allowed)
		g.Toolset = slices.Clone(g.Toolset)
		t.GitHub = &g
	}
	if src.Bash != nil {
		b := *src.Bash
		b.AllowedCommands = slices.Clone(b.AllowedCommands)
		t.Bash = &b
	}
	return &t
}

func isToolExplicitlyFalse(value any) bool {
	enabled, ok := value.(bool)
	return ok && !enabled
}

func (c *resolver) resolveTriggerDefaults(t TriggerSummary, condition string) (*triggerResult, error) {
	// Concurrency depends on the source of the events, not the final YAML.
	generated := t.YAML == "" && t.Commands.HasAny()
	if generated {
		var part string
		var err error
		t, part, err = c.commandTriggers(t)
		if err != nil {
			return nil, err
		}
		condition = combineTriggerConditions(condition, part)
	} else if t.YAML == "" {
		t.Names = []string{"issue_comment", "issues", "pull_request", "push", "schedule", "workflow_dispatch"}
		t.YAML = `on:
  # Start either every 10 minutes, or when some kind of human event occurs.
  # Because of the implicit "concurrency" section, only one instance of this
  # workflow will run at a time.
  schedule:
    - cron: "0/10 * * * *"
  issues:
    types: [opened, edited, closed]
  issue_comment:
    types: [created, edited]
  pull_request:
    types: [opened, edited, closed]
  push:
    branches:
      - main
  workflow_dispatch:`
	}
	if c.trialMode && hasIssueTrigger(t.YAML) {
		t.YAML = c.injectWorkflowDispatchForIssue(t.YAML)
		t.AddDispatch()
		t.HasDispatchInputs = true
	}
	return &triggerResult{summary: t, condition: condition, commandGenerated: generated}, nil
}

func (c *resolver) commandTriggers(t TriggerSummary) (TriggerSummary, string, error) {
	var events map[string]any
	kind := "command"
	if t.Commands.Slash.Enabled() {
		events = buildCommandTriggerEventsMap(t.Commands)
		t.LabelFilters = decodeLabelFilters(events)
	} else {
		kind = "label-command"
		var added bool
		events, added = buildLabelCommandEventsMap(t.Commands)
		t.HasDispatchItemNumber = t.HasDispatchItemNumber || added
		t.HasDispatchInputs = len(triggers.Inputs(events["workflow_dispatch"])) > 0
	}
	t.Names = triggers.Names(events)
	addDisplayImportedSkipSearchGates(events, t.SkipConditions)
	merged, err := yaml.MarshalWithOptions(map[string]any{"on": events}, yaml.IndentSequence(true))
	if err != nil {
		return t, "", fmt.Errorf("failed to marshal %s events: %w", kind, err)
	}
	text := parser.QuoteCronExpressions(strings.TrimSuffix(string(merged), "\n"))
	t.YAML = c.commentOutProcessedFieldsInOnSection(text, map[string]any{})
	part, err := commandCondition(t.Commands, hasSkipConditionsSearchGate(t.SkipConditions))
	return t, part, err
}

func commandCondition(cmds commands.Config, searchGate bool) (string, error) {
	if !cmds.Slash.Enabled() {
		label := cmds.Label
		tree, err := buildLabelCommandCondition(label.Names, label.Events, len(label.OtherEvents) > 0 || searchGate)
		if err != nil {
			return "", fmt.Errorf("failed to build label-command condition: %w", err)
		}
		if label.Decentralized {
			tree, err = buildDispatchLabelCommandCondition(label.Names, label.Events)
			if err != nil {
				return "", fmt.Errorf("failed to build decentralized label-command condition: %w", err)
			}
		}
		return tree.Render(), nil
	}
	if !cmds.Slash.Centralized {
		// Inherited search gates used to be present in the other-events map.
		hasOtherEvents := len(cmds.Slash.OtherEvents) > 0 || searchGate
		commandConditionTree, err := buildEventAwareCommandCondition(cmds.Slash.Names, cmds.Slash.Events, hasOtherEvents)
		if err != nil {
			return "", fmt.Errorf("failed to build command condition: %w", err)
		}

		derivedConditionTree := commandConditionTree
		if cmds.Label.Enabled() {
			labelConditionTree, err := buildLabelCommandCondition(cmds.Label.Names, cmds.Label.Events, false)
			if err != nil {
				return "", fmt.Errorf("failed to build combined label-command condition: %w", err)
			}
			derivedConditionTree = &conditions.OrNode{Left: commandConditionTree, Right: labelConditionTree}
		}
		return derivedConditionTree.Render(), nil
	}
	if cmds.Label.Enabled() {
		// Centralized command mode: label checks for dispatches derive from aw_context metadata.
		labelConditionTree, err := buildDispatchLabelCommandCondition(cmds.Label.Names, cmds.Label.Events)
		if err != nil {
			return "", fmt.Errorf("failed to build label-command condition: %w", err)
		}
		return labelConditionTree.Render(), nil
	}
	return "", nil
}

// buildCommandTriggerEventsMap builds the events map for a slash_command/command trigger workflow.
// In centralized mode it uses workflow_dispatch; in decentralized mode it merges comment events.
// If label_command is also configured alongside the command trigger, it merges label events too.
func buildCommandTriggerEventsMap(cmds commands.Config) map[string]any {
	commandEventsMap := make(map[string]any)
	if cmds.Slash.Centralized {
		if len(cmds.Slash.OtherEvents) > 0 {
			mergeCommandOtherEvents(commandEventsMap, cmds.Slash.OtherEvents)
		}
		if _, hasWorkflowDispatch := commandEventsMap["workflow_dispatch"]; !hasWorkflowDispatch {
			commandEventsMap["workflow_dispatch"] = nil
		}
		return commandEventsMap
	}
	// Decentralized: merge comment events for YAML (combines pull_request_comment → issue_comment)
	for _, event := range MergeEventsForYAML(FilterCommentEvents(cmds.Slash.Events)) {
		commandEventsMap[event.EventName] = map[string]any{"types": event.Types}
	}
	if len(cmds.Slash.OtherEvents) > 0 {
		maps.Copy(commandEventsMap, cmds.Slash.OtherEvents)
	}
	// Merge label events if label_command is configured alongside slash_command.
	if cmds.Label.Enabled() {
		for _, eventName := range FilterLabelCommandEvents(cmds.Label.Events) {
			if existingAny, ok := commandEventsMap[eventName]; ok {
				if existingMap, ok := existingAny.(map[string]any); ok {
					existingMap = maps.Clone(existingMap)
					commandEventsMap[eventName] = existingMap
					switch t := existingMap["types"].(type) {
					case []string:
						newTypes := make([]any, 0, typeutil.SafeAllocationCapacity(len(t), 1))
						for _, s := range t {
							newTypes = append(newTypes, s)
						}
						newTypes = append(newTypes, "labeled")
						existingMap["types"] = newTypes
					case []any:
						existingMap["types"] = append(slices.Clone(t), "labeled")
					}
				}
			} else {
				commandEventsMap[eventName] = map[string]any{"types": []any{"labeled"}}
			}
		}
	}
	return commandEventsMap
}

// buildLabelCommandEventsMap builds the events map for a label_command trigger workflow.
// In decentralized mode it uses workflow_dispatch; in standard mode it generates label events.
// The returned bool is true when a workflow_dispatch item-number input was added, requiring
// the caller to set data.Triggers.HasDispatchItemNumber.
func buildLabelCommandEventsMap(cmds commands.Config) (map[string]any, bool) {
	label := cmds.Label
	labelEventsMap := make(map[string]any)
	if label.Decentralized {
		if len(label.OtherEvents) > 0 {
			maps.Copy(labelEventsMap, label.OtherEvents)
		}
		hasDispatch := ensureWorkflowDispatchItemNumberInput(labelEventsMap)
		return labelEventsMap, hasDispatch
	}
	// Generate events: issues, pull_request, discussion with types: [labeled]
	for _, eventName := range FilterLabelCommandEvents(label.Events) {
		labelEventsMap[eventName] = map[string]any{"types": []any{"labeled"}}
	}
	hasDispatch := ensureWorkflowDispatchItemNumberInput(labelEventsMap)
	mergeLabelCommandOtherEvents(labelEventsMap, label.OtherEvents)
	return labelEventsMap, hasDispatch
}

// mergeCommandOtherEvents preserves native event types from the user's
// pull_request configuration while attaching the command trigger condition.
func mergeCommandOtherEvents(commandEventsMap map[string]any, otherEvents map[string]any) {
	for eventKey, eventVal := range otherEvents {
		existing, exists := commandEventsMap[eventKey]
		existingMap, existingOK := existing.(map[string]any)
		userMap, userOK := eventVal.(map[string]any)
		if exists && existingOK && userOK {
			existingMap = maps.Clone(existingMap)
			commandEventsMap[eventKey] = existingMap
			existingTypes := normalizeEventTypes(existingMap["types"])
			userTypes := normalizeEventTypes(userMap["types"])
			if len(existingTypes) > 0 || len(userTypes) > 0 {
				existingMap["types"] = mergeUniqueEventTypes(existingTypes, userTypes)
			}
			for k, v := range userMap {
				if k != "types" {
					existingMap[k] = v
				}
			}
		} else {
			commandEventsMap[eventKey] = eventVal
		}
	}
}

func normalizeEventTypes(value any) []any {
	switch types := value.(type) {
	case []string:
		result := make([]any, 0, len(types))
		for _, value := range types {
			result = append(result, value)
		}
		return result
	case []any:
		return slices.Clone(types)
	default:
		return nil
	}
}

func mergeUniqueEventTypes(left, right []any) []any {
	merged := make([]any, 0, len(left)+len(right))
	seen := make(map[string]bool)
	for _, value := range append(slices.Clone(left), right...) {
		text, ok := value.(string)
		if ok && seen[text] {
			continue
		}
		if ok {
			seen[text] = true
		}
		merged = append(merged, value)
	}
	return merged
}

// mergeLabelCommandOtherEvents merges other (non-label-command) events into the events map,
// combining "types" arrays for overlapping event names and preserving other fields.
func mergeLabelCommandOtherEvents(labelEventsMap map[string]any, otherEvents map[string]any) {
	for eventKey, eventVal := range otherEvents {
		if existing, exists := labelEventsMap[eventKey]; exists {
			existingMap, _ := existing.(map[string]any)
			userMap, _ := eventVal.(map[string]any)
			if existingMap != nil && userMap != nil {
				existingTypes, _ := existingMap["types"].([]any)
				userTypes, _ := userMap["types"].([]any)
				merged := make([]any, 0, typeutil.SafeAllocationCapacity(len(existingTypes), len(userTypes)))
				merged = append(merged, existingTypes...)
				merged = append(merged, userTypes...)
				existingMap["types"] = merged
				for k, v := range userMap {
					if k != "types" {
						existingMap[k] = v
					}
				}
			}
		} else {
			labelEventsMap[eventKey] = eventVal
		}
	}
}

func ensureWorkflowDispatchItemNumberInput(eventsMap map[string]any) bool {
	dispatchAny, hasDispatch := eventsMap["workflow_dispatch"]
	if !hasDispatch || dispatchAny == nil {
		eventsMap["workflow_dispatch"] = map[string]any{
			"inputs": map[string]any{
				"item_number": map[string]any{
					"description": "The number of the issue, pull request, or discussion",
					"required":    false,
					"default":     "",
					"type":        "string",
				},
			},
		}
		return true
	}

	dispatchMap, ok := dispatchAny.(map[string]any)
	if !ok {
		toolsLog.Print("Skipping workflow_dispatch item_number injection: workflow_dispatch is not a map")
		return false
	}

	dispatchMap = maps.Clone(dispatchMap)
	eventsMap["workflow_dispatch"] = dispatchMap
	inputsAny, hasInputs := dispatchMap["inputs"]
	if !hasInputs || inputsAny == nil {
		dispatchMap["inputs"] = map[string]any{}
		inputsAny = dispatchMap["inputs"]
	}
	inputsMap, ok := inputsAny.(map[string]any)
	if !ok {
		toolsLog.Print("Skipping workflow_dispatch item_number injection: workflow_dispatch.inputs is not a map")
		return false
	}

	if _, hasItemNumber := inputsMap["item_number"]; !hasItemNumber {
		inputsMap = maps.Clone(inputsMap)
		dispatchMap["inputs"] = inputsMap
		inputsMap["item_number"] = map[string]any{
			"description": "The number of the issue, pull request, or discussion",
			"required":    false,
			"default":     "",
			"type":        "string",
		}
	}
	return true
}

// hasIssueTrigger checks if the workflow has an issue trigger in its 'on' section
func hasIssueTrigger(onSection string) bool {
	hasIssue := onSectionHasAnyTrigger(onSection, "issues", "issue", "issue_comment")
	toolsLog.Printf("Checking for issue trigger: has_issue=%t", hasIssue)
	return hasIssue
}

// injectWorkflowDispatchForIssue adds workflow_dispatch trigger with issue_number input
func (c *resolver) injectWorkflowDispatchForIssue(onSection string) string {
	toolsLog.Print("Injecting workflow_dispatch trigger for issue workflows")
	// Parse the existing on section to understand its structure
	var onData map[string]any
	if err := yaml.Unmarshal([]byte(onSection), &onData); err != nil {
		// If parsing fails, append workflow_dispatch manually
		return onSection + "\n  workflow_dispatch:\n    inputs:\n      issue_number:\n        description: 'Issue number for trial mode'\n        required: true\n        type: string"
	}

	// Get the 'on' section
	if on, exists := onData["on"]; exists {
		events := triggerMapping(on)
		if list, ok := on.([]any); ok {
			events = make(map[string]any)
			for _, name := range triggers.RawNames(list) {
				events[name] = nil
			}
		}
		if events != nil {
			// Add workflow_dispatch with issue_number input
			events["workflow_dispatch"] = map[string]any{
				"inputs": map[string]any{
					"issue_number": map[string]any{
						"description": "Issue number for trial mode",
						"required":    true,
						"type":        "string",
					},
				},
			}

			// Convert back to YAML
			updatedOnData := map[string]any{"on": events}
			if yamlBytes, err := yaml.Marshal(updatedOnData); err == nil {
				yamlStr := string(yamlBytes)
				// Keep "on" quoted as it's a YAML boolean keyword
				return strings.TrimSuffix(yamlStr, "\n")
			}
		}
	}

	// Fallback: append workflow_dispatch manually
	return onSection + "\n  workflow_dispatch:\n    inputs:\n      issue_number:\n        description: 'Issue number for trial mode'\n        required: true\n        type: string"
}

// replaceIssueNumberReferences replaces github.event.issue.number with inputs.issue_number in YAML content
func replaceIssueNumberReferences(yamlContent string) string {
	// Replace all occurrences of github.event.issue.number with inputs.issue_number
	return strings.ReplaceAll(yamlContent, "github.event.issue.number", "inputs.issue_number")
}

func applyToolsDefaults(t *ToolsConfig, outputs *SafeOutputsConfig, sandbox bool) {
	toolconfig.ApplyDefaults(t, toolconfig.Requirements{
		Sandbox:     sandbox,
		Steering:    safeoutputs.SteeringEnabled(outputs),
		GitCommands: safeoutputs.NeedsGitCommands(outputs),
	})
}
