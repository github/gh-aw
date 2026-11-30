package cli

import (
	"slices"
	"strings"
)

type ModelRoutingLabels struct {
	TaskType       string `json:"task_type,omitempty"`
	Scope          string `json:"scope,omitempty"`
	TaskComplexity string `json:"task_complexity,omitempty"`
}

type ModelRoutingChoice struct {
	ID       string `json:"id,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

type ModelRoutingFailure struct {
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type ModelRoutingCost struct {
	Requests         int     `json:"requests"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	AIC              float64 `json:"aic"`
}

type ModelRoutingDeviation struct {
	RequestedModel  string `json:"requested_model,omitempty"`
	RequestedEffort string `json:"requested_effort,omitempty"`
	SelectedModel   string `json:"selected_model,omitempty"`
	SelectedEffort  string `json:"selected_effort,omitempty"`
	Deviation       string `json:"deviation,omitempty"`
	Count           int    `json:"count"`
}

type ModelRoutingAgentCost struct {
	AgentName       string   `json:"agent_name"`
	DisplayNames    []string `json:"display_names,omitempty"`
	AgentType       string   `json:"agent_type"`
	InstanceCount   int      `json:"instance_count"`
	CompletedCount  int      `json:"completed_count,omitempty"`
	FailedCount     int      `json:"failed_count,omitempty"`
	IncompleteCount int      `json:"incomplete_count,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	Models          []string `json:"models,omitempty"`
	ModelRoutingCost
}

type ModelRoutingSummary struct {
	Status                          string                  `json:"status"`
	Schema                          string                  `json:"schema,omitempty"`
	Objective                       string                  `json:"objective,omitempty"`
	ObjectiveMode                   string                  `json:"objective_mode,omitempty"`
	Provider                        string                  `json:"provider,omitempty"`
	Labels                          ModelRoutingLabels      `json:"labels"`
	Mode                            string                  `json:"mode,omitempty"`
	ClassifierModel                 string                  `json:"classifier_model,omitempty"`
	ClassifierEffort                string                  `json:"classifier_effort,omitempty"`
	ClassifierAttempts              int                     `json:"classifier_attempts,omitempty"`
	DegradedClassification          bool                    `json:"degraded_classification,omitempty"`
	DegradedReason                  string                  `json:"degraded_reason,omitempty"`
	SelectedID                      string                  `json:"selected_id,omitempty"`
	SelectedProvider                string                  `json:"selected_provider,omitempty"`
	SelectedModel                   string                  `json:"selected_model,omitempty"`
	SelectedEffort                  string                  `json:"selected_effort,omitempty"`
	WireModel                       string                  `json:"wire_model,omitempty"`
	Endpoint                        string                  `json:"endpoint,omitempty"`
	EffectiveEndpoint               string                  `json:"effective_endpoint,omitempty"`
	SelectedEndpoint                string                  `json:"selected_endpoint,omitempty"`
	TopChoices                      []ModelRoutingChoice    `json:"top_choices,omitempty"`
	RouterName                      string                  `json:"router_name,omitempty"`
	RouterVersion                   string                  `json:"router_version,omitempty"`
	SelectionSource                 string                  `json:"selection_source,omitempty"`
	FallbackReason                  string                  `json:"fallback_reason,omitempty"`
	FallbackTier                    string                  `json:"fallback_tier,omitempty"`
	LatencyMs                       int                     `json:"latency_ms,omitempty"`
	Failure                         *ModelRoutingFailure    `json:"failure,omitempty"`
	RoutedCounts                    map[string]int          `json:"routed_counts,omitempty"`
	OutcomeCounts                   map[string]int          `json:"outcome_counts,omitempty"`
	Deviations                      []ModelRoutingDeviation `json:"deviations,omitempty"`
	ClassifierCost                  ModelRoutingCost        `json:"classifier_cost"`
	SelectedModelCost               ModelRoutingCost        `json:"selected_model_cost"`
	DeviatedTrafficCost             ModelRoutingCost        `json:"deviated_traffic_cost"`
	MainAgentCost                   ModelRoutingCost        `json:"main_agent_cost,omitzero"`
	SubagentCosts                   []ModelRoutingAgentCost `json:"subagent_costs,omitempty"`
	Observation                     *RoutingObservation     `json:"observation,omitempty"`
	EndpointOnlyDeviationNormalized bool                    `json:"endpoint_only_deviation_normalized,omitempty"`
}

// RoutingObservation is the unified session's verdict on a routed run (T-UAS-094):
// whether its result counts as evidence about the selected pair, and if not, why.
type RoutingObservation struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

func analyzeModelRouting(runDir string) *ModelRoutingSummary {
	sessionRouting, _, sessionErr := readSessionModelRouting(runDir)
	if sessionErr != nil {
		tokenUsageSubagentLog.Printf("failed to read unified session model routing: %v", sessionErr)
	}
	routingPath := findModelRoutingFile(runDir)
	proxyEntries := tokenUsageEntriesForRun(runDir)
	var summary *ModelRoutingSummary
	fromSideLog := false
	hasFirewallProvenance := sessionRouting != nil && sessionRouting.FirewallSelection != nil && sessionRouting.FirewallSelection.SelectionSource != ""
	hasWorkflowProvenance := sessionRouting != nil && sessionRouting.modelRouting() != nil && sessionRouting.modelRouting().SelectionSource != ""
	hasUnifiedProvenance := hasFirewallProvenance || hasWorkflowProvenance
	if hasUnifiedProvenance {
		summary = &ModelRoutingSummary{Status: "not_routed"}
	} else if routingPath != "" {
		summary = parseModelRoutingFile(routingPath, proxyEntries)
		fromSideLog = true
	} else if sessionRouting != nil && (sessionRouting.modelRouting() != nil || sessionRouting.FirewallSelection != nil) {
		summary = &ModelRoutingSummary{Status: "not_routed"}
	}
	summary = applyAwInfoModelRouting(summary, runDir)
	applySessionModelRouting(summary, sessionRouting)
	if !fromSideLog && summary != nil && sessionRouting != nil {
		if len(sessionRouting.FirewallRequests) > 0 {
			applyModelRoutingRequests(summary, sessionRouting.FirewallRequests, proxyEntries)
		} else if routingPath != "" {
			if sideRequests := readSideLogRequestsIfMatchingSelection(routingPath, summary); len(sideRequests) > 0 {
				applyModelRoutingRequests(summary, sideRequests, proxyEntries)
			} else if len(proxyEntries) > 0 {
				applyModelRoutingRequests(summary, nil, proxyEntries)
			}
		} else if len(proxyEntries) > 0 && (sessionRouting.FirewallSelection != nil || hasWorkflowProvenance) {
			applyModelRoutingRequests(summary, nil, proxyEntries)
		}
	}
	_, _, agents, found, err := readSessionSubagentModelsDetailed(runDir)
	if summary != nil && err == nil && found {
		models := make([]string, 0, len(proxyEntries))
		for _, entry := range proxyEntries {
			models = appendUnique(models, entry.Model)
		}

		agentSummary := &TokenUsageSummary{AgentUsage: mergeAgentUsageByDefinition(resolveAgentUsageModels(agents, newModelIdentityResolver(runDir), models...))}
		matchPiAgentUsageCredits(agentSummary, proxyEntries, newModelIdentityResolver(runDir))
		applyAgentUsageToModelRouting(summary, agentSummary.AgentUsage)
	}
	return summary
}

func applyAgentUsageToModelRouting(summary *ModelRoutingSummary, agents []AgentUsageBreakdown) {
	for _, agent := range agents {
		cost := ModelRoutingCost{
			Requests: agent.Requests, InputTokens: agent.InputTokens, OutputTokens: agent.OutputTokens,
			CacheReadTokens: agent.CacheReadTokens, CacheWriteTokens: agent.CacheWriteTokens, AIC: agent.AIC,
		}
		if agent.AgentType == "main" {
			summary.MainAgentCost = cost
			continue
		}
		models := append([]string(nil), agent.ServedModels...)
		slices.Sort(models)
		displayNames := append([]string(nil), agent.DisplayNames...)
		slices.Sort(displayNames)
		summary.SubagentCosts = append(summary.SubagentCosts, ModelRoutingAgentCost{
			AgentName: agent.AgentName, DisplayNames: displayNames, AgentType: agent.AgentType, InstanceCount: agent.InstanceCount,
			CompletedCount: agent.CompletedCount, FailedCount: agent.FailedCount,
			IncompleteCount: agent.IncompleteCount, Effort: agent.Effort, Models: models, ModelRoutingCost: cost,
		})
	}
	slices.SortFunc(summary.SubagentCosts, func(a, b ModelRoutingAgentCost) int {
		return strings.Compare(a.AgentName, b.AgentName)
	})
}

func tokenUsageEntriesForRun(runDir string) []TokenUsageEntry {
	entries, err := readUnifiedTokenUsageEntries(runDir)
	if err != nil {
		tokenUsageSubagentLog.Printf("failed to read unified firewall token usage: %v", err)
		return nil
	}
	if len(entries) > 0 {
		return entries
	}
	rawPath := findTokenUsageFile(runDir)
	if rawPath == "" {
		return entries
	}
	entries, _, err = scanTokenUsageEntries(rawPath)
	if err != nil {
		tokenUsageSubagentLog.Printf("failed to read raw firewall token usage: %v", err)
		return nil
	}
	return entries
}
