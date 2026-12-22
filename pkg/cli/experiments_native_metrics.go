package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow"
)

type nativeMetricReferences struct {
	Primary    map[string]string
	Secondary  map[string]map[string]struct{}
	Guardrails map[string]map[string]struct{}
}

type nativeMetricRunData struct {
	Run             WorkflowRun
	Usage           *TokenUsageSummary
	AICUsage        *TokenUsageSummary
	ExclusionReason string
}

type nativeMetricRunSource interface {
	Load(context.Context, string) nativeMetricRunData
}

type githubNativeMetricRunSource struct {
	artifacts  *githubGraderRunArtifactSource
	needsUsage bool
}

func resolveNativeMetricReferences(configs map[string]*workflow.ExperimentConfig) nativeMetricReferences {
	refs := nativeMetricReferences{
		Primary:    make(map[string]string),
		Secondary:  make(map[string]map[string]struct{}),
		Guardrails: make(map[string]map[string]struct{}),
	}
	for experimentName, config := range configs {
		if config == nil {
			continue
		}
		if isNativeExperimentMetric(config.Metric) {
			refs.Primary[experimentName] = config.Metric
		}
		for _, metric := range config.SecondaryMetrics {
			if isNativeExperimentMetric(metric) {
				addNativeMetricReference(refs.Secondary, experimentName, metric)
			}
		}
		for _, guardrail := range config.GuardrailMetrics {
			if isNativeExperimentMetric(guardrail.Name) {
				addNativeMetricReference(refs.Guardrails, experimentName, guardrail.Name)
			}
		}
	}
	return refs
}

func addNativeMetricReference(target map[string]map[string]struct{}, experimentName, metric string) {
	if target[experimentName] == nil {
		target[experimentName] = make(map[string]struct{})
	}
	target[experimentName][metric] = struct{}{}
}

func isNativeExperimentMetric(metric string) bool {
	switch metric {
	case "aic", "ai_credits_total", "input_token_count", "token_count_per_run", "run_duration_ms", "run_success_rate", "success_rate":
		return true
	default:
		return false
	}
}

func loadNativeMetricObservationSetsForAnalysis(
	ctx context.Context,
	details *ExperimentDetails,
	configs map[string]*workflow.ExperimentConfig,
	repoOverride string,
) (map[string]*graderMetricObservationSet, map[string]map[string]*graderMetricObservationSet, map[string]map[string]*graderMetricObservationSet, func(), error) {
	refs := resolveNativeMetricReferences(configs)
	if len(refs.Primary)+len(refs.Secondary)+len(refs.Guardrails) == 0 {
		return nil, nil, nil, func() {}, nil
	}
	cacheDir, err := os.MkdirTemp("", "gh-aw-experiment-native-metrics-")
	if err != nil {
		return nil, nil, nil, func() {}, fmt.Errorf("failed to prepare native metric artifact cache: %w", err)
	}
	cleanup := func() {
		if err := os.RemoveAll(cacheDir); err != nil {
			experimentsLog.Printf("Failed to remove native metric artifact cache: %v", err)
		}
	}
	needsUsage := false
	for _, metric := range refs.Primary {
		needsUsage = needsUsage || nativeMetricNeedsUsage(metric)
	}
	for _, metrics := range refs.Secondary {
		for metric := range metrics {
			needsUsage = needsUsage || nativeMetricNeedsUsage(metric)
		}
	}
	for _, metrics := range refs.Guardrails {
		for metric := range metrics {
			needsUsage = needsUsage || nativeMetricNeedsUsage(metric)
		}
	}
	source := &githubNativeMetricRunSource{
		artifacts:  newGitHubGraderRunArtifactSource(cacheDir, repoOverride),
		needsUsage: needsUsage,
	}
	runData := loadNativeMetricRunData(ctx, details.Runs, refs, configs, source)
	primary := buildNativeMetricObservationSets(details.Experiments, details.Runs, refs.Primary, runData, configs)
	secondary := buildNativeMetricObservationSetGroups(details.Experiments, details.Runs, refs.Secondary, runData, configs)
	guardrails := buildNativeMetricObservationSetGroups(details.Experiments, details.Runs, refs.Guardrails, runData, configs)
	return primary, secondary, guardrails, cleanup, nil
}

func nativeMetricNeedsUsage(metric string) bool {
	switch metric {
	case "aic", "ai_credits_total", "input_token_count", "token_count_per_run":
		return true
	default:
		return false
	}
}

