package cli

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestModelRoutingFirewallSelectionPrecedence(t *testing.T) {
	for _, tt := range []struct {
		name        string
		source      string
		wantModel   string
		wantEffort  string
		wantLabels  ModelRoutingLabels
		wantChoices int
	}{
		{"explicit provenance clears stale fields", "fallback", "", "", ModelRoutingLabels{}, 0},
		{"legacy selection backfills only", "", "side-model", "high", ModelRoutingLabels{TaskType: "side"}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			summary := &ModelRoutingSummary{
				SelectedModel: "side-model", SelectedEffort: "high",
				Labels:     ModelRoutingLabels{TaskType: "side"},
				TopChoices: []ModelRoutingChoice{{Model: "side-model"}},
			}
			applySessionFirewallSelection(summary, &sessionFirewallModelRoutingSelection{SelectionSource: tt.source})
			if summary.SelectedModel != tt.wantModel || summary.SelectedEffort != tt.wantEffort ||
				summary.Labels != tt.wantLabels || len(summary.TopChoices) != tt.wantChoices {
				t.Fatalf("unexpected merged selection: %+v", summary)
			}
		})
	}
}

func TestModelRoutingEndpointDeviationAccountingBoundary(t *testing.T) {
	for _, tt := range []struct {
		schema     string
		normalized bool
	}{
		{"model-routing/v0.28.38", true},
		{"model-routing/v0.28.39", false},
		{"model-routing/unknown", false},
	} {
		t.Run(tt.schema, func(t *testing.T) {
			summary := &ModelRoutingSummary{Schema: tt.schema, SelectedModel: "selected"}
			requests := []modelRoutingRecord{
				{RequestID: "one", Routed: "deviated", Deviations: []string{"endpoint"}, Outcome: "completed"},
				{RequestID: "no-usage", Routed: "as_selected"},
			}

			usage := []TokenUsageEntry{
				{RequestID: "one", AICreditsThisResponse: json.RawMessage("1.25")},
				{RequestID: "unmatched", AICreditsThisResponse: json.RawMessage("8")},
			}
			applyModelRoutingRequests(summary, requests, usage)
			if summary.EndpointOnlyDeviationNormalized != tt.normalized {
				t.Fatalf("unexpected normalization: %+v", summary)
			}
			if tt.normalized {
				if summary.RoutedCounts["as_selected"] != 2 || summary.SelectedModelCost.Requests != 1 || summary.SelectedModelCost.AIC != 1.25 || summary.DeviatedTrafficCost.Requests != 0 {
					t.Fatalf("legacy counts and costs disagree: %+v", summary)
				}
			} else if summary.RoutedCounts["as_selected"] != 1 || summary.RoutedCounts["deviated"] != 1 || summary.DeviatedTrafficCost.Requests != 1 || summary.DeviatedTrafficCost.AIC != 1.25 || summary.SelectedModelCost.Requests != 0 {
				t.Fatalf("current counts and costs disagree: %+v", summary)
			}
		})
	}
}

func TestRollupPreparedModelRoutingSummaries(t *testing.T) {
	if got := rollupModelRoutingSummaries([]*ModelRoutingSummary{nil, {Status: "not_routed"}}); got != nil {
		t.Fatalf("empty routing should not produce a summary: %+v", got)
	}
	selected := &ModelRoutingSummary{
		Status: "selected", SelectedModel: "model", SelectionSource: "router",
		RoutedCounts:   map[string]int{"as_selected": 2, "deviated": 1},
		ClassifierCost: ModelRoutingCost{AIC: 0.5}, SelectedModelCost: ModelRoutingCost{AIC: 1},
		MainAgentCost: ModelRoutingCost{Requests: 1, InputTokens: 10},
	}
	fallback := &ModelRoutingSummary{
		Status: "selected", SelectedModel: "model", SelectionSource: "fallback",
		FallbackReason: "unavailable", FallbackTier: "fast",
		RoutedCounts:        map[string]int{"deviated": 1},
		DeviatedTrafficCost: ModelRoutingCost{AIC: 2},
	}
	forward := rollupModelRoutingSummaries([]*ModelRoutingSummary{selected, nil, fallback, selected})
	reverse := rollupModelRoutingSummaries([]*ModelRoutingSummary{selected, fallback, nil, selected})
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatalf("rollup changed with input order: forward=%+v reverse=%+v", forward, reverse)
	}
	if forward.TotalRequests != 7 || forward.DeviatedRequests != 3 || forward.ClassifierAIC != 1 ||
		forward.MainAgentCost.Requests != 2 || forward.MainAgentCost.InputTokens != 20 {
		t.Fatalf("unexpected rollup totals: %+v", forward)
	}
	if len(forward.Routes) != 2 || forward.Routes[0].SelectionSource != "fallback" ||
		forward.Routes[0].FallbackTier != "fast" || forward.Routes[0].TotalAIC != 2 ||
		forward.Routes[1].SelectionSource != "router" || forward.Routes[1].RunCount != 2 ||
		forward.Routes[1].TotalAIC != 3 {
		t.Fatalf("unexpected route grouping: %+v", forward.Routes)
	}
}
