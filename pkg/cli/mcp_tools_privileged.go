package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultMCPLogsToolCount            = 100
	defaultMCPLogsTimeoutMinutes       = 1
	mcpLogsRunsPerDefaultTimeoutMinute = 40
	mcpLogsGatewayDeadlineMargin       = time.Minute
	// defaultMCPLogsMinTimeoutMinutesAllWorkflows is the minimum timeout (in minutes)
	// used when no workflow_name filter is provided.  Querying all workflow runs at once
	// requires a single GitHub API call rather than a workflow-scoped call, but for
	// large repositories the unfiltered endpoint can be significantly slower.  A higher
	// floor gives the tool enough headroom in those cases.
	defaultMCPLogsMinTimeoutMinutesAllWorkflows = 5
	// maxMCPLogsSubprocessTimeoutMinutes caps the user-supplied timeout to prevent
	// a runaway subprocess from holding a guardrail slot for an unbounded duration.
	// With up to 4 concurrent subprocess slots (maxActiveMCPChildProcesses), a
	// single long-running request could otherwise block all callers for an arbitrarily
	// long time.
	maxMCPLogsSubprocessTimeoutMinutes = 60

	// Leave time to return an incomplete envelope before the default 60s RPC limit.
	defaultMCPAuditResponseTimeout = defaultMCPToolResponseTimeout
	mcpAuditResponseMargin         = mcpToolResponseMargin
	// defaultMCPAuditDiffTimeoutMinutes is the default subprocess timeout for the
	// audit-diff tool.  5 minutes gives ample headroom for the artifact-download
	// and diff steps while still bounding the subprocess lifetime.
	defaultMCPAuditDiffTimeoutMinutes = 5
)

// appendRepoFlagFromEnv appends "--repo <owner/repo>" to args when GITHUB_REPOSITORY
// is set in the environment. This allows gh CLI subcommands to identify the repository
// without falling back to git-based detection, which fails in sandboxed environments
// (e.g., MCP server containers where git is not installed).
// GITHUB_REPOSITORY is forwarded to the agentic-workflows MCP server container via
// env_vars in the MCP configuration and inherited by spawned subprocesses.
func appendRepoFlagFromEnv(args []string) []string {
	if repo := os.Getenv("GITHUB_REPOSITORY"); repo != "" { //nolint:osgetenvlibrary
		return append(args, "--repo", repo)
	}
	return args
}

// newMCPSubprocessContext creates a subprocess context that is detached from the
// MCP gateway's per-request deadline.  The gateway imposes a short RPC deadline
// (typically 60 s) on the request context; passing that context directly to
// exec.CommandContext would kill long-running subprocesses prematurely.
//
// The returned context is rooted at context.Background() (values preserved,
// gateway deadline stripped) and carries only the caller-specified timeout.
// A goroutine is started to forward explicit client cancellations
// (context.Canceled) to the subprocess while ignoring DeadlineExceeded from
// the gateway.
//
// toolName is used solely in the panic-recovery log message.
func newMCPSubprocessContext(ctx context.Context, timeout time.Duration, toolName string) (context.Context, context.CancelFunc) {
	subCtx, subCancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		timeout,
	)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				mcpLog.Printf("Panic in MCP %s context-watcher goroutine (recovered): %v", toolName, r)
			}
		}()
		// Only forward explicit cancellations (context.Canceled); do NOT propagate
		// context.DeadlineExceeded from the MCP gateway — that would kill the subprocess
		// at the gateway's 60 s RPC deadline and defeat the purpose of this fix.
		select {
		case <-ctx.Done():
			if ctx.Err() == context.Canceled {
				subCancel() // propagate client disconnect to subprocess
			}
		case <-subCtx.Done(): // subprocess timed out or caller already cancelled
		}
	}()
	return subCtx, subCancel
}

// logsArgs holds the input parameters for the logs tool.
type logsArgs struct {
	EpisodeRun            string   `json:"episode_run,omitempty" jsonschema:"Retrieve a canonical episode from this seed run ID or URL instead of workflow discovery; count caps all examined candidates"`
	EpisodeRepository     string   `json:"episode_repository,omitempty" jsonschema:"Seed [HOST/]owner/repo for episode_run IDs; otherwise uses the run URL or GITHUB_REPOSITORY"`
	AllowRepositories     []string `json:"allow_repositories,omitempty" jsonschema:"Additional owner/repo explicitly allowed for episode retrieval on the seed host"`
	MaxAPIRequests        int      `json:"max_api_requests,omitempty" jsonschema:"Hard REST request budget for episode_run retrieval, including artifact discovery and downloads (default: 500)"`
	Refresh               bool     `json:"refresh,omitempty" jsonschema:"Refresh the cached episode_run snapshot instead of reusing it"`
	WorkflowName          string   `json:"workflow_name,omitempty" jsonschema:"Name of the workflow to download logs for (empty for all)"`
	Count                 int      `json:"count,omitempty" jsonschema:"Number of workflow runs to download (default: 100)"`
	StartDate             string   `json:"start_date,omitempty" jsonschema:"Filter runs created after this date (YYYY-MM-DD or delta like -1d, -1w, -1mo)"`
	EndDate               string   `json:"end_date,omitempty" jsonschema:"Filter runs created before this date (YYYY-MM-DD or delta like -1d, -1w, -1mo)"`
	Engine                string   `json:"engine,omitempty" jsonschema:"Filter logs by agentic engine type (claude, codex, copilot)"`
	Runtime               string   `json:"runtime,omitempty" jsonschema:"Filter logs by sandbox agent runtime (cloud-hypervisor)"`
	Firewall              bool     `json:"firewall,omitempty" jsonschema:"Filter to only runs with firewall enabled"`
	NoFirewall            bool     `json:"no_firewall,omitempty" jsonschema:"Filter to only runs without firewall enabled"`
	FilteredIntegrity     bool     `json:"filtered_integrity,omitempty" jsonschema:"Filter to only runs that contain DIFC integrity-filtered events in gateway logs"`
	Graders               bool     `json:"graders,omitempty" jsonschema:"Filter to only runs with deterministic grader results"`
	Delivery              bool     `json:"delivery,omitempty" jsonschema:"Include recorded safe-output delivery evidence without later disposition queries"`
	Adoption              bool     `json:"adoption,omitempty" jsonschema:"Include delivery and refresh supported adoption and survival observations"`
	Branch                string   `json:"branch,omitempty" jsonschema:"Filter runs by branch name"`
	AfterRunID            int64    `json:"after_run_id,omitempty" jsonschema:"Filter runs with database ID after this value (exclusive)"`
	BeforeRunID           int64    `json:"before_run_id,omitempty" jsonschema:"Filter runs with database ID before this value (exclusive)"`
	IgnoreWorkflowRuns    []int64  `json:"ignore_workflow_runs,omitempty" jsonschema:"Workflow run IDs to exclude"`
	Timeout               int      `json:"timeout,omitempty" jsonschema:"Maximum time in minutes to spend downloading logs (default: auto-scales with count in the MCP server, rounded up in 40-run increments; e.g. 1 minute up to 40, 2 minutes for 41-80, 3 minutes for 81-120, and so on)"`
	MaxGitHubAPIRateLimit int      `json:"max_github_api_rate_limit,omitempty" jsonschema:"Maximum used GitHub core API requests before pausing one target or stopping multiple targets. Positive values are absolute; negative values reserve requests from the API-reported limit (for example, 12000 or -2000)."`
	MaxStorageMB          *int     `json:"max_storage,omitempty" jsonschema:"Maximum logs storage in MB after pruning non-essential cache data (default: 1024 MB; 0 means unlimited)."`
	PruneOlderRuns        bool     `json:"prune_older_runs,omitempty" jsonschema:"Remove oldest completed runs when non-essential cache pruning cannot satisfy max_storage."`
	MaxTokens             int      `json:"max_tokens,omitempty" jsonschema:"Deprecated: accepted for backward compatibility but ignored. Output is always written to a file."`
	Artifacts             []string `json:"artifacts,omitempty" jsonschema:"Artifact sets to download (default: info,usage). Valid sets: all, activation, agent, delivery, detection, evals, experiment, firewall, github-api, graders, info, mcp, usage, work-queue. The compact usage set is always added so per-run token_usage is populated."`
}

