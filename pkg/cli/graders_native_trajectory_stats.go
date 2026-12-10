package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Native ports of the trajectory statistics graders in trajectory_graders.cjs.
// Single-grader replay passes no comparison budget, so only the item limit applies.

var nativeTrajectoryStatsGraderIDs = []string{
	"state-revisit-probability-rep",
	"recurrence-determinism",
	"recurrence-laminarity",
	"recurrence-trapping-time",
	"recurrence-rate",
	"event-entropy-rate",
	"lempel-ziv-trajectory-complexity",
}

// gradeNativeTrajectoryStats returns the raw JavaScript grader result object.
func gradeNativeTrajectoryStats(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	if !slices.Contains(nativeTrajectoryStatsGraderIDs, grader.ID) {
		return nil, fmt.Errorf("unsupported native trajectory statistics grader %s", grader.ID)
	}
	trace, err := nativeTrajectoryTraceFromSession(payload)
	if err != nil {
		return nil, err
	}
	if message := nativeTrajectoryOversized(trace); message != "" {
		return map[string]any{"value": nil, "passed": nil, "message": message}, nil
	}
	switch grader.ID {
	case "state-revisit-probability-rep":
		return nativeTrajStatsStateRevisit(trace), nil
	case "recurrence-determinism":
		return nativeTrajStatsDeterminism(trace), nil
	case "recurrence-laminarity":
		return nativeTrajStatsLaminarity(trace), nil
	case "recurrence-trapping-time":
		return nativeTrajStatsTrappingTime(trace), nil
	case "recurrence-rate":
		return nativeTrajStatsRecurrenceRate(trace), nil
	case "event-entropy-rate":
		return nativeTrajStatsEntropyRate(trace), nil
	default:
		return nativeTrajStatsLempelZiv(trace), nil
	}
}

type nativeTrajStatsVisit struct {
	id            string
	order         float64
	eventIndex    float64
	hasEventIndex bool
}

// nativeTrajStatsStateVisits builds the canonical state-visit sequence shared by
// state-revisit-probability-rep and the recurrence graders.
func nativeTrajStatsStateVisits(trace map[string]any) []nativeTrajStatsVisit {
	var states, events []any
	for _, candidate := range nativeTrajectoryIRCandidates(trace, false) {
		if values, ok := candidate["states"].([]any); ok {
			states = values
			events, _ = candidate["events"].([]any)
			break
		}
	}
	eventOrder := make(map[float64]float64)
	for position, raw := range events {
		event, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		index, present := event["index"]
		if number := nativeTrajStatsNumber(index, present); finiteNative(number) {
			eventOrder[number] = float64(position)
		}
	}
	visits := make([]nativeTrajStatsVisit, 0, len(states))
	for position, raw := range states {
		if id, ok := raw.(string); ok {
			visits = append(visits, nativeTrajStatsVisit{id: id, order: float64(position)})
			continue
		}
		state, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, ok := state["id"].(string)
		if !ok || id == "" {
			continue
		}
		value, present := state["firstEventIndex"]
		first := nativeTrajStatsNumber(value, present)
		visit := nativeTrajStatsVisit{id: id, order: float64(position)}
		if finiteNative(first) {
			visit.eventIndex, visit.hasEventIndex = first, true
			visit.order = first
			if eventPosition, ok := eventOrder[first]; ok {
				visit.order = eventPosition
			}
		}
		visits = append(visits, visit)
	}
	slices.SortStableFunc(visits, func(a, b nativeTrajStatsVisit) int {
		switch {
		case a.order < b.order:
			return -1
		case a.order > b.order:
			return 1
		}
		return 0
	})
	return visits
}

