package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Native ports of the reference-trajectory graders in actions/setup/js/trajectory_graders.cjs.
// Each grader returns the raw JavaScript grader shape ({value, passed?, message?, details?});
// result normalization is owned by the caller.

const nativeTrajRefMaxDiagnosticPathLength = 120

var nativeTrajectoryReferenceGraderIDs = []string{
	"grounding-accuracy",
	"tool-wise-score",
	"trajectory-ndtw",
	"code-search-recall",
	"code-read-precision",
	"code-edit-precision",
	"process-alignment-fitness",
}

func gradeNativeTrajectoryReference(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	var grade func(trace map[string]any, config map[string]any) map[string]any
	switch grader.ID {
	case "grounding-accuracy":
		grade = nativeTrajRefGroundingAccuracy
	case "tool-wise-score":
		grade = nativeTrajRefToolWiseScore
	case "trajectory-ndtw":
		grade = nativeTrajRefNdtw
	case "code-search-recall":
		grade = nativeTrajRefCodeSearchRecall
	case "code-read-precision":
		grade = nativeTrajRefCodeReadPrecision
	case "code-edit-precision":
		grade = nativeTrajRefCodeEditPrecision
	case "process-alignment-fitness":
		grade = nativeTrajRefProcessAlignmentFitness
	default:
		return nil, fmt.Errorf("unsupported native trajectory reference grader %q", grader.ID)
	}
	trace, err := nativeTrajectoryTraceFromSession(payload)
	if err != nil {
		return nil, err
	}
	if message := nativeTrajectoryOversized(trace); message != "" {
		return nativeTrajRefUnavailable(message), nil
	}
	config := grader.Config
	if config == nil {
		config = map[string]any{}
	}
	return grade(trace, config), nil
}

func nativeTrajRefUnavailable(message string) map[string]any {
	return map[string]any{"value": nil, "passed": nil, "message": message}
}

func nativeTrajRefValue(value float64, details string) map[string]any {
	return map[string]any{"value": value, "details": details}
}

func nativeTrajRefRatio(numerator, denominator float64) float64 {
	if denominator == 0 {
		return 0
	}
	return numerator / denominator
}

func nativeTrajRefRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	return record, ok && record != nil
}

func nativeTrajRefNonEmptyString(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok && text != ""
}

// nativeTrajRefFind mirrors `candidates.find(predicate)`.
func nativeTrajRefFind(trace map[string]any, includeTrace bool, predicate func(map[string]any) bool) map[string]any {
	for _, candidate := range nativeTrajectoryIRCandidates(trace, includeTrace) {
		if predicate(candidate) {
			return candidate
		}
	}
	return nil
}

func nativeTrajRefReference(candidate map[string]any) map[string]any {
	reference, _ := nativeTrajRefRecord(candidate["reference"])
	return reference
}

func nativeTrajRefLabels(labels []string) string {
	if len(labels) > 5 {
		labels = labels[:5]
	}
	return strings.Join(labels, ", ")
}

func nativeTrajRefGroundingAccuracy(trace map[string]any, _ map[string]any) map[string]any {
	ir := nativeTrajRefFind(trace, true, func(candidate map[string]any) bool {
		_, ok := candidate["actions"].([]any)
		return ok
	})
	var actions []any
	if ir != nil {
		actions, _ = ir["actions"].([]any)
	}
	if len(actions) == 0 {
		return nativeTrajRefUnavailable("not applicable: no issued actions")
	}
	var invalid []string
	for index, raw := range actions {
		action, ok := nativeTrajRefRecord(raw)
		if !ok {
			return nativeTrajRefUnavailable("unavailable: every action requires a boolean validAtIssueTime")
		}
		valid, ok := action["validAtIssueTime"].(bool)
		if !ok {
			return nativeTrajRefUnavailable("unavailable: every action requires a boolean validAtIssueTime")
		}
		if !valid {
			label, ok := nativeTrajRefNonEmptyString(action["id"])
			if !ok {
				label = fmt.Sprintf("action-%d", index+1)
			}
			invalid = append(invalid, label)
		}
	}
	valid := len(actions) - len(invalid)
	details := fmt.Sprintf("actions=%d valid=%d", len(actions), valid)
	if len(invalid) > 0 {
		details += "; ungrounded: " + nativeTrajRefLabels(invalid)
	}
	return nativeTrajRefValue(nativeTrajRefRatio(float64(valid), float64(len(actions))), details)
}

