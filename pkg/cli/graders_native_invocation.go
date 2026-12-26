package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Native replay of actions/setup/js/invocation_evidence_graders.cjs.
var nativeInvocationGraderIDs = []string{"tool-result-coverage", "subagent-trace-coverage", "subagent-fanout", "recursion-depth"}

var (
	nativeInvocationToolIdentity  = []string{"toolName", "mcpServerName"}
	nativeInvocationChildIdentity = []string{"invocationId", "target", "agentName", "toolCallId"}
	nativeInvocationResultFields  = []string{"output", "result", "structuredContent", "fileEdits", "error"}
	nativeInvocationToolStart     = []string{"toolName", "mcpServerName", "input", "command"}
	nativeInvocationToolTerminal  = []string{"output", "result", "structuredContent", "fileEdits", "error", "exitCode", "success", "isError", "status"}
	nativeInvocationTopology      = []string{"target", "spawnDepth", "parentId", "agentId", "parentToolUseId"}
)

type nativeInvocationEvent struct {
	position   int
	eventType  string
	raw        map[string]any
	data       map[string]any
	provenance map[string]any
}

func (event *nativeInvocationEvent) envelope() jsValue {
	value, present := event.raw["agentId"]
	return jsValue{value, present}
}

func (event *nativeInvocationEvent) field(key string) jsValue {
	value, present := event.data[key]
	return jsValue{value, present}
}

func (event *nativeInvocationEvent) source(key string) jsValue {
	value, present := event.provenance[key]
	return jsValue{value, present}
}

// observed is {...event.data, target: event.agentId}.
func (event *nativeInvocationEvent) observed(key string) jsValue {
	if key == "target" {
		return event.envelope()
	}
	return event.field(key)
}

func (event *nativeInvocationEvent) native() bool {
	return event.provenance["phase"] == "agent" && event.provenance["component"] == "agent"
}

func (event *nativeInvocationEvent) pathKey() string {
	value, present := event.provenance["path"]
	return jsSetKey(value, present, "p"+strconv.Itoa(event.position))
}

func (v jsValue) nullish() bool { return !v.present || v.value == nil }

func (v jsValue) explicitNull() bool { return v.present && v.value == nil }

func coalesce(values ...jsValue) jsValue {
	for _, value := range values {
		if !value.nullish() {
			return value
		}
	}
	return values[len(values)-1]
}

func nativeInvocationID(value jsValue) bool {
	id, ok := value.value.(string)
	return value.present && ok && strings.TrimFunc(id, jsWhitespace) != "" && !strings.Contains(id, "***") && !strings.HasPrefix(id, "legacy:")
}

