package cli

// audit_run_pipeline.go: end-to-end orchestration of fetching, caching, and
// preparing a single workflow run for analysis.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
)

// AuditWorkflowRun audits a single workflow run and generates a report
// If jobID is provided (>0), focuses audit on that specific job
// If stepNumber is provided (>0), extracts output for that specific step
// If experimentFilter is non-empty, the run is skipped when its experiment artifact does
// not contain an assignment for that experiment name. If variantFilter is also non-empty,
// the assigned variant must equal variantFilter.
// The returned bool reports whether the run was skipped (excluded by --experiment,
// --runtime, or --evals filtering) rather than fully analyzed and reported.
func AuditWorkflowRun(ctx context.Context, runID int64, opts AuditOptions) (skipped bool, resultErr error) {
	cfg, err := newAuditRunConfig(runID, opts)
	if err != nil {
		return false, err
	}
	defer func() {
		if resultErr == nil && !skipped {
			resultErr = exportRunATIF(ctx, cfg.runID, cfg.outputDir)
		}
	}()
	if err := ensureAuditNotCancelled(ctx); err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, WorkflowRun{}, auditAnalysisResults{}, "metadata", err)
	}
	if err := prepareDependencyEvidenceRunAttempt(ctx, &cfg); err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, WorkflowRun{}, auditAnalysisResults{}, "metadata", err)
	}
	announceAuditRun(cfg)
	if cfg.jobID > 0 {
		observations, err := auditJobWithDependencyEvidence(ctx, cfg, auditJobRun, CollectAuditDependencyEvidence)
		if cfg.dependencyEvidence {
			if cfg.jsonOutput {
				if err != nil {
					if errors.Is(err, context.DeadlineExceeded) {
						return false, renderIncompleteAuditIfTimedOut(cfg, WorkflowRun{}, auditAnalysisResults{}, "job_logs", err, observations)
					}
					return false, renderIncompleteAuditJobEvidence(cfg, observations, err)
				}
				err = errors.Join(err, json.NewEncoder(os.Stdout).Encode(auditJobEvidencePayload{DependencyEvidence: observations}))
			} else {
				renderConsoleDependencyEvidence(&observations)
			}
		}
		return false, renderIncompleteAuditIfTimedOut(cfg, WorkflowRun{}, auditAnalysisResults{}, "job_logs", err)
	}
	if done, skipped, err := renderCachedAuditIfAvailableWithConfig(ctx, &cfg); done || err != nil {
		return skipped, renderIncompleteAuditIfTimedOut(cfg, WorkflowRun{}, auditAnalysisResults{}, "cached_report", err)
	}
	run, err := prepareAuditWorkflowRun(ctx, cfg)
	if err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, auditAnalysisResults{}, auditPreparationTimeoutStage(run), err)
	}
	results, err := collectAuditAnalysisResults(ctx, run, cfg.outputDir, cfg.verbose, artifactMatchesFilter(constants.AgentArtifactName.String(), cfg.artifactFilter))
	if err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "analysis", err)
	}
	if err := verifyDependencyEvidenceRunAttempt(ctx, cfg); err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "report", err)
	}
	run = applyAuditMetrics(run, results)
	processedRun := buildProcessedAuditRun(run, results)
	skipByRunFilter := shouldSkipAuditRun(cfg.runID, cfg.outputDir, cfg.experimentFilter, cfg.variantFilter, cfg.runtimeFilter)
	if err := ctx.Err(); err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "report", err)
	}
	if skipByRunFilter {
		saveAuditRunSummary(cfg.outputDir, run, processedRun, results, cfg.verbose)
		return true, nil
	}
	if shouldSkipForEvals(ctx, cfg, run) {
		if err := ctx.Err(); err != nil {
			return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "report", err)
		}
		saveAuditRunSummary(cfg.outputDir, run, processedRun, results, cfg.verbose)
		return true, nil
	}
	if err := exportAuditBOM(ctx, cfg); err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "report", err)
	}
	err = renderAuditReport(ctx, processedRun, results.metrics, results.mcpToolUsage, cfg.auditOptions())
	if err != nil {
		return false, renderIncompleteAuditIfTimedOut(cfg, run, results, "report", err)
	}
	saveAuditRunSummary(cfg.outputDir, run, processedRun, results, cfg.verbose)
	return false, nil
}

type auditJobEvidencePayload struct {
	DependencyEvidence []AuditDependencyObservation `json:"dependency_evidence"`
}

