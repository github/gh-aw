package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// nativeContextMemoryGraderIDs are the compaction, history-retrieval and
// post-compaction action-window graders replayed from
// context_memory_evidence_graders.cjs.
var nativeContextMemoryGraderIDs = []string{
	"compaction-count",
	"compaction-failure-rate",
	"compaction-overhead-ratio",
	"compaction-retention-ratio",
	"compaction-tokens-reclaimed",
	"actions-per-compaction",
	"compaction-summary-tokens",
	"compaction-latency",
	"history-retrieval-count",
	"history-retrieval-hit-rate",
	"history-retrieval-failure-rate",
	"history-retrieval-tokens",
	"history-retrieval-overhead",
	"history-retrieval-redundancy-rate",
	"history-retrieval-latency",
	"history-retrieval-truncation-rate",
	"history-retrieval-depth",
	"post-compaction-repetition-rate",
	"post-compaction-recall-rate",
}

// Observed-mode interpretation per supported grader (OBSERVED_MEMORY_IDS).
var nativeObservedContextMemoryIDs = map[string]string{
	"compaction-count":                  "lower-bound",
	"compaction-failure-rate":           "sample-statistic",
	"compaction-overhead-ratio":         "sample-statistic",
	"compaction-retention-ratio":        "sample-statistic",
	"compaction-tokens-reclaimed":       "lower-bound",
	"compaction-summary-tokens":         "lower-bound",
	"compaction-latency":                "lower-bound",
	"history-retrieval-count":           "lower-bound",
	"history-retrieval-hit-rate":        "sample-statistic",
	"history-retrieval-failure-rate":    "sample-statistic",
	"history-retrieval-tokens":          "lower-bound",
	"history-retrieval-latency":         "lower-bound",
	"history-retrieval-truncation-rate": "sample-statistic",
}

const nativeContextMemoryDefaultWindow = 5

var nativeContextLossMarker = regexp.MustCompile(`(?i)\*{3}|\[(?:redacted|truncated\b[^\]]*)\]|<redacted>|\(truncated\)`)

// gradeNativeContextMemory returns the raw JavaScript grader result: numeric or
// null values are wrapped as {"value": ...}; messages and observed evidence are
// preserved. Errors report invalid configuration or session decoding.
func gradeNativeContextMemory(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	if !slices.Contains(nativeContextMemoryGraderIDs, grader.ID) {
		return nil, fmt.Errorf("unsupported native context memory grader %s", grader.ID)
	}
	events, err := decodeNativeContextEvents(payload)
	if err != nil {
		return nil, err
	}
	observed := false
	if mode, ok := grader.Config["evidence-mode"]; ok {
		_, supported := nativeObservedContextMemoryIDs[grader.ID]
		if !supported || (mode != "observed" && mode != "whole-run") {
			return nil, errors.New("config.evidence-mode must be observed or whole-run on a supported context grader")
		}
		if mode == "observed" && grader.Threshold != nil {
			return nil, errors.New("config.evidence-mode observed does not support a threshold")
		}
		observed = mode == "observed"
	}
	window := nativeContextMemoryDefaultWindow
	if grader.ID == "post-compaction-repetition-rate" || grader.ID == "post-compaction-recall-rate" {
		if raw, ok := grader.Config["action-window"]; ok {
			value, valid := nativeContextConfigNumber(raw)
			if !valid || math.Trunc(value) != value || value < 1 || value > 1000 {
				return nil, errors.New("config.action-window must be an integer from 1 to 1000")
			}
			window = int(value)
		}
	}
	memory := newNativeContextMemory(events)
	evidence := collectNativeContextEvidence(events)
	if observed {
		return memory.observed(evidence.ObservedInferences, evidence.SourceIncomplete)[grader.ID], nil
	}
	return memory.wholeRun(evidence, window)[grader.ID], nil
}

func nativeContextConfigNumber(raw any) (float64, bool) {
	switch value := raw.(type) {
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case uint64:
		return float64(value), true
	case float64:
		return value, finiteNative(value)
	case json.Number:
		parsed, err := value.Float64()
		return parsed, err == nil && finiteNative(parsed)
	}
	return 0, false
}

// nativeJSUndefined distinguishes an absent field from JSON null, matching
// JavaScript's undefined versus null semantics.
type nativeJSUndefined struct{}

var nativeUndefined any = nativeJSUndefined{}

func nativeJSField(data map[string]any, key string) any {
	if value, ok := data[key]; ok {
		return value
	}
	return nativeUndefined
}

func nativeJSIsUndefined(value any) bool {
	_, ok := value.(nativeJSUndefined)
	return ok
}

func nativeJSCoalesce(value, fallback any) any {
	if value == nil || nativeJSIsUndefined(value) {
		return fallback
	}
	return value
}

func nativeJSNumber(value any) (float64, bool) {
	switch value := value.(type) {
	case json.Number:
		// Out-of-range literals parse to ±Infinity, as in JSON.parse.
		parsed, err := strconv.ParseFloat(string(value), 64)
		var numErr *strconv.NumError
		if err != nil && (!errors.As(err, &numErr) || !errors.Is(numErr.Err, strconv.ErrRange)) {
			return 0, false
		}
		return parsed, true
	case float64:
		return value, true
	}
	return 0, false
}