// Keep the producer's explicit null (root) distinct from an absent scope.
func encodeNativeInvocationParts(parts ...jsValue) string {
	values := make([]any, len(parts))
	for index, part := range parts {
		if part.present {
			values[index] = part.value
		} else {
			values[index] = false
		}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return string(encoded)
}

type nativeInvocationIdentity struct {
	key, source, target, dispatch string // "" is null or undefined
}

func nativeInvocationIdentityOf(event *nativeInvocationEvent, child bool) *nativeInvocationIdentity {
	invocation, envelope, toolCall := event.field("invocationId"), event.envelope(), event.field("toolCallId")
	kind := "dispatch"
	switch {
	case !child || !invocation.nullish():
		kind = "invocation"
	case !envelope.nullish():
		kind = "target"
	}
	id, actor := toolCall, coalesce(event.field("agentId"), envelope)
	if child {
		id, actor = coalesce(invocation, envelope, toolCall), event.field("agentId")
	}
	source := []jsValue{event.source("path"), event.source("startupAttemptId"), event.source("attemptId"), event.field("sessionId")}
	scope := append(slices.Clone(source), actor, event.field("parentToolUseId"), event.field("parentToolCallId"))
	if !nativeInvocationID(event.source("path")) {
		return nil
	}
	for _, part := range scope {
		if !part.nullish() && !nativeInvocationID(part) {
			return nil
		}
	}
	if !child && !envelope.nullish() && !jsStrictEqual(envelope.value, actor.value) {
		return nil
	}
	ids := &nativeInvocationIdentity{source: encodeNativeInvocationParts(source...)}
	qualified := func(kind string, id jsValue) string {
		return encodeNativeInvocationParts(append(slices.Clone(scope), jsValue{kind, true}, id)...)
	}
	if nativeInvocationID(id) && (envelope.nullish() || nativeInvocationID(envelope)) {
		ids.key = qualified(kind, id)
	}
	if child && nativeInvocationID(envelope) {
		ids.target = qualified("target", envelope)
	}
	if child && nativeInvocationID(toolCall) {
		ids.dispatch = qualified("dispatch", toolCall)
	}
	return ids
}

// Repeated observations may fill omitted fields, never overwrite contradictions.
func compatibleNativeInvocation(seen map[string]any, event *nativeInvocationEvent, fields []string) bool {
	matches := true
	for _, field := range fields {
		observed := event.observed(field)
		if !observed.present {
			continue
		}
		if previous, ok := seen[field]; ok {
			matches = matches && equalNativeJSON(previous, observed.value)
		} else {
			seen[field] = observed.value
		}
	}
	return matches
}

func nativeChildOutcome(event *nativeInvocationEvent) string {
	cancelled, outcome := event.field("cancelled"), event.field("outcome")
	if _, isBool := cancelled.value.(bool); cancelled.present && !isBool {
		return ""
	}
	expected := "completed"
	switch {
	case event.eventType == "subagent.failed":
		expected = "failed"
	case cancelled.value == true || outcome.value == "cancelled":
		expected = "cancelled"
	}
	if (expected == "failed" && cancelled.value == true) || (expected == "cancelled" && cancelled.value == false) || (outcome.present && outcome.value != expected) {
		return ""
	}
	return expected
}

type nativeInvocationEntry struct {
	source                                                            string
	firstIndex                                                        jsValue
	start, topology, terminal                                         map[string]any
	recordID                                                          jsValue
	startConflict, topologyConflict, terminalConflict, ended, covered bool
}

type nativeInvocationDiagnostics struct {
	denominator, numerator, unidentifiedStarts, unidentifiedTerminals, orphanTerminals, duplicateStarts, duplicateTerminals, conflictingStarts, conflictingTerminals, missingTerminals, missingResults, captureWarnings int
}

func (d *nativeInvocationDiagnostics) object() map[string]any {
	return map[string]any{
		"denominator": d.denominator, "numerator": d.numerator, "unidentifiedStarts": d.unidentifiedStarts, "unidentifiedTerminals": d.unidentifiedTerminals,
		"orphanTerminals": d.orphanTerminals, "duplicateStarts": d.duplicateStarts, "duplicateTerminals": d.duplicateTerminals, "conflictingStarts": d.conflictingStarts,
		"conflictingTerminals": d.conflictingTerminals, "missingTerminals": d.missingTerminals, "missingResults": d.missingResults, "captureWarnings": d.captureWarnings,
	}
}

type nativeInvocationIndex struct {
	keys        []string
	starts      map[string]*nativeInvocationEntry
	diagnostics nativeInvocationDiagnostics
	paths       map[string]struct{}
}

// nativeInvocationAliases maps an alias to its unique start key; "" means ambiguous or unidentified.
type nativeInvocationAliases map[string]string

func (aliases nativeInvocationAliases) claim(alias, key string) {
	if alias == "" {
		return
	}
	if previous, ok := aliases[alias]; ok && previous != key {
		key = ""
	}
	aliases[alias] = key
}

type nativeInvocationSession struct {
	events []*nativeInvocationEvent
	byType map[string][]*nativeInvocationEvent
}

func (session *nativeInvocationSession) native(eventType string) []*nativeInvocationEvent {
	var events []*nativeInvocationEvent
	for _, event := range session.byType[eventType] {
		if event.native() {
			events = append(events, event)
		}
	}
	return events
}

// Coverage is of distinct, identifiable native starts only. Neither an MCP
// response nor an orphan completion creates a start.
func indexNativeInvocations(session *nativeInvocationSession, child bool) *nativeInvocationIndex {
	index := &nativeInvocationIndex{starts: make(map[string]*nativeInvocationEntry), paths: make(map[string]struct{})}
	diagnostics := &index.diagnostics
	targets, dispatches := nativeInvocationAliases{}, nativeInvocationAliases{}
	fields, startFields, startType, terminalTypes := nativeInvocationToolIdentity, nativeInvocationToolStart, "tool.execution_start", []string{"tool.execution_complete"}
	if child {
		fields, startFields, startType, terminalTypes = nativeInvocationChildIdentity, nativeInvocationChildIdentity, "subagent.started", []string{"subagent.completed", "subagent.failed"}
	}
	for _, event := range session.native(startType) {
		index.paths[event.pathKey()] = struct{}{}
		ids := nativeInvocationIdentityOf(event, child)
		if ids != nil {
			dispatches.claim(ids.dispatch, ids.key)
		}
		if ids == nil || ids.key == "" {
			diagnostics.unidentifiedStarts++
			continue
		}
		entry := index.starts[ids.key]
		position := event.source("index")
		if entry == nil {
			entry = &nativeInvocationEntry{source: ids.source, firstIndex: position, start: map[string]any{}, topology: map[string]any{}, terminal: map[string]any{}}
			index.starts[ids.key] = entry
			index.keys = append(index.keys, ids.key)
		} else {
			diagnostics.duplicateStarts++
			if ids.key == ids.dispatch {
				recordID := jsValue{}
				recordID.value, recordID.present = event.raw["id"]
				if !nativeInvocationID(recordID) || !entry.recordID.present || !jsStrictEqual(recordID.value, entry.recordID.value) {
					entry.startConflict = true
				}
			}
			entry.firstIndex = jsMin(entry.firstIndex, position)
		}
		// A dispatch can fan out. Without a target or invocation ID a second
		// start can only be deduplicated by the same native start record ID.
		if ids.key == ids.dispatch {
			entry.recordID.value, entry.recordID.present = event.raw["id"]
		}
		if !compatibleNativeInvocation(entry.start, event, startFields) {
			entry.startConflict = true
		}
		if child && !compatibleNativeInvocation(entry.topology, event, nativeInvocationTopology) {
			entry.topologyConflict = true
		}
		targets.claim(ids.target, ids.key)
	}
	for _, aliases := range []nativeInvocationAliases{targets, dispatches} {
		for alias, unique := range aliases {
			if entry := index.starts[alias]; entry != nil && unique == "" {
				entry.startConflict = true
			}
		}
	}
	for _, eventType := range terminalTypes {
		for _, event := range session.native(eventType) {
			index.paths[event.pathKey()] = struct{}{}
			ids := nativeInvocationIdentityOf(event, child)
			if ids == nil || ids.key == "" {
				diagnostics.unidentifiedTerminals++
				continue
			}
			entry := index.starts[ids.key]
			if entry == nil && ids.target != "" {
				key, ok := targets[ids.target]
				if ok && key == "" && event.field("invocationId").nullish() {
					diagnostics.conflictingTerminals++
					continue
				}
				// Never replace an explicitly different invocation ID with an actor match.
				if key != "" && (event.field("invocationId").nullish() || key == ids.target) {
					entry = index.starts[key]
				}
			}
			if entry == nil && ids.dispatch != "" {
				key, ok := dispatches[ids.dispatch]
				if ok && key == "" && ids.key == ids.dispatch {
					diagnostics.conflictingTerminals++
					continue
				}
				if key != "" && (ids.key == ids.dispatch || key == ids.dispatch) {
					entry = index.starts[key]
				}
			}
			if entry == nil {
				diagnostics.orphanTerminals++
				continue
			}
			if before, _ := jsLess(event.source("index"), entry.firstIndex); before {
				diagnostics.orphanTerminals++
				continue
			}
			if entry.ended {
				diagnostics.duplicateTerminals++
			}
			entry.ended = true
			if !compatibleNativeInvocation(entry.start, event, fields) {
				entry.terminalConflict = true
			}
			if child {
				// A later cancellation can follow a recorded completion. Both prove a
				// terminal was observed; this metric does not classify success.
				if nativeChildOutcome(event) == "" {
					entry.terminalConflict = true
				} else {
					entry.covered = true
				}
				continue
			}
			if !compatibleNativeInvocation(entry.terminal, event, nativeInvocationToolTerminal) {
				entry.terminalConflict = true
			}
			if slices.ContainsFunc(nativeInvocationResultFields, func(field string) bool { return !event.observed(field).nullish() }) || jsSafeInteger(event.data["exitCode"]) {
				entry.covered = true
			}
		}
	}
	diagnostics.denominator = len(index.starts)
	for _, key := range index.keys {
		entry := index.starts[key]
		if entry.startConflict {
			diagnostics.conflictingStarts++
		}
		if entry.terminalConflict {
			diagnostics.conflictingTerminals++
		}
		if !entry.ended {
			diagnostics.missingTerminals++
		} else if !entry.covered {
			diagnostics.missingResults++
		}
		if entry.covered && !entry.startConflict && !entry.terminalConflict {
			diagnostics.numerator++
		}
	}
	return index
}

func nativeInvocationCoverage(d nativeInvocationDiagnostics, emptyReason string) map[string]any {
	result := map[string]any{"value": nil, "diagnostics": d.object()}
	switch {
	case d.conflictingStarts != 0 || d.conflictingTerminals != 0:
		result["message"] = "unavailable: conflicting invocation evidence"
	case d.denominator == 0:
		switch {
		case d.unidentifiedStarts != 0 || d.unidentifiedTerminals != 0 || d.orphanTerminals != 0:
			result["message"] = "unavailable: no identifiable native starts for the observed evidence"
		case emptyReason != "":
			result["message"] = emptyReason
		default:
			result["message"] = "not applicable: no native starts observed"
		}
	default:
		result["value"] = float64(d.numerator) / float64(d.denominator)
		if d.captureWarnings != 0 {
			result["message"] = "partial capture: coverage of recorded identifiable native starts only"
		}
	}
	return result
}

// Depth is the producer's one-based spawnDepth, never a reconstructed tree.
// Count direct launches, not names or maximum per-parent branching. An absent
// parent is unknown; an explicit null parent relation signifies the root.
func nativeInvocationTopologyResults(index *nativeInvocationIndex, emptyMessage string) map[string]any {
	var maxDepth float64
	var withDepth, direct, classified int
	parentsByID := make(map[string]*nativeInvocationEntry) // nil marks an ambiguous parent
	parentKey := func(source, kind string, id any) string {
		return encodeNativeInvocationParts(jsValue{source, true}, jsValue{kind, true}, jsValue{id, true})
	}
	for _, key := range index.keys {
		entry := index.starts[key]
		for _, link := range []struct {
			kind string
			id   jsValue
		}{{"actor", lookupJS(entry.topology, "target")}, {"launcher", lookupJS(entry.start, "toolCallId")}} {
			if !nativeInvocationID(link.id) {
				continue
			}
			id := parentKey(entry.source, link.kind, link.id.value)
			if _, seen := parentsByID[id]; seen {
				parentsByID[id] = nil
			} else {
				parentsByID[id] = entry
			}
		}
	}
	for _, key := range index.keys {
		entry := index.starts[key]
		spawnDepth, parentID, agentID, parentToolUseID := lookupJS(entry.topology, "spawnDepth"), lookupJS(entry.topology, "parentId"), lookupJS(entry.topology, "agentId"), lookupJS(entry.topology, "parentToolUseId")
		depth, _ := jsNumber(spawnDepth.value)
		hasDepth := spawnDepth.present && jsSafeInteger(spawnDepth.value) && depth >= 1
		var parents []jsValue
		for _, parent := range []jsValue{parentID, agentID} {
			if !parent.nullish() {
				parents = append(parents, parent)
			}
		}
		type link struct {
			kind string
			id   jsValue
		}
		var links []link
		for _, parent := range parents {
			links = append(links, link{"actor", parent})
		}
		links = append(links, link{"launcher", parentToolUseID})
		var linked []*nativeInvocationEntry
		for _, candidate := range links {
			if !nativeInvocationID(candidate.id) {
				continue
			}
			if parent, ok := parentsByID[parentKey(entry.source, candidate.kind, candidate.id.value)]; ok {
				linked = append(linked, parent)
			}
		}
		distinctParents := len(parents) < 2 || jsSetKey(parents[0].value, true, "0") == jsSetKey(parents[1].value, true, "1")
		distinctLinked := true
		for _, parent := range linked {
			distinctLinked = distinctLinked && parent == linked[0]
		}
		// A real parent is already running and is exactly one level shallower.
		// Strict source-local launch order on every observed edge rules out cycles.
		invalidLink := slices.ContainsFunc(linked, func(parent *nativeInvocationEntry) bool {
			if parent == nil {
				return true
			}
			if less, ok := jsLess(parent.firstIndex, entry.firstIndex); ok && !less {
				return true
			}
			parentDepth, parentHasNumber := jsNumber(parent.topology["spawnDepth"])
			return hasDepth && parentHasNumber && parentDepth+1 != depth
		})
		if !distinctParents || !distinctLinked || invalidLink {
			continue
		}
		nested := nativeInvocationID(parentToolUseID) || len(linked) > 0
		root := parentID.explicitNull() || parentToolUseID.explicitNull()
		allNative := !slices.ContainsFunc(parents, func(parent jsValue) bool { return !nativeInvocationID(parent) })
		selfParent := slices.ContainsFunc(parents, func(parent jsValue) bool {
			target := lookupJS(entry.topology, "target")
			return target.present && jsStrictEqual(parent.value, target.value)
		})
		if entry.topologyConflict || !allNative || selfParent || (nested && root) || (spawnDepth.present && !hasDepth) {
			continue
		}
		if hasDepth && ((depth == 1 && nested) || (depth != 1 && root)) {
			continue
		}
		if hasDepth {
			withDepth++
			maxDepth = max(maxDepth, depth)
		}
		if hasDepth || nested || root {
			classified++
			if (hasDepth && depth == 1) || (!hasDepth && root) {
				direct++
			}
		}
	}
	d := index.diagnostics
	population := d.denominator > 0 && d.unidentifiedStarts == 0 && d.conflictingStarts == 0 && d.captureWarnings == 0
	measure := func(value float64, classifiedStarts int, message string) map[string]any {
		counts := map[string]any{"identifiedStarts": d.denominator, "unidentifiedStarts": d.unidentifiedStarts, "conflictingStarts": d.conflictingStarts, "classifiedStarts": classifiedStarts, "captureWarnings": d.captureWarnings}
		if population && classifiedStarts == d.denominator {
			return map[string]any{"value": value, "diagnostics": counts}
		}
		result := map[string]any{"value": nil, "diagnostics": counts}
		switch {
		case d.captureWarnings != 0:
			result["message"] = "unavailable: incomplete native agent evidence"
		case d.denominator != 0 || d.unidentifiedStarts != 0:
			result["message"] = message
		case emptyMessage != "":
			result["message"] = emptyMessage
		}
		return result
	}
	return map[string]any{
		"recursion-depth": measure(maxDepth, withDepth, "unavailable: expected an explicit consistent spawnDepth for every distinct native launch"),
		"subagent-fanout": measure(float64(direct), classified, "unavailable: expected an explicit consistent depth or parent relation for every distinct native launch"),
	}
}

func lookupJS(fields map[string]any, key string) jsValue {
	value, present := fields[key]
	return jsValue{value, present}
}

func (session *nativeInvocationSession) collectorConclusion(event *nativeInvocationEvent) bool {
	return event.provenance["component"] == "collector" && event.provenance["phase"] == "conclusion"
}

func nativeAgentSource(raw any) (map[string]any, bool) {
	source, ok := raw.(map[string]any)
	return source, ok && source["component"] == "agent" && source["phase"] == "agent"
}

// Compare the retained native source records to collector counts without assuming
// source indexes are dense or globally unique across attempt scopes.
func nativeInvocationInventoryMismatches(session *nativeInvocationSession, collections []*nativeInvocationEvent, paths map[string]struct{}) int {
	mismatches := 0
	for _, collection := range collections {
		sources, ok := collection.data["sources"].([]any)
		if !ok {
			mismatches++
			continue
		}
		expected := make(map[string]int64)
		var order []string
		for _, raw := range sources {
			source, ok := nativeAgentSource(raw)
			if !ok {
				continue
			}
			path, isString := source["path"].(string)
			events, hasEvents := source["events"]
			count, _ := jsNumber(events)
			if !isString || path == "" || !hasEvents || !jsSafeInteger(events) || count < 0 {
				mismatches++
				continue
			}
			if _, duplicate := expected[path]; duplicate {
				mismatches++
				continue
			}
			expected[path] = int64(count)
			order = append(order, path)
			paths["s"+path] = struct{}{}
		}
		actual := make(map[string]map[string]bool, len(expected))
		for _, path := range order {
			actual[path] = map[string]bool{}
		}
		for _, event := range session.events {
			_, isNativePath := paths[event.pathKey()]
			if !event.native() || !isNativePath {
				continue
			}
			path, isString := event.provenance["path"].(string)
			if _, ok := expected[path]; !isString || !ok {
				mismatches++
				continue
			}
			position := event.provenance["index"]
			number, _ := jsNumber(position)
			if !jsSafeInteger(position) || number < 0 {
				mismatches++
				continue
			}
			attempt, startup := lookupJS(event.provenance, "attemptId"), lookupJS(event.provenance, "startupAttemptId")
			attemptKey, startupKey := `""`, `""`
			if !attempt.nullish() {
				attemptKey = jsJSONKey(attempt.value)
			}
			if !startup.nullish() {
				startupKey = jsJSONKey(startup.value)
			}
			actual[path][attemptKey+","+startupKey+","+jsNumberToString(number)] = true
		}
		for _, path := range order {
			if int64(len(actual[path])) != expected[path] {
				mismatches++
			}
		}
	}
	return mismatches
}

func decodeNativeInvocationSession(payload json.RawMessage) (*nativeInvocationSession, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON")
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, errors.New("graders require an in-memory unified session event array")
	}
	session := &nativeInvocationSession{byType: make(map[string][]*nativeInvocationEvent)}
	for position, item := range items {
		object, _ := item.(map[string]any)
		eventType, isString := object["type"].(string)
		data, hasData := object["data"].(map[string]any)
		provenance, hasProvenance := object["provenance"].(map[string]any)
		if object == nil || !isString || !hasData || !hasProvenance {
			return nil, errors.New("graders require an in-memory unified session event array")
		}
		event := &nativeInvocationEvent{position: position, eventType: eventType, raw: object, data: data, provenance: provenance}
		session.events = append(session.events, event)
		session.byType[eventType] = append(session.byType[eventType], event)
	}
	return session, nil
}