// defaultMCPLogsToolArtifacts is the artifact selection used when the caller does
// not request specific sets.  The compact "info" artifact supplies run metadata and
// the compact "usage" artifact supplies per-run token usage (token_usage.jsonl /
// agent_usage.json).  Without the usage set every run reports zero tokens, which
// silently breaks fleet-analytics reports that aggregate token usage from the run list.
var defaultMCPLogsToolArtifacts = []string{string(ArtifactSetInfo), string(ArtifactSetUsage)}

// effectiveMCPLogsToolArtifacts resolves the artifact sets the logs tool downloads.
// Callers that omit the parameter get the defaults; callers that request specific
// sets always get the compact usage set added so token usage stays populated.
func effectiveMCPLogsToolArtifacts(artifacts []string) []string {
	if len(artifacts) == 0 {
		return slices.Clone(defaultMCPLogsToolArtifacts)
	}
	for _, set := range artifacts {
		if ArtifactSet(set) == ArtifactSetAll || ArtifactSet(set) == ArtifactSetUsage {
			return artifacts
		}
	}
	return append(append([]string(nil), artifacts...), string(ArtifactSetUsage))
}

func defaultMCPLogsToolTimeoutMinutesForCount(count int) int {
	count = effectiveMCPLogsToolCount(count)

	// Round up in 40-run increments so requests slightly above the current
	// 60-second threshold automatically get an extra minute of budget.
	return max(defaultMCPLogsTimeoutMinutes, (count+mcpLogsRunsPerDefaultTimeoutMinute-1)/mcpLogsRunsPerDefaultTimeoutMinute)
}

func effectiveMCPLogsToolCount(count int) int {
	if count > 0 {
		return count
	}
	return defaultMCPLogsToolCount
}

func effectiveMCPLogsToolTimeoutMinutes(requestedTimeout, count int, workflowName, engine string) int {
	if requestedTimeout > 0 {
		return min(requestedTimeout, maxMCPLogsSubprocessTimeoutMinutes)
	}

	base := defaultMCPLogsToolTimeoutMinutesForCount(count)
	if workflowName == "" || engine != "" {
		// Without a workflow filter, or when filtering by engine, the CLI scans runs
		// across workflows and reads their artifacts. Apply a higher minimum so the
		// tool is less likely to exhaust the MCP gateway's per-tool timeout.
		return max(defaultMCPLogsMinTimeoutMinutesAllWorkflows, base)
	}
	return base
}

func effectiveMCPLogsToolSoftTimeoutSeconds(ctx context.Context, timeoutMinutes int) (int, bool) {
	deadline, ok := ctx.Deadline()
	if !ok || timeoutMinutes <= 0 {
		return 0, false
	}
	softTimeout := time.Until(deadline) - mcpLogsGatewayDeadlineMargin
	if softTimeout <= 0 {
		return 1, true
	}
	if softTimeout >= time.Duration(timeoutMinutes)*time.Minute {
		return 0, false
	}
	return max(1, int(softTimeout.Seconds())), true
}

// The logs tool requires write+ access and checks actor permissions.
// Returns an error if schema generation fails.
func registerLogsTool(server *mcp.Server, execCmd execCmdFunc, actor string, validateActor bool, logsCache ...*mcpLogsReportCache) error {
	// Generate schema with elicitation defaults
	logsSchema, err := generateSchemaWithDefaults[logsArgs](map[string]any{
		"count":      defaultMCPLogsToolCount,
		"max_tokens": 12000,
		"artifacts":  defaultMCPLogsToolArtifacts,
	})
	if err != nil {
		mcpLog.Printf("Failed to generate logs tool schema: %v", err)
		return err
	}
	// No schema default for timeout: the runtime auto-computes it from the effective
	// count and workflow_name so that no-workflow queries (which scan across all runs)
	// receive a higher floor than single-workflow queries.  Setting a static default
	// here would cause the go-sdk to fill it in before the handler sees the arguments,
	// bypassing the per-request computation.

	mcp.AddTool(server, &mcp.Tool{
		Name: "logs",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  boolPtr(true),
		},
		Description: logsToolDescription,
		InputSchema: logsSchema,
		Icons:       mcpToolIcons("📝"),
	}, newLogsToolHandler(execCmd, actor, validateActor, logsCache...))

	return nil
}

