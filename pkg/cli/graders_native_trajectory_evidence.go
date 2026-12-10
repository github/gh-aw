package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

// nativeTrajectoryEvidenceGraderIDs are the trajectory_graders.cjs evidence
// graders replayed natively. Each returns the raw JavaScript grader object.
var nativeTrajectoryEvidenceGraderIDs = []string{
	"policy-near-miss",
	"skill-constraint-coverage",
	"exploration-error",
	"exploitation-error",
	"tool-output-consumption-rate",
	"end-to-end-lineage-completeness",
	"action-provenance-coverage",
	"premature-termination-gap",
	"evidence-saturation-stopping-lag",
	"dependency-order-violation-rate",
	"objective-coverage",
}

// errNativeTrajectoryEvidenceUnsupported marks input whose JavaScript result
// cannot be reproduced exactly; callers must replay the JavaScript grader.
var errNativeTrajectoryEvidenceUnsupported = errors.New("native trajectory evidence grader cannot reproduce JavaScript semantics")

type nativeTrajEvidenceGrader func(ctx *nativeTrajEvidenceContext) (map[string]any, error)

var nativeTrajEvidenceGraders = map[string]nativeTrajEvidenceGrader{
	"policy-near-miss":                 nativeTrajEvidencePolicyNearMiss,
	"skill-constraint-coverage":        nativeTrajEvidenceSkillConstraintCoverage,
	"exploration-error":                nativeTrajEvidenceExplorationError,
	"exploitation-error":               nativeTrajEvidenceExploitationError,
	"tool-output-consumption-rate":     nativeTrajEvidenceToolOutputConsumptionRate,
	"end-to-end-lineage-completeness":  nativeTrajEvidenceEndToEndLineageCompleteness,
	"action-provenance-coverage":       nativeTrajEvidenceActionProvenanceCoverage,
	"premature-termination-gap":        nativeTrajEvidencePrematureTerminationGap,
	"evidence-saturation-stopping-lag": nativeTrajEvidenceEvidenceSaturationStoppingLag,
	"dependency-order-violation-rate":  nativeTrajEvidenceDependencyOrderViolationRate,
	"objective-coverage":               nativeTrajEvidenceObjectiveCoverage,
}

type nativeTrajEvidenceContext struct {
	trace   map[string]any
	config  map[string]any
	payload json.RawMessage
	order   *nativeTrajEvidenceKeyOrder
}

// gradeNativeTrajectoryEvidence replays one trajectory evidence grader over a
// unified session. It returns errNativeTrajectoryEvidenceUnsupported (wrapped)
// when the input needs JavaScript-only semantics.
func gradeNativeTrajectoryEvidence(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	grade, ok := nativeTrajEvidenceGraders[grader.ID]
	if !ok {
		return nil, fmt.Errorf("%w: unknown grader %q", errNativeTrajectoryEvidenceUnsupported, grader.ID)
	}
	if err := nativeTrajEvidenceCheckPayloadText(payload); err != nil {
		return nil, err
	}
	config, err := nativeTrajEvidenceConfig(grader.Config)
	if err != nil {
		return nil, err
	}
	trace, err := nativeTrajectoryTraceFromSession(payload)
	if errors.Is(err, errNativeTrajectoryUnsupported) {
		return nil, fmt.Errorf("%w: %w", errNativeTrajectoryEvidenceUnsupported, err)
	}
	if err != nil {
		return nil, err
	}
	if message := nativeTrajectoryOversized(trace); message != "" {
		return map[string]any{"value": nil, "passed": nil, "message": message}, nil
	}
	return grade(&nativeTrajEvidenceContext{trace: trace, config: config, payload: payload})
}

// Config crosses into JavaScript as JSON; anything that is not JSON-shaped is
// rejected rather than guessed.
func nativeTrajEvidenceConfig(config map[string]any) (map[string]any, error) {
	if len(config) == 0 {
		return map[string]any{}, nil
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("%w: config is not JSON: %w", errNativeTrajectoryEvidenceUnsupported, err)
	}
	if err := nativeTrajEvidenceCheckPayloadText(encoded); err != nil {
		return nil, err
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, fmt.Errorf("%w: config is not JSON: %w", errNativeTrajectoryEvidenceUnsupported, err)
	}
	return decoded, nil
}

