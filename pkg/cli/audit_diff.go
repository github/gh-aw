package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/uasdtw"
)

var auditDiffLog = logger.New("cli:audit_diff")

// volumeChangeThresholdPercent is the minimum percentage increase to flag as a volume change.
// >100% increase means the request count more than doubled.
const volumeChangeThresholdPercent = 100.0

// DiffEntryBase holds common anomaly-flagging fields shared by all diff entry types.
type DiffEntryBase struct {
	Status      string `json:"status"`
	IsAnomaly   bool   `json:"is_anomaly,omitempty"`   // Flagged as anomalous
	AnomalyNote string `json:"anomaly_note,omitempty"` // Human-readable anomaly explanation
}

// DomainDiffEntry represents the diff for a single domain between two runs
type DomainDiffEntry struct {
	Domain string `json:"domain"`
	DiffEntryBase
	Run1Allowed  int    `json:"run1_allowed"`            // Allowed requests in run 1
	Run1Blocked  int    `json:"run1_blocked"`            // Blocked requests in run 1
	Run2Allowed  int    `json:"run2_allowed"`            // Allowed requests in run 2
	Run2Blocked  int    `json:"run2_blocked"`            // Blocked requests in run 2
	Run1Status   string `json:"run1_status,omitempty"`   // "allowed", "denied", or "" for new domains
	Run2Status   string `json:"run2_status,omitempty"`   // "allowed", "denied", or "" for removed domains
	VolumeChange string `json:"volume_change,omitempty"` // e.g. "+287%" or "-50%"
}

// FirewallDiff represents the complete diff between two runs' firewall behavior
type FirewallDiff struct {
	Run1ID         int64               `json:"run1_id"`
	Run2ID         int64               `json:"run2_id"`
	NewDomains     []DomainDiffEntry   `json:"new_domains,omitempty"`
	RemovedDomains []DomainDiffEntry   `json:"removed_domains,omitempty"`
	StatusChanges  []DomainDiffEntry   `json:"status_changes,omitempty"`
	VolumeChanges  []DomainDiffEntry   `json:"volume_changes,omitempty"`
	Summary        FirewallDiffSummary `json:"summary"`
}

// FirewallDiffSummary provides a quick overview of the diff
type FirewallDiffSummary struct {
	NewDomainCount     int  `json:"new_domain_count"`
	RemovedDomainCount int  `json:"removed_domain_count"`
	StatusChangeCount  int  `json:"status_change_count"`
	VolumeChangeCount  int  `json:"volume_change_count"`
	HasAnomalies       bool `json:"has_anomalies"`
	AnomalyCount       int  `json:"anomaly_count"`
}

// computeFirewallDiff computes the diff between two FirewallAnalysis results.
// run1 is the "before" (baseline) and run2 is the "after" (comparison target).
// Either analysis may be nil, indicating no firewall data for that run.
func computeFirewallDiff(run1ID, run2ID int64, run1, run2 *FirewallAnalysis) *FirewallDiff {
	auditDiffLog.Printf("Computing firewall diff: run1=%d, run2=%d", run1ID, run2ID)
	diff := &FirewallDiff{
		Run1ID: run1ID,
		Run2ID: run2ID,
	}

	run1Stats, run2Stats := firewallDomainStats(run1, run2)

	// If both are nil/empty, return empty diff
	if len(run1Stats) == 0 && len(run2Stats) == 0 {
		return diff
	}

	// Sorted domain list for deterministic output
	sortedDomains := sliceutil.SortedKeys(collectAllDomains(run1Stats, run2Stats))

	anomalyCount := 0

	for _, domain := range sortedDomains {
		stats1, inRun1 := run1Stats[domain]
		stats2, inRun2 := run2Stats[domain]
		anomalyCount += appendFirewallDomainDiff(diff, domain, stats1, stats2, inRun1, inRun2)
	}

	diff.Summary = FirewallDiffSummary{
		NewDomainCount:     len(diff.NewDomains),
		RemovedDomainCount: len(diff.RemovedDomains),
		StatusChangeCount:  len(diff.StatusChanges),
		VolumeChangeCount:  len(diff.VolumeChanges),
		HasAnomalies:       anomalyCount > 0,
		AnomalyCount:       anomalyCount,
	}

	auditDiffLog.Printf("Firewall diff complete: new=%d, removed=%d, status_changes=%d, volume_changes=%d, anomalies=%d",
		len(diff.NewDomains), len(diff.RemovedDomains), len(diff.StatusChanges), len(diff.VolumeChanges), anomalyCount)
	return diff
}

func firewallDomainStats(run1, run2 *FirewallAnalysis) (map[string]DomainRequestStats, map[string]DomainRequestStats) {
	run1Stats := make(map[string]DomainRequestStats)
	run2Stats := make(map[string]DomainRequestStats)
	if run1 != nil {
		run1Stats = run1.RequestsByDomain
	}
	if run2 != nil {
		run2Stats = run2.RequestsByDomain
	}
	return run1Stats, run2Stats
}

func collectAllDomains(run1Stats, run2Stats map[string]DomainRequestStats) map[string]struct{} {
	allDomains := make(map[string]struct{})
	for domain := range run1Stats {
		allDomains[domain] = struct{}{}
	}
	for domain := range run2Stats {
		allDomains[domain] = struct{}{}
	}
	return allDomains
}

