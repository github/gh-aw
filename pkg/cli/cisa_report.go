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
	Evidence       CISARunEvidence
}

// CISARunEvidence is source-specific evidence read from the run directory, so
// clauses never rely on merged, inferred, or agent-reported audit fields.
type CISARunEvidence struct {
	// FirewallLog is derived from firewall access logs only (no agent-log hints).
	FirewallLog  *FirewallAnalysis
	WorkflowPath string
	// DetectionVerdict is true when the detection job produced a valid scan verdict.
	DetectionVerdict    bool
	DetectionThreats    []string
	DetectionNotStarted bool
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
	CallerRef      string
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
	callerRef := ""
	if ctx := data.Overview.AwContext; ctx != nil {
		if repo == "" {
			repo = ctx.Repo
		}
		// AwContext describes the calling workflow, which may differ from the audited run.
		if ctx.WorkflowID != opts.Evidence.WorkflowPath {
			callerRef = ctx.WorkflowID
		}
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
		WorkflowRef:    opts.Evidence.WorkflowPath,
		CallerRef:      callerRef,
		Event:          data.Overview.Event,
		Branch:         data.Overview.Branch,
		HeadSHA:        opts.HeadSHA,
		Conclusion:     data.Overview.Conclusion,
		RunCreatedAt:   data.Overview.CreatedAt,
		GeneratedAt:    opts.GeneratedAt,
		GhAwVersion:    GetVersion(),
	}
	report.Clauses = []CISAClause{
		cisaClause1a(data, opts.Evidence),
		cisaClause1b(data, opts.Evidence),
		{
			ID: "1c", Title: "Multi-factor authentication and conditional access across environments",
			SSDF: []string{"PO.5.1", "PO.5.2"}, Status: CISAUnknown,
			Notes: []string{"Organization and enterprise identity settings are not observable from a workflow run."},
		},
		cisaClause1d(data, opts.Evidence),
		cisaClause1e(data),
		cisaClause1f(data, opts.Evidence),
		{
			ID: "2", Title: "Trusted source code supply chain (automated tools for internal code and third-party components)",
			SSDF:   []string{"PO.1.1", "PO.3.1", "PO.3.2", "PO.5.1", "PO.5.2", "PS.1.1", "PS.2.1", "PS.3.1", "PW.4.1", "PW.4.4", "PW.7.1", "PW.8.1", "RV.1.1"},
			Status: CISAUnknown,
			Notes: []string{
				"Dependency and supply-chain tooling is outside the audited run.",
				"Supplement with Dependabot, dependency review, or an SBOM (for example gh aw compile --syft for referenced container images).",
			},
		},
		cisaClause3(data, report),
		cisaClause4(data, opts.Evidence),
	}
	report.Limitations = cisaLimitations(data)
	return report
}

func cisaClause1a(data AuditData, ev CISARunEvidence) CISAClause {
	c := CISAClause{ID: "1a", Title: "Separating and protecting each development and build environment", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if fw := ev.FirewallLog; fw != nil && fw.TotalRequests > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Firewall access log shows agent network egress was mediated: %d requests, %d allowed, %d blocked.", fw.TotalRequests, fw.AllowedRequests, fw.BlockedRequests))
	}
	if p := data.PolicyAnalysis; p != nil && p.PolicySummary != "" {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, "Network policy: "+p.PolicySummary)
	}
	c.Evidence = append(c.Evidence, cisaAgentLogFirewallHints(data, ev)...)
	if c.Status == CISAUnknown {
		c.Notes = append(c.Notes, "No firewall access log or network policy was found for this run.")
	}
	return c
}

// cisaAgentLogFirewallHints labels blocked-domain suggestions that the audit merged
// from the agent's own log; they are not firewall-log evidence.
func cisaAgentLogFirewallHints(data AuditData, ev CISARunEvidence) []string {
	fw := data.FirewallAnalysis
	if fw == nil {
		return nil
	}
	logBlocked := 0
	if ev.FirewallLog != nil {
		logBlocked = len(ev.FirewallLog.BlockedDomains)
	}
	if n := len(fw.BlockedDomains) - logBlocked; n > 0 {
		return []string{fmt.Sprintf("Context: the agent log reported %d blocked-domain hints (agent-reported, not firewall-log evidence).", n)}
	}
	return nil
}