// nativeJSStrictEqual implements === over decoded JSON; distinct objects and
// arrays are never identical.
func nativeJSStrictEqual(a, b any) bool {
	switch a := a.(type) {
	case nativeJSUndefined:
		return nativeJSIsUndefined(b)
	case nil:
		return b == nil
	case string:
		other, ok := b.(string)
		return ok && a == other
	case bool:
		other, ok := b.(bool)
		return ok && a == other
	case json.Number, float64:
		x, okA := nativeJSNumber(a)
		y, okB := nativeJSNumber(b)
		return okA && okB && x == y
	}
	return false
}

func nativeContextCount(value any) (float64, bool) {
	number, ok := nativeJSNumber(value)
	return number, ok && finiteNative(number) && number >= 0 && math.Trunc(number) == number && number <= nativeMaxSafeCount
}

func nativeContextDuration(value any) (float64, bool) {
	number, ok := nativeJSNumber(value)
	return number, ok && finiteNative(number) && number >= 0
}

func nativeJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func nativeContextMemoryIdentity(value any) bool {
	text, ok := value.(string)
	return ok && text != "" && strings.TrimFunc(text, nativeJSWhitespace) == text && !nativeContextLossMarker.MatchString(text)
}

func nativeContextMemoryScope(data map[string]any) (string, bool) {
	if !nativeContextMemoryIdentity(data["agentId"]) || !nativeContextMemoryIdentity(data["conversationId"]) {
		return "", false
	}
	return nativeJSStableStringify([]any{data["agentId"], data["conversationId"]}), true
}

// nativeJSStableStringify reproduces stableStringify from grader_session.cjs,
// including JSON.stringify string escaping and number formatting, because
// action fingerprints are searched for loss markers as text.
func nativeJSStableStringify(value any) string {
	var builder strings.Builder
	writeNativeJSStable(&builder, value)
	return builder.String()
}

func writeNativeJSStable(builder *strings.Builder, value any) {
	switch value := value.(type) {
	case nil:
		builder.WriteString("null")
	case bool:
		builder.WriteString(strconv.FormatBool(value))
	case string:
		writeNativeJSString(builder, value)
	case json.Number, float64:
		number, _ := nativeJSNumber(value)
		builder.WriteString(nativeJSNumberText(number))
	case []any:
		builder.WriteByte('[')
		for index, item := range value {
			if index > 0 {
				builder.WriteByte(',')
			}
			writeNativeJSStable(builder, item)
		}
		builder.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.SortFunc(keys, compareUTF16)
		builder.WriteByte('{')
		for index, key := range keys {
			if index > 0 {
				builder.WriteByte(',')
			}
			writeNativeJSString(builder, key)
			builder.WriteByte(':')
			writeNativeJSStable(builder, value[key])
		}
		builder.WriteByte('}')
	}
}

func compareUTF16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

func writeNativeJSString(builder *strings.Builder, text string) {
	builder.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			builder.WriteString(`\"`)
		case '\\':
			builder.WriteString(`\\`)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(builder, `\u%04x`, r)
			} else {
				builder.WriteRune(r)
			}
		}
	}
	builder.WriteByte('"')
}

func nativeJSNumberText(number float64) string {
	if !finiteNative(number) {
		return "null"
	}
	if number == 0 {
		return "0"
	}
	format := byte('f')
	if abs := math.Abs(number); abs < 1e-6 || abs >= 1e21 {
		format = 'e'
	}
	text := strconv.FormatFloat(number, format, -1, 64)
	if n := len(text); format == 'e' && n >= 4 && text[n-4] == 'e' && text[n-3] == '-' && text[n-2] == '0' {
		text = text[:n-2] + text[n-1:]
	}
	return text
}

type nativeContextMemoryRecord struct {
	event *nativeContextEvent
	scope string
	key   string
	data  map[string]any
}

type nativeContextMemoryAction struct {
	event, start *nativeContextEvent
	scope        string
	fingerprint  *string
}

type nativeContextMemory struct {
	byType map[string][]*nativeContextEvent
}

func newNativeContextMemory(events []nativeContextEvent) *nativeContextMemory {
	memory := &nativeContextMemory{byType: make(map[string][]*nativeContextEvent)}
	for index := range events {
		event := &events[index]
		memory.byType[event.Type] = append(memory.byType[event.Type], event)
	}
	return memory
}

// uniqueRecords keeps the first agent record per scoped identifier. Without a
// conflict set, any invalid identity or conflicting duplicate makes the whole
// set unavailable (nil); with one, those records are skipped or dropped.
func (memory *nativeContextMemory) uniqueRecords(eventType, idField string, conflicts map[string]struct{}) []nativeContextMemoryRecord {
	records := make([]nativeContextMemoryRecord, 0)
	positions := make(map[string]int)
	for _, event := range memory.byType[eventType] {
		if event.Component != "agent" || event.Phase != "agent" {
			continue
		}
		scope, ok := nativeContextMemoryScope(event.Data)
		id := event.Data[idField]
		if !ok || !nativeContextMemoryIdentity(id) {
			if conflicts != nil {
				continue
			}
			return nil
		}
		key := nativeJSStableStringify([]any{scope, id})
		if position, exists := positions[key]; exists {
			if !equalNativeContextData(records[position].data, event.Data) {
				if conflicts == nil {
					return nil
				}
				conflicts[key] = struct{}{}
			}
			continue
		}
		positions[key] = len(records)
		records = append(records, nativeContextMemoryRecord{event: event, scope: scope, key: key, data: event.Data})
	}
	if len(conflicts) == 0 {
		return records
	}
	return slices.DeleteFunc(records, func(record nativeContextMemoryRecord) bool {
		_, conflicted := conflicts[record.key]
		return conflicted
	})
}