// nativeTrajStatsEventSymbols builds the canonical event-symbol sequence shared
// by event-entropy-rate and lempel-ziv-trajectory-complexity.
func nativeTrajStatsEventSymbols(trace map[string]any) []string {
	var events []any
	for _, candidate := range nativeTrajectoryIRCandidates(trace, false) {
		if values, ok := candidate["events"].([]any); ok {
			events = values
			break
		}
	}
	type entry struct {
		symbol string
		order  float64
	}
	entries := make([]entry, 0, len(events))
	for position, raw := range events {
		event, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		kind, ok := event["kind"].(string)
		if !ok || kind == "" {
			continue
		}
		value, present := event["index"]
		order := nativeTrajStatsNumber(value, present)
		if !finiteNative(order) {
			order = float64(position)
		}
		symbol := kind
		if ref, ok := event["ref"].(string); kind == "tool_call" && ok && ref != "" {
			symbol = "tool_call:" + ref
		}
		entries = append(entries, entry{symbol: symbol, order: order})
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		switch {
		case a.order < b.order:
			return -1
		case a.order > b.order:
			return 1
		}
		return 0
	})
	symbols := make([]string, len(entries))
	for index, item := range entries {
		symbols[index] = item.symbol
	}
	return symbols
}

func nativeTrajStatsIndexSymbols(symbols []string) ([]int, int) {
	ids := make(map[string]int)
	sequence := make([]int, len(symbols))
	for index, symbol := range symbols {
		id, ok := ids[symbol]
		if !ok {
			id = len(ids)
			ids[symbol] = id
		}
		sequence[index] = id
	}
	return sequence, len(ids)
}

func nativeTrajStatsVisitSequence(visits []nativeTrajStatsVisit) []int {
	ids := make([]string, len(visits))
	for index, visit := range visits {
		ids[index] = visit.id
	}
	sequence, _ := nativeTrajStatsIndexSymbols(ids)
	return sequence
}

type nativeTrajStatsLines struct {
	frequencies []int
	minimum     int
	count       int
	length      int
}

func newNativeTrajStatsLines(n, minimum int) *nativeTrajStatsLines {
	return &nativeTrajStatsLines{frequencies: make([]int, n+1), minimum: minimum}
}

func (lines *nativeTrajStatsLines) record(run int) {
	if run < lines.minimum {
		return
	}
	lines.frequencies[run]++
	lines.count++
	lines.length += run
}

func (lines *nativeTrajStatsLines) longest() []string {
	var longest []string
	for size := len(lines.frequencies) - 1; size >= lines.minimum && len(longest) < 5; size-- {
		for range min(lines.frequencies[size], 5-len(longest)) {
			longest = append(longest, strconv.Itoa(size))
		}
	}
	return longest
}

func nativeTrajStatsNotApplicable(unit, message string) map[string]any {
	return map[string]any{"value": nil, "unit": unit, "passed": nil, "message": message}
}

func nativeTrajStatsValue(value float64, unit, details string) map[string]any {
	return map[string]any{"value": value, "unit": unit, "details": details}
}

func nativeTrajStatsRatio(numerator, denominator float64) float64 {
	if denominator == 0 {
		return 0
	}
	return numerator / denominator
}

func nativeTrajStatsStateRevisit(trace map[string]any) map[string]any {
	visits := nativeTrajStatsStateVisits(trace)
	if len(visits) < 2 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than two state visits")
	}
	seen := make(map[string]struct{})
	var repeated []string
	for _, visit := range visits {
		if _, ok := seen[visit.id]; ok && len(repeated) < 5 {
			if visit.hasEventIndex {
				repeated = append(repeated, visit.id+" at event "+nativeTrajStatsNumberString(visit.eventIndex))
			} else {
				repeated = append(repeated, visit.id)
			}
		}
		seen[visit.id] = struct{}{}
	}
	visited, distinct := len(visits), len(seen)
	revisits := visited - distinct
	details := fmt.Sprintf("visited=%d distinct=%d revisits=%d", visited, distinct, revisits)
	if len(repeated) > 0 {
		details += "; repeated states: " + strings.Join(repeated, ", ")
	}
	return nativeTrajStatsValue(nativeTrajStatsRatio(float64(revisits), float64(visited)), "ratio", details)
}

