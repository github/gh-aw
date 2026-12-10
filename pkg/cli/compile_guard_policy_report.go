package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow"
)

var guardPolicyReportLog = logger.New("cli:compile_guard_policy_report")

// guardPolicyDryRunReport summarizes the effective GitHub guard-policy
// configuration for a single compiled workflow. It is produced in --strict
// mode without querying repository visibility or evaluating individual reads.
type guardPolicyDryRunReport struct {
	Workflow       string
	Lockdown       bool
	PermittedRepos string
	PublicOverride bool
	MinIntegrity   string
	BlockedUsers   []string
	TrustedUsers   []string
	ApprovalLabels []string
	PRContentNote  bool
}

// formatGuardPolicyReposScope renders a GitHubReposScope value ("all",
// "public", or an array of repository patterns) as a human-readable string
// for the dry-run report.
func formatGuardPolicyReposScope(scope workflow.GitHubReposScope) string {
	if len(scope) == 0 {
		return "all (default)"
	}
	patterns := append([]string(nil), scope...)
	slices.Sort(patterns)
	return strings.Join(patterns, ", ")
}

// buildGuardPolicyDryRunReport builds a guardPolicyDryRunReport for a
// workflow's GitHub tool configuration. Returns nil when GitHub is disabled.
func buildGuardPolicyDryRunReport(workflowName string, github *workflow.GitHubToolConfig) *guardPolicyDryRunReport {
	if github == nil {
		guardPolicyReportLog.Print("GitHub tools disabled, skipping guard-policy dry-run report")
		return nil
	}

	minIntegrity := string(github.MinIntegrity)
	permittedRepos := formatGuardPolicyReposScope(github.AllowedRepos)
	publicOverride := github.PrivateToPublicFlows != "allow"
	if minIntegrity == "" {
		if github.AllowedRepos != nil {
			minIntegrity = "not set (required with allowed-repos)"
		} else {
			minIntegrity = "automatic at runtime (public: approved; private/internal: none; visibility lookup failure: approved)"
			permittedRepos = "automatic at runtime (public: public; private/internal: all; visibility lookup failure: public)"
			if !publicOverride {
				permittedRepos = "all (automatic at runtime with private-to-public-flows: allow)"
			}
		}
	}

	return &guardPolicyDryRunReport{
		Workflow:       workflowName,
		Lockdown:       github.Lockdown,
		PermittedRepos: permittedRepos,
		PublicOverride: publicOverride,
		MinIntegrity:   minIntegrity,
		BlockedUsers:   github.BlockedUsers,
		TrustedUsers:   github.TrustedUsers,
		ApprovalLabels: github.ApprovalLabels,
	}
}

// formatGuardPolicyDryRunReport renders a guardPolicyDryRunReport as a
// human-readable multi-line string for --strict compile output.
func formatGuardPolicyDryRunReport(report *guardPolicyDryRunReport) string {
	if report == nil {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "guard policy dry-run report for %s:\n", report.Workflow)
	if report.Lockdown {
		b.WriteString("  lockdown: true (guard-policy fields below are not evaluated at runtime)\n")
	}
	fmt.Fprintf(&b, "  allowed-repos: %s\n", report.PermittedRepos)
	if report.PublicOverride && !report.Lockdown && report.PermittedRepos != "public" {
		b.WriteString("  repository scope can be overridden to public at runtime for public workflows\n")
	}
	fmt.Fprintf(&b, "  min-integrity: %s\n", report.MinIntegrity)
	if len(report.BlockedUsers) > 0 {
		fmt.Fprintf(&b, "  blocked-users: %s\n", strings.Join(report.BlockedUsers, ", "))
	}
	if len(report.TrustedUsers) > 0 {
		fmt.Fprintf(&b, "  trusted-users: %s\n", strings.Join(report.TrustedUsers, ", "))
	}
	if len(report.ApprovalLabels) > 0 {
		fmt.Fprintf(&b, "  approval-labels: %s\n", strings.Join(report.ApprovalLabels, ", "))
	}
	if report.PRContentNote {
		b.WriteString("  advisory: pull_request_read metadata (get) and revision content (get_diff, get_files) are checked separately. " +
			"Trusted authors and approval labels do not promote revision content; a floor above none can allow metadata but deny diffs and files. " +
			"See https://github.github.com/gh-aw/reference/integrity/#reviewing-pull-request-content\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// printGuardPolicyDryRunReport prints a compile-time guard-policy dry-run
// report to stderr when strict compilation is enabled and the workflow uses GitHub tools.
func printGuardPolicyDryRunReport(workflowName string, workflowData *workflow.WorkflowData, strict bool) {
	if !strict || workflowData == nil || workflowData.ParsedTools == nil {
		guardPolicyReportLog.Print("Strict mode disabled or tools not parsed, skipping guard-policy dry-run report")
		return
	}
	if workflowData.Tools["github"] == false {
		return
	}

	report := buildGuardPolicyDryRunReport(workflowName, workflowData.ParsedTools.GitHub)
	if report == nil {
		return
	}
	report.PRContentNote = !report.Lockdown &&
		workflowData.ParsedTools.GitHub.MinIntegrity != workflow.GitHubIntegrityNone &&
		workflowData.PRTriggerExposesPullRequestRead()

	guardPolicyReportLog.Printf("Printing guard-policy dry-run report for workflow: %s", workflowName)
	fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(formatGuardPolicyDryRunReport(report)))
}
