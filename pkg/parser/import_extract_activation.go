package parser

import "github.com/github/gh-aw/pkg/jsonutil"

// extractActivationFields extracts activation and authentication-related fields from
// the frontmatter map: top-level github-app and checkout.
//
// Side effects: acc.topLevelGitHubApp, acc.checkouts.
func (acc *importAccumulator) extractActivationFields(fm map[string]any, item importQueueItem) {
	acc.extractTopLevelGitHubAppField(fm, item.fullPath)
	acc.extractCheckoutField(fm, item.fullPath)
}
func (acc *importAccumulator) extractTopLevelGitHubAppField(fm map[string]any, fullPath string) {
	if acc.topLevelGitHubApp == "" {
		if appJSON, appErr := extractFieldJSONFromMap(fm, "github-app", ""); appErr == nil {
			if validated := validateGitHubAppJSON(appJSON); validated != "" {
				acc.topLevelGitHubApp = validated
				parserLog.Printf("Extracted top-level github-app from import: %s", fullPath)
			}
		}
	}
}

// validateGitHubAppJSON validates that a JSON-encoded GitHub App configuration has the required
// string fields ((client-id or app-id) and private-key). Returns the input JSON if valid, or "" otherwise.
func validateGitHubAppJSON(appJSON string) string {
	if appJSON == "" || appJSON == "null" {
		return ""
	}
	var appMap map[string]any
	if err := jsonutil.UnmarshalString(appJSON, &appMap); err != nil {
		return ""
	}
	_, hasClientID := appMap["client-id"].(string)
	_, hasAppID := appMap["app-id"].(string)
	if !hasClientID && !hasAppID {
		return ""
	}
	if _, hasKey := appMap["private-key"].(string); !hasKey {
		return ""
	}
	return appJSON
}
