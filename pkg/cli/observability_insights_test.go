//go:build !integration

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildAuditObservabilityInsights(t *testing.T) {
	t.Parallel()
	processedRun := ProcessedRun{
		Run: WorkflowRun{
			Turns:          11,
			SafeItemsCount: 2,
		},
		MissingTools: []MissingToolReport{{Tool: "terraform"}},
		MCPFailures:  []MCPFailureReport{{ServerName: "github"}},
		MissingData:  []MissingDataReport{{DataType: "issue_body"}},
		FirewallAnalysis: &FirewallAnalysis{
			AnalysisBase: AnalysisBase{
				TotalRequests:   20,
				BlockedRequests: 8,
				AllowedRequests: 12,
			},
		},
		RedactedDomainsAnalysis: &RedactedDomainsAnalysis{TotalDomains: 3},
	}

	metrics := MetricsData{Turns: 11}
	toolUsage := []ToolUsageInfo{
		{Name: "bash", CallCount: 4},
		{Name: "github_issue_read", CallCount: 2},
		{Name: "grep", CallCount: 1},
		{Name: "sed", CallCount: 1},
	}
	createdItems := []CreatedItemReport{{Type: "create_issue"}}

	insights := buildAuditObservabilityInsights(processedRun, metrics, toolUsage, createdItems)
	require.Len(t, insights, 5, "expected five audit insights from the supplied signals")

	titles := make([]string, 0, len(insights))
	for _, insight := range insights {
		titles = append(titles, insight.Title)
	}

	assert.Contains(t, titles, "Adaptive execution path")
	assert.Contains(t, titles, "Write path executed")
	assert.Contains(t, titles, "Capability friction detected")
	assert.Contains(t, titles, "Network friction detected")
	assert.Contains(t, titles, "Sensitive destinations were redacted")
}

func TestBuildLogsObservabilityInsights(t *testing.T) {
	t.Parallel()
	processedRuns := []ProcessedRun{
		{
			Run:              WorkflowRun{WorkflowName: "triage", Conclusion: "failure", Turns: 3, SafeItemsCount: 0},
			MissingTools:     []MissingToolReport{{Tool: "terraform"}},
			FirewallAnalysis: &FirewallAnalysis{AnalysisBase: AnalysisBase{TotalRequests: 10, BlockedRequests: 1}},
		},
		{
			Run:              WorkflowRun{WorkflowName: "triage", Conclusion: "failure", Turns: 9, SafeItemsCount: 1},
			MCPFailures:      []MCPFailureReport{{ServerName: "github"}},
			FirewallAnalysis: &FirewallAnalysis{AnalysisBase: AnalysisBase{TotalRequests: 10, BlockedRequests: 7}},
		},
		{
			Run: WorkflowRun{WorkflowName: "docs", Conclusion: "success", Turns: 2, SafeItemsCount: 1},
		},
	}

	toolUsage := []ToolUsageSummary{
		{ToolUsageStatsBase: ToolUsageStatsBase{ToolName: "bash", CallCount: 14}},
		{ToolUsageStatsBase: ToolUsageStatsBase{ToolName: "github_issue_read", CallCount: 6}},
	}

	insights := buildLogsObservabilityInsights(processedRuns, toolUsage)
	require.NotEmpty(t, insights, "expected aggregated logs insights")

	var combined []string
	for _, insight := range insights {
		combined = append(combined, insight.Title+" "+insight.Summary)
	}
	text := strings.Join(combined, "\n")

	assert.Contains(t, text, "Failure hotspot identified")
	assert.Contains(t, text, "Execution drift observed")
	assert.Contains(t, text, "Capability hotspot identified")
	assert.Contains(t, text, "Network friction hotspot identified")
	assert.Contains(t, text, "Actuation mix summarized")
	assert.Contains(t, text, "Tool concentration observed")
}

func TestBuildAuditObservabilityInsightsSuppressesHighSeverityAtFirewallCap(t *testing.T) {
	t.Parallel()
	// blocked == firewallBlockedRequestCap: the absolute-count trigger (>=10) should
	// not elevate to "high" because the proxy may have truncated the real count.
	processedRun := ProcessedRun{
		Run: WorkflowRun{Turns: 3},
		FirewallAnalysis: &FirewallAnalysis{
			AnalysisBase: AnalysisBase{
				TotalRequests:   200,
				BlockedRequests: firewallBlockedRequestCap, // 50 — at cap
				AllowedRequests: 150,
			},
		},
	}

	insights := buildAuditObservabilityInsights(processedRun, MetricsData{Turns: 3}, nil, nil)

	var networkInsight *ObservabilityInsight
	for i := range insights {
		if insights[i].Category == "network" {
			networkInsight = &insights[i]
			break
		}
	}
	require.NotNil(t, networkInsight, "a network insight should be emitted")
	assert.Equal(t, "medium", networkInsight.Severity, "severity should stay medium when blocked count is at proxy cap (<=50% block rate)")
}

