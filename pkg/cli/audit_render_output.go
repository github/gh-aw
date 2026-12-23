package cli

// audit_render_output.go: rendering of the final audit report/output and
// post-processing of agent and firewall logs.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/fileutil"
)

// renderAuditReport builds and renders the audit report from a fully-populated processedRun.
// It is called both when serving from a cached run summary and after a fresh processing pass,
// ensuring that the two paths produce identical output.
func renderAuditReport(ctx context.Context, processedRun ProcessedRun, metrics LogMetrics, mcpToolUsage *MCPToolUsageData, opts AuditOptions) error {
	return renderAuditReportWithCollector(ctx, processedRun, metrics, mcpToolUsage, opts, nil)
}

func renderAuditReportWithCollector(ctx context.Context, processedRun ProcessedRun, metrics LogMetrics, mcpToolUsage *MCPToolUsageData, opts AuditOptions, collect func(context.Context, AuditDependencyEvidenceConfig) ([]AuditDependencyObservation, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	runID := processedRun.Run.DatabaseID
	runOutputDir := opts.OutputDir
	auditLog.Printf("Rendering audit report for run %d (noBaseline=%t, group=%t)", runID, opts.NoBaseline, opts.Group)
	processedRun.Run.SafeItemsCount = len(resolveCreatedItems(runOutputDir, processedRun.SafeOutputs))
	auditData, err := loadOrBuildAuditData(ctx, processedRun, metrics, mcpToolUsage, runOutputDir, opts)
	if err != nil {
		return err
	}
	// Companion inventories may have been added after this report was cached.
	auditData.DownloadedFiles = extractDownloadedFiles(runOutputDir)
	if auditData.Ledger == nil {
		auditData.Ledger = processedRun.Ledger
	}
	// Reparse raw session evidence even when an older audit cache omitted it.
	auditData.DurableSession = readDurableSessionReport(runOutputDir, processedRun.Run, hasDurableRestoreStep(processedRun.JobDetails))
	// NoBaseline runs avoid writing audit-cache changes, including queue backfills.
	continuationRequestsUpdated := mergeContinuationRequestsIntoAudit(&auditData, processedRun.ContinuationRequests)
	workQueueUpdated := mergeWorkQueueReport(&auditData.WorkQueue, processedRun.WorkQueue)
	if (continuationRequestsUpdated || workQueueUpdated) && !opts.NoBaseline {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writeAuditData(runOutputDir, auditData); err != nil {
			return err
		}
	}
	if opts.Delivery || opts.Adoption {
		processedRun.Run.LogsPath = runOutputDir
		report, err := collectRunLifecycle(ctx, processedRun, nil, opts.Verbose, opts.Adoption)
		if err != nil {
			return err
		}
		auditData.Delivery = report.Delivery
		if opts.Adoption {
			auditData.Outcomes, auditData.OutcomeSummary = report.Items, &report.Summary
		}
	}
	auditData.DependencyEvidence = nil
	var evidenceErr error
	if collect != nil {
		observations, err := collect(ctx, AuditDependencyEvidenceConfig{
			Hostname: opts.Hostname, Owner: opts.Owner, Repo: opts.Repo,
			RunID: runID, Attempt: processedRun.Run.Attempt,
		})
		observations = normalizeAuditDependencyEvidence(observations)
		auditData.DependencyEvidence = &observations
		evidenceErr = err
	}
	return renderAuditReportWithEvidenceError(ctx, auditData, opts, evidenceErr)
}

func renderAuditReportWithEvidenceError(ctx context.Context, auditData AuditData, opts AuditOptions, evidenceErr error) error {
	if errors.Is(evidenceErr, context.DeadlineExceeded) {
		return evidenceErr
	}
	return errors.Join(renderPreparedAuditReport(ctx, auditData, opts), evidenceErr)
}

// loadOrBuildAuditData returns the cached full audit data for the run, or builds
// and persists it (unless baseline comparison was opted out).
func loadOrBuildAuditData(ctx context.Context, processedRun ProcessedRun, metrics LogMetrics, mcpToolUsage *MCPToolUsageData, runOutputDir string, opts AuditOptions) (AuditData, error) {
	if auditData, ok := loadCachedAuditData(runOutputDir, processedRun.Run, auditCacheSourceFull); ok {
		// A cached entry always carries the default (baseline) comparison, so drop it
		// when the caller opted out of baseline comparison.
		if opts.NoBaseline {
			auditData.Comparison = noBaselineComparison()
		}
		return auditData, nil
	}
	auditData, err := buildRenderedAuditDataFromCache(ctx, processedRun, metrics, mcpToolUsage, runOutputDir, opts)
	if err != nil {
		return auditData, err
	}
	if err := ctx.Err(); err != nil {
		return auditData, err
	}
	auditData.CacheSource = auditCacheSourceFull
	auditData.SchemaVersion = auditSchemaVersion
	// Never persist an opt-out result: it would be reused as the full cache entry
	// by a later default audit and suppress its baseline comparison.
	if !opts.NoBaseline {
		if err := writeAuditData(runOutputDir, auditData); err != nil {
			return auditData, err
		}
	}
	return auditData, nil
}

func renderPreparedAuditReport(ctx context.Context, auditData AuditData, opts AuditOptions) error {
	runID := auditData.Overview.RunID
	runOutputDir := opts.OutputDir
	if opts.Group {
		parseAuditLogsIfRequested(ctx, runID, runOutputDir, opts)
		return nil
	}
	// Query-specific evidence never enters the shared deterministic audit cache.
	auditData.EvidenceSearch = nil
	auditData.ModelCatalog = nil
	if opts.Models {
		auditData.ModelCatalog = buildAuditModelCatalog(runOutputDir)
	}
	if opts.Search != "" {
		search, err := searchAuditSession(ctx, runOutputDir, runID, opts.Search, opts.SearchLimit)
		if err != nil {
			return fmt.Errorf("failed to search audit evidence: %w", err)
		}
		auditData.EvidenceSearch = search
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := renderAuditOutput(auditData, runOutputDir, opts.JSONOutput, opts.Verbose); err != nil {
		return err
	}
	renderAuditGatewayMetrics(runOutputDir, opts.Verbose)
	renderAuditUnifiedTimeline(runOutputDir, opts.Verbose)
	parseAuditLogsIfRequested(ctx, runID, runOutputDir, opts)
	renderAuditCompletion(runOutputDir, opts.JSONOutput)
	return nil
}

func buildRenderedAuditDataFromCache(ctx context.Context, processedRun ProcessedRun, metrics LogMetrics, mcpToolUsage *MCPToolUsageData, runOutputDir string, opts AuditOptions) (AuditData, error) {
	auditData, ok := loadCachedAuditData(runOutputDir, processedRun.Run, auditCacheSourceLogs)
	if !ok {
		return buildRenderedAuditData(ctx, processedRun, metrics, mcpToolUsage, runOutputDir, opts)
	}
	if auditData.Ledger == nil {
		auditData.Ledger = processedRun.Ledger
	}
	mergeWorkQueueReport(&auditData.WorkQueue, processedRun.WorkQueue)
	createdItems := resolveCreatedItems(runOutputDir, processedRun.SafeOutputs)
	comparison, err := buildRenderedAuditComparison(ctx, processedRun, createdItems, runOutputDir, opts)
	if err != nil {
		return AuditData{}, err
	}
	auditData.Comparison = comparison
	return auditData, nil
}

func buildRenderedAuditData(ctx context.Context, processedRun ProcessedRun, metrics LogMetrics, mcpToolUsage *MCPToolUsageData, runOutputDir string, opts AuditOptions) (AuditData, error) {
	currentCreatedItems := resolveCreatedItems(runOutputDir, processedRun.SafeOutputs)
	auditData := buildAuditData(ctx, processedRun, metrics, mcpToolUsage)
	comparison, err := buildRenderedAuditComparison(ctx, processedRun, currentCreatedItems, runOutputDir, opts)
	if err != nil {
		return AuditData{}, err
	}
	auditData.Comparison = comparison
	return auditData, nil
}

func buildRenderedAuditComparison(ctx context.Context, processedRun ProcessedRun, createdItems []CreatedItemReport, runOutputDir string, opts AuditOptions) (*AuditComparisonData, error) {
	if opts.NoBaseline {
		return noBaselineComparison(), nil
	}
	currentSnapshot := buildAuditComparisonSnapshot(processedRun, createdItems)
	return buildAuditComparisonForRun(ctx, processedRun, currentSnapshot, runOutputDir, opts.Owner, opts.Repo, opts.Hostname, opts.Verbose)
}

// noBaselineComparison is the comparison payload used when baseline discovery is disabled.
func noBaselineComparison() *AuditComparisonData {
	return &AuditComparisonData{BaselineFound: false}
}

func renderAuditOutput(auditData AuditData, runOutputDir string, jsonOutput, verbose bool) error {
	if jsonOutput {
		if err := renderJSON(auditData); err != nil {
			return fmt.Errorf("failed to render JSON output: %w", err)
		}
		return nil
	}
	renderConsole(auditData, runOutputDir)
	if auditData.Delivery != nil {
		data := LogsData{Delivery: []DeliveryData{*auditData.Delivery}}
		if auditData.OutcomeSummary != nil {
			data.Outcomes = []OutcomesData{{
				RunID: auditData.Overview.RunID, Workflow: auditData.Overview.WorkflowName,
				Items: auditData.Outcomes, Summary: *auditData.OutcomeSummary,
			}}
		}
		if err := renderLogsOutcomes(os.Stdout, data); err != nil {
			return err
		}
	}
	if verbose {
		auditLog.Printf("Rendered console audit report for %s", runOutputDir)
	}
	return nil
}

func renderAuditGatewayMetrics(runOutputDir string, verbose bool) {
	gatewayMetrics, err := parseGatewayLogs(runOutputDir, verbose)
	if err != nil {
		return
	}
	if metricsOutput := renderGatewayMetricsTable(gatewayMetrics, verbose); metricsOutput != "" {
		fmt.Fprint(os.Stderr, metricsOutput)
	}
}

// renderAuditUnifiedTimeline builds the unified event timeline from the run output
// directory (combining MCP Gateway, AWF firewall, and agent events) and writes the
// rendered table to stderr.  It is a no-op when no events can be collected.
func renderAuditUnifiedTimeline(runOutputDir string, verbose bool) {
	events, err := BuildUnifiedTimeline(runOutputDir, verbose)
	if err != nil {
		auditLog.Printf("BuildUnifiedTimeline error for %s: %v", runOutputDir, err)
		return
	}
	if output := renderUnifiedTimeline(events); output != "" {
		fmt.Fprint(os.Stderr, output)
	}
}

func parseAuditLogsIfRequested(ctx context.Context, runID int64, runOutputDir string, opts AuditOptions) {
	if !opts.Parse {
		return
	}
	auditLog.Printf("Parsing agent and firewall logs for run %d", runID)
	parseAgentLogIfRequested(ctx, runID, runOutputDir, opts.Verbose)
	parseFirewallLogsIfRequested(ctx, runID, runOutputDir, opts.Verbose)
}

func parseAgentLogIfRequested(ctx context.Context, runID int64, runOutputDir string, verbose bool) {
	rendered, err := parsePersistedAgentLog(ctx, runOutputDir)
	if !rendered && err == nil {
		awInfoPath := filepath.Join(runOutputDir, "aw_info.json")
		engine := extractEngineFromAwInfo(awInfoPath, verbose)
		if engine == nil {
			if verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No engine detected (aw_info.json missing or invalid); skipping agent log rendering"))
			}
			return
		}
		err = parseAgentLog(ctx, runOutputDir, engine, verbose)
	}
	reportParseOutcome(runID, runOutputDir, "agent log", "log", "log.md", verbose, err)
}

func parseFirewallLogsIfRequested(ctx context.Context, runID int64, runOutputDir string, verbose bool) {
	err := parseFirewallLogs(ctx, runOutputDir, verbose)
	reportParseOutcome(runID, runOutputDir, "firewall logs", "firewall logs", "firewall.md", verbose, err)
}

func reportParseOutcome(runID int64, runOutputDir, warnLabel, successLabel, outputFileName string, verbose bool, err error) {
	if err != nil {
		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to parse %s for run %d: %v", warnLabel, runID, err)))
		}
		return
	}
	outputPath := filepath.Join(runOutputDir, outputFileName)
	if fileutil.FileExists(outputPath) {
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf("Parsed %s for run %d → %s", successLabel, runID, outputPath)))
	}
}

func renderAuditCompletion(runOutputDir string, jsonOutput bool) {
	if jsonOutput {
		return
	}
	auditLog.Printf("Audit complete for %s", runOutputDir)
	absOutputDir, _ := filepath.Abs(runOutputDir)
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Audit complete. Logs saved to "+absOutputDir))
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Use --artifacts to select specific artifact sets (agent, firewall, mcp, activation, detection, etc.)"))
}
