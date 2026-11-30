package cli

import (
	"slices"
	"strings"
)

type modelRoutingRouteKey struct {
	taskType, scope, complexity, mode, model, effort, routerVersion string
	selectionSource, fallbackReason, fallbackTier                   string
	endpoint, effectiveEndpoint, selectedEndpoint                   string
}

type modelRoutingRouteTotals struct {
	count          int
	aic            float64
	explicitRouter int
}

func buildModelRoutingLogsSummary(runs []ProcessedRun) *ModelRoutingLogsSummary {
	routings := make([]*ModelRoutingSummary, 0, len(runs))
	for _, run := range runs {
		routings = append(routings, prepareModelRoutingRun(run))
	}
	return rollupModelRoutingSummaries(routings)
}

func prepareModelRoutingRun(run ProcessedRun) *ModelRoutingSummary {
	hadPrecomputedRouting := run.ModelRouting != nil
	routing := applyAwInfoModelRouting(run.ModelRouting, run.Run.LogsPath)
	if sessionRouting, _, err := readSessionModelRouting(run.Run.LogsPath); err != nil {
		tokenUsageSubagentLog.Printf("failed to read unified session model routing: %v", err)
	} else if sessionRouting != nil && (sessionRouting.modelRouting() != nil || sessionRouting.FirewallSelection != nil) {
		if routing == nil {
			routing = &ModelRoutingSummary{}
		} else {
			routingCopy := *routing
			routing = &routingCopy
		}
		applySessionModelRouting(routing, sessionRouting)
		if !hadPrecomputedRouting && sessionRouting.FirewallSelection != nil && len(sessionRouting.FirewallRequests) > 0 {
			applyModelRoutingRequests(routing, sessionRouting.FirewallRequests, tokenUsageEntriesForRun(run.Run.LogsPath))
		}
	}
	return routing
}

func rollupModelRoutingSummaries(routings []*ModelRoutingSummary) *ModelRoutingLogsSummary {
	totals := make(map[modelRoutingRouteKey]modelRoutingRouteTotals)
	subagentTotals := make(map[string]ModelRoutingAgentCost)
	result := &ModelRoutingLogsSummary{}
	for _, routing := range routings {
		if routing == nil {
			continue
		}
		result.EndpointOnlyNormalized = result.EndpointOnlyNormalized || routing.EndpointOnlyDeviationNormalized
		result.ClassifierAIC += routing.ClassifierCost.AIC
		addModelRoutingCost(&result.MainAgentCost, routing.MainAgentCost)
		addModelRoutingSubagentTotals(subagentTotals, routing.SubagentCosts)
		requests := 0
		for _, count := range routing.RoutedCounts {
			requests += count
		}
		result.TotalRequests += requests
		result.DeviatedRequests += routing.RoutedCounts["deviated"]
		if routing.Status != "selected" || routing.SelectedModel == "" {
			continue
		}
		routeSource := normalizedRouteSelectionSource(routing.SelectionSource)
		fallbackReason, fallbackTier := "", ""
		if routeSource == "fallback" {
			fallbackReason = routing.FallbackReason
			fallbackTier = routing.FallbackTier
		}
		key := modelRoutingRouteKey{
			routing.Labels.TaskType, routing.Labels.Scope, routing.Labels.TaskComplexity,
			routing.Mode, routing.SelectedModel, routing.SelectedEffort, routing.RouterVersion,
			routeSource, fallbackReason, fallbackTier,
			routing.Endpoint, routing.EffectiveEndpoint, routing.SelectedEndpoint,
		}
		route := totals[key]
		route.count++
		if routing.SelectionSource == "router" {
			route.explicitRouter++
		}
		route.aic += routing.ClassifierCost.AIC + routing.SelectedModelCost.AIC + routing.DeviatedTrafficCost.AIC
		totals[key] = route
	}
	if len(totals) == 0 && result.TotalRequests == 0 && result.ClassifierAIC == 0 && result.MainAgentCost.Requests == 0 && len(subagentTotals) == 0 {
		return nil
	}
	appendModelRoutingSubagentCosts(result, subagentTotals)
	appendModelRoutingRouteSummaries(result, totals)
	if result.TotalRequests > 0 {
		result.DeviatedTrafficShare = float64(result.DeviatedRequests) / float64(result.TotalRequests)
	}
	return result
}