// nativeOptional is a JavaScript number-or-null.
type nativeOptional struct {
	value float64
	ok    bool
}

func nativeSome(value float64) nativeOptional { return nativeOptional{value, true} }

var nativeNone = nativeOptional{}

func (optional nativeOptional) jsValue() any {
	if !optional.ok {
		return nil
	}
	return optional.value
}

// nativeContextSum returns null for unavailable rows, any null measurement, or
// a running total above Number.MAX_SAFE_INTEGER.
func nativeContextSum[T any](rows []T, measure func(T) nativeOptional) nativeOptional {
	if rows == nil {
		return nativeNone
	}
	total := 0.0
	for _, row := range rows {
		value := measure(row)
		if !value.ok {
			return nativeNone
		}
		total += value.value
		if total > nativeMaxSafeCount {
			return nativeNone
		}
	}
	return nativeSome(total)
}

func nativeContextRatio(numerator, denominator nativeOptional) nativeOptional {
	if !numerator.ok || !denominator.ok || denominator.value <= 0 {
		return nativeNone
	}
	return nativeSome(numerator.value / denominator.value)
}

func nativeContextLength[T any](rows []T) nativeOptional {
	if rows == nil {
		return nativeNone
	}
	return nativeSome(float64(len(rows)))
}

func nativeContextWithEvidence(value nativeOptional, reason string) map[string]any {
	if !value.ok {
		return map[string]any{"value": nil, "message": reason}
	}
	return map[string]any{"value": value.value}
}

func nativeContextReason(reasons ...string) string {
	for _, reason := range reasons {
		if reason != "" {
			return reason
		}
	}
	return ""
}

func nativeContextFlag(condition bool) nativeOptional {
	if condition {
		return nativeSome(1)
	}
	return nativeSome(0)
}

func nativeContextOptionalCount(value any) nativeOptional {
	if count, ok := nativeContextCount(value); ok {
		return nativeSome(count)
	}
	return nativeNone
}

func nativeContextOptionalDuration(value any) nativeOptional {
	if duration, ok := nativeContextDuration(value); ok {
		return nativeSome(duration)
	}
	return nativeNone
}

func nativeContextHitMeasure(data map[string]any) nativeOptional {
	if data["status"] == "failed" {
		return nativeSome(0)
	}
	if matches, ok := nativeContextCount(data["matchCount"]); ok {
		return nativeContextFlag(matches > 0)
	}
	return nativeNone
}

func nativeContextTruncationMeasure(data map[string]any) nativeOptional {
	if truncated, ok := data["truncated"].(bool); ok {
		return nativeContextFlag(truncated)
	}
	return nativeNone
}

func nativeContextAttempted(data map[string]any) bool {
	return data["status"] == "success" || data["status"] == "failed"
}

func nativeContextRetrievalAttempted(data map[string]any) bool {
	return nativeContextAttempted(data) && nativeContextMemoryIdentity(data["mechanism"])
}

