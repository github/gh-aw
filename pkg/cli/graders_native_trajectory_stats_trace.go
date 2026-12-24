package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Port of the trajectory projection that grader_session.cjs exposes as
// lookups.trace, restricted to the fields trajectory graders read, plus the
// irCandidates and withTrajectoryLimits helpers from trajectory_graders.cjs.

const nativeMaxTrajectoryItems = 5000

// errNativeTrajectoryUnsupported marks inputs whose JavaScript semantics this
// port cannot reproduce exactly; callers should replay them in JavaScript.
var errNativeTrajectoryUnsupported = errors.New("trajectory input requires the JavaScript grader runtime")

var nativeTrajectoryIRCollectionKeys = []string{"events", "states", "actions", "toolCalls", "observations", "resources", "provenanceEdges", "objectives", "outputs"}

// Go strings cannot represent unpaired UTF-16 surrogates that JSON.parse keeps.
var nativeTrajStatsSurrogateEscape = regexp.MustCompile(`(?i)\\u[d][89a-f][0-9a-f]{2}`)

var nativeTrajStatsStartupPattern = regexp.MustCompile(`^(startup:[1-9][0-9]*):harness:`)

// nativeTrajectoryTraceFromSession builds {toolCalls, trajectoryIR} exactly as
// createSessionLookups does. Decoded values follow JSON.parse: numbers are
// float64 (overflow becomes ±Inf), objects map[string]any, arrays []any, null nil.
// An absent key and a key holding null are kept distinct.
func nativeTrajectoryTraceFromSession(payload json.RawMessage) (map[string]any, error) {
	if nativeTrajStatsSurrogateEscape.Match(payload) {
		return nil, fmt.Errorf("%w: unicode surrogate escapes", errNativeTrajectoryUnsupported)
	}
	decoded, err := nativeTrajStatsDecode(payload)
	if err != nil {
		return nil, err
	}
	raw, ok := decoded.([]any)
	if !ok {
		return nil, errors.New("ERR_GRADER_SESSION_INVALID: graders require an in-memory unified session event array")
	}
	session := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		event, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("ERR_GRADER_SESSION_INVALID: graders require an in-memory unified session event array")
		}
		if _, ok := event["type"].(string); !ok {
			return nil, errors.New("ERR_GRADER_SESSION_INVALID: graders require an in-memory unified session event array")
		}
		if _, ok := event["data"].(map[string]any); !ok {
			return nil, errors.New("ERR_GRADER_SESSION_INVALID: graders require an in-memory unified session event array")
		}
		if _, ok := event["provenance"].(map[string]any); !ok {
			return nil, errors.New("ERR_GRADER_SESSION_INVALID: graders require an in-memory unified session event array")
		}
	}
	for _, item := range raw {
		event, _ := item.(map[string]any)
		if nativeTrajStatsIsCollectorCheckpoint(event) {
			continue
		}
		if nativeTrajStatsIsLegacyAgyCheckpoint(event) {
			migrated := make(map[string]any, len(event))
			maps.Copy(migrated, event)
			migrated["type"] = "agy.checkpoint"
			event = migrated
		}
		session = append(session, event)
	}

	toolCalls := nativeTrajStatsToolCalls(session)
	calls := make([]any, len(toolCalls))
	for index, call := range toolCalls {
		calls[index] = call.fields
	}

	var trajectory map[string]any
	var agentEvents []any
	for index, event := range session {
		provenance, _ := event["provenance"].(map[string]any)
		if provenance["phase"] != "agent" {
			continue
		}
		if event["type"] == "trajectory.ir" {
			trajectory, _ = event["data"].(map[string]any)
		}
		if provenance["component"] == "agent" {
			agentEvents = append(agentEvents, map[string]any{"index": float64(index), "kind": event["type"]})
		}
	}
	if agentEvents == nil {
		agentEvents = []any{}
	}
	ir := map[string]any{"events": agentEvents}
	maps.Copy(ir, trajectory)
	if value, ok := trajectory["toolCalls"]; ok && value != nil {
		ir["toolCalls"] = value
	} else {
		ir["toolCalls"] = calls
	}
	if err := nativeTrajStatsCheckReferenceOrder(ir); err != nil {
		return nil, err
	}
	return map[string]any{"toolCalls": calls, "trajectoryIR": ir}, nil
}

