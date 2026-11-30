package cli

import "path/filepath"

func applyAwInfoModelRouting(routing *ModelRoutingSummary, runDir string) *ModelRoutingSummary {
	if runDir == "" {
		return routing
	}
	awInfoPath := findAwInfoPath(runDir)
	if filepath.Clean(awInfoPath) == filepath.Join(runDir, "agent", "aw_info.json") {
		return routing
	}
	awInfo, err := parseAwInfo(awInfoPath, false)
	if err != nil {
		return routing
	}
	return applyAwInfoModelRoutingInfo(routing, awInfo)
}

func applyAwInfoModelRoutingInfo(routing *ModelRoutingSummary, awInfo *AwInfo) *ModelRoutingSummary {
	if awInfo == nil || awInfo.ModelRouting == nil {
		return routing
	}
	if routing == nil {
		routing = &ModelRoutingSummary{Status: awInfo.ModelRouting.Status}
	} else {
		copy := *routing
		routing = &copy
	}
	routing.EffectiveEndpoint = awInfo.ModelRouting.Endpoint
	routing.SelectedEndpoint = awInfo.ModelRouting.SelectedEndpoint
	return routing
}

//nolint:largefunc // Preserve the existing source precedence during the file split.
func applySessionModelRouting(summary *ModelRoutingSummary, session *sessionModelRoutingAttribution) {
	if summary == nil || session == nil {
		return
	}
	summary.Observation = session.Observation
	hasFirewallProvenance := session.FirewallSelection != nil && session.FirewallSelection.SelectionSource != ""
	if sel := session.FirewallSelection; sel != nil {
		applySessionFirewallSelection(summary, sel)
	}
	if hasFirewallProvenance && session.FirewallFailure != nil {
		failure := *session.FirewallFailure
		summary.Status = "failed"
		summary.Failure = &failure
	}
	routing := session.modelRouting()
	if routing == nil {
		return
	}
	if routing.Status != "" {
		summary.Status = routing.Status
	}
	if routing.Endpoint != "" {
		summary.EffectiveEndpoint = routing.Endpoint
	}
	if routing.SelectedEndpoint != "" {
		summary.SelectedEndpoint = routing.SelectedEndpoint
	}
	if routing.FailureCode != "" && summary.Failure == nil {
		summary.Failure = &ModelRoutingFailure{Code: routing.FailureCode}
	}
	if hasFirewallProvenance {
		return
	}
	if routing.SelectionSource != "" {
		// When workflow.info carries explicit provenance without a firewall selection
		// event, apply its selection metadata as an authoritative unit.
		summary.SelectionSource = routing.SelectionSource
		summary.FallbackReason = routing.FallbackReason
		summary.FallbackTier = routing.FallbackTier
		summary.Provider = routing.Provider
		summary.WireModel = routing.WireModel
		summary.SelectedModel = firstNonEmpty(routing.Model, routing.WireModel)
		summary.SelectedEffort = routing.Effort
		summary.Mode = routing.Mode
		summary.SelectedID = routing.SelectedID
		summary.RouterVersion = routing.RouterVersion
		return
	}
	if routing.WireModel != "" {
		summary.WireModel = routing.WireModel
	}
	if summary.SelectedModel == "" {
		summary.SelectedModel = firstNonEmpty(routing.Model, routing.WireModel)
	}
	if routing.Effort != "" && summary.SelectedEffort == "" {
		summary.SelectedEffort = routing.Effort
	}
	if routing.Mode != "" && summary.Mode == "" {
		summary.Mode = routing.Mode
	}
	if routing.SelectedID != "" && summary.SelectedID == "" {
		summary.SelectedID = routing.SelectedID
	}
	if routing.RouterVersion != "" && summary.RouterVersion == "" {
		summary.RouterVersion = routing.RouterVersion
	}
	if summary.SelectionSource != "router" {
		if routing.FallbackReason != "" && summary.FallbackReason == "" {
			summary.FallbackReason = routing.FallbackReason
		}
		if routing.FallbackTier != "" && summary.FallbackTier == "" {
			summary.FallbackTier = routing.FallbackTier
		}
	}
}

