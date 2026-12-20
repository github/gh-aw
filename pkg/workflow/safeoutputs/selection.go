package safeoutputs

import (
	"fmt"
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// SelectImport removes shadowed implementations from a normalized import and
// returns them for protected-file and PR defaults. Check conflicts in schema order.
func SelectImport(config map[string]any, keys []string, main, seen map[string]struct{}) (map[string]any, error) {
	shadowed := make(map[string]any)
	for _, key := range keys {
		value, supplied := config[key]
		if !supplied {
			continue
		}
		if _, overridden := main[key]; overridden {
			shadowed[key] = value
			delete(config, key)
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("safe-outputs conflict: '%s' is defined in multiple imported workflows. Each safe-output type can only be defined once", key)
		}
		seen[key] = struct{}{}
	}
	return shadowed, nil
}

// NormalizeMissingReportKeys prefers canonical settings over legacy aliases.
func NormalizeMissingReportKeys(outputMap map[string]any) map[string]any {
	if outputMap == nil {
		return nil
	}
	normalized := maps.Clone(outputMap)
	for _, kind := range []string{"tool", "data"} {
		legacy, canonical := "missing-"+kind, "report-missing-"+kind
		if value, exists := normalized[legacy]; exists {
			if _, canonicalExists := normalized[canonical]; !canonicalExists {
				normalized[canonical] = value
			}
			delete(normalized, legacy)
		}
	}
	return normalized
}

// Authored records choices before implicit handlers and PR defaults are applied.
func Authored(config map[string]any) model.SafeOutputMergePresence {
	if config == nil {
		return model.SafeOutputMergePresence{}
	}
	presence := model.SafeOutputMergePresence{Keys: make(map[string]struct{}, len(config))}
	for key := range config {
		presence.Keys[key] = struct{}{}
	}
	pr, _ := config["create-pull-request"].(map[string]any)
	_, presence.PRExpires = pr["expires"]
	_, presence.PRDraft = pr["draft"]
	return presence
}
