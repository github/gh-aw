// This file provides command-line interface functionality for gh-aw.
// This file (logs_orchestrator_types.go) contains type definitions used by the
// logs orchestrator: option structs for public API functions and internal helper types.

package cli

import "time"

// LogsDownloadOptions holds parameters for DownloadWorkflowLogs.
type LogsDownloadOptions struct {
	WorkflowName       string
	Count              int
	StartDate          string
	EndDate            string
	OutputDir          string
	Engine             string
	Runtime            string
	Ref                string
	BeforeRunID        int64
	AfterRunID         int64
	IgnoreWorkflowRuns []int64
	RepoOverride       string
	Verbose            bool
	ToolGraph          bool
	NoStaged           bool
	DryRun             bool
	NoDryRun           bool
	FirewallOnly       bool
	NoFirewall         bool
	Parse              bool
	JSONOutput         bool
	Episodes           bool
	Delivery           bool
	Outcomes           bool
	Harbor             bool
	AdditionalGraders  []string
	OutcomesDir        string
	TimeoutMinutes     int
	TimeoutSeconds     int
	TimeoutDuration    time.Duration
	// MaxGitHubAPIRateLimit is the maximum number of core API requests that may
	// be used in the current window before a single target waits for the reset or
	// multiple targets stop. Negative values reserve that many requests from the
	// API-reported limit.
	MaxGitHubAPIRateLimit int
	// MaxStorageMB prunes non-essential cache data and stops new artifact
	// downloads when OutputDir cannot be reduced below this size. Omitted zero
	// defaults to 1024 MB; set MaxStorageMBSet to request unlimited storage.
	MaxStorageMB int
	// MaxStorageMBSet distinguishes explicit zero (unlimited) from an omitted
	// budget. Nonzero MaxStorageMB values are honored regardless of this flag.
	MaxStorageMBSet bool
	// PruneOlderRuns allows the storage limiter to remove complete older run
	// directories after non-essential cache pruning cannot free enough space.
	PruneOlderRuns    bool
	SummaryFile       string
	SafeOutputType    string
	FilteredIntegrity bool
	EvalsOnly         bool
	GradersOnly       bool
	Audit             bool
	Train             bool
	Drain3Weights     string
	Format            string
	ArtifactSets      []string
	After             string
	ReportFile        string
	CachedJSONL       string
	// SuppressRender downloads and processes runs (including writing the summary
	// file) without emitting any report to stdout. Callers that only need the
	// downloaded artifacts, and that own stdout themselves, set this so their own
	// output is not interleaved with the logs report.
	SuppressRender bool
	// Internal orchestration flags used when several workflow targets share one
	// command invocation.
	skipEnsureGitignore    bool
	rateLimitFirstRequest  bool
	maxConcurrentDownloads int
	storageLimit           *logsStorageLimit
	countLimit             *logsCountLimit
	rateLimitState         *logsRateLimitState
	batchScheduler         *logsBatchScheduler
	batchTargetID          int
	// inheritTimeoutContext suppresses building a per-download timeout context
	// because the caller (multi-target orchestration) already installed the
	// shared deadline on the context passed in. TimeoutMinutes/TimeoutSeconds
	// remain set so continuations still report the caller's timeout.
	inheritTimeoutContext  bool
	cachedJSONLWriter      *cachedLogsJSONLWriter
	cachedJSONLCache       *cachedLogsJSONLCache
	cachedJSONLSourcePaths []string
	cachedJSONLWildcard    bool
	remoteWorkflowIDs      func() (map[int64]struct{}, error)
	collectionStats        *logsCollectionStats
	jsonlStream            *logsJSONLStream
}

type workflowLogsResult struct {
	processedRuns       []ProcessedRun
	artifactFilter      []string
	continuation        *ContinuationData
	countLimitReached   bool
	timeoutReached      bool
	storageLimitReached bool
}

// StdinLogsOptions holds parameters for DownloadWorkflowLogsFromStdin.
type StdinLogsOptions struct {
	RunURLs           []string
	OutputDir         string
	StartDate         string
	EndDate           string
	Engine            string
	Runtime           string
	RepoOverride      string
	Verbose           bool
	ToolGraph         bool
	NoStaged          bool
	DryRun            bool
	NoDryRun          bool
	FirewallOnly      bool
	NoFirewall        bool
	Parse             bool
	JSONOutput        bool
	Episodes          bool
	Delivery          bool
	Outcomes          bool
	Harbor            bool
	AdditionalGraders []string
	OutcomesDir       string
	Timeout           int
	TimeoutDuration   time.Duration
	TimeoutSeconds    int
	MaxStorageMB      int
	PruneOlderRuns    bool
	SummaryFile       string
	SafeOutputType    string
	FilteredIntegrity bool
	EvalsOnly         bool
	GradersOnly       bool
	Audit             bool
	Train             bool
	Drain3Weights     string
	Format            string
	ReportFile        string
	CachedJSONL       string
	// MaxStorageMBSet requests unlimited storage when MaxStorageMB is zero;
	// otherwise an omitted zero defaults to 1024 MB.
	MaxStorageMBSet bool
	// ArtifactSets defaults to nil (download all artifacts) when this API is used
	// programmatically. The CLI passes ["usage"] to match the logs command default.
	ArtifactSets []string
}

