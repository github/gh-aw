package cli

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const nativeUnknownCount = -1

var nativeFirewallProxyPaths = []string{
	"sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
	"sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl",
}

var nativeFirewallAuditPaths = []string{
	"sandbox/firewall/logs/audit.jsonl",
	"sandbox/firewall/audit/audit.jsonl",
}

func isNativeFirewallGrader(id string) bool {
	switch id {
	case "peak-context-input-tokens", "token-accounting-coverage", "subagent-token-ratio",
		"model-routing-call-count", "model-routing-input-token-ratio", "network-denial-count":
		return true
	default:
		return false
	}
}

type nativeFirewallEvent map[string]any

func (event nativeFirewallEvent) fields(key string) map[string]any {
	fields, _ := event[key].(map[string]any)
	return fields
}

func gradeNativeFirewall(payload json.RawMessage, result *nativeGraderResult) error {
	root, err := parseNativeJS(payload)
	if err != nil {
		return err
	}
	if root.kind != nativeJSArray && root.kind != nativeJSNull {
		return errors.New("expected unified session array")
	}
	events := make([]nativeFirewallEvent, 0, len(root.items))
	for _, item := range root.items {
		if item.kind != nativeJSObject && item.kind != nativeJSNull {
			return errors.New("expected unified session event object")
		}
		event, _ := nativeFirewallJSON(item).(map[string]any)
		events = append(events, nativeFirewallEvent(event))
	}
	if result.ID == "network-denial-count" {
		rows, issue := nativeFirewallInventory(events, nativeFirewallAuditPaths)
		gradeNativeNetworkDenials(result, rows, issue)
	} else {
		rows, issue := nativeFirewallInventory(events, nativeFirewallProxyPaths)
		gradeNativeFirewallRequests(result, rows, issue)
	}
	return nil
}

// Preserve WTF-8 string identity, including in object keys, when comparing receipts.
func nativeFirewallJSON(value *nativeJSValue) any {
	switch value.kind {
	case nativeJSBool:
		return value.bool
	case nativeJSNumberKind:
		return json.Number(strconv.FormatFloat(value.number, 'g', -1, 64))
	case nativeJSString:
		return value.str
	case nativeJSArray:
		items := make([]any, len(value.items))
		for i, item := range value.items {
			items[i] = nativeFirewallJSON(item)
		}
		return items
	case nativeJSObject:
		fields := make(map[string]any, len(value.fields))
		for key, field := range value.fields {
			fields[key] = nativeFirewallJSON(field)
		}
		return fields
	default:
		return nil
	}
}

func nativeFirewallSource(provenance map[string]any, paths []string) bool {
	return provenance["component"] == "firewall" && provenance["phase"] == "agent" && slices.Contains(paths, nativeString(provenance["path"]))
}

// Keep source path order and verify the collector inventory before filtering by event type.
func nativeFirewallInventory(events []nativeFirewallEvent, paths []string) ([]nativeFirewallEvent, string) {
	byPath := make(map[string][]nativeFirewallEvent, len(paths))
	var manifests []nativeFirewallEvent
	var sourceWarning bool
	for _, event := range events {
		p := event.fields("provenance")
		if nativeFirewallSource(p, paths) {
			path := nativeString(p["path"])
			byPath[path] = append(byPath[path], event)
		}
		if p["component"] != "collector" || p["phase"] != "conclusion" || p["path"] != "usage/aw_session.jsonl" {
			continue
		}
		switch event["type"] {
		case "session.collection_warning":
			sourceWarning = sourceWarning || slices.Contains(paths, nativeString(event.fields("data")["path"]))
		case "session.collection":
			manifests = append(manifests, event)
		}
	}
	var rows []nativeFirewallEvent
	for _, path := range paths {
		rows = append(rows, byPath[path]...)
	}
	if sourceWarning {
		return rows, "Collector reported an incomplete source."
	}
	if len(manifests) == 0 {
		return rows, ""
	}
	return rows, nativeFirewallInventoryIssue(rows, manifests, paths)
}