func (memory *nativeContextMemory) observed(inferences []nativeContextInference, sourceIncomplete bool) map[string]map[string]any {
	results := make(map[string]map[string]any, len(nativeObservedContextMemoryIDs))
	if sourceIncomplete {
		for id, interpretation := range nativeObservedContextMemoryIDs {
			results[id] = nativeContextObservedMeasurement(nil, 0, interpretation)
		}
		return results
	}
	measure := func(id string, value nativeOptional, sampleSize int) {
		results[id] = nativeContextObservedMeasurement(value.jsValue(), sampleSize, nativeObservedContextMemoryIDs[id])
	}
	fromRecords := func(id string, rows []nativeContextMemoryRecord, value func(map[string]any) nativeOptional) {
		var values []nativeOptional
		for _, row := range rows {
			if measured := value(row.data); measured.ok {
				values = append(values, measured)
			}
		}
		total := nativeContextSum(append(make([]nativeOptional, 0, len(values)), values...), func(value nativeOptional) nativeOptional { return value })
		if nativeObservedContextMemoryIDs[id] == "sample-statistic" {
			total = nativeContextRatio(total, nativeSome(float64(len(values))))
		}
		measure(id, total, len(values))
	}

	conflictingStarts := make(map[string]struct{})
	starts := make(map[string]nativeContextMemoryRecord)
	for _, row := range memory.uniqueRecords("session.compaction_start", "compactionId", conflictingStarts) {
		starts[row.key] = row
	}
	attempts := slices.DeleteFunc(memory.uniqueRecords("session.compaction_end", "compactionId", map[string]struct{}{}), func(row nativeContextMemoryRecord) bool {
		return !nativeContextAttempted(row.data)
	})
	var applied []nativeContextMemoryRecord
	for _, row := range attempts {
		if row.data["status"] == "success" {
			applied = append(applied, row)
		}
	}
	type pair struct{ before, after float64 }
	paired := make([]pair, 0)
	for _, row := range applied {
		if _, isConflicting := conflictingStarts[row.key]; isConflicting {
			continue
		}
		start, hasStart := starts[row.key]
		pre := nativeJSField(row.data, "preContextTokens")
		startPre := nativeUndefined
		if hasStart {
			startPre = nativeJSField(start.data, "preContextTokens")
			if start.event.Index >= row.event.Index || (!nativeJSIsUndefined(startPre) && !nativeJSIsUndefined(pre) && !nativeJSStrictEqual(pre, startPre)) {
				continue
			}
		}
		before, beforeOK := nativeContextCount(nativeJSCoalesce(pre, startPre))
		after, afterOK := nativeContextCount(row.data["postContextTokens"])
		if beforeOK && afterOK {
			paired = append(paired, pair{before, after})
		}
	}
	history := slices.DeleteFunc(memory.uniqueRecords("history.retrieval", "retrievalId", map[string]struct{}{}), func(row nativeContextMemoryRecord) bool {
		return !nativeContextRetrievalAttempted(row.data)
	})
	type tokenCall struct {
		tokens     float64
		compaction bool
	}
	tokenCalls := make([]tokenCall, 0)
	for _, call := range inferences {
		if tokens := nativeContextFinalTokens(call.Input, call.Output); tokens != nil {
			tokenCalls = append(tokenCalls, tokenCall{float64(*tokens), call.Purpose == "compaction"})
		}
	}

	measure("compaction-count", nativeSome(float64(len(applied))), len(attempts))
	fromRecords("compaction-failure-rate", attempts, func(data map[string]any) nativeOptional { return nativeContextFlag(data["status"] == "failed") })
	measure("compaction-overhead-ratio", nativeContextRatio(
		nativeContextSum(tokenCalls, func(call tokenCall) nativeOptional {
			if call.compaction {
				return nativeSome(call.tokens)
			}
			return nativeSome(0)
		}),
		nativeContextSum(tokenCalls, func(call tokenCall) nativeOptional { return nativeSome(call.tokens) }),
	), len(tokenCalls))
	measure("compaction-retention-ratio", nativeContextRatio(
		nativeContextSum(paired, func(row pair) nativeOptional { return nativeSome(row.after) }),
		nativeContextSum(paired, func(row pair) nativeOptional { return nativeSome(row.before) }),
	), len(paired))
	measure("compaction-tokens-reclaimed", nativeContextSum(paired, func(row pair) nativeOptional {
		return nativeSome(math.Max(row.before-row.after, 0))
	}), len(paired))
	fromRecords("compaction-summary-tokens", attempts, func(data map[string]any) nativeOptional { return nativeContextOptionalCount(data["summaryTokens"]) })
	fromRecords("compaction-latency", attempts, func(data map[string]any) nativeOptional { return nativeContextOptionalDuration(data["durationMs"]) })
	measure("history-retrieval-count", nativeSome(float64(len(history))), len(history))
	fromRecords("history-retrieval-hit-rate", history, nativeContextHitMeasure)
	fromRecords("history-retrieval-failure-rate", history, func(data map[string]any) nativeOptional { return nativeContextFlag(data["status"] == "failed") })
	fromRecords("history-retrieval-tokens", history, func(data map[string]any) nativeOptional { return nativeContextOptionalCount(data["returnedTokens"]) })
	fromRecords("history-retrieval-latency", history, func(data map[string]any) nativeOptional { return nativeContextOptionalDuration(data["durationMs"]) })
	fromRecords("history-retrieval-truncation-rate", history, nativeContextTruncationMeasure)
	return results
}

// completeCompactions requires every start to end, carrying a consistent
// start-side pre-compaction size onto its end record.
func (memory *nativeContextMemory) completeCompactions() []nativeContextMemoryRecord {
	starts := memory.uniqueRecords("session.compaction_start", "compactionId", nil)
	ends := memory.uniqueRecords("session.compaction_end", "compactionId", nil)
	if starts == nil || ends == nil {
		return nil
	}
	ended := make(map[string]struct{}, len(ends))
	for _, row := range ends {
		if !nativeContextAttempted(row.data) {
			return nil
		}
		ended[row.key] = struct{}{}
	}
	startsByKey := make(map[string]nativeContextMemoryRecord, len(starts))
	for _, row := range starts {
		if _, exists := ended[row.key]; !exists {
			return nil
		}
		startsByKey[row.key] = row
	}
	result := make([]nativeContextMemoryRecord, 0, len(ends))
	for _, row := range ends {
		start, ok := startsByKey[row.key]
		if !ok || start.event.Index >= row.event.Index {
			result = append(result, row)
			continue
		}
		startPre := nativeJSField(start.data, "preContextTokens")
		endPre := nativeJSField(row.data, "preContextTokens")
		data := make(map[string]any, len(row.data)+1)
		maps.Copy(data, row.data)
		if !nativeJSIsUndefined(startPre) && !nativeJSIsUndefined(endPre) && !nativeJSStrictEqual(startPre, endPre) {
			delete(data, "preContextTokens")
		} else if nativeJSIsUndefined(endPre) && !nativeJSIsUndefined(startPre) {
			data["preContextTokens"] = startPre
		}
		row.data = data
		result = append(result, row)
	}
	return result
}