func nativeTrajRefValidCall(raw any) bool {
	call, ok := nativeTrajRefRecord(raw)
	if !ok {
		return false
	}
	if _, ok := nativeTrajRefNonEmptyString(call["name"]); !ok {
		return false
	}
	arguments, present := call["arguments"]
	if !present || arguments == nil {
		return true
	}
	_, ok = nativeTrajRefRecord(arguments)
	return ok
}

// nativeTrajRefSafeIndex mirrors `Number.isSafeInteger(value) && value >= 0`.
func nativeTrajRefSafeIndex(value any) (float64, bool) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number || math.Abs(number) > nativeMaxSafeCount {
		return 0, false
	}
	return number, number >= 0
}

// nativeTrajRefCanonical mirrors the JavaScript canonical() helper closely enough
// that two values have equal canonical strings exactly when JavaScript's do.
func nativeTrajRefCanonical(value any, present bool) string {
	if !present {
		return "undefined"
	}
	switch typed := value.(type) {
	case []any:
		parts := make([]string, len(typed))
		for index, item := range typed {
			parts[index] = nativeTrajRefCanonical(item, true)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for index, key := range keys {
			parts[index] = canonicalJSON(key) + ":" + nativeTrajRefCanonical(typed[key], true)
		}
		return "{" + strings.Join(parts, ",") + "}"
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return "null"
		}
		if typed == 0 {
			return "0"
		}
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case nil:
		return "null"
	default:
		return canonicalJSON(typed)
	}
}

func nativeTrajRefArgumentScore(reference, actual any) float64 {
	referenceRecord, _ := nativeTrajRefRecord(reference)
	if len(referenceRecord) == 0 {
		return 1
	}
	got, _ := nativeTrajRefRecord(actual)
	matched := 0
	for key, expected := range referenceRecord {
		value, present := got[key]
		if present && nativeTrajRefCanonical(value, true) == nativeTrajRefCanonical(expected, true) {
			matched++
		}
	}
	return float64(matched) / float64(len(referenceRecord))
}

func nativeTrajRefToolWiseScore(trace map[string]any, _ map[string]any) map[string]any {
	ir := nativeTrajRefFind(trace, true, func(candidate map[string]any) bool {
		_, ok := nativeTrajRefReference(candidate)["toolCalls"].([]any)
		return ok
	})
	var expected []any
	if ir != nil {
		expected, _ = nativeTrajRefReference(ir)["toolCalls"].([]any)
	}
	if len(expected) == 0 {
		return nativeTrajRefUnavailable("not applicable: no reference tool-call trajectory")
	}
	for _, call := range expected {
		if !nativeTrajRefValidCall(call) {
			return nativeTrajRefUnavailable("unavailable: malformed reference tool call")
		}
	}
	toolCalls, ok := ir["toolCalls"].([]any)
	if !ok {
		return nativeTrajRefUnavailable("unavailable: trace lacks well-formed toolCalls")
	}
	for _, call := range toolCalls {
		if !nativeTrajRefValidCall(call) {
			return nativeTrajRefUnavailable("unavailable: trace lacks well-formed toolCalls")
		}
	}
	type entry struct {
		call  map[string]any
		index float64
	}
	observed := make([]entry, len(toolCalls))
	indexed := 0
	for position, raw := range toolCalls {
		call, _ := nativeTrajRefRecord(raw)
		index, ok := nativeTrajRefSafeIndex(call["eventIndex"])
		if ok {
			indexed++
		}
		observed[position] = entry{call: call, index: index}
	}
	if indexed != 0 && indexed != len(toolCalls) {
		return nativeTrajRefUnavailable("unavailable: toolCalls mix indexed and unindexed entries")
	}
	if indexed != 0 {
		slices.SortStableFunc(observed, func(a, b entry) int { return cmp.Compare(a.index, b.index) })
	}

	prefix := 0
	credit := 0.0
	for prefix < len(expected) && prefix < len(observed) {
		reference, _ := nativeTrajRefRecord(expected[prefix])
		actual := observed[prefix].call
		if actual["name"] != reference["name"] {
			break
		}
		credit += (1 + nativeTrajRefArgumentScore(reference["arguments"], actual["arguments"])) / 2
		prefix++
	}
	details := fmt.Sprintf("referenceSteps=%d observedSteps=%d correctPrefix=%d credit=%s", len(expected), len(observed), prefix, nativeTrajRefToFixed2(credit))
	if prefix < len(expected) {
		got := "end of trace"
		if prefix < len(observed) {
			got, _ = observed[prefix].call["name"].(string)
		}
		reference, _ := nativeTrajRefRecord(expected[prefix])
		details += fmt.Sprintf("; diverged at step %d: expected %s, got %s", prefix+1, reference["name"], got)
	}
	return nativeTrajRefValue(nativeTrajRefRatio(credit, float64(len(expected))), details)
}

