package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/detector"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const detectorFlag = "detector"

type historicalDetectorConfig struct {
	Grader         string                   `json:"grader"`
	BaselineBefore string                   `json:"baseline_before,omitempty"`
	Threshold      detector.ThresholdConfig `json:"threshold"`
}

type historicalDetectorReport struct {
	Version        int                          `json:"version"`
	Config         historicalDetectorConfig     `json:"config"`
	Implementation graderArtifactImplementation `json:"implementation"`
	Unit           string                       `json:"unit"`
	PrimaryMetric  string                       `json:"primary_metric,omitempty"`
	Exclusions     map[string]int               `json:"exclusions"`
	Evaluation     detector.Evaluation          `json:"evaluation"`
}

type detectorRunSource func(context.Context, WorkflowRun, string) (graderArtifactResult, string, error)

func addHistoricalDetectorFlag(cmd *cobra.Command) {
	cmd.Flags().String(detectorFlag, "", "Replay a threshold detector from a JSON configuration file; emit a dedicated JSON report")
}

func loadHistoricalDetectorConfig(path string) (historicalDetectorConfig, error) {
	var cfg historicalDetectorConfig
	f, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	const maxConfigBytes = 4096
	raw, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return cfg, err
	}
	if len(raw) > maxConfigBytes {
		return cfg, errors.New("detector configuration exceeds 4096 bytes")
	}
	reader := json.NewDecoder(bytes.NewReader(raw))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid detector configuration: %w", err)
	}
	if err := reader.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return cfg, errors.New("unexpected trailing detector configuration data")
	}
	var required struct {
		Threshold struct {
			Mode   string   `json:"mode"`
			Value  *float64 `json:"threshold"`
			Bounds *struct {
				Lower *float64 `json:"lower"`
				Upper *float64 `json:"upper"`
			} `json:"bounds"`
		} `json:"threshold"`
	}
	if err := json.Unmarshal(raw, &required); err != nil || required.Threshold.Value == nil {
		return cfg, errors.New("detector configuration requires an explicit threshold")
	}
	if required.Threshold.Mode == string(detector.Confidence) &&
		(required.Threshold.Bounds == nil || required.Threshold.Bounds.Lower == nil || required.Threshold.Bounds.Upper == nil) {
		return cfg, errors.New("confidence detector configuration requires explicit lower and upper bounds")
	}
	return cfg, nil
}

func (c historicalDetectorConfig) prepare() (*detector.Threshold, time.Time, error) {
	if strings.TrimSpace(c.Grader) == "" {
		return nil, time.Time{}, errors.New("detector configuration requires a grader ID")
	}
	t, err := detector.NewThreshold(c.Threshold)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("invalid detector threshold: %w", err)
	}
	if c.Threshold.Mode == detector.Absolute {
		if c.BaselineBefore != "" {
			return nil, time.Time{}, errors.New("baseline_before is not used in absolute mode")
		}
		return t, time.Time{}, nil
	}
	cutoff, err := time.Parse(time.RFC3339, c.BaselineBefore)
	if err != nil || cutoff.IsZero() {
		return nil, time.Time{}, errors.New("relative and confidence modes require an RFC 3339 baseline_before")
	}
	return t, cutoff, nil
}

func validateDetectorFlags(cmd *cobra.Command, allowed ...string) error {
	var conflicts []string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if f.Name != detectorFlag && !slices.Contains(allowed, f.Name) {
			conflicts = append(conflicts, "--"+f.Name)
		}
	})
	if len(conflicts) != 0 {
		return fmt.Errorf("--detector is incompatible with %s", strings.Join(conflicts, ", "))
	}
	return nil
}