// taskActions classifies completed agent tool calls; any ambiguous or
// unclassified completion makes task-action evidence unavailable (nil).
func (memory *nativeContextMemory) taskActions(history []nativeContextMemoryRecord) []nativeContextMemoryAction {
	starts := memory.uniqueRecords("tool.execution_start", "toolCallId", nil)
	completions := memory.uniqueRecords("tool.execution_complete", "toolCallId", nil)
	if starts == nil || completions == nil {
		return nil
	}
	started := make(map[string]nativeContextMemoryRecord, len(starts))
	for _, row := range starts {
		started[row.key] = row
	}
	retrievalCalls := make(map[string]struct{})
	for _, row := range history {
		if nativeContextMemoryIdentity(row.data["toolCallId"]) {
			retrievalCalls[nativeJSStableStringify([]any{row.scope, row.data["toolCallId"]})] = struct{}{}
		}
	}
	actions := make([]nativeContextMemoryAction, 0)
	for _, row := range completions {
		start, hasStart := started[row.key]
		startField := func(key string) any {
			if !hasStart {
				return nativeUndefined
			}
			return nativeJSField(start.data, key)
		}
		startKind, endKind := startField("contextActionKind"), nativeJSField(row.data, "contextActionKind")
		if !nativeJSIsUndefined(startKind) && !nativeJSIsUndefined(endKind) && !nativeJSStrictEqual(startKind, endKind) {
			return nil
		}
		kind := nativeJSCoalesce(startKind, endKind)
		_, isRetrievalCall := retrievalCalls[row.key]
		if (kind == nil || nativeJSIsUndefined(kind)) && isRetrievalCall {
			kind = "history"
		}
		if kind == "task" && isRetrievalCall {
			return nil
		}
		if kind == "polling" || kind == "retry" || kind == "history" {
			continue
		}
		if kind != "task" {
			return nil
		}
		startTool, endTool := startField("toolName"), nativeJSField(row.data, "toolName")
		startServer, endServer := startField("mcpServerName"), nativeJSField(row.data, "mcpServerName")
		tool := nativeJSCoalesce(startTool, endTool)
		server := nativeJSCoalesce(startServer, endServer)
		identityAgrees := (nativeJSIsUndefined(startTool) || nativeJSIsUndefined(endTool) || nativeJSStrictEqual(startTool, endTool)) &&
			(nativeJSIsUndefined(startServer) || nativeJSIsUndefined(endServer) || nativeJSStrictEqual(startServer, endServer))
		args := startField("input")
		if nativeJSIsUndefined(args) {
			if command := startField("command"); nativeContextMemoryIdentity(command) {
				args = map[string]any{"command": command}
			}
		}
		truncated := startField("inputTruncated")
		var fingerprint *string
		if identityAgrees && nativeContextMemoryIdentity(tool) && (nativeJSIsUndefined(server) || nativeContextMemoryIdentity(server)) &&
			(nativeJSIsUndefined(truncated) || truncated == false) && !nativeJSIsUndefined(args) {
			text := nativeJSStableStringify([]any{nativeJSCoalesce(server, nil), tool, args})
			if !nativeContextLossMarker.MatchString(text) {
				fingerprint = &text
			}
		}
		action := nativeContextMemoryAction{event: row.event, scope: row.scope, fingerprint: fingerprint}
		if hasStart {
			action.start = start.event
		}
		actions = append(actions, action)
	}
	return actions
}

func nativeContextGroupByScope[T any](rows []T, scope func(T) string) ([]string, map[string][]T) {
	var order []string
	grouped := make(map[string][]T)
	for _, row := range rows {
		key := scope(row)
		if _, ok := grouped[key]; !ok {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], row)
	}
	return order, grouped
}