// nativeTrajRefToFixed2 mirrors Number.prototype.toFixed(2) for finite, non-negative values
// below 1e21: exact decimal value, with ties rounded to the larger magnitude.
func nativeTrajRefToFixed2(value float64) string {
	scaled := new(big.Rat).SetFloat64(value)
	scaled.Mul(scaled, big.NewRat(100, 1))
	scaled.Add(scaled, big.NewRat(1, 2))
	rounded := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	text := rounded.String()
	for len(text) < 3 {
		text = "0" + text
	}
	return text[:len(text)-2] + "." + text[len(text)-2:]
}

func nativeTrajRefNdtw(trace map[string]any, _ map[string]any) map[string]any {
	ir := nativeTrajRefFind(trace, true, func(candidate map[string]any) bool {
		_, ok := nativeTrajRefReference(candidate)["states"].([]any)
		return ok
	})
	var referenceStates []any
	if ir != nil {
		referenceStates, _ = nativeTrajRefReference(ir)["states"].([]any)
	}
	if len(referenceStates) == 0 {
		return nativeTrajRefUnavailable("not applicable: no reference state trajectory")
	}
	reference := make([]string, len(referenceStates))
	for index, state := range referenceStates {
		id, ok := nativeTrajRefNonEmptyString(state)
		if !ok {
			return nativeTrajRefUnavailable("unavailable: reference states must be non-empty state ids")
		}
		reference[index] = id
	}
	events, ok := ir["events"].([]any)
	if !ok {
		return nativeTrajRefUnavailable("unavailable: trace lacks well-formed events")
	}
	for _, event := range events {
		if _, ok := nativeTrajRefRecord(event); !ok {
			return nativeTrajRefUnavailable("unavailable: trace lacks well-formed events")
		}
	}
	var path []any
	for _, raw := range events {
		event, _ := nativeTrajRefRecord(raw)
		if event["kind"] == "state_change" {
			path = append(path, event["ref"])
		}
	}
	if len(path) == 0 {
		return nativeTrajRefUnavailable("unavailable: trace has no state_change events")
	}
	observed := make([]string, len(path))
	for index, ref := range path {
		id, ok := nativeTrajRefNonEmptyString(ref)
		if !ok {
			return nativeTrajRefUnavailable("unavailable: state_change event is missing a state id")
		}
		observed[index] = id
	}

	// Costs are 0/1, so the DTW distance is an exact integer bounded by len(reference)+len(observed).
	infinity := math.MaxInt
	previous := make([]int, len(observed)+1)
	current := make([]int, len(observed)+1)
	for j := 1; j <= len(observed); j++ {
		previous[j] = infinity
	}
	for i := 1; i <= len(reference); i++ {
		current[0] = infinity
		for j := 1; j <= len(observed); j++ {
			cost := 1
			if reference[i-1] == observed[j-1] {
				cost = 0
			}
			best := min(previous[j], current[j-1], previous[j-1])
			if best == infinity {
				current[j] = infinity
			} else {
				current[j] = cost + best
			}
		}
		previous, current = current, previous
	}
	distance := previous[len(observed)]
	value := nativeTrajRefExp(-float64(distance) / float64(len(reference)))
	return nativeTrajRefValue(math.Min(1, math.Max(0, value)), fmt.Sprintf("referenceStates=%d observedStates=%d dtwDistance=%d", len(reference), len(observed), distance))
}

