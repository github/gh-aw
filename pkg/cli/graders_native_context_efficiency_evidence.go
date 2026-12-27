package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
)

type nativeContextEvent struct {
	Type, Component, Phase, Path string
	Data, Provenance             map[string]any
	Index                        int
	record                       map[string]any
}

func decodeNativeContextEvents(payload json.RawMessage) ([]nativeContextEvent, error) {
	var records []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&records); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON")
	}
	if records == nil {
		return nil, errors.New("expected a unified session event array")
	}
	events := make([]nativeContextEvent, 0, len(records))
	for i, record := range records {
		typ, typeOK := record["type"].(string)
		data, dataOK := record["data"].(map[string]any)
		provenance, provenanceOK := record["provenance"].(map[string]any)
		if !typeOK || !dataOK || !provenanceOK {
			return nil, fmt.Errorf("invalid unified session event at index %d", i)
		}
		component, phase, path := nativeString(provenance["component"]), nativeString(provenance["phase"]), nativeString(provenance["path"])
		if typ == "session.checkpoint" && component == "collector" && phase == "conclusion" && path == "usage/aw_session.jsonl" {
			continue
		}
		events = append(events, nativeContextEvent{
			Type: typ, Component: component, Phase: phase, Path: path,
			Data: data, Provenance: provenance, Index: len(events), record: record,
		})
	}
	return events, nil
}

type nativeContextCoverage struct {
	Inference, TaskInference, Compaction, History, Actions bool
}

type nativeContextInference struct {
	AgentID, ConversationID, CallID, Purpose string
	Input, Output                            *int64
	Index                                    int
	Data                                     map[string]any
}

type nativeContextScope struct {
	agent, conversation string
}

type nativeContextSegmentTransition struct {
	scope         nativeContextScope
	before, after string
	index         int
}

type nativeContextEvidence struct {
	Coverage                                       nativeContextCoverage
	SourceIncomplete                               bool
	ObservedInferences, Inferences, TaskInferences []nativeContextInference
	segmentTransitions                             []nativeContextSegmentTransition
}

func nativeContextIdentity(value any) bool {
	return nativeProxyRequestID(value) != ""
}

func nativeContextToken(value any) *int64 {
	if count := nativeReceiptCount(value); count != nativeUnknownCount {
		return new(count)
	}
	return nil
}

func nativeContextFinalTokens(input, output *int64) *int64 {
	if input == nil || output == nil {
		return nil
	}
	if final := addNativeReceiptCounts(*input, *output); final != nativeUnknownCount {
		return new(final)
	}
	return nil
}

func nativeContextUsage(value any) (input, output *int64) {
	usage, _ := value.(map[string]any)
	overflow, hasOverflow := usage["overflowedTokens"]
	count := func(key string) *int64 {
		if hasOverflow {
			fields, ok := overflow.([]any)
			if !ok || slices.Contains(fields, any(key)) {
				return nil
			}
		}
		return nativeContextToken(usage[key])
	}
	base, read, write := count("inputTokens"), count("cacheReadInputTokens"), count("cacheCreationInputTokens")
	included, hasIncluded := usage["inputTokensIncludeCache"]
	if included == true || (!hasIncluded && read != nil && *read == 0 && write != nil && *write == 0) {
		input = base
	} else if included == false {
		input = nativeContextFinalTokens(nativeContextFinalTokens(base, read), write)
	}
	return input, count("outputTokens")
}

func collectNativeContextEvidence(events []nativeContextEvent) nativeContextEvidence {
	type callKey struct{ agent, conversation, id string }
	type callEntry struct {
		row         nativeContextInference
		conflicting bool
	}
	calls := make(map[callKey]int)
	var ordered []callEntry
	var result nativeContextEvidence
	var invalid, invalidTask bool
	var reports []nativeContextEvent
	for _, event := range events {
		if event.Component != "agent" || event.Phase != "agent" {
			continue
		}
		data := event.Data
		switch event.Type {
		case "context.coverage":
			reports = append(reports, event)
		case "context.inference":
			purpose, status := nativeString(data["purpose"]), nativeString(data["status"])
			if !nativeContextIdentity(data["agentId"]) || !nativeContextIdentity(data["conversationId"]) || !nativeContextIdentity(data["callId"]) ||
				(purpose != "task" && purpose != "compaction" && purpose != "auxiliary") || (status != "completed" && status != "failed") {
				invalid = true
				invalidTask = invalidTask || (purpose != "compaction" && purpose != "auxiliary")
				continue
			}
			key := callKey{nativeString(data["agentId"]), nativeString(data["conversationId"]), nativeString(data["callId"])}
			if index, exists := calls[key]; exists {
				previous := &ordered[index]
				if !equalNativeContextData(previous.row.Data, data) {
					previous.conflicting = true
					invalid = true
					invalidTask = invalidTask || purpose == "task" || previous.row.Purpose == "task"
				}
				continue
			}
			input, output := nativeContextUsage(data["usage"])
			calls[key] = len(ordered)
			ordered = append(ordered, callEntry{row: nativeContextInference{
				AgentID: key.agent, ConversationID: key.conversation, CallID: key.id, Purpose: purpose,
				Input: input, Output: output, Index: event.Index, Data: data,
			}})
		case "session.compaction_end":
			if data["status"] == "success" {
				result.segmentTransitions = append(result.segmentTransitions, nativeContextSegmentTransition{
					scope:  nativeContextScope{nativeString(data["agentId"]), nativeString(data["conversationId"])},
					before: nativeString(data["beforeSegmentId"]), after: nativeString(data["afterSegmentId"]), index: event.Index,
				})
			}
		}
	}

	result.SourceIncomplete = nativeContextSourceIncomplete(events, reports)
	covered := func(key string) bool {
		if result.SourceIncomplete {
			return false
		}
		var found bool
		for _, report := range reports {
			if value, ok := report.Data[key]; ok {
				if value != true {
					return false
				}
				found = true
			}
		}
		return found
	}
	result.Coverage = nativeContextCoverage{
		Inference: covered("inference"), TaskInference: covered("taskInference"), Compaction: covered("compaction"),
		History: covered("history"), Actions: covered("actions"),
	}
	result.ObservedInferences = make([]nativeContextInference, 0, len(ordered))
	if result.Coverage.Inference && !invalid {
		result.Inferences = make([]nativeContextInference, 0, len(ordered))
	}
	if (result.Coverage.Inference || result.Coverage.TaskInference) && !invalidTask {
		result.TaskInferences = make([]nativeContextInference, 0)
	}
	for _, entry := range ordered {
		if !entry.conflicting {
			result.ObservedInferences = append(result.ObservedInferences, entry.row)
		}
		if result.Inferences != nil {
			result.Inferences = append(result.Inferences, entry.row)
		}
		if result.TaskInferences != nil && entry.row.Purpose == "task" {
			result.TaskInferences = append(result.TaskInferences, entry.row)
		}
	}
	return result
}

