package cli

import "strings"

type effectiveModelAttribution struct {
	Model           string
	RequestedModel  string
	Effort          string
	Tier            string
	SelectionSource string
	ResolutionCause string
	RoutingStatus   string
}

func resolveEffectiveModelAttribution(runDir string, info *AwInfo, routing *ModelRoutingSummary, usage *TokenUsageSummary) effectiveModelAttribution {
	sessionRouting, found, err := readSessionModelRouting(runDir)
	if err != nil {
		tokenUsageSubagentLog.Printf("failed to read unified session model routing: %v", err)
	}
	return resolveEffectiveModelAttributionWithSession(info, sessionRouting, found, routing, usage)
}

//nolint:largefunc // Keep the existing attribution precedence together during the file split.
func resolveEffectiveModelAttributionWithSession(info *AwInfo, sessionRouting *sessionModelRoutingAttribution, foundSession bool, routing *ModelRoutingSummary, usage *TokenUsageSummary) effectiveModelAttribution {
	var result effectiveModelAttribution
	info, mainResolution := mergeSessionModelRouting(info, sessionRouting, foundSession)
	if info == nil && mainResolution == nil {
		return result
	}
	if info != nil {
		result.RequestedModel, _, _ = strings.Cut(info.RequestedModel, "?")
		if result.RequestedModel == "" && info.ModelSelection != nil {
			result.RequestedModel, _, _ = strings.Cut(info.ModelSelection.ConfiguredModel, "?")
		}
		if info.ModelRouting != nil {
			result.RoutingStatus = info.ModelRouting.Status
			result.Effort = firstNonEmpty(info.ModelRouting.AppliedEffort, info.ModelRouting.Effort)
		}
	}
	if routing != nil {
		if result.RoutingStatus == "" || result.RoutingStatus == "not_routed" {
			result.RoutingStatus = routing.Status
		}
		if result.Effort == "" {
			result.Effort = routing.SelectedEffort
		}
	}
	if info != nil {
		if result.RequestedModel == "" && (info.ModelRouting != nil || (routing != nil && routing.Status != "" && routing.Status != "not_routed")) {
			result.RequestedModel = info.Model
		}
		// A router model value (for example router/economy) is what the workflow requested;
		// show it next to the model the router picked.
		if requested := info.requestedRouterValue(); requested != "" {
			result.RequestedModel = requested
		}
	}

	primaryModel := primaryTokenUsageModel(usage)
	routingActive := (info != nil && info.ModelRouting != nil && info.ModelRouting.Status != "" && info.ModelRouting.Status != "not_routed") ||
		(routing != nil && routing.Status != "" && routing.Status != "not_routed")
	var selection *AwInfoModelSelection
	if info != nil {
		selection = info.ModelSelection
	}
	hasObservedModel := (selection != nil && (selection.Status == "observed" || selection.Status == "substituted" || selection.Status == "unavailable")) ||
		(info != nil && info.FallbackModel != "")
	switch {
	case selection != nil && selection.Status == "unavailable":
		result.Model = ""
	case selection != nil && selection.Status == "substituted":
		result.Model = selection.EffectiveModel
	case info != nil && info.FallbackModel != "":
		result.Model = info.FallbackModel
	case selection != nil && selection.Status == "observed":
		result.Model = selection.EffectiveModel
	case info != nil && info.ModelRouting != nil && info.ModelRouting.Status == "selected":
		result.Model = firstNonEmpty(info.ModelRouting.WireModel, info.ModelRouting.Model)
	case routing != nil && routing.Status == "selected":
		result.Model = firstNonEmpty(routing.WireModel, routing.SelectedModel)
	case primaryModel != "" && routingActive && result.RoutingStatus == "selected":
		result.Model = primaryModel
	case !routingActive && info != nil:
		result.Model = info.Model
	}
	if !routingActive && mainResolution != nil {
		applyMainModelResolutionAttribution(&result, info, selection, hasObservedModel, mainResolution)
	}
	return result
}

