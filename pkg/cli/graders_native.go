package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

const nativeGraderImplementationID = "gh-aw/graders"
const nativeGraderImplementationVersion = 3
const nativeMaxSafeCount = 1<<53 - 1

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
	name          string
	arguments     any
	hasArguments  bool
	scope         []any
	failed        bool
	completed     bool
	id            string
	crossSourceID string
	serverName    string
	correlation   string
	attemptScope  []any
}

type nativeCallQueue struct {
	calls []*nativeToolCall
	next  int
}

type nativeGatewayQueue struct {
	calls []*nativeGatewayCall
	next  int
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
	Message        string               `json:"message,omitempty"`
	Diagnostics    map[string]any       `json:"diagnostics,omitempty"`
}

type nativeImplementation struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func nativeGraderSupportsDefinition(definition graderRunDefinition) bool {
	if definition.Source != "builtin" || definition.Script != "" || len(definition.Config) != 0 {
		return false
	}
	_, isNativeDefault := nativeDefaultGraderIDs[definition.ID]
	return isNativeDefault || isNativeFirewallGrader(definition.ID)
}

func runNativeBuiltinGrader(grader graderRunDefinition, payload json.RawMessage, output io.Writer) (bool, error) {
	if !nativeGraderSupportsDefinition(grader) {
		return false, nil
	}
	result := nativeGraderResult{
		ID:             grader.ID,
		Name:           grader.Name,
		Description:    grader.Description,
		Unit:           grader.Unit,
		Status:         "unavailable",
		Source:         "builtin",
		Implementation: nativeImplementation{ID: nativeGraderImplementationID, Version: nativeGraderImplementationVersion},
	}
	if result.Name == "" {
		result.Name = grader.ID
	}
	if isNativeFirewallGrader(grader.ID) {
		if err := gradeNativeFirewall(payload, &result); err != nil {
			return true, fmt.Errorf("cannot decode unified session for native grader: %w", err)
		}
	} else {
		var events []nativeSessionEvent
		if err := json.Unmarshal(payload, &events); err != nil {
			return true, fmt.Errorf("cannot decode unified session for native grader: %w", err)
		}
		lookups := makeNativeSessionLookups(events)
		result.Value = lookups.graderValue(grader.ID)
		if len(lookups.toolCalls) == 0 && (grader.ID == "tool-success-rate" || grader.ID == "trajectory-efficiency") {
			result.Message = "no tool calls recorded"
		}
	}
	value := result.Value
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

func (lookups nativeSessionLookups) graderValue(id string) *float64 {
	var value float64
	switch id {
	case "tool-success-rate":
		if len(lookups.toolCalls) == 0 {
			return nil
		}
		value = float64(len(lookups.toolCalls)-lookups.failedToolCalls) / float64(len(lookups.toolCalls))
	case "tool-failure-count":
		value = float64(lookups.failedToolCalls)
	case "retries":
		value = float64(lookups.retryCount)
	case "loops":
		value = float64(countNativeLoops(lookups.toolCalls))
	case "trajectory-efficiency":
		if len(lookups.toolCalls) == 0 {
			return nil
		}
		names := make(map[string]struct{}, len(lookups.toolCalls))
		for _, call := range lookups.toolCalls {
			names[call.name] = struct{}{}
		}
		value = float64(len(names)) / float64(len(lookups.toolCalls))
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
	allInputsValid := len(usageEvents) > 0
	allTokensValid := len(usageEvents) > 0
	allDurationsValid := len(usageEvents) > 0
	var inputTotal, outputTotal, durationTotal, peakInput float64
	var firstInputTokens, firstOutputTokens float64
	var workingSetInputTotal, inputTokens big.Int
	for index, event := range usageEvents {
		usage, _ := event.Data["usage"].(map[string]any)
		provider, _ := event.Data["provider"].(string)
		if n, ok := nativeInclusiveInputTokens(provider, usage); ok {
			if index == 0 {
				firstInputTokens = n
			}
			inputTotal += n
			workingSetInputTotal.Add(&workingSetInputTotal, inputTokens.SetUint64(uint64(n)))
			peakInput = math.Max(peakInput, n)
		} else {
			allInputsValid = false
			allTokensValid = false
		}
		if n, ok := safeInteger(usage["outputTokens"]); ok {
			if index == 0 {
				firstOutputTokens = n
			}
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
		// Match the JavaScript BigInt total: round once, not after each addition.
		total, _ := workingSetInputTotal.Float64()
		factor := total / peakInput
		if finiteNative(factor) {
			workingSetFactor = &factor
		}
	}

	var contextGrowth *float64
	if len(usageEvents) > 0 && allTokensValid {
		firstTokens := firstInputTokens + firstOutputTokens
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
	attemptScopes := nativeAttemptScopes(events)
	var calls []*nativeToolCall
	nativeByID := make(map[string]*nativeToolCall)
	pendingNative := make(map[string]*nativeCallQueue)
	for _, event := range events {
		if event.Type != "tool.execution_start" && event.Type != "tool.execution_complete" {
			continue
		}
		name := nativeString(event.Data["toolName"])
		attemptScope := nativeAttemptScope(event, attemptScopes)
		scope := nativeToolScope(event, attemptScope)
		scopeKey := nativeCorrelationScopeKey(event, attemptScope)
		toolID := nativeString(event.Data["toolCallId"])
		if event.Type == "tool.execution_start" {
			args, ok := event.Data["input"]
			if !ok || args == nil {
				ok = false
				if command, exists := event.Data["command"]; exists && nativeTruthy(command) {
					args, ok = map[string]any{"command": command}, true
				}
			}
			call := &nativeToolCall{
				name: name, arguments: args, hasArguments: ok, scope: scope, id: toolID,
				crossSourceID: toolID, serverName: nativeString(event.Data["mcpServerName"]), correlation: scopeKey, attemptScope: attemptScope,
			}
			calls = append(calls, call)
			if toolID != "" {
				nativeByID[scopeKey+"\x00"+toolID] = call
			}
			queueKey := scopeKey + "\x00" + name
			queue := pendingNative[queueKey]
			if queue == nil {
				queue = &nativeCallQueue{}
				pendingNative[queueKey] = queue
			}
			queue.calls = append(queue.calls, call)
			continue
		}
		var call *nativeToolCall
		if toolID != "" {
			call = nativeByID[scopeKey+"\x00"+toolID]
		}
		queue := pendingNative[scopeKey+"\x00"+name]
		if call == nil {
			for queue != nil && queue.next < len(queue.calls) {
				candidate := queue.calls[queue.next]
				queue.next++
				if candidate.completed || (toolID != "" && candidate.id != "" && candidate.id != toolID) {
					continue
				}
				call = candidate
				break
			}
		}
		if call == nil {
			call = &nativeToolCall{name: name, scope: scope, correlation: scopeKey, attemptScope: attemptScope}
			calls = append(calls, call)
		}
		call.completed = true
		call.failed = nativeToolFailed(event.Data)
		if toolID != "" {
			nativeByID[scopeKey+"\x00"+toolID] = call
		}
	}

	gatewayCalls := nativeGatewayToolCalls(events)
	nativeCallCount := len(calls)
	matchedNative := make([]bool, nativeCallCount)
	nativeByCorrelationID := make(map[string][]int)
	nativeByCorrelationName := make(map[string][]int)
	for index := range nativeCallCount {
		native := calls[index]
		if native.id != "" {
			key := nativeCrossSourceIDKey(native.attemptScope, native.id, native.name, native.serverName)
			nativeByCorrelationID[key] = append(nativeByCorrelationID[key], index)
		}
		if native.serverName != "" && native.name != "" {
			key := nativeCrossSourceNameKey(native.attemptScope, native.serverName, native.name)
			nativeByCorrelationName[key] = append(nativeByCorrelationName[key], index)
		}
	}
	idCursors := make(map[string]int)
	nameCursors := make(map[string]int)
	for _, gateway := range gatewayCalls {
		if nativeGatewayMatches(gateway, calls, matchedNative, nativeByCorrelationID, nativeByCorrelationName, idCursors, nameCursors) {
			continue
		}
		calls = append(calls, &gateway)
	}
	result := make([]nativeToolCall, 0, len(calls))
	for _, call := range calls {
		result = append(result, *call)
	}
	return result
}

type nativeGatewayCall struct {
	nativeToolCall
}

func nativeGatewayToolCalls(events []nativeSessionEvent) []nativeToolCall {
	attemptScopes := nativeAttemptScopes(events)
	var gateway []*nativeGatewayCall
	byID := make(map[string]*nativeGatewayCall)
	pending := make(map[string]*nativeGatewayQueue)
	pendingByName := make(map[string]*nativeGatewayQueue)
	otherRequests := make(map[string]int)
	for _, event := range events {
		if event.Type != "mcp.tool_call" && event.Type != "mcp.rpc.request" && event.Type != "mcp.rpc.response" {
			continue
		}
		attemptScope := nativeAttemptScope(event, attemptScopes)
		id, hasID := nativeRPCID(event.Data)
		server := nativeString(event.Data["serverName"])
		key := nativeGatewayScopeKey(event, attemptScope, server)
		if method := nativeString(event.Data["method"]); method != "" && method != "tools/call" {
			if event.Type == "mcp.rpc.request" && hasID {
				otherRequests[key+"\x00"+canonicalJSON(id)]++
			}
			if event.Type == "mcp.rpc.response" && hasID {
				requestKey := key + "\x00" + canonicalJSON(id)
				if otherRequests[requestKey] > 0 {
					otherRequests[requestKey]--
				}
			}
			continue
		}
		if event.Type == "mcp.rpc.response" && hasID {
			requestKey := key + "\x00" + canonicalJSON(id)
			if otherRequests[requestKey] > 0 {
				otherRequests[requestKey]--
				continue
			}
		}
		name := nativeString(event.Data["toolName"])
		idKey := canonicalJSON(id)
		var call *nativeGatewayCall
		if hasID {
			call = byID[key+"\x00"+idKey]
			if event.Type == "mcp.rpc.response" && call != nil && call.completed {
				call = nil
			}
		}
		if call == nil && event.Type == "mcp.rpc.response" {
			queue := pending[key]
			if name != "" {
				queue = pendingByName[key+"\x00"+name]
			}
			for queue != nil && queue.next < len(queue.calls) {
				candidate := queue.calls[queue.next]
				queue.next++
				if candidate.completed {
					continue
				}
				call = candidate
				break
			}
		}
		if call == nil && name == "" && event.Type != "mcp.rpc.request" {
			continue
		}
		if call == nil && name == "" {
			continue
		}
		if call == nil {
			call = &nativeGatewayCall{
				nativeToolCall: nativeToolCall{
					name: name, scope: nativeToolScope(event, attemptScope), id: nativeString(id),
					crossSourceID: nativeRPCIDString(id), serverName: server,
					correlation: nativeCorrelationScopeKey(event, attemptScope), attemptScope: attemptScope,
				},
			}
			gateway = append(gateway, call)
			if event.Type == "mcp.rpc.request" && !hasID {
				queue := pending[key]
				if queue == nil {
					queue = &nativeGatewayQueue{}
					pending[key] = queue
				}
				queue.calls = append(queue.calls, call)
				nameQueueKey := key + "\x00" + name
				nameQueue := pendingByName[nameQueueKey]
				if nameQueue == nil {
					nameQueue = &nativeGatewayQueue{}
					pendingByName[nameQueueKey] = nameQueue
				}
				nameQueue.calls = append(nameQueue.calls, call)
			}
		}
		if name != "" {
			call.name = name
		}
		if hasID {
			call.crossSourceID = nativeRPCIDString(id)
		}
		if event.Type != "mcp.rpc.request" {
			call.completed = true
			call.failed = nativeToolFailed(event.Data)
		}
		if hasID {
			byID[key+"\x00"+idKey] = call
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
	exitCode, ok := data["exitCode"].(float64)
	return ok && exitCode != 0
}

func nativeToolScope(event nativeSessionEvent, attemptScope []any) []any {
	scope := []any{
		nativeString(event.Data["sessionId"]),
		nativeString(event.Data["agentId"]),
		nativeString(event.Provenance["path"]),
	}
	return append(scope, attemptScope...)
}

func nativeAttemptScopes(events []nativeSessionEvent) map[string]string {
	type attempt struct {
		id         string
		startupID  string
		invocation string
		strategy   string
		number     float64
		order      int
	}
	var attempts []attempt
	for index, event := range events {
		if event.Type != "harness.attempt" || nativeString(event.Provenance["component"]) != "harness" ||
			nativeString(event.Provenance["phase"]) != "agent" {
			continue
		}
		id := nativeString(event.Data["attemptId"])
		if id == "" {
			continue
		}
		number, ok := safeInteger(event.Data["attempt"])
		if !ok || number < 1 {
			continue
		}
		startupID := nativeString(event.Data["startupAttemptId"])
		if startupID == "" {
			if match := startupAttemptPattern.FindStringSubmatch(id); len(match) > 1 {
				startupID = match[1]
			}
		}
		startup := any("")
		if startupID != "" {
			startup = startupID
		}
		invocation := canonicalJSON([]any{
			nativeString(event.Provenance["phase"]), nativeString(event.Provenance["path"]),
			nativeString(event.Data["layer"]), startup,
		})
		attempts = append(attempts, attempt{
			id: id, startupID: startupID,
			invocation: invocation, strategy: nativeString(event.Data["strategy"]), number: number, order: index,
		})
	}
	slices.SortStableFunc(attempts, func(first, second attempt) int {
		if first.number < second.number {
			return -1
		}
		if first.number > second.number {
			return 1
		}
		if first.order < second.order {
			return -1
		}
		if first.order > second.order {
			return 1
		}
		return 0
	})
	resolved := make(map[string]string, len(attempts))
	previous := make(map[string]string)
	for _, current := range attempts {
		idKey := nativeAttemptIDKey(current.id, current.startupID)
		root := idKey
		if current.strategy == "resume" {
			if prior := previous[current.invocation]; prior != "" {
				root = prior
			}
		}
		resolved[idKey] = root
		previous[current.invocation] = root
	}
	return resolved
}

func nativeAttemptIDKey(id, startupID string) string {
	if startupID != "" {
		return canonicalJSON([]any{startupID, id})
	}
	return canonicalJSON(id)
}

func nativeAttemptScope(event nativeSessionEvent, attemptScopes map[string]string) []any {
	id := nativeString(event.Provenance["attemptId"])
	if id == "" {
		return nil
	}
	startupID := nativeString(event.Provenance["startupAttemptId"])
	if startupID == "" {
		if match := startupAttemptPattern.FindStringSubmatch(id); len(match) > 1 {
			startupID = match[1]
		}
	}
	key := nativeAttemptIDKey(id, startupID)
	if nativeString(event.Data["sessionId"]) != "" {
		if resolved := attemptScopes[key]; resolved != "" {
			key = resolved
		}
	}
	return []any{key}
}

func nativeCorrelationScopeKey(event nativeSessionEvent, attemptScope []any) string {
	return canonicalJSON([]any{
		nativeString(event.Data["sessionId"]),
		nativeString(event.Data["agentId"]),
		attemptScope,
	})
}

func nativeGatewayScopeKey(event nativeSessionEvent, attemptScope []any, server string) string {
	scope := []any{server, attemptScope}
	if nativeString(event.Provenance["attemptId"]) != "" {
		scope = append(scope, nativeString(event.Data["sessionId"]), nativeString(event.Data["agentId"]))
	}
	return canonicalJSON(scope)
}

func nativeRPCID(data map[string]any) (any, bool) {
	for _, key := range []string{"toolCallId", "rpcId", "requestId"} {
		if value, ok := data[key]; ok && value != nil {
			return value, true
		}
	}
	return nil, false
}

func nativeRPCIDString(id any) string {
	if id == nil {
		return ""
	}
	return fmt.Sprint(id)
}

func nativeTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0 && !math.IsNaN(typed)
	default:
		return true
	}
}

func nativeCrossSourceIDKey(attemptScope []any, id, name, server string) string {
	return canonicalJSON([]any{attemptScope, id, name, server})
}

func nativeCrossSourceNameKey(attemptScope []any, server, name string) string {
	return canonicalJSON([]any{attemptScope, server, name})
}

func nativeGatewayMatches(gateway nativeToolCall, calls []*nativeToolCall, matched []bool, byID, byName map[string][]int, idCursors, nameCursors map[string]int) bool {
	tryCandidates := func(key string, candidates map[string][]int, cursors map[string]int, requireServer bool) bool {
		indices := candidates[key]
		for cursors[key] < len(indices) {
			index := indices[cursors[key]]
			cursors[key]++
			native := calls[index]
			if matched[index] {
				continue
			}
			nameMatches := native.name == gateway.name || native.name == gateway.serverName+"-"+gateway.name
			serverMatches := native.serverName == "" || native.serverName == gateway.serverName
			if nameMatches && serverMatches && (!requireServer || native.serverName != "") {
				matched[index] = true
				return true
			}
		}
		return false
	}

	if gateway.crossSourceID != "" {
		for _, name := range []string{gateway.name, gateway.serverName + "-" + gateway.name} {
			for _, server := range []string{"", gateway.serverName} {
				key := nativeCrossSourceIDKey(gateway.attemptScope, gateway.crossSourceID, name, server)
				if tryCandidates(key, byID, idCursors, false) {
					return true
				}
			}
		}
	}
	if gateway.serverName == "" || gateway.name == "" {
		return false
	}
	for _, name := range []string{gateway.serverName + "-" + gateway.name, gateway.name} {
		key := nativeCrossSourceNameKey(gateway.attemptScope, gateway.serverName, name)
		if tryCandidates(key, byName, nameCursors, true) {
			return true
		}
	}
	return false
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
	if !ok || math.Trunc(number) != number || number > nativeMaxSafeCount {
		return 0, false
	}
	return number, true
}

// Keep the legacy provider convention in sync with input_token_accounting.cjs.
func nativeInclusiveInputTokens(provider string, usage map[string]any) (float64, bool) {
	overflow, hasOverflow := usage["overflowedTokens"]
	overflowed, validOverflow := overflow.([]any)
	observed := func(key string) (float64, bool) {
		if hasOverflow && (!validOverflow || slices.Contains(overflowed, any(key))) {
			return 0, false
		}
		return safeInteger(usage[key])
	}
	input, validInput := observed("inputTokens")
	if !validInput {
		return 0, false
	}
	flag, hasFlag := usage["inputTokensIncludeCache"]
	included, validFlag := flag.(bool)
	if hasFlag && !validFlag {
		return 0, false
	}
	if included {
		return input, true
	}
	read, validRead := observed("cacheReadInputTokens")
	write, validWrite := observed("cacheCreationInputTokens")
	if !validRead || !validWrite {
		return 0, false
	}
	if !hasFlag {
		switch strings.ToLower(strings.TrimSpace(provider)) {
		case "", "openai", "azure-openai", "azure_openai", "github-copilot", "github", "copilot", "github_models":
			input = math.Max(input-read, 0)
		}
	}
	return safeInteger(input + read + write)
}

func nonnegativeFinite(value any) (float64, bool) {
	number, ok := value.(float64)
	return number, ok && number >= 0 && finiteNative(number)
}

func finiteNative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func nativeString(value any) string {
	text, _ := value.(string)
	return text
}
