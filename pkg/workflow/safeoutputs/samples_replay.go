package safeoutputs

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// SafeOutputsMissingSamples returns the frontmatter keys of enabled,
// non-builtin safe outputs that declare no `samples:` entries. Under samples
// replay these handlers are never exercised: the agent is replaced by the
// deterministic driver, so a handler without samples silently produces no
// output at all. The keys are returned in a deterministic (sorted) order.
func SafeOutputsMissingSamples(config *model.SafeOutputsConfig) []string {
	if config == nil {
		return nil
	}
	var keys []string
	for _, handler := range safeOutputHandlers {
		if handler.Builtin || handler.Key == "" || handler.StructField == "" || handler.ToolName == "" {
			continue
		}
		base := BaseForField(config, handler.StructField)
		if base == nil || len(base.Samples) > 0 {
			continue
		}
		keys = append(keys, ToolDisplayKey(handler.Key))
	}
	for name, script := range config.Scripts {
		if script != nil && script.ConnectorOptions != nil && len(script.ConnectorOptions.Samples) == 0 {
			keys = append(keys, name)
		}
	}
	slices.Sort(keys)
	return keys
}