const logsToolDescription = `Download workflow logs. Returns JSON file_path; errors may be inline.

Read the returned file_path first; it contains the complete report JSON. Use jq
against that file to project summary, failure_investigation and continuation before runs.
For partial results ("partial": true), follow continuation or every per-target entry
in continuations, preserving repository, updated end_date and before_run_id.
Partial episode evidence may have no cursor. coverage_status is partial or unknown,
never proof of complete episode membership. Read coverage_reasons and the report.
State incomplete coverage until collection finishes.

Start with failure_investigation.selected_runs: a deduplicated initial audit plan.
Prioritize failure_boundary over generic aftermath. Read failure_clusters for selected
cluster IDs; signal.job/step identify boundaries. Clusters overlap: count unique run IDs,
never sum counts. Membership describes symptoms, not proven causes. Recommendations
exclude intentional_failure runs; metadata_only groups remain unknown.
Cluster statistics use the returned failed sample, not fleet failure rates.
Wilson bounds assume independent observations; retries and missing diagnostics
limit interpretation. They are not root-cause confidence.

Read representative_runs or selected_runs audit_path/logs_path before fetching evidence;
use the audit tool if unavailable. Representatives expose workflow/engine/model context.
Report cluster IDs, unique affected runs, inspected URLs and remaining uncertainty.

token_usage (input+output) and aic are always present per run. Unknown aic is null;
summary.total_aic is null unless all returned runs have recorded cost. The usage artifact
is downloaded by default and added to explicit selections. Compact metadata is not
complete logs; missing evidence does not prove absence of failure.

Set delivery for applied safe-output evidence, or adoption to include supported
provider refresh. Adoption separates verified human decisions from delivery-rule
fallbacks. Missing evidence is not zero; snapshot survival is not attributed value.

Set episode_run to a seed run ID or URL for bounded canonical episode retrieval.
count then caps all candidate runs examined, not only matching members.
allow_repositories explicitly permits additional repositories on the seed host;
max_api_requests caps the entire operation, including compact artifact downloads.
Read episode_retrieval for fixed time/repository bounds, counters, stop reasons
and evidence gaps. It never establishes complete episode membership.
Identical episode retrievals reuse a cached snapshot; set refresh to collect
again. collected_at and cached identify snapshot provenance; REST counters
describe its original collection, not requests made while reading the cache.
episodes[].explanation shows recorded hops (including reusable invocations sharing
a run), hop/run edges, and missing evidence. Run costs are separate in run_costs;
never multiply or allocate a run's cost across its hops.`

// newLogsToolHandler builds the handler for the logs tool.
func newLogsToolHandler(execCmd execCmdFunc, actor string, validateActor bool, logsCache ...*mcpLogsReportCache) func(context.Context, *mcp.CallToolRequest, logsArgs) (*mcp.CallToolResult, any, error) { //nolint:largefunc // Existing MCP handler remains centralized.
	cache := &defaultMCPLogsCache
	if len(logsCache) > 0 {
		cache = logsCache[0]
	}
	return func(ctx context.Context, req *mcp.CallToolRequest, args logsArgs) (*mcp.CallToolResult, any, error) {
		if err := checkActorPermission(ctx, actor, validateActor, "logs"); err != nil {
			return nil, nil, err
		}

		select {
		case <-ctx.Done():
			return nil, nil, newMCPError(jsonrpc.CodeInternalError, "request cancelled", ctx.Err().Error())
		default:
		}

		if args.Firewall && args.NoFirewall {
			return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, "conflicting parameters: cannot specify both 'firewall' and 'no_firewall'", nil)
		}
		if err := validateMCPEpisodeLogsArgs(args); err != nil {
			return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, err.Error(), nil)
		}

		// Validate workflow name before executing command
		if err := validateMCPWorkflowName(args.WorkflowName); err != nil {
			mcpLog.Printf("Workflow name validation failed, returning empty result: %v", err)
			return buildLogsEmptyResult(err)
		}

		cmdArgs, effectiveCount, timeoutValue := buildLogsCommandArgs(ctx, args)

		// Log the command being executed for debugging
		mcpLog.Printf("Executing logs tool: workflow=%s, requested_count=%d, effective_count=%d, firewall=%v, no_firewall=%v, filtered_integrity=%v, graders=%v, timeout=%d, command_args=%v",
			args.WorkflowName, args.Count, effectiveCount, args.Firewall, args.NoFirewall, args.FilteredIntegrity, args.Graders, timeoutValue, cmdArgs)

		notifyProgress(ctx, req, 0, 100, "Downloading workflow logs...")

		// Detach from the gateway's per-tool RPC deadline; see newMCPSubprocessContext.
		subCtx, subCancel := newMCPSubprocessContext(ctx, time.Duration(timeoutValue)*time.Minute, "logs")
		defer subCancel()

		// Execute the CLI command
		// Use separate stdout/stderr capture instead of CombinedOutput because:
		// - Stdout contains JSON output (--json flag)
		// - Stderr contains console messages and error details
		stdout, err := runMCPExecOutput(subCtx, execCmd, cmdArgs...)

		// The logs command outputs JSON to stdout when --json flag is used.
		// If the command fails, we need to provide detailed error information.
		outputStr := string(stdout)
		if err != nil {
			return nil, nil, buildLogsCommandError(err, outputStr, cmdArgs, timeoutValue, args.WorkflowName)
		}

		// Always write output to a file and return schema + file path
		finalOutput := buildLogsFileResponseWithCache(outputStr, cache.store)
		notifyProgress(ctx, req, 100, 100, "Workflow logs downloaded")

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: finalOutput},
			},
		}, nil, nil
	}
}

// buildLogsEmptyResult returns an empty structured result instead of an MCP
// protocol error so callers can always expect consistent JSON from this tool.
// Explicit empty slices are used so JSON marshaling produces "runs":[], etc.,
// rather than null (nil slices), and TotalDuration matches the normal
// zero-duration formatting.
func buildLogsEmptyResult(cause error) (*mcp.CallToolResult, any, error) {
	emptyData := LogsData{
		Runs:     []RunData{},
		Episodes: []EpisodeData{},
		Edges:    []EpisodeEdge{},
		Message:  cause.Error(),
	}
	emptyData.Summary.TotalDuration = "0ns"
	jsonBytes, jsonErr := json.Marshal(emptyData)
	if jsonErr != nil {
		return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, cause.Error(), nil)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
	}, nil, nil
}