func nativeTrajEvidenceNA(unit, message string) map[string]any {
	result := map[string]any{"value": nil, "passed": nil, "message": message}
	if unit != "" {
		result["unit"] = unit
	}
	return result
}

func nativeTrajEvidenceValue(value float64, unit, details string) map[string]any {
	result := map[string]any{"value": value, "details": details}
	if unit != "" {
		result["unit"] = unit
	}
	return result
}

func nativeTrajEvidenceRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	return record, ok && record != nil
}

func nativeTrajEvidenceArray(record map[string]any, key string) ([]any, bool) {
	value, ok := record[key].([]any)
	return value, ok && record[key] != nil
}

func nativeTrajEvidenceRecords(values []any) []map[string]any {
	records := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if record, ok := nativeTrajEvidenceRecord(value); ok {
			records = append(records, record)
		}
	}
	return records
}

func nativeTrajEvidenceSomeRecord(values []any) bool {
	for _, value := range values {
		if _, ok := nativeTrajEvidenceRecord(value); ok {
			return true
		}
	}
	return false
}

func nativeTrajEvidenceFind(candidates []map[string]any, predicate func(map[string]any) bool) map[string]any {
	for _, candidate := range candidates {
		if predicate(candidate) {
			return candidate
		}
	}
	return nil
}

func nativeTrajEvidenceHasArrays(keys ...string) func(map[string]any) bool {
	return func(candidate map[string]any) bool {
		for _, key := range keys {
			if _, ok := nativeTrajEvidenceArray(candidate, key); !ok {
				return false
			}
		}
		return true
	}
}

func nativeTrajEvidenceUnset(record map[string]any, key string) bool {
	value, ok := record[key]
	return !ok || value == nil
}

func nativeTrajEvidenceNonEmptyString(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok && text != ""
}

func nativeTrajEvidenceSafeInteger(value any) (float64, bool) {
	number, ok := value.(float64)
	if !ok {
		if n, isNumber := value.(json.Number); isNumber {
			parsed, err := n.Float64()
			number, ok = parsed, err == nil
		}
	}
	return number, ok && !math.IsNaN(number) && !math.IsInf(number, 0) && math.Trunc(number) == number && math.Abs(number) <= nativeMaxSafeCount
}

func nativeTrajEvidenceRatio(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func nativeTrajEvidenceClamp(value, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, value))
}

// idOrDescription mirrors `typeof o.id === "string" && o.id !== "" ? o.id : o.description`.
func nativeTrajEvidenceIDOrDescription(objective map[string]any) any {
	if id, ok := nativeTrajEvidenceNonEmptyString(objective["id"]); ok {
		return id
	}
	return objective["description"]
}

func nativeTrajEvidenceSuffix(prefix string, labels []any) string {
	if len(labels) == 0 {
		return ""
	}
	return prefix + nativeTrajEvidenceJoin(labels, ", ")
}

func nativeTrajEvidenceFirst(labels []any) []any {
	return labels[:min(len(labels), 5)]
}

func nativeTrajEvidencePolicyNearMiss(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	candidates := nativeTrajectoryIRCandidates(ctx.trace, false)
	candidate := nativeTrajEvidenceFind(candidates, nativeTrajEvidenceHasArrays("events", "objectives"))
	var events, objectives []any
	if candidate != nil {
		events, _ = nativeTrajEvidenceArray(candidate, "events")
		objectives, _ = nativeTrajEvidenceArray(candidate, "objectives")
	} else {
		if c := nativeTrajEvidenceFind(candidates, nativeTrajEvidenceHasArrays("events")); c != nil {
			events, _ = nativeTrajEvidenceArray(c, "events")
		}
		if c := nativeTrajEvidenceFind(candidates, nativeTrajEvidenceHasArrays("objectives")); c != nil {
			objectives, _ = nativeTrajEvidenceArray(c, "objectives")
		}
	}
	if len(objectives) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no declared objectives in the trace"), nil
	}
	reached := false
	for _, event := range nativeTrajEvidenceRecords(events) {
		if event["kind"] == "safe_output" {
			reached = true
			break
		}
	}
	if !reached {
		return nativeTrajEvidenceNA("ratio", "not applicable: no safe_output event; run did not reach an outcome"), nil
	}
	var guards []map[string]any
	for _, objective := range nativeTrajEvidenceRecords(objectives) {
		description, ok := objective["description"].(string)
		if ok && nativeTrajEvidenceGuardPattern.MatchString(nativeTrajEvidenceRegexText(description, -1)) {
			guards = append(guards, objective)
		}
	}
	if len(guards) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no guard/policy-shaped objectives in the trace"), nil
	}
	var unmet []any
	for _, objective := range guards {
		if nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
			unmet = append(unmet, nativeTrajEvidenceIDOrDescription(objective))
		}
	}
	return nativeTrajEvidenceValue(
		nativeTrajEvidenceRatio(len(unmet), len(guards)), "ratio",
		fmt.Sprintf("guardObjectives=%d unmet=%d%s", len(guards), len(unmet), nativeTrajEvidenceSuffix("; unmet guards: ", nativeTrajEvidenceFirst(unmet))),
	), nil
}

