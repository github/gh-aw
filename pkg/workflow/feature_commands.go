package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
)

func (c *Compiler) resolveCommands(
	onMap map[string]any,
	otherEvents map[string]any,
	workflowData *WorkflowData,
	markdownPath string,
) error {
	cfg, err := commands.Decode(onMap)
	if err != nil {
		return err
	}
	if cfg.Slash.Deprecated {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("The 'command:' trigger field is deprecated. Please use 'slash_command:' instead."))
		c.IncrementWarningCount()
	}
	resolved, err := commands.Resolve(cfg, commands.ResolveOptions{
		DefaultName: strings.TrimSuffix(filepath.Base(markdownPath), ".md"),
		OnEvents:    onMap,
		OtherEvents: otherEvents,
	})
	if err != nil {
		return err
	}

	workflowData.Slices.Commands = resolved
	syncCommandsCompatFields(workflowData, resolved)
	if resolved.HasAny() {
		workflowData.On = ""
	}
	return nil
}

// Keep the ten legacy WorkflowData command fields populated until 02e switches
// downstream readers onto workflowData.Slices.Commands.
func syncCommandsCompatFields(workflowData *WorkflowData, resolved commands.Config) {
	workflowData.Command = resolved.Slash.Names
	workflowData.CommandEvents = resolved.Slash.Events
	workflowData.CommandCentralized = resolved.Slash.Centralized
	workflowData.CommandPlaceholder = resolved.Slash.Placeholder
	workflowData.CommandOtherEvents = resolved.Slash.OtherEvents
	workflowData.LabelCommand = resolved.Label.Names
	workflowData.LabelCommandEvents = resolved.Label.Events
	workflowData.LabelCommandDecentralized = resolved.Label.Decentralized
	workflowData.LabelCommandOtherEvents = resolved.Label.OtherEvents
	if resolved.Label.Enabled() {
		workflowData.LabelCommandRemoveLabel = resolved.Label.RemoveLabel
	} else {
		workflowData.LabelCommandRemoveLabel = true
	}
}

func applyDryRunCommands(result *WorkflowData) {
	result.Slices.Commands = result.Slices.Commands.DryRun()
	result.LabelCommandRemoveLabel = result.Slices.Commands.Label.RemoveLabel
}