// buildLogsCommandArgs builds the `gh aw logs` command arguments for the logs
// tool, returning the arguments along with the effective run count and the
// effective timeout (in minutes) applied to the subprocess.
func buildLogsCommandArgs(ctx context.Context, args logsArgs) ([]string, int, int) {
	if args.EpisodeRun != "" {
		return buildEpisodeLogsCommandArgs(ctx, args)
	}
	// Force output directory to /tmp/gh-aw/aw-mcp/logs for MCP server
	cmdArgs := []string{"logs", "-o", constants.TmpAwMcpLogsDir}
	effectiveCount := effectiveMCPLogsToolCount(args.Count)
	cmdArgs = append(cmdArgs, "-c", strconv.Itoa(effectiveCount))
	if args.Delivery {
		cmdArgs = append(cmdArgs, "--delivery")
	}
	if args.Adoption {
		cmdArgs = append(cmdArgs, "--adoption")
	}
	cmdArgs = appendLogsFilterArgs(cmdArgs, args)
	cmdArgs = appendRepoFlagFromEnv(cmdArgs)

	// Scale the implicit MCP timeout with the requested fetch window so
	// larger fleet-wide requests do not hit the default per-tool timeout.
	timeoutValue := effectiveMCPLogsToolTimeoutMinutes(args.Timeout, effectiveCount, args.WorkflowName, args.Engine)
	cmdArgs = append(cmdArgs, "--timeout", strconv.Itoa(timeoutValue))
	if softTimeoutSeconds, ok := effectiveMCPLogsToolSoftTimeoutSeconds(ctx, timeoutValue); ok {
		cmdArgs = append(cmdArgs, "--timeout-seconds", strconv.Itoa(softTimeoutSeconds))
	}

	// Always use --json mode in MCP server
	cmdArgs = append(cmdArgs, "--json")
	if args.WorkflowName != "" {
		// Workflow display names are literal positionals, including flag-shaped names.
		cmdArgs = append(cmdArgs, "--", args.WorkflowName)
	}

	return cmdArgs, effectiveCount, timeoutValue
}

// appendLogsFilterArgs appends the optional filter/pagination flags of the logs
// tool to cmdArgs.
func appendLogsFilterArgs(cmdArgs []string, args logsArgs) []string {
	if args.StartDate != "" {
		cmdArgs = append(cmdArgs, "--start-date", args.StartDate)
	}
	if args.EndDate != "" {
		cmdArgs = append(cmdArgs, "--end-date", args.EndDate)
	}
	if args.Engine != "" {
		cmdArgs = append(cmdArgs, "--engine", args.Engine)
	}
	if args.Runtime != "" {
		cmdArgs = append(cmdArgs, "--runtime", args.Runtime)
	}
	if args.Firewall {
		cmdArgs = append(cmdArgs, "--firewall")
	}
	if args.NoFirewall {
		cmdArgs = append(cmdArgs, "--no-firewall")
	}
	if args.FilteredIntegrity {
		cmdArgs = append(cmdArgs, "--filtered-integrity")
	}
	if args.Graders {
		cmdArgs = append(cmdArgs, "--graders")
	}
	if args.Branch != "" {
		// The MCP parameter is named "branch" for backwards compatibility,
		// but the logs CLI flag is --ref (which accepts branches and tags).
		cmdArgs = append(cmdArgs, "--ref", args.Branch)
	}
	if args.AfterRunID > 0 {
		cmdArgs = append(cmdArgs, "--after-run-id", strconv.FormatInt(args.AfterRunID, 10))
	}
	if args.BeforeRunID > 0 {
		cmdArgs = append(cmdArgs, "--before-run-id", strconv.FormatInt(args.BeforeRunID, 10))
	}
	if len(args.IgnoreWorkflowRuns) > 0 {
		runIDs := make([]string, 0, len(args.IgnoreWorkflowRuns))
		for _, runID := range args.IgnoreWorkflowRuns {
			runIDs = append(runIDs, strconv.FormatInt(runID, 10))
		}
		cmdArgs = append(cmdArgs, "--ignore-workflow-runs", strings.Join(runIDs, ","))
	}
	if args.MaxGitHubAPIRateLimit != 0 {
		cmdArgs = append(cmdArgs, "--max-github-api-rate-limit", strconv.Itoa(args.MaxGitHubAPIRateLimit))
	}
	if args.MaxStorageMB != nil {
		cmdArgs = append(cmdArgs, "--max-storage", strconv.Itoa(*args.MaxStorageMB))
	}
	if args.PruneOlderRuns {
		cmdArgs = append(cmdArgs, "--prune-older-runs")
	}
	if artifacts := effectiveMCPLogsToolArtifacts(args.Artifacts); len(artifacts) > 0 {
		cmdArgs = append(cmdArgs, "--artifacts", strings.Join(artifacts, ","))
	}
	return cmdArgs
}

// buildLogsCommandError converts a failed logs subprocess execution into an MCP
// error with detailed diagnostic data.
func buildLogsCommandError(err error, outputStr string, cmdArgs []string, timeoutValue int, workflowName string) error {
	// Try to get stderr and exit code for detailed error reporting
	var stderr string
	var exitCode int
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr = string(exitErr.Stderr)
		exitCode = exitErr.ExitCode()
	}

	mcpLog.Printf("Logs command exited with error: %v (stdout length: %d, stderr length: %d, exit_code: %d)",
		err, len(outputStr), len(stderr), exitCode)

	// Build detailed error data
	errorData := map[string]any{
		"error":     err.Error(),
		"command":   strings.Join(cmdArgs, " "),
		"exit_code": exitCode,
		"stdout":    outputStr,
		"stderr":    stderr,
		"timeout":   timeoutValue,
		"workflow":  workflowName,
	}

	// Extract the user-facing message from stderr, filtering out debug log lines
	// (e.g. "workflow:script_registry Creating new script registry +151ns")
	// to avoid leaking internal diagnostic output in the MCP error response.
	mainMsg := extractLastConsoleMessage(stderr)
	if mainMsg == "" {
		mainMsg = err.Error()
	}

	return newMCPError(jsonrpc.CodeInternalError, "failed to download workflow logs: "+mainMsg, errorData)
}

