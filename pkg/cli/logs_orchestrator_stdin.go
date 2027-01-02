// This file provides command-line interface functionality for gh-aw.
// This file (logs_orchestrator_stdin.go) contains DownloadWorkflowLogsFromStdin,
// the stdin-driven run-discovery and processing path used when --stdin is passed
// to the logs command.

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/parser"
)

// DownloadWorkflowLogsFromStdin fetches and processes workflow run logs for runs
// provided as IDs or URLs, bypassing the GitHub API run-discovery step.
// This is used when the --stdin flag is passed to the logs command.
func DownloadWorkflowLogsFromStdin(ctx context.Context, opts StdinLogsOptions) (err error) { //nolint:largefunc // Existing stdin orchestration remains centralized.
	opts = normalizeStdinLogsOptions(opts)
	timeout := logsTimeoutDuration(opts.TimeoutDuration, opts.Timeout, opts.TimeoutSeconds)
	if opts.Delivery || opts.Outcomes {
		var cancel context.CancelFunc
		ctx, cancel = lifecycleLogsDurationContext(ctx, timeout, 0)
		defer cancelLogsDownload(cancel)
	}
	ctx, stream, finish := startLogsJSONL(ctx, opts.Format, opts.Verbose, workQueueEvidenceRequested(opts.ArtifactSets) || len(ResolveArtifactFilter(opts.ArtifactSets)) == 0)
	defer finish(&err)
	logsOrchestratorLog.Printf("Starting stdin log download: runs=%d, outputDir=%s", len(opts.RunURLs), opts.OutputDir)

	if err := ValidateArtifactSets(opts.ArtifactSets); err != nil {
		return err
	}
	if err := validateMaxStorageMB(opts.MaxStorageMB); err != nil {
		return err
	}
	artifactFilter := ResolveArtifactFilter(opts.ArtifactSets)
	if len(artifactFilter) > 0 {
		logsOrchestratorLog.Printf("Artifact filter active: %v", artifactFilter)
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Artifact filter: downloading only "+strings.Join(artifactFilter, ", ")))
		}
	}
	preparedCachedJSONL, err := prepareCachedLogsJSONLPath(opts.CachedJSONL)
	if err != nil {
		return err
	}
	var cachedRuns cachedLogsRuns
	if preparedCachedJSONL.cache != nil {
		cachedRuns = preparedCachedJSONL.cache.runs
	}
	if !cachedJSONLCanSatisfy(artifactFilter, opts.Parse, opts.Train, opts.ToolGraph) {
		cachedRuns = nil
	}
	cachedJSONLWriter := preparedCachedJSONL.writer
	defer func() {
		err = errors.Join(err, finalizeCachedLogsJSONL(cachedJSONLWriter, preparedCachedJSONL.sourcePaths, preparedCachedJSONL.wildcard, opts.StartDate, opts.EndDate))
	}()

	if err := ensureLogsGitignore(); err != nil {
		logsOrchestratorLog.Printf("Failed to ensure logs .gitignore: %v", err)
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to ensure .github/aw/logs/.gitignore: %v", err)))
		}
	}

	select {
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Operation cancelled"))
		return ctx.Err()
	default:
	}

	if len(opts.RunURLs) == 0 {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("No run IDs or URLs provided on stdin"))
		if opts.Harbor {
			if err := exportLogsHarbor(ctx, opts.OutputDir, nil, opts.AdditionalGraders); err != nil {
				return fmt.Errorf("harbor export: %w", err)
			}
		}
		if stream != nil {
			data := buildLogsData([]ProcessedRun{}, opts.OutputDir, nil)
			data.Message = "No run IDs or URLs provided on stdin."
			return stream.summary(data)
		}
		return nil
	}
	// Parse owner/repo (and optional GHES host) from --repo override if provided.
	// Accepted formats: "owner/repo" or "HOST/owner/repo".
	var hostOverride, ownerOverride, repoNameOverride string
	if opts.RepoOverride != "" {
		parts := strings.SplitN(opts.RepoOverride, "/", 3)
		switch len(parts) {
		case 3: // HOST/owner/repo
			if parts[0] == "" || parts[1] == "" || parts[2] == "" { //nolint:uncheckedsliceindex // This switch case requires len(parts) == 3.
				return fmt.Errorf("invalid repository format '%s': expected '[HOST/]owner/repo'", opts.RepoOverride)
			}
			hostOverride, ownerOverride, repoNameOverride = parts[0], parts[1], parts[2] //nolint:uncheckedsliceindex // This switch case requires len(parts) == 3.
		case 2: // owner/repo
			if parts[0] == "" || parts[1] == "" { //nolint:uncheckedsliceindex // This switch case requires len(parts) == 2.
				return fmt.Errorf("invalid repository format '%s': expected '[HOST/]owner/repo'", opts.RepoOverride)
			}
			ownerOverride, repoNameOverride = parts[0], parts[1] //nolint:uncheckedsliceindex // This switch case requires len(parts) == 2.
		default:
			return fmt.Errorf("invalid repository format '%s': expected '[HOST/]owner/repo'", opts.RepoOverride)
		}
	}
	rateLimitHosts := make([]string, 0, len(opts.RunURLs))
	seenRateLimitHosts := make(map[string]struct{}, len(opts.RunURLs))
	for _, rawURL := range opts.RunURLs {
		components, err := parser.ParseRunURLExtended(rawURL)
		if err != nil {
			continue
		}
		host := components.Host
		if host == "" {
			host = hostOverride
		}
		host = normalizedGitHubAPIHost(host)
		if _, ok := seenRateLimitHosts[host]; ok {
			continue
		}
		seenRateLimitHosts[host] = struct{}{}
		rateLimitHosts = append(rateLimitHosts, host)
	}
	if len(rateLimitHosts) == 0 {
		rateLimitHosts = append(rateLimitHosts, normalizedGitHubAPIHost(hostOverride))
	}
	allAPIRateLimits := startGitHubAPIRateLimitReports(ctx, rateLimitHosts)

	// Start timeout timer if specified.
	activeCtx, cancelTimeout, _, _ := buildLogsDurationContext(ctx, timeout, opts.Verbose)
	defer cancelLogsDownload(cancelTimeout)

	if opts.Verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Fetching metadata for %d runs from stdin...", len(opts.RunURLs))))
	}

	// Build WorkflowRun objects by fetching metadata for each provided URL.
	var runs []WorkflowRun
	for _, rawURL := range opts.RunURLs {
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Operation cancelled"))
			return ctx.Err()
		default:
		}

		if errors.Is(activeCtx.Err(), context.DeadlineExceeded) {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Timeout reached before all run metadata could be fetched"))
			break
		}

		components, err := parser.ParseRunURLExtended(rawURL)
		if err != nil {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Skipping invalid run %q: %v", rawURL, err)))
			continue
		}

		// Prefer owner/repo embedded in the URL; fall back to --repo override.
		// If neither source provides owner, the run cannot be fetched — return an
		// actionable error rather than silently continuing with a broken API call.
		owner := components.Owner
		repo := components.Repo
		host := components.Host
		if owner == "" {
			owner = ownerOverride
			repo = repoNameOverride
			if host == "" {
				host = hostOverride
			}
		}
		if owner == "" {
			return fmt.Errorf("run %q does not include repository information; pass --repo owner/repo or provide full run URLs", rawURL)
		}

		stream.emit(logsJSONLEvent{Type: "progress", Stage: "fetching", RunID: components.Number, Repository: path.Join(owner, repo)})
		run, err := fetchWorkflowRunMetadata(activeCtx, components.Number, owner, repo, host, opts.Verbose)
		if err != nil {
			stream.emit(logsJSONLEvent{Type: "progress", Stage: "failed", RunID: components.Number, Repository: path.Join(owner, repo), Message: err.Error()})
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Skipping run %d: failed to fetch metadata: %v", components.Number, err)))
			continue
		}
		runs = append(runs, run)
		stream.emit(logsJSONLEvent{Type: "progress", Stage: "discovered", RunID: run.DatabaseID, Repository: run.Repository, Count: 1})
	}
	logsOrchestratorLog.Printf("Resolved %d/%d run(s) from stdin input", len(runs), len(opts.RunURLs))
	if err := ctx.Err(); err != nil {
		return err
	}
	timeoutReached := errors.Is(activeCtx.Err(), context.DeadlineExceeded)

	if len(runs) == 0 {
		finishGitHubAPIRateLimitReports(ctx, allAPIRateLimits, opts.JSONOutput)
		cacheGitHubAPIRateLimitReports(cachedJSONLWriter, allAPIRateLimits...)
		message := "No runs found. No valid runs could be loaded from the provided input."
		if timeoutReached {
			message = noRunsMessage("", true, false)
		}
		if err := emitStdinEmptySummary(stream, opts, message, allAPIRateLimits); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(message))
		if opts.Harbor {
			if err := exportLogsHarbor(ctx, opts.OutputDir, nil, opts.AdditionalGraders); err != nil {
				return fmt.Errorf("harbor export: %w", err)
			}
		}
		return nil
	}

	// Download artifacts for all runs concurrently.
	storageLimit := newLogsStorageLimit(opts.OutputDir, opts.MaxStorageMB, opts.PruneOlderRuns)
	filters := runFilterOpts{
		engine:            opts.Engine,
		runtime:           opts.Runtime,
		noStaged:          opts.NoStaged,
		dryRun:            opts.DryRun,
		noDryRun:          opts.NoDryRun,
		firewallOnly:      opts.FirewallOnly,
		noFirewall:        opts.NoFirewall,
		safeOutputType:    opts.SafeOutputType,
		filteredIntegrity: opts.FilteredIntegrity,
		evalsOnly:         opts.EvalsOnly,
		gradersOnly:       opts.GradersOnly,
	}
	collectionStats := &logsCollectionStats{}
	collectionStats.recordDiscovered(len(runs))

	// Process download results applying the same filters as DownloadWorkflowLogs.
	var processedRuns []ProcessedRun
	var storageLimitReached bool
	var downloadResults []DownloadResult
	if stream != nil {
		var processingErr error
		processedRuns, _, storageLimitReached = appendProcessedWorkflowRuns(activeCtx, nil, runs, 0, processWorkflowRunBatchOptions{
			count:             len(runs),
			outputDir:         opts.OutputDir,
			verbose:           opts.Verbose,
			repoOverride:      opts.RepoOverride,
			artifactFilter:    artifactFilter,
			evalsOnly:         opts.EvalsOnly,
			artifactSets:      opts.ArtifactSets,
			parse:             opts.Parse,
			filters:           filters,
			storageLimit:      storageLimit,
			cachedRuns:        cachedRuns,
			cachedJSONLWriter: cachedJSONLWriter,
			collectionStats:   collectionStats,
			atifError:         &processingErr,
		})
		if processingErr != nil {
			return processingErr
		}
	} else {
		downloadResults = downloadRunArtifactsConcurrent(activeCtx, runs, runArtifactsConcurrentOptions{outputDir: opts.OutputDir, verbose: opts.Verbose, maxRuns: len(runs), repoOverride: opts.RepoOverride, artifactFilter: artifactFilter, evalsOnly: opts.EvalsOnly, artifactSets: opts.ArtifactSets, storageLimit: storageLimit, cachedRuns: cachedRuns, filters: filters})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	timeoutReached = timeoutReached || errors.Is(activeCtx.Err(), context.DeadlineExceeded)
	for _, result := range downloadResults {
		collectionStats.recordResult(result)
		if result.CachedRun != nil {
			processedRun := processedRunFromCachedData(*result.CachedRun, result.cachedAudit, opts.OutputDir)
			if err := exportLogsATIF(ctx, processedRun.Run, opts.OutputDir, storageLimit, false); err != nil {
				return fmt.Errorf("ATIF export for run %d: %w", processedRun.Run.DatabaseID, err)
			}
			processedRuns = append(processedRuns, processedRun)
			continue
		}
		if errors.Is(result.Error, errLogsStorageLimitReached) {
			storageLimitReached = true
			logsOrchestratorLog.Print("Storage limit reached while processing stdin runs")
		}
		if result.Skipped {
			if opts.Verbose && result.Error != nil {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Skipping run %d: %v", result.Run.DatabaseID, result.Error)))
			}
			finalizeLogsRunDownload(storageLimit, result)
			continue
		}

		if result.Error != nil {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to download artifacts for run %d: %v", result.Run.DatabaseID, result.Error)))
			finalizeLogsRunDownload(storageLimit, result)
			continue
		}

		if applyRunFilters(ctx, result, filters, opts.Verbose) {
			finalizeLogsRunDownload(storageLimit, result)
			continue
		}

		processedRun := buildProcessedRun(ctx, result, opts.Verbose, false)
		if opts.Parse {
			awInfoPath := filepath.Join(result.LogsPath, "aw_info.json")
			detectedEngine := extractEngineFromAwInfo(awInfoPath, opts.Verbose)
			if err := parseAgentLog(ctx, result.LogsPath, detectedEngine, opts.Verbose); err != nil {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to parse log for run %d: %v", processedRun.Run.DatabaseID, err)))
			} else {
				logMdPath := filepath.Join(result.LogsPath, "log.md")
				if fileutil.FileExists(logMdPath) {
					fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf("Parsed log for run %d → %s", processedRun.Run.DatabaseID, logMdPath)))
				}
			}
			if err := parseFirewallLogs(ctx, result.LogsPath, opts.Verbose); err != nil {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to parse firewall logs for run %d: %v", processedRun.Run.DatabaseID, err)))
			} else {
				firewallMdPath := filepath.Join(result.LogsPath, "firewall.md")
				if fileutil.FileExists(firewallMdPath) {
					fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf("Parsed firewall logs for run %d → %s", processedRun.Run.DatabaseID, firewallMdPath)))
				}
			}
		}

		if err := exportLogsATIF(ctx, processedRun.Run, opts.OutputDir, storageLimit, result.storageReserved); err != nil {
			finalizeLogsRunDownload(storageLimit, result)
			return fmt.Errorf("ATIF export for run %d: %w", processedRun.Run.DatabaseID, err)
		}
		processedRuns = append(processedRuns, processedRun)
		if err := cachedJSONLWriter.Append(processedRun); err != nil {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(err.Error()))
		}
		finalizeLogsRunDownload(storageLimit, result)
	}
	if opts.CachedJSONL != "" {
		renderLogsCollectionStats(collectionStats)
	}
	logsOrchestratorLog.Printf("Processed %d run(s) into output (storageLimitReached=%t)", len(processedRuns), storageLimitReached)
	if opts.Harbor {
		if err := exportLogsHarbor(ctx, opts.OutputDir, processedRuns, opts.AdditionalGraders); err != nil {
			return fmt.Errorf("harbor export: %w", err)
		}
	}

	if len(processedRuns) == 0 {
		finishGitHubAPIRateLimitReports(ctx, allAPIRateLimits, opts.JSONOutput)
		cacheGitHubAPIRateLimitReports(cachedJSONLWriter, allAPIRateLimits...)
		renderLogsDownloadStatsSummary(collectionStats, allAPIRateLimits...)
		if err := emitStdinEmptySummary(stream, opts, noRunsMessage("", timeoutReached, storageLimitReached), allAPIRateLimits); err != nil {
			return err
		}
		if timeoutReached {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Timeout reached before any runs could be processed"))
		} else if storageLimitReached {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Storage limit reached before any new runs could be processed"))
		} else {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("No workflow runs with artifacts found matching the specified criteria"))
		}
		return nil
	}

	message := ""
	if timeoutReached {
		message = "Timeout reached. Results are partial because some input runs were not downloaded."
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(message))
	} else if storageLimitReached {
		message = "Storage limit reached. Results are partial because some input runs were not downloaded."
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(message))
	}
	var outcomeReports []OutcomesData
	if opts.Outcomes || opts.Delivery {
		outcomeReports, err = collectLogsLifecycles(ctx, processedRuns, opts.OutcomesDir, opts.Verbose, opts.Outcomes, preparedCachedJSONL.cache)
		if err != nil {
			return err
		}
		if err := cacheLogsLifecycles(cachedJSONLWriter, outcomeReports); err != nil {
			return err
		}
	}
	finishGitHubAPIRateLimitReports(ctx, allAPIRateLimits, opts.JSONOutput)
	cacheGitHubAPIRateLimitReports(cachedJSONLWriter, allAPIRateLimits...)
	apiRateLimit, apiRateLimits := partitionGitHubAPIRateLimitReports(allAPIRateLimits)
	renderLogsDownloadStatsSummary(collectionStats, allAPIRateLimits...)
	return renderLogsOutput(processedRuns, renderLogsOutputOptions{
		jsonlStream:       stream,
		outputDir:         opts.OutputDir,
		summaryFile:       opts.SummaryFile,
		format:            opts.Format,
		reportFile:        opts.ReportFile,
		jsonOutput:        opts.JSONOutput,
		episodes:          opts.Episodes,
		toolGraph:         opts.ToolGraph,
		train:             opts.Train,
		drain3Weights:     opts.Drain3Weights,
		audit:             opts.Audit,
		message:           message,
		verbose:           opts.Verbose,
		artifactFilter:    artifactFilter,
		includeWorkQueue:  workQueueEvidenceRequested(opts.ArtifactSets),
		apiRateLimit:      apiRateLimit,
		apiRateLimits:     apiRateLimits,
		cachedJSONLWriter: cachedJSONLWriter,
		outcomeReports:    outcomeReports,
	})
}

func emitStdinEmptySummary(stream *logsJSONLStream, opts StdinLogsOptions, message string, reports []*GitHubAPIRateLimitReport) error {
	if !opts.JSONOutput && stream == nil {
		return nil
	}
	apiRateLimit, apiRateLimits := partitionGitHubAPIRateLimitReports(reports)
	logsData := buildLogsData([]ProcessedRun{}, opts.OutputDir, nil)
	logsData.GitHubAPIRateLimit = populatedGitHubAPIRateLimitReport(apiRateLimit)
	logsData.GitHubAPIRateLimits = populatedGitHubAPIRateLimitReports(apiRateLimits)
	logsData.Message = message
	if stream != nil {
		return stream.summary(logsData)
	}
	if err := renderLogsJSON(logsData, opts.Verbose); err != nil {
		return fmt.Errorf("failed to render JSON output: %w", err)
	}
	return nil
}
