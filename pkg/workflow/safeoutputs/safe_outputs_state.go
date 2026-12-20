package safeoutputs

import (
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// ========================================
// Safe Output State Inspection
// ========================================
func DefaultReportIncompleteCreateIssue(config *model.SafeOutputsConfig) string {
	withoutConnectors := *config
	withoutConnectors.Scripts = maps.Clone(config.Scripts)
	hasConnector := false
	for name, script := range withoutConnectors.Scripts {
		if script != nil && script.ConnectorInputSchema != nil {
			hasConnector = true
			delete(withoutConnectors.Scripts, name)
		}
	}
	if hasConnector && !HasNonBuiltinSafeOutputsEnabled(&withoutConnectors) {
		return "false"
	}
	return "true"
}

// HasAnySafeOutputEnabled reports whether any safe output field is non-nil.
func HasAnySafeOutputEnabled(safeOutputs *model.SafeOutputsConfig) bool {
	return hasEnabledSafeOutput(safeOutputs, true)
}

// Advisory diagnostics do not count as actions, but routed continuations do.
func HasNonBuiltinSafeOutputsEnabled(safeOutputs *model.SafeOutputsConfig) bool {
	return hasEnabledSafeOutput(safeOutputs, false)
}

func hasEnabledSafeOutput(safeOutputs *model.SafeOutputsConfig, includeBuiltin bool) bool {
	if safeOutputs == nil {
		return false
	}

	// Custom safe-jobs, scripts, and actions are always non-builtin
	if len(safeOutputs.Jobs) > 0 || len(safeOutputs.Scripts) > 0 || len(safeOutputs.Actions) > 0 {
		return true
	}

	for _, handler := range safeOutputHandlers {
		if handler.typed.enabled(safeOutputs) && (includeBuiltin || !safeOutputHandlerBuiltin(safeOutputs, handler)) {
			return true
		}
	}
	return false
}