// nativeTrajRefExp is V8's fdlibm exp (src/base/ieee754.cc), compiled without
// floating-point contraction as on x86-64 runners. Products are wrapped in float64()
// so Go never fuses them into FMA instructions. V8 builds that contract to FMA
// (for example clang on arm64) can differ by one ulp; fused selects that variant.
func nativeTrajRefExp(x float64) float64 {
	return nativeTrajRefFdlibmExp(x, runtime.GOARCH == "arm64")
}

func nativeTrajRefFdlibmExp(x float64, fused bool) float64 {
	const (
		twom1000   = 9.33263618503218878990e-302
		oThreshold = 7.09782712893383973096e+02
		uThreshold = -7.45133219101941108420e+02
		invln2     = 1.44269504088896338700e+00
		p1         = 1.66666666666666019037e-01
		p2         = -2.77777777770155933842e-03
		p3         = 6.61375632143793436117e-05
		p4         = -1.65339022054652515390e-06
		p5         = 4.13813679705723846039e-08
		e          = 2.718281828459045
	)
	ln2HI := [2]float64{6.93147180369123816490e-01, -6.93147180369123816490e-01}
	ln2LO := [2]float64{1.90821492927058770002e-10, -1.90821492927058770002e-10}
	halF := [2]float64{0.5, -0.5}
	// muladd computes a*b+c, fused only when emulating FMA-contracting builds.
	muladd := func(a, b, c float64) float64 {
		if fused {
			return math.FMA(a, b, c)
		}
		return float64(a*b) + c
	}

	bits := math.Float64bits(x)
	hx := uint32(bits >> 32)
	xsb := int(hx >> 31)
	hx &= 0x7fffffff
	if hx >= 0x40862E42 {
		if hx >= 0x7ff00000 {
			if (hx&0xfffff)|uint32(bits) != 0 {
				return x + x
			}
			if xsb == 0 {
				return x
			}
			return 0
		}
		if x > oThreshold {
			return math.Inf(1)
		}
		if x < uThreshold {
			return 0
		}
	}
	var hi, lo float64
	k := 0
	if hx > 0x3fd62e42 {
		if hx < 0x3FF0A2B2 {
			if x == 1 {
				return e
			}
			hi = x - ln2HI[xsb]
			lo = ln2LO[xsb]
			k = 1 - xsb - xsb
		} else {
			k = int(muladd(invln2, x, halF[xsb]))
			t := float64(k)
			hi = muladd(-t, ln2HI[0], x)
			lo = float64(t * ln2LO[0])
		}
		x = hi - lo
	} else if hx < 0x3e300000 {
		return 1 + x
	}
	t := float64(x * x)
	c := muladd(-t, muladd(t, muladd(t, muladd(t, muladd(t, p5, p4), p3), p2), p1), x)
	if k == 0 {
		return 1 - (float64(x*c)/(c-2.0) - x)
	}
	y := 1 - ((lo - float64(x*c)/(2.0-c)) - hi)
	if k >= -1021 {
		if k == 1024 {
			return float64(float64(y*2.0) * 0x1p1023)
		}
		return float64(y * math.Ldexp(1, k))
	}
	return float64(float64(y*math.Ldexp(1, k+1000)) * twom1000)
}