// actionWindows compares up to window task actions on each side of every
// applied compaction and checks for a historical retrieval started within the
// post-compaction window.
func (memory *nativeContextMemory) actionWindows(boundaries []nativeContextMemoryRecord, actions []nativeContextMemoryAction, history []nativeContextMemoryRecord, window int) (repetition, recall nativeOptional) {
	if len(boundaries) == 0 || actions == nil || window < 1 || window > 1000 {
		return nativeNone, nativeNone
	}
	for _, action := range actions {
		if action.start == nil || action.start.Index >= action.event.Index {
			return nativeNone, nativeNone
		}
	}
	canCompare := true
	canRecall := history != nil
	retrievalStarts := make(map[string]*nativeContextEvent)
	for _, row := range memory.uniqueRecords("tool.execution_start", "toolCallId", nil) {
		retrievalStarts[row.key] = row.event
	}
	positions := make(map[*nativeContextEvent]int)
	if canRecall {
		for _, row := range history {
			if !nativeContextMemoryIdentity(row.data["toolCallId"]) {
				canRecall = false
				break
			}
			start := retrievalStarts[nativeJSStableStringify([]any{row.scope, row.data["toolCallId"]})]
			if start == nil || start.Index >= row.event.Index {
				canRecall = false
				break
			}
			positions[row.event] = start.Index
		}
	}
	var sortedRetrievals []nativeContextMemoryRecord
	if canRecall {
		sortedRetrievals = slices.Clone(history)
		slices.SortStableFunc(sortedRetrievals, func(a, b nativeContextMemoryRecord) int { return positions[a.event] - positions[b.event] })
	}
	_, scopedActions := nativeContextGroupByScope(actions, func(action nativeContextMemoryAction) string { return action.scope })
	_, scopedRetrievals := nativeContextGroupByScope(sortedRetrievals, func(row nativeContextMemoryRecord) string { return row.scope })
	scopes, scopedBoundaries := nativeContextGroupByScope(boundaries, func(row nativeContextMemoryRecord) string { return row.scope })
	comparable, repeated, recalled := 0, 0, 0
	for _, scope := range scopes {
		comps := scopedBoundaries[scope]
		task := scopedActions[scope]
		retrievals := scopedRetrievals[scope]
		actionCursor, retrievalCursor, previousCursor := 0, 0, 0
		previousBoundary := -1
		for i, row := range comps {
			boundary := row.event.Index
			next := math.MaxInt
			if i+1 < len(comps) {
				next = comps[i+1].event.Index
			}
			for actionCursor < len(task) && task[actionCursor].event.Index < boundary {
				actionCursor++
			}
			firstAfter := actionCursor
			previous := make(map[string]struct{})
			previousHasUnknown := false
			for cursor, beforeCount := firstAfter-1, 0; cursor >= previousCursor && beforeCount < window; cursor-- {
				action := task[cursor]
				// A call spanning a boundary is not evidence of work repeated across it.
				if action.start.Index <= previousBoundary {
					continue
				}
				if action.fingerprint == nil {
					previousHasUnknown = true
				} else {
					previous[*action.fingerprint] = struct{}{}
				}
				beforeCount++
			}
			hasPrevious := previousHasUnknown || len(previous) > 0
			windowEnd := boundary
			for cursor, afterCount := firstAfter, 0; cursor < len(task) && task[cursor].event.Index < next && afterCount < window; cursor++ {
				action := task[cursor]
				if action.start.Index <= boundary {
					continue
				}
				afterCount++
				windowEnd = action.event.Index
				comparable++
				if !hasPrevious {
					continue
				}
				wasPrevious := false
				if action.fingerprint != nil {
					_, wasPrevious = previous[*action.fingerprint]
				}
				if action.fingerprint != nil && wasPrevious {
					repeated++
				} else if action.fingerprint == nil || previousHasUnknown {
					canCompare = false
				}
			}
			previousBoundary = boundary
			previousCursor = firstAfter
			if !canRecall {
				continue
			}
			for retrievalCursor < len(retrievals) && positions[retrievals[retrievalCursor].event] <= boundary {
				retrievalCursor++
			}
			if retrievalCursor < len(retrievals) && positions[retrievals[retrievalCursor].event] < windowEnd {
				recalled++
			}
		}
	}
	repetition, recall = nativeNone, nativeNone
	if canCompare {
		repetition = nativeContextRatio(nativeSome(float64(repeated)), nativeSome(float64(comparable)))
	}
	if canRecall {
		recall = nativeContextRatio(nativeSome(float64(recalled)), nativeSome(float64(len(boundaries))))
	}
	return repetition, recall
}

// historyOverhead attributes retrieved tokens to later inference calls without
// claiming more than each call's input.
func nativeContextHistoryOverhead(history []nativeContextMemoryRecord, inferences []nativeContextInference, input nativeOptional) nativeOptional {
	if history == nil || inferences == nil || !input.ok {
		return nativeNone
	}
	calls := make(map[string]*nativeContextInference, len(inferences))
	for index := range inferences {
		call := &inferences[index]
		var scope any
		if text, ok := nativeContextMemoryScope(map[string]any{"agentId": call.AgentID, "conversationId": call.ConversationID}); ok {
			scope = text
		}
		calls[nativeJSStableStringify([]any{scope, call.CallID})] = call
	}
	claimed := make(map[string]float64)
	attributed := nativeContextSum(history, func(row nativeContextMemoryRecord) nativeOptional {
		attributions, ok := row.data["attributions"].([]any)
		if !ok {
			return nativeNone
		}
		seen := make(map[string]struct{})
		return nativeContextSum(attributions, func(raw any) nativeOptional {
			attribution, ok := raw.(map[string]any)
			if !ok || !nativeContextMemoryIdentity(attribution["callId"]) {
				return nativeNone
			}
			tokens, ok := nativeContextCount(attribution["tokens"])
			if !ok {
				return nativeNone
			}
			key := nativeJSStableStringify([]any{row.scope, attribution["callId"]})
			call := calls[key]
			total := claimed[key] + tokens
			_, duplicate := seen[key]
			if call == nil || call.Input == nil || call.Index <= row.event.Index || duplicate || total > float64(*call.Input) {
				return nativeNone
			}
			seen[key] = struct{}{}
			claimed[key] = total
			return nativeSome(tokens)
		})
	})
	return nativeContextRatio(attributed, input)
}

