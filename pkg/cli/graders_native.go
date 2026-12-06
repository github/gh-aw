package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
)

const nativeGraderImplementationID = "gh-aw/graders"

var nativeDefaultGraderIDs = map[string]struct{}{
	"tool-success-rate":          {},
	"tool-failure-count":         {},
	"retries":                    {},
	"loops":                      {},
	"trajectory-efficiency":      {},
	"execution-step-count":       {},
	"execution-duration":         {},
	"working-set-rebuild-factor": {},
	"context-growth":             {},
	"artifact-production":        {},
}

var retryMessagePattern = regexp.MustCompile(`(?i)\bretry(?:ing)?\b`)
var startupAttemptPattern = regexp.MustCompile(`^(startup:[1-9][0-9]*):harness:`)

type nativeSessionEvent struct {
	Type       string         `json:"type"`
	Data       map[string]any `json:"data"`
	Provenance map[string]any `json:"provenance"`
}

type nativeToolCall struct {
	name         string
	arguments    any
	hasArguments bool
	scope        []any
	failed       bool
	completed    bool
	id           string
	serverName   string
	correlation  string
}

type nativeGraderResult struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Description    string               `json:"description,omitempty"`
	Value          *float64             `json:"value"`
	Unit           string               `json:"unit"`
	Passed         *bool                `json:"passed"`
	Status         string               `json:"status"`
	Source         string               `json:"source"`
	Implementation nativeImplementation `json:"implementation"`
}

type nativeImplementation struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func runNativeBuiltinGrader(grader graderRunDefinition, payload json.RawMessage, output io.Writer) (bool, error) {
	if grader.Source != "builtin" {
		return false, nil
	}
	if _, ok := nativeDefaultGraderIDs[grader.ID]; !ok {
		return false, nil
	}
	var events []nativeSessionEvent
	if err := json.Unmarshal(payload, &events); err != nil {
		return true, fmt.Errorf("cannot decode unified session for native grader: %w", err)
	}
	value := nativeGraderValue(grader.ID, events)
	result := nativeGraderResult{
		ID:             grader.ID,
		Name:           grader.Name,
		Description:    grader.Description,
		Value:          value,
		Unit:           grader.Unit,
		Status:         "unavailable",
		Source:         "builtin",
		Implementation: nativeImplementation{ID: nativeGraderImplementationID, Version: 2},
	}
	if value != nil {
		result.Status = "pass"
		if grader.Threshold != nil {
			passed := false
			directionKnown := true
			switch grader.Direction {
			case "higher_is_better":
				passed = *value >= *grader.Threshold
			case "lower_is_better":
				passed = *value <= *grader.Threshold
			default:
				directionKnown = false
			}
			if directionKnown {
				result.Passed = &passed
				if !passed {
					result.Status = "fail"
				}
			}
		}
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return true, fmt.Errorf("cannot encode native grader result: %w", err)
	}
	if _, err := output.Write(append(encoded, '\n')); err != nil {
		return true, fmt.Errorf("cannot write native grader result: %w", err)
	}
	return true, nil
}

func nativeGraderValue(id string, events []nativeSessionEvent) *float64 {
	lookups := makeNativeSessionLookups(events)
	var value float64
	switch id {
	case "tool-success-rate":
		if len(lookups.toolCalls) == 0 {
			value = 1
		} else {
			value = float64(len(lookups.toolCalls)-lookups.failedToolCalls) / float64(len(lookups.toolCalls))
		}
	case "tool-failure-count":
		value = float64(lookups.failedToolCalls)
	case "retries":
		value = float64(lookups.retryCount)
	case "loops":
		value = float64(countNativeLoops(lookups.toolCalls))
	case "trajectory-efficiency":
		if len(lookups.toolCalls) == 0 {
			value = 1
		} else {
			names := make(map[string]struct{}, len(lookups.toolCalls))
			for _, call := range lookups.toolCalls {
				names[call.name] = struct{}{}
			}
			value = float64(len(names)) / float64(len(lookups.toolCalls))
		}
	case "execution-step-count":
		if lookups.requestCount == 0 {
			return nil
		}
		value = float64(lookups.requestCount)
	case "execution-duration":
		if lookups.totalDurationMS == nil {
			return nil
		}
		value = *lookups.totalDurationMS
	case "working-set-rebuild-factor":
		if lookups.workingSetFactor == nil {
			return nil
		}
		value = *lookups.workingSetFactor
	case "context-growth":
		if lookups.contextGrowth == nil {
			return nil
		}
		value = *lookups.contextGrowth
	case "artifact-production":
		value = float64(lookups.artifactCount)
	default:
		return nil
	}
	if !finiteNative(value) {
		return nil
	}
	return &value
}