func runLogsHistoricalDetector(cmd *cobra.Command, args []string) error {
	if err := validateDetectorFlags(cmd, "repo", "verbose", "json", "count", "last", "start-date", "end-date", "ref", "timeout", "timeout-seconds", "max-storage"); err != nil {
		return err
	}
	if len(args) != 1 {
		return errors.New("--detector requires exactly one workflow")
	}
	cfg, err := loadHistoricalDetectorConfig(getStringFlag(cmd, detectorFlag))
	if err != nil {
		return err
	}
	t, cutoff, err := cfg.prepare()
	if err != nil {
		return err
	}
	values, err := loadLogsCommandValues(cmd, args)
	if err != nil {
		return err
	}
	if len(values.targets) != 1 || values.Count <= 0 {
		return errors.New("--detector requires a workflow and a positive run count")
	}
	target := values.targets[0] //nolint:uncheckedsliceindex // Exactly one target is required above.
	scope, err := historicalDetectorScope(cmd.Context(), target.repoOverride)
	if err != nil {
		return err
	}
	ctx, cancel, _, _ := buildLogsDurationContext(cmd.Context(), logsTimeoutDuration(values.TimeoutDuration, values.TimeoutMinutes, values.TimeoutSeconds), values.Verbose)
	defer cancelLogsDownload(cancel)
	runs, _, err := listWorkflowRunsWithPagination(ListWorkflowRunsOptions{
		Context: ctx, WorkflowName: target.workflowName, RepoOverride: buildRepoFlag(scope.Owner, scope.Repo, scope.Host),
		Status: "completed", Limit: values.Count, StartDate: values.StartDate, EndDate: values.EndDate,
		Ref: values.Ref, Verbose: values.Verbose, IncludeNonDispatchedRuns: true,
	})
	if err != nil {
		return err
	}
	return writeHistoricalDetector(cmd, ctx, cfg, t, cutoff, runs, scope)
}

func historicalDetectorScope(ctx context.Context, repo string) (parser.GitHubURLComponents, error) {
	params := buildConcurrentDownloadParams("", false, repo, nil, false, nil)
	scope := parser.GitHubURLComponents{Host: params.dlHost, Owner: params.dlOwner, Repo: params.dlRepo}
	if repo != "" && scope.Owner == "" {
		return scope, fmt.Errorf("invalid repository %q", repo)
	}
	if err := applyAuditRepoFlag(ctx, "", &scope); err != nil {
		return scope, err
	}
	if repo == "" {
		scope.Host = resolveAuditHostname(scope.Host)
	} else {
		if scope.Host == "" {
			configuredHost, err := url.Parse(getGitHubHostForRepo(scope.Owner + "/" + scope.Repo))
			if err != nil || configuredHost.Host == "" {
				return scope, errors.New("could not resolve configured GitHub host")
			}
			scope.Host = configuredHost.Host
		}
	}
	scope.Host = normalizedGitHubAPIHost(scope.Host)
	return scope, nil
}

func runAuditHistoricalDetector(cmd *cobra.Command, ctx context.Context, args []string, opts auditCommandOptions) error {
	if err := validateDetectorFlags(cmd, "repo", "verbose", "json", "stdin", "timeout"); err != nil {
		return err
	}
	cfg, err := loadHistoricalDetectorConfig(getStringFlag(cmd, detectorFlag))
	if err != nil {
		return err
	}
	t, cutoff, err := cfg.prepare()
	if err != nil {
		return err
	}
	ids, scope, err := resolveHistoricalAuditRuns(ctx, args, opts.repoFlag)
	if err != nil {
		return err
	}
	runs := make([]WorkflowRun, 0, len(ids))
	var workflowPath string
	for _, id := range ids {
		run, err := fetchWorkflowRunMetadata(ctx, id, scope.Owner, scope.Repo, scope.Host, opts.verbose)
		if err != nil {
			return err
		}
		path, _, _ := strings.Cut(run.WorkflowPath, "@")
		if path == "" || (workflowPath != "" && workflowPath != path) {
			return errors.New("detector audit runs must belong to one identified workflow")
		}
		workflowPath = path
		runs = append(runs, run)
	}
	return writeHistoricalDetector(cmd, ctx, cfg, t, cutoff, runs, scope)
}

func resolveHistoricalAuditRuns(ctx context.Context, args []string, repo string) ([]int64, parser.GitHubURLComponents, error) {
	var scope parser.GitHubURLComponents
	if repo != "" {
		var err error
		if scope, err = historicalDetectorScope(ctx, repo); err != nil {
			return nil, scope, err
		}
	}
	ids := make([]int64, 0, len(args))
	seen := make(map[int64]bool, len(args))
	for _, arg := range args {
		c, err := parser.ParseRunURLExtended(arg)
		if err != nil {
			return nil, scope, err
		}
		if c.Number <= 0 || seen[c.Number] {
			return nil, scope, fmt.Errorf("detector requires unique positive run IDs: %d", c.Number)
		}
		seen[c.Number] = true
		if c.Owner != "" {
			switch {
			case scope.Owner == "":
				scope = *c
			case !strings.EqualFold(scope.Owner, c.Owner) || !strings.EqualFold(scope.Repo, c.Repo) || !strings.EqualFold(scope.Host, c.Host):
				return nil, scope, errors.New("detector runs must belong to one repository on one host")
			}
		}
		ids = append(ids, c.Number)
	}
	if scope.Owner == "" {
		var err error
		scope, err = historicalDetectorScope(ctx, "")
		return ids, scope, err
	}
	return ids, scope, nil
}