// nativeTrajRefIsJSWhitespace matches the characters String.prototype.trim removes.
func nativeTrajRefIsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func nativeTrajRefTrim(value string) string {
	return strings.TrimFunc(value, nativeTrajRefIsJSWhitespace)
}

func nativeTrajRefNormalizePath(value string) string {
	value = strings.TrimPrefix(nativeTrajRefTrim(value), "./")
	return strings.TrimLeft(value, "/")
}

// nativeTrajRefTruncatePath measures and slices in UTF-16 code units like JavaScript.
func nativeTrajRefTruncatePath(path string) string {
	units := utf16.Encode([]rune(path))
	if len(units) <= nativeTrajRefMaxDiagnosticPathLength {
		return path
	}
	return string(utf16.Decode(units[:nativeTrajRefMaxDiagnosticPathLength-3])) + "..."
}

// nativeTrajRefOrderedSet keeps JavaScript Set insertion order.
type nativeTrajRefOrderedSet struct {
	items []string
	seen  map[string]struct{}
}

func (set *nativeTrajRefOrderedSet) add(item string) {
	if set.seen == nil {
		set.seen = make(map[string]struct{})
	}
	if _, ok := set.seen[item]; ok {
		return
	}
	set.seen[item] = struct{}{}
	set.items = append(set.items, item)
}

func (set *nativeTrajRefOrderedSet) has(item string) bool {
	_, ok := set.seen[item]
	return ok
}

func nativeTrajRefPatchFiles(trace map[string]any) (map[string]any, *nativeTrajRefOrderedSet, string) {
	patchFiles := func(candidate map[string]any) []any {
		patch, _ := nativeTrajRefRecord(nativeTrajRefReference(candidate)["patch"])
		files, _ := patch["files"].([]any)
		return files
	}
	ir := nativeTrajRefFind(trace, true, func(candidate map[string]any) bool {
		patch, _ := nativeTrajRefRecord(nativeTrajRefReference(candidate)["patch"])
		_, ok := patch["files"].([]any)
		return ok
	})
	if ir == nil || len(patchFiles(ir)) == 0 {
		return nil, nil, "not applicable: no reference patch files"
	}
	required := &nativeTrajRefOrderedSet{}
	var normalized []string
	for _, file := range patchFiles(ir) {
		path, ok := file.(string)
		if !ok {
			record, _ := nativeTrajRefRecord(file)
			path, _ = record["path"].(string)
		}
		path = nativeTrajRefNormalizePath(path)
		if path == "" {
			return nil, nil, "unavailable: reference patch file is missing a path"
		}
		normalized = append(normalized, path)
	}
	for _, path := range normalized {
		required.add(path)
	}
	return ir, required, ""
}

func nativeTrajRefCodeSearchRecall(trace map[string]any, _ map[string]any) map[string]any {
	ir, required, issue := nativeTrajRefPatchFiles(trace)
	if issue != "" {
		return nativeTrajRefUnavailable(issue)
	}
	resources, ok := ir["resources"].([]any)
	if !ok {
		return nativeTrajRefUnavailable("unavailable: trace lacks well-formed resources")
	}
	for _, resource := range resources {
		if _, ok := nativeTrajRefRecord(resource); !ok {
			return nativeTrajRefUnavailable("unavailable: trace lacks well-formed resources")
		}
	}
	located := &nativeTrajRefOrderedSet{}
	for _, raw := range resources {
		resource, _ := nativeTrajRefRecord(raw)
		uri, ok := resource["uri"].(string)
		if resource["kind"] == "file" && ok && nativeTrajRefNormalizePath(uri) != "" {
			located.add(nativeTrajRefNormalizePath(uri))
		}
	}
	var missed []string
	for _, file := range required.items {
		if !located.has(file) {
			missed = append(missed, file)
		}
	}
	found := len(required.items) - len(missed)
	details := fmt.Sprintf("referenceFiles=%d located=%d", len(required.items), found)
	if len(missed) > 0 {
		details += "; never located: " + nativeTrajRefLabels(missed)
	}
	return nativeTrajRefValue(nativeTrajRefRatio(float64(found), float64(len(required.items))), details)
}