// Object.entries order is lost in Go maps; only ambiguous when several
// reference arrays are oversized and no earlier collection already is.
func nativeTrajStatsCheckReferenceOrder(ir map[string]any) error {
	for _, key := range nativeTrajectoryIRCollectionKeys {
		if values, ok := ir[key].([]any); ok && len(values) > nativeMaxTrajectoryItems {
			return nil
		}
	}
	reference, ok := ir["reference"].(map[string]any)
	if !ok {
		return nil
	}
	oversized := 0
	for _, value := range reference {
		if values, ok := value.([]any); ok && len(values) > nativeMaxTrajectoryItems {
			oversized++
		}
	}
	if oversized > 1 {
		return fmt.Errorf("%w: several oversized reference collections", errNativeTrajectoryUnsupported)
	}
	return nil
}

// nativeTrajectoryIRCandidates ports irCandidates.
func nativeTrajectoryIRCandidates(trace map[string]any, includeTrace bool) []map[string]any {
	if trace == nil {
		return nil
	}
	agentOutput, _ := trace["agentOutput"].(map[string]any)
	values := []any{trace["trajectoryIR"], trace["trajectoryIr"], trace["ir"]}
	if agentOutput != nil {
		values = append(values, agentOutput["trajectoryIR"], agentOutput["trajectoryIr"], agentOutput["trajectory"], agentOutput)
	}
	var candidates []map[string]any
	if includeTrace {
		candidates = append(candidates, trace)
	}
	for _, value := range values {
		if record, ok := value.(map[string]any); ok {
			candidates = append(candidates, record)
		}
	}
	return candidates
}

// nativeTrajectoryOversized ports findOversizedTrajectoryCollection and returns
// the withTrajectoryLimits message, or "" when every collection is in bounds.
func nativeTrajectoryOversized(trace map[string]any) string {
	key := nativeTrajStatsOversizedKey(trace)
	if key == "" {
		return ""
	}
	return fmt.Sprintf("unavailable: %s exceeds %d items", key, nativeMaxTrajectoryItems)
}

func nativeTrajStatsOversizedKey(trace map[string]any) string {
	if trace == nil {
		return ""
	}
	tracePointer := reflect.ValueOf(trace).Pointer()
	oversized := func(value any) bool {
		values, ok := value.([]any)
		return ok && len(values) > nativeMaxTrajectoryItems
	}
	for _, candidate := range nativeTrajectoryIRCandidates(trace, true) {
		isTrace := reflect.ValueOf(candidate).Pointer() == tracePointer
		for _, key := range nativeTrajectoryIRCollectionKeys {
			if isTrace && key == "toolCalls" {
				continue
			}
			if oversized(candidate[key]) {
				return key
			}
		}
		reference, ok := candidate["reference"].(map[string]any)
		if !ok {
			continue
		}
		keys := nativeTrajStatsObjectKeys(reference)
		for _, key := range keys {
			if oversized(reference[key]) {
				return "reference." + key
			}
		}
		if patch, ok := reference["patch"].(map[string]any); ok && oversized(patch["files"]) {
			return "reference.patch.files"
		}
	}
	return ""
}

// nativeTrajStatsObjectKeys orders keys as JavaScript does for array-index
// keys; other keys fall back to lexical order because insertion order is lost.
func nativeTrajStatsObjectKeys(record map[string]any) []string {
	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	index := func(key string) (uint64, bool) {
		if key == "" || (len(key) > 1 && key[0] == '0') {
			return 0, false
		}
		value, err := strconv.ParseUint(key, 10, 32)
		return value, err == nil && value < math.MaxUint32
	}
	slices.SortFunc(keys, func(a, b string) int {
		ai, aok := index(a)
		bi, bok := index(b)
		switch {
		case aok && bok:
			return cmp.Compare(ai, bi)
		case aok:
			return -1
		case bok:
			return 1
		}
		return strings.Compare(a, b)
	})
	return keys
}

func nativeTrajStatsIsCollectorCheckpoint(event map[string]any) bool {
	provenance, _ := event["provenance"].(map[string]any)
	return event["type"] == "session.checkpoint" && provenance["component"] == "collector" &&
		provenance["phase"] == "conclusion" && provenance["path"] == "usage/aw_session.jsonl"
}

func nativeTrajStatsIsLegacyAgyCheckpoint(event map[string]any) bool {
	provenance, _ := event["provenance"].(map[string]any)
	data, _ := event["data"].(map[string]any)
	return event["type"] == "session.checkpoint" && provenance["component"] == "agent" &&
		provenance["phase"] == "agent" && provenance["path"] == "agent-stdio.log" &&
		(len(data) == 0 || data["step_type"] == "checkpoint")
}