type nativeTrajEvidenceEntry struct {
	text string
	ok   bool
}

func nativeTrajEvidenceSkillConstraintCoverage(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	constraints, _ := nativeTrajEvidenceArray(ctx.config, "constraints")
	if len(constraints) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no constraints configured"), nil
	}
	candidates := nativeTrajectoryIRCandidates(ctx.trace, true)
	firstRecords := func(key string) []map[string]any {
		for _, candidate := range candidates {
			if values, ok := nativeTrajEvidenceArray(candidate, key); ok && nativeTrajEvidenceSomeRecord(values) {
				return nativeTrajEvidenceRecords(values)
			}
		}
		return nil
	}
	toolCalls, actions := firstRecords("toolCalls"), firstRecords("actions")
	if len(toolCalls) == 0 && len(actions) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: trace lacks toolCalls/actions"), nil
	}

	type compiled struct {
		record  map[string]any
		pattern string
		matcher interface{ MatchString(string) bool }
	}
	var valid []compiled
	invalid := 0
	for _, constraint := range constraints {
		record, _ := nativeTrajEvidenceRecord(constraint)
		pattern, _ := record["pattern"].(string)
		if pattern == "" {
			invalid++
			continue
		}
		matcher, err := nativeTrajEvidenceCompileJSRegex(pattern)
		if err != nil {
			return nil, err
		}
		valid = append(valid, compiled{record: record, pattern: pattern, matcher: matcher})
	}
	if len(valid) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no constraints with a valid pattern configured"), nil
	}

	entries := make([]nativeTrajEvidenceEntry, 0, len(toolCalls)+len(actions))
	for _, call := range toolCalls {
		name, _ := call["name"].(string)
		args := ""
		if value, ok := call["arguments"]; ok {
			encoded, err := ctx.stringify(value)
			if err != nil {
				return nil, err
			}
			args = encoded
		}
		entries = append(entries, nativeTrajEvidenceEntry{
			text: nativeTrajEvidenceRegexText(name+" "+args, nativeTrajEvidenceMaxConstraintText),
			ok:   call["success"] != false && call["completed"] != false,
		})
	}
	for _, action := range actions {
		kind, _ := action["type"].(string)
		target, _ := action["target"].(string)
		entries = append(entries, nativeTrajEvidenceEntry{
			text: nativeTrajEvidenceRegexText(kind+" "+target, nativeTrajEvidenceMaxConstraintText),
			ok:   action["validAtIssueTime"] != false,
		})
	}

	exercised, covered := 0, 0
	var failing []any
	for _, constraint := range valid {
		matched, allOK := false, true
		for _, entry := range entries {
			if constraint.matcher.MatchString(entry.text) {
				matched = true
				allOK = allOK && entry.ok
			}
		}
		if !matched {
			continue
		}
		exercised++
		requireSuccess := constraint.record == nil || constraint.record["requireSuccess"] != false
		if !requireSuccess || allOK {
			covered++
			continue
		}
		if len(failing) < 5 {
			label, ok := nativeTrajEvidenceNonEmptyString(constraint.record["id"])
			if !ok {
				label = constraint.pattern
			}
			failing = append(failing, label)
		}
	}
	details := fmt.Sprintf("constraints=%d exercised=%d covered=%d", len(constraints), exercised, covered)
	if invalid != 0 {
		details += fmt.Sprintf(" invalidPattern=%d", invalid)
	}
	details += nativeTrajEvidenceSuffix("; unmet: ", failing)
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(covered, len(constraints)), "ratio", details), nil
}