func nativeTrajRefCodeReadPrecision(trace map[string]any, _ map[string]any) map[string]any {
	return nativeTrajRefCodePrecision(trace, false)
}

func nativeTrajRefCodeEditPrecision(trace map[string]any, _ map[string]any) map[string]any {
	return nativeTrajRefCodePrecision(trace, true)
}

func nativeTrajRefCodePrecision(trace map[string]any, edits bool) map[string]any {
	ir, required, issue := nativeTrajRefPatchFiles(trace)
	if issue != "" {
		return nativeTrajRefUnavailable(issue)
	}
	actions, ok := ir["actions"].([]any)
	if !ok {
		return nativeTrajRefUnavailable("unavailable: trace lacks well-formed actions")
	}
	for _, action := range actions {
		if _, ok := nativeTrajRefRecord(action); !ok {
			return nativeTrajRefUnavailable("unavailable: trace lacks well-formed actions")
		}
	}
	files := &nativeTrajRefOrderedSet{}
	for _, raw := range actions {
		action, _ := nativeTrajRefRecord(raw)
		actionType, ok := action["type"].(string)
		if !ok || nativeTrajRefTrim(actionType) == "" {
			return nativeTrajRefUnavailable("unavailable: action is missing a type")
		}
		consequential, ok := action["consequential"].(bool)
		if !ok {
			return nativeTrajRefUnavailable("unavailable: action is missing a consequential flag")
		}
		target, isString := action["target"].(string)
		if edits {
			if actionType != "edit" {
				continue
			}
			if !consequential {
				return nativeTrajRefUnavailable("unavailable: edit action is not consequential")
			}
			if !isString || nativeTrajRefNormalizePath(target) == "" {
				return nativeTrajRefUnavailable("unavailable: edit action is missing a file target")
			}
		} else {
			if consequential || (actionType != "read" && actionType != "inspect") {
				continue
			}
			if !isString || nativeTrajRefNormalizePath(target) == "" {
				return nativeTrajRefUnavailable("unavailable: read/inspect action is missing a file target")
			}
		}
		files.add(nativeTrajRefNormalizePath(target))
	}
	if len(files.items) == 0 {
		if edits {
			return nativeTrajRefUnavailable("unavailable: trace has no file edits")
		}
		return nativeTrajRefUnavailable("unavailable: trace has no file reads or inspections")
	}
	var irrelevant []string
	for _, file := range files.items {
		if !required.has(file) {
			irrelevant = append(irrelevant, file)
		}
	}
	relevant := len(files.items) - len(irrelevant)
	label, unrelated := "readFiles", "unrelated reads"
	if edits {
		label, unrelated = "editedFiles", "unrelated edits"
	}
	details := fmt.Sprintf("referenceFiles=%d %s=%d relevant=%d", len(required.items), label, len(files.items), relevant)
	if len(irrelevant) > 0 {
		if len(irrelevant) > 5 {
			irrelevant = irrelevant[:5]
		}
		truncated := make([]string, len(irrelevant))
		for index, path := range irrelevant {
			truncated[index] = nativeTrajRefTruncatePath(path)
		}
		details += "; " + unrelated + ": " + strings.Join(truncated, ", ")
	}
	return nativeTrajRefValue(nativeTrajRefRatio(float64(relevant), float64(len(files.items))), details)
}

// nativeTrajRefJSKeyOrder returns object keys in the order JavaScript enumerates them after
// the definition crossed json.Marshal (sorted keys): array-index keys ascending, then the rest.
func nativeTrajRefJSKeyOrder(record map[string]any) []string {
	var indices, others []string
	for key := range record {
		if index, err := strconv.ParseUint(key, 10, 32); err == nil && index < math.MaxUint32 && strconv.FormatUint(index, 10) == key {
			indices = append(indices, key)
		} else {
			others = append(others, key)
		}
	}
	slices.SortFunc(indices, func(a, b string) int {
		if len(a) != len(b) {
			return cmp.Compare(len(a), len(b))
		}
		return strings.Compare(a, b)
	})
	sort.Strings(others)
	return append(indices, others...)
}

