package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/scanfindings"
)

// renderJSON outputs the audit data as JSON
func renderJSON(data AuditData) error {
	auditReportLog.Print("Rendering audit report as JSON")
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(data)
}

// renderConsole outputs the audit data in a compact, high-density format optimized
// for agentic readability. Each line carries maximum information with minimal decoration.
func renderConsole(data AuditData, logsPath string) {
	auditReportLog.Print("Rendering compact audit report to console")
	renderConsoleOverview(data)
	renderConsoleComparison(data.Comparison)
	renderConsoleFingerprint(data.BehaviorFingerprint)
	renderConsoleMetrics(data.Metrics)
	renderConsoleRetries(data.Retries)
	if data.Ledger != nil {
		if data.Ledger.TransactionsAdded != nil {
			fmt.Fprintf(os.Stderr, "  ledger: transactions_added=%d\n", *data.Ledger.TransactionsAdded)
		}
		if data.Ledger.Compaction != nil {
			compaction := data.Ledger.Compaction
			replacement := "none"
			if compaction.Replacement != nil && *compaction.Replacement != "" {
				replacement = *compaction.Replacement
			}
			fmt.Fprintf(os.Stderr, "    compaction: before=%d after=%d selected=%d records=%d replacement=%s retired=%d changed=%t\n",
				compaction.Before, compaction.After, compaction.Selected, compaction.Records, replacement, compaction.Retired, compaction.Changed)
		}
	}
	renderConsoleSession(data.SessionAnalysis)
	if err := renderContinuationRequests(os.Stderr, data.ContinuationRequests); err != nil {
		auditReportLog.Printf("Failed to render continuation requests: %v", err)
	}
	renderConsoleTokenUsage(data.FirewallTokenUsage)
	renderConsoleDetectionModelUsage(data.DetectionModelUsage)
	renderConsoleModelRouting(data.ModelRouting)
	renderConsoleModelResolution(data.EngineConfig)
	renderConsoleModelCatalog(data.ModelCatalog, data.EngineConfig)
	renderConsoleModelEndpointMismatches(data.ModelEndpointMismatches)
	renderConsoleGitHubAPIUsage(data.GitHubRateLimitUsage)
	renderConsoleJobs(data.Jobs)
	renderConsolePrompt(data.PromptAnalysis)
	renderConsoleActionableSections(data)
	renderConsoleOperationalSections(data)
	renderConsolePolicyAndExperiments(data)
	renderConsoleEvidenceSearch(data.EvidenceSearch)
	renderConsoleDependencyEvidence(data.DependencyEvidence)
	renderConsoleLogsPath(logsPath)
}

func renderConsoleDependencyEvidence(observations *[]AuditDependencyObservation) {
	if observations == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "  dependency evidence:")
	for _, observation := range *observations {
		encoded, err := json.Marshal(observation)
		if err == nil {
			fmt.Fprintln(os.Stderr, "    "+string(encoded))
		}
	}
}

func renderConsoleModelEndpointMismatches(mismatches []ModelEndpointMismatch) {
	for _, mismatch := range mismatches {
		fmt.Fprintf(os.Stderr, "  model_endpoint_mismatch: phase=%s configured_model=%s resolved_model=%s wire_api=%s wire_api_source=%s supported_endpoints=%s\n",
			safeModelRoutingText(mismatch.Phase), safeModelRoutingText(mismatch.ConfiguredModel),
			safeModelRoutingText(mismatch.ResolvedModel), safeModelRoutingText(mismatch.WireAPI),
			safeModelRoutingText(mismatch.WireAPISource), safeModelRoutingText(strings.Join(mismatch.SupportedEndpoints, ", ")))
		if mismatch.Model != "" || mismatch.Endpoint != "" {
			fmt.Fprintf(os.Stderr, "    model=%s endpoint=%s\n", safeModelRoutingText(mismatch.Model), safeModelRoutingText(mismatch.Endpoint))
		}
		fmt.Fprintf(os.Stderr, "    detail: %s\n    fix: %s\n", safeModelRoutingText(mismatch.Detail), safeModelRoutingText(mismatch.Fix))
	}
}

func renderConsoleOverview(data AuditData) {
	fmt.Fprintf(os.Stderr, "%s %s | %s | %s | %s\n",
		renderConsoleStatusIcon(data.Overview.Conclusion),
		data.Overview.WorkflowName,
		data.Overview.Conclusion,
		data.Overview.Duration,
		data.Overview.URL,
	)
	fmt.Fprintf(os.Stderr, "  run=%d branch=%s event=%s engine=%s\n",
		data.Overview.RunID,
		data.Overview.Branch,
		data.Overview.Event,
		renderConsoleEngineInfo(data.EngineConfig),
	)
	if data.EngineConfig != nil && data.EngineConfig.Split != nil {
		fmt.Fprintf(os.Stderr, "  split: %s\n", data.EngineConfig.Split.summary())
	}
}