func analyzeNativeInvocationEvidence(session *nativeInvocationSession) map[string]map[string]any {
	tools, children := indexNativeInvocations(session, false), indexNativeInvocations(session, true)
	nativePaths := make(map[string]struct{})
	for path := range tools.paths {
		nativePaths[path] = struct{}{}
	}
	for path := range children.paths {
		nativePaths[path] = struct{}{}
	}
	var collections []*nativeInvocationEvent
	for _, event := range session.byType["session.collection"] {
		if !session.collectorConclusion(event) {
			continue
		}
		collections = append(collections, event)
		sources, _ := event.data["sources"].([]any)
		for _, raw := range sources {
			if source, ok := nativeAgentSource(raw); ok {
				if path, isString := source["path"].(string); isString {
					nativePaths["s"+path] = struct{}{}
				}
			}
		}
	}
	warnings := 0
	for _, event := range session.byType["session.collection_warning"] {
		path, present := event.data["path"]
		_, hasNativePath := nativePaths[jsSetKey(path, present, "w"+strconv.Itoa(event.position))]
		if event.native() || (session.collectorConclusion(event) && hasNativePath) {
			warnings++
		}
	}
	warnings += nativeInvocationInventoryMismatches(session, collections, nativePaths)
	tools.diagnostics.captureWarnings, children.diagnostics.captureWarnings = warnings, warnings
	emptyReason := ""
	absent := slices.ContainsFunc(collections, func(event *nativeInvocationEvent) bool {
		components, _ := event.data["absentComponents"].([]any)
		return slices.Contains(components, any("agent"))
	})
	switch {
	case absent:
		emptyReason = "unavailable: native agent source not collected"
	case warnings != 0:
		emptyReason = "unavailable: incomplete native agent evidence"
	}
	childCoverage := nativeInvocationCoverage(children.diagnostics, emptyReason)
	childMessage, _ := childCoverage["message"].(string)
	results := map[string]map[string]any{
		"tool-result-coverage":    nativeInvocationCoverage(tools.diagnostics, emptyReason),
		"subagent-trace-coverage": childCoverage,
	}
	for id, result := range nativeInvocationTopologyResults(children, childMessage) {
		results[id], _ = result.(map[string]any)
	}
	return results
}

// gradeNativeInvocation returns the raw JavaScript grader value for one
// invocation-evidence grader. Errors are decoding or evaluation failures only.
func gradeNativeInvocation(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	if !slices.Contains(nativeInvocationGraderIDs, grader.ID) {
		return nil, fmt.Errorf("unsupported native invocation grader %q", grader.ID)
	}
	session, err := decodeNativeInvocationSession(payload)
	if err != nil {
		return nil, err
	}
	return analyzeNativeInvocationEvidence(session)[grader.ID], nil
}