func (s *githubNativeMetricRunSource) Load(ctx context.Context, runIDText string) nativeMetricRunData {
	runID, err := strconv.ParseInt(runIDText, 10, 64)
	if err != nil || runID <= 0 {
		return nativeMetricRunData{ExclusionReason: exclusionRunUnavailable}
	}
	run, err := fetchWorkflowRunMetadata(ctx, runID, s.artifacts.owner, s.artifacts.repo, s.artifacts.hostname, false)
	if err != nil {
		return nativeMetricRunData{ExclusionReason: exclusionRunUnavailable}
	}
	data := nativeMetricRunData{Run: run}
	if run.Status != "completed" {
		data.ExclusionReason = exclusionRunIncomplete
		return data
	}
	if !s.needsUsage {
		return data
	}
	runDir := filepath.Join(s.artifacts.baseDir, runIDText)
	if err := os.MkdirAll(runDir, constants.DirPermPublic); err != nil {
		return data
	}
	usage, err := s.loadUsage(ctx, runID, runDir)
	if err == nil {
		data.Usage = usage
	}
	aicUsage, err := analyzeTokenUsageAICOnly(runDir, false)
	if err == nil {
		data.AICUsage = aicUsage
	}
	return data
}

func (s *githubNativeMetricRunSource) loadUsage(ctx context.Context, runID int64, runDir string) (*TokenUsageSummary, error) {
	names, err := listRunArtifactNames(ctx, runID, s.artifacts.owner, s.artifacts.repo, s.artifacts.hostname, false)
	if err != nil {
		return nil, err
	}
	opts := downloadArtifactsOptions{
		runID: runID, outputDir: runDir, owner: s.artifacts.owner,
		repo: s.artifacts.repo, hostname: s.artifacts.hostname,
	}
	usageArtifacts := matchingExperimentMetricArtifacts(names, constants.UsageArtifactName.String())
	if len(usageArtifacts) > 0 {
		if err := downloadArtifactsByName(ctx, opts, usageArtifacts); err != nil {
			return nil, err
		}
		if err := flattenUnifiedArtifact(runDir, false); err != nil {
			return nil, err
		}
		if err := flattenAgentOutputFallbackArtifact(runDir, false); err != nil {
			return nil, err
		}
		if usage, err := analyzeTokenUsage(runDir, false); err != nil || usage != nil {
			return usage, err
		}
	}

	agentArtifacts := matchingExperimentMetricArtifacts(
		names, constants.AgentArtifactName.String(), constants.AgentOutputFallbackArtifactName.String(),
	)
	if len(agentArtifacts) == 0 {
		return nil, errors.New("run has no token-usage artifacts")
	}
	if err := downloadArtifactsByName(ctx, opts, agentArtifacts); err != nil {
		return nil, err
	}
	if err := flattenUnifiedArtifact(runDir, false); err != nil {
		return nil, err
	}
	if err := flattenAgentOutputFallbackArtifact(runDir, false); err != nil {
		return nil, err
	}
	usage, err := analyzeTokenUsage(runDir, false)
	if err != nil {
		return nil, err
	}
	if usage == nil {
		return nil, errors.New("run token-usage data is unavailable")
	}
	return usage, nil
}

func matchingExperimentMetricArtifacts(names []string, artifacts ...string) []string {
	matches := make([]string, 0)
	for _, name := range names {
		if artifactMatchesFilter(name, artifacts) {
			matches = append(matches, name)
		}
	}
	return matches
}

func loadNativeMetricRunData(
	ctx context.Context,
	runs []ExperimentRunRecord,
	refs nativeMetricReferences,
	configs map[string]*workflow.ExperimentConfig,
	source nativeMetricRunSource,
) map[string]nativeMetricRunData {
	runIDs := make(map[string]struct{})
	for _, run := range runs {
		if run.RunID == "" {
			continue
		}
		for experimentName := range refs.Primary {
			if _, assigned := run.countedAssignments()[experimentName]; assigned && experimentRunInDateWindow(run, configs[experimentName]) {
				runIDs[run.RunID] = struct{}{}
				break
			}
		}
		if _, found := runIDs[run.RunID]; found {
			continue
		}
		for experimentName := range refs.Secondary {
			if _, assigned := run.countedAssignments()[experimentName]; assigned && experimentRunInDateWindow(run, configs[experimentName]) {
				runIDs[run.RunID] = struct{}{}
				break
			}
		}
		if _, found := runIDs[run.RunID]; found {
			continue
		}
		for experimentName := range refs.Guardrails {
			if _, assigned := run.countedAssignments()[experimentName]; assigned && experimentRunInDateWindow(run, configs[experimentName]) {
				runIDs[run.RunID] = struct{}{}
				break
			}
		}
	}
	return loadRunsConcurrently(ctx, runIDs, source.Load)
}

