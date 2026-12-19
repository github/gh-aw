package workflow

import (
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var triggerParserLog = logger.New("workflow:trigger_parser")

// parseOnSection handles parsing of the "on" section from frontmatter, resolving command triggers
// and trigger-dependent features while detecting conflicts with other event types.
func (c *Compiler) parseOnSection(frontmatter map[string]any, workflowData *WorkflowData, markdownPath string) error {
	triggerParserLog.Printf("Parsing on section: workflow=%s, markdownPath=%s", workflowData.DisplayName, markdownPath)
	onMap := triggerMapping(frontmatter["on"])
	var otherEvents map[string]any
	if onMap != nil {
		otherEvents = excludeMapKeys(onMap, "slash_command", "command", "label_command", "reaction", "status-comment", "stop-after", "github-token", "github-app", "needs", "activation-context")
	}

	if err := c.resolveCommands(onMap, otherEvents, workflowData, markdownPath); err != nil {
		return err
	}

	hasCommandTrigger := workflowData.Triggers.Commands.HasAny()
	if err := c.resolveActivationFeedback(workflowData, onMap, hasCommandTrigger); err != nil {
		return err
	}

	c.finalizeNonCommandOnSection(workflowData, hasCommandTrigger, workflowData.Triggers.RunGating.StopAfterDeclared, otherEvents, frontmatter)
	return nil
}

// finalizeNonCommandOnSection re-renders the filtered on: section for non-command workflows
// that declare gh-aw on.* extensions (reaction, status-comment, or stop-after) alongside events.
func (c *Compiler) finalizeNonCommandOnSection(
	workflowData *WorkflowData,
	hasCommandTrigger, hasStopAfter bool,
	otherEvents map[string]any,
	frontmatter map[string]any,
) {
	if hasCommandTrigger || len(otherEvents) == 0 {
		return
	}
	hasReaction := workflowData.Triggers.ActivationFeedback.Reaction.Configured()
	hasStatusComment := workflowData.Triggers.ActivationFeedback.StatusComment.Configured()
	if !hasReaction && !hasStopAfter && !hasStatusComment {
		return
	}
	addDisplayImportedSkipSearchGates(otherEvents, workflowData)
	onEventsYAML, err := yaml.MarshalWithOptions(map[string]any{"on": otherEvents}, yaml.IndentSequence(true))
	if err == nil {
		yamlStr := strings.TrimSuffix(string(onEventsYAML), "\n")
		yamlStr = parser.QuoteCronExpressions(yamlStr)
		yamlStr = c.commentOutProcessedFieldsInOnSection(yamlStr, frontmatter)
		yamlStr = c.addZizmorIgnoreForWorkflowRun(yamlStr)
		workflowData.Triggers.YAML = yamlStr
	} else {
		workflowData.Triggers.YAML = c.extractTopLevelYAMLSection(frontmatter, "on")
	}
}