// auditArgs holds the input parameters for the audit tool.
type auditArgs struct {
	RunID        any      `json:"run_id,omitempty"          jsonschema:"Alias for run_id_or_url. Accepts run ID or run/job URL (including step anchors). String or number."`
	RunIDOrURL   any      `json:"run_id_or_url,omitempty"   jsonschema:"Deprecated: use run_ids_or_urls instead. Accepts run ID or run/job URL (including step anchors). String or number."`
	RunIDsOrURLs []string `json:"run_ids_or_urls,omitempty" jsonschema:"One or more workflow run IDs or URLs. Single item: detailed audit report. Multiple items: diff mode with first as base (see tool description for accepted formats)."`
	Artifacts    []string `json:"artifacts,omitempty"        jsonschema:"Artifact sets to download (default: all)."`
	Delivery     bool     `json:"delivery,omitempty"         jsonschema:"Include recorded safe-output delivery evidence; requires a single full run"`
	Adoption     bool     `json:"adoption,omitempty"         jsonschema:"Include delivery and refresh supported adoption and survival observations; requires a single full run"`
	MaxTokens    int      `json:"max_tokens,omitempty"       jsonschema:"Deprecated: accepted for backward compatibility but ignored."`
	Experiment   string   `json:"experiment,omitempty"       jsonschema:"Filter to runs that include this experiment name. When set, runs whose experiment artifact does not contain an assignment for this experiment name are skipped."`
	Variant      string   `json:"variant,omitempty"          jsonschema:"Filter to runs assigned this specific variant value. Requires experiment to be set."`
	Runtime      string   `json:"runtime,omitempty"          jsonschema:"Filter to runs using a specific sandbox agent runtime (e.g., cloud-hypervisor). Runs without a matching runtime are skipped."`
}

// normalizeAuditRunInput converts a single-run audit input (run_id or
// run_id_or_url) from supported MCP argument types into the CLI positional
// argument format. The bool return indicates whether a non-empty value was
// provided.
func normalizeAuditRunInput(input any, fieldName string) (string, bool, error) {
	switch v := input.(type) {
	case nil:
		return "", false, nil
	case string:
		if strings.TrimSpace(v) == "" {
			return "", false, nil
		}
		return v, true, nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true, nil
	case int:
		return strconv.Itoa(v), true, nil
	case int64:
		return strconv.FormatInt(v, 10), true, nil
	default:
		return "", false, fmt.Errorf("%s must be a string or number", fieldName)
	}
}

// registerAuditTool registers the audit tool with the MCP server.
// The audit tool requires write+ access and checks actor permissions.
// Returns an error if schema generation fails.
func registerAuditTool(server *mcp.Server, execCmd execCmdFunc, actor string, validateActor bool) error {
	// Generate schema for audit tool
	auditSchema, err := generateSchemaWithDefaults[auditArgs](nil)
	if err != nil {
		mcpLog.Printf("Failed to generate audit tool schema: %v", err)
		return err
	}
	auditSchema.Properties["artifacts"].Description += " Valid sets: " + strings.Join(ValidArtifactSetNames(), ", ")

	mcp.AddTool(server, &mcp.Tool{
		Name: "audit",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  boolPtr(true),
		},
		Description: auditToolDescription,
		InputSchema: auditSchema,
		Icons:       mcpToolIcons("🔍"),
	}, newAuditToolHandler(execCmd, actor, validateActor))

	return nil
}

const auditToolDescription = `Investigate one or more workflow runs and generate a concise report.

When a single run is provided, generates a detailed audit report.
When two or more runs are provided, the first is the base (reference) run and
the remaining runs are compared against it (diff mode), showing changes in
firewall domains, MCP tool usage, and run metrics.

Single-run MCP audits skip automatic previous-run baseline discovery to avoid
extra API and artifact downloads; use gh aw audit when baseline comparison is needed.

Set delivery for recorded safe-output effects, or adoption for delivery and
supported provider observations. These require one full run, not diff or job/step
mode. Verified human adoption and delivery fallback remain separate.

Each run accepts:
- Numeric run ID: 1234567890
- Run URL: https://github.com/owner/repo/actions/runs/1234567890
- Job URL: https://github.com/owner/repo/actions/runs/1234567890/job/9876543210
- Job URL with step: https://github.com/owner/repo/actions/runs/1234567890/job/9876543210#step:7:1

When a job URL is provided (single-run mode only):
- If a step number is included (#step:7:1), extracts that specific step's output
- If no step number, finds and extracts the first failing step's output
- Saves job logs and step-specific logs to the output directory

Use experiment/variant to filter runs by A/B experiment assignment (skips runs
that do not match). variant requires experiment.

Use runtime to filter runs by sandbox agent runtime (cloud-hypervisor); runs
without a matching runtime are skipped.

Single-run returns JSON with:
- overview: Basic run information (run_id, workflow_name, status, conclusion, created_at, started_at, updated_at, duration, event, branch, url, logs_path, experiment)
- metrics: Execution metrics (token_usage, estimated_cost, turns, error_count, warning_count)
- jobs: List of job details (name, status, conclusion, duration)
- downloaded_files: List of artifact files (path, size, size_formatted, description, is_directory)
- missing_tools: Tools that were requested but not available (tool, reason, alternatives, timestamp, workflow_name, run_id, experiment_name, variant)
- mcp_failures: MCP server failures (server_name, status, timestamp, workflow_name, run_id, experiment_name, variant)
- noop_reports: Noop signals from agents (message, timestamp, workflow_name, run_id, experiment_name, variant)
- continuation_requests: Metadata-only continuation requests (message, timestamp, workflow_name, run_id, experiment_name, variant), not successful continuations or automatic dispatch/resume
- missing_data: Missing data reports (data_type, reason, context, alternatives, timestamp, workflow_name, run_id, experiment_name, variant)
- errors: Error details (file, line, type, message)
- warnings: Warning details (file, line, type, message)
- tool_usage: Tool usage statistics (name, call_count, max_output_size, max_duration)
- firewall_analysis: Network firewall analysis if available (total_requests, allowed_requests, blocked_requests, allowed_domains, blocked_domains)
- experiments: A/B experiment assignments if present (assignments map, cumulative_counts map)
- graders: Deterministic grader results if present (results with id, name, status, value, unit, passed, direction, threshold, plus aggregate counts: total, passed, failed, error_count, unavailable_count)

Multi-run diff returns JSON describing changes between the base and each comparison run.

Audit reserves response time before the default 60-second tool deadline. On timeout,
returns an error envelope with partial:true and complete:false, plus partial_results
when single-run metadata or analysis results are available. Incomplete results are
not complete audit reports. Retry to reuse downloaded artifacts, or narrow artifacts.`

