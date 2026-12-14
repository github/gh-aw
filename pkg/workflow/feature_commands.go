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
	if resolved.HasAny() {
		workflowData.Triggers.YAML = ""
	}
	return nil
}