type nativeSessionLookups struct {
	toolCalls        []nativeToolCall
	failedToolCalls  int
	retryCount       int
	requestCount     int
	totalDurationMS  *float64
	workingSetFactor *float64
	contextGrowth    *float64
	artifactCount    int
}

func makeNativeSessionLookups(events []nativeSessionEvent) nativeSessionLookups {
	var agentEvents []nativeSessionEvent
	for _, event := range events {
		if event.Provenance["phase"] == "agent" {
			agentEvents = append(agentEvents, event)
		}
	}

	toolCalls := nativeToolCalls(agentEvents)
	failedToolCalls := 0
	for _, call := range toolCalls {
		if call.failed || !call.completed {
			failedToolCalls++
		}
	}

	var retries int
	for _, event := range agentEvents {
		if strings.HasPrefix(event.Type, "mcp.") &&
			(event.Data["event"] == "retry" || event.Data["retryHint"] != nil || retryMessagePattern.MatchString(nativeString(event.Data["message"]))) {
			retries++
		}
	}
	retries += nativeHarnessRetryCount(events)
	usageEvents := filterNativeEvents(agentEvents, "firewall.token_usage")
	if len(usageEvents) == 0 {
		usageEvents = filterNativeEvents(agentEvents, "usage.report")
	}
	inputTokens := make([]float64, len(usageEvents))
	outputTokens := make([]float64, len(usageEvents))
	inputKnown := make([]bool, len(usageEvents))
	outputKnown := make([]bool, len(usageEvents))
	allInputsValid := len(usageEvents) > 0
	allTokensValid := len(usageEvents) > 0
	allDurationsValid := len(usageEvents) > 0
	var inputTotal, outputTotal, durationTotal, peakInput float64
	for index, event := range usageEvents {
		usage, _ := event.Data["usage"].(map[string]any)
		if n, ok := safeInteger(usage["inputTokens"]); ok {
			inputTokens[index], inputKnown[index] = n, true
			inputTotal += n
			peakInput = math.Max(peakInput, n)
		} else {
			allInputsValid = false
			allTokensValid = false
		}
		if n, ok := safeInteger(usage["outputTokens"]); ok {
			outputTokens[index], outputKnown[index] = n, true
			outputTotal += n
		} else {
			allTokensValid = false
		}
		if n, ok := nonnegativeFinite(event.Data["durationMs"]); ok {
			durationTotal += n
		} else {
			allDurationsValid = false
		}
	}
	if inputTotal > 9007199254740991 || outputTotal > 9007199254740991 {
		allTokensValid = false
	}
	if durationTotal > 9007199254740991 {
		allDurationsValid = false
	}

	var totalDuration *float64
	if allDurationsValid {
		totalDuration = &durationTotal
	} else {
		for _, event := range agentEvents {
			if event.Type == "execution.result" {
				if n, ok := nonnegativeFinite(event.Data["durationMs"]); ok {
					totalDuration = &n
					break
				}
			}
		}
	}

	var workingSetFactor *float64
	if allInputsValid && peakInput > 0 {
		factor := inputTotal / peakInput
		if finiteNative(factor) {
			workingSetFactor = &factor
		}
	}

	var contextGrowth *float64
	if len(usageEvents) > 0 && allTokensValid && inputKnown[0] && outputKnown[0] {
		firstTokens := inputTokens[0] + outputTokens[0]
		if firstTokens > 0 {
			growth := (inputTotal + outputTotal) / firstTokens
			if finiteNative(growth) {
				contextGrowth = &growth
			}
		}
	}

	safeOutputResults := filterNativeEvents(events, "safe_output.result")
	safeJobOutcomeTypes := make(map[string]struct{})
	for _, event := range safeOutputResults {
		_, hasStatus := event.Data["status"]
		if event.Provenance["phase"] == "safe_outputs" &&
			event.Provenance["path"] == "usage/aw_session.jsonl" &&
			hasStatus && nativeString(event.Data["type"]) != "" {
			safeJobOutcomeTypes[nativeString(event.Data["type"])] = struct{}{}
		}
	}
	artifactCount := 0
	for _, event := range safeOutputResults {
		status, hasStatus := event.Data["status"]
		if hasStatus && status != "success" {
			continue
		}
		if !hasStatus {
			if _, hasJobOutcome := safeJobOutcomeTypes[nativeString(event.Data["type"])]; hasJobOutcome {
				continue
			}
		}
		artifactCount++
	}

	return nativeSessionLookups{
		toolCalls:        toolCalls,
		failedToolCalls:  failedToolCalls,
		retryCount:       retries,
		requestCount:     len(usageEvents),
		totalDurationMS:  totalDuration,
		workingSetFactor: workingSetFactor,
		contextGrowth:    contextGrowth,
		artifactCount:    artifactCount,
	}
}

