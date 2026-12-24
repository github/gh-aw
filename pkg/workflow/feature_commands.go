package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
)

func resolveCommands(report *diagnostics.Reporter, split bool,
	onMap map[string]any,
	otherEvents map[string]any,
	markdownPath string,
) (commands.Config, error) {
	cfg, err := commands.Decode(onMap)
	if err != nil {
		return commands.Config{}, err
	}
	if cfg.Slash.Deprecated {
		report.Warning(console.FormatWarningMessage("The 'command:' trigger field is deprecated. Please use 'slash_command:' instead."))
	}
	// Split callers have no command router. Resolve native events before
	// conflict validation so the callee enforces command matching and access.
	if split {
		cfg.Slash.Centralized = false
	}
	return commands.Resolve(cfg, commands.ResolveOptions{
		DefaultName: strings.TrimSuffix(filepath.Base(markdownPath), ".md"),
		OnEvents:    onMap,
		OtherEvents: otherEvents,
	})
}