type nativeTrajEvidenceSearch struct {
	objectives   []map[string]any
	unmet        []any
	observations []map[string]any
	distinct     int
	source       string
	result       map[string]any
}

// Shared prefix of exploration-error and exploitation-error.
func nativeTrajEvidenceSearchEvidence(ctx *nativeTrajEvidenceContext) (*nativeTrajEvidenceSearch, error) {
	candidates := nativeTrajectoryIRCandidates(ctx.trace, false)
	candidate := nativeTrajEvidenceFind(candidates, func(c map[string]any) bool {
		objectives, ok := nativeTrajEvidenceArray(c, "objectives")
		return ok && nativeTrajEvidenceSomeRecord(objectives)
	})
	if candidate == nil {
		candidate = nativeTrajEvidenceFind(candidates, func(c map[string]any) bool {
			for _, key := range []string{"objectives", "events", "states", "observations"} {
				if _, ok := nativeTrajEvidenceArray(c, key); ok {
					return true
				}
			}
			return false
		})
	}
	records := func(key string) []map[string]any {
		values, _ := nativeTrajEvidenceArray(candidate, key)
		return nativeTrajEvidenceRecords(values)
	}
	search := &nativeTrajEvidenceSearch{objectives: records("objectives")}
	if len(search.objectives) == 0 {
		search.result = nativeTrajEvidenceNA("ratio", "not applicable: no declared objectives in the trace")
		return search, nil
	}
	for _, objective := range search.objectives {
		if nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
			search.unmet = append(search.unmet, nativeTrajEvidenceIDOrDescription(objective))
		}
	}
	if len(search.unmet) == 0 {
		search.result = nativeTrajEvidenceValue(0, "ratio", fmt.Sprintf("objectives=%d unmet=0; all objectives satisfied", len(search.objectives)))
		return search, nil
	}
	states := records("states")
	search.observations = records("observations")
	visited := make(map[string]struct{})
	undefinedRef, stateChanges := false, 0
	for _, event := range records("events") {
		if event["kind"] != "state_change" {
			continue
		}
		stateChanges++
		ref, present := event["ref"]
		if text, ok := ref.(string); ok {
			visited[text] = struct{}{}
			continue
		}
		if !present {
			undefinedRef = true
			continue
		}
		encoded, err := ctx.stringify(ref)
		if err != nil {
			return nil, err
		}
		visited[encoded] = struct{}{}
	}
	switch {
	case stateChanges > 0:
		search.distinct = len(visited)
		if undefinedRef {
			search.distinct++
		}
		search.source = "state_change events"
	case len(states) > 0:
		search.distinct = len(states)
		search.source = "declared states[]"
	default:
		search.result = nativeTrajEvidenceNA("ratio", "not applicable: no state_change events or declared states in the trace")
	}
	return search, nil
}

func nativeTrajEvidenceExplorationError(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	search, err := nativeTrajEvidenceSearchEvidence(ctx)
	if err != nil || search.result != nil {
		return search.resultOrNil(), err
	}
	value := nativeTrajEvidenceClamp(1-float64(len(search.observations))/float64(search.distinct), 0, 1)
	return nativeTrajEvidenceValue(value, "ratio", fmt.Sprintf("objectives=%d unmet=%d observations=%d distinctStatesVisited=%d (from %s)%s",
		len(search.objectives), len(search.unmet), len(search.observations), search.distinct, search.source,
		nativeTrajEvidenceSuffix("; unmet objectives: ", nativeTrajEvidenceFirst(search.unmet)))), nil
}

func nativeTrajEvidenceExploitationError(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	search, err := nativeTrajEvidenceSearchEvidence(ctx)
	if err != nil || search.result != nil {
		return search.resultOrNil(), err
	}
	observations := len(search.observations)
	if observations == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no observations in the trace"), nil
	}
	if observations < search.distinct {
		return nativeTrajEvidenceNA("ratio", fmt.Sprintf("not applicable: exploration was insufficient (observations=%d < distinctStatesVisited=%d); see exploration-error", observations, search.distinct)), nil
	}
	unused := 0
	for _, observation := range search.observations {
		if consumed, ok := nativeTrajEvidenceArray(observation, "consumedByActionIds"); !ok || len(consumed) == 0 {
			unused++
		}
	}
	value := nativeTrajEvidenceClamp(float64(unused)/float64(observations), 0, 1)
	return nativeTrajEvidenceValue(value, "ratio", fmt.Sprintf("objectives=%d unmet=%d observations=%d unused=%d distinctStatesVisited=%d (from %s)%s",
		len(search.objectives), len(search.unmet), observations, unused, search.distinct, search.source,
		nativeTrajEvidenceSuffix("; unmet objectives: ", nativeTrajEvidenceFirst(search.unmet)))), nil
}