func applyMainModelResolutionAttribution(result *effectiveModelAttribution, info *AwInfo, selection *AwInfoModelSelection, hasObservedModel bool, mainResolution *sessionModelResolutionRecord) {
	if result.RequestedModel == "" && mainResolution.ConfiguredModel != "" {
		result.RequestedModel, _, _ = strings.Cut(mainResolution.ConfiguredModel, "?")
	}
	// Suppress the workflow.info model -> requestedModel fallback when the main
	// model.resolution explicitly recorded an omitted model (configured_model: ""),
	// while preserving any distinct authored request metadata.
	if mainResolution.ConfiguredModel == "" &&
		info != nil && info.requestedRouterValue() == "" &&
		(selection == nil || selection.ConfiguredModel == "") &&
		strings.EqualFold(result.RequestedModel, info.Model) {
		result.RequestedModel = ""
	}
	if mainResolution.Status == "failed" {
		result.ResolutionCause = mainResolution.Cause
		result.SelectionSource = mainResolution.SelectionSource
		if !hasObservedModel {
			result.Model = ""
		}
		return
	}
	if !hasObservedModel && (result.Model == "" || strings.EqualFold(result.Model, "auto") || mainResolution.SelectionSource == "tier_fallback" || mainResolution.ConfiguredModel == "") {
		result.Model = mainResolution.ResolvedModel
	}
	// Only attach resolution provenance (effort, tier, selection_source) when it
	// describes the effective model rather than an earlier model replaced by
	// runtime substitution or fallback retry.
	if !hasObservedModel || strings.EqualFold(result.Model, mainResolution.ResolvedModel) {
		if result.Effort == "" && mainResolution.Effort != "" {
			result.Effort = mainResolution.Effort
		}
		result.Tier = mainResolution.Tier
		result.SelectionSource = mainResolution.SelectionSource
	}
}

func mergeSessionModelRoutingAwInfo(runDir string, info *AwInfo) *AwInfo {
	sessionRouting, found, err := readSessionModelRouting(runDir)
	if err != nil {
		tokenUsageSubagentLog.Printf("failed to read unified session model routing: %v", err)
	}
	merged, _ := mergeSessionModelRouting(info, sessionRouting, found)
	return merged
}

func mergeSessionModelRouting(info *AwInfo, sessionRouting *sessionModelRoutingAttribution, found bool) (*AwInfo, *sessionModelResolutionRecord) {
	if sessionRouting == nil {
		return info, nil
	}
	if !found {
		return info, sessionRouting.MainModelResolution
	}
	var sessionInfo AwInfo
	if info != nil {
		sessionInfo = *info
	}
	if workflowInfo := sessionRouting.WorkflowInfo; workflowInfo != nil {
		if workflowInfo.EngineID != "" {
			sessionInfo.EngineID = workflowInfo.EngineID
		}
		if workflowInfo.Model != "" || workflowInfo.ModelSelection != nil {
			sessionInfo.Model = workflowInfo.Model
		}
		if workflowInfo.ModelSelection != nil {
			sessionInfo.ModelSelection = workflowInfo.ModelSelection.awInfo()
		}
		if workflowInfo.RequestedModel != "" {
			sessionInfo.RequestedModel = workflowInfo.RequestedModel
		}
		if workflowInfo.FallbackModel != "" {
			sessionInfo.FallbackModel = workflowInfo.FallbackModel
		}
	}
	if modelRouting := sessionRouting.modelRouting(); modelRouting != nil {
		sessionInfo.ModelRouting = modelRouting
	}
	if sessionRouting.ModelConfig != nil {
		sessionInfo.ModelConfig = sessionRouting.ModelConfig
	}
	return &sessionInfo, sessionRouting.MainModelResolution
}

func primaryTokenUsageModel(usage *TokenUsageSummary) string {
	if usage == nil {
		return ""
	}
	bestModel := ""
	bestAIC := float64(-1)
	for model, details := range usage.ByModel {
		if details == nil || model == "" || model == "unknown" {
			continue
		}
		if details.AIC > bestAIC || (details.AIC == bestAIC && (bestModel == "" || model < bestModel)) {
			bestModel = model
			bestAIC = details.AIC
		}
	}
	return bestModel
}
