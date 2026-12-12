package parser

import "github.com/github/gh-aw/pkg/jsonutil"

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