func nativeHarnessRetryCount(events []nativeSessionEvent) int {
	canonical := make(map[string]struct{})
	for _, event := range events {
		if event.Type != "harness.attempt" || nativeString(event.Provenance["component"]) != "harness" {
			continue
		}
		layer := nativeString(event.Data["layer"])
		invocation := nativeAttemptInvocation(event, layer, event.Data)
		canonical[canonicalJSON([]any{invocation, event.Data["attempt"]})] = struct{}{}
	}

	type attemptRecord struct {
		phase   string
		attempt float64
	}
	attempts := make(map[string]attemptRecord)
	addAttempt := func(event nativeSessionEvent, data map[string]any, layer string) {
		attempt, ok := safeInteger(data["attempt"])
		if !ok || attempt < 1 || (layer != "harness" && layer != "startup") {
			return
		}
		id := data["attemptId"]
		if id == nil {
			id = data["attempt"]
		}
		startedAt, validStart := nonnegativeFinite(data["startedAt"])
		var startValue any
		if validStart {
			startValue = startedAt
		}
		key := canonicalJSON([]any{nativeAttemptInvocation(event, layer, data), id, startValue})
		attempts[key] = attemptRecord{phase: nativeString(event.Provenance["phase"]), attempt: attempt}
	}
	for _, event := range events {
		if nativeString(event.Provenance["component"]) != "harness" {
			continue
		}
		if event.Type == "harness.attempt" {
			addAttempt(event, event.Data, nativeString(event.Data["layer"]))
		}
		if event.Type != "harness.retry" {
			continue
		}
		for _, source := range []struct {
			field string
			layer string
		}{{"attemptResults", "harness"}, {"startupAttemptResults", "startup"}} {
			rows, _ := event.Data[source.field].([]any)
			for _, row := range rows {
				data, ok := row.(map[string]any)
				if !ok {
					continue
				}
				invocation := nativeAttemptInvocation(event, source.layer, data)
				if _, exists := canonical[canonicalJSON([]any{invocation, data["attempt"]})]; !exists {
					addAttempt(event, data, source.layer)
				}
			}
		}
	}

	retries := 0
	for _, attempt := range attempts {
		if attempt.phase == "agent" && attempt.attempt > 1 {
			retries++
		}
	}
	return retries
}