func prepareDependencyEvidenceRunAttempt(ctx context.Context, cfg *auditRunConfig) error {
	return prepareDependencyEvidenceRunAttemptWithMetadata(ctx, cfg, fetchWorkflowRunMetadata)
}

type auditRunMetadataFetcher func(context.Context, int64, string, string, string, bool) (WorkflowRun, error)

func prepareDependencyEvidenceRunAttemptWithMetadata(ctx context.Context, cfg *auditRunConfig, fetch auditRunMetadataFetcher) error {
	if !cfg.dependencyEvidence || cfg.jobID > 0 {
		return nil
	}
	currentRun, err := fetch(ctx, cfg.runID, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose)
	if err != nil {
		return fmt.Errorf("unable to verify the current attempt for dependency evidence: %w", err)
	}
	if currentRun.Attempt <= 0 {
		return errors.New("unable to verify the current attempt for dependency evidence")
	}
	if cfg.attempt > 0 && cfg.attempt != currentRun.Attempt {
		return fmt.Errorf("--dependency-evidence does not support historical full-run attempt %d; the artifact pipeline only supports current attempt %d, so select a job or step", cfg.attempt, currentRun.Attempt)
	}
	cfg.attempt = currentRun.Attempt
	cfg.outputDir = filepath.Join(cfg.outputDir, fmt.Sprintf("attempt-%d", cfg.attempt))
	return nil
}

func auditJobWithDependencyEvidence(
	ctx context.Context,
	cfg auditRunConfig,
	auditJob func(context.Context, auditJobRunOptions) error,
	collectEvidence func(context.Context, AuditDependencyEvidenceConfig) ([]AuditDependencyObservation, error),
) ([]AuditDependencyObservation, error) {
	jobErr := auditJob(ctx, cfg.jobOptions())
	if !cfg.dependencyEvidence {
		return nil, jobErr
	}

	observations, evidenceErr := collectEvidence(ctx, AuditDependencyEvidenceConfig{
		Hostname: cfg.hostname, Owner: cfg.owner, Repo: cfg.repo,
		RunID: cfg.runID, Attempt: cfg.attempt, JobID: cfg.jobID, StepNumber: cfg.stepNumber,
	})
	return normalizeAuditDependencyEvidence(observations), errors.Join(jobErr, evidenceErr)
}

func normalizeAuditDependencyEvidence(observations []AuditDependencyObservation) []AuditDependencyObservation {
	if observations == nil {
		return []AuditDependencyObservation{}
	}
	return observations
}

func auditPreparationTimeoutStage(run WorkflowRun) string {
	if run.DatabaseID == 0 {
		return "metadata"
	}
	return "artifacts"
}

// Incomplete reports are never written to the full-audit or run-summary caches.
func renderIncompleteAuditIfTimedOut(cfg auditRunConfig, run WorkflowRun, results auditAnalysisResults, stage string, err error, dependencyEvidence ...[]AuditDependencyObservation) error {
	if !cfg.jsonOutput || !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return renderIncompleteAuditJSON(cfg, run, results, stage, err, "audit timed out before analysis completed", dependencyEvidence...)
}

func renderIncompleteAuditJobEvidence(cfg auditRunConfig, dependencyEvidence []AuditDependencyObservation, err error) error {
	if !cfg.jsonOutput {
		return err
	}
	return renderIncompleteAuditJSON(cfg, WorkflowRun{}, auditAnalysisResults{}, "job_logs", err, "audit did not complete successfully", dependencyEvidence)
}

func renderIncompleteAuditJSON(
	cfg auditRunConfig,
	run WorkflowRun,
	results auditAnalysisResults,
	stage string,
	err error,
	errorMessage string,
	dependencyEvidence ...[]AuditDependencyObservation,
) error {
	if run.DatabaseID == 0 {
		run.DatabaseID = cfg.runID
	}
	envelope := map[string]any{
		"partial":  true,
		"complete": false,
		"error":    errorMessage,
		"stage":    stage,
		"overview": buildAuditOverview(run, nil),
		"suggestions": []string{
			"Retry the same audit to reuse downloaded artifacts",
			"Request fewer artifact sets with artifacts",
		},
	}
	if stage == "analysis" || stage == "report" {
		envelope["jobs"] = buildAuditJobs(results.jobDetails)
		envelope["missing_tools"] = results.missingTools
		envelope["missing_data"] = results.missingData
		envelope["mcp_failures"] = results.mcpFailures
	}
	if len(dependencyEvidence) > 0 {
		envelope["dependency_evidence"] = normalizeAuditDependencyEvidence(dependencyEvidence[0])
	}
	if encodeErr := json.NewEncoder(os.Stdout).Encode(envelope); encodeErr != nil {
		return errors.Join(err, fmt.Errorf("failed to write incomplete audit: %w", encodeErr))
	}
	return err
}