func nativeContextCanonicalPath(path string) bool {
	return path == "agent-session.jsonl" || path == "sandbox/agent/logs/pi-streaming.jsonl" || path == "pi-streaming.jsonl"
}

func nativeContextSourceIncomplete(events, reports []nativeContextEvent) bool {
	sources := make(map[string]struct{})
	var hasCanonicalReport bool
	for _, event := range reports {
		if path, ok := event.Provenance["path"].(string); ok {
			sources[path] = struct{}{}
			hasCanonicalReport = hasCanonicalReport || nativeContextCanonicalPath(path)
		}
	}
	var manifests []nativeContextEvent
	for _, event := range events {
		if event.Type == "session.collection_warning" {
			if path, ok := event.Data["path"].(string); ok {
				if _, exists := sources[path]; exists || nativeContextCanonicalPath(path) {
					return true
				}
			}
		}
		if hasCanonicalReport && event.Type == "session.collection" && event.Component == "collector" && event.Phase == "conclusion" && event.Path == "usage/aw_session.jsonl" {
			manifests = append(manifests, event)
		}
	}
	if len(manifests) == 0 {
		return false
	}
	actual := make(map[string]map[int64]map[string]any)
	for _, event := range events {
		if event.Component != "agent" || event.Phase != "agent" || !nativeContextCanonicalPath(event.Path) {
			continue
		}
		index := nativeReceiptCount(event.Provenance["index"])
		if index == nativeUnknownCount {
			return true
		}
		if actual[event.Path] == nil {
			actual[event.Path] = make(map[int64]map[string]any)
		}
		indexed := actual[event.Path]
		if previous, ok := indexed[index]; ok && !equalNativeJSON(previous, event.record) {
			return true
		}
		indexed[index] = event.record
	}
	for _, manifest := range manifests {
		sources, ok := manifest.Data["sources"].([]any)
		if !ok {
			return true
		}
		declared := make(map[string]struct{})
		for _, raw := range sources {
			source, _ := raw.(map[string]any)
			path := nativeString(source["path"])
			if source["component"] != "agent" || source["phase"] != "agent" || !nativeContextCanonicalPath(path) {
				continue
			}
			count := nativeReceiptCount(source["events"])
			indexed := actual[path]
			_, alreadyDeclared := declared[path]
			if alreadyDeclared || count != int64(len(indexed)) {
				return true
			}
			for index := range indexed {
				if index >= count {
					return true
				}
			}
			declared[path] = struct{}{}
		}
		for path := range actual {
			if _, exists := declared[path]; !exists {
				return true
			}
		}
	}
	return false
}

// Inference fingerprints use JSON.stringify semantics, unlike inventory receipts
// which compare the original JavaScript values (including signed zero).
func equalNativeContextData(a, b any) bool {
	numeric := func(value any) any {
		if number, ok := value.(json.Number); ok {
			f, _ := number.Float64()
			if !math.IsInf(f, 0) {
				return f
			}
			return nil
		}
		return value
	}
	switch a := a.(type) {
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for key, value := range a {
			if other, ok := b[key]; !ok || !equalNativeContextData(value, other) {
				return false
			}
		}
		return true
	case []any:
		b, ok := b.([]any)
		return ok && slices.EqualFunc(a, b, equalNativeContextData)
	}
	return numeric(a) == numeric(b)
}

func nativeContextObservedMeasurement(value any, sampleSize int, interpretation string) map[string]any {
	result := map[string]any{
		"value":    value,
		"evidence": map[string]any{"mode": "observed", "interpretation": interpretation, "sampleSize": sampleSize},
	}
	if sampleSize == 0 {
		result["value"] = nil
		result["message"] = "No usable observations were recorded."
	} else if value == nil {
		result["message"] = "The observed statistic is undefined or exceeds numeric precision."
	}
	return result
}
