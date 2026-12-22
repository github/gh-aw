package workflow

import (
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
		c.emitCountedWarning(console.FormatWarningMessage("The 'command:' trigger field is deprecated. Please use 'slash_command:' instead."))
	}
	// Split callers have no command router. Resolve native events before
	// conflict validation so the callee enforces command matching and access.
	if c.split {
		cfg.Slash.Centralized = false
	}
	resolved, err := commands.Resolve(cfg, commands.ResolveOptions{
		DefaultName: strings.TrimSuffix(filepath.Base(markdownPath), ".md"),
		OnEvents:    onMap,
		OtherEvents: otherEvents,
	})
	if err != nil {
		return err
	}

	workflowData.Triggers.Commands = resolved
	if resolved.HasAny() {
		workflowData.Triggers.YAML = ""
	}
	return nil
}
