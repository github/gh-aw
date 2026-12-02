package cli

// cisa_report.go: maps single-run audit data to evidence for the CISA Secure
// Software Development Attestation Form. The report is evidence-only: it never
// marks a practice as met and never constitutes an attestation.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var cisaReportLog = logger.New("cli:cisa_report")

const (
	cisaFormVersion = "Secure Software Development Attestation Form v1.0 (OMB 1670-0052, March 2024)"
	cisaFormURL     = "https://www.cisa.gov/secure-software-attestation-form"
	cisaReportFile  = "cisa.md"
)

// CISAEvidenceStatus describes what a single workflow run shows for a clause.
type CISAEvidenceStatus string

const (
	// CISAObserved means the run contains supporting evidence for the clause.
	CISAObserved CISAEvidenceStatus = "observed"
	// CISANotObserved means relevant run data was collected but contained no supporting signal.
	CISANotObserved CISAEvidenceStatus = "not-observed"
	// CISAUnknown means the run cannot show evidence for the clause.
	CISAUnknown CISAEvidenceStatus = "unknown"
)

// CISAOptions holds user-supplied Section I/II fields and report context.
type CISAOptions struct {
	Producer       string
	Product        string
	ProductVersion string
	Contact        string
	Repository     string
	HeadSHA        string
	GeneratedAt    time.Time
}

// CISAClause is one Section III clause with its SSDF crosswalk and run evidence.
type CISAClause struct {
	ID       string
	Title    string
	SSDF     []string
	Status   CISAEvidenceStatus
	Evidence []string
	Notes    []string
}

// CISAReport is the evidence report rendered as Markdown.
type CISAReport struct {
	FormVersion    string
	Producer       string
	Product        string
	ProductVersion string
	Contact        string
	RunID          int64
	RunURL         string
	Workflow       string
	WorkflowRef    string
	Event          string
	Branch         string
	HeadSHA        string
	Conclusion     string
	RunCreatedAt   time.Time
	GeneratedAt    time.Time
	GhAwVersion    string
	Clauses        []CISAClause
	Limitations    []string
}

// buildCISAReport is deterministic for a given audit payload and options.
func buildCISAReport(data AuditData, opts CISAOptions) CISAReport {
	cisaReportLog.Printf("Building CISA evidence report: run_id=%d", data.Overview.RunID)
	repo := opts.Repository
	workflowRef := ""
	if ctx := data.Overview.AwContext; ctx != nil {
		if repo == "" {
			repo = ctx.Repo
		}
		workflowRef = ctx.WorkflowID
	}
	report := CISAReport{
		FormVersion:    cisaFormVersion,
		Producer:       opts.Producer,
		Product:        firstNonEmpty(opts.Product, repo),
		ProductVersion: firstNonEmpty(opts.ProductVersion, opts.HeadSHA),
		Contact:        opts.Contact,
		RunID:          data.Overview.RunID,
		RunURL:         data.Overview.URL,
		Workflow:       data.Overview.WorkflowName,
		WorkflowRef:    workflowRef,
		Event:          data.Overview.Event,
		Branch:         data.Overview.Branch,
		HeadSHA:        opts.HeadSHA,
		Conclusion:     data.Overview.Conclusion,
		RunCreatedAt:   data.Overview.CreatedAt,
		GeneratedAt:    opts.GeneratedAt,
		GhAwVersion:    GetVersion(),
	}
	report.Clauses = []CISAClause{
		cisaClause1a(data),
		cisaClause1b(data),
		{
			ID: "1c", Title: "Multi-factor authentication and conditional access across environments",
			SSDF: []string{"PO.5.1", "PO.5.2"}, Status: CISAUnknown,
			Notes: []string{"Organization and enterprise identity settings are not observable from a workflow run."},
		},
		cisaClause1d(data),
		cisaClause1e(data),
		cisaClause1f(data),
		{
			ID: "2", Title: "Trusted source code supply chain (automated tools for internal code and third-party components)",
			SSDF:   []string{"PO.1.1", "PO.3.1", "PO.3.2", "PO.5.1", "PO.5.2", "PS.1.1", "PS.2.1", "PS.3.1", "PW.4.1", "PW.4.4", "PW.7.1", "PW.8.1", "RV.1.1"},
			Status: CISAUnknown,
			Notes: []string{
				"Dependency and supply-chain tooling is outside the audited run.",
				"Supplement with Dependabot, dependency review, or an SBOM (for example `gh aw compile --syft` for referenced container images).",
			},
		},
		cisaClause3(data, report),
		cisaClause4(data),
	}
	report.Limitations = cisaLimitations(data)
	return report
}

func cisaClause1a(data AuditData) CISAClause {
	c := CISAClause{ID: "1a", Title: "Separating and protecting each development and build environment", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if fw := data.FirewallAnalysis; fw != nil && fw.TotalRequests > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Agent network egress was mediated by the firewall: %d requests, %d allowed, %d blocked.", fw.TotalRequests, fw.AllowedRequests, fw.BlockedRequests))
	}
	if p := data.PolicyAnalysis; p != nil && p.PolicySummary != "" {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, "Network policy: "+p.PolicySummary)
	}
	if len(c.Evidence) == 0 {
		c.Notes = append(c.Notes, "No firewall or network policy logs were found for this run.")
	}
	return c
}