func newAuditRunConfig(runID int64, opts AuditOptions) (auditRunConfig, error) {
	if opts.DependencyEvidence && opts.Group {
		return auditRunConfig{}, errors.New("--dependency-evidence requires a single run without --group")
	}
	if opts.Delivery || opts.Adoption {
		if opts.Group || opts.JobID > 0 {
			return auditRunConfig{}, errors.New("--delivery and --adoption require a single run without --group or job selection")
		}
		opts.ArtifactSets = logsOutcomeArtifactSets(opts.ArtifactSets, true)
	}
	if opts.Models {
		if opts.Group || opts.JobID > 0 {
			return auditRunConfig{}, errors.New("--models requires a single run without --group or job selection")
		}
		if len(opts.ArtifactSets) > 0 {
			opts.ArtifactSets = append(append([]string(nil), opts.ArtifactSets...), "agent", "usage", "info")
		}
	}
	if opts.Search != "" {
		if opts.SearchLimit == 0 {
			opts.SearchLimit = defaultAuditSearchLimit
		}
		if err := validateAuditSearch(opts.Search, opts.SearchLimit); err != nil {
			return auditRunConfig{}, err
		}
		if opts.Group || opts.JobID > 0 {
			return auditRunConfig{}, errors.New("--search requires a single run without --group or job selection")
		}
		if len(opts.ArtifactSets) > 0 {
			opts.ArtifactSets = append(append([]string(nil), opts.ArtifactSets...), "usage")
		}
	}
	if err := ValidateArtifactSets(opts.ArtifactSets); err != nil {
		return auditRunConfig{}, err
	}
	return auditRunConfig{
		runID:                  runID,
		owner:                  opts.Owner,
		repo:                   opts.Repo,
		hostname:               resolveAuditHostname(opts.Hostname),
		outputDir:              resolveAuditOutputDir(opts.OutputDir, runID),
		verbose:                opts.Verbose,
		parse:                  opts.Parse,
		jsonOutput:             opts.JSONOutput,
		jobID:                  opts.JobID,
		stepNumber:             opts.StepNumber,
		artifactFilter:         ResolveArtifactFilter(opts.ArtifactSets),
		includeWorkQueue:       workQueueEvidenceRequested(opts.ArtifactSets),
		experimentFilter:       opts.ExperimentFilter,
		variantFilter:          opts.VariantFilter,
		runtimeFilter:          opts.RuntimeFilter,
		evalsOnly:              opts.EvalsOnly,
		group:                  opts.Group,
		noBaseline:             opts.NoBaseline,
		search:                 opts.Search,
		searchLimit:            opts.SearchLimit,
		attempt:                opts.Attempt,
		models:                 opts.Models,
		delivery:               opts.Delivery,
		adoption:               opts.Adoption,
		dependencyEvidence:     opts.DependencyEvidence,
		evalsArtifactRequested: isEvalsArtifactRequested(opts.EvalsOnly, opts.ArtifactSets),
	}, nil
}

func resolveAuditHostname(hostname string) string {
	if hostname == "" {
		hostname = getHostFromOriginRemote()
		if hostname != "github.com" {
			auditLog.Printf("Auto-detected GHES host from git remote: %s", hostname)
		}
	}
	return hostname
}

func resolveAuditOutputDir(outputDir string, runID int64) string {
	runOutputDir := filepath.Join(outputDir, fmt.Sprintf("run-%d", runID))
	if absDir, err := filepath.Abs(runOutputDir); err == nil {
		return absDir
	} else {
		auditLog.Printf("Failed to resolve absolute path for output directory %q: %v", runOutputDir, err)
	}
	return runOutputDir
}

func ensureAuditNotCancelled(ctx context.Context) error {
	select {
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Operation cancelled"))
		return ctx.Err()
	default:
		return nil
	}
}