// continuationOptions carries the parameters needed by buildContinuationIfNeeded
// to produce a ContinuationData cursor for paginated log fetches.
type continuationOptions struct {
	workflowName          string
	startDate             string
	endDate               string
	engine                string
	dryRun                bool
	noDryRun              bool
	branch                string
	afterRunID            int64
	ignoreWorkflowRuns    []int64
	count                 int
	timeoutMinutes        int
	timeoutDuration       time.Duration
	maxGitHubAPIRateLimit int
	maxStorageMB          int
	pruneOlderRuns        bool
	// lastFetchedBeforeDate is the pagination date cursor collectProcessedWorkflowRuns
	// had advanced to when it stopped (from the oldest run actually fetched from the
	// API, including batches that yielded zero matching runs). When set, it is used
	// as the continuation's end_date so a resumed request starts scanning from where
	// this one left off instead of re-scanning the whole original window from the
	// newest run again.
	lastFetchedBeforeDate string
	// previousBeforeRunID is the before_run_id the caller passed into this request
	// (LogsDownloadOptions.BeforeRunID). It is used as the continuation cursor when
	// no runs were processed in this batch, so a storage-limited request with zero
	// progress does not reset the cursor to zero and re-scan from the newest run.
	previousBeforeRunID int64
}

// renderLogsOutputOptions holds configuration for renderLogsOutput.
type renderLogsOutputOptions struct {
	jsonlStream      *logsJSONLStream
	outputDir        string
	summaryFile      string
	format           string
	reportFile       string
	jsonOutput       bool
	episodes         bool
	toolGraph        bool
	train            bool
	drain3Weights    string
	audit            bool
	continuation     *ContinuationData
	message          string
	verbose          bool
	artifactFilter   []string
	includeWorkQueue bool
	startDate        string
	endDate          string
	// checkStaleness enables the stale-data warning check. It is only meaningful
	// for discovery-mode rendering (pagination walking backwards through time
	// looking for runs); the stdin path processes explicit run IDs with no
	// pagination, so it leaves this false.
	checkStaleness bool
	// countLimitReached indicates the continuation (if any) was produced because
	// the count/iteration cap was hit, as opposed to a timeout. It is used to
	// scope dateRangeCoverageWarning to the cause it actually describes, rather
	// than firing for timeout-driven continuations too.
	countLimitReached bool
	continuations     []WorkflowContinuation
	// countLimitTargets preserves per-target count bounds even when no
	// resumable continuation was produced for that target.
	countLimitTargets []logsWorkflowTarget
	// suppressRender skips all report rendering after the summary file has been
	// written, for callers that only want the downloaded artifacts.
	suppressRender    bool
	apiRateLimit      *GitHubAPIRateLimitReport
	apiRateLimits     []*GitHubAPIRateLimitReport
	cachedJSONLWriter *cachedLogsJSONLWriter
	outcomeReports    []OutcomesData
}

// newRenderLogsOutputOptions returns renderLogsOutputOptions populated with the
// fields shared by the discovery-mode logs rendering paths (single-target and
// multi-target). Callers set the path-specific fields (continuations, rate limits,
// date range, etc.) on the returned value.
func newRenderLogsOutputOptions(opts LogsDownloadOptions, artifactFilter []string) renderLogsOutputOptions {
	return renderLogsOutputOptions{
		jsonlStream:      opts.jsonlStream,
		outputDir:        opts.OutputDir,
		summaryFile:      opts.SummaryFile,
		format:           opts.Format,
		reportFile:       opts.ReportFile,
		jsonOutput:       opts.JSONOutput,
		episodes:         opts.Episodes,
		toolGraph:        opts.ToolGraph,
		train:            opts.Train,
		drain3Weights:    opts.Drain3Weights,
		audit:            opts.Audit,
		verbose:          opts.Verbose,
		artifactFilter:   artifactFilter,
		includeWorkQueue: workQueueEvidenceRequested(opts.ArtifactSets),
	}
}