func TestBuildAuditObservabilityInsightsHighSeverityWhenHighBlockRate(t *testing.T) {
	t.Parallel()
	// Even at cap, a >=50% block rate should still produce high severity.
	processedRun := ProcessedRun{
		Run: WorkflowRun{Turns: 3},
		FirewallAnalysis: &FirewallAnalysis{
			AnalysisBase: AnalysisBase{
				TotalRequests:   60,
				BlockedRequests: firewallBlockedRequestCap, // 50 out of 60 → 83% block rate
				AllowedRequests: 10,
			},
		},
	}

	insights := buildAuditObservabilityInsights(processedRun, MetricsData{Turns: 3}, nil, nil)

	var networkInsight *ObservabilityInsight
	for i := range insights {
		if insights[i].Category == "network" {
			networkInsight = &insights[i]
			break
		}
	}
	require.NotNil(t, networkInsight, "a network insight should be emitted")
	assert.Equal(t, "high", networkInsight.Severity, "severity should be high when block rate >= 50%% even at cap")
}

func TestBuildLogsObservabilityInsightsSuppressesHighSeverityAtFirewallCap(t *testing.T) {
	t.Parallel()
	// A workflow with blocked == firewallBlockedRequestCap and a low block rate
	// should produce a "medium" network hotspot, not "high".
	processedRuns := []ProcessedRun{
		{
			Run: WorkflowRun{WorkflowName: "w1", Conclusion: "success", Turns: 5},
			FirewallAnalysis: &FirewallAnalysis{
				AnalysisBase: AnalysisBase{
					TotalRequests:   500,
					BlockedRequests: firewallBlockedRequestCap, // 50/500 = 10% → low rate but >=10
					AllowedRequests: 450,
				},
			},
		},
	}

	insights := buildLogsObservabilityInsights(processedRuns, nil)

	var networkInsight *ObservabilityInsight
	for i := range insights {
		if insights[i].Category == "network" {
			networkInsight = &insights[i]
			break
		}
	}
	require.NotNil(t, networkInsight, "a network insight should be emitted")
	assert.Equal(t, "medium", networkInsight.Severity, "severity should stay medium when blocked count is at proxy cap with low block rate")
}

func TestBuildAuditDataIncludesObservabilityInsights(t *testing.T) {
	t.Parallel()
	processedRun := ProcessedRun{
		Run: WorkflowRun{
			DatabaseID:     42,
			WorkflowName:   "insight-test",
			Status:         "completed",
			Conclusion:     "success",
			Duration:       2 * time.Minute,
			Turns:          7,
			SafeItemsCount: 1,
		},
	}

	metrics := LogMetrics{
		Turns: 7,
		ToolCalls: []ToolCallInfo{
			{Name: "bash", CallCount: 3},
			{Name: "github_issue_read", CallCount: 2},
			{Name: "grep", CallCount: 1},
			{Name: "sed", CallCount: 1},
		},
	}

	auditData := buildAuditData(context.Background(), processedRun, metrics, nil)
	require.NotEmpty(t, auditData.ObservabilityInsights, "audit data should expose observability insights")
	assert.Equal(t, "execution", auditData.ObservabilityInsights[0].Category)
}

func TestRenderObservabilityInsightsUsesConsoleFormatting(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer

	renderObservabilityInsightsTo(&output, []ObservabilityInsight{
		{
			Category: "tooling",
			Severity: "high",
			Title:    "Capability friction detected",
			Summary:  "The run hit capability gaps.",
			Evidence: "missing_tools=1",
		},
	})

	text := output.String()
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	require.GreaterOrEqual(t, len(lines), 4)
	assert.Equal(t, console.FormatSectionHeaderStderr("[high] Capability friction detected [tooling]"), lines[0])
	assert.Equal(t, console.FormatListItemStderr("The run hit capability gaps."), lines[1])
	assert.Equal(t, console.FormatListItemStderr("Evidence: missing_tools=1"), lines[2])
	assert.Empty(t, lines[3])
}