// nativeTrajStatsDecode parses JSON like JSON.parse.
func nativeTrajStatsDecode(payload []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("cannot decode unified session: %w", err)
	}
	if _, err := decoder.Token(); err == nil {
		return nil, errors.New("cannot decode unified session: trailing data")
	}
	return nativeTrajStatsNumbers(value), nil
}

func nativeTrajStatsNumbers(value any) any {
	switch typed := value.(type) {
	case json.Number:
		number, err := strconv.ParseFloat(string(typed), 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return math.NaN()
		}
		return number
	case []any:
		for index, item := range typed {
			typed[index] = nativeTrajStatsNumbers(item)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = nativeTrajStatsNumbers(item)
		}
		return typed
	}
	return value
}

// nativeTrajStatsUndefined stands in for JavaScript undefined in scope arrays.
type nativeTrajStatsUndefined struct{}

// nativeTrajStatsStringify mirrors JSON.stringify for equality-only map keys.
// Object keys are sorted, so objects that differ only in key order collide.
func nativeTrajStatsStringify(value any) string {
	var builder strings.Builder
	var write func(value any, inArray bool)
	write = func(value any, inArray bool) {
		switch typed := value.(type) {
		case nil, nativeTrajStatsUndefined:
			if _, undefined := value.(nativeTrajStatsUndefined); undefined && !inArray {
				builder.WriteString("undefined")
				return
			}
			builder.WriteString("null")
		case bool:
			builder.WriteString(strconv.FormatBool(typed))
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) {
				builder.WriteString("null")
			} else {
				builder.WriteString(nativeTrajStatsNumberString(typed))
			}
		case string:
			if encoded, err := json.Marshal(typed); err == nil {
				builder.Write(encoded)
			}
		case []any:
			builder.WriteByte('[')
			for index, item := range typed {
				if index > 0 {
					builder.WriteByte(',')
				}
				write(item, true)
			}
			builder.WriteByte(']')
		case map[string]any:
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			builder.WriteByte('{')
			for index, key := range keys {
				if index > 0 {
					builder.WriteByte(',')
				}
				if encoded, err := json.Marshal(key); err == nil {
					builder.Write(encoded)
				}
				builder.WriteByte(':')
				write(typed[key], false)
			}
			builder.WriteByte('}')
		default:
			fmt.Fprint(&builder, typed)
		}
	}
	write(value, false)
	return builder.String()
}

// nativeTrajStatsNumberString mirrors Number.prototype.toString().
func nativeTrajStatsNumberString(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	case value == 0:
		return "0"
	}
	abs := math.Abs(value)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	text := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(text, "e")
	sign := exponent[0]
	exponent = strings.TrimLeft(exponent[1:], "0")
	return mantissa + "e" + string(sign) + exponent
}

// nativeTrajStatsString mirrors String(value).
func nativeTrajStatsString(value any, present bool) string {
	if !present {
		return "undefined"
	}
	switch typed := value.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return nativeTrajStatsNumberString(typed)
	case string:
		return typed
	case []any:
		parts := make([]string, len(typed))
		for index, item := range typed {
			if item != nil {
				parts[index] = nativeTrajStatsString(item, true)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

var nativeTrajStatsDecimalPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// nativeTrajStatsNumber mirrors Number(value) for decoded JSON values; present=false is undefined.
func nativeTrajStatsNumber(value any, present bool) float64 {
	if !present {
		return math.NaN()
	}
	switch typed := value.(type) {
	case nil:
		return 0
	case bool:
		if typed {
			return 1
		}
		return 0
	case float64:
		return typed
	case string:
		return nativeTrajStatsStringToNumber(typed)
	case []any:
		return nativeTrajStatsStringToNumber(nativeTrajStatsString(typed, true))
	}
	return math.NaN()
}

func nativeTrajStatsStringToNumber(text string) float64 {
	text = strings.TrimFunc(text, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
			return true
		}
		return r >= '\u2000' && r <= '\u200a'
	})
	switch text {
	case "":
		return 0
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			integer, ok := new(big.Int).SetString(text[2:], base)
			if !ok || strings.ContainsAny(text[2:], "+-_") {
				return math.NaN()
			}
			number, _ := new(big.Float).SetInt(integer).Float64()
			return number
		}
	}
	if !nativeTrajStatsDecimalPattern.MatchString(text) {
		return math.NaN()
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return math.NaN()
	}
	return number
}

// nativeTrajStatsMapKey mirrors Map SameValueZero identity for decoded values.
var nativeTrajStatsObjectIdentity atomic.Uint64

type nativeTrajStatsMapKey struct {
	kind   byte
	value  string
	object uintptr
}

