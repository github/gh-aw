//go:build !integration

package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cisaClauseStatuses(r CISAReport) map[string]CISAEvidenceStatus {
	out := make(map[string]CISAEvidenceStatus, len(r.Clauses))
	for _, c := range r.Clauses {
		out[c.ID] = c.Status
	}
	return out
}

func TestBuildCISAReportStatuses(t *testing.T) {
	tests := []struct {
		name string
		data AuditData
		opts CISAOptions
		want map[string]CISAEvidenceStatus
	}{
		{
			name: "empty run is unknown everywhere",
			data: AuditData{},
			want: map[string]CISAEvidenceStatus{"1a": CISAUnknown, "1b": CISAUnknown, "1c": CISAUnknown, "1d": CISAUnknown, "1e": CISAUnknown, "1f": CISAUnknown, "2": CISAUnknown, "3": CISAUnknown, "4": CISAUnknown},
		},
		{
			name: "jobs without detection are not observed",
			data: AuditData{Jobs: []JobData{{Name: "agent", Conclusion: "success"}, {Name: "detection", Conclusion: "skipped"}}},
			want: map[string]CISAEvidenceStatus{"1f": CISANotObserved, "4": CISAUnknown},
		},
		{
			name: "context-only signals do not count as observed",
			data: AuditData{
				Jobs:                    []JobData{{Name: "detection", Conclusion: "success"}},
				FirewallAnalysis:        &FirewallAnalysis{AnalysisBase: AnalysisBase{TotalRequests: 3, BlockedRequests: 3, BlockedDomains: []string{"a.example", "b.example", "c.example"}}},
				MCPToolUsage:            &MCPToolUsageData{Servers: []MCPServerStats{{MCPServerStatsBase: MCPServerStatsBase{ServerName: "github"}}}},
				RedactedDomainsAnalysis: &RedactedDomainsAnalysis{TotalDomains: 2},
				DownloadedFiles:         []FileInfo{{Path: "agent-stdio.log"}},
			},
			opts: CISAOptions{HeadSHA: "abc123"},
			want: map[string]CISAEvidenceStatus{"1a": CISAUnknown, "1b": CISAUnknown, "1d": CISAUnknown, "1e": CISAUnknown, "1f": CISAUnknown, "3": CISAUnknown, "4": CISAUnknown},
		},
		{
			name: "failed detection without a verdict is not a scan",
			data: AuditData{Jobs: []JobData{{Name: "detection", Conclusion: "failure"}}},
			want: map[string]CISAEvidenceStatus{"1f": CISAUnknown, "4": CISAUnknown},
		},
		{
			name: "detection deferred before scanning is not a scan",
			data: AuditData{Jobs: []JobData{{Name: "detection", Conclusion: "success"}}},
			opts: CISAOptions{Evidence: CISARunEvidence{DetectionVerdict: true, DetectionNotStarted: true}},
			want: map[string]CISAEvidenceStatus{"1f": CISAUnknown},
		},
		{
			name: "completed scan that found threats is observed",
			data: AuditData{Jobs: []JobData{{Name: "detection", Conclusion: "failure"}}},
			opts: CISAOptions{Evidence: CISARunEvidence{DetectionVerdict: true, DetectionThreats: []string{"secret leak"}}},
			want: map[string]CISAEvidenceStatus{"1f": CISAObserved, "4": CISAUnknown},
		},
		{
			name: "code scanning without a confirmed upload is context only",
			data: AuditData{
				Jobs:         []JobData{{Name: "upload_code_scanning_sarif", Conclusion: "failure"}},
				CreatedItems: []CreatedItemReport{{Type: "create_code_scanning_alert"}},
			},
			want: map[string]CISAEvidenceStatus{"4": CISAUnknown},
		},
		{
			name: "uploaded code scanning SARIF is vulnerability evidence",
			data: AuditData{
				Jobs:         []JobData{{Name: "upload_code_scanning_sarif", Conclusion: "success"}},
				CreatedItems: []CreatedItemReport{{Type: "create_code_scanning_alert", URL: "https://example.com/alert"}},
			},
			want: map[string]CISAEvidenceStatus{"4": CISAObserved},
		},
		{
			name: "firewall log and gateway tool calls are observed",
			data: AuditData{
				MCPToolUsage: &MCPToolUsageData{Servers: []MCPServerStats{{MCPServerStatsBase: MCPServerStatsBase{ServerName: "github", ToolCallCount: 2}}}},
			},
			opts: CISAOptions{HeadSHA: "abc123", Evidence: CISARunEvidence{
				FirewallLog:      &FirewallAnalysis{AnalysisBase: AnalysisBase{TotalRequests: 10, BlockedRequests: 2, AllowedDomains: []string{"api.github.com"}}},
				DetectionVerdict: true,
			}},
			want: map[string]CISAEvidenceStatus{"1a": CISAObserved, "1b": CISAObserved, "1c": CISAUnknown, "1d": CISAUnknown, "1e": CISAUnknown, "1f": CISAObserved, "2": CISAUnknown, "3": CISAUnknown, "4": CISAUnknown},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cisaClauseStatuses(buildCISAReport(tt.data, tt.opts))
			for id, status := range tt.want {
				assert.Equal(t, status, got[id], "clause %s", id)
			}
		})
	}
}

