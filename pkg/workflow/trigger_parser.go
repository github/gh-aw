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
func (c *resolver) parseOnSection(frontmatter map[string]any, t TriggerSummary, markdownPath string) (TriggerSummary, error) {
	triggerParserLog.Printf("Parsing on section: markdownPath=%s", markdownPath)
	onMap := triggerMapping(frontmatter["on"])
	var otherEvents map[string]any
	if onMap != nil {
		otherEvents = excludeMapKeys(onMap, "slash_command", "command", "label_command", "reaction", "status-comment", "stop-after", "github-token", "github-app", "needs", "activation-context")
	}

	var err error
	t.Commands, err = resolveCommands(&c.report, c.split, onMap, otherEvents, markdownPath)
	if err != nil {
		return t, err
	}
	t.ActivationFeedback, err = resolveActivationFeedback(onMap, t.Commands.HasAny())
	if err != nil {
		return t, err
	}
	if t.Commands.HasAny() {
		t.YAML = ""
		return t, nil
	}
	hasExtensions := t.ActivationFeedback.Reaction.Configured() || t.RunGating.StopAfterDeclared || t.ActivationFeedback.StatusComment.Configured()
	if len(otherEvents) == 0 || !hasExtensions {
		return t, nil
	}
	addDisplayImportedSkipSearchGates(otherEvents, t.SkipConditions)
	onEventsYAML, err := yaml.MarshalWithOptions(map[string]any{"on": otherEvents}, yaml.IndentSequence(true))
	if err == nil {
		yamlStr := strings.TrimSuffix(string(onEventsYAML), "\n")
		yamlStr = parser.QuoteCronExpressions(yamlStr)
		yamlStr = commentOutProcessedFieldsInOnSection(yamlStr, frontmatter)
		yamlStr = addZizmorIgnoreForWorkflowRun(yamlStr)
		t.YAML = yamlStr
	} else {
		t.YAML = extractTopLevelYAMLSection(frontmatter, "on")
	}
	return t, nil
}
