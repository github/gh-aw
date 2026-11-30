package cli

import (
	"fmt"
	"slices"
	"strings"
)

func applyModelRoutingRequests(summary *ModelRoutingSummary, requests []modelRoutingRecord, usageEntries []TokenUsageEntry) {
	if summary.RoutedCounts == nil {
		summary.RoutedCounts = make(map[string]int)
	}
	if summary.OutcomeCounts == nil {
		summary.OutcomeCounts = make(map[string]int)
	}
	for _, request := range requests {
		if summary.Schema == "" && request.Schema != "" {
			summary.Schema = request.Schema
		}
		normalizeLegacyEndpointDeviation(summary, &request)
		if request.Routed != "" {
			summary.RoutedCounts[request.Routed]++
		}
		if request.Outcome != "" {
			summary.OutcomeCounts[request.Outcome]++
		}
		if request.Routed == "deviated" && len(request.Deviations) > 0 {
			appendRoutingDeviation(summary, request, strings.Join(request.Deviations, ","))
		}
	}
	aggregateModelRoutingCosts(summary, requests, usageEntries)
}

func isAWFBefore02839(schema string) bool {
	var major, minor, patch int
	_, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(schema, "model-routing/"), "v"), "%d.%d.%d", &major, &minor, &patch)
	return err == nil && major == 0 && (minor < 28 || (minor == 28 && patch < 39))
}

func appendRoutingDeviation(summary *ModelRoutingSummary, request modelRoutingRecord, deviation string) {
	for i := range summary.Deviations {
		entry := &summary.Deviations[i]
		if entry.RequestedModel == request.RequestedModel && entry.RequestedEffort == request.RequestedEffort &&
			entry.SelectedModel == summary.SelectedModel && entry.SelectedEffort == summary.SelectedEffort && entry.Deviation == deviation {
			entry.Count++
			return
		}
	}
	summary.Deviations = append(summary.Deviations, ModelRoutingDeviation{
		RequestedModel: request.RequestedModel, RequestedEffort: request.RequestedEffort,
		SelectedModel: summary.SelectedModel, SelectedEffort: summary.SelectedEffort,
		Deviation: deviation, Count: 1,
	})
}

func aggregateModelRoutingCosts(summary *ModelRoutingSummary, requests []modelRoutingRecord, usageEntries []TokenUsageEntry) {
	requestKinds := make(map[string]string, len(requests))
	for _, request := range requests {
		normalizeLegacyEndpointDeviation(summary, &request)
		if request.RequestID == "" {
			continue
		}
		switch request.Routed {
		case "as_selected":
			requestKinds[request.RequestID] = "selected"
		case "deviated":
			requestKinds[request.RequestID] = "deviated"
		}
	}

	for _, entry := range tokenUsageEntriesWithCreditDeltas(usageEntries) {
		var bucket *ModelRoutingCost
		switch {
		case entry.Purpose == "routing_classification":
			bucket = &summary.ClassifierCost
		case requestKinds[entry.RequestID] == "selected":
			bucket = &summary.SelectedModelCost
		case requestKinds[entry.RequestID] == "deviated":
			bucket = &summary.DeviatedTrafficCost
		default:
			continue
		}
		bucket.Requests++
		bucket.InputTokens += entry.InputTokens
		bucket.OutputTokens += entry.OutputTokens
		bucket.CacheReadTokens += entry.CacheReadTokens
		bucket.CacheWriteTokens += entry.CacheWriteTokens
		delta := tokenUsageEntryCredits(entry)
		bucket.AIC += delta
	}
}

func normalizeLegacyEndpointDeviation(summary *ModelRoutingSummary, request *modelRoutingRecord) {
	// Before AWF v0.28.39 endpoint-only deviations still used the selected
	// route. Apply this same normalization to request counts and cost buckets.
	if request.Routed == "deviated" && slices.Equal(request.Deviations, []string{"endpoint"}) &&
		isAWFBefore02839(summary.Schema) {
		request.Routed = "as_selected"
		summary.EndpointOnlyDeviationNormalized = true
	}
}