func nativeAttemptInvocation(event nativeSessionEvent, layer string, data map[string]any) string {
	scope := data["startupAttemptId"]
	if scope == nil {
		if id := nativeString(data["attemptId"]); id != "" {
			if match := startupAttemptPattern.FindStringSubmatch(id); len(match) > 1 {
				scope = match[1]
			}
		}
	}
	if scope == nil {
		scope = ""
	}
	return canonicalJSON([]any{
		nativeString(event.Provenance["phase"]),
		nativeString(event.Provenance["path"]),
		layer,
		scope,
	})
}

func nativeToolCalls(events []nativeSessionEvent) []nativeToolCall {
	var calls []*nativeToolCall
	nativeByID := make(map[string]*nativeToolCall)
	pendingNative := make(map[string][]*nativeToolCall)
	for _, event := range events {
		if event.Type != "tool.execution_start" && event.Type != "tool.execution_complete" {
			continue
		}
		name := nativeString(event.Data["toolName"])
		scope := nativeToolScope(event)
		scopeKey := nativeScopeKey(event)
		toolID := nativeString(event.Data["toolCallId"])
		if event.Type == "tool.execution_start" {
			args, ok := event.Data["input"]
			if !ok {
				if command, exists := event.Data["command"]; exists {
					args, ok = map[string]any{"command": command}, true
				}
			}
			call := &nativeToolCall{
				name: name, arguments: args, hasArguments: ok, scope: scope, id: toolID,
				serverName: nativeString(event.Data["mcpServerName"]), correlation: scopeKey,
			}
			calls = append(calls, call)
			if toolID != "" {
				nativeByID[scopeKey+"\x00"+toolID] = call
			}
			pendingNative[scopeKey+"\x00"+name] = append(pendingNative[scopeKey+"\x00"+name], call)
			continue
		}
		var call *nativeToolCall
		if toolID != "" {
			call = nativeByID[scopeKey+"\x00"+toolID]
		}
		queue := pendingNative[scopeKey+"\x00"+name]
		if call == nil {
			for _, candidate := range queue {
				if !candidate.completed && (toolID == "" || candidate.id == "" || candidate.id == toolID) {
					call = candidate
					break
				}
			}
		}
		if call == nil {
			call = &nativeToolCall{name: name, scope: scope, correlation: scopeKey}
			calls = append(calls, call)
		}
		call.completed = true
		call.failed = nativeToolFailed(event.Data)
		if toolID != "" {
			nativeByID[scopeKey+"\x00"+toolID] = call
		}
	}

	gatewayCalls := nativeGatewayToolCalls(events)
	matchedNative := make([]bool, len(calls))
	for _, gateway := range gatewayCalls {
		duplicate := false
		for index := range calls {
			native := calls[index]
			if matchedNative[index] || native.correlation != gateway.correlation {
				continue
			}
			idMatch := gateway.id != "" && native.id == gateway.id
			nameMatch := native.name == gateway.name || native.name == gateway.serverName+"-"+gateway.name
			serverMatch := gateway.serverName == "" || native.serverName == "" || native.serverName == gateway.serverName
			if (idMatch || nameMatch) && nameMatch && serverMatch {
				matchedNative[index] = true
				duplicate = true
				break
			}
		}
		if !duplicate {
			calls = append(calls, &gateway)
		}
	}
	result := make([]nativeToolCall, 0, len(calls))
	for _, call := range calls {
		result = append(result, *call)
	}
	return result
}

type nativeGatewayCall struct {
	nativeToolCall
	serverName string
}

