package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

// HasSafeOutputType checks if a SafeOutputsConfig has a specific safe output type defined
func HasSafeOutputType(config *model.SafeOutputsConfig, key string) bool {
	if config == nil {
		return false
	}

	if key == "threat-detection" {
		return config.ThreatDetection != nil
	}
	handler, ok := getSafeOutputHandlerByKey(key)
	if !ok {
		return false
	}

	return handler.typed.enabled(config)
}

// Mandatory handlers interpret an imported false as disabling only issue creation.
func PreserveImportedSystemHandlers(config map[string]any) {
	for key, value := range config {
		if enabled, ok := value.(bool); !ok || enabled {
			continue
		}
		if handler, ok := getSafeOutputHandlerByKey(key); ok && handler.typed.issueField != "" {
			config[key] = map[string]any{handler.typed.issueField: false}
		}
	}
}
func MergeExclusions(result *model.SafeOutputsConfig, exclusions map[string][]string) {
	for key, files := range exclusions {
		if handler, ok := getSafeOutputHandlerByKey(key); ok && handler.typed.mergeExclusions != nil {
			handler.typed.mergeExclusions(result, files)
		}
	}
}

func MergeHandlers(result, imported *model.SafeOutputsConfig, explicit map[string]struct{}) {
	for _, handler := range safeOutputHandlers {
		handler.typed.merge(result, imported, explicit)
	}
}