func nativeFirewallInventoryIssue(rows, manifests []nativeFirewallEvent, paths []string) string {
	actual := make(map[string]map[int64]nativeFirewallEvent, len(paths))
	maxIndex := make(map[string]int64, len(paths))
	for _, row := range rows {
		p := row.fields("provenance")
		path, index := nativeString(p["path"]), nativeReceiptCount(p["index"])
		if index == nativeUnknownCount {
			return "Invalid source coordinate."
		}
		if actual[path] == nil {
			actual[path] = make(map[int64]nativeFirewallEvent)
		}
		if previous, ok := actual[path][index]; ok && !equalNativeJSON(map[string]any(previous), map[string]any(row)) {
			return "Conflicting records at one source coordinate."
		}
		actual[path][index] = row
		maxIndex[path] = max(maxIndex[path], index)
	}
	for _, manifest := range manifests {
		sources, ok := manifest.fields("data")["sources"].([]any)
		if !ok {
			return "Missing collector source inventory."
		}
		declared := make(map[string]struct{}, len(paths))
		for _, raw := range sources {
			source, _ := raw.(map[string]any)
			if !nativeFirewallSource(source, paths) {
				continue
			}
			path, count := nativeString(source["path"]), nativeReceiptCount(source["events"])
			indexed := actual[path]
			_, alreadyDeclared := declared[path]
			if alreadyDeclared || int64(len(indexed)) != count {
				return "Recorded rows disagree with the collector source inventory."
			}
			if len(indexed) > 0 && maxIndex[path] >= count {
				return "Source coordinate exceeds the collector inventory."
			}
			declared[path] = struct{}{}
		}
		for path := range actual {
			if _, exists := declared[path]; !exists {
				return "Recorded source is absent from the collector inventory."
			}
		}
	}
	return ""
}

// Compare all fields, ignoring object key order but retaining JavaScript's signed-zero distinction.
func equalNativeJSON(a, b any) bool {
	switch a := a.(type) {
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for key, value := range a {
			if other, ok := b[key]; !ok || !equalNativeJSON(value, other) {
				return false
			}
		}
		return true
	case []any:
		b, ok := b.([]any)
		return ok && slices.EqualFunc(a, b, equalNativeJSON)
	case json.Number:
		b, ok := b.(json.Number)
		x, _ := a.Float64()
		y, _ := b.Float64()
		return ok && math.Float64bits(x) == math.Float64bits(y)
	default:
		return a == b // Decoded JSON's remaining types are string, bool and null.
	}
}

func nativeReceiptCount(raw any) int64 {
	if number, ok := raw.(json.Number); ok {
		value, err := number.Float64()
		if count, valid := safeInteger(value); err == nil && valid {
			return int64(count)
		}
	}
	return nativeUnknownCount
}

func addNativeReceiptCounts(a, b int64) int64 {
	if a == nativeUnknownCount || b == nativeUnknownCount || a+b > nativeMaxSafeCount {
		return nativeUnknownCount
	}
	return a + b
}

func nativeReceiptValue(count int64) *float64 {
	if count == nativeUnknownCount {
		return nil
	}
	return new(float64(count))
}

func nativeReceiptRatio(numerator, denominator int64) *float64 {
	if numerator == nativeUnknownCount || denominator <= 0 {
		return nil
	}
	return new(float64(numerator) / float64(denominator))
}

type nativeFirewallRequest struct {
	base, input, output int64
	role                string
	classifier          int64
	accountingConflict  bool
}

func nativeFirewallRequestEvidence(data map[string]any) nativeFirewallRequest {
	usage, _ := data["usage"].(map[string]any)
	overflow, hasOverflow := usage["overflowedTokens"]
	count := func(key string) int64 {
		if hasOverflow {
			marked, ok := overflow.([]any)
			if !ok || slices.Contains(marked, any(key)) {
				return nativeUnknownCount
			}
		}
		return nativeReceiptCount(usage[key])
	}
	base, read, write := count("inputTokens"), count("cacheReadInputTokens"), count("cacheCreationInputTokens")
	request := nativeFirewallRequest{base: base, input: nativeUnknownCount, output: count("outputTokens"), classifier: nativeUnknownCount}
	included, hasIncluded := usage["inputTokensIncludeCache"]
	if included == true || (!hasIncluded && read == 0 && write == 0) {
		request.input = base
	} else if included == false {
		request.input = addNativeReceiptCounts(addNativeReceiptCounts(base, read), write)
	}
	switch purpose := nativeString(data["purpose"]); {
	case purpose == "routing_classification" && data["callerSource"] == "awf":
		request.role, request.classifier = "classifier", 1
	case (purpose == "agent" || purpose == "subagent") && data["callerSource"] == "caller_header":
		request.role, request.classifier = purpose, 0
	}
	return request
}