func buildNativeMetricObservationSets(
	experiments []ExperimentVariantStats,
	runs []ExperimentRunRecord,
	refs map[string]string,
	data map[string]nativeMetricRunData,
	configs map[string]*workflow.ExperimentConfig,
) map[string]*graderMetricObservationSet {
	grouped := make(map[string]map[string]struct{}, len(refs))
	for experimentName, metric := range refs {
		grouped[experimentName] = map[string]struct{}{metric: {}}
	}
	groups := buildNativeMetricObservationSetGroups(experiments, runs, grouped, data, configs)
	sets := make(map[string]*graderMetricObservationSet, len(groups))
	for experimentName, metrics := range groups {
		for _, set := range metrics {
			sets[experimentName] = set
		}
	}
	return sets
}

func buildNativeMetricObservationSetGroups(
	experiments []ExperimentVariantStats,
	runs []ExperimentRunRecord,
	refs map[string]map[string]struct{},
	data map[string]nativeMetricRunData,
	configs map[string]*workflow.ExperimentConfig,
) map[string]map[string]*graderMetricObservationSet {
	result := make(map[string]map[string]*graderMetricObservationSet, len(refs))
	variantCounts := make(map[string]map[string]int, len(experiments))
	for _, experiment := range experiments {
		config := configs[experiment.Name]
		if config != nil && (config.StartDate != "" || config.EndDate != "") {
			variantCounts[experiment.Name] = make(map[string]int, len(config.Variants))
			for _, variant := range config.Variants {
				variantCounts[experiment.Name][variant] = 0
			}
		} else {
			variantCounts[experiment.Name] = experiment.Variants
		}
	}
	countNativeAssignmentsInDateWindows(variantCounts, runs, configs)
	for experimentName, metrics := range refs {
		result[experimentName] = make(map[string]*graderMetricObservationSet, len(metrics))
		for metric := range metrics {
			set := &graderMetricObservationSet{
				MetricID: metric, Direction: nativeMetricDirection(metric),
				ByVariant:  make(map[string][]GraderMetricObservation),
				Exclusions: make(map[string][]ExcludedObservationSummary),
			}
			for variant := range variantCounts[experimentName] {
				set.ByVariant[variant] = nil
			}
			result[experimentName][metric] = set
		}
	}
	recordNativeMetricObservations(result, variantCounts, runs, refs, data, configs)
	return result
}

func countNativeAssignmentsInDateWindows(
	variantCounts map[string]map[string]int,
	runs []ExperimentRunRecord,
	configs map[string]*workflow.ExperimentConfig,
) {
	seenRuns := make(map[string]struct{}, len(runs))
	for _, run := range runs {
		if run.RunID == "" {
			continue
		}
		if _, seen := seenRuns[run.RunID]; seen {
			continue
		}
		seenRuns[run.RunID] = struct{}{}
		for experimentName, counts := range variantCounts {
			config := configs[experimentName]
			if config == nil || config.StartDate == "" && config.EndDate == "" || !experimentRunInDateWindow(run, config) {
				continue
			}
			if variant, assigned := run.countedAssignments()[experimentName]; assigned {
				if _, declared := counts[variant]; declared {
					counts[variant]++
				}
			}
		}
	}
}

func recordNativeMetricObservations(
	result map[string]map[string]*graderMetricObservationSet,
	variantCounts map[string]map[string]int,
	runs []ExperimentRunRecord,
	refs map[string]map[string]struct{},
	data map[string]nativeMetricRunData,
	configs map[string]*workflow.ExperimentConfig,
) {
	seen := make(map[string]map[string]map[string]struct{})
	recorded := make(map[string]map[string]map[string]int)
	for _, run := range runs {
		for experimentName, metrics := range refs {
			for metric := range metrics {
				recordNativeMetricObservation(
					run, experimentName, metric, result, data, configs, seen, recorded,
				)
			}
		}
	}
	addNativeMetricHistoryExclusions(result, variantCounts, refs, recorded)
}