func nativeGatewayToolCalls(events []nativeSessionEvent) []nativeToolCall {
	var gateway []*nativeGatewayCall
	byID := make(map[string]*nativeGatewayCall)
	pending := make(map[string][]*nativeGatewayCall)
	for _, event := range events {
		if event.Type != "mcp.tool_call" && event.Type != "mcp.rpc.request" && event.Type != "mcp.rpc.response" {
			continue
		}
		if method := nativeString(event.Data["method"]); method != "" && method != "tools/call" {
			continue
		}
		name := nativeString(event.Data["toolName"])
		id := firstString(event.Data, "toolCallId", "rpcId", "requestId")
		server := nativeString(event.Data["serverName"])
		key := nativeScopeKey(event) + "\x00" + server
		var call *nativeGatewayCall
		if id != "" {
			call = byID[key+"\x00"+id]
		}
		if call == nil && event.Type == "mcp.rpc.response" {
			for _, candidate := range pending[key] {
				if !candidate.completed && (name == "" || candidate.name == name) {
					call = candidate
					break
				}
			}
		}
		if call == nil && name == "" && event.Type != "mcp.rpc.request" {
			continue
		}
		if call == nil {
			call = &nativeGatewayCall{
				nativeToolCall: nativeToolCall{
					name: name, scope: nativeToolScope(event), id: id,
					correlation: nativeScopeKey(event),
				},
				serverName: server,
			}
			gateway = append(gateway, call)
			if event.Type == "mcp.rpc.request" && id == "" {
				pending[key] = append(pending[key], call)
			}
		}
		if name != "" {
			call.name = name
		}
		if event.Type != "mcp.rpc.request" {
			call.completed = true
			call.failed = nativeToolFailed(event.Data)
		}
		if id != "" {
			byID[key+"\x00"+id] = call
		}
	}
	result := make([]nativeToolCall, 0, len(gateway))
	for _, call := range gateway {
		result = append(result, call.nativeToolCall)
	}
	return result
}

func nativeToolFailed(data map[string]any) bool {
	if data["success"] == false || data["isError"] == true ||
		data["status"] == "error" || data["status"] == "failure" {
		return true
	}
	if value, ok := data["error"]; ok && value != nil {
		return true
	}
	return false
}

func nativeToolScope(event nativeSessionEvent) []any {
	return []any{
		nativeString(event.Data["sessionId"]),
		nativeString(event.Data["agentId"]),
		nativeString(event.Provenance["path"]),
		nativeString(event.Provenance["attemptId"]),
		nativeString(event.Provenance["startupAttemptId"]),
	}
}

func nativeScopeKey(event nativeSessionEvent) string {
	return strings.Join([]string{
		nativeString(event.Data["sessionId"]),
		nativeString(event.Data["agentId"]),
		nativeString(event.Provenance["attemptId"]),
		nativeString(event.Provenance["startupAttemptId"]),
	}, "\x00")
}

func countNativeLoops(calls []nativeToolCall) int {
	loops := 0
	var previous string
	for index, call := range calls {
		arguments := ""
		if call.hasArguments {
			arguments = canonicalJSON(call.arguments)
		}
		scope := canonicalJSON(call.scope)
		key := scope + "\x00" + call.name + "\x00" + arguments
		if index > 0 && key == previous {
			loops++
		}
		previous = key
	}
	return loops
}

func canonicalJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func filterNativeEvents(events []nativeSessionEvent, eventType string) []nativeSessionEvent {
	var filtered []nativeSessionEvent
	for _, event := range events {
		if event.Type == eventType {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func safeInteger(value any) (float64, bool) {
	number, ok := nonnegativeFinite(value)
	if !ok || math.Trunc(number) != number || number > 9007199254740991 {
		return 0, false
	}
	return number, true
}

func nonnegativeFinite(value any) (float64, bool) {
	number, ok := numberValueOK(value)
	return number, ok && number >= 0 && finiteNative(number)
}

func numberValueOK(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

func finiteNative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func nativeString(value any) string {
	text, _ := value.(string)
	return text
}

func firstString(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := nativeString(data[key]); value != "" {
			return value
		}
	}
	return ""
}