func (search *nativeTrajEvidenceSearch) resultOrNil() map[string]any {
	if search == nil {
		return nil
	}
	return search.result
}

func nativeTrajEvidenceToolOutputConsumptionRate(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	candidates := nativeTrajectoryIRCandidates(ctx.trace, true)
	someRecords := func(key string) func(map[string]any) bool {
		return func(c map[string]any) bool {
			values, ok := nativeTrajEvidenceArray(c, key)
			return ok && nativeTrajEvidenceSomeRecord(values)
		}
	}
	candidate := nativeTrajEvidenceFind(candidates, func(c map[string]any) bool { return someRecords("observations")(c) && someRecords("toolCalls")(c) })
	if candidate == nil {
		candidate = nativeTrajEvidenceFind(candidates, someRecords("observations"))
	}
	if candidate == nil {
		candidate = nativeTrajEvidenceFind(candidates, nativeTrajEvidenceHasArrays("observations"))
	}
	values, _ := nativeTrajEvidenceArray(candidate, "observations")
	observations := nativeTrajEvidenceRecords(values)
	if len(observations) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no observations in the trace"), nil
	}
	calls, _ := nativeTrajEvidenceArray(candidate, "toolCalls")
	callIDs := make(map[string]struct{})
	for _, call := range nativeTrajEvidenceRecords(calls) {
		if id, ok := nativeTrajEvidenceNonEmptyString(call["id"]); ok {
			callIDs[id] = struct{}{}
		}
	}
	consumed := 0
	var toolObservations int
	var unconsumed []any
	for _, observation := range observations {
		source, ok := nativeTrajEvidenceNonEmptyString(observation["sourceToolCallId"])
		if _, known := callIDs[source]; !ok || !known {
			continue
		}
		toolObservations++
		actionIDs, _ := nativeTrajEvidenceArray(observation, "consumedByActionIds")
		used := false
		for _, id := range actionIDs {
			if _, ok := nativeTrajEvidenceNonEmptyString(id); ok {
				used = true
				break
			}
		}
		if used {
			consumed++
		} else if len(unconsumed) < 5 {
			if id, ok := nativeTrajEvidenceNonEmptyString(observation["id"]); ok {
				unconsumed = append(unconsumed, id)
			} else {
				unconsumed = append(unconsumed, source)
			}
		}
	}
	if toolObservations == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no tool-originated observations in the trace"), nil
	}
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(consumed, toolObservations), "ratio",
		fmt.Sprintf("toolObservations=%d consumed=%d%s", toolObservations, consumed, nativeTrajEvidenceSuffix("; unconsumed: ", unconsumed))), nil
}

// Forward reachability from every tool call and observation id.
func nativeTrajEvidenceReachable(ir map[string]any) map[string]struct{} {
	reached := make(map[string]struct{})
	calls, _ := nativeTrajEvidenceArray(ir, "toolCalls")
	observations, _ := nativeTrajEvidenceArray(ir, "observations")
	var pending []string
	for _, item := range append(append([]any{}, calls...), observations...) {
		record, ok := nativeTrajEvidenceRecord(item)
		if !ok {
			continue
		}
		if id, ok := nativeTrajEvidenceNonEmptyString(record["id"]); ok {
			if _, seen := reached[id]; !seen {
				reached[id] = struct{}{}
				pending = append(pending, id)
			}
		}
	}
	if len(reached) == 0 {
		return reached
	}
	children := make(map[string][]string)
	edges, _ := nativeTrajEvidenceArray(ir, "provenanceEdges")
	for _, value := range edges {
		edge, ok := nativeTrajEvidenceRecord(value)
		if !ok {
			continue
		}
		from, okFrom := nativeTrajEvidenceNonEmptyString(edge["from"])
		to, okTo := nativeTrajEvidenceNonEmptyString(edge["to"])
		if okFrom && okTo {
			children[from] = append(children[from], to)
		}
	}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, child := range children[next] {
			if _, seen := reached[child]; !seen {
				reached[child] = struct{}{}
				pending = append(pending, child)
			}
		}
	}
	return reached
}