func announceAuditRun(cfg auditRunConfig) {
	auditLog.Printf("Starting audit for workflow run: runID=%d, owner=%s, repo=%s, hostname=%s, jobID=%d, stepNumber=%d", cfg.runID, cfg.owner, cfg.repo, cfg.hostname, cfg.jobID, cfg.stepNumber)
	if len(cfg.artifactFilter) > 0 {
		auditLog.Printf("Artifact filter active: %v", cfg.artifactFilter)
		if cfg.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Artifact filter: downloading only "+strings.Join(cfg.artifactFilter, ", ")))
		}
	}
	if !cfg.verbose {
		return
	}
	if cfg.jobID > 0 && cfg.stepNumber > 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Auditing workflow run %d, job %d, step %d...", cfg.runID, cfg.jobID, cfg.stepNumber)))
		return
	}
	if cfg.jobID > 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Auditing workflow run %d, job %d...", cfg.runID, cfg.jobID)))
		return
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Auditing workflow run %d...", cfg.runID)))
}

func (cfg auditRunConfig) jobOptions() auditJobRunOptions {
	return auditJobRunOptions{
		runID:      cfg.runID,
		jobID:      cfg.jobID,
		stepNumber: cfg.stepNumber,
		owner:      cfg.owner,
		repo:       cfg.repo,
		hostname:   cfg.hostname,
		outputDir:  cfg.outputDir,
		verbose:    cfg.verbose,
		jsonOutput: cfg.jsonOutput,
	}
}

func (cfg auditRunConfig) auditOptions() AuditOptions {
	return AuditOptions{
		Owner:              cfg.owner,
		Repo:               cfg.repo,
		Hostname:           cfg.hostname,
		Attempt:            cfg.attempt,
		OutputDir:          cfg.outputDir,
		Verbose:            cfg.verbose,
		Parse:              cfg.parse,
		JSONOutput:         cfg.jsonOutput,
		EvalsOnly:          cfg.evalsOnly,
		Group:              cfg.group,
		NoBaseline:         cfg.noBaseline,
		Search:             cfg.search,
		SearchLimit:        cfg.searchLimit,
		Models:             cfg.models,
		Delivery:           cfg.delivery,
		Adoption:           cfg.adoption,
		DependencyEvidence: cfg.dependencyEvidence,
	}
}

// cachedAuditArtifactsUsable reports whether the locally cached artifacts cover
// everything the requested audit needs, invalidating download markers where a
// re-download is required.
func cachedAuditArtifactsUsable(cfg auditRunConfig) (bool, error) {
	if cfg.models && len(findMissingFilterEntries(ResolveArtifactFilter([]string{"agent", "usage", "info"}), cfg.outputDir)) > 0 {
		return false, invalidateCompleteArtifactDownloadMarker(cfg.outputDir)
	}
	if (cfg.delivery || cfg.adoption) && len(findMissingFilterEntries(ResolveArtifactFilter([]string{"delivery"}), cfg.outputDir)) > 0 {
		return false, invalidateCompleteArtifactDownloadMarker(cfg.outputDir)
	}
	if cfg.search != "" {
		path, err := findUnifiedSessionPath(cfg.outputDir)
		if err != nil {
			return false, err
		}
		if path == "" {
			return false, invalidateCompleteArtifactDownloadMarker(cfg.outputDir)
		}
	}
	if cfg.includeWorkQueue && len(cfg.artifactFilter) > 0 && len(findMissingFilterEntries(cfg.artifactFilter, cfg.outputDir)) > 0 {
		return false, nil
	}
	return !workQueueLogsMissing(cfg.includeWorkQueue, cfg.outputDir), nil
}

// renderCachedAuditIfAvailable attempts to render an audit report from a cached run
// summary. It returns done=true when no further processing is needed (either because
// the cached report was rendered or the run was skipped by filtering), along with
// whether the run was skipped and any error encountered.
func renderCachedAuditIfAvailable(ctx context.Context, cfg auditRunConfig) (done bool, skipped bool, err error) {
	return renderCachedAuditIfAvailableWithConfig(ctx, &cfg)
}