func nativeTrajStatsKey(value any) nativeTrajStatsMapKey {
	switch typed := value.(type) {
	case nil:
		return nativeTrajStatsMapKey{kind: 'z'}
	case nativeTrajStatsUndefined:
		return nativeTrajStatsMapKey{kind: 'u'}
	case bool:
		return nativeTrajStatsMapKey{kind: 'b', value: strconv.FormatBool(typed)}
	case float64:
		if math.IsNaN(typed) {
			return nativeTrajStatsMapKey{kind: 'n', value: "NaN"}
		}
		return nativeTrajStatsMapKey{kind: 'n', value: nativeTrajStatsNumberString(typed)}
	case string:
		return nativeTrajStatsMapKey{kind: 's', value: typed}
	}
	// Decoded objects come from distinct events, so lookups never match them.
	return nativeTrajStatsMapKey{kind: 'o', object: uintptr(nativeTrajStatsObjectIdentity.Add(1))}
}

// nativeTrajStatsStrictEqual mirrors === for values from distinct events, so
// objects and arrays are never identical.
func nativeTrajStatsStrictEqual(a, b any) bool {
	switch a.(type) {
	case nil, bool, float64, string:
		return a == b
	case nativeTrajStatsUndefined:
		return isNativeTrajStatsUndefined(b)
	}
	return false
}

func nativeTrajStatsField(record map[string]any, key string) any {
	if value, ok := record[key]; ok {
		return value
	}
	return nativeTrajStatsUndefined{}
}

func nativeTrajStatsNullish(value any) bool {
	_, undefined := value.(nativeTrajStatsUndefined)
	return value == nil || undefined
}

func nativeTrajStatsCoalesce(value, fallback any) any {
	if nativeTrajStatsNullish(value) {
		return fallback
	}
	return value
}

func nativeTrajStatsTruthy(value any) bool {
	if _, undefined := value.(nativeTrajStatsUndefined); undefined {
		return false
	}
	return nativeTruthy(value)
}

func nativeTrajStatsStartupScope(id, startupID any) any {
	if !nativeTrajStatsNullish(startupID) {
		return startupID
	}
	if text, ok := id.(string); ok {
		if match := nativeTrajStatsStartupPattern.FindStringSubmatch(text); match != nil {
			return match[1]
		}
	}
	return nativeTrajStatsUndefined{}
}

func nativeTrajStatsCount(value any) (float64, bool) {
	number, ok := value.(float64)
	return number, ok && number >= 0 && number <= nativeMaxSafeCount && math.Trunc(number) == number
}

type nativeTrajStatsAttempt struct {
	data       map[string]any
	layer      any
	provenance map[string]any
	attempt    float64
}

// nativeTrajStatsAttemptHistory ports attemptHistory.
func nativeTrajStatsAttemptHistory(session []map[string]any) []nativeTrajStatsAttempt {
	invocation := func(provenance map[string]any, layer any, data map[string]any) string {
		return nativeTrajStatsStringify([]any{
			nativeTrajStatsField(provenance, "phase"),
			nativeTrajStatsCoalesce(nativeTrajStatsField(provenance, "path"), ""),
			layer,
			nativeTrajStatsCoalesce(nativeTrajStatsStartupScope(nativeTrajStatsField(data, "attemptId"), nativeTrajStatsField(data, "startupAttemptId")), ""),
		})
	}
	canonical := make(map[string]struct{})
	for _, event := range session {
		provenance, _ := event["provenance"].(map[string]any)
		if event["type"] == "harness.attempt" && provenance["component"] == "harness" {
			data, _ := event["data"].(map[string]any)
			canonical[nativeTrajStatsStringify([]any{invocation(provenance, nativeTrajStatsField(data, "layer"), data), nativeTrajStatsField(data, "attempt")})] = struct{}{}
		}
	}
	var order []string
	attempts := make(map[string]nativeTrajStatsAttempt)
	add := func(provenance map[string]any, raw any, layer any) {
		data, ok := raw.(map[string]any)
		if !ok {
			return
		}
		attempt, ok := nativeTrajStatsCount(data["attempt"])
		if !ok || attempt < 1 || (layer != "harness" && layer != "startup") {
			return
		}
		var started any = nil
		if value, ok := data["startedAt"].(float64); ok && finiteNative(value) && value >= 0 {
			started = value
		}
		key := nativeTrajStatsStringify([]any{invocation(provenance, layer, data), nativeTrajStatsCoalesce(nativeTrajStatsField(data, "attemptId"), nativeTrajStatsField(data, "attempt")), started})
		if _, exists := attempts[key]; !exists {
			order = append(order, key)
		}
		attempts[key] = nativeTrajStatsAttempt{data: data, layer: layer, provenance: provenance, attempt: attempt}
	}
	for _, event := range session {
		provenance, _ := event["provenance"].(map[string]any)
		if provenance["component"] != "harness" {
			continue
		}
		data, _ := event["data"].(map[string]any)
		if event["type"] == "harness.attempt" {
			add(provenance, data, nativeTrajStatsField(data, "layer"))
		}
		if event["type"] != "harness.retry" {
			continue
		}
		for _, field := range [][2]string{{"attemptResults", "harness"}, {"startupAttemptResults", "startup"}} {
			results, _ := data[field[0]].([]any)
			for _, raw := range results {
				result, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if _, exists := canonical[nativeTrajStatsStringify([]any{invocation(provenance, field[1], result), nativeTrajStatsField(result, "attempt")})]; !exists {
					add(provenance, result, field[1])
				}
			}
		}
	}
	history := make([]nativeTrajStatsAttempt, 0, len(order))
	for _, key := range order {
		history = append(history, attempts[key])
	}
	return history
}