func appendFirewallDomainDiff(diff *FirewallDiff, domain string, stats1, stats2 DomainRequestStats, inRun1, inRun2 bool) int {
	if !inRun1 && inRun2 {
		entry, anomalyCount := buildNewFirewallDomainEntry(domain, stats2)
		diff.NewDomains = append(diff.NewDomains, entry)
		return anomalyCount
	}
	if inRun1 && !inRun2 {
		entry, anomalyCount := buildRemovedFirewallDomainEntry(domain, stats1)
		diff.RemovedDomains = append(diff.RemovedDomains, entry)
		return anomalyCount
	}
	return appendExistingFirewallDomainDiff(diff, domain, stats1, stats2)
}

func buildNewFirewallDomainEntry(domain string, stats2 DomainRequestStats) (DomainDiffEntry, int) {
	entry := DomainDiffEntry{
		Domain:      domain,
		Status:      "new",
		Run2Allowed: stats2.Allowed,
		Run2Blocked: stats2.Blocked,
		Run2Status:  classifyFirewallDomainStatus(stats2),
	}
	if stats2.Blocked > 0 {
		entry.IsAnomaly = true
		entry.AnomalyNote = "new denied domain"
		return entry, 1
	}
	return entry, 0
}

func buildRemovedFirewallDomainEntry(domain string, stats1 DomainRequestStats) (DomainDiffEntry, int) {
	entry := DomainDiffEntry{
		Domain:      domain,
		Status:      "removed",
		Run1Allowed: stats1.Allowed,
		Run1Blocked: stats1.Blocked,
		Run1Status:  classifyFirewallDomainStatus(stats1),
	}
	if stats1.Blocked > 0 {
		entry.IsAnomaly = true
		entry.AnomalyNote = "denied in base run — absent from comparison run"
		return entry, 1
	}
	return entry, 0
}

// appendExistingFirewallDomainDiff appends a diff entry for a domain present in both runs.
// Returns 1 if an anomaly was detected (a security-relevant status flip), 0 otherwise.
// Volume changes are recorded in diff.VolumeChanges but are not counted as anomalies.
func appendExistingFirewallDomainDiff(diff *FirewallDiff, domain string, stats1, stats2 DomainRequestStats) int {
	status1 := classifyFirewallDomainStatus(stats1)
	status2 := classifyFirewallDomainStatus(stats2)
	if status1 != status2 {
		entry := DomainDiffEntry{
			Domain:      domain,
			Status:      "status_changed",
			Run1Allowed: stats1.Allowed,
			Run1Blocked: stats1.Blocked,
			Run2Allowed: stats2.Allowed,
			Run2Blocked: stats2.Blocked,
			Run1Status:  status1,
			Run2Status:  status2,
		}
		if status1 == "denied" && status2 == "allowed" {
			entry.IsAnomaly = true
			entry.AnomalyNote = "previously denied, now allowed"
			diff.StatusChanges = append(diff.StatusChanges, entry)
			return 1 // anomaly: a previously-blocked domain is now allowed
		}
		if status1 == "allowed" && status2 == "denied" {
			entry.IsAnomaly = true
			entry.AnomalyNote = "previously allowed, now denied"
			diff.StatusChanges = append(diff.StatusChanges, entry)
			return 1 // anomaly: a previously-allowed domain is now blocked
		}
		diff.StatusChanges = append(diff.StatusChanges, entry)
		return 0 // status changed (e.g. mixed ↔ allowed) but not a security-relevant flip
	}

	total1 := stats1.Allowed + stats1.Blocked
	total2 := stats2.Allowed + stats2.Blocked
	if total1 == 0 {
		return 0 // no baseline traffic; nothing to compare
	}
	pctChange := (float64(total2-total1) / float64(total1)) * 100
	if math.Abs(pctChange) <= volumeChangeThresholdPercent {
		return 0 // volume within threshold; not noteworthy
	}
	diff.VolumeChanges = append(diff.VolumeChanges, DomainDiffEntry{
		Domain:       domain,
		Status:       "volume_changed",
		Run1Allowed:  stats1.Allowed,
		Run1Blocked:  stats1.Blocked,
		Run2Allowed:  stats2.Allowed,
		Run2Blocked:  stats2.Blocked,
		Run1Status:   status1,
		Run2Status:   status2,
		VolumeChange: formatVolumeChange(total1, total2),
	})
	return 0 // volume change recorded but not classified as an anomaly
}

// classifyFirewallDomainStatus returns "allowed", "denied", or "mixed" based on request stats
func classifyFirewallDomainStatus(stats DomainRequestStats) string {
	if stats.Allowed > 0 && stats.Blocked == 0 {
		return "allowed"
	}
	if stats.Blocked > 0 && stats.Allowed == 0 {
		return "denied"
	}
	if stats.Allowed > 0 && stats.Blocked > 0 {
		return "mixed"
	}
	return "unknown"
}

// MCPToolDiffEntry represents the diff for a single MCP tool between two runs
type MCPToolDiffEntry struct {
	ServerName string `json:"server_name"`
	ToolName   string `json:"tool_name"`
	DiffEntryBase
	Run1CallCount   int    `json:"run1_call_count,omitempty"` // Call count in run 1
	Run2CallCount   int    `json:"run2_call_count,omitempty"` // Call count in run 2
	Run1ErrorCount  int    `json:"run1_error_count,omitempty"`
	Run2ErrorCount  int    `json:"run2_error_count,omitempty"`
	CallCountChange string `json:"call_count_change,omitempty"` // e.g. "+2", "-3"
}

// MCPToolsDiff represents the complete diff of MCP tool invocations between two runs
type MCPToolsDiff struct {
	NewTools     []MCPToolDiffEntry  `json:"new_tools,omitempty"`
	RemovedTools []MCPToolDiffEntry  `json:"removed_tools,omitempty"`
	ChangedTools []MCPToolDiffEntry  `json:"changed_tools,omitempty"`
	Summary      MCPToolsDiffSummary `json:"summary"`
}