func renderCachedAuditIfAvailableWithConfig(ctx context.Context, cfg *auditRunConfig) (done bool, skipped bool, err error) {
	summary, ok := loadRunSummary(cfg.outputDir, cfg.verbose)
	if !ok {
		return false, false, nil
	}
	if cfg.dependencyEvidence {
		current, err := cachedDependencyEvidenceAttemptIsCurrent(ctx, cfg, summary, fetchWorkflowRunMetadata)
		if err != nil {
			return false, false, err
		}
		if !current {
			return false, false, nil
		}
	}
	if usable, err := cachedAuditArtifactsUsable(*cfg); !usable || err != nil {
		return false, false, err
	}
	auditLog.Printf("Using cached run summary for run %d (processed at %s)", cfg.runID, summary.ProcessedAt.Format(time.RFC3339))
	if cfg.verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Using cached run summary for run %d (processed at %s)", cfg.runID, summary.ProcessedAt.Format(time.RFC3339))))
	}
	if shouldSkipAuditRun(cfg.runID, cfg.outputDir, cfg.experimentFilter, cfg.variantFilter, cfg.runtimeFilter) {
		return true, true, nil
	}
	// When evals are requested but evals are not present locally (e.g., the run was
	// cached before evals were included in the usage artifact), bypass the cache
	// so prepareAuditWorkflowRun can fetch the usage artifact; the filter at
	// the post-download check will then correctly decide whether to skip the run.
	if cfg.evalsArtifactRequested && !runHasEvals(cfg.outputDir, cfg.verbose) &&
		!ensureEvalsResultsFromBranch(ctx, summary.Run, cfg.outputDir, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose) {
		auditLog.Printf("Cache miss for run %d evals: evals not present locally, bypassing cache", cfg.runID)
		return false, false, nil
	}
	if auditNeedsDetectionArtifact(*cfg, summary) {
		auditLog.Printf("Cache miss for run %d threat detection: detection artifact not present locally, bypassing cache", cfg.runID)
		if err := invalidateCompleteArtifactDownloadMarker(cfg.outputDir); err != nil {
			return false, false, err
		}
		return false, false, nil
	}
	if auditNeedsContinuationAgentOutput(*cfg) {
		auditLog.Printf("Cache miss for run %d continuation requests: requested agent output is not present locally, bypassing cache", cfg.runID)
		if err := invalidateAgentOutputDownloadMarkers(cfg.outputDir); err != nil {
			return false, false, err
		}
		return false, false, nil
	}
	if downloaded, err := downloadRegisteredCustomGraders(ctx, *cfg); err != nil {
		return false, false, err
	} else if downloaded {
		return false, false, nil
	}
	processedRun := processedRunFromSummary(summary, cfg.outputDir)
	if err := exportAuditBOM(ctx, *cfg); err != nil {
		return true, false, err
	}
	if err := verifyDependencyEvidenceRunAttempt(ctx, *cfg); err != nil {
		return false, false, err
	}
	return true, false, renderAuditReport(ctx, processedRun, summary.Metrics, summary.MCPToolUsage, cfg.auditOptions())
}

func cachedDependencyEvidenceAttemptIsCurrent(
	ctx context.Context,
	cfg *auditRunConfig,
	summary *RunSummary,
	fetch auditRunMetadataFetcher,
) (bool, error) {
	currentRun, err := fetch(ctx, cfg.runID, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose)
	if err != nil {
		return false, fmt.Errorf("unable to verify the current attempt before using cached dependency evidence: %w", err)
	}
	if currentRun.Attempt <= 0 {
		return false, errors.New("unable to verify the current attempt before using cached dependency evidence")
	}
	if err := compareDependencyEvidenceAttempt(cfg.attempt, currentRun.Attempt); err != nil {
		return false, err
	}
	if summary.Run.Attempt != currentRun.Attempt {
		return false, fmt.Errorf("cached summary for run %d belongs to attempt %d, current attempt is %d; refusing to reuse this attempt-scoped cache", cfg.runID, summary.Run.Attempt, currentRun.Attempt)
	}
	return true, nil
}

func verifyDependencyEvidenceRunAttempt(ctx context.Context, cfg auditRunConfig) error {
	return verifyDependencyEvidenceRunAttemptWithMetadata(ctx, cfg, fetchWorkflowRunMetadata)
}

func verifyDependencyEvidenceRunAttemptWithMetadata(ctx context.Context, cfg auditRunConfig, fetch auditRunMetadataFetcher) error {
	if !cfg.dependencyEvidence || cfg.jobID > 0 {
		return nil
	}
	currentRun, err := fetch(ctx, cfg.runID, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose)
	if err != nil {
		return fmt.Errorf("unable to verify the current attempt for dependency evidence: %w", err)
	}
	if currentRun.Attempt <= 0 {
		return errors.New("unable to verify the current attempt for dependency evidence")
	}
	return compareDependencyEvidenceAttempt(cfg.attempt, currentRun.Attempt)
}