func nativeTrajStatsDeterminism(trace map[string]any) map[string]any {
	visits := nativeTrajStatsStateVisits(trace)
	n := len(visits)
	if n < 4 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than four canonical state visits")
	}
	sequence := nativeTrajStatsVisitSequence(visits)
	const lmin = 2
	total := 0
	lines := newNativeTrajStatsLines(n, lmin)
	for d := 1; d < n; d++ {
		run := 0
		for i := 0; i+d < n; i++ {
			if sequence[i] == sequence[i+d] {
				total += 2
				run++
			} else {
				lines.record(run)
				run = 0
			}
		}
		lines.record(run)
	}
	if total == 0 {
		return nativeTrajStatsValue(0, "ratio", fmt.Sprintf("no recurrent state pairs found across %d state visits; DET is vacuously 0", n))
	}
	diagonal := lines.length * 2
	details := fmt.Sprintf("visits=%d recurrentPoints=%d diagonalPoints=%d lmin=%d", n, total, diagonal, lmin)
	if longest := lines.longest(); len(longest) > 0 {
		details += "; longest diagonal lines: " + strings.Join(longest, ", ")
	}
	return nativeTrajStatsValue(nativeTrajStatsRatio(float64(diagonal), float64(total)), "ratio", details)
}

// nativeTrajStatsVerticalLines scans each recurrence-matrix column once.
func nativeTrajStatsVerticalLines(sequence []int, minimum int) (*nativeTrajStatsLines, int) {
	n := len(sequence)
	total := 0
	lines := newNativeTrajStatsLines(n, minimum)
	for j := range n {
		run := 0
		for i := range n {
			if i != j && sequence[i] == sequence[j] {
				total++
				run++
			} else {
				lines.record(run)
				run = 0
			}
		}
		lines.record(run)
	}
	return lines, total
}

func nativeTrajStatsLaminarity(trace map[string]any) map[string]any {
	visits := nativeTrajStatsStateVisits(trace)
	n := len(visits)
	if n < 4 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than four canonical state visits")
	}
	const vmin = 2
	lines, total := nativeTrajStatsVerticalLines(nativeTrajStatsVisitSequence(visits), vmin)
	if total == 0 {
		return nativeTrajStatsValue(0, "ratio", fmt.Sprintf("no recurrent state pairs found across %d state visits; LAM is vacuously 0", n))
	}
	details := fmt.Sprintf("visits=%d recurrentPoints=%d verticalPoints=%d vmin=%d", n, total, lines.length, vmin)
	if longest := lines.longest(); len(longest) > 0 {
		details += "; longest vertical lines: " + strings.Join(longest, ", ")
	}
	return nativeTrajStatsValue(nativeTrajStatsRatio(float64(lines.length), float64(total)), "ratio", details)
}

func nativeTrajStatsTrappingTime(trace map[string]any) map[string]any {
	visits := nativeTrajStatsStateVisits(trace)
	n := len(visits)
	if n < 4 {
		return nativeTrajStatsNotApplicable("steps", "not applicable: fewer than four canonical state visits")
	}
	const vmin = 2
	lines, _ := nativeTrajStatsVerticalLines(nativeTrajStatsVisitSequence(visits), vmin)
	if lines.count == 0 {
		return nativeTrajStatsValue(0, "steps", fmt.Sprintf("no vertical recurrence lines (vmin=%d) found across %d state visits; TT is vacuously 0", vmin, n))
	}
	details := fmt.Sprintf("visits=%d verticalLines=%d totalVerticalLength=%d vmin=%d; longest vertical lines: %s", n, lines.count, lines.length, vmin, strings.Join(lines.longest(), ", "))
	return nativeTrajStatsValue(float64(lines.length)/float64(lines.count), "steps", details)
}

