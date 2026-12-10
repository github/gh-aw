package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
)

var nativeContextEfficiencyGraderIDs = []string{
	"peak-context-tokens",
	"mean-context-tokens",
	"p95-context-tokens",
	"total-conversation-tokens",
	"context-depth-work",
	"output-weighted-context-depth",
	"context-window-utilization",
	"context-growth-rate",
}

func gradeNativeContextEfficiency(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	events, err := decodeNativeContextEvents(payload)
	if err != nil {
		return nil, err
	}
	evidence := collectNativeContextEvidence(events)
	observed := grader.Config["evidence-mode"] == "observed"
	switch grader.ID {
	case "total-conversation-tokens", "context-growth-rate":
		return gradeNativeContextSegments(grader.ID, evidence), nil
	case "peak-context-tokens", "mean-context-tokens", "p95-context-tokens",
		"context-depth-work", "output-weighted-context-depth", "context-window-utilization":
		rows := evidence.Inferences
		if observed {
			rows = evidence.ObservedInferences
			if evidence.SourceIncomplete {
				rows = nil
			}
		}
		return gradeNativeContextCalls(grader.ID, rows, observed), nil
	default:
		return nil, fmt.Errorf("unsupported native context efficiency grader %q", grader.ID)
	}
}

func nativeContextMeasurement(value any, reason string) map[string]any {
	if value == nil {
		return map[string]any{"value": nil, "message": reason}
	}
	return map[string]any{"value": value}
}

func gradeNativeContextCalls(id string, rows []nativeContextInference, observed bool) map[string]any {
	var inputs []int64
	var sumInputs, work, totalOutput big.Int
	var finals, workCalls, capacities int
	var peak int64
	var utilization float64
	for _, row := range rows {
		if row.Input != nil {
			inputs = append(inputs, *row.Input)
			sumInputs.Add(&sumInputs, big.NewInt(*row.Input))
		}
		final := nativeContextFinalTokens(row.Input, row.Output)
		if final != nil {
			finals++
			peak = max(peak, *final)
			if capacity := nativeContextToken(row.Data["contextWindowTokens"]); capacity != nil && *capacity > 0 {
				capacities++
				utilization = max(utilization, float64(*final)/float64(*capacity))
			}
		}
		if row.Input != nil && row.Output != nil {
			workCalls++
			n := big.NewInt(*row.Output)
			var depth, triangle big.Int
			depth.Mul(big.NewInt(*row.Input), n)
			triangle.Mul(n, big.NewInt(*row.Output-1)).Rsh(&triangle, 1)
			work.Add(&work, depth.Add(&depth, &triangle))
			totalOutput.Add(&totalOutput, n)
		}
	}

	coverageReason := ""
	switch {
	case rows == nil:
		coverageReason = "Complete, nonconflicting inference telemetry is unavailable."
	case len(rows) == 0:
		coverageReason = "No inference calls were recorded."
	}
	callsReason := contextFallbackReason(coverageReason, "Actual input or output tokens are unavailable for one or more calls.")
	inputsReason := contextFallbackReason(coverageReason, "Actual cached-inclusive input tokens are unavailable for one or more calls.")
	measure := func(value any, sampleSize int, interpretation, reason string) map[string]any {
		if observed {
			return nativeContextObservedMeasurement(value, sampleSize, interpretation)
		}
		if sampleSize != len(rows) {
			value = nil
		}
		return nativeContextMeasurement(value, reason)
	}
	switch id {
	case "peak-context-tokens":
		if len(rows) == 0 {
			return measure(nil, finals, "lower-bound", callsReason)
		}
		return measure(peak, finals, "lower-bound", callsReason)
	case "mean-context-tokens", "p95-context-tokens":
		var value any
		if len(inputs) > 0 {
			if id == "mean-context-tokens" {
				value = nativeContextBigFloat(&sumInputs) / float64(len(inputs))
			} else {
				slices.Sort(inputs)
				value = inputs[int(math.Ceil(0.95*float64(len(inputs))))-1]
			}
		}
		return measure(value, len(inputs), "sample-statistic", inputsReason)
	case "context-depth-work":
		var value any
		reason := callsReason
		if rows != nil && workCalls == len(rows) {
			reason = "The integer work total exceeds safe JSON numeric precision."
		}
		if (rows != nil || observed) && work.IsInt64() && work.Int64() <= nativeMaxSafeCount {
			value = work.Int64()
		}
		return measure(value, workCalls, "lower-bound", reason)
	case "output-weighted-context-depth":
		var value any
		reason := callsReason
		if rows != nil && workCalls == len(rows) {
			reason = "No output tokens were generated."
		}
		if totalOutput.Sign() > 0 {
			value = nativeContextBigFloat(&work) / nativeContextBigFloat(&totalOutput)
		}
		return measure(value, workCalls, "sample-statistic", reason)
	default: // context-window-utilization
		reason := contextFallbackReason(coverageReason, "Actual context size or effective model capacity is unavailable for one or more calls.")
		if len(rows) == 0 {
			return measure(nil, capacities, "lower-bound", reason)
		}
		return measure(utilization, capacities, "lower-bound", reason)
	}
}