func mcpAuditResponseDeadline(ctx context.Context) time.Time {
	return mcpToolResponseDeadline(ctx)
}

// newAuditToolHandler builds the handler for the audit tool.
func newAuditToolHandler(execCmd execCmdFunc, actor string, validateActor bool) func(context.Context, *mcp.CallToolRequest, auditArgs) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, args auditArgs) (*mcp.CallToolResult, any, error) {
		// Check actor permissions first
		if err := checkActorPermission(ctx, actor, validateActor, "audit"); err != nil {
			return nil, nil, err
		}

		// Check for cancellation before starting
		select {
		case <-ctx.Done():
			return nil, nil, newMCPError(jsonrpc.CodeInternalError, "request cancelled", ctx.Err().Error())
		default:
		}

		if args.Variant != "" && args.Experiment == "" {
			return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, "--variant requires --experiment", nil)
		}

		runItems, err := resolveAuditRunItems(args)
		if err != nil {
			return nil, nil, err
		}

		responseDeadline := mcpAuditResponseDeadline(ctx)
		subCtx, subCancel := context.WithDeadline(ctx, responseDeadline)
		defer subCancel()
		notifyProgress(ctx, req, 0, 100, "Downloading audit artifacts...")

		// Execute the CLI command.
		// Use separate stdout/stderr capture instead of CombinedOutput because:
		// - Stdout contains JSON output (--json flag)
		// - Stderr contains console messages and debug logs that shouldn't be mixed with JSON
		stdout, execErr := runMCPAuditSubprocess(subCtx, responseDeadline, execCmd, args, runItems)

		// The audit command outputs JSON to stdout when --json flag is used.
		// If the command fails, we need to provide detailed error information.
		if execErr != nil {
			return buildAuditErrorResult(execErr, stdout, runItems)
		}
		outputStr := string(stdout)

		notifyProgress(ctx, req, 100, 100, "Audit complete")

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: outputStr},
			},
		}, nil, nil
	}
}

func runMCPAuditSubprocess(ctx context.Context, responseDeadline time.Time, execCmd execCmdFunc, args auditArgs, runItems []string) ([]byte, error) {
	if err := defaultMCPSubprocessGuardrail.acquire(ctx); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, &mcpStageError{stage: "subprocess_slot", err: err}
	}
	defer defaultMCPSubprocessGuardrail.release()

	timeout := time.Until(responseDeadline)
	if timeout <= mcpAuditResponseMargin {
		return nil, &mcpStageError{stage: "subprocess_slot", err: context.DeadlineExceeded}
	}
	cmdArgs := buildAuditCommandArgs(args, runItems)
	timeoutArgs := []string{"--timeout", (timeout - mcpAuditResponseMargin).String()}
	if boundary := slices.Index(cmdArgs, "--"); boundary >= 0 {
		cmdArgs = slices.Insert(cmdArgs, boundary, timeoutArgs...)
	} else {
		cmdArgs = append(cmdArgs, timeoutArgs...)
	}
	cmd := execCmd(ctx, cmdArgs...)
	cmd.WaitDelay = time.Second
	stdout, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return stdout, &mcpStageError{stage: "audit", err: ctx.Err()}
		}
		if errors.Is(err, exec.ErrWaitDelay) {
			return stdout, &mcpStageError{stage: "pipe_drain", err: err}
		}
		// The *exec.ExitError (with Stderr) is returned unchanged: buildAuditErrorResult
		// extracts the user-facing message from it without leaking debug log lines.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			mcpLog.Printf("Audit subprocess exited with code %d (stderr: %d bytes)", exitErr.ExitCode(), len(exitErr.Stderr))
		}
		return stdout, err
	}
	return stdout, nil
}

// resolveAuditRunItems resolves the list of run IDs/URLs to pass to the audit
// command. run_ids_or_urls takes precedence; it falls back to run_id, then to
// the deprecated run_id_or_url.
func resolveAuditRunItems(args auditArgs) ([]string, error) {
	runItems := args.RunIDsOrURLs
	if len(runItems) == 0 {
		runID, hasRunID, err := normalizeAuditRunInput(args.RunID, "run_id")
		if err != nil {
			return nil, newMCPError(jsonrpc.CodeInvalidParams, err.Error(), nil)
		}
		if hasRunID {
			if err := validateMCPPositionalArgs("run_id", runID); err != nil {
				return nil, err
			}
			runItems = []string{runID}
		}
	}
	if len(runItems) == 0 {
		runIDOrURL, hasRunIDOrURL, err := normalizeAuditRunInput(args.RunIDOrURL, "run_id_or_url")
		if err != nil {
			return nil, newMCPError(jsonrpc.CodeInvalidParams, err.Error(), nil)
		}
		if hasRunIDOrURL {
			if err := validateMCPPositionalArgs("run_id_or_url", runIDOrURL); err != nil {
				return nil, err
			}
			runItems = []string{runIDOrURL}
		}
	}
	if len(runItems) == 0 {
		return nil, newMCPError(jsonrpc.CodeInvalidParams, "at least one run ID or URL must be provided via run_ids_or_urls, run_id, or run_id_or_url", nil)
	}
	if err := validateMCPPositionalArgs("run_ids_or_urls", runItems...); err != nil {
		return nil, err
	}
	return runItems, nil
}