// MCPToolsDiffSummary provides a quick overview of MCP tool changes
type MCPToolsDiffSummary struct {
	NewToolCount     int  `json:"new_tool_count"`
	RemovedToolCount int  `json:"removed_tool_count"`
	ChangedToolCount int  `json:"changed_tool_count"`
	HasAnomalies     bool `json:"has_anomalies"`
	AnomalyCount     int  `json:"anomaly_count"`
}

// TokenUsageDiff represents the detailed diff of token usage between two runs,
// based on the firewall proxy token-usage.jsonl data from RunSummary.TokenUsage.
type TokenUsageDiff struct {
	Run1InputTokens        int     `json:"run1_input_tokens"`
	Run2InputTokens        int     `json:"run2_input_tokens"`
	InputTokensChange      string  `json:"input_tokens_change,omitempty"`
	Run1OutputTokens       int     `json:"run1_output_tokens"`
	Run2OutputTokens       int     `json:"run2_output_tokens"`
	OutputTokensChange     string  `json:"output_tokens_change,omitempty"`
	Run1CacheReadTokens    int     `json:"run1_cache_read_tokens"`
	Run2CacheReadTokens    int     `json:"run2_cache_read_tokens"`
	CacheReadTokensChange  string  `json:"cache_read_tokens_change,omitempty"`
	Run1CacheWriteTokens   int     `json:"run1_cache_write_tokens"`
	Run2CacheWriteTokens   int     `json:"run2_cache_write_tokens"`
	CacheWriteTokensChange string  `json:"cache_write_tokens_change,omitempty"`
	Run1AIC                float64 `json:"run1_aic,omitempty"`
	Run2AIC                float64 `json:"run2_aic,omitempty"`
	AICChange              string  `json:"aic_change,omitempty"`
	Run1TotalRequests      int     `json:"run1_total_requests"`
	Run2TotalRequests      int     `json:"run2_total_requests"`
	RequestsDelta          string  `json:"requests_delta,omitempty"` // Absolute request-count delta, e.g. "+4"
	Run1CacheEfficiency    float64 `json:"run1_cache_efficiency"`
	Run2CacheEfficiency    float64 `json:"run2_cache_efficiency"`
	CacheEfficiencyChange  string  `json:"cache_efficiency_change,omitempty"` // Percentage-point delta, e.g. "+1.5pp"
}

// ToolCallDiffEntry represents the diff for a single engine-level tool between two runs.
// Tool data comes from RunSummary.Metrics.ToolCalls (LogMetrics.ToolCalls).
type ToolCallDiffEntry struct {
	Name string `json:"name"`
	DiffEntryBase
	Run1CallCount     int    `json:"run1_call_count"`                // Call count in run 1 (0 if new)
	Run2CallCount     int    `json:"run2_call_count"`                // Call count in run 2 (0 if removed)
	CallCountChange   string `json:"call_count_change,omitempty"`    // e.g. "+3", "-1"
	Run1MaxInputSize  int    `json:"run1_max_input_size,omitempty"`  // Max input size (tokens) seen in run 1
	Run2MaxInputSize  int    `json:"run2_max_input_size,omitempty"`  // Max input size (tokens) seen in run 2
	Run1MaxOutputSize int    `json:"run1_max_output_size,omitempty"` // Max output size (tokens) seen in run 1
	Run2MaxOutputSize int    `json:"run2_max_output_size,omitempty"` // Max output size (tokens) seen in run 2
}

// BashCommandsDiff tracks bash-specific tool call differences between two runs.
// It aggregates calls to the generic "bash" / "Bash" tool and per-command "bash_*" entries
// (the latter are generated by the Codex engine log parser which records each unique shell command).
type BashCommandsDiff struct {
	Run1TotalCalls   int                 `json:"run1_total_calls"`
	Run2TotalCalls   int                 `json:"run2_total_calls"`
	TotalCallsChange string              `json:"total_calls_change,omitempty"` // e.g. "+5", "-2"
	Commands         []ToolCallDiffEntry `json:"commands,omitempty"`           // per-command breakdown (from bash_* names)
}

// ToolCallsDiffSummary provides a quick overview of engine-level tool call changes
type ToolCallsDiffSummary struct {
	NewToolCount     int `json:"new_tool_count"`
	RemovedToolCount int `json:"removed_tool_count"`
	ChangedToolCount int `json:"changed_tool_count"`
	Run1TotalCalls   int `json:"run1_total_calls"` // Total across all tools in run 1
	Run2TotalCalls   int `json:"run2_total_calls"` // Total across all tools in run 2
}

// ToolCallsDiff represents the diff of engine-level tool invocations between two runs.
// It uses data from RunSummary.Metrics.ToolCalls (LogMetrics.ToolCalls) which is populated
// by engine-specific log parsers (Claude, Codex, Copilot).
type ToolCallsDiff struct {
	NewTools     []ToolCallDiffEntry  `json:"new_tools,omitempty"`     // Tools only in run 2
	RemovedTools []ToolCallDiffEntry  `json:"removed_tools,omitempty"` // Tools only in run 1
	ChangedTools []ToolCallDiffEntry  `json:"changed_tools,omitempty"` // Tools with changed call counts
	AllTools     []ToolCallDiffEntry  `json:"all_tools,omitempty"`     // Complete view of all tools across both runs
	BashDiff     *BashCommandsDiff    `json:"bash_diff,omitempty"`     // Bash-specific analysis
	Summary      ToolCallsDiffSummary `json:"summary"`
}