func contextFallbackReason(preferred, fallback string) string {
	if preferred != "" {
		return preferred
	}
	return fallback
}

func nativeContextBigFloat(n *big.Int) float64 {
	value, _ := n.Float64()
	return value
}

func gradeNativeContextSegments(id string, evidence nativeContextEvidence) map[string]any {
	type segmentKey struct {
		scope nativeContextScope
		id    string
	}
	type segmentEnd struct{ input, final *int64 }
	current := make(map[nativeContextScope]string)
	lastSeen := make(map[nativeContextScope]string)
	lastBySegment := make(map[segmentKey]segmentEnd)
	valid := evidence.TaskInferences != nil
	allGrowthInputs := valid
	var growth big.Int
	var transitions, transitionIndex int
	applyTransition := func(transition nativeContextSegmentTransition) {
		active := current[transition.scope]
		if !nativeContextIdentity(transition.scope.agent) || !nativeContextIdentity(transition.scope.conversation) ||
			!nativeContextIdentity(transition.before) || !nativeContextIdentity(transition.after) ||
			transition.before == transition.after || (active != "" && active != transition.before) {
			valid = false
			return
		}
		current[transition.scope] = transition.after
	}
	for _, row := range evidence.TaskInferences {
		for transitionIndex < len(evidence.segmentTransitions) && evidence.segmentTransitions[transitionIndex].index < row.Index {
			applyTransition(evidence.segmentTransitions[transitionIndex])
			transitionIndex++
		}
		if row.Input == nil {
			allGrowthInputs = false
		}
		segment := nativeString(row.Data["segmentId"])
		if !nativeContextIdentity(segment) {
			valid = false
			continue
		}
		scope := nativeContextScope{row.AgentID, row.ConversationID}
		if active := current[scope]; active == "" {
			current[scope] = segment
		} else if active != segment {
			valid = false
		}
		key := segmentKey{scope, segment}
		if previous, ok := lastBySegment[key]; ok {
			if lastSeen[scope] != segment {
				valid = false
			}
			if previous.input != nil && row.Input != nil {
				growth.Add(&growth, big.NewInt(*row.Input-*previous.input))
				transitions++
			}
		}
		lastSeen[scope] = segment
		lastBySegment[key] = segmentEnd{row.Input, nativeContextFinalTokens(row.Input, row.Output)}
	}
	for _, transition := range evidence.segmentTransitions[transitionIndex:] {
		applyTransition(transition)
	}

	if id == "context-growth-rate" {
		var value any
		if valid && allGrowthInputs && transitions > 0 {
			value = nativeContextBigFloat(&growth) / float64(transitions)
		}
		return nativeContextMeasurement(value, "Comparable consecutive task calls within explicit context segments are unavailable.")
	}
	const reason = "Explicit context segment boundaries or final segment token counts are unavailable."
	var count int64
	if valid {
		for _, end := range lastBySegment {
			if end.final == nil {
				return nativeContextMeasurement(nil, reason)
			}
			count = addNativeReceiptCounts(count, *end.final)
			if count == nativeUnknownCount {
				return nativeContextMeasurement(nil, reason)
			}
		}
		return nativeContextMeasurement(count, "")
	}
	return nativeContextMeasurement(nil, reason)
}