func addModelRoutingSubagentTotals(totals map[string]ModelRoutingAgentCost, agents []ModelRoutingAgentCost) {
	for _, agent := range agents {
		key := agent.AgentName + "\x00" + agent.Effort
		total := totals[key]
		if total.AgentName == "" {
			total.AgentName = agent.AgentName
			total.AgentType = agent.AgentType
			total.Effort = agent.Effort
		}
		total.InstanceCount += agent.InstanceCount
		total.CompletedCount += agent.CompletedCount
		total.FailedCount += agent.FailedCount
		total.IncompleteCount += agent.IncompleteCount
		total.Models = appendUniqueStrings(total.Models, agent.Models...)
		total.DisplayNames = appendUniqueStrings(total.DisplayNames, agent.DisplayNames...)
		addModelRoutingCost(&total.ModelRoutingCost, agent.ModelRoutingCost)
		totals[key] = total
	}
}

func appendModelRoutingSubagentCosts(summary *ModelRoutingLogsSummary, totals map[string]ModelRoutingAgentCost) {
	for _, cost := range totals {
		slices.Sort(cost.Models)
		slices.Sort(cost.DisplayNames)
		summary.SubagentCosts = append(summary.SubagentCosts, cost)
	}
	slices.SortFunc(summary.SubagentCosts, func(a, b ModelRoutingAgentCost) int {
		if order := strings.Compare(a.AgentName, b.AgentName); order != 0 {
			return order
		}
		return strings.Compare(a.Effort, b.Effort)
	})
}

func appendModelRoutingRouteSummaries(summary *ModelRoutingLogsSummary, totals map[modelRoutingRouteKey]modelRoutingRouteTotals) {
	for key, route := range totals {
		selectionSource := key.selectionSource
		if selectionSource == "" && route.explicitRouter == route.count {
			selectionSource = "router"
		}
		summary.Routes = append(summary.Routes, ModelRoutingRouteSummary{
			TaskType: key.taskType, Scope: key.scope, Complexity: key.complexity, Mode: key.mode,
			Model: key.model, Effort: key.effort, RouterVersion: key.routerVersion,
			SelectionSource: selectionSource, FallbackReason: key.fallbackReason, FallbackTier: key.fallbackTier,
			Endpoint: key.endpoint, EffectiveEndpoint: key.effectiveEndpoint, SelectedEndpoint: key.selectedEndpoint,
			RunCount: route.count, TotalAIC: route.aic, AverageAIC: route.aic / float64(route.count),
		})
	}
	slices.SortFunc(summary.Routes, func(left, right ModelRoutingRouteSummary) int {
		leftKey := strings.Join([]string{left.TaskType, left.Scope, left.Complexity, left.Mode, left.Model, left.Effort, left.RouterVersion, left.SelectionSource, left.FallbackReason, left.FallbackTier, left.Endpoint, left.EffectiveEndpoint, left.SelectedEndpoint}, "\x00")
		rightKey := strings.Join([]string{right.TaskType, right.Scope, right.Complexity, right.Mode, right.Model, right.Effort, right.RouterVersion, right.SelectionSource, right.FallbackReason, right.FallbackTier, right.Endpoint, right.EffectiveEndpoint, right.SelectedEndpoint}, "\x00")
		return strings.Compare(leftKey, rightKey)
	})
}

func addModelRoutingCost(total *ModelRoutingCost, next ModelRoutingCost) {
	total.Requests += next.Requests
	total.InputTokens += next.InputTokens
	total.OutputTokens += next.OutputTokens
	total.CacheReadTokens += next.CacheReadTokens
	total.CacheWriteTokens += next.CacheWriteTokens
	total.AIC += next.AIC
}

func appendUniqueStrings(values []string, next ...string) []string {
	for _, value := range next {
		if value != "" && !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	return values
}