// RunMetricsDiff represents the diff of run-level metrics (token usage, duration, turns) between two runs
type RunMetricsDiff struct {
	Run1TokenUsage         int                  `json:"run1_token_usage"`
	Run2TokenUsage         int                  `json:"run2_token_usage"`
	TokenUsageChange       string               `json:"token_usage_change,omitempty"` // e.g. "+15%", "-5%"
	Run1Duration           string               `json:"run1_duration,omitempty"`
	Run2Duration           string               `json:"run2_duration,omitempty"`
	DurationChange         string               `json:"duration_change,omitempty"` // e.g. "+2m30s", "-1m"
	Run1Turns              int                  `json:"run1_turns,omitempty"`
	Run2Turns              int                  `json:"run2_turns,omitempty"`
	TurnsChange            int                  `json:"turns_change,omitempty"`
	Run1TokensPerTurn      int                  `json:"run1_tokens_per_turn,omitempty"`   // Avg token usage per turn in run 1
	Run2TokensPerTurn      int                  `json:"run2_tokens_per_turn,omitempty"`   // Avg token usage per turn in run 2
	TokensPerTurnChange    string               `json:"tokens_per_turn_change,omitempty"` // e.g. "+20%", "-10%"
	Run1WorkingSetRebuild  *float64             `json:"run1_working_set_rebuild_factor,omitempty"`
	Run2WorkingSetRebuild  *float64             `json:"run2_working_set_rebuild_factor,omitempty"`
	WorkingSetRebuildDelta string               `json:"working_set_rebuild_factor_change,omitempty"`
	TokenUsageDetails      *TokenUsageDiff      `json:"token_usage_details,omitempty"`       // Detailed breakdown from firewall proxy
	GitHubRateLimitDetails *GitHubRateLimitDiff `json:"github_rate_limit_details,omitempty"` // GitHub API quota consumption diff
	ToolCallsDiff          *ToolCallsDiff       `json:"tool_calls_diff,omitempty"`           // Engine-level tool call diff
}

// GitHubRateLimitDiff represents the diff of GitHub API quota consumption between two runs.
// It is populated from the github_rate_limits.jsonl artifact (GitHubRateLimitUsage).
type GitHubRateLimitDiff struct {
	Run1TotalAPICalls  int    `json:"run1_total_api_calls"`
	Run2TotalAPICalls  int    `json:"run2_total_api_calls"`
	APICallsChange     string `json:"api_calls_change,omitempty"` // e.g. "+20%", "-5%"
	Run1CoreConsumed   int    `json:"run1_core_consumed,omitempty"`
	Run2CoreConsumed   int    `json:"run2_core_consumed,omitempty"`
	CoreConsumedChange string `json:"core_consumed_change,omitempty"` // e.g. "+10%", "-3%"
	Run1CoreRemaining  int    `json:"run1_core_remaining,omitempty"`
	Run2CoreRemaining  int    `json:"run2_core_remaining,omitempty"`
	Run1CoreLimit      int    `json:"run1_core_limit,omitempty"`
	Run2CoreLimit      int    `json:"run2_core_limit,omitempty"`
}

// AuditDiff is the top-level diff combining firewall behavior, MCP tool invocations,
// and run-level metrics between two workflow runs.
type AuditDiff struct {
	Run1ID         int64           `json:"run1_id"`
	Run2ID         int64           `json:"run2_id"`
	FirewallDiff   *FirewallDiff   `json:"firewall_diff,omitempty"`
	MCPToolsDiff   *MCPToolsDiff   `json:"mcp_tools_diff,omitempty"`
	RunMetricsDiff *RunMetricsDiff `json:"run_metrics_diff,omitempty"`
	DTW            *uasdtw.Result  `json:"dtw,omitempty"`
}

// computeAuditDiff produces a full AuditDiff combining firewall, MCP tool, and run metrics diffs.
func computeAuditDiff(run1ID, run2ID int64, summary1, summary2 *RunSummary) *AuditDiff {
	auditDiffLog.Printf("Computing full audit diff: run1=%d, run2=%d", run1ID, run2ID)
	diff := &AuditDiff{
		Run1ID: run1ID,
		Run2ID: run2ID,
	}

	var fw1, fw2 *FirewallAnalysis
	if summary1 != nil {
		fw1 = summary1.FirewallAnalysis
	}
	if summary2 != nil {
		fw2 = summary2.FirewallAnalysis
	}
	diff.FirewallDiff = computeFirewallDiff(run1ID, run2ID, fw1, fw2)

	var mcp1, mcp2 *MCPToolUsageData
	if summary1 != nil {
		mcp1 = summary1.MCPToolUsage
	}
	if summary2 != nil {
		mcp2 = summary2.MCPToolUsage
	}
	if mcp1 != nil || mcp2 != nil {
		diff.MCPToolsDiff = computeMCPToolsDiff(mcp1, mcp2)
	}

	metricsDiff := computeRunMetricsDiff(summary1, summary2)
	if metricsDiff != nil {
		diff.RunMetricsDiff = metricsDiff
	}

	return diff
}

// mcpToolKey returns a unique key for an MCP tool given its server and tool name.
func mcpToolKey(serverName, toolName string) string {
	return serverName + ":" + toolName
}

