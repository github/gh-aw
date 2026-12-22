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
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/goccy/go-yaml"
)

var toolsLog = logger.New("workflow:tools")

// applyDefaults applies default values for missing workflow sections
func (c *Compiler) applyDefaults(data *WorkflowData, markdownPath string) error {
	toolsLog.Printf("Applying defaults to workflow: name=%s, path=%s", data.DisplayName, markdownPath)

	isCommandTrigger := data.Triggers.YAML == "" && data.Triggers.Commands.HasAny()

	if data.Triggers.YAML == "" {
		if err := c.applyDefaultOnSection(data); err != nil {
			return err
		}
	}

	if c.trialMode && hasIssueTrigger(data.Triggers.YAML) {
		data.Triggers.YAML = c.injectWorkflowDispatchForIssue(data.Triggers.YAML)
		data.Triggers.AddDispatch()
		data.Triggers.HasDispatchInputs = true
	}

	data.Concurrency = GenerateConcurrencyConfig(data, isCommandTrigger)

	if data.RunName == "" {
		data.RunName = fmt.Sprintf("run-name: %q", data.DisplayName)
	}

	if data.TimeoutMinutes == "" {
		defaultTimeoutMinutes := int(constants.DefaultAgenticWorkflowTimeout / time.Minute)
		data.TimeoutMinutes = "timeout-minutes: " + compilerenv.BuildTimeoutMinutesExpression(compilerenv.DefaultTimeoutMinutes, defaultTimeoutMinutes)
	}

	if data.RunsOn == "" {
		data.RunsOn = "runs-on: ubuntu-latest"
	}
	data.Tools = data.EffectiveTools()
	if err := data.Tools.ParseError(); err != nil {
		return err
	}
	applyWorkflowToolDefaults(data, isSandboxEnabled(&data.Sandbox, &data.Network))

	applyDefaultPermissions(data)
	return nil
}

func isToolExplicitlyFalse(value any) bool {
	enabled, ok := value.(bool)
	return ok && !enabled
}

