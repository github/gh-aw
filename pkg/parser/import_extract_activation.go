package parser

import "github.com/github/gh-aw/pkg/jsonutil"

// extractActivationFields extracts activation and authentication-related fields from
// the frontmatter map: bots, top-level github-app, and checkout.
//
// Side effects: acc.bots, acc.botsSet, acc.topLevelGitHubApp, acc.checkouts.
func (acc *importAccumulator) extractActivationFields(fm map[string]any, item importQueueItem) {
	acc.mergeBots(fm)
	acc.extractTopLevelGitHubAppField(fm, item.fullPath)
	acc.extractCheckoutField(fm, item.fullPath)
}
func (acc *importAccumulator) mergeBots(fm map[string]any) {
	mergeJSONStringListField(fm, "bots", "[]", acc.botsSet, &acc.bots, func(m map[string]any, field string) (string, error) {
		return extractOnSectionFieldFromMap(m, field)
	})
}
func mergeJSONStringListField(
	fm map[string]any,
	field, emptyValue string,
	seen map[string]bool,
	merged *[]string,
	extractor func(map[string]any, string) (string, error),
) {
	content, err := extractor(fm, field)
	if err != nil || content == "" || content == emptyValue {
		return
	}
	var imported []string
	if jsonErr := jsonutil.UnmarshalString(content, &imported); jsonErr != nil {
		return
	}
	for _, value := range imported {
		if !seen[value] {
			seen[value] = true
			*merged = append(*merged, value)
		}
	}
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