func cisaClause1b(data AuditData, ev CISARunEvidence) CISAClause {
	c := CISAClause{ID: "1b", Title: "Logging, monitoring, and auditing trust relationships for authorization and access", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if m := data.MCPToolUsage; m != nil {
		servers := 0
		for _, s := range m.Servers {
			if s.ToolCallCount > 0 {
				servers++
			}
		}
		if servers > 0 {
			c.Status = CISAObserved
			c.Evidence = append(c.Evidence, fmt.Sprintf("MCP gateway access log recorded agent tool calls to %d servers.", servers))
		}
	}
	if fw := ev.FirewallLog; fw != nil && fw.TotalRequests > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Firewall access log recorded %d agent network requests (%d allowed, %d blocked).", fw.TotalRequests, fw.AllowedRequests, fw.BlockedRequests))
	}
	if n := len(data.DownloadedFiles); n > 0 {
		c.Evidence = append(c.Evidence, fmt.Sprintf("Context: %d run logs and artifacts were downloaded for this audit (not an authorization or access log).", n))
	}
	c.Notes = append(c.Notes, "Trust relationships outside this run (repository, organization, cloud) require separate evidence.")
	return c
}

func cisaClause1d(data AuditData, ev CISARunEvidence) CISAClause {
	c := CISAClause{ID: "1d", Title: "Documenting and minimizing software products that create undue risk", SSDF: []string{"PO.5.1"}, Status: CISAUnknown}
	if fw := ev.FirewallLog; fw != nil && len(fw.AllowedDomains) > 0 {
		c.Evidence = append(c.Evidence, fmt.Sprintf("Context: the agent reached %d distinct destinations in allowed requests (observed traffic, not the configured allowlist or a software inventory).", len(fw.AllowedDomains)))
	}
	if m := data.MCPToolUsage; m != nil && len(m.Servers) > 0 {
		names := make([]string, 0, len(m.Servers))
		for _, s := range m.Servers {
			names = append(names, s.ServerName)
		}
		slices.Sort(names)
		c.Evidence = append(c.Evidence, "Context: MCP servers contacted in this run: "+strings.Join(names, ", ")+" (not a risk-minimized software inventory).")
	}
	c.Notes = append(c.Notes, "A documented inventory of software products and their risk minimization requires organizational evidence.")
	return c
}

func cisaClause1e(data AuditData) CISAClause {
	c := CISAClause{ID: "1e", Title: "Encrypting sensitive data, such as credentials", SSDF: []string{"PO.5.2"}, Status: CISAUnknown}
	if r := data.RedactedDomainsAnalysis; r != nil && r.TotalDomains > 0 {
		c.Evidence = append(c.Evidence, fmt.Sprintf("Context: URL sanitization removed links to %d untrusted domains from agent output (not encryption).", r.TotalDomains))
	}
	c.Notes = append(c.Notes, "Secrets encryption at rest is provided by GitHub Actions and is not observable from run data.")
	return c
}

// cisaDetection reports whether the detection job is present and whether it
// produced scan evidence. A job that failed, was cancelled, or deferred before
// scanning has no verdict and is not counted as a completed scan.
func cisaDetection(data AuditData, ev CISARunEvidence) (job JobData, present, scanned bool) {
	for _, j := range data.Jobs {
		if normalizeJobName(j.Name) == string(constants.DetectionJobName) && j.Conclusion != "skipped" {
			job, present = j, true
			break
		}
	}
	scanned = ev.DetectionVerdict && !ev.DetectionNotStarted
	return job, present || scanned, scanned
}

func cisaDetectionSummary(ev CISARunEvidence) string {
	if len(ev.DetectionThreats) > 0 {
		return "Threat detection completed a scan and reported: " + strings.Join(ev.DetectionThreats, ", ") + "."
	}
	return "Threat detection completed a scan and reported no threats."
}