// buildAuditCommandArgs builds the `gh aw audit` command arguments.
// Output is forced to /tmp/gh-aw/aw-mcp/logs for the MCP server (same as logs)
// and --json is used for structured MCP consumption. All run IDs/URLs are passed
// directly - the audit command handles single vs. diff mode.
func buildAuditCommandArgs(args auditArgs, runItems []string) []string {
	cmdArgs := []string{"audit"}
	cmdArgs = append(cmdArgs, "-o", constants.TmpAwMcpLogsDir, "--json")
	if len(runItems) == 1 {
		cmdArgs = append(cmdArgs, "--no-baseline")
	}
	if len(args.Artifacts) > 0 {
		cmdArgs = append(cmdArgs, "--artifacts", strings.Join(args.Artifacts, ","))
	}
	if args.Experiment != "" {
		cmdArgs = append(cmdArgs, "--experiment", args.Experiment)
	}
	if args.Variant != "" {
		cmdArgs = append(cmdArgs, "--variant", args.Variant)
	}
	if args.Runtime != "" {
		cmdArgs = append(cmdArgs, "--runtime", args.Runtime)
	}
	if args.Delivery {
		cmdArgs = append(cmdArgs, "--delivery")
	}
	if args.Adoption {
		cmdArgs = append(cmdArgs, "--adoption")
	}
	cmdArgs = appendRepoFlagFromEnv(cmdArgs)
	if len(runItems) > 0 {
		cmdArgs = appendMCPPositionals(cmdArgs, runItems...)
	}
	return cmdArgs
}

// buildAuditErrorResult converts a failed audit subprocess execution into a JSON
// error envelope instead of an MCP protocol error so callers always receive
// consistent JSON and the run IDs are always present. Timeouts are tool errors;
// other failures retain the existing graceful JSON error envelope.
func buildAuditErrorResult(err error, stdout []byte, runItems []string) (*mcp.CallToolResult, any, error) {
	// Try to get stderr for message extraction
	var stderr string
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr = string(exitErr.Stderr)
	}

	mcpLog.Printf("Audit command exited with error: %v (stdout length: %d, stderr length: %d)",
		err, len(stdout), len(stderr))

	// Extract the user-facing message from stderr, filtering out debug log lines
	// (e.g. "workflow:script_registry Creating new script registry +151ns")
	// to avoid leaking internal diagnostic output in the MCP error response.
	mainMsg := extractLastConsoleMessage(stderr)
	if mainMsg == "" {
		mainMsg = err.Error()
	}

	errorMsg := "failed to audit workflow run: " + mainMsg
	if len(runItems) > 1 {
		errorMsg = "failed to audit workflow runs: " + mainMsg
	}
	errorEnvelope := map[string]any{
		"error":           errorMsg,
		"run_ids_or_urls": runItems,
		"suggestions": []string{
			"Verify the run ID is correct",
			"Use the 'logs' tool to list recent run IDs",
		},
	}
	report, partial := decodeAuditReport(stdout)
	if partial != nil && partial["partial"] == true && partial["complete"] == false {
		errorEnvelope["partial"] = true
		errorEnvelope["complete"] = false
		errorEnvelope["partial_results"] = summarizeMCPAuditPartialResults(partial)
	}
	pipeDrainTimeout := mcpErrorStage(err, "") == "pipe_drain"
	if pipeDrainTimeout {
		if partial != nil {
			errorEnvelope["partial_results"] = summarizeMCPAuditPartialResults(partial)
		} else {
			errorEnvelope["partial_results"] = map[string]any{"available": report != nil}
		}
	}
	setAuditTimeoutEnvelope(errorEnvelope, err, pipeDrainTimeout, partial)
	jsonBytes, jsonErr := json.Marshal(errorEnvelope)
	if jsonErr != nil {
		return nil, nil, newMCPError(jsonrpc.CodeInternalError, errorMsg, nil)
	}
	return &mcp.CallToolResult{
		IsError: errorEnvelope["partial"] == true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
	}, nil, nil
}

func summarizeMCPAuditPartialResults(partial map[string]any) map[string]any {
	summary := map[string]any{"available": true}
	if overview, ok := partial["overview"].(map[string]any); ok {
		for _, field := range []string{"run_id", "workflow_name", "status", "conclusion", "event"} {
			if value, ok := overview[field]; ok {
				if text, ok := value.(string); ok {
					value = sanitizeMCPUntrustedIdentifier(text)
				}
				summary[field] = value
			}
		}
	}
	for _, field := range []string{"jobs", "missing_tools", "missing_data", "mcp_failures"} {
		if entries, ok := partial[field].([]any); ok {
			summary[field+"_count"] = len(entries)
		}
	}
	return summary
}

func decodeAuditReport(stdout []byte) (any, map[string]any) {
	var report any
	if json.Unmarshal(stdout, &report) != nil {
		return nil, nil
	}
	partial, ok := report.(map[string]any)
	if !ok {
		return report, nil
	}
	return report, partial
}

func setAuditTimeoutEnvelope(errorEnvelope map[string]any, err error, pipeDrain bool, partial map[string]any) {
	if !errors.Is(err, context.DeadlineExceeded) && !pipeDrain && errorEnvelope["partial"] != true {
		return
	}
	stage := mcpErrorStage(err, "audit")
	if partialStage, ok := partial["stage"].(string); ok && isKnownAuditStage(partialStage) {
		stage = partialStage
	}
	errorEnvelope["partial"] = true
	errorEnvelope["complete"] = false
	errorEnvelope["stage"] = stage
	errorEnvelope["error"] = "audit timed out during " + stage
	errorEnvelope["suggestions"] = []string{
		"Retry the same audit to reuse downloaded artifacts",
		"Request fewer artifact sets with artifacts",
	}
}

func isKnownAuditStage(stage string) bool {
	switch stage {
	case "metadata", "artifacts", "analysis", "report", "job_logs":
		return true
	default:
		return false
	}
}

// auditDiffArgs holds the input parameters for the audit-diff tool.
type auditDiffArgs struct {
	BaseRunID     string   `json:"base_run_id"     jsonschema:"Numeric ID of the base (reference) workflow run"`
	CompareRunIDs []string `json:"compare_run_ids" jsonschema:"One or more numeric IDs of the comparison runs"`
	Artifacts     []string `json:"artifacts,omitempty" jsonschema:"Artifact sets to download (default: all)."`
}