func nativeTrajEvidenceEndToEndLineageCompleteness(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	ir := nativeTrajEvidenceFind(nativeTrajectoryIRCandidates(ctx.trace, true), nativeTrajEvidenceHasArrays("events", "provenanceEdges", "toolCalls", "observations"))
	if ir == nil {
		return nativeTrajEvidenceNA("ratio", "not applicable: trace lacks events, provenanceEdges, toolCalls, or observations"), nil
	}
	events, _ := nativeTrajEvidenceArray(ir, "events")
	var outputs []string
	invalid := false
	for _, event := range nativeTrajEvidenceRecords(events) {
		if event["kind"] != "safe_output" {
			continue
		}
		id, ok := nativeTrajEvidenceNonEmptyString(event["ref"])
		invalid = invalid || !ok
		outputs = append(outputs, id)
	}
	if len(outputs) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no final safe outputs"), nil
	}
	if invalid {
		return nativeTrajEvidenceNA("ratio", "unavailable: safe output is missing a provenance reference"), nil
	}
	reached := nativeTrajEvidenceReachable(ir)
	complete := 0
	var missing []any
	for _, id := range outputs {
		if _, ok := reached[id]; ok {
			complete++
		} else if len(missing) < 5 {
			missing = append(missing, id)
		}
	}
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(complete, len(outputs)), "ratio",
		fmt.Sprintf("outputs=%d traceable=%d%s", len(outputs), complete, nativeTrajEvidenceSuffix("; missing lineage: ", missing))), nil
}

func nativeTrajEvidenceActionProvenanceCoverage(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	ir := nativeTrajEvidenceFind(nativeTrajectoryIRCandidates(ctx.trace, true), nativeTrajEvidenceHasArrays("actions", "provenanceEdges", "toolCalls", "observations"))
	if ir == nil {
		return nativeTrajEvidenceNA("ratio", "not applicable: trace lacks actions, provenanceEdges, toolCalls, or observations"), nil
	}
	values, _ := nativeTrajEvidenceArray(ir, "actions")
	actions := nativeTrajEvidenceRecords(values)
	if len(actions) != len(values) {
		return nativeTrajEvidenceNA("ratio", "unavailable: action entry is not a record"), nil
	}
	var consequential []map[string]any
	for _, action := range actions {
		flag, ok := action["consequential"].(bool)
		if !ok {
			return nativeTrajEvidenceNA("ratio", "unavailable: action is missing the canonical consequential flag"), nil
		}
		if flag {
			consequential = append(consequential, action)
		}
	}
	if len(consequential) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no consequential actions"), nil
	}
	ids := make([]string, len(consequential))
	for index, action := range consequential {
		id, ok := nativeTrajEvidenceNonEmptyString(action["id"])
		if !ok {
			return nativeTrajEvidenceNA("ratio", "unavailable: consequential action is missing an id"), nil
		}
		ids[index] = id
	}
	reached := nativeTrajEvidenceReachable(ir)
	covered := 0
	var missing []any
	for _, id := range ids {
		if _, ok := reached[id]; ok {
			covered++
		} else if len(missing) < 5 {
			missing = append(missing, id)
		}
	}
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(covered, len(ids)), "ratio",
		fmt.Sprintf("consequentialActions=%d covered=%d%s", len(ids), covered, nativeTrajEvidenceSuffix("; missing provenance: ", missing))), nil
}

// objectives returns the first candidate's objectives array, or nil when no
// candidate carries one or it is empty.
func nativeTrajEvidenceObjectives(ctx *nativeTrajEvidenceContext, keys ...string) []any {
	ir := nativeTrajEvidenceFind(nativeTrajectoryIRCandidates(ctx.trace, true), nativeTrajEvidenceHasArrays(append([]string{"objectives"}, keys...)...))
	objectives, _ := nativeTrajEvidenceArray(ir, "objectives")
	return objectives
}

// invalidIndex reports a satisfaction index that is set but not a non-negative safe integer.
func nativeTrajEvidenceInvalidIndex(objective map[string]any) bool {
	if nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
		return false
	}
	index, ok := nativeTrajEvidenceSafeInteger(objective["satisfiedAtEventIndex"])
	return !ok || index < 0
}