func cisaClause1b(data AuditData) CISAClause {
	c := CISAClause{ID: "1b", Title: "Logging, monitoring, and auditing trust relationships for authorization and access", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if len(data.DownloadedFiles) > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Run logs and artifacts retained and audited: %d files.", len(data.DownloadedFiles)))
	}
	if m := data.MCPToolUsage; m != nil && len(m.Servers) > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("MCP gateway recorded tool calls for %d servers.", len(m.Servers)))
	}
	c.Notes = append(c.Notes, "Trust relationships outside this run (repository, organization, cloud) require separate evidence.")
	return c
}

func cisaClause1d(data AuditData) CISAClause {
	c := CISAClause{ID: "1d", Title: "Documenting and minimizing software products that create undue risk", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if fw := data.FirewallAnalysis; fw != nil && len(fw.AllowedDomains) > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Network access was limited to %d documented domains.", len(fw.AllowedDomains)))
	}
	if m := data.MCPToolUsage; m != nil && len(m.Servers) > 0 {
		names := make([]string, 0, len(m.Servers))
		for _, s := range m.Servers {
			names = append(names, s.ServerName)
		}
		slices.Sort(names)
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, "MCP servers used: "+strings.Join(names, ", ")+".")
	}
	return c
}

func cisaClause1e(data AuditData) CISAClause {
	c := CISAClause{ID: "1e", Title: "Encrypting sensitive data, such as credentials", SSDF: []string{"PO.5.2"}, Status: CISAUnknown}
	if r := data.RedactedDomainsAnalysis; r != nil {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Output sanitization ran and redacted %d domains.", r.TotalDomains))
	}
	c.Notes = append(c.Notes, "Secrets encryption at rest is provided by GitHub Actions and is not observable from run data.")
	return c
}

func cisaClause1f(data AuditData) CISAClause {
	c := CISAClause{ID: "1f", Title: "Defensive practices, continuous monitoring, and incident response", SSDF: []string{"PO.3.2", "PO.3.3", "PO.5.1", "PO.5.2"}, Status: CISAUnknown}
	if job, ok := cisaDetectionJob(data); ok {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Threat detection job ran (conclusion: %s).", firstNonEmpty(job.Conclusion, job.Status)))
	} else if len(data.Jobs) > 0 {
		c.Status = CISANotObserved
	}
	if fw := data.FirewallAnalysis; fw != nil && fw.BlockedRequests > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Firewall blocked %d requests.", fw.BlockedRequests))
	}
	c.Notes = append(c.Notes, "Incident response processes require organizational evidence.")
	return c
}

func cisaClause3(data AuditData, report CISAReport) CISAClause {
	c := CISAClause{ID: "3", Title: "Maintaining provenance for internal code and third-party components", SSDF: []string{"PO.1.3", "PO.3.2", "PO.5.1", "PO.5.2", "PS.3.1", "PS.3.2", "PW.4.1", "PW.4.4", "RV.1.1", "RV.1.2"}, Status: CISAUnknown}
	if report.HeadSHA != "" {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, "Source revision: `"+report.HeadSHA+"`.")
	}
	if report.RunURL != "" {
		c.Evidence = append(c.Evidence, "Workflow run: "+report.RunURL)
	}
	if report.WorkflowRef != "" {
		c.Evidence = append(c.Evidence, "Workflow reference: `"+report.WorkflowRef+"`.")
	}
	c.Notes = append(c.Notes, "Third-party component provenance requires an SBOM or artifact attestations.")
	return c
}

func cisaClause4(data AuditData) CISAClause {
	c := CISAClause{ID: "4", Title: "Automated vulnerability checks, remediation before release, and vulnerability disclosure", SSDF: []string{"PO.4.1", "PO.4.2", "PS.1.1", "PW.2.1", "PW.4.4", "PW.5.1", "PW.6.1", "PW.6.2", "PW.7.1", "PW.7.2", "PW.8.2", "PW.9.1", "PW.9.2", "RV.1.1", "RV.1.2", "RV.1.3", "RV.2.1", "RV.2.2", "RV.3.3"}, Status: CISAUnknown}
	if job, ok := cisaDetectionJob(data); ok {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Automated threat detection scanned agent output (conclusion: %s).", firstNonEmpty(job.Conclusion, job.Status)))
	} else if len(data.Jobs) > 0 {
		c.Status = CISANotObserved
	}
	for _, item := range data.CreatedItems {
		if strings.Contains(item.Type, "code_scanning") {
			c.Status = CISAObserved
			c.Evidence = append(c.Evidence, "Code scanning alert published: "+firstNonEmpty(item.URL, item.Type))
		}
	}
	c.Notes = append(c.Notes, "4(b) remediation policy and 4(c) vulnerability disclosure program require organizational evidence.")
	return c
}

func cisaDetectionJob(data AuditData) (JobData, bool) {
	for _, job := range data.Jobs {
		if job.Name == string(constants.DetectionJobName) && job.Conclusion != "skipped" {
			return job, true
		}
	}
	return JobData{}, false
}

func cisaLimitations(data AuditData) []string {
	var out []string
	if len(data.Jobs) == 0 {
		out = append(out, "Job data was unavailable, so job-based evidence is unknown.")
	}
	for _, m := range data.MissingData {
		out = append(out, fmt.Sprintf("Missing data reported by the agent: %s (%s).", m.DataType, m.Reason))
	}
	if n := len(data.Errors); n > 0 {
		out = append(out, fmt.Sprintf("The audit recorded %d errors; review `gh aw audit %d`.", n, data.Overview.RunID))
	}
	return out
}