func renderConsoleStatusIcon(conclusion string) string {
	switch conclusion {
	case "failure":
		return "❌"
	case "cancelled":
		return "⚠️"
	default:
		return "✅"
	}
}

func renderConsoleEngineInfo(engineConfig *AuditEngineConfig) string {
	if engineConfig == nil {
		return ""
	}
	parts := []string{engineConfig.EngineID}
	if engineConfig.Model != "" {
		parts = append(parts, engineConfig.Model)
	}
	if engineConfig.Version != "" {
		parts = append(parts, "v"+engineConfig.Version)
	}
	return strings.Join(parts, "/")
}

func renderConsoleComparison(comparison *AuditComparisonData) {
	if comparison == nil || !comparison.BaselineFound {
		return
	}
	compLine := "  comparison:"
	if comparison.Classification != nil {
		compLine += " " + comparison.Classification.Label
	}
	if comparison.Baseline != nil {
		compLine += fmt.Sprintf(" vs baseline %d", comparison.Baseline.RunID)
	}
	if comparison.Recommendation != nil && comparison.Recommendation.Action != "" {
		compLine += " | " + comparison.Recommendation.Action
	}
	if comparison.Delta != nil && comparison.Delta.ModelRouting != nil && comparison.Delta.ModelRouting.Changed {
		compLine += " | model route changed: " + formatAuditComparisonRoute(comparison.Delta.ModelRouting.Before) +
			" -> " + formatAuditComparisonRoute(comparison.Delta.ModelRouting.After)
	}
	fmt.Fprintln(os.Stderr, compLine)
}

func formatAuditComparisonRoute(route *AuditComparisonRoute) string {
	if route == nil {
		return "unavailable"
	}
	value := safeModelRoutingText(route.Model)
	if route.Effort != "" {
		value += ":" + safeModelRoutingText(route.Effort)
	}
	if route.Mode != "" {
		value += " mode=" + safeModelRoutingText(route.Mode)
	}
	if route.RouterVersion != "" {
		value += " router=" + safeModelRoutingText(route.RouterVersion)
	}
	if route.SelectionSource == "fallback" {
		value += " selection_source=fallback"
		if route.FallbackReason != "" {
			value += " fallback_reason=" + safeModelRoutingText(route.FallbackReason)
		}
		if route.FallbackTier != "" {
			value += " fallback_tier=" + safeModelRoutingText(route.FallbackTier)
		}
	}
	if route.EffectiveEndpoint != "" {
		value += " effective_endpoint=" + safeModelRoutingText(route.EffectiveEndpoint)
	}
	if route.SelectedEndpoint != "" {
		value += " selected_endpoint=" + safeModelRoutingText(route.SelectedEndpoint)
	}
	return value
}

func renderConsoleFingerprint(fingerprint *BehaviorFingerprint) {
	if fingerprint == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "  fingerprint: %s/%s/%s/%s/%s\n",
		fingerprint.ExecutionStyle,
		fingerprint.ToolBreadth,
		fingerprint.ActuationStyle,
		fingerprint.ResourceProfile,
		fingerprint.DispatchMode,
	)
}

func renderConsoleMetrics(metrics MetricsData) {
	line := fmt.Sprintf("  metrics: errors=%d warnings=%d", metrics.ErrorCount, metrics.WarningCount)
	if metrics.SubagentFailureCount > 0 {
		line += fmt.Sprintf(" subagent_failures=%d", metrics.SubagentFailureCount)
	}
	if metrics.Turns > 0 {
		line += fmt.Sprintf(" turns=%d", metrics.Turns)
	}
	if metrics.TokenUsage > 0 {
		line += " tokens=" + console.FormatNumber(metrics.TokenUsage)
	}
	if metrics.AIC > 0 {
		line += fmt.Sprintf(" aic=%.2f", metrics.AIC)
	}
	if metrics.WorkingSet != nil && metrics.WorkingSet.RebuildFactor != nil {
		line += fmt.Sprintf(" working-set-rebuild=%.2f×", *metrics.WorkingSet.RebuildFactor)
	}
	if metrics.ActionMinutes > 0 {
		line += fmt.Sprintf(" action_min=%.0f", metrics.ActionMinutes)
	}
	fmt.Fprintln(os.Stderr, line)
	if friction := frictionSummaryLine(metrics.Friction); friction != "" {
		fmt.Fprintln(os.Stderr, "  friction: "+friction)
	}
}