// computeMCPToolsDiff computes the diff between two runs' MCP tool usage.
// run1 is the "before" (baseline) and run2 is the "after" (comparison target).
func computeMCPToolsDiff(run1, run2 *MCPToolUsageData) *MCPToolsDiff {
	run1Count, run2Count := 0, 0
	if run1 != nil {
		run1Count = len(run1.Summary)
	}
	if run2 != nil {
		run2Count = len(run2.Summary)
	}
	auditDiffLog.Printf("Computing MCP tools diff: run1_tools=%d, run2_tools=%d", run1Count, run2Count)
	run1Tools := mcpToolsForDiff(run1)
	run2Tools := mcpToolsForDiff(run2)

	allKeys := make(map[string]struct{})
	for k := range run1Tools {
		allKeys[k] = struct{}{}
	}
	for k := range run2Tools {
		allKeys[k] = struct{}{}
	}

	sortedKeys := sliceutil.SortedKeys(allKeys)

	diff := &MCPToolsDiff{}
	anomalyCount := 0

	for _, key := range sortedKeys {
		s1, inRun1 := run1Tools[key]
		s2, inRun2 := run2Tools[key]
		anomalyCount += appendMCPToolDiff(diff, s1, s2, inRun1, inRun2)
	}

	diff.Summary = MCPToolsDiffSummary{
		NewToolCount:     len(diff.NewTools),
		RemovedToolCount: len(diff.RemovedTools),
		ChangedToolCount: len(diff.ChangedTools),
		HasAnomalies:     anomalyCount > 0,
		AnomalyCount:     anomalyCount,
	}

	return diff
}

func mcpToolsForDiff(run *MCPToolUsageData) map[string]MCPToolSummary {
	tools := make(map[string]MCPToolSummary)
	if run != nil {
		for _, summary := range run.Summary {
			summary.syncFieldsFromBase()
			tools[mcpToolKey(summary.ServerName, summary.ToolName)] = summary
		}
	}
	return tools
}

func appendMCPToolDiff(diff *MCPToolsDiff, s1, s2 MCPToolSummary, inRun1, inRun2 bool) int {
	if !inRun1 && inRun2 {
		entry := MCPToolDiffEntry{
			ServerName: s2.ServerName, ToolName: s2.ToolName, Status: "new",
			Run2CallCount: s2.CallCount, Run2ErrorCount: s2.ErrorCount,
		}
		if s2.ErrorCount > 0 {
			entry.IsAnomaly = true
			entry.AnomalyNote = "new tool with errors"
		}
		diff.NewTools = append(diff.NewTools, entry)
		if entry.IsAnomaly {
			return 1
		}
	} else if inRun1 && !inRun2 {
		diff.RemovedTools = append(diff.RemovedTools, MCPToolDiffEntry{
			ServerName: s1.ServerName, ToolName: s1.ToolName, Status: "removed",
			Run1CallCount: s1.CallCount, Run1ErrorCount: s1.ErrorCount,
		})
	} else if s1.CallCount != s2.CallCount || s1.ErrorCount != s2.ErrorCount {
		entry := MCPToolDiffEntry{
			ServerName: s1.ServerName, ToolName: s1.ToolName, Status: "changed",
			Run1CallCount: s1.CallCount, Run2CallCount: s2.CallCount,
			Run1ErrorCount: s1.ErrorCount, Run2ErrorCount: s2.ErrorCount,
			CallCountChange: formatCountChange(s1.CallCount, s2.CallCount),
		}
		if s2.ErrorCount > s1.ErrorCount {
			entry.IsAnomaly = true
			entry.AnomalyNote = "error count increased"
		}
		diff.ChangedTools = append(diff.ChangedTools, entry)
		if entry.IsAnomaly {
			return 1
		}
	}
	return 0
}

// computeRunMetricsDiff computes the diff of run-level metrics between two runs.
// Returns nil if no meaningful metrics data is available.
func computeRunMetricsDiff(summary1, summary2 *RunSummary) *RunMetricsDiff {
	if summary1 == nil {
		summary1 = &RunSummary{}
	}
	if summary2 == nil {
		summary2 = &RunSummary{}
	}
	run1Tokens, run2Tokens := summary1.Run.TokenUsage, summary2.Run.TokenUsage
	run1Duration, run2Duration := summary1.Run.Duration, summary2.Run.Duration
	run1Turns, ws1 := runSummaryDiffMetrics(summary1)
	run2Turns, ws2 := runSummaryDiffMetrics(summary2)

	// Skip if there is no meaningful data
	hasTokenDetails := summary1.TokenUsage != nil || summary2.TokenUsage != nil
	hasRateLimitDetails := summary1.GitHubRateLimitUsage != nil || summary2.GitHubRateLimitUsage != nil
	if run1Tokens == 0 && run2Tokens == 0 && run1Duration == 0 && run2Duration == 0 && run1Turns == 0 && run2Turns == 0 && ws1 == nil && ws2 == nil && !hasTokenDetails && !hasRateLimitDetails {
		return nil
	}

	diff := &RunMetricsDiff{
		Run1TokenUsage:        run1Tokens,
		Run2TokenUsage:        run2Tokens,
		Run1Turns:             run1Turns,
		Run2Turns:             run2Turns,
		TurnsChange:           run2Turns - run1Turns,
		Run1WorkingSetRebuild: ws1,
		Run2WorkingSetRebuild: ws2,
	}

	if run1Tokens > 0 || run2Tokens > 0 {
		diff.TokenUsageChange = formatVolumeChange(run1Tokens, run2Tokens)
	}

	setRunDurationDiff(diff, run1Duration, run2Duration)

	// Compute tokens per turn using engine-level token usage.
	if run1Turns > 0 {
		diff.Run1TokensPerTurn = run1Tokens / run1Turns
	}
	if run2Turns > 0 {
		diff.Run2TokensPerTurn = run2Tokens / run2Turns
	}
	if diff.Run1TokensPerTurn > 0 || diff.Run2TokensPerTurn > 0 {
		diff.TokensPerTurnChange = formatVolumeChange(diff.Run1TokensPerTurn, diff.Run2TokensPerTurn)
	}
	if ws1 != nil && ws2 != nil && *ws1 > 0 {
		diff.WorkingSetRebuildDelta = fmt.Sprintf("%+.1f%%", ((*ws2-*ws1)/(*ws1))*100)
	}

	diff.TokenUsageDetails = computeTokenUsageDiff(summary1.TokenUsage, summary2.TokenUsage)
	diff.GitHubRateLimitDetails = computeGitHubRateLimitDiff(summary1.GitHubRateLimitUsage, summary2.GitHubRateLimitUsage)
	diff.ToolCallsDiff = computeToolCallsDiff(&summary1.Metrics, &summary2.Metrics)

	auditDiffLog.Printf("Run metrics diff: tokens %d->%d, turns %d->%d, has_token_details=%t, has_rate_limit_details=%t", run1Tokens, run2Tokens, run1Turns, run2Turns, hasTokenDetails, hasRateLimitDetails)
	return diff
}