// historicalEvidence measures re-retrieval of the same source evidence and the
// source-local distance from each retrieval to its returned evidence.
func nativeContextHistoricalEvidence(history []nativeContextMemoryRecord) (redundancy, depth nativeOptional) {
	if history == nil {
		return nativeNone, nativeNone
	}
	previouslyRetrieved := make(map[string]any)
	identitiesComplete, distancesComplete := true, true
	observations, duplicates := 0, 0
	distances := 0.0
	for _, row := range history {
		evidence, ok := row.data["evidence"].([]any)
		if !ok {
			identitiesComplete, distancesComplete = false, false
			continue
		}
		retrieved := make(map[string]any)
		for _, raw := range evidence {
			item, ok := raw.(map[string]any)
			if !ok || !nativeContextMemoryIdentity(item["id"]) || !nativeContextMemoryIdentity(item["sourceId"]) {
				identitiesComplete, distancesComplete = false, false
				continue
			}
			key := nativeJSStableStringify([]any{row.scope, item["sourceId"], item["id"]})
			sequence := nativeJSField(item, "sequence")
			if earlier, seen := retrieved[key]; seen {
				if !nativeJSStrictEqual(earlier, sequence) {
					distancesComplete = false
				}
				continue
			}
			retrieved[key] = sequence
			observations++
			if earlier, seen := previouslyRetrieved[key]; seen {
				duplicates++
				if !nativeJSStrictEqual(earlier, sequence) {
					distancesComplete = false
				}
			} else {
				previouslyRetrieved[key] = sequence
			}
			sourceSequence, sourceOK := nativeContextCount(row.data["sourceSequence"])
			itemSequence, itemOK := nativeContextCount(sequence)
			if !nativeJSStrictEqual(nativeJSField(row.data, "sourceId"), item["sourceId"]) || !sourceOK || !itemOK || itemSequence > sourceSequence {
				distancesComplete = false
			} else {
				distances += sourceSequence - itemSequence
			}
		}
	}
	redundancy, depth = nativeNone, nativeNone
	if identitiesComplete {
		redundancy = nativeContextRatio(nativeSome(float64(duplicates)), nativeSome(float64(observations)))
	}
	if distancesComplete && distances <= nativeMaxSafeCount {
		depth = nativeContextRatio(nativeSome(distances), nativeSome(float64(observations)))
	}
	return redundancy, depth
}