func cisaClause1f(data AuditData, ev CISARunEvidence) CISAClause {
	c := CISAClause{ID: "1f", Title: "Defensive practices, continuous monitoring, and incident response", SSDF: []string{"PO.3.2", "PO.3.3", "PO.5.1", "PO.5.2"}, Status: CISAUnknown}
	switch job, present, scanned := cisaDetection(data, ev); {
	case scanned:
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, cisaDetectionSummary(ev))
	case present:
		c.Evidence = append(c.Evidence, fmt.Sprintf("Context: the threat detection job produced no scan verdict (conclusion: %s); not counted as evidence.", firstNonEmpty(job.Conclusion, job.Status, "unknown")))
	case len(data.Jobs) > 0:
		c.Status = CISANotObserved
	}
	if fw := ev.FirewallLog; fw != nil && fw.BlockedRequests > 0 {
		c.Status = CISAObserved
		c.Evidence = append(c.Evidence, fmt.Sprintf("Firewall access log shows %d blocked requests.", fw.BlockedRequests))
	}
	c.Evidence = append(c.Evidence, cisaAgentLogFirewallHints(data, ev)...)
	c.Notes = append(c.Notes, "Incident response processes require organizational evidence.")
	return c
}

func cisaClause3(data AuditData, report CISAReport) CISAClause {
	c := CISAClause{ID: "3", Title: "Maintaining provenance for internal code and third-party components", SSDF: []string{"PO.1.3", "PO.3.2", "PO.5.1", "PO.5.2", "PS.3.1", "PS.3.2", "PW.4.1", "PW.4.4", "RV.1.1", "RV.1.2"}, Status: CISAUnknown}
	if report.HeadSHA != "" {
		c.Evidence = append(c.Evidence, "Context: source revision "+report.HeadSHA+" (revision identity, not provenance).")
	}
	if report.RunURL != "" {
		c.Evidence = append(c.Evidence, "Workflow run: "+report.RunURL)
	}
	if report.WorkflowRef != "" {
		c.Evidence = append(c.Evidence, "Workflow file: "+report.WorkflowRef+".")
	}
	if report.CallerRef != "" {
		c.Evidence = append(c.Evidence, "Context: caller workflow reference "+report.CallerRef+" (the calling workflow, which may differ from the audited run).")
	}
	c.Notes = append(c.Notes, "Provenance for internal code and third-party components requires an SBOM or artifact attestations, which are not part of the audited run data.")
	return c
}

func cisaClause4(data AuditData, ev CISARunEvidence) CISAClause {
	c := CISAClause{ID: "4", Title: "Automated vulnerability checks, remediation before release, and vulnerability disclosure", SSDF: []string{"PO.4.1", "PO.4.2", "PS.1.1", "PW.2.1", "PW.4.4", "PW.5.1", "PW.6.1", "PW.6.2", "PW.7.1", "PW.7.2", "PW.8.2", "PW.9.1", "PW.9.2", "RV.1.1", "RV.1.2", "RV.1.3", "RV.2.1", "RV.2.2", "RV.3.3"}, Status: CISAUnknown}
	if _, _, scanned := cisaDetection(data, ev); scanned {
		c.Evidence = append(c.Evidence, "Context: "+cisaDetectionSummary(ev)+" This scans agent output for safety and is not product vulnerability scanning.")
	}
	upload := ""
	for _, job := range data.Jobs {
		if normalizeJobName(job.Name) == string(constants.UploadCodeScanningJobName) {
			upload = firstNonEmpty(job.Conclusion, job.Status)
		}
	}
	for _, item := range data.CreatedItems {
		if !strings.Contains(item.Type, "code_scanning") {
			continue
		}
		ref := firstNonEmpty(item.URL, item.Type)
		if upload == "success" {
			c.Status = CISAObserved
			c.Evidence = append(c.Evidence, "Code scanning SARIF uploaded by "+string(constants.UploadCodeScanningJobName)+": "+ref)
		} else {
			c.Evidence = append(c.Evidence, fmt.Sprintf("Context: code scanning safe output recorded (%s), but the SARIF upload was not confirmed (upload job: %s).", ref, firstNonEmpty(upload, "not found")))
		}
	}
	c.Notes = append(c.Notes, "4(b) remediation policy and 4(c) vulnerability disclosure program require organizational evidence.")
	return c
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
		out = append(out, fmt.Sprintf("The audit recorded %d errors; review gh aw audit %d.", n, data.Overview.RunID))
	}
	return out
}