func compareDependencyEvidenceAttempt(expected, actual int) error {
	if expected != actual {
		return fmt.Errorf("workflow run attempt changed from %d to %d while collecting dependency evidence; retry the audit", expected, actual)
	}
	return nil
}

func invalidateCompleteArtifactDownloadMarker(runOutputDir string) error {
	markerPath := filepath.Join(runOutputDir, downloadedArtifactsMarkerDir, string(ArtifactSetAll))
	if err := os.Remove(markerPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to invalidate complete artifact download marker: %w", err)
	}
	return nil
}

func invalidateAgentOutputDownloadMarkers(runOutputDir string) error {
	if err := invalidateCompleteArtifactDownloadMarker(runOutputDir); err != nil {
		return err
	}
	for _, artifact := range []string{constants.AgentArtifactName.String(), constants.AgentOutputFallbackArtifactName.String()} {
		markerPath := filepath.Join(runOutputDir, downloadedArtifactsMarkerDir, artifact)
		if err := os.Remove(markerPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("failed to invalidate %s download marker: %w", artifact, err)
		}
	}
	return nil
}

// auditNeedsContinuationAgentOutput reports whether explicitly requested agent output
// is absent locally. Only sets that request agent output (agent, outcomes, graders)
// include the fallback artifact; sets that use the agent artifact for logs
// (work-queue, mcp, firewall) and default all-artifact audits keep the cache.
func auditNeedsContinuationAgentOutput(cfg auditRunConfig) bool {
	if len(cfg.artifactFilter) == 0 || !artifactMatchesFilter(constants.AgentOutputFallbackArtifactName.String(), cfg.artifactFilter) {
		return false
	}
	return resolveAgentOutputFile(cfg.outputDir, false) == "" &&
		len(findMissingFilterEntries(cfg.artifactFilter, cfg.outputDir)) > 0
}

func auditNeedsDetectionArtifact(cfg auditRunConfig, summary *RunSummary) bool {
	if !artifactMatchesFilter(constants.DetectionArtifactName.String(), cfg.artifactFilter) ||
		hasThreatDetectionArtifact(cfg.outputDir) {
		return false
	}
	if len(cfg.artifactFilter) == 0 {
		if _, found := readDetectionUsageResult(cfg.outputDir); found {
			return false
		}
	}
	for _, job := range summary.JobDetails {
		if normalizeJobName(job.Name) == string(constants.DetectionJobName) {
			return true
		}
	}
	return false
}

func processedRunFromSummary(summary *RunSummary, runOutputDir string) ProcessedRun {
	backfillContinuationRequests(&summary.ContinuationRequests, summary.Run, runOutputDir, false)
	backfillWorkQueueReport(&summary.WorkQueue, runOutputDir)
	if summary.Ledger == nil {
		if activity, err := loadUsageActivitySummary(runOutputDir); err == nil && activity != nil {
			summary.Ledger = activity.Ledger
		}
	}
	gatewaySteeringEvents := summary.GatewaySteeringEvents
	if len(gatewaySteeringEvents) == 0 {
		if events, err := extractGatewaySteeringEvents(runOutputDir); err == nil && len(events) > 0 {
			gatewaySteeringEvents = events
		}
	}
	processedRun := ProcessedRun{
		Run:                     summary.Run,
		AwContext:               summary.AwContext,
		TaskDomain:              summary.TaskDomain,
		BehaviorFingerprint:     summary.BehaviorFingerprint,
		AgenticAssessments:      summary.AgenticAssessments,
		AccessAnalysis:          summary.AccessAnalysis,
		FirewallAnalysis:        summary.FirewallAnalysis,
		PolicyAnalysis:          summary.PolicyAnalysis,
		RedactedDomainsAnalysis: summary.RedactedDomainsAnalysis,
		MissingTools:            summary.MissingTools,
		MissingData:             summary.MissingData,
		Noops:                   summary.Noops,
		Incomplete:              summary.Incomplete,
		ContinuationRequests:    summary.ContinuationRequests,
		MCPFailures:             summary.MCPFailures,
		SkillActivations:        summary.SkillActivations,
		GatewaySteeringEvents:   gatewaySteeringEvents,
		TokenUsage:              summary.TokenUsage,
		ModelRouting:            summary.ModelRouting,
		SafeOutputs:             summary.SafeOutputs,
		WorkingSet:              summary.WorkingSet,
		Ledger:                  summary.Ledger,
		WorkQueue:               summary.WorkQueue,
		Friction:                summary.Friction,
		GitHubRateLimitUsage:    summary.GitHubRateLimitUsage,
		JobDetails:              summary.JobDetails,
	}
	// Run.Turns may be zero on cached-summary paths where the RunSummary was
	// serialised before the run completed. Metrics.Turns is populated from log
	// parsing and is authoritative; backfill here so that audit comparison deltas
	// are computed from an accurate value.
	if processedRun.Run.Turns == 0 && summary.Metrics.Turns > 0 {
		processedRun.Run.Turns = summary.Metrics.Turns
	}
	processedRun.Run.LogsPath = runOutputDir
	return processedRun
}