func recordNativeMetricObservation(
	run ExperimentRunRecord,
	experimentName, metric string,
	result map[string]map[string]*graderMetricObservationSet,
	data map[string]nativeMetricRunData,
	configs map[string]*workflow.ExperimentConfig,
	seen map[string]map[string]map[string]struct{},
	recorded map[string]map[string]map[string]int,
) {
	variant, assigned := run.countedAssignments()[experimentName]
	if !assigned || !experimentRunInDateWindow(run, configs[experimentName]) {
		return
	}
	set := result[experimentName][metric]
	if seen[experimentName] == nil {
		seen[experimentName] = make(map[string]map[string]struct{})
		recorded[experimentName] = make(map[string]map[string]int)
	}
	if seen[experimentName][metric] == nil {
		seen[experimentName][metric] = make(map[string]struct{})
		recorded[experimentName][metric] = make(map[string]int)
	}
	if _, duplicate := seen[experimentName][metric][run.RunID]; duplicate {
		addObservationExclusion(set, variant, exclusionDuplicateAssignment, run.RunID, 1)
		return
	}
	if run.RunID == "" {
		addObservationExclusion(set, variant, exclusionRunUnavailable, run.RunID, 1)
		return
	}
	seen[experimentName][metric][run.RunID] = struct{}{}
	recorded[experimentName][metric][variant]++
	runData, found := data[run.RunID]
	if !found || runData.ExclusionReason != "" {
		reason := runData.ExclusionReason
		if reason == "" {
			reason = exclusionRunUnavailable
		}
		addObservationExclusion(set, variant, reason, run.RunID, 1)
		return
	}
	if runData.Run.Status != "completed" {
		addObservationExclusion(set, variant, exclusionRunIncomplete, run.RunID, 1)
		return
	}
	value, measured := nativeExperimentMetricValue(metric, runData)
	if !measured {
		addObservationExclusion(set, variant, exclusionArtifactUnavailable, run.RunID, 1)
		return
	}
	set.ByVariant[variant] = append(set.ByVariant[variant], GraderMetricObservation{
		RunID: run.RunID, Variant: variant, GraderID: metric,
		GraderStatus: "measured", Value: value,
		Binary: metric == "run_success_rate" || metric == "success_rate",
	})
}

func addNativeMetricHistoryExclusions(
	result map[string]map[string]*graderMetricObservationSet,
	variantCounts map[string]map[string]int,
	refs map[string]map[string]struct{},
	recorded map[string]map[string]map[string]int,
) {
	for experimentName, metrics := range refs {
		for metric := range metrics {
			set := result[experimentName][metric]
			for variant, assigned := range variantCounts[experimentName] {
				missing := assigned - recorded[experimentName][metric][variant]
				if missing > 0 {
					addObservationExclusion(set, variant, exclusionAssignmentHistoryUnavailable, "", missing)
				}
			}
		}
	}
}

func nativeMetricDirection(metric string) string {
	if metric == "run_success_rate" || metric == "success_rate" {
		return "higher_is_better"
	}
	return "lower_is_better"
}

func nativeExperimentMetricValue(metric string, data nativeMetricRunData) (float64, bool) {
	switch metric {
	case "run_success_rate", "success_rate":
		if data.Run.Status != "completed" || data.Run.Conclusion == "" {
			return 0, false
		}
		return boolMetricValue(data.Run.Conclusion == "success"), true
	case "run_duration_ms":
		if data.Run.Status != "completed" {
			return 0, false
		}
		if data.Run.Duration > 0 {
			return float64(data.Run.Duration.Milliseconds()), true
		}
		if data.Run.StartedAt.IsZero() || data.Run.UpdatedAt.Before(data.Run.StartedAt) {
			return 0, false
		}
		// Workflow-run metadata has no completion timestamp; UpdatedAt is the
		// documented fallback when a duration was not supplied by the source.
		return float64(data.Run.UpdatedAt.Sub(data.Run.StartedAt).Milliseconds()), true
	case "aic", "ai_credits_total":
		if data.AICUsage == nil || !data.AICUsage.AICFound || !data.AICUsage.aicComplete {
			return 0, false
		}
		return data.AICUsage.TotalAIC, true
	case "input_token_count":
		if data.Usage == nil || !data.Usage.inputTokensFound {
			return 0, false
		}
		return float64(data.Usage.TotalInputTokens), true
	case "token_count_per_run":
		if data.Usage == nil || !data.Usage.inputTokensFound || !data.Usage.outputTokensFound {
			return 0, false
		}
		return float64(data.Usage.TotalInputTokens + data.Usage.TotalOutputTokens), true
	default:
		return 0, false
	}
}

func boolMetricValue(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