// registerAuditDiffTool registers the audit-diff tool with the MCP server.
// It exposes the `gh aw audit diff` subcommand for comparing two workflow runs.
func registerAuditDiffTool(server *mcp.Server, execCmd execCmdFunc, actor string, validateActor bool) error {
	schema, err := generateSchemaWithDefaults[auditDiffArgs](nil)
	if err != nil {
		mcpLog.Printf("Failed to generate audit-diff tool schema: %v", err)
		return err
	}
	schema.Properties["artifacts"].Description += " Valid sets: " + strings.Join(ValidArtifactSetNames(), ", ")

	mcp.AddTool(server, &mcp.Tool{
		Name: "audit-diff",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  boolPtr(true),
		},
		Description: `Compare behavior between a base workflow run and one or more comparison runs.

Downloads artifacts for all referenced runs (using locally cached data when available),
then produces a diff showing:
- New or removed domains in firewall logs
- Domain allow/deny status changes
- Anomaly flags (new denied domains, previously-denied now allowed)
- MCP tool invocation changes (new/removed tools, call/error count diffs)
- Run metrics comparison (token usage, duration, turns)

Returns JSON describing the differences between the base run and each comparison run.`,
		InputSchema: schema,
		Icons:       mcpToolIcons("🔎"),
	}, newAuditDiffToolHandler(execCmd, actor, validateActor))

	return nil
}

// newAuditDiffToolHandler builds the handler for the audit-diff tool.
func newAuditDiffToolHandler(execCmd execCmdFunc, actor string, validateActor bool) func(context.Context, *mcp.CallToolRequest, auditDiffArgs) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, args auditDiffArgs) (*mcp.CallToolResult, any, error) {
		if err := checkActorPermission(ctx, actor, validateActor, "audit-diff"); err != nil {
			return nil, nil, err
		}

		select {
		case <-ctx.Done():
			return nil, nil, newMCPError(jsonrpc.CodeInternalError, "request cancelled", ctx.Err().Error())
		default:
		}

		if args.BaseRunID == "" {
			return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, "base_run_id is required", nil)
		}
		if len(args.CompareRunIDs) == 0 {
			return nil, nil, newMCPError(jsonrpc.CodeInvalidParams, "compare_run_ids must contain at least one run ID", nil)
		}
		if err := validateMCPPositionalArgs("base_run_id", args.BaseRunID); err != nil {
			return nil, nil, err
		}
		if err := validateMCPPositionalArgs("compare_run_ids", args.CompareRunIDs...); err != nil {
			return nil, nil, err
		}

		// Build: gh aw audit diff <base> <compare...> -o ... --json [--artifacts ...]
		cmdArgs := []string{"audit", "diff"}
		cmdArgs = append(cmdArgs, "-o", constants.TmpAwMcpLogsDir, "--json")
		if len(args.Artifacts) > 0 {
			cmdArgs = append(cmdArgs, "--artifacts", strings.Join(args.Artifacts, ","))
		}

		cmdArgs = appendRepoFlagFromEnv(cmdArgs)
		cmdArgs = appendMCPPositionals(cmdArgs, args.BaseRunID)
		cmdArgs = append(cmdArgs, args.CompareRunIDs...)

		notifyProgress(ctx, req, 0, 100, "Downloading artifacts for diff...")

		// Detach from the gateway's per-tool RPC deadline; see newMCPSubprocessContext.
		subCtx, subCancel := newMCPSubprocessContext(ctx, time.Duration(defaultMCPAuditDiffTimeoutMinutes)*time.Minute, "audit-diff")
		defer subCancel()

		stdout, err := runMCPExecOutput(subCtx, execCmd, cmdArgs...)
		outputStr := string(stdout)

		if err != nil {
			return buildAuditDiffErrorResult(err, outputStr, args)
		}

		notifyProgress(ctx, req, 100, 100, "Diff complete")

		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: outputStr}},
		}, nil, nil
	}
}

// buildAuditDiffErrorResult converts a failed audit-diff subprocess execution
// into a JSON error envelope (IsError false) so callers always receive
// consistent JSON rather than a fatal protocol error.
func buildAuditDiffErrorResult(err error, outputStr string, args auditDiffArgs) (*mcp.CallToolResult, any, error) {
	var stderr string
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr = string(exitErr.Stderr)
	}
	mcpLog.Printf("Audit-diff command failed: %v (stdout: %d bytes, stderr: %d bytes)", err, len(outputStr), len(stderr))
	mainMsg := extractLastConsoleMessage(stderr)
	if mainMsg == "" {
		mainMsg = err.Error()
	}
	errorEnvelope := map[string]any{
		"error":        "failed to diff workflow runs: " + mainMsg,
		"base_run_id":  args.BaseRunID,
		"compare_runs": args.CompareRunIDs,
		"suggestions": []string{
			"Verify the run IDs are correct",
			"Use the 'logs' tool to list recent run IDs",
		},
	}
	jsonBytes, jsonErr := json.Marshal(errorEnvelope)
	if jsonErr != nil {
		return nil, nil, newMCPError(jsonrpc.CodeInternalError, "failed to diff workflow runs: "+mainMsg, nil)
	}
	return &mcp.CallToolResult{
		IsError: false,
		Content: []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
	}, nil, nil
}

// notifyProgress sends a progress notification to the MCP client if the request
// includes a progress token. The req, req.Params, and req.Session fields are
// checked for nil before use. Errors are silently ignored because progress
// notifications are best-effort; the tool result is not affected. If the client
// has disconnected or the notification fails for any reason, the tool continues
// executing normally.
func notifyProgress(ctx context.Context, req *mcp.CallToolRequest, progress, total float64, message string) {
	if req == nil || req.Session == nil {
		return
	}
	if token := req.Params.GetProgressToken(); token != nil {
		_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: token,
			Progress:      progress,
			Total:         total,
			Message:       message,
		})
	}
}

// filtering out debug log lines (e.g. "workflow:script_registry Creating... +151ns").
// Console messages are identified by their prefix symbols (✗, ✓, ℹ, ⚠, etc.).
// Falls back to the last non-empty line if no console message is found.
func extractLastConsoleMessage(stderr string) string {
	// Console message prefixes used by the console package
	consoleSymbols := []string{"✗ ", "✓ ", console.InfoPrefix, "ℹ ", "⚠ ", "⚡ ", "🔨 ", "❓ ", "🔍 "}

	var lastConsole string
	var lastLine string

	for line := range strings.SplitSeq(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lastLine = trimmed
		for _, sym := range consoleSymbols {
			if strings.HasPrefix(trimmed, sym) {
				lastConsole = trimmed
				break
			}
		}
	}

	if lastConsole != "" {
		return lastConsole
	}
	return lastLine
}
