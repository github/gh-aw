package workqueue

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Staged intent bounds and versions.
const (
	IntentVersion  = 6
	MaxIntentBytes = 4 * 1024 * 1024
	MaxIntents     = 256
)

// FinishOutcomes are the outcomes a worker may stage for its Claim.
var FinishOutcomes = []string{"completed", "failed"}

var finishIntentFields = []string{"version", "claim_handle", "outcome"}

// readIntentText reads a staged intent file; an absent file is empty.
func readIntentText(filename string) (string, error) {
	info, err := os.Stat(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxIntentBytes {
		return "", plainError("work_queue_intent_limit")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	if len(data) > MaxIntentBytes {
		return "", plainError("work_queue_intent_limit")
	}
	if !utf8.Valid(data) {
		return "", plainError("work_queue_intent_transport_invalid")
	}
	return string(data), nil
}

// intentLines splits text into lines (dropping a trailing "\r" per line), as
// jsonl_helpers.iterateLines does, enforcing MaxIntents nonblank lines.
func intentLines(text string) ([]string, error) {
	lines := strings.Split(text, "\n")
	nonblank := 0
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
		if !blankLine(lines[index]) {
			nonblank++
			if nonblank > MaxIntents {
				return nil, plainError("work_queue_intent_limit")
			}
		}
	}
	return lines, nil
}

// blankLine mirrors JavaScript String.prototype.trim() emptiness.
func blankLine(line string) bool {
	return strings.TrimFunc(line, jsWhitespace) == ""
}

// jsWhitespace is the JavaScript WhiteSpace and LineTerminator set.
func jsWhitespace(r rune) bool {
	return r == '\uFEFF' || unicode.Is(unicode.Zs, r) || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == '\u2028' || r == '\u2029'
}

// ReadFinishIntents reads staged Claim outcomes in first-staged order. A
// malformed or conflicting line fails the whole file.
func ReadFinishIntents(filename string) ([]FinishIntent, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return nil, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return nil, err
	}
	intents := []FinishIntent{}
	for _, line := range lines {
		if blankLine(line) {
			continue
		}
		invalid := plainError("work_queue_finish_intent_invalid")
		value, err := decodeStrict([]byte(line))
		if err != nil {
			return nil, invalid
		}
		record, err := closed(value, finishIntentFields, nil, "finish intent", "ledger_invalid")
		if err != nil {
			return nil, invalid
		}
		handle, err := identity(record["claim_handle"], "Claim handle")
		if err != nil {
			return nil, invalid
		}
		outcome, _ := record["outcome"].(string)
		if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(FinishOutcomes, outcome) {
			return nil, invalid
		}
		index := slices.IndexFunc(intents, func(intent FinishIntent) bool { return intent.ClaimHandle == handle })
		if index < 0 {
			intents = append(intents, FinishIntent{Version: IntentVersion, ClaimHandle: handle, Outcome: outcome})
		} else if intents[index].Outcome != outcome {
			return nil, invalid
		}
	}
	return intents, nil
}