func nativeTrajStatsRecurrenceRate(trace map[string]any) map[string]any {
	visits := nativeTrajStatsStateVisits(trace)
	n := len(visits)
	if n < 2 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than two canonical state visits")
	}
	type stateCount struct {
		id    string
		count int
	}
	var counts []stateCount
	positions := make(map[string]int)
	for _, visit := range visits {
		if position, ok := positions[visit.id]; ok {
			counts[position].count++
			continue
		}
		positions[visit.id] = len(counts)
		counts = append(counts, stateCount{id: visit.id, count: 1})
	}
	recurrent := 0
	var repeated []stateCount
	for _, entry := range counts {
		if entry.count > 1 {
			recurrent += entry.count * (entry.count - 1)
			repeated = append(repeated, entry)
		}
	}
	possible := n * (n - 1)
	slices.SortStableFunc(repeated, func(a, b stateCount) int { return b.count - a.count })
	details := fmt.Sprintf("visits=%d recurrentPoints=%d possiblePoints=%d", n, recurrent, possible)
	if len(repeated) > 0 {
		parts := make([]string, 0, 5)
		for _, entry := range repeated[:min(5, len(repeated))] {
			parts = append(parts, entry.id+":"+strconv.Itoa(entry.count))
		}
		details += "; repeated states (id:count): " + strings.Join(parts, ", ")
	}
	return nativeTrajStatsValue(nativeTrajStatsRatio(float64(recurrent), float64(possible)), "ratio", details)
}

func nativeTrajStatsEntropyRate(trace map[string]any) map[string]any {
	symbols := nativeTrajStatsEventSymbols(trace)
	n := len(symbols)
	if n < 2 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than two events")
	}
	sequence, alphabetSize := nativeTrajStatsIndexSymbols(symbols)
	if alphabetSize < 2 {
		return nativeTrajStatsValue(0, "ratio", fmt.Sprintf("events=%d alphabetSize=%d; entropy is vacuously 0 with a single symbol", n, alphabetSize))
	}
	// Symbol ids follow first occurrence, but Map iteration in JavaScript follows
	// first occurrence as a predecessor, so record that order explicitly.
	type transitions struct {
		next   []int
		counts map[int]int
		total  int
	}
	var priorOrder []int
	byPrior := make(map[int]*transitions)
	for i := 1; i < n; i++ {
		prev, curr := sequence[i-1], sequence[i]
		entry := byPrior[prev]
		if entry == nil {
			entry = &transitions{counts: make(map[int]int)}
			byPrior[prev] = entry
			priorOrder = append(priorOrder, prev)
		}
		if _, ok := entry.counts[curr]; !ok {
			entry.next = append(entry.next, curr)
		}
		entry.counts[curr]++
		entry.total++
	}
	transitionCount := float64(n - 1)
	entropy := 0.0
	for _, prev := range priorOrder {
		entry := byPrior[prev]
		for _, curr := range entry.next {
			count := float64(entry.counts[curr])
			p := count / transitionCount
			entropy += float64(p * nativeTrajStatsLog2(float64(entry.total)/count))
		}
	}
	maxEntropy := nativeTrajStatsLog2(float64(alphabetSize))
	normalized := math.Max(0, math.Min(1, entropy/maxEntropy))
	details := fmt.Sprintf("events=%d alphabetSize=%d rawEntropyBits=%s maxEntropyBits=%s", n, alphabetSize, nativeTrajStatsToFixed4(entropy), nativeTrajStatsToFixed4(maxEntropy))
	return nativeTrajStatsValue(normalized, "ratio", details)
}

