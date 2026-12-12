// Package botalias expands and detects Copilot bot name aliases.
package botalias

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var log = logger.New("workflow:bot_aliases")

// copilotBotSet is a fast-lookup set built from constants.CopilotBotNames.
// Any entry in this set triggers expansion to the full CopilotBotNames list.
var copilotBotSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(constants.CopilotBotNames))
	for _, name := range constants.CopilotBotNames {
		set[name] = struct{}{}
	}
	return set
}()

// Expand expands any entry found in constants.CopilotBotNames to the full set
// of Copilot identifiers. Other entries are passed through unchanged and
// duplicates are removed.
//
// A nil or empty input slice is returned as-is so callers can distinguish
// "no bots configured" (nil) from "bots field present but empty" ([]string{}).
func Expand(bots []string) []string {
	if len(bots) == 0 {
		return bots
	}
	if !HasCopilot(bots) {
		return bots
	}
	expanded := make([]string, 0, len(bots)*len(constants.CopilotBotNames))
	for _, b := range bots {
		if setutil.Contains(copilotBotSet, b) {
			expanded = append(expanded, constants.CopilotBotNames...)
		} else {
			expanded = append(expanded, b)
		}
	}
	result := sliceutil.Deduplicate(expanded)
	log.Printf("Expanded bot names: input=%d, output=%d", len(bots), len(result))
	return result
}

// HasCopilot reports whether bots contains any identifier in constants.CopilotBotNames.
func HasCopilot(bots []string) bool {
	for _, bot := range bots {
		if setutil.Contains(copilotBotSet, bot) {
			return true
		}
	}
	return false
}