func runSummaryDiffMetrics(summary *RunSummary) (int, *float64) {
	turns := summary.Run.Turns
	// Run.Turns may be zero on cached-summary paths; Metrics.Turns is authoritative.
	if turns == 0 && summary.Metrics.Turns > 0 {
		turns = summary.Metrics.Turns
	}
	if summary.WorkingSet != nil {
		return turns, summary.WorkingSet.RebuildFactor
	}
	return turns, nil
}

func setRunDurationDiff(diff *RunMetricsDiff, run1Duration, run2Duration time.Duration) {
	if run1Duration > 0 {
		diff.Run1Duration = run1Duration.Round(time.Second).String()
	}
	if run2Duration > 0 {
		diff.Run2Duration = run2Duration.Round(time.Second).String()
	}
	if run1Duration > 0 && run2Duration > 0 {
		delta := run2Duration - run1Duration
		if delta >= 0 {
			diff.DurationChange = "+" + delta.Round(time.Second).String()
		} else {
			diff.DurationChange = delta.Round(time.Second).String()
		}
	}
}

// isBashTool returns true if the tool name represents a bash/shell invocation.
// It matches the generic "bash" / "Bash" tool names used by most engines and the
// per-command "bash_*" entries generated by the Codex log parser.
func isBashTool(name string) bool {
	lower := strings.ToLower(name)
	return lower == "bash" || strings.HasPrefix(lower, "bash_") //nolint:tolowerequalfold
}

// computeToolCallsDiff diffs engine-level tool calls from two LogMetrics values.
// Returns nil when both metrics have no tool call data.
func computeToolCallsDiff(m1, m2 *LogMetrics) *ToolCallsDiff {
	run1Tools := toolCallsForDiff(m1)
	run2Tools := toolCallsForDiff(m2)

	if len(run1Tools) == 0 && len(run2Tools) == 0 {
		return nil
	}

	allNames := make(map[string]struct{})
	for k := range run1Tools {
		allNames[k] = struct{}{}
	}
	for k := range run2Tools {
		allNames[k] = struct{}{}
	}

	sortedNames := sliceutil.SortedKeys(allNames)

	diff := &ToolCallsDiff{}
	var run1Total, run2Total int
	// Collect bash tools during the main iteration to avoid a second traversal in computeBashCommandsDiff.
	bashRun1 := make(map[string]ToolCallInfo)
	bashRun2 := make(map[string]ToolCallInfo)

	for _, name := range sortedNames {
		tc1, inRun1 := run1Tools[name]
		tc2, inRun2 := run2Tools[name]

		if inRun1 {
			run1Total += tc1.CallCount
			if isBashTool(name) {
				bashRun1[name] = tc1
			}
		}
		if inRun2 {
			run2Total += tc2.CallCount
			if isBashTool(name) {
				bashRun2[name] = tc2
			}
		}

		entry := appendToolCallDiff(diff, name, tc1, tc2, inRun1, inRun2)
		diff.AllTools = append(diff.AllTools, entry)
	}

	diff.BashDiff = computeBashCommandsDiff(bashRun1, bashRun2)
	diff.Summary = ToolCallsDiffSummary{
		NewToolCount:     len(diff.NewTools),
		RemovedToolCount: len(diff.RemovedTools),
		ChangedToolCount: len(diff.ChangedTools),
		Run1TotalCalls:   run1Total,
		Run2TotalCalls:   run2Total,
	}

	auditDiffLog.Printf("Tool calls diff: new=%d, removed=%d, changed=%d, run1_total=%d, run2_total=%d",
		len(diff.NewTools), len(diff.RemovedTools), len(diff.ChangedTools), run1Total, run2Total)
	return diff
}

func toolCallsForDiff(metrics *LogMetrics) map[string]ToolCallInfo {
	tools := make(map[string]ToolCallInfo)
	if metrics != nil {
		for _, call := range metrics.ToolCalls {
			if existing, ok := tools[call.Name]; ok {
				existing.CallCount += call.CallCount
				existing.MaxInputSize = max(existing.MaxInputSize, call.MaxInputSize)
				existing.MaxOutputSize = max(existing.MaxOutputSize, call.MaxOutputSize)
				existing.MaxDuration = max(existing.MaxDuration, call.MaxDuration)
				tools[call.Name] = existing
			} else {
				tools[call.Name] = call
			}
		}
	}
	return tools
}