// applyDefaultOnSection sets data.Triggers.YAML when it is empty by dispatching to the appropriate
// trigger handler (command, label-command, or the catch-all polling schedule).
func (c *Compiler) applyDefaultOnSection(data *WorkflowData) error {
	if data.Triggers.Commands.Slash.Enabled() {
		return c.applyCommandTriggerOnSection(data)
	}
	if data.Triggers.Commands.Label.Enabled() {
		return c.applyLabelCommandTriggerOnSection(data)
	}
	data.Triggers.Names = []string{"issue_comment", "issues", "pull_request", "push", "schedule", "workflow_dispatch"}
	data.Triggers.YAML = `on:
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
	return nil
}

// applyDefaultPermissions sets the default contents:read permission when no permissions are specified.
func applyDefaultPermissions(data *WorkflowData) {
	if data.Permissions == nil {
		data.Permissions = permissions.NewContentsRead()
	}
}

// applyCommandTriggerOnSection generates the "on:" YAML section and job-level "if" condition
// for slash_command (and deprecated command) trigger workflows.
func (c *Compiler) applyCommandTriggerOnSection(data *WorkflowData) error {
	toolsLog.Print("Workflow is command trigger, configuring command events")

	commandEventsMap, err := c.buildCommandTriggerEventsMap(data)
	if err != nil {
		return err
	}

	// Convert merged events to YAML
	data.Triggers.Names = triggers.Names(commandEventsMap)
	data.Triggers.LabelFilters = decodeLabelFilters(commandEventsMap)
	addDisplayImportedSkipSearchGates(commandEventsMap, data)
	mergedEventsYAML, err := yaml.MarshalWithOptions(map[string]any{"on": commandEventsMap}, yaml.IndentSequence(true))
	if err != nil {
		return fmt.Errorf("failed to marshal command events: %w", err)
	}
	yamlStr := strings.TrimSuffix(string(mergedEventsYAML), "\n")
	yamlStr = parser.QuoteCronExpressions(yamlStr)
	yamlStr = c.commentOutProcessedFieldsInOnSection(yamlStr, map[string]any{})
	data.Triggers.YAML = yamlStr

	// Add conditional logic for command workflows unless centralized mode is enabled.
	cmds := data.Triggers.Commands
	if !cmds.Slash.Centralized {
		// Inherited search gates used to be present in the other-events map.
		hasOtherEvents := len(cmds.Slash.OtherEvents) > 0 || hasSkipConditionsSearchGate(data)
		commandConditionTree, err := buildEventAwareCommandCondition(cmds.Slash.Names, cmds.Slash.Events, hasOtherEvents)
		if err != nil {
			return fmt.Errorf("failed to build command condition: %w", err)
		}

		derivedConditionTree := commandConditionTree
		if cmds.Label.Enabled() {
			labelConditionTree, err := buildLabelCommandCondition(cmds.Label.Names, cmds.Label.Events, false)
			if err != nil {
				return fmt.Errorf("failed to build combined label-command condition: %w", err)
			}
			derivedConditionTree = &conditions.OrNode{Left: commandConditionTree, Right: labelConditionTree}
		}
		data.If = RenderCondition(BuildConditionTree(data.If, derivedConditionTree.Render()))
	} else if cmds.Label.Enabled() {
		// Centralized command mode: label checks for dispatches derive from aw_context metadata.
		labelConditionTree, err := buildDispatchLabelCommandCondition(cmds.Label.Names, cmds.Label.Events)
		if err != nil {
			return fmt.Errorf("failed to build label-command condition: %w", err)
		}
		data.If = RenderCondition(BuildConditionTree(data.If, labelConditionTree.Render()))
	}
	return nil
}

// buildCommandTriggerEventsMap builds the events map for a slash_command/command trigger workflow.
// In centralized mode it uses workflow_dispatch; in decentralized mode it merges comment events.
// If label_command is also configured alongside the command trigger, it merges label events too.
func (c *Compiler) buildCommandTriggerEventsMap(data *WorkflowData) (map[string]any, error) {
	cmds := data.Triggers.Commands
	commandEventsMap := make(map[string]any)
	if cmds.Slash.Centralized {
		if len(cmds.Slash.OtherEvents) > 0 {
			maps.Copy(commandEventsMap, cmds.Slash.OtherEvents)
		}
		if _, hasWorkflowDispatch := commandEventsMap["workflow_dispatch"]; !hasWorkflowDispatch {
			commandEventsMap["workflow_dispatch"] = nil
		}
		return commandEventsMap, nil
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
	return commandEventsMap, nil
}

// applyLabelCommandTriggerOnSection generates the "on:" YAML section and job-level "if" condition
// for label_command trigger workflows.
func (c *Compiler) applyLabelCommandTriggerOnSection(data *WorkflowData) error {
	toolsLog.Print("Workflow is label-command trigger, configuring label events")

	labelEventsMap, hasDispatchItemNumber := c.buildLabelCommandEventsMap(data)
	if hasDispatchItemNumber {
		data.Triggers.HasDispatchItemNumber = true
	}

	// Convert merged events to YAML
	data.Triggers.Names = triggers.Names(labelEventsMap)
	data.Triggers.HasDispatchInputs = len(triggers.Inputs(labelEventsMap["workflow_dispatch"])) > 0
	addDisplayImportedSkipSearchGates(labelEventsMap, data)
	mergedEventsYAML, err := yaml.MarshalWithOptions(map[string]any{"on": labelEventsMap}, yaml.IndentSequence(true))
	if err != nil {
		return fmt.Errorf("failed to marshal label-command events: %w", err)
	}
	yamlStr := strings.TrimSuffix(string(mergedEventsYAML), "\n")
	yamlStr = parser.QuoteCronExpressions(yamlStr)
	yamlStr = c.commentOutProcessedFieldsInOnSection(yamlStr, map[string]any{})
	data.Triggers.YAML = yamlStr

	// Build the label-command condition
	label := data.Triggers.Commands.Label
	hasOtherEvents := len(label.OtherEvents) > 0 || hasSkipConditionsSearchGate(data)
	labelConditionTree, err := buildLabelCommandCondition(label.Names, label.Events, hasOtherEvents)
	if err != nil {
		return fmt.Errorf("failed to build label-command condition: %w", err)
	}
	if label.Decentralized {
		labelConditionTree, err = buildDispatchLabelCommandCondition(label.Names, label.Events)
		if err != nil {
			return fmt.Errorf("failed to build decentralized label-command condition: %w", err)
		}
	}
	data.If = RenderCondition(BuildConditionTree(data.If, labelConditionTree.Render()))
	return nil
}

// buildLabelCommandEventsMap builds the events map for a label_command trigger workflow.
// In decentralized mode it uses workflow_dispatch; in standard mode it generates label events.
// The returned bool is true when a workflow_dispatch item-number input was added, requiring
// the caller to set data.Triggers.HasDispatchItemNumber.
func (c *Compiler) buildLabelCommandEventsMap(data *WorkflowData) (map[string]any, bool) {
	label := data.Triggers.Commands.Label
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
func (c *Compiler) injectWorkflowDispatchForIssue(onSection string) string {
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

func applyWorkflowToolDefaults(data *WorkflowData, sandbox bool) {
	toolconfig.ApplyDefaults(data.Tools, toolconfig.Requirements{
		Sandbox:         sandbox,
		Steering:        safeoutputs.SteeringEnabled(data.SafeOutputs),
		GitCommands:     safeoutputs.NeedsGitCommands(data.SafeOutputs),
		OmitSandboxEdit: canOmitCopilotSDKEdit(data),
	})
}

func canOmitCopilotSDKEdit(data *WorkflowData) bool {
	engine := data.Engine
	if engine == nil || engine.ID != "copilot" || !engine.CopilotSDK || engine.Driver != "" || engine.Command != "" || engine.HarnessScript != "" {
		return false
	}
	// A restricted shell may not be able to write scratch files.
	tools := data.Tools
	if tools.BashRefused() || tools.Bash.Restricted() {
		return false
	}
	if data.Cache != "" || tools.Memory != (memory.Config{}) || isWorkQueueParticipant(data) {
		return false
	}
	if tools.LSP.StructuralDiffs || hasSecretMaskingSteps(data) || len(data.PostSteps) > 0 || hasPossiblePostAction(data) {
		return false
	}
	if agent := data.Sandbox.Agent; agent != nil {
		for _, mount := range agent.Mounts {
			if !strings.HasSuffix(mount, ":ro") {
				return false
			}
		}
	}
	for _, server := range tools.ResolvedMCPServers {
		if server != nil && len(server.Mounts) > 0 {
			return false
		}
	}
	return !hasFilePublishingOutput(data)
}

func hasFilePublishingOutput(data *WorkflowData) bool {
	out := data.SafeOutputs
	if out == nil {
		return false
	}
	if safeoutputs.NeedsGitCommands(out) || out.UploadAssets != nil || out.UploadArtifact != nil || out.UploadCodeCoverage != nil {
		return true
	}
	if out.CreateIssueArtifact != nil || out.CreatePullRequestArtifact != nil ||
		out.CreateIssues != nil && out.CreateIssues.EffectiveMaxIssueArtifacts() > 0 ||
		out.UpdateIssues != nil && out.UpdateIssues.EffectiveMaxIssueArtifacts() > 0 {
		return true
	}
	for _, script := range out.Scripts {
		if script == nil || script.ConnectorOptions == nil {
			return true
		}
	}
	for _, connector := range data.Connectors.Resolved {
		if connector.SafeOutputs != nil && slices.ContainsFunc(connector.SafeOutputs.SafeOutputNames(), connector.SafeOutputs.UsesStagedFile) {
			return true
		}
	}
	return len(out.Actions) > 0 || len(collectSafeJobArtifactPaths(out.Jobs)) > 0
}

// An action such as actions/cache can save files in a post hook even when
// the workflow only declares the action before the agent.
func hasPossiblePostAction(data *WorkflowData) bool {
	steps, err := data.BeforeAgentSteps()
	if err != nil {
		toolsLog.Printf("Cannot rule out post actions: %v", err)
		return true
	}
	for _, step := range steps {
		for nested := range step.WithParallel() {
			if _, ok := nested.Fields["uses"]; ok {
				return true
			}
		}
	}
	return false
}
