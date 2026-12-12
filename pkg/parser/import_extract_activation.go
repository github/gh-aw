package parser

import "github.com/github/gh-aw/pkg/jsonutil"

// extractActivationFields extracts activation-related fields from
// the frontmatter map: bots and checkout.
//
// Side effects: acc.bots, acc.botsSet, acc.checkouts.
func (acc *importAccumulator) extractActivationFields(fm map[string]any, item importQueueItem) {
	acc.mergeBots(fm)
	acc.extractCheckoutField(fm, item.fullPath)
}
func (acc *importAccumulator) mergeBots(fm map[string]any) {
	content, err := extractOnSectionFieldFromMap(fm, "bots")
	if err != nil || content == "" || content == "[]" {
		return
	}
	var imported []string
	if jsonErr := jsonutil.UnmarshalString(content, &imported); jsonErr != nil {
		return
	}
	for _, value := range imported {
		if !acc.botsSet[value] {
			acc.botsSet[value] = true
			acc.bots = append(acc.bots, value)
		}
	}
}