func appendToolCallDiff(diff *ToolCallsDiff, name string, tc1, tc2 ToolCallInfo, inRun1, inRun2 bool) ToolCallDiffEntry {
	entry := ToolCallDiffEntry{
		Name: name, Status: "unchanged",
		Run1CallCount: tc1.CallCount, Run2CallCount: tc2.CallCount,
		Run1MaxInputSize: tc1.MaxInputSize, Run2MaxInputSize: tc2.MaxInputSize,
		Run1MaxOutputSize: tc1.MaxOutputSize, Run2MaxOutputSize: tc2.MaxOutputSize,
	}
	switch {
	case !inRun1 && inRun2:
		entry.Status = "new"
		diff.NewTools = append(diff.NewTools, entry)
	case inRun1 && !inRun2:
		entry.Status = "removed"
		diff.RemovedTools = append(diff.RemovedTools, entry)
	case tc1.CallCount != tc2.CallCount:
		entry.Status = "changed"
		entry.CallCountChange = formatCountChange(tc1.CallCount, tc2.CallCount)
		diff.ChangedTools = append(diff.ChangedTools, entry)
	}
	return entry
}

// computeBashCommandsDiff builds bash-specific analysis from pre-filtered bash tool call maps.
// The maps should contain only bash-related entries (generic "bash"/"Bash" and per-command "bash_*").
// Returns nil when no bash tool calls are present in either map.
func computeBashCommandsDiff(run1Tools, run2Tools map[string]ToolCallInfo) *BashCommandsDiff {
	allNames := make(map[string]struct{})
	for k := range run1Tools {
		allNames[k] = struct{}{}
	}
	for k := range run2Tools {
		allNames[k] = struct{}{}
	}

	if len(allNames) == 0 {
		return nil
	}

	sortedNames := sliceutil.SortedKeys(allNames)

	bashDiff := &BashCommandsDiff{}
	for _, name := range sortedNames {
		tc1 := run1Tools[name]
		tc2 := run2Tools[name]
		bashDiff.Run1TotalCalls += tc1.CallCount
		bashDiff.Run2TotalCalls += tc2.CallCount

		var status string
		switch {
		case tc1.CallCount == 0 && tc2.CallCount > 0:
			status = "new"
		case tc1.CallCount > 0 && tc2.CallCount == 0:
			status = "removed"
		case tc1.CallCount != tc2.CallCount:
			status = "changed"
		default:
			status = "unchanged"
		}

		cmd := ToolCallDiffEntry{
			Name:              name,
			Status:            status,
			Run1CallCount:     tc1.CallCount,
			Run2CallCount:     tc2.CallCount,
			Run1MaxInputSize:  tc1.MaxInputSize,
			Run2MaxInputSize:  tc2.MaxInputSize,
			Run1MaxOutputSize: tc1.MaxOutputSize,
			Run2MaxOutputSize: tc2.MaxOutputSize,
		}
		if tc1.CallCount != tc2.CallCount {
			cmd.CallCountChange = formatCountChange(tc1.CallCount, tc2.CallCount)
		}
		bashDiff.Commands = append(bashDiff.Commands, cmd)
	}

	if bashDiff.Run1TotalCalls > 0 || bashDiff.Run2TotalCalls > 0 {
		bashDiff.TotalCallsChange = formatCountChange(bashDiff.Run1TotalCalls, bashDiff.Run2TotalCalls)
	}

	return bashDiff
}

// computeGitHubRateLimitDiff computes the diff of GitHub API quota consumption between two
// runs using the GitHubRateLimitUsage data from RunSummary.GitHubRateLimitUsage.
// Returns nil when both summaries are nil.
func computeGitHubRateLimitDiff(rl1, rl2 *GitHubRateLimitUsage) *GitHubRateLimitDiff {
	if rl1 == nil && rl2 == nil {
		return nil
	}

	var run1Calls, run2Calls int
	var run1CoreConsumed, run2CoreConsumed int
	var run1CoreRemaining, run2CoreRemaining int
	var run1CoreLimit, run2CoreLimit int

	if rl1 != nil {
		run1Calls = rl1.TotalRequestsMade
		run1CoreConsumed = rl1.CoreConsumed
		run1CoreRemaining = rl1.CoreRemaining
		run1CoreLimit = rl1.CoreLimit
	}
	if rl2 != nil {
		run2Calls = rl2.TotalRequestsMade
		run2CoreConsumed = rl2.CoreConsumed
		run2CoreRemaining = rl2.CoreRemaining
		run2CoreLimit = rl2.CoreLimit
	}

	diff := &GitHubRateLimitDiff{
		Run1TotalAPICalls: run1Calls,
		Run2TotalAPICalls: run2Calls,
		Run1CoreConsumed:  run1CoreConsumed,
		Run2CoreConsumed:  run2CoreConsumed,
		Run1CoreRemaining: run1CoreRemaining,
		Run2CoreRemaining: run2CoreRemaining,
		Run1CoreLimit:     run1CoreLimit,
		Run2CoreLimit:     run2CoreLimit,
	}

	if run1Calls > 0 || run2Calls > 0 {
		diff.APICallsChange = formatVolumeChange(run1Calls, run2Calls)
	}
	if run1CoreConsumed > 0 || run2CoreConsumed > 0 {
		diff.CoreConsumedChange = formatVolumeChange(run1CoreConsumed, run2CoreConsumed)
	}

	return diff
}