func renderConsoleSession(session *SessionAnalysis) {
	if session == nil {
		return
	}
	line := "  session:"
	if session.WallTime != "" {
		line += " wall=" + session.WallTime
	}
	if session.TurnCount > 0 {
		line += fmt.Sprintf(" turns=%d", session.TurnCount)
	}
	if session.TokensPerMinute > 0 {
		line += fmt.Sprintf(" tok/min=%.0f", session.TokensPerMinute)
	}
	if session.TimeoutDetected {
		line += " TIMEOUT"
	}
	if session.NoopCount > 0 {
		line += fmt.Sprintf(" noops=%d", session.NoopCount)
	}
	if session.ContinuationRequestCount == nil {
		line += " continuation_requests=unavailable"
	} else {
		line += fmt.Sprintf(" continuation_requests=%d", *session.ContinuationRequestCount)
	}
	fmt.Fprintln(os.Stderr, line)
}

func renderConsoleTokenUsage(tokenUsage *TokenUsageSummary) {
	if tokenUsage == nil || tokenUsage.TotalRequests == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "  tokens: in=%s out=%s cache_read=%s reqs=%d steering=%s\n",
		console.FormatNumber(tokenUsage.TotalInputTokens),
		console.FormatNumber(tokenUsage.TotalOutputTokens),
		console.FormatNumber(tokenUsage.TotalCacheReadTokens),
		tokenUsage.TotalRequests,
		console.FormatNumber(tokenUsage.TotalSteeringEvents),
	)
	if len(tokenUsage.AgentUsage) > 0 {
		fmt.Fprintln(os.Stderr, "  agent_usage:")
		fmt.Fprintln(os.Stderr, "    agent | instances | outcome (completed/failed/incomplete) | requests | tokens (in/out) | credits | effort")
		for _, agent := range tokenUsage.AgentUsage {
			fmt.Fprintf(os.Stderr, "    %s %s | %d | %d/%d/%d | %d | %s/%s | %.3f | %s\n",
				agent.AgentType, safeModelRoutingText(agentNameWithDisplayNames(agent.AgentName, agent.DisplayNames)), agent.InstanceCount,
				agent.CompletedCount, agent.FailedCount, agent.IncompleteCount, agent.Requests,
				console.FormatNumber(agent.InputTokens), console.FormatNumber(agent.OutputTokens),
				agent.AIC, safeModelRoutingText(agent.Effort))
		}
	}
	if len(tokenUsage.Warnings) > 0 {
		fmt.Fprintln(os.Stderr, "  token_usage_warnings:")
		for _, warning := range tokenUsage.Warnings {
			fmt.Fprintf(os.Stderr, "    %s\n", warning)
		}
	}
}

func renderConsoleModelResolution(engine *AuditEngineConfig) {
	if engine == nil || (engine.ModelSelectionSource == "" && engine.ModelTier == "" && engine.ModelResolutionCause == "") {
		return
	}
	if engine.ModelResolutionCause != "" {
		line := "  model_resolution: status=failed cause=" + engine.ModelResolutionCause
		if engine.ModelSelectionSource != "" {
			line += " selection_source=" + engine.ModelSelectionSource
		}
		fmt.Fprintln(os.Stderr, safeModelRoutingText(line))
		return
	}
	line := "  model_resolution:"
	if engine.Model != "" {
		line += " selected=" + engine.Model
		if engine.ModelEffort != "" {
			line += ":" + engine.ModelEffort
		}
	}
	if engine.ModelTier != "" {
		line += " tier=" + engine.ModelTier
	}
	if engine.ModelSelectionSource != "" {
		line += " selection_source=" + engine.ModelSelectionSource
	}
	fmt.Fprintln(os.Stderr, safeModelRoutingText(line))
}

func renderConsoleModelRouting(routing *ModelRoutingSummary) {
	if routing == nil {
		return
	}
	renderConsoleModelRoutingSelection(routing)
	renderConsoleModelRoutingRequests(routing)
	if routing.Failure != nil {
		fmt.Fprintf(os.Stderr, "    failure: code=%s detail=%s\n",
			safeModelRoutingText(routing.Failure.Code), safeModelRoutingText(routing.Failure.Detail))
	}
	if observation := routing.Observation; observation != nil {
		line := "    observation: outcome=" + observation.Outcome
		if observation.Reason != "" {
			line += " reason=" + observation.Reason
		}
		fmt.Fprintln(os.Stderr, safeModelRoutingText(line))
	}
	fmt.Fprintf(os.Stderr, "    cost_aic: classifier=%.3f selected_model=%.3f deviated=%.3f\n",
		routing.ClassifierCost.AIC, routing.SelectedModelCost.AIC, routing.DeviatedTrafficCost.AIC)
	if routing.MainAgentCost.Requests > 0 || routing.MainAgentCost.AIC > 0 {
		fmt.Fprintf(os.Stderr, "    main_agent_cost: requests=%d input=%d output=%d aic=%.3f\n",
			routing.MainAgentCost.Requests, routing.MainAgentCost.InputTokens,
			routing.MainAgentCost.OutputTokens, routing.MainAgentCost.AIC)
	}
	for _, agent := range routing.SubagentCosts {
		fmt.Fprintf(os.Stderr, "    subagent_cost: %s effort=%s requests=%d failed=%d aic=%.3f\n",
			safeModelRoutingText(agentNameWithDisplayNames(agent.AgentName, agent.DisplayNames)), safeModelRoutingText(agent.Effort),
			agent.Requests, agent.FailedCount, agent.AIC)
	}
}