func TestBuildCISAReportWorkflowReferences(t *testing.T) {
	data := AuditData{Overview: OverviewData{AwContext: &AwContext{WorkflowID: "owner/repo/.github/workflows/parent.lock.yml@refs/heads/main"}}}
	report := buildCISAReport(data, CISAOptions{Evidence: CISARunEvidence{WorkflowPath: ".github/workflows/worker.lock.yml"}})
	assert.Equal(t, ".github/workflows/worker.lock.yml", report.WorkflowRef, "workflow file should come from the audited run")
	assert.Equal(t, "owner/repo/.github/workflows/parent.lock.yml@refs/heads/main", report.CallerRef, "aw context should be labelled as the caller")
	md := renderCISAMarkdown(report)
	assert.Contains(t, md, "| Workflow file |")
	assert.Contains(t, md, "| Caller workflow reference |")
}

func TestBuildCISAReportDefaults(t *testing.T) {
	report := buildCISAReport(AuditData{}, CISAOptions{Repository: "owner/repo", HeadSHA: "deadbeef"})
	assert.Equal(t, "owner/repo", report.Product)
	assert.Equal(t, "deadbeef", report.ProductVersion)
	assert.Len(t, report.Clauses, 9)
	assert.NotEmpty(t, report.Limitations, "missing job data should be reported as a limitation")

	report = buildCISAReport(AuditData{}, CISAOptions{Repository: "owner/repo", Product: "Widget", ProductVersion: "1.2.0"})
	assert.Equal(t, "Widget", report.Product)
	assert.Equal(t, "1.2.0", report.ProductVersion)
}

func TestRenderCISAMarkdown(t *testing.T) {
	generated := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	data := AuditData{
		Overview: OverviewData{RunID: 42, URL: "https://github.com/owner/repo/actions/runs/42", WorkflowName: "Triage | bot"},
		Jobs:     []JobData{{Name: "detection", Conclusion: "success"}},
	}
	md := renderCISAMarkdown(buildCISAReport(data, CISAOptions{Repository: "owner/repo", HeadSHA: "abc", Producer: "Example Corp", GeneratedAt: generated}))

	assert.Equal(t, md, renderCISAMarkdown(buildCISAReport(data, CISAOptions{Repository: "owner/repo", HeadSHA: "abc", Producer: "Example Corp", GeneratedAt: generated})), "output should be deterministic")
	for _, want := range []string{
		"**evidence only**",
		"is **not** an attestation",
		cisaFormURL,
		"## Section I: Type of attestation",
		"## Section II: Software producer information",
		"## Section III: Practice evidence",
		"Example Corp",
		"[42](https://github.com/owner/repo/actions/runs/42)",
		"2026-01-02T03:04:05Z",
		"| 1c |",
		"`observed`",
		"Triage &#124; bot",
		"Address, website:** _TBD_",
	} {
		assert.Contains(t, md, want)
	}
	for _, forbidden := range []string{"`met`", "| met |", "I attest", "hereby"} {
		assert.NotContains(t, md, forbidden)
	}
}

func TestValidateAuditCISA(t *testing.T) {
	cisa := &CISAOptions{}
	require.NoError(t, validateAuditCISA(auditCommandOptions{}, 3), "no --cisa should not validate")
	require.NoError(t, validateAuditCISA(auditCommandOptions{cisa: cisa}, 1))
	for name, tc := range map[string]struct {
		opts auditCommandOptions
		runs int
		msg  string
	}{
		"multiple runs": {auditCommandOptions{cisa: cisa}, 2, "single run"},
		"group":         {auditCommandOptions{cisa: cisa, group: true}, 1, "--group"},
		"json":          {auditCommandOptions{cisa: cisa, jsonOutput: true}, 1, "--json"},
		"models":        {auditCommandOptions{cisa: cisa, models: true}, 1, "--models"},
	} {
		t.Run(name, func(t *testing.T) {
			err := validateAuditCISA(tc.opts, tc.runs)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.msg)
		})
	}
}

func TestAuditCISAFlagsRequireCISA(t *testing.T) {
	cmd := NewAuditCommand()
	require.NoError(t, cmd.Flags().Set("producer", "Example Corp"))
	_, err := getAuditCommandOptions(cmd)
	require.ErrorContains(t, err, "require --cisa")

	require.NoError(t, cmd.Flags().Set("cisa", "true"))
	opts, err := getAuditCommandOptions(cmd)
	require.NoError(t, err)
	require.NotNil(t, opts.cisa)
	assert.Equal(t, "Example Corp", opts.cisa.Producer)
}