type nativeTrajStatsCall struct {
	fields map[string]any
}

func (call *nativeTrajStatsCall) get(key string) any {
	return nativeTrajStatsField(call.fields, key)
}

// set assigns a JavaScript property; undefined removes it so that the map
// matches the JSON projection of the object.
func (call *nativeTrajStatsCall) set(key string, value any) {
	if _, undefined := value.(nativeTrajStatsUndefined); undefined {
		delete(call.fields, key)
		return
	}
	call.fields[key] = value
}

func (call *nativeTrajStatsCall) assign(data map[string]any) {
	maps.Copy(call.fields, data)
}

type nativeTrajStatsQueue struct {
	calls []*nativeTrajStatsCall
	next  int
}

// nativeTrajStatsOrderedCalls mirrors a Map whose set keeps the first position.
type nativeTrajStatsOrderedCalls struct {
	keys   []string
	values map[string]*nativeTrajStatsCall
}

func (calls *nativeTrajStatsOrderedCalls) set(key string, call *nativeTrajStatsCall) {
	if _, exists := calls.values[key]; !exists {
		calls.keys = append(calls.keys, key)
	}
	calls.values[key] = call
}

// nativeTrajStatsToolCalls ports the toolCalls reconciliation in createSessionLookups.
func nativeTrajStatsToolCalls(session []map[string]any) []*nativeTrajStatsCall {
	attempts := nativeTrajStatsAttemptHistory(session)
	slices.SortStableFunc(attempts, func(a, b nativeTrajStatsAttempt) int {
		switch {
		case a.attempt < b.attempt:
			return -1
		case a.attempt > b.attempt:
			return 1
		}
		return 0
	})
	attemptKey := func(id, startupID any) any {
		scope := nativeTrajStatsStartupScope(id, startupID)
		if nativeTrajStatsTruthy(scope) {
			return nativeTrajStatsStringify([]any{scope, id})
		}
		return id
	}
	attemptScopes := make(map[nativeTrajStatsMapKey]any)
	previousScopes := make(map[string]any)
	for _, attempt := range attempts {
		attemptID := nativeTrajStatsField(attempt.data, "attemptId")
		if !nativeTrajStatsTruthy(attemptID) || attempt.provenance["phase"] != "agent" {
			continue
		}
		startupID := nativeTrajStatsField(attempt.data, "startupAttemptId")
		invocation := nativeTrajStatsStringify([]any{
			nativeTrajStatsField(attempt.provenance, "phase"),
			nativeTrajStatsField(attempt.provenance, "path"),
			attempt.layer,
			nativeTrajStatsCoalesce(nativeTrajStatsStartupScope(attemptID, startupID), ""),
		})
		id := attemptKey(attemptID, startupID)
		root := id
		if attempt.data["strategy"] == "resume" {
			if previous, ok := previousScopes[invocation]; ok {
				root = previous
			}
		}
		attemptScopes[nativeTrajStatsKey(id)] = root
		previousScopes[invocation] = root
	}
	resolvedAttempt := func(id, startupID, sessionID any) any {
		key := attemptKey(id, startupID)
		if text, ok := sessionID.(string); ok && text != "" {
			if resolved, ok := attemptScopes[nativeTrajStatsKey(key)]; ok {
				return resolved
			}
		}
		return key
	}
	attemptScope := func(event map[string]any) []any {
		provenance, _ := event["provenance"].(map[string]any)
		data, _ := event["data"].(map[string]any)
		id := nativeTrajStatsField(provenance, "attemptId")
		if !nativeTrajStatsTruthy(id) {
			return nil
		}
		return []any{resolvedAttempt(id, nativeTrajStatsField(provenance, "startupAttemptId"), nativeTrajStatsField(data, "sessionId"))}
	}
	correlationScope := func(event map[string]any) []any {
		data, _ := event["data"].(map[string]any)
		return append([]any{nativeTrajStatsCoalesce(nativeTrajStatsField(data, "sessionId"), ""), nativeTrajStatsCoalesce(nativeTrajStatsField(data, "agentId"), "")}, attemptScope(event)...)
	}
	sessionScope := func(event map[string]any) []any {
		data, _ := event["data"].(map[string]any)
		provenance, _ := event["provenance"].(map[string]any)
		return append([]any{
			nativeTrajStatsCoalesce(nativeTrajStatsField(data, "sessionId"), ""),
			nativeTrajStatsCoalesce(nativeTrajStatsField(data, "agentId"), ""),
			nativeTrajStatsCoalesce(nativeTrajStatsField(provenance, "path"), ""),
		}, attemptScope(event)...)
	}

	var agentEvents []map[string]any
	eventIndices := make(map[uintptr]float64, len(session))
	for index, event := range session {
		eventIndices[reflect.ValueOf(event).Pointer()] = float64(index)
		if provenance, _ := event["provenance"].(map[string]any); provenance["phase"] == "agent" {
			agentEvents = append(agentEvents, event)
		}
	}
	eventIndex := func(event map[string]any) float64 {
		return eventIndices[reflect.ValueOf(event).Pointer()]
	}

	var toolCalls []*nativeTrajStatsCall
	toolCallsByID := make(map[string]*nativeTrajStatsCall)
	pendingByName := make(map[string]*nativeTrajStatsQueue)
	for _, event := range agentEvents {
		eventType := event["type"]
		if eventType != "tool.execution_start" && eventType != "tool.execution_complete" {
			continue
		}
		data, _ := event["data"].(map[string]any)
		provenance, _ := event["provenance"].(map[string]any)
		key := nativeTrajStatsStringify(append(correlationScope(event), nativeTrajStatsCoalesce(nativeTrajStatsField(data, "toolCallId"), "")))
		queueKey := nativeTrajStatsStringify(append(correlationScope(event), nativeTrajStatsCoalesce(nativeTrajStatsField(data, "toolName"), "")))
		toolCallID := nativeTrajStatsField(data, "toolCallId")
		if eventType == "tool.execution_start" {
			call := &nativeTrajStatsCall{fields: make(map[string]any, len(data)+8)}
			call.assign(data)
			call.set("name", nativeTrajStatsCoalesce(nativeTrajStatsField(data, "toolName"), ""))
			arguments := nativeTrajStatsField(data, "input")
			if nativeTrajStatsNullish(arguments) {
				arguments = nativeTrajStatsUndefined{}
				if command := nativeTrajStatsField(data, "command"); nativeTrajStatsTruthy(command) {
					arguments = map[string]any{"command": command}
				}
			}
			call.set("arguments", arguments)
			call.set("completed", false)
			call.set("attemptId", nativeTrajStatsField(provenance, "attemptId"))
			call.set("startupAttemptId", nativeTrajStatsField(provenance, "startupAttemptId"))
			call.set("sessionScope", nativeTrajStatsDefined(sessionScope(event)))
			call.set("eventIndex", eventIndex(event))
			toolCalls = append(toolCalls, call)
			if nativeTrajStatsTruthy(toolCallID) {
				toolCallsByID[key] = call
			}
			pending := pendingByName[queueKey]
			if pending == nil {
				pending = &nativeTrajStatsQueue{}
				pendingByName[queueKey] = pending
			}
			pending.calls = append(pending.calls, call)
			continue
		}
		pending := pendingByName[queueKey]
		var call *nativeTrajStatsCall
		if nativeTrajStatsTruthy(toolCallID) {
			call = toolCallsByID[key]
		}
		if call == nil && pending != nil {
			for pending.next < len(pending.calls) {
				candidate := pending.calls[pending.next]
				candidateID := candidate.get("toolCallId")
				if !nativeTrajStatsTruthy(candidate.get("completed")) &&
					(!nativeTrajStatsTruthy(toolCallID) || !nativeTrajStatsTruthy(candidateID) || nativeTrajStatsStrictEqual(candidateID, toolCallID)) {
					break
				}
				pending.next++
			}
			if pending.next < len(pending.calls) {
				call = pending.calls[pending.next]
			}
			pending.next++
		}
		if call == nil {
			call = &nativeTrajStatsCall{fields: make(map[string]any, len(data)+6)}
			call.set("name", nativeTrajStatsCoalesce(nativeTrajStatsField(data, "toolName"), ""))
			call.set("sessionScope", nativeTrajStatsDefined(sessionScope(event)))
			call.set("eventIndex", eventIndex(event))
			call.set("attemptId", nativeTrajStatsField(provenance, "attemptId"))
			call.set("startupAttemptId", nativeTrajStatsField(provenance, "startupAttemptId"))
			toolCalls = append(toolCalls, call)
		}
		call.assign(data)
		call.set("completed", true)
		if nativeTrajStatsTruthy(toolCallID) {
			toolCallsByID[key] = call
		}
	}

	callAttemptScope := func(call *nativeTrajStatsCall) []any {
		if !nativeTrajStatsTruthy(call.get("attemptId")) {
			return nil
		}
		return []any{resolvedAttempt(call.get("attemptId"), call.get("startupAttemptId"), call.get("sessionId"))}
	}
	nativeCallIDs := make(map[string][]*nativeTrajStatsCall)
	nativeCallsByName := make(map[string][]*nativeTrajStatsCall)
	for _, call := range toolCalls {
		if id := call.get("toolCallId"); !nativeTrajStatsNullish(id) {
			key := nativeTrajStatsStringify(append([]any{nativeTrajStatsString(id, true)}, callAttemptScope(call)...))
			nativeCallIDs[key] = append(nativeCallIDs[key], call)
		}
		if server, ok := call.get("mcpServerName").(string); ok && server != "" && nativeTrajStatsTruthy(call.get("name")) {
			key := nativeTrajStatsStringify(append([]any{server, call.get("name")}, callAttemptScope(call)...))
			nativeCallsByName[key] = append(nativeCallsByName[key], call)
		}
	}

	gatewayCalls := &nativeTrajStatsOrderedCalls{values: make(map[string]*nativeTrajStatsCall)}
	gatewayCallIDs := make(map[*nativeTrajStatsCall]any)
	otherRequests := make(map[string]int)
	anonymousRequests := make(map[string]*struct {
		keys []string
		next int
	})
	for _, event := range agentEvents {
		eventType := event["type"]
		if eventType != "mcp.tool_call" && eventType != "mcp.rpc.request" && eventType != "mcp.rpc.response" {
			continue
		}
		data, _ := event["data"].(map[string]any)
		provenance, _ := event["provenance"].(map[string]any)
		id := nativeTrajStatsCoalesce(nativeTrajStatsCoalesce(nativeTrajStatsField(data, "toolCallId"), nativeTrajStatsField(data, "rpcId")), nativeTrajStatsField(data, "requestId"))
		scope := attemptScope(event)
		pendingKey := nativeTrajStatsStringify(append([]any{nativeTrajStatsField(data, "serverName")}, scope...))
		keyParts := []any{nativeTrajStatsField(data, "serverName"), nativeTrajStatsCoalesce(id, map[string]any{"eventIndex": eventIndex(event)})}
		keyParts = append(keyParts, scope...)
		if nativeTrajStatsTruthy(nativeTrajStatsField(provenance, "attemptId")) {
			keyParts = append(keyParts, nativeTrajStatsCoalesce(nativeTrajStatsField(data, "sessionId"), ""), nativeTrajStatsCoalesce(nativeTrajStatsField(data, "agentId"), ""))
		}
		key := nativeTrajStatsStringify(keyParts)
		hasID := !nativeTrajStatsNullish(id)
		toolName := nativeTrajStatsField(data, "toolName")
		if method := nativeTrajStatsField(data, "method"); nativeTrajStatsTruthy(method) && method != "tools/call" {
			if eventType == "mcp.rpc.request" && hasID {
				otherRequests[key]++
			}
			if eventType == "mcp.rpc.response" && hasID && otherRequests[key] > 0 {
				otherRequests[key]--
			}
			continue
		}
		call := gatewayCalls.values[key]
		if eventType == "mcp.rpc.response" && otherRequests[key] > 0 {
			otherRequests[key]--
			continue
		}
		if eventType == "mcp.rpc.response" && (call == nil || nativeTrajStatsTruthy(call.get("completed"))) {
			pending := anonymousRequests[pendingKey]
			pendingIndex := -1
			if pending != nil {
				for index := pending.next; index < len(pending.keys); index++ {
					candidate := gatewayCalls.values[pending.keys[index]]
					if candidate == nil || nativeTrajStatsTruthy(candidate.get("completed")) {
						continue
					}
					if !nativeTrajStatsTruthy(toolName) || nativeTrajStatsStrictEqual(candidate.get("name"), toolName) {
						pendingIndex = index
						break
					}
				}
			}
			switch {
			case pendingIndex >= 0:
				key = pending.keys[pendingIndex]
				call = gatewayCalls.values[key]
				if pendingIndex == pending.next {
					pending.next++
				}
			case !nativeTrajStatsTruthy(toolName):
				continue
			default:
				call = nil
			}
		}
		if call == nil && !nativeTrajStatsTruthy(toolName) {
			continue
		}
		created := call == nil
		if created {
			call = &nativeTrajStatsCall{fields: make(map[string]any, len(data)+7)}
			call.set("name", nativeTrajStatsCoalesce(toolName, ""))
			call.set("serverName", nativeTrajStatsField(data, "serverName"))
			call.set("completed", false)
			call.set("eventIndex", eventIndex(event))
			call.set("attemptId", nativeTrajStatsField(provenance, "attemptId"))
			call.set("startupAttemptId", nativeTrajStatsField(provenance, "startupAttemptId"))
			call.set("sessionId", nativeTrajStatsField(data, "sessionId"))
		}
		if eventType != "mcp.rpc.response" && hasID {
			gatewayCallIDs[call] = id
		}
		if responseID := nativeTrajStatsField(data, "toolCallId"); eventType == "mcp.rpc.response" && !nativeTrajStatsNullish(responseID) {
			gatewayCallIDs[call] = responseID
		} else if eventType == "mcp.rpc.response" && created && hasID {
			gatewayCallIDs[call] = id
		}
		if nativeTrajStatsTruthy(toolName) {
			call.set("name", toolName)
		}
		if eventType != "mcp.rpc.request" {
			call.assign(data)
			call.set("completed", true)
		}
		gatewayCalls.set(key, call)
		if eventType == "mcp.rpc.request" && !hasID {
			pending := anonymousRequests[pendingKey]
			if pending == nil {
				pending = &struct {
					keys []string
					next int
				}{}
				anonymousRequests[pendingKey] = pending
			}
			pending.keys = append(pending.keys, key)
		}
	}

	matched := make(map[*nativeTrajStatsCall]struct{})
	for _, key := range gatewayCalls.keys {
		call := gatewayCalls.values[key]
		scope := callAttemptScope(call)
		serverName := call.get("serverName")
		name := call.get("name")
		prefixed := nativeTrajStatsString(serverName, !isNativeTrajStatsUndefined(serverName)) + "-" + nativeTrajStatsString(name, !isNativeTrajStatsUndefined(name))
		var candidates []*nativeTrajStatsCall
		if id, ok := gatewayCallIDs[call]; ok && !nativeTrajStatsNullish(id) {
			key := nativeTrajStatsStringify(append([]any{nativeTrajStatsString(id, true)}, scope...))
			for _, candidate := range nativeCallIDs[key] {
				candidateName := candidate.get("name")
				nameMatches := nativeTrajStatsStrictEqual(candidateName, name) || nativeTrajStatsStrictEqual(candidateName, prefixed)
				server := candidate.get("mcpServerName")
				if nameMatches && (!nativeTrajStatsTruthy(server) || nativeTrajStatsStrictEqual(server, serverName)) {
					candidates = append(candidates, candidate)
				}
			}
		}
		candidates = append(candidates, nativeCallsByName[nativeTrajStatsStringify(append([]any{serverName, prefixed}, scope...))]...)
		candidates = append(candidates, nativeCallsByName[nativeTrajStatsStringify(append([]any{serverName, name}, scope...))]...)
		found := false
		for _, candidate := range candidates {
			if _, used := matched[candidate]; !used {
				matched[candidate] = struct{}{}
				found = true
				break
			}
		}
		if !found {
			toolCalls = append(toolCalls, call)
		}
	}
	return toolCalls
}

func isNativeTrajStatsUndefined(value any) bool {
	_, undefined := value.(nativeTrajStatsUndefined)
	return undefined
}

// nativeTrajStatsDefined converts undefined array entries to null, as JSON does.
func nativeTrajStatsDefined(values []any) []any {
	for index, value := range values {
		if isNativeTrajStatsUndefined(value) {
			values[index] = nil
		}
	}
	return values
}