func renderConsoleModelRoutingSelection(routing *ModelRoutingSummary) {
	line := "  model_routing: status=" + routing.Status
	if routing.Objective != "" {
		line += " objective=" + routing.Objective
		if routing.ObjectiveMode != "" {
			line += " mode=" + routing.ObjectiveMode
		}
	}
	if routing.SelectedModel != "" {
		line += " selected=" + routing.SelectedModel
		if routing.SelectedEffort != "" {
			line += ":" + routing.SelectedEffort
		}
	}
	if routing.Endpoint != "" {
		line += " endpoint=" + routing.Endpoint
	}
	if routing.EffectiveEndpoint != "" {
		line += " effective_endpoint=" + safeModelRoutingText(routing.EffectiveEndpoint)
	}
	if routing.SelectedEndpoint != "" {
		line += " selected_endpoint=" + safeModelRoutingText(routing.SelectedEndpoint)
	}
	if routing.RouterName != "" {
		line += " router=" + routing.RouterName
		if routing.RouterVersion != "" {
			line += "@" + routing.RouterVersion
		}
	}
	if routing.SelectionSource == "fallback" {
		line += " selection_source=fallback"
		if routing.FallbackReason != "" {
			line += " fallback_reason=" + safeModelRoutingText(routing.FallbackReason)
		}
		if routing.FallbackTier != "" {
			line += " fallback_tier=" + safeModelRoutingText(routing.FallbackTier)
		}
	}
	if routing.LatencyMs > 0 {
		line += fmt.Sprintf(" latency=%dms", routing.LatencyMs)
	}
	fmt.Fprintln(os.Stderr, safeModelRoutingText(line))
	if routing.Labels.TaskType != "" || routing.Labels.Scope != "" || routing.Labels.TaskComplexity != "" || routing.Mode != "" {
		fmt.Fprintf(os.Stderr, "    labels: task_type=%s scope=%s complexity=%s mode=%s\n",
			safeModelRoutingText(routing.Labels.TaskType), safeModelRoutingText(routing.Labels.Scope),
			safeModelRoutingText(routing.Labels.TaskComplexity), safeModelRoutingText(routing.Mode))
	}
	if routing.ClassifierModel != "" {
		fmt.Fprintf(os.Stderr, "    classifier: %s effort=%s attempts=%d\n",
			safeModelRoutingText(routing.ClassifierModel), safeModelRoutingText(routing.ClassifierEffort), routing.ClassifierAttempts)
	}
	if routing.DegradedClassification {
		fmt.Fprintf(os.Stderr, "    degraded_classification: %t reason=%s\n",
			routing.DegradedClassification, safeModelRoutingText(routing.DegradedReason))
	}
	if len(routing.TopChoices) > 0 {
		choices := make([]string, 0, len(routing.TopChoices))
		for _, choice := range routing.TopChoices {
			choices = append(choices, strings.TrimSpace(strings.Join([]string{
				choice.Model, choice.Effort,
			}, ":")))
		}
		fmt.Fprintln(os.Stderr, "    top_choices: "+safeModelRoutingText(strings.Join(choices, ", ")))
	}
}

func renderConsoleModelRoutingRequests(routing *ModelRoutingSummary) {
	if len(routing.RoutedCounts) > 0 || len(routing.OutcomeCounts) > 0 {
		fmt.Fprintf(os.Stderr, "    requests: routed=%s outcome=%s\n",
			formatModelRoutingCounts(routing.RoutedCounts), formatModelRoutingCounts(routing.OutcomeCounts))
	}
	for _, deviation := range routing.Deviations {
		fmt.Fprintf(os.Stderr, "    deviation: requested=%s:%s selected=%s:%s cause=%s count=%d\n",
			safeModelRoutingText(deviation.RequestedModel), safeModelRoutingText(deviation.RequestedEffort),
			safeModelRoutingText(deviation.SelectedModel), safeModelRoutingText(deviation.SelectedEffort),
			safeModelRoutingText(deviation.Deviation), deviation.Count)
	}
	if routing.EndpointOnlyDeviationNormalized {
		fmt.Fprintln(os.Stderr, "    endpoint-only deviations from AWF before v0.28.39 are counted as selected-model traffic")
	}
}

func formatModelRoutingCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", safeModelRoutingText(key), counts[key]))
	}
	return strings.Join(parts, ",")
}

// agentNameWithDisplayNames renders an agent definition name followed by the
// display names chosen for its instances, for example "explore (cost-table-explorer)".
func agentNameWithDisplayNames(name string, displayNames []string) string {
	if len(displayNames) == 0 {
		return name
	}
	return name + " (" + strings.Join(displayNames, ", ") + ")"
}

func safeModelRoutingText(value string) string {
	return strings.Map(func(char rune) rune {
		switch char {
		case '\r':
			return ' '
		case '\n':
			return ' '
		case '\t':
			return ' '
		default:
			if unicode.IsControl(char) {
				return -1
			}
			return char
		}
	}, value)
}

func renderConsoleGitHubAPIUsage(rateLimit *GitHubRateLimitUsage) {
	if rateLimit == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "  github_api: calls=%s quota=%s/%s\n",
		console.FormatNumber(rateLimit.TotalRequestsMade),
		console.FormatNumber(rateLimit.CoreConsumed),
		console.FormatNumber(rateLimit.CoreLimit),
	)
}

func renderConsoleJobs(jobs []JobData) {
	if len(jobs) == 0 {
		return
	}
	allPassed := true
	jobParts := make([]string, 0, len(jobs))
	for _, job := range jobs {
		if job.Conclusion != "success" && job.Conclusion != "skipped" {
			allPassed = false
		}
		jobParts = append(jobParts, fmt.Sprintf("%s:%s", job.Name, job.Duration))
	}
	if allPassed {
		fmt.Fprintf(os.Stderr, "  jobs: %d/%d passed [%s]\n", len(jobs), len(jobs), strings.Join(jobParts, " "))
		return
	}
	fmt.Fprintln(os.Stderr, "  jobs:")
	for _, job := range jobs {
		fmt.Fprintf(os.Stderr, "    %s %s (%s) %s\n", renderConsoleJobIcon(job.Conclusion), job.Name, job.Duration, job.Conclusion)
	}
}

func renderConsoleJobIcon(conclusion string) string {
	switch conclusion {
	case "failure":
		return "✗"
	case "skipped":
		return "○"
	case "cancelled":
		return "⊘"
	default:
		return "✓"
	}
}

func renderConsolePrompt(promptAnalysis *PromptAnalysis) {
	if promptAnalysis == nil {
		return
	}
	line := fmt.Sprintf("  prompt: %s chars", console.FormatNumber(promptAnalysis.PromptSize))
	if promptAnalysis.PromptFile != "" {
		line += " file=" + promptAnalysis.PromptFile
	}
	fmt.Fprintln(os.Stderr, line)
}

func renderConsoleActionableSections(data AuditData) {
	renderConsoleFindings(filterActionableFindings(data.KeyFindings))
	renderConsoleAssessments(data.AgenticAssessments)
	renderConsoleRecommendations(filterActionableRecommendations(data.Recommendations))
	renderConsoleInsights(filterActionableInsights(data.ObservabilityInsights))
	renderConsoleErrors(data.Errors)
	renderConsoleWarnings(data.Warnings)
}

func renderConsoleFindings(findings []AuditFinding) {
	if len(findings) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  findings:")
	for _, finding := range findings {
		fmt.Fprintf(os.Stderr, "    [%s] %s: %s\n", strings.ToUpper(finding.Severity.String()), finding.Title, finding.Description)
		if finding.PlaybookURL != "" {
			fmt.Fprintf(os.Stderr, "      Playbook: %s\n", finding.PlaybookURL)
		}
	}
}