// nativeTrajRefStringList accepts decoded JSON arrays and Go string slices from configuration.
func nativeTrajRefStringList(value any) ([]any, bool) {
	switch typed := value.(type) {
	case []any:
		return typed, true
	case []string:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = item
		}
		return items, true
	default:
		return nil, false
	}
}

func nativeTrajRefProcessAlignmentFitness(trace map[string]any, config map[string]any) map[string]any {
	rawModel, present := config["model"]
	if !present || rawModel == nil {
		return nativeTrajRefUnavailable("not applicable: no process model configured")
	}
	model, ok := nativeTrajRefRecord(rawModel)
	start, startOK := nativeTrajRefNonEmptyString(model["start"])
	end, endOK := nativeTrajRefNonEmptyString(model["end"])
	rawTransitions, transitionsOK := nativeTrajRefRecord(model["transitions"])
	if !ok || !startOK || !endOK || !transitionsOK {
		return nativeTrajRefUnavailable("unavailable: malformed process model")
	}
	if len(rawTransitions) > nativeMaxTrajectoryItems {
		return nativeTrajRefUnavailable("unavailable: process model exceeds transition limit")
	}
	transitions := make(map[string]map[string]struct{}, len(rawTransitions))
	edges := 0
	for _, from := range nativeTrajRefJSKeyOrder(rawTransitions) {
		destinations, ok := nativeTrajRefStringList(rawTransitions[from])
		if from == "" || !ok || len(destinations) > nativeMaxTrajectoryItems {
			return nativeTrajRefUnavailable("unavailable: malformed process model transitions")
		}
		allowed := make(map[string]struct{}, len(destinations))
		for _, to := range destinations {
			name, ok := nativeTrajRefNonEmptyString(to)
			if !ok {
				return nativeTrajRefUnavailable("unavailable: malformed process model transitions")
			}
			allowed[name] = struct{}{}
		}
		edges += len(destinations)
		if edges > nativeMaxTrajectoryItems {
			return nativeTrajRefUnavailable("unavailable: process model exceeds transition limit")
		}
		transitions[from] = allowed
	}

	ir := nativeTrajRefFind(trace, false, func(candidate map[string]any) bool {
		_, ok := candidate["toolCalls"]
		return ok
	})
	malformed := nativeTrajRefUnavailable("unavailable: trace lacks well-formed indexed toolCalls")
	if ir == nil {
		return malformed
	}
	toolCalls, ok := ir["toolCalls"].([]any)
	if !ok || len(toolCalls) == 0 {
		return malformed
	}
	type step struct {
		name  string
		index float64
	}
	calls := make([]step, len(toolCalls))
	for position, raw := range toolCalls {
		call, ok := nativeTrajRefRecord(raw)
		if !ok {
			return malformed
		}
		name, nameOK := nativeTrajRefNonEmptyString(call["name"])
		index, indexOK := nativeTrajRefSafeIndex(call["eventIndex"])
		if !nameOK || !indexOK {
			return malformed
		}
		calls[position] = step{name: name, index: index}
	}
	slices.SortStableFunc(calls, func(a, b step) int { return cmp.Compare(a.index, b.index) })
	for index := 1; index < len(calls); index++ {
		if calls[index].index == calls[index-1].index {
			return nativeTrajRefUnavailable("unavailable: duplicate tool-call eventIndex")
		}
	}
	allowed := 0
	if calls[0].name == start {
		allowed++
	}
	if calls[len(calls)-1].name == end {
		allowed++
	}
	for index := 1; index < len(calls); index++ {
		if _, ok := transitions[calls[index-1].name][calls[index].name]; ok {
			allowed++
		}
	}
	return nativeTrajRefValue(float64(allowed)/float64(len(calls)+1), fmt.Sprintf("observedSteps=%d allowedChecks=%d totalChecks=%d", len(calls), allowed, len(calls)+1))
}