func shouldSkipAuditRun(runID int64, runOutputDir, experimentFilter, variantFilter, runtimeFilter string) bool {
	if experimentFilter != "" {
		expData := extractExperimentData(runOutputDir)
		if !experimentMatchesFilter(expData, experimentFilter, variantFilter) {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(formatExperimentSkipMessage(runID, experimentFilter, variantFilter)))
			return true
		}
	}
	if runtimeFilter != "" {
		awInfoPath := filepath.Join(runOutputDir, "aw_info.json")
		awInfo, awInfoErr := parseAwInfo(awInfoPath, false)
		runtimeMatches, detectedRuntime := matchRuntimeFilter(awInfo, awInfoErr, runtimeFilter)
		if !runtimeMatches {
			if detectedRuntime == "" {
				detectedRuntime = "unknown"
			}
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Skipping run %d: runtime '%s' does not match filter '%s'", runID, detectedRuntime, runtimeFilter)))
			return true
		}
	}
	return false
}

func prepareAuditWorkflowRun(ctx context.Context, cfg auditRunConfig) (WorkflowRun, error) {
	run, hasLocalCache, useLocalCache, err := fetchAuditRunWithCache(ctx, cfg)
	if err != nil {
		return WorkflowRun{}, err
	}
	if cfg.dependencyEvidence && cfg.jobID == 0 && cfg.attempt > 0 && run.Attempt != cfg.attempt {
		return run, fmt.Errorf("workflow run attempt changed from %d to %d while preparing dependency evidence; retry the audit", cfg.attempt, run.Attempt)
	}
	if !useLocalCache {
		useLocalCache, err = downloadAuditArtifactsIfNeeded(ctx, cfg, run, hasLocalCache)
		if err != nil {
			return run, err
		}
	}
	if !useLocalCache {
		if _, err := downloadRegisteredCustomGraders(ctx, cfg); err != nil {
			return run, err
		}
	}
	if err := verifyDependencyEvidenceRunAttempt(ctx, cfg); err != nil {
		return run, err
	}
	return prepareRunForAnalysis(run, cfg, useLocalCache), nil
}

func fetchAuditRunWithCache(ctx context.Context, cfg auditRunConfig) (WorkflowRun, bool, bool, error) {
	hasLocalCache := fileutil.DirExists(cfg.outputDir) && !fileutil.IsDirEmpty(cfg.outputDir)
	run, err := fetchWorkflowRunMetadata(ctx, cfg.runID, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return WorkflowRun{}, false, false, ctxErr
	}
	if err == nil {
		return run, hasLocalCache, false, nil
	}
	if !isPermissionError(err) {
		return WorkflowRun{}, false, false, err
	}
	if !hasLocalCache {
		return WorkflowRun{}, false, false, cacheRecoveryError(
			"GitHub API access denied and no local cache found.", cfg.runID, cfg.outputDir, err,
		)
	}
	fmt.Fprintln(os.Stderr, console.FormatWarningMessage("GitHub API access denied, but found locally cached artifacts. Processing cached data..."))
	return run, hasLocalCache, true, nil
}