func renderConsoleAssessments(assessments []AgenticAssessment) {
	if len(assessments) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  assessments:")
	for _, assessment := range assessments {
		line := fmt.Sprintf("    [%s] %s", strings.ToUpper(assessment.Severity), assessment.Summary)
		if assessment.Evidence != "" {
			line += " | " + assessment.Evidence
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleRecommendations(recommendations []Recommendation) {
	if len(recommendations) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  recommendations:")
	for _, recommendation := range recommendations {
		fmt.Fprintf(os.Stderr, "    [%s] %s — %s\n", strings.ToUpper(recommendation.Priority), recommendation.Action, recommendation.Reason)
	}
}

func renderConsoleInsights(insights []ObservabilityInsight) {
	if len(insights) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  insights:")
	for _, insight := range insights {
		line := fmt.Sprintf("    [%s] %s", strings.ToUpper(insight.Severity), insight.Title)
		if insight.Evidence != "" {
			line += " | " + insight.Evidence
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleErrors(errors []ValidationIssue) {
	if len(errors) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  errors:")
	for _, err := range errors {
		if err.File != "" && err.Line > 0 {
			fmt.Fprintf(os.Stderr, "    %s:%d: %s\n", filepath.Base(err.File), err.Line, err.Message)
			continue
		}
		fmt.Fprintf(os.Stderr, "    %s\n", err.Message)
	}
}

func renderConsoleWarnings(warnings []ValidationIssue) {
	if len(warnings) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  warnings:")
	for _, warning := range warnings {
		fmt.Fprintf(os.Stderr, "    %s\n", warning.Message)
	}
}

func renderConsoleOperationalSections(data AuditData) {
	if err := renderDurableSession(os.Stderr, data.DurableSession); err != nil {
		auditReportLog.Printf("Failed to render durable session evidence: %v", err)
	}
	renderConsoleWorkQueue(data.WorkQueue)
	renderConsoleSkillActivations(data.SkillActivations)
	renderConsoleGatewaySteeringEvents(data.GatewaySteeringEvents)
	renderConsoleSteeringNotices(data.SteeringNotices, data.SteeringNoticesUnavailable)
	renderConsoleSteeringDeliveries(data.SteeringDeliveries)
	renderConsoleMissingTools(data.MissingTools)
	renderConsoleMCPFailures(data.MCPFailures)
	renderCompactMCPHealth(data.MCPServerHealth)
	renderConsoleSafeOutputs(data.SafeOutputSummary)
	renderConsoleCreatedItems(data.CreatedItems)
	renderConsoleToolUsage(data.ToolUsage)
	renderConsoleMCPToolUsage(data.MCPToolUsage)
	renderConsoleFriction(data.Friction)
	if data.FirewallAnalysis != nil && data.FirewallAnalysis.TotalRequests > 0 {
		renderCompactFirewall(data.FirewallAnalysis)
	}

}

// renderConsoleFriction prints the per-driver breakdown and the individual
// friction events behind the aggregate friction line.
func renderConsoleFriction(friction *FrictionCostSummary) {
	if friction == nil || len(friction.Drivers) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  friction_drivers:")
	for _, driver := range friction.Drivers {
		line := fmt.Sprintf("    source=%s driver=%s occurrences=%d counted=%d state=%s",
			frictionSourceLabel(driver.Source), driver.Driver, driver.Occurrences, driver.CountedOccurrences, driver.State)
		if cost := frictionCostDetails(driver.Cost, driver.State); cost != "" {
			line += " " + cost
		}
		if driver.SuppressedOccurrences > 0 {
			line += fmt.Sprintf(" deduped=%d", driver.SuppressedOccurrences)
		}
		fmt.Fprintln(os.Stderr, line)
	}
	if len(friction.Events) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  friction_events:")
	for i, event := range friction.Events {
		if i >= maxConsoleFrictionEvents {
			fmt.Fprintf(os.Stderr, "    ... %d more events\n", len(friction.Events)-maxConsoleFrictionEvents)
			break
		}
		line := fmt.Sprintf("    source=%s driver=%s: %s x%d counted=%d state=%s",
			frictionSourceLabel(event.Source), event.Driver, event.Label, event.Occurrences, event.CountedOccurrences, event.State)
		aicState := event.State
		if event.DimensionStates != nil && event.DimensionStates["aic"] != "" {
			aicState = event.DimensionStates["aic"]
		}
		if cost := frictionCostDetails(event.Cost, aicState); cost != "" {
			line += " " + cost
		}
		if event.SuppressedBy != "" {
			line += " suppressed-by=" + event.SuppressedBy
		}
		if event.Timestamp != "" {
			line += " (" + event.Timestamp + ")"
		}
		fmt.Fprintln(os.Stderr, line)
	}
	if friction.EventsTruncated {
		fmt.Fprintln(os.Stderr, "    (event list truncated during measurement)")
	}
}

func frictionSourceLabel(source string) string {
	if source == "" {
		return "unknown"
	}
	return source
}

func frictionCostDetails(cost FrictionCost, aicState string) string {
	var parts []string
	switch aicState {
	case FrictionStateMeasured, FrictionStateCausal, FrictionStateStatistical:
		parts = append(parts, "aic="+formatAICValue(cost.AIC))
	}
	parts = append(parts, frictionCostDimensionParts(cost)...)
	return strings.Join(parts, " ")
}

func renderConsoleGatewaySteeringEvents(events []GatewaySteeringEvent) {
	if len(events) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  gateway_steering_events:")
	for _, event := range events {
		line := fmt.Sprintf("    %s: %s", sanitizeControlChars(event.Type), sanitizeControlChars(event.Message))
		if event.Trigger == steeringTriggerLittleLeft {
			line += " [little left]"
		}
		if event.Conversation != "" {
			line += " conversation=" + sanitizeControlChars(event.Conversation)
		}
		if event.Timestamp != "" {
			line += " (" + sanitizeControlChars(event.Timestamp) + ")"
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleSteeringNotices(notices []SteeringNotice, unavailable bool) {
	if unavailable {
		fmt.Fprintln(os.Stderr, "  steering_notices: unavailable (unified session could not be read)")
		return
	}
	if len(notices) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  steering_notices:")
	for _, notice := range notices {
		line := fmt.Sprintf("    %s %d%%", sanitizeControlChars(notice.Type), notice.Threshold)
		if notice.RequestID != "" {
			line += " request_id=" + sanitizeControlChars(notice.RequestID)
		}
		if notice.Phase != "" && notice.Phase != "agent" {
			line += " phase=" + sanitizeControlChars(notice.Phase)
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

// renderConsoleSteeringDeliveries lists every AWF steering notice delivery with
// its conversation; a little_left notice is shown as "little left" because it
// has no threshold.
func renderConsoleSteeringDeliveries(deliveries []SteeringDelivery) {
	if len(deliveries) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  steering_deliveries:")
	for _, delivery := range deliveries {
		fmt.Fprintln(os.Stderr, "    "+formatSteeringDelivery(delivery))
	}
}

func formatSteeringDelivery(delivery SteeringDelivery) string {
	line := sanitizeControlChars(delivery.Type)
	if delivery.Trigger == steeringTriggerLittleLeft || delivery.Threshold == nil {
		line += " little left"
	} else {
		line += fmt.Sprintf(" %d%%", *delivery.Threshold)
	}
	if delivery.Conversation != nil {
		line += " conversation=" + sanitizeControlChars(*delivery.Conversation)
	} else {
		line += " conversation=unknown"
	}
	if delivery.First {
		line += " first"
	}
	if delivery.RequestID != "" {
		line += " request_id=" + sanitizeControlChars(delivery.RequestID)
	}
	if delivery.Phase != "" && delivery.Phase != "agent" {
		line += " phase=" + sanitizeControlChars(delivery.Phase)
	}
	return line
}

func renderConsoleSkillActivations(activations []SkillActivation) {
	if len(activations) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  skill_activations:")
	for _, act := range activations {
		line := "    " + act.Name + ": " + act.Status
		if act.Source != "" {
			line += " (source: " + act.Source + ")"
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleMissingTools(missingTools []MissingToolReport) {
	if len(missingTools) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  missing_tools:")
	for _, tool := range missingTools {
		line := "    " + tool.Tool + ": " + tool.Reason
		if tool.Alternatives != "" {
			line += " (alt: " + tool.Alternatives + ")"
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleMCPFailures(failures []MCPFailureReport) {
	if len(failures) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  mcp_failures:")
	for _, failure := range failures {
		fmt.Fprintf(os.Stderr, "    %s: %s\n", failure.ServerName, failure.Status)
	}
}

func renderConsoleSafeOutputs(summary *SafeOutputSummary) {
	if summary == nil || summary.TotalItems == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "  safe_outputs: %d items — %s\n", summary.TotalItems, summary.Summary)
}

func renderConsoleCreatedItems(items []CreatedItemReport) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  created:")
	for _, item := range items {
		line := "    " + item.Type
		if item.URL != "" {
			line += " " + item.URL
		} else if item.Repo != "" && item.Number > 0 {
			line += fmt.Sprintf(" %s#%d", item.Repo, item.Number)
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleToolUsage(toolUsage []ToolUsageInfo) {
	if len(toolUsage) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  tools:")
	for _, tool := range toolUsage {
		line := fmt.Sprintf("    %s ×%d", tool.Name, tool.CallCount)
		if tool.MaxDuration != "" {
			line += " max=" + tool.MaxDuration
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func renderConsoleMCPToolUsage(mcpToolUsage *MCPToolUsageData) {
	if mcpToolUsage == nil || len(mcpToolUsage.Summary) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "  mcp_tools:")
	for _, summary := range mcpToolUsage.Summary {
		line := fmt.Sprintf("    %s/%s ×%d", summary.ServerName, summary.ToolName, summary.CallCount)
		if summary.ErrorCount > 0 {
			line += fmt.Sprintf(" errors=%d", summary.ErrorCount)
		}
		if summary.MaxDuration != "" {
			line += " max=" + summary.MaxDuration
		}
		fmt.Fprintln(os.Stderr, line)
	}
	if mcpToolUsage.GuardPolicySummary != nil && mcpToolUsage.GuardPolicySummary.TotalBlocked > 0 {
		fmt.Fprintf(os.Stderr, "    guard_blocked: %d\n", mcpToolUsage.GuardPolicySummary.TotalBlocked)
	}
}

func renderConsolePolicyAndExperiments(data AuditData) {
	if data.PolicyAnalysis != nil && len(data.PolicyAnalysis.RuleHits) > 0 {
		fmt.Fprintf(os.Stderr, "  firewall_policy: %s\n", data.PolicyAnalysis.PolicySummary)
	}
	renderConsoleExperiments(data.Experiments)
	renderConsoleGraders(data.Graders)
	renderConsoleEvals(data.Evals)
}

func renderConsoleEvals(evals *EvalsSummary) {
	if evals == nil {
		return
	}
	line := fmt.Sprintf("  evals: questions=%d yes=%d no=%d unknown=%d", evals.Questions, evals.Yes, evals.No, evals.Unknown)
	if evals.ExecutionState != "" {
		line += " execution=" + evals.ExecutionState
	}
	fmt.Fprintln(os.Stderr, line)
}

func renderConsoleGraders(graders *GradersData) {
	if graders == nil || len(graders.Results) == 0 {
		return
	}
	summary := fmt.Sprintf("  graders: pass=%d fail=%d error=%d unavailable=%d",
		graders.Passed, graders.Failed, graders.ErrorCount, graders.UnavailableCount)
	if graders.Observed > 0 {
		summary += fmt.Sprintf(" observed=%d", graders.Observed)
	}
	fmt.Fprintln(os.Stderr, summary)
	for _, result := range graders.Results {
		line := fmt.Sprintf("    %s %s=%s", result.Status, result.ID, formatGraderValue(result))
		if result.Threshold != nil {
			line += fmt.Sprintf(" threshold=%g", *result.Threshold)
		}
		if result.Direction != "" {
			line += " direction=" + result.Direction
		}
		if evidence := result.Evidence; evidence != nil {
			line += fmt.Sprintf(" evidence=%s/%s n=%d", evidence.Mode, evidence.Interpretation, evidence.SampleSize)
		}
		if detail := graderDetailText(result); detail != "" {
			line += " (" + detail + ")"
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

// graderDetailText returns the error text for failed graders, falling back to the
// informational message when no error was recorded.
func graderDetailText(result GraderResult) string {
	if result.Error != "" {
		return result.Error
	}
	return result.Message
}

func renderConsoleExperiments(experiments *ExperimentData) {
	if experiments == nil || len(experiments.Assignments) == 0 {
		return
	}
	parts := make([]string, 0, len(experiments.Assignments))
	for name, variant := range experiments.Assignments {
		parts = append(parts, name+"="+variant)
	}
	slices.Sort(parts)
	fmt.Fprintf(os.Stderr, "  experiments: %s\n", strings.Join(parts, " "))
}

func renderConsoleLogsPath(logsPath string) {
	absPath, _ := filepath.Abs(logsPath)
	fmt.Fprintf(os.Stderr, "  logs: %s\n", absPath)
}

// filterActionableFindings returns findings with severity > info/success
func filterActionableFindings(findings []AuditFinding) []AuditFinding {
	var result []AuditFinding
	for _, f := range findings {
		if f.Severity.AtLeast(scanfindings.SeverityLow) {
			result = append(result, f)
		}
	}
	return result
}

// filterActionableRecommendations returns high/medium priority recommendations
func filterActionableRecommendations(recs []Recommendation) []Recommendation {
	var result []Recommendation
	for _, r := range recs {
		if r.Priority == "high" || r.Priority == "medium" {
			result = append(result, r)
		}
	}
	return result
}

// filterActionableInsights returns insights with severity > info
func filterActionableInsights(insights []ObservabilityInsight) []ObservabilityInsight {
	var result []ObservabilityInsight
	for _, ins := range insights {
		if ins.Severity == "critical" || ins.Severity == "high" || ins.Severity == "medium" || ins.Severity == "low" {
			result = append(result, ins)
		}
	}
	return result
}

// renderCompactMCPHealth renders MCP health issues in compact form (only problems)
func renderCompactMCPHealth(health *MCPServerHealth) {
	if health == nil {
		return
	}
	// Only render if there are unhealthy servers
	hasIssues := false
	for _, server := range health.Servers {
		if server.Status != "healthy" {
			hasIssues = true
			break
		}
	}
	if !hasIssues {
		return
	}
	fmt.Fprintln(os.Stderr, "  mcp_health:")
	for _, server := range health.Servers {
		if server.Status != "healthy" {
			fmt.Fprintf(os.Stderr, "    %s: %s\n", server.ServerName, server.Status)
		}
	}
}

// renderCompactFirewall renders firewall analysis in compact form
func renderCompactFirewall(fa *FirewallAnalysis) {
	if fa == nil {
		return
	}
	line := fmt.Sprintf("  firewall: %d requests", fa.TotalRequests)
	if len(fa.BlockedDomains) > 0 {
		line += fmt.Sprintf(" blocked_domains=%d", len(fa.BlockedDomains))
	}
	fmt.Fprintln(os.Stderr, line)
}