func (memory *nativeContextMemory) wholeRun(evidence nativeContextEvidence, window int) map[string]map[string]any {
	coverage := evidence.Coverage
	var attempts, applied, history []nativeContextMemoryRecord
	if coverage.Compaction {
		attempts = memory.completeCompactions()
	}
	if attempts != nil {
		applied = make([]nativeContextMemoryRecord, 0, len(attempts))
		for _, row := range attempts {
			if row.data["status"] == "success" {
				applied = append(applied, row)
			}
		}
	}
	if coverage.History {
		retrievals := memory.uniqueRecords("history.retrieval", "retrievalId", nil)
		if retrievals != nil && !slices.ContainsFunc(retrievals, func(row nativeContextMemoryRecord) bool { return !nativeContextRetrievalAttempted(row.data) }) {
			history = retrievals
		}
	}
	var inferences []nativeContextInference
	if coverage.Inference {
		inferences = evidence.Inferences
	}
	inferenceInput := nativeContextSum(inferences, func(call nativeContextInference) nativeOptional {
		if call.Input == nil {
			return nativeNone
		}
		return nativeSome(float64(*call.Input))
	})
	inferenceTokens := func(call nativeContextInference) nativeOptional {
		if call.Input == nil || call.Output == nil {
			return nativeNone
		}
		return nativeSome(float64(*call.Input) + float64(*call.Output))
	}
	var compactionInferences []nativeContextInference
	if inferences != nil {
		compactionInferences = make([]nativeContextInference, 0)
		for _, call := range inferences {
			if call.Purpose == "compaction" {
				compactionInferences = append(compactionInferences, call)
			}
		}
	}
	var actions []nativeContextMemoryAction
	if len(applied) > 0 && coverage.Actions {
		actions = memory.taskActions(history)
	}
	repetition, recall := memory.actionWindows(applied, actions, history, window)
	redundancy, depth := nativeContextHistoricalEvidence(history)

	var compactionReason, historyReason, inferenceReason string
	if attempts == nil {
		compactionReason = "Complete, nonconflicting compaction attempts are unavailable."
	}
	if history == nil {
		historyReason = "Complete, explicitly instrumented historical retrieval attempts are unavailable."
	}
	if inferences == nil {
		inferenceReason = "Complete inference accounting for all purposes is unavailable."
	}
	data := func(measure func(map[string]any) nativeOptional) func(nativeContextMemoryRecord) nativeOptional {
		return func(row nativeContextMemoryRecord) nativeOptional { return measure(row.data) }
	}
	failed := data(func(fields map[string]any) nativeOptional { return nativeContextFlag(fields["status"] == "failed") })
	return map[string]map[string]any{
		"compaction-count": nativeContextWithEvidence(nativeContextLength(applied), nativeContextReason(compactionReason, "An applied compaction count is unavailable.")),
		"compaction-failure-rate": nativeContextWithEvidence(
			nativeContextRatio(nativeContextSum(attempts, failed), nativeContextLength(attempts)),
			nativeContextReason(compactionReason, "No compaction attempts were recorded."),
		),
		"compaction-overhead-ratio": nativeContextWithEvidence(
			nativeContextRatio(nativeContextSum(compactionInferences, inferenceTokens), nativeContextSum(inferences, inferenceTokens)),
			nativeContextReason(inferenceReason, "Inference token volume is missing or zero."),
		),
		"compaction-retention-ratio": nativeContextWithEvidence(
			nativeContextRatio(
				nativeContextSum(applied, data(func(fields map[string]any) nativeOptional {
					return nativeContextOptionalCount(fields["postContextTokens"])
				})),
				nativeContextSum(applied, data(func(fields map[string]any) nativeOptional {
					return nativeContextOptionalCount(fields["preContextTokens"])
				})),
			),
			nativeContextReason(compactionReason, "Measured pre- and post-compaction sizes are missing or the pre-compaction total is zero."),
		),
		"compaction-tokens-reclaimed": nativeContextWithEvidence(
			nativeContextSum(applied, data(func(fields map[string]any) nativeOptional {
				before, beforeOK := nativeContextCount(fields["preContextTokens"])
				after, afterOK := nativeContextCount(fields["postContextTokens"])
				if !beforeOK || !afterOK {
					return nativeNone
				}
				return nativeSome(math.Max(before-after, 0))
			})),
			nativeContextReason(compactionReason, "Measured pre- and post-compaction sizes are unavailable."),
		),
		"actions-per-compaction": nativeContextWithEvidence(
			nativeContextRatio(nativeContextLength(actions), nativeContextLength(applied)),
			nativeContextReason(compactionReason, "Complete task-action evidence or a successful compaction is unavailable."),
		),
		"compaction-summary-tokens": nativeContextWithEvidence(
			nativeContextSum(attempts, data(func(fields map[string]any) nativeOptional { return nativeContextOptionalCount(fields["summaryTokens"]) })),
			nativeContextReason(compactionReason, "Actual summary token counts are unavailable."),
		),
		"post-compaction-repetition-rate": nativeContextWithEvidence(repetition, nativeContextReason(compactionReason, "Complete, comparable task-action windows are unavailable.")),
		"compaction-latency": nativeContextWithEvidence(
			nativeContextSum(attempts, data(func(fields map[string]any) nativeOptional { return nativeContextOptionalDuration(fields["durationMs"]) })),
			nativeContextReason(compactionReason, "Measured compaction durations are unavailable."),
		),
		"history-retrieval-count": nativeContextWithEvidence(nativeContextLength(history), nativeContextReason(historyReason, "An attempt count is unavailable.")),
		"history-retrieval-hit-rate": nativeContextWithEvidence(
			nativeContextRatio(nativeContextSum(history, data(nativeContextHitMeasure)), nativeContextLength(history)),
			nativeContextReason(historyReason, "Historical retrieval attempts or successful match counts are unavailable."),
		),
		"history-retrieval-failure-rate": nativeContextWithEvidence(
			nativeContextRatio(nativeContextSum(history, failed), nativeContextLength(history)),
			nativeContextReason(historyReason, "No historical retrieval attempts were recorded."),
		),
		"history-retrieval-tokens": nativeContextWithEvidence(
			nativeContextSum(history, data(func(fields map[string]any) nativeOptional {
				return nativeContextOptionalCount(fields["returnedTokens"])
			})),
			nativeContextReason(historyReason, "Actual returned evidence token counts are unavailable."),
		),
		"history-retrieval-overhead": nativeContextWithEvidence(
			nativeContextHistoryOverhead(history, inferences, inferenceInput),
			nativeContextReason(historyReason, inferenceReason, "Complete attribution or positive inference input is unavailable."),
		),
		"history-retrieval-redundancy-rate": nativeContextWithEvidence(redundancy, nativeContextReason(historyReason, "Comparable returned evidence identifiers are unavailable.")),
		"history-retrieval-latency": nativeContextWithEvidence(
			nativeContextSum(history, data(func(fields map[string]any) nativeOptional { return nativeContextOptionalDuration(fields["durationMs"]) })),
			nativeContextReason(historyReason, "Measured retrieval durations are unavailable."),
		),
		"history-retrieval-truncation-rate": nativeContextWithEvidence(
			nativeContextRatio(nativeContextSum(history, data(nativeContextTruncationMeasure)), nativeContextLength(history)),
			nativeContextReason(historyReason, "Historical retrieval attempts or truncation observations are unavailable."),
		),
		"post-compaction-recall-rate": nativeContextWithEvidence(recall, nativeContextReason(compactionReason, historyReason, "Complete task-action windows or a successful compaction are unavailable.")),
		"history-retrieval-depth":     nativeContextWithEvidence(depth, nativeContextReason(historyReason, "Comparable source-local evidence positions are unavailable.")),
	}
}