func downloadAuditArtifactsIfNeeded(ctx context.Context, cfg auditRunConfig, run WorkflowRun, hasLocalCache bool) (bool, error) {
	if cfg.verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Run: %s (Status: %s, Conclusion: %s)", run.WorkflowName, run.Status, run.Conclusion)))
	}
	auditLog.Printf("Downloading artifacts for run %d", cfg.runID)
	err := downloadRunArtifacts(ctx, downloadArtifactsOptions{runID: cfg.runID, outputDir: cfg.outputDir, verbose: cfg.verbose, owner: cfg.owner, repo: cfg.repo, hostname: cfg.hostname, artifactFilter: cfg.artifactFilter, includeWorkQueue: cfg.includeWorkQueue})
	if err == nil || errors.Is(err, ErrNoArtifacts) {
		downloadLegacyEvalsArtifactIfNeeded(ctx, cfg)
		if errors.Is(err, ErrNoArtifacts) {
			auditLog.Printf("No artifacts found for run %d", cfg.runID)
			if cfg.verbose {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage("No artifacts attached to this run. Proceeding with metadata-only audit."))
			}
		}
		return false, nil
	}
	if isPermissionError(err) && hasLocalCache {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Artifact download failed due to permissions, but found locally cached artifacts. Processing cached data..."))
		return true, nil
	}
	if isPermissionError(err) {
		return false, cacheRecoveryError("could not download artifacts due to permissions and no local cache was found; expected a token with actions:read access or a local cache directory.", cfg.runID, cfg.outputDir, err)
	}
	return false, fmt.Errorf("could not download artifacts, expected the run to have completed and artifacts to still be available: %w", err)
}

func downloadLegacyEvalsArtifactIfNeeded(ctx context.Context, cfg auditRunConfig) {
	if !cfg.evalsArtifactRequested || runHasEvals(cfg.outputDir, cfg.verbose) {
		return
	}
	auditLog.Printf("Evals not found in usage artifact for run %d, attempting fallback download of dedicated evals artifact", cfg.runID)
	evalsArtifactFilter := []string{constants.EvalsArtifactName.String()}
	if err := downloadRunArtifacts(ctx, downloadArtifactsOptions{runID: cfg.runID, outputDir: cfg.outputDir, verbose: cfg.verbose, owner: cfg.owner, repo: cfg.repo, hostname: cfg.hostname, artifactFilter: evalsArtifactFilter}); err != nil {
		auditLog.Printf("Fallback evals artifact download failed for run %d: %v", cfg.runID, err)
		if cfg.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Evals not found in usage artifact for run %d and fallback download failed: %v", cfg.runID, err)))
		}
		return
	}
	auditLog.Printf("Fallback evals artifact downloaded for run %d", cfg.runID)
}

func cacheRecoveryError(message string, runID int64, runOutputDir string, err error) error {
	return fmt.Errorf("%s\n\n"+
		"To download artifacts, use the GitHub MCP server:\n\n"+
		"1. Use the github-mcp-server tool 'download_workflow_run_artifacts' with:\n"+
		"   - run_id: %d\n"+
		"   - output_directory: %s\n\n"+
		"2. After downloading, run this audit command again to analyze the cached artifacts.\n\n"+
		"Original error: %w", message, runID, runOutputDir, err)
}

func prepareRunForAnalysis(run WorkflowRun, cfg auditRunConfig, useLocalCache bool) WorkflowRun {
	if useLocalCache && run.DatabaseID == 0 {
		run = WorkflowRun{
			DatabaseID:   cfg.runID,
			WorkflowName: fmt.Sprintf("Workflow Run %d", cfg.runID),
			Status:       "unknown",
			LogsPath:     cfg.outputDir,
		}
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Using locally cached artifacts without metadata. Some report details may be unavailable."))
	}
	run.LogsPath = cfg.outputDir
	if !run.StartedAt.IsZero() && !run.UpdatedAt.IsZero() {
		run.Duration = run.UpdatedAt.Sub(run.StartedAt)
	}
	return run
}

// shouldSkipForEvals returns true when evals filtering is active but no evals results
// are found locally after download. It logs the skip decision and, when verbose, prints
// an info message to stderr. Call this only after artifact download has completed.
func shouldSkipForEvals(ctx context.Context, cfg auditRunConfig, run WorkflowRun) bool {
	if !cfg.evalsOnly {
		return false
	}
	if runHasEvals(cfg.outputDir, cfg.verbose) ||
		ensureEvalsResultsFromBranch(ctx, run, cfg.outputDir, cfg.owner, cfg.repo, cfg.hostname, cfg.verbose) {
		return false
	}
	auditLog.Printf("Skipping run %d: no evals results found (filtered by --evals)", cfg.runID)
	if cfg.verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Skipping run %d: workflow does not have evals results (filtered by --evals)", cfg.runID)))
	}
	return true
}