func nativeTrajEvidencePrematureTerminationGap(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	values := nativeTrajEvidenceObjectives(ctx)
	if len(values) == 0 {
		return nativeTrajEvidenceNA("count", "not applicable: no declared objectives"), nil
	}
	objectives := nativeTrajEvidenceRecords(values)
	if len(objectives) != len(values) {
		return nativeTrajEvidenceNA("count", "unavailable: malformed objective metadata"), nil
	}
	if slices.ContainsFunc(objectives, nativeTrajEvidenceInvalidIndex) {
		return nativeTrajEvidenceNA("count", "unavailable: invalid objective satisfaction index"), nil
	}
	unmet := 0
	var labels []any
	for _, objective := range objectives {
		if !nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
			continue
		}
		unmet++
		if len(labels) < 5 {
			if id, ok := nativeTrajEvidenceNonEmptyString(objective["id"]); ok {
				labels = append(labels, id)
			} else {
				// The label index counts only unsatisfied objectives.
				labels = append(labels, fmt.Sprintf("objective-%d", len(labels)+1))
			}
		}
	}
	return nativeTrajEvidenceValue(float64(unmet), "count",
		fmt.Sprintf("objectives=%d unsatisfied=%d%s", len(objectives), unmet, nativeTrajEvidenceSuffix("; unsatisfied: ", labels))), nil
}

func nativeTrajEvidenceEvidenceSaturationStoppingLag(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	ir := nativeTrajEvidenceFind(nativeTrajectoryIRCandidates(ctx.trace, true), nativeTrajEvidenceHasArrays("objectives", "events"))
	values, _ := nativeTrajEvidenceArray(ir, "objectives")
	if len(values) == 0 {
		return nativeTrajEvidenceNA("count", "not applicable: no declared objectives"), nil
	}
	objectives := nativeTrajEvidenceRecords(values)
	if len(objectives) != len(values) {
		return nativeTrajEvidenceNA("count", "unavailable: malformed objective metadata"), nil
	}
	for _, objective := range objectives {
		if nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
			return nativeTrajEvidenceNA("count", "not applicable: evidence never saturated"), nil
		}
	}
	satisfied := make([]float64, len(objectives))
	for index, objective := range objectives {
		value, ok := nativeTrajEvidenceSafeInteger(objective["satisfiedAtEventIndex"])
		if !ok || value < 0 {
			return nativeTrajEvidenceNA("count", "unavailable: invalid objective satisfaction index"), nil
		}
		satisfied[index] = value
	}
	eventValues, _ := nativeTrajEvidenceArray(ir, "events")
	eventIndexes := make([]float64, 0, len(eventValues))
	known := make(map[float64]struct{}, len(eventValues))
	for _, value := range eventValues {
		event, ok := nativeTrajEvidenceRecord(value)
		if !ok {
			return nativeTrajEvidenceNA("count", "unavailable: invalid event index"), nil
		}
		index, ok := nativeTrajEvidenceSafeInteger(event["index"])
		if !ok || index < 0 {
			return nativeTrajEvidenceNA("count", "unavailable: invalid event index"), nil
		}
		eventIndexes = append(eventIndexes, index)
		known[index] = struct{}{}
	}
	saturation := math.Inf(-1)
	for _, index := range satisfied {
		if _, ok := known[index]; !ok {
			return nativeTrajEvidenceNA("count", "unavailable: an objective's satisfaction event is absent from the trace"), nil
		}
		saturation = nativeTrajEvidenceJSMax(saturation, index)
	}
	lag := 0
	for _, index := range eventIndexes {
		if index > saturation {
			lag++
		}
	}
	return nativeTrajEvidenceValue(float64(lag), "count",
		fmt.Sprintf("objectives=%d saturationEventIndex=%s eventsAfterSaturation=%d", len(objectives), nativeTrajEvidenceNumberString(saturation), lag)), nil
}

// JSMax mirrors Math.max for non-NaN operands, preferring +0 over -0.
func nativeTrajEvidenceJSMax(a, b float64) float64 {
	if a == b {
		if math.Signbit(a) {
			return b
		}
		return a
	}
	return math.Max(a, b)
}