func (request *nativeFirewallRequest) merge(next nativeFirewallRequest) {
	if request.base != next.base || request.output != next.output {
		request.accountingConflict = true
	}
	if request.output != next.output {
		request.output = nativeUnknownCount
	}
	if request.input != next.input {
		request.input = nativeUnknownCount
	}
	if request.role != next.role {
		request.role = ""
	}
	if request.classifier != next.classifier {
		request.classifier = nativeUnknownCount
	}
}

type nativeFirewallRequestTotals struct {
	covered, peak, allInput, classified, classifierInput, agentAndSubagent, subagent int64
	conflicting, unknownCaller                                                       bool
}

func (totals *nativeFirewallRequestTotals) add(request *nativeFirewallRequest) {
	if request.accountingConflict {
		totals.conflicting = true
	} else if request.base != nativeUnknownCount && request.output != nativeUnknownCount {
		totals.covered++
	}
	if totals.peak == nativeUnknownCount || request.input == nativeUnknownCount {
		totals.peak = nativeUnknownCount
	} else {
		totals.peak = max(totals.peak, request.input)
	}
	totals.allInput = addNativeReceiptCounts(totals.allInput, request.input)
	totals.classified = addNativeReceiptCounts(totals.classified, request.classifier)
	switch request.classifier {
	case nativeUnknownCount:
		totals.classifierInput = nativeUnknownCount
	case 1:
		totals.classifierInput = addNativeReceiptCounts(totals.classifierInput, request.input)
	}
	switch request.role {
	case "":
		totals.unknownCaller = true
		totals.agentAndSubagent = nativeUnknownCount
	case "agent", "subagent":
		volume := addNativeReceiptCounts(request.input, request.output)
		totals.agentAndSubagent = addNativeReceiptCounts(totals.agentAndSubagent, volume)
		if request.role == "subagent" {
			totals.subagent = addNativeReceiptCounts(totals.subagent, volume)
		}
	}
}

func nativeProxyRequestID(raw any) string {
	id := nativeString(raw)
	trimmed := strings.TrimFunc(id, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', '\u2028', '\u2029', '\ufeff':
			return true
		default:
			return unicode.Is(unicode.Zs, r)
		}
	})
	if trimmed != id || strings.Contains(id, "***") {
		return ""
	}
	return id
}

func gradeNativeFirewallRequests(result *nativeGraderResult, rows []nativeFirewallEvent, issue string) {
	requests := make(map[string]*nativeFirewallRequest)
	var unidentified, duplicates int
	for _, event := range rows {
		if event["type"] != "firewall.token_usage" {
			if issue == "" {
				issue = "Unexpected record type in a protected token-usage source."
			}
			continue
		}
		data := event.fields("data")
		id := nativeProxyRequestID(data["requestId"])
		if id == "" {
			unidentified++
			continue
		}
		next := nativeFirewallRequestEvidence(data)
		if previous, ok := requests[id]; ok {
			duplicates++
			previous.merge(next)
		} else {
			requests[id] = &next
		}
	}
	result.Diagnostics = map[string]any{"recordedRequests": len(requests), "unidentifiedRows": unidentified, "duplicateRows": duplicates}
	if issue == "" {
		switch {
		case unidentified != 0:
			issue = "Protected request rows lack a stable request ID."
		case len(requests) == 0:
			issue = "No protected agent-phase request rows were recorded."
		}
	}
	if issue != "" {
		result.Message, result.Diagnostics["reason"] = issue, issue
		return
	}

	var totals nativeFirewallRequestTotals
	for _, request := range requests {
		totals.add(request)
	}
	gradeNativeRequestTotals(result, totals, int64(len(requests)))
}