// computeTokenUsageDiff computes a detailed diff of token usage between two runs using
// the firewall proxy token-usage.jsonl data (TokenUsageSummary). Returns nil when both
// summaries are nil.
func computeTokenUsageDiff(tu1, tu2 *TokenUsageSummary) *TokenUsageDiff {
	if tu1 == nil && tu2 == nil {
		return nil
	}

	if tu1 == nil {
		tu1 = &TokenUsageSummary{}
	}
	if tu2 == nil {
		tu2 = &TokenUsageSummary{}
	}

	diff := &TokenUsageDiff{
		Run1InputTokens:      tu1.TotalInputTokens,
		Run2InputTokens:      tu2.TotalInputTokens,
		Run1OutputTokens:     tu1.TotalOutputTokens,
		Run2OutputTokens:     tu2.TotalOutputTokens,
		Run1CacheReadTokens:  tu1.TotalCacheReadTokens,
		Run2CacheReadTokens:  tu2.TotalCacheReadTokens,
		Run1CacheWriteTokens: tu1.TotalCacheWriteTokens,
		Run2CacheWriteTokens: tu2.TotalCacheWriteTokens,
		Run1AIC:              tu1.TotalAIC,
		Run2AIC:              tu2.TotalAIC,
		Run1TotalRequests:    tu1.TotalRequests,
		Run2TotalRequests:    tu2.TotalRequests,
		Run1CacheEfficiency:  tu1.CacheEfficiency,
		Run2CacheEfficiency:  tu2.CacheEfficiency,
	}

	if tu1.TotalInputTokens > 0 || tu2.TotalInputTokens > 0 {
		diff.InputTokensChange = formatVolumeChange(tu1.TotalInputTokens, tu2.TotalInputTokens)
	}
	if tu1.TotalOutputTokens > 0 || tu2.TotalOutputTokens > 0 {
		diff.OutputTokensChange = formatVolumeChange(tu1.TotalOutputTokens, tu2.TotalOutputTokens)
	}
	if tu1.TotalCacheReadTokens > 0 || tu2.TotalCacheReadTokens > 0 {
		diff.CacheReadTokensChange = formatVolumeChange(tu1.TotalCacheReadTokens, tu2.TotalCacheReadTokens)
	}
	if tu1.TotalCacheWriteTokens > 0 || tu2.TotalCacheWriteTokens > 0 {
		diff.CacheWriteTokensChange = formatVolumeChange(tu1.TotalCacheWriteTokens, tu2.TotalCacheWriteTokens)
	}
	if tu1.TotalAIC > 0 || tu2.TotalAIC > 0 {
		diff.AICChange = formatFloatDelta(tu1.TotalAIC, tu2.TotalAIC)
	}
	if tu1.TotalRequests > 0 || tu2.TotalRequests > 0 {
		diff.RequestsDelta = formatCountChange(tu1.TotalRequests, tu2.TotalRequests)
	}
	if tu1.CacheEfficiency > 0 || tu2.CacheEfficiency > 0 {
		diff.CacheEfficiencyChange = formatPercentagePointChange(tu1.CacheEfficiency, tu2.CacheEfficiency)
	}

	return diff
}

// loadRunSummaryForDiff loads or builds a RunSummary for a given run for use in diffing.
// It first tries to load from a cached RunSummary (which includes MCP tool usage and run
// metrics); otherwise it downloads artifacts and analyzes firewall logs, returning a partial
// summary with only FirewallAnalysis populated.
// artifactFilter restricts which artifacts are downloaded; nil means download all.
func loadRunSummaryForDiff(ctx context.Context, runID int64, outputDir string, owner, repo, hostname string, verbose bool, artifactFilter []string) (*RunSummary, error) {
	auditDiffLog.Printf("Loading run summary for diff: run_id=%d, owner=%q, repo=%q, artifact_filter=%v", runID, owner, repo, artifactFilter)
	runOutputDir := filepath.Join(outputDir, fmt.Sprintf("run-%d", runID))
	if absDir, err := filepath.Abs(runOutputDir); err == nil {
		runOutputDir = absDir
	}

	// Try cached summary first (full data including MCP tool usage, token usage, etc.)
	if summary, ok := loadRunSummary(runOutputDir, verbose); ok {
		auditDiffLog.Printf("Using cached run summary for run %d", runID)
		return summary, nil
	}

	// Download artifacts if needed
	if err := downloadRunArtifacts(ctx, downloadArtifactsOptions{runID: runID, outputDir: runOutputDir, verbose: verbose, owner: owner, repo: repo, hostname: hostname, artifactFilter: artifactFilter}); err != nil {
		if !errors.Is(err, ErrNoArtifacts) {
			auditDiffLog.Printf("Failed to download artifacts for run %d: %v", runID, err)
			return nil, fmt.Errorf("could not download artifacts for run %d; ensure the run has downloadable artifacts and repository access is available, then retry: %w", runID, err)
		}
		auditDiffLog.Printf("No artifacts found for run %d, proceeding with partial summary", runID)
	}

	// Analyze firewall logs only when the agent artifact was included in the filter.
	// Firewall audit logs are now included in the unified agent artifact.
	// Skip silently when the artifact was intentionally excluded to avoid spurious warnings.
	var analysis *FirewallAnalysis
	if artifactMatchesFilter(constants.AgentArtifactName.String(), artifactFilter) {
		var err error
		analysis, err = analyzeFirewallLogs(runOutputDir, verbose)
		if err != nil {
			return nil, fmt.Errorf("could not analyze firewall logs for run %d; ensure the agent artifact includes firewall logs and the files are readable, then retry: %w", runID, err)
		}
	}

	// Analyze GitHub API rate limit consumption
	rateLimitUsage, err := analyzeGitHubRateLimits(runOutputDir, verbose)
	if err != nil {
		auditDiffLog.Printf("Failed to analyze GitHub rate limits for run %d: %v", runID, err)
		// Non-fatal: proceed without rate limit data
	}

	return &RunSummary{
		RunID:                runID,
		FirewallAnalysis:     analysis,
		GitHubRateLimitUsage: rateLimitUsage,
	}, nil
}