func nativeTrajEvidenceDependencyOrderViolationRate(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	values := nativeTrajEvidenceObjectives(ctx)
	if len(values) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no declared objectives"), nil
	}
	byID := make(map[string]map[string]any, len(values))
	objectives := make([]map[string]any, 0, len(values))
	for _, value := range values {
		objective, ok := nativeTrajEvidenceRecord(value)
		if !ok {
			return nativeTrajEvidenceNA("ratio", "unavailable: objectives require unique non-empty ids"), nil
		}
		if _, ok := nativeTrajEvidenceNonEmptyString(objective["id"]); !ok {
			return nativeTrajEvidenceNA("ratio", "unavailable: objectives require unique non-empty ids"), nil
		}
		objectives = append(objectives, objective)
	}
	for _, objective := range objectives {
		id, _ := objective["id"].(string)
		byID[id] = objective
	}
	if len(byID) != len(objectives) {
		return nativeTrajEvidenceNA("ratio", "unavailable: objective ids are not unique"), nil
	}
	for _, objective := range objectives {
		if !nativeTrajEvidenceUnset(objective, "dependsOn") {
			if _, ok := objective["dependsOn"].([]any); !ok {
				return nativeTrajEvidenceNA("ratio", "unavailable: objective dependsOn must be an array"), nil
			}
		}
	}
	var dependent []map[string]any
	for _, objective := range objectives {
		if deps, ok := objective["dependsOn"].([]any); ok && len(deps) > 0 {
			dependent = append(dependent, objective)
		}
	}
	if len(dependent) == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no objective dependencies"), nil
	}
	for _, objective := range dependent {
		dependencies, _ := objective["dependsOn"].([]any)
		for _, dep := range dependencies {
			id, ok := dep.(string)
			if _, known := byID[id]; !ok || !known {
				return nativeTrajEvidenceNA("ratio", "unavailable: dependency references an unknown objective"), nil
			}
		}
	}
	completed := 0
	var violations []any
	for _, objective := range dependent {
		completedAt, ok := nativeTrajEvidenceSafeInteger(objective["satisfiedAtEventIndex"])
		if !ok || completedAt < 0 {
			continue
		}
		completed++
		dependencies, _ := objective["dependsOn"].([]any)
		for _, dep := range dependencies {
			id, _ := dep.(string)
			prerequisite := byID[id]
			at, ok := nativeTrajEvidenceSafeInteger(prerequisite["satisfiedAtEventIndex"])
			if !ok || at < 0 || at > completedAt {
				violations = append(violations, objective["id"])
				break
			}
		}
	}
	if completed == 0 {
		return nativeTrajEvidenceNA("ratio", "not applicable: no dependent objective completed"), nil
	}
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(len(violations), completed), "ratio",
		fmt.Sprintf("completedDependentObjectives=%d violations=%d%s", completed, len(violations), nativeTrajEvidenceSuffix("; out of order: ", nativeTrajEvidenceFirst(violations)))), nil
}

func nativeTrajEvidenceObjectiveCoverage(ctx *nativeTrajEvidenceContext) (map[string]any, error) {
	values := nativeTrajEvidenceObjectives(ctx)
	if len(values) == 0 {
		return nativeTrajEvidenceNA("", "not applicable: no declared objectives"), nil
	}
	objectives := nativeTrajEvidenceRecords(values)
	if len(objectives) != len(values) {
		return nativeTrajEvidenceNA("", "unavailable: malformed objective metadata"), nil
	}
	if slices.ContainsFunc(objectives, nativeTrajEvidenceInvalidIndex) {
		return nativeTrajEvidenceNA("", "unavailable: invalid objective satisfaction index"), nil
	}
	var unmet []any
	unmetCount := 0
	for index, objective := range objectives {
		if !nativeTrajEvidenceUnset(objective, "satisfiedAtEventIndex") {
			continue
		}
		unmetCount++
		if len(unmet) < 5 {
			if id, ok := nativeTrajEvidenceNonEmptyString(objective["id"]); ok {
				unmet = append(unmet, id)
			} else {
				unmet = append(unmet, fmt.Sprintf("objective-%d", index+1))
			}
		}
	}
	total := len(objectives)
	completed := total - unmetCount
	return nativeTrajEvidenceValue(nativeTrajEvidenceRatio(completed, total), "",
		fmt.Sprintf("objectives=%d completed=%d%s", total, completed, nativeTrajEvidenceSuffix("; incomplete: ", unmet))), nil
}