func gradeNativeRequestTotals(result *nativeGraderResult, totals nativeFirewallRequestTotals, count int64) {
	var reason string
	switch result.ID {
	case "token-accounting-coverage":
		if !totals.conflicting {
			result.Value = nativeReceiptRatio(totals.covered, count)
			result.Diagnostics["coveredRequests"] = totals.covered
		}
		reason = "Conflicting input or output counts for a repeated request ID."
	case "peak-context-input-tokens":
		result.Value = nativeReceiptValue(totals.peak)
		reason = "Logical input is missing, ambiguous, conflicting, or overflowed."
	case "subagent-token-ratio":
		result.Value = nativeReceiptRatio(totals.subagent, totals.agentAndSubagent)
		switch {
		case result.Value != nil:
			result.Diagnostics["subagentTokens"] = totals.subagent
			result.Diagnostics["agentAndSubagentTokens"] = totals.agentAndSubagent
		case totals.unknownCaller:
			reason = "Request caller attribution is missing or conflicting."
		case totals.agentAndSubagent == 0:
			reason = "Declared agent and subagent token volume is zero."
		default:
			reason = "Declared agent/subagent token volume is missing, conflicting, or overflowed."
		}
	case "model-routing-call-count":
		result.Value = nativeReceiptValue(totals.classified)
		reason = "AWF classifier attribution is missing or conflicting."
	case "model-routing-input-token-ratio":
		result.Value = nativeReceiptRatio(totals.classifierInput, totals.allInput)
		switch {
		case result.Value != nil:
			result.Diagnostics["classifierInput"] = totals.classifierInput
			result.Diagnostics["allInput"] = totals.allInput
		case totals.classified == nativeUnknownCount:
			reason = "AWF classifier attribution is missing or conflicting."
		case totals.allInput == 0:
			reason = "Recorded logical input is zero."
		default:
			reason = "Logical input is missing, ambiguous, conflicting, or overflowed."
		}
	}
	if result.Value == nil {
		result.Message, result.Diagnostics["reason"] = reason, reason
	}
}

func gradeNativeNetworkDenials(result *nativeGraderResult, rows []nativeFirewallEvent, issue string) {
	unavailable := func(reason, message string) {
		result.Message = message
		result.Diagnostics = map[string]any{"reason": reason}
	}
	if issue != "" {
		unavailable("inconsistent_capture", issue)
		return
	}
	if len(rows) == 0 {
		unavailable("missing_access", "No protected agent-phase AWF audit access records.")
		return
	}
	path := rows[0].fields("provenance")["path"]
	multipleStreams := false
	for _, row := range rows {
		if row["type"] != "firewall.http_access" {
			unavailable("malformed_audit", "The protected audit stream contains an unrecognized record.")
			return
		}
		multipleStreams = multipleStreams || row.fields("provenance")["path"] != path
	}
	if multipleStreams {
		unavailable("multiple_streams", "Access records identify more than one protected audit stream.")
		return
	}

	records := make(map[int64]nativeFirewallEvent, len(rows))
	var allowed, denied, ignored int64
	for _, row := range rows {
		index := nativeReceiptCount(row.fields("provenance")["index"])
		if index == nativeUnknownCount {
			unavailable("missing_coordinate", "A protected access record has no usable source index.")
			return
		}
		if previous, ok := records[index]; ok {
			if !equalNativeJSON(map[string]any(previous), map[string]any(row)) {
				unavailable("conflicting_coordinate", "Different audit records claim the same source index.")
				return
			}
			continue
		}
		records[index] = row
		switch row.fields("data")["decision"] {
		case "TCP_DENIED":
			denied++
		case "TCP_TUNNEL", "TCP_MISS", "TCP_HIT", "TCP_MEM_HIT", "TCP_REFRESH_HIT", "TCP_REFRESH_MODIFIED":
			allowed++
		case "NONE", "NONE_NONE":
			ignored++
		default:
			unavailable("unrecognized_decision", "An audit request lacks a recognized Squid access decision.")
			return
		}
	}
	if allowed+denied == 0 {
		unavailable("no_decisions", "The protected audit stream contains no applicable access decisions.")
		return
	}
	result.Value = nativeReceiptValue(denied)
	result.Diagnostics = map[string]any{"allowedRecords": allowed, "deniedRecords": denied, "ignoredRecords": ignored}
}