func writeHistoricalDetector(cmd *cobra.Command, ctx context.Context, cfg historicalDetectorConfig, t *detector.Threshold, cutoff time.Time, runs []WorkflowRun, scope parser.GitHubURLComponents) (err error) {
	dir, err := os.MkdirTemp("", "gh-aw-detector-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	maxBytes := maxDetectorArtifactBytes
	if flag := cmd.Flags().Lookup("max-storage"); flag != nil && flag.Changed {
		maxStorageMB := getIntFlag(cmd, "max-storage")
		if err := validateMaxStorageMB(maxStorageMB); err != nil {
			return err
		}
		if maxStorageMB > 0 {
			maxBytes = min(maxBytes, int64(maxStorageMB)*bytesPerMegabyte)
		}
	}
	source := newDetectorRunSource(dir, scope, maxBytes)
	report, err := replayHistoricalDetector(ctx, cfg, t, cutoff, runs, source)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func historicalDetectorResult(ctx context.Context, run WorkflowRun, grader string, source detectorRunSource) (graderArtifactResult, string, error) {
	if run.Status != "completed" {
		return graderArtifactResult{}, exclusionRunIncomplete, nil
	}
	if run.Conclusion == "cancelled" {
		return graderArtifactResult{}, exclusionRunCancelled, nil
	}
	if run.Conclusion == "skipped" {
		return graderArtifactResult{}, exclusionRunSkipped, nil
	}
	if run.Conclusion == "action_required" {
		return graderArtifactResult{}, exclusionRunNotDispatched, nil
	}
	return source(ctx, run, grader)
}

func replayHistoricalDetector(ctx context.Context, cfg historicalDetectorConfig, t *detector.Threshold, cutoff time.Time, runs []WorkflowRun, source detectorRunSource) (historicalDetectorReport, error) {
	report := historicalDetectorReport{Version: 1, Config: cfg, Exclusions: make(map[string]int)}
	runs = slices.Clone(runs)
	slices.SortFunc(runs, func(a, b WorkflowRun) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.DatabaseID, b.DatabaseID), cmp.Compare(a.Attempt, b.Attempt))
	})
	seen := make(map[int64]bool, len(runs))
	for _, run := range runs {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if run.DatabaseID <= 0 || seen[run.DatabaseID] {
			return report, fmt.Errorf("invalid or duplicate detector run ID %d", run.DatabaseID)
		}
		seen[run.DatabaseID] = true
		cohort := detector.Current
		if !cutoff.IsZero() && run.StartedAt.IsZero() {
			report.Exclusions["unknown_attempt_start"]++
			continue
		}
		if !cutoff.IsZero() && run.StartedAt.Before(cutoff) {
			cohort = detector.Baseline
		}
		result, reason, err := historicalDetectorResult(ctx, run, cfg.Grader, source)
		if err != nil {
			return report, fmt.Errorf("run %d: %w", run.DatabaseID, err)
		}
		var value *float64
		if reason != "" {
			report.Exclusions[reason]++
		} else {
			var primary string
			if result.ID == "operational-value" {
				if len(result.Metrics) == 0 || result.Metrics[0].ID == "" {
					return report, fmt.Errorf("run %d: operational-value lacks primary metric identity", run.DatabaseID)
				}
				primary = result.Metrics[0].ID
			}
			if report.Implementation == (graderArtifactImplementation{}) {
				report.Implementation = result.Implementation
				report.Unit, report.PrimaryMetric = result.Unit, primary
			} else if report.Implementation != result.Implementation || report.Unit != result.Unit || report.PrimaryMetric != primary {
				return report, fmt.Errorf("run %d: grader %q implementation, unit, or primary metric changed; select a homogeneous run set", run.DatabaseID, cfg.Grader)
			}
			var x float64
			if err := json.Unmarshal(result.Value, &x); err != nil {
				return report, fmt.Errorf("run %d: expected a numerical grader value: %w", run.DatabaseID, err)
			}
			value = &x
		}
		if err := t.Observe(detector.Observation{Cohort: cohort, Value: value}); err != nil {
			return report, fmt.Errorf("run %d: %w", run.DatabaseID, err)
		}
	}
	report.Evaluation = t.Evaluate()
	return report, nil
}
