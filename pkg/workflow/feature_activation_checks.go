package workflow

import (
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
)

var activationChecksLog = logger.New("workflow:activation_checks")

func (c *resolver) resolveActivationChecks(
	frontmatter map[string]any,
	strict bool,
) (activationchecks.Config, error) {
	var checkForUpdates any
	var onMap map[string]any
	if frontmatter != nil {
		checkForUpdates = frontmatter["check-for-updates"]
		onMap, _ = frontmatter["on"].(map[string]any)
	}
	cfg, err := activationchecks.Decode(checkForUpdates, onMap)
	if err != nil {
		return activationchecks.Config{}, err
	}
	resolved, warning, err := activationchecks.Resolve(cfg, strict)
	if err != nil {
		return activationchecks.Config{}, err
	}
	if warning != "" {
		activationChecksLog.Print("check-for-updates: false detected in non-strict mode")
		c.report.Warning(console.FormatWarningMessage(warning))
	}
	return resolved, nil
}

func (c *compilation) validateActivationChecksForCompile(data *WorkflowData, markdownPath string) error {
	if _, _, err := activationchecks.Resolve(data.Triggers.ActivationChecks, c.settings.workflowStrict(data.WorkflowPolicy)); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	return nil
}

// ParseStaleCheckMode returns whether stale checks are disabled or use full body checking.
func ParseStaleCheckMode(frontmatter map[string]any) (disabled, full bool) {
	raw, ok := extractOnTriggerValue(frontmatter, "stale-check")
	if !ok {
		return false, false
	}
	mode, err := activationchecks.DecodeStaleCheck(raw)
	if err != nil {
		return false, false
	}
	return mode == activationchecks.StaleCheckDisabled, mode == activationchecks.StaleCheckFull
}
