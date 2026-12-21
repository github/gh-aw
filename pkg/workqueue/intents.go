package workqueue

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Staged intent bounds and versions.
const (
	intentVersion  = 6
	maxIntentBytes = runtimeIntentBytes
	maxIntents     = runtimeIntents
)

// finishOutcomes are the outcomes a worker may stage for its Claim.
var finishOutcomes = runtimeEnums["FinishOutcome"]

var (
	finishIntentFields = runtimeRecords["FinishIntent"].Required
)

// readIntentText reads a staged intent file; an absent file is empty.
func readIntentText(filename string) (string, error) {
	info, err := os.Stat(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxIntentBytes {
		return "", protocol.PlainError("work_queue_intent_limit")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	if len(data) > maxIntentBytes {
		return "", protocol.PlainError("work_queue_intent_limit")
	}
	if !utf8.Valid(data) {
		return "", protocol.PlainError("work_queue_intent_transport_invalid")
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
		if !protocol.IsBlank(lines[index]) {
			nonblank++
			if nonblank > maxIntents {
				return nil, protocol.PlainError("work_queue_intent_limit")
			}
		}
	}
	return lines, nil
}

// readFinishIntents reads staged Claim outcomes in first-staged order. A
// malformed or conflicting line fails the whole file.
func readFinishIntents(filename string) ([]finishIntent, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return nil, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return nil, err
	}
	intents := []finishIntent{}
	for _, line := range lines {
		if protocol.IsBlank(line) {
			continue
		}
		invalid := protocol.PlainError("work_queue_finish_intent_invalid")
		value, err := protocol.DecodeStrict([]byte(line))
		if err != nil {
			return nil, invalid
		}
		record, err := protocol.Closed(value, finishIntentFields, nil, "finish intent", "ledger_invalid")
		if err != nil {
			return nil, invalid
		}
		handle, err := protocol.Identity(record["claim_handle"], "Claim handle")
		if err != nil {
			return nil, invalid
		}
		outcome, _ := record["outcome"].(string)
		if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(finishOutcomes, outcome) {
			return nil, invalid
		}
		index := slices.IndexFunc(intents, func(intent finishIntent) bool { return intent.ClaimHandle == handle })
		if index < 0 {
			intents = append(intents, finishIntent{Version: intentVersion, ClaimHandle: handle, Outcome: outcome})
		} else if intents[index].Outcome != outcome {
			return nil, invalid
		}
	}
	return intents, nil
}