func nativeTrajStatsLempelZiv(trace map[string]any) map[string]any {
	symbols := nativeTrajStatsEventSymbols(trace)
	n := len(symbols)
	if n < 2 {
		return nativeTrajStatsNotApplicable("ratio", "not applicable: fewer than two events")
	}
	sequence, alphabetSize := nativeTrajStatsIndexSymbols(symbols)
	if alphabetSize < 2 {
		return nativeTrajStatsValue(0, "ratio", fmt.Sprintf("events=%d alphabetSize=%d; LZ76 complexity is vacuously 0 with a single repeated symbol", n, alphabetSize))
	}
	complexity, prefixLen, subSeqLen, maxSubSeqLen, pointer := 1, 1, 1, 1, 0
	for prefixLen+subSeqLen <= n {
		if sequence[pointer+subSeqLen-1] == sequence[prefixLen+subSeqLen-1] {
			subSeqLen++
			continue
		}
		maxSubSeqLen = max(subSeqLen, maxSubSeqLen)
		pointer++
		if pointer == prefixLen {
			complexity++
			prefixLen += maxSubSeqLen
			pointer, maxSubSeqLen = 0, 1
		}
		subSeqLen = 1
	}
	if subSeqLen != 1 {
		complexity++
	}
	upperBound := float64(n) / (nativeTrajStatsLog(float64(n)) / nativeTrajStatsLog(float64(alphabetSize)))
	normalized := math.Max(0, math.Min(1, float64(complexity)/upperBound))
	details := fmt.Sprintf("events=%d alphabetSize=%d rawComplexity=%d upperBound=%s", n, alphabetSize, complexity, nativeTrajStatsToFixed4(upperBound))
	return nativeTrajStatsValue(normalized, "ratio", details)
}

// nativeTrajStatsToFixed4 mirrors Number.prototype.toFixed(4), which rounds
// exact ties away from zero rather than to even.
func nativeTrajStatsToFixed4(value float64) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.Abs(value) >= 1e21 || math.IsInf(value, 0) {
		return nativeTrajStatsNumberString(value)
	}
	negative := value < 0
	scaled := new(big.Rat).SetFloat64(math.Abs(value))
	scaled.Mul(scaled, big.NewRat(10000, 1))
	scaled.Add(scaled, big.NewRat(1, 2))
	rounded := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	digits := rounded.String()
	if len(digits) < 5 {
		digits = strings.Repeat("0", 5-len(digits)) + digits
	}
	text := digits[:len(digits)-4] + "." + digits[len(digits)-4:]
	if negative && rounded.Sign() != 0 {
		return "-" + text
	}
	return text
}

// nativeTrajStatsLog2 ports FreeBSD e_log2.c, which V8 uses for Math.log2;
// Go's math.Log2 rounds differently. Explicit conversions prevent FMA fusion.
func nativeTrajStatsLog2(x float64) float64 {
	const (
		two54   = 1.80143985094819840000e+16
		ivln2hi = 1.44269504072144627571e+00
		ivln2lo = 1.67517131648865118353e-10
	)
	bits := math.Float64bits(x)
	hx := int32(bits >> 32)
	lx := uint32(bits)
	k := int32(0)
	if hx < 0x00100000 {
		if (hx&0x7fffffff)|int32(lx) == 0 {
			return math.Inf(-1)
		}
		if hx < 0 {
			return math.NaN()
		}
		k -= 54
		x *= two54
		hx = int32(math.Float64bits(x) >> 32)
	}
	if hx >= 0x7ff00000 {
		return x + x
	}
	if hx == 0x3ff00000 && lx == 0 {
		return 0
	}
	k += (hx >> 20) - 1023
	hx &= 0x000fffff
	i := (hx + 0x95f64) & 0x100000
	x = math.Float64frombits(uint64(uint32(hx|(i^0x3ff00000)))<<32 | (math.Float64bits(x) & 0xffffffff))
	k += i >> 20
	y := float64(k)
	f := x - 1.0
	hfsq := float64(0.5 * f * f)
	r := nativeTrajStatsKLog1p(f)
	hi := f - hfsq
	hi = math.Float64frombits(math.Float64bits(hi) &^ 0xffffffff)
	lo := float64(f-hi) - hfsq + r
	valHi := float64(hi * ivln2hi)
	valLo := float64(float64((lo+hi)*ivln2lo) + float64(lo*ivln2hi))
	w := y + valHi
	valLo += float64(y-w) + valHi
	valHi = w
	return valLo + valHi
}