//nolint:largefunc // Keep explicit clearing distinct from legacy backfill.
func applySessionFirewallSelection(summary *ModelRoutingSummary, sel *sessionFirewallModelRoutingSelection) {
	if summary.Status == "" || summary.Status == "not_routed" {
		summary.Status = "selected"
	}
	// When the unified session carries explicit selection provenance, apply the
	// entire selection as a coherent unit so contradictory side-log fields cannot
	// leak into the provenance-bearing unified record.
	if sel.SelectionSource != "" {
		summary.SelectionSource = sel.SelectionSource
		summary.FallbackReason = sel.FallbackReason
		summary.FallbackTier = sel.FallbackTier
		if sel.Schema != "" {
			summary.Schema = sel.Schema
		}
		if sel.Objective != nil {
			summary.Objective = sel.Objective.Goal
			summary.ObjectiveMode = sel.Objective.Mode
		} else {
			summary.Objective = ""
			summary.ObjectiveMode = ""
		}
		summary.Provider = sel.Provider
		if sel.Labels != nil {
			summary.Labels = *sel.Labels
		} else {
			summary.Labels = ModelRoutingLabels{}
		}
		summary.Mode = sel.Mode
		summary.ClassifierModel = sel.ClassifierModel
		summary.ClassifierEffort = sel.ClassifierEffort
		summary.ClassifierAttempts = sel.ClassifierAttempts
		summary.DegradedClassification = sel.DegradedClassification
		summary.DegradedReason = sel.DegradedReason
		summary.SelectedID = sel.SelectedID
		summary.SelectedProvider = sel.SelectedProvider
		summary.SelectedModel = sel.SelectedModel
		summary.SelectedEffort = sel.SelectedEffort
		summary.WireModel = sel.WireModel
		summary.Endpoint = sel.Endpoint
		if sel.Router != nil {
			summary.RouterName = sel.Router.Name
			summary.RouterVersion = sel.Router.Version
		} else {
			summary.RouterName = ""
			summary.RouterVersion = ""
		}
		summary.LatencyMs = sel.LatencyMs
		if len(sel.RankedChoices) > 0 {
			summary.TopChoices = topModelRoutingChoices(sel.RankedChoices)
		} else {
			summary.TopChoices = nil
		}
		return
	}
	if sel.FallbackReason != "" {
		summary.FallbackReason = sel.FallbackReason
	}
	if sel.FallbackTier != "" {
		summary.FallbackTier = sel.FallbackTier
	}
	if summary.Schema == "" {
		summary.Schema = sel.Schema
	}
	if sel.Objective != nil {
		if summary.Objective == "" {
			summary.Objective = sel.Objective.Goal
		}
		if summary.ObjectiveMode == "" {
			summary.ObjectiveMode = sel.Objective.Mode
		}
	}
	if summary.Provider == "" {
		summary.Provider = sel.Provider
	}
	if sel.Labels != nil && summary.Labels == (ModelRoutingLabels{}) {
		summary.Labels = *sel.Labels
	}
	if summary.Mode == "" {
		summary.Mode = sel.Mode
	}
	if summary.ClassifierModel == "" {
		summary.ClassifierModel = sel.ClassifierModel
	}
	if summary.ClassifierEffort == "" {
		summary.ClassifierEffort = sel.ClassifierEffort
	}
	if summary.ClassifierAttempts == 0 {
		summary.ClassifierAttempts = sel.ClassifierAttempts
	}
	if !summary.DegradedClassification && sel.DegradedClassification {
		summary.DegradedClassification = sel.DegradedClassification
	}
	if summary.DegradedReason == "" {
		summary.DegradedReason = sel.DegradedReason
	}
	if summary.SelectedID == "" {
		summary.SelectedID = sel.SelectedID
	}
	if summary.SelectedProvider == "" {
		summary.SelectedProvider = sel.SelectedProvider
	}
	if summary.SelectedModel == "" {
		summary.SelectedModel = sel.SelectedModel
	}
	if summary.SelectedEffort == "" {
		summary.SelectedEffort = sel.SelectedEffort
	}
	if summary.WireModel == "" {
		summary.WireModel = sel.WireModel
	}
	if summary.Endpoint == "" {
		summary.Endpoint = sel.Endpoint
	}
	if sel.Router != nil {
		if summary.RouterName == "" {
			summary.RouterName = sel.Router.Name
		}
		if summary.RouterVersion == "" {
			summary.RouterVersion = sel.Router.Version
		}
	}
	if summary.LatencyMs == 0 {
		summary.LatencyMs = sel.LatencyMs
	}
	if len(summary.TopChoices) == 0 && len(sel.RankedChoices) > 0 {
		summary.TopChoices = topModelRoutingChoices(sel.RankedChoices)
	}
}