func nativeTrajStatsKLog1p(f float64) float64 {
	const (
		lg1 = 6.666666666666735130e-01
		lg2 = 3.999999999940941908e-01
		lg3 = 2.857142874366239149e-01
		lg4 = 2.222219843214978396e-01
		lg5 = 1.818357216161805012e-01
		lg6 = 1.531383769920937332e-01
		lg7 = 1.479819860511658591e-01
	)
	s := f / (2.0 + f)
	z := float64(s * s)
	w := float64(z * z)
	t1 := float64(w * float64(lg2+float64(w*float64(lg4+float64(w*lg6)))))
	t2 := float64(z * float64(lg1+float64(w*float64(lg3+float64(w*float64(lg5+float64(w*lg7)))))))
	r := t2 + t1
	hfsq := float64(0.5 * f * f)
	return float64(s * float64(hfsq+r))
}

// nativeTrajStatsLogFused reports whether the host's Node.js build contracts
// fdlibm multiply-adds into FMA instructions (clang and gcc do on arm64).
var nativeTrajStatsLogFused = runtime.GOARCH == "arm64"

// nativeTrajStatsLog ports fdlibm e_log.c, which V8 uses for Math.log. Go's
// math.Log rounds differently, so the port mirrors the host's contraction.
func nativeTrajStatsLog(x float64) float64 {
	return nativeTrajStatsFdlibmLog(x, nativeTrajStatsLogFused)
}

func nativeTrajStatsFdlibmLog(x float64, fused bool) float64 {
	const (
		ln2Hi = 6.93147180369123816490e-01
		ln2Lo = 1.90821492927058770002e-10
		two54 = 1.80143985094819840000e+16
		lg1   = 6.666666666666735130e-01
		lg2   = 3.999999999940941908e-01
		lg3   = 2.857142874366239149e-01
		lg4   = 2.222219843214978396e-01
		lg5   = 1.818357216161805012e-01
		lg6   = 1.531383769920937332e-01
		lg7   = 1.479819860511658591e-01
	)
	fma := func(a, b, c float64) float64 {
		if fused {
			return math.FMA(a, b, c)
		}
		return float64(a*b) + c
	}
	bits := math.Float64bits(x)
	hx := int32(bits >> 32)
	lx := uint32(bits)
	k := int32(0)
	if hx < 0x00100000 {
		if (hx&0x7fffffff)|int32(lx) == 0 {
			return math.Inf(-1)
		}
		if hx < 0 {
			return math.NaN()
		}
		k -= 54
		x *= two54
		hx = int32(math.Float64bits(x) >> 32)
	}
	if hx >= 0x7ff00000 {
		return x + x
	}
	k += (hx >> 20) - 1023
	hx &= 0x000fffff
	i := (hx + 0x95f64) & 0x100000
	x = math.Float64frombits(uint64(uint32(hx|(i^0x3ff00000)))<<32 | (math.Float64bits(x) & 0xffffffff))
	k += i >> 20
	f := x - 1.0
	dk := float64(k)
	if (0x000fffff & (2 + hx)) < 3 {
		if f == 0 {
			if k == 0 {
				return 0
			}
			return fma(dk, ln2Hi, float64(dk*ln2Lo))
		}
		r := float64(float64(f*f) * fma(-0.33333333333333333, f, 0.5))
		if k == 0 {
			return f - r
		}
		return fma(dk, ln2Hi, -(fma(-dk, ln2Lo, r) - f))
	}
	s := f / (2.0 + f)
	z := float64(s * s)
	i = hx - 0x6147a
	w := float64(z * z)
	j := 0x6b851 - hx
	t1 := float64(w * fma(w, fma(w, lg6, lg4), lg2))
	t2 := float64(z * fma(w, fma(w, fma(w, lg7, lg5), lg3), lg1))
	i |= j
	r := t2 + t1
	if i > 0 {
		hfsq := float64(float64(0.5*f) * f)
		if k == 0 {
			return f - fma(-s, hfsq+r, hfsq)
		}
		return fma(dk, ln2Hi, -((hfsq - fma(s, hfsq+r, float64(dk*ln2Lo))) - f))
	}
	if k == 0 {
		return fma(-s, f-r, f)
	}
	return fma(dk, ln2Hi, -(fma(s, f-r, -float64(dk*ln2Lo)) - f))
}
