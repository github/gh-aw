//go:build !integration

package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureStderrForGuardPolicyReportTest captures stderr output produced while
// running fn, for use by the guard-policy dry-run report tests in this file.
func captureStderrForGuardPolicyReportTest(fn func()) string {
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	os.Stderr = w

	fn()

	if err := w.Close(); err != nil {
		panic(err)
	}
	os.Stderr = old

	out, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	return string(out)
}

func TestBuildGuardPolicyDryRunReport_AutomaticPolicy(t *testing.T) {
	assert.Nil(t, buildGuardPolicyDryRunReport("test.md", nil))

	report := buildGuardPolicyDryRunReport("test.md", &workflow.GitHubToolConfig{})
	rendered := formatGuardPolicyDryRunReport(report)
	assert.Contains(t, rendered, "allowed-repos: automatic at runtime (public: public; private/internal: all; visibility lookup failure: public)")
	assert.Contains(t, rendered, "min-integrity: automatic at runtime (public: approved; private/internal: none; visibility lookup failure: approved)")
	assert.Contains(t, rendered, "repository scope can be overridden to public", "automatic mode uses the default public-repository override")
}

func TestBuildGuardPolicyDryRunReport_AllowedReposWithoutMinIntegrity(t *testing.T) {
	report := buildGuardPolicyDryRunReport("test.md", &workflow.GitHubToolConfig{
		AllowedRepos: workflow.GitHubReposScope{"owner/repo"},
	})
	rendered := formatGuardPolicyDryRunReport(report)
	assert.Contains(t, rendered, "allowed-repos: owner/repo", "an explicit scope must not be reported as automatic")
	assert.Contains(t, rendered, "min-integrity: not set (required with allowed-repos)", "an invalid policy must not be reported as using the automatic floor")
}

// TestBuildGuardPolicyDryRunReport_AllowedReposAndMinIntegrity verifies that a
// dry-run report is produced summarizing allowed-repos and min-integrity.
func TestBuildGuardPolicyDryRunReport_AllowedReposAndMinIntegrity(t *testing.T) {
	github := &workflow.GitHubToolConfig{
		AllowedRepos: workflow.GitHubReposScope{"owner/repo-b", "owner/repo-a"},
		MinIntegrity: workflow.GitHubIntegrityApproved,
	}

	report := buildGuardPolicyDryRunReport("test-workflow.md", github)
	require.NotNil(t, report)
	assert.Equal(t, "test-workflow.md", report.Workflow)
	assert.False(t, report.Lockdown)
	assert.Equal(t, "owner/repo-a, owner/repo-b", report.PermittedRepos)
	assert.Equal(t, "approved", report.MinIntegrity)
}

// TestBuildGuardPolicyDryRunReport_AllScope verifies that an "all" scope
// (or omitted allowed-repos) is reported as such.
func TestBuildGuardPolicyDryRunReport_AllScope(t *testing.T) {
	github := &workflow.GitHubToolConfig{
		MinIntegrity: workflow.GitHubIntegrityNone,
	}

	report := buildGuardPolicyDryRunReport("test-workflow.md", github)
	require.NotNil(t, report)
	assert.Equal(t, "all (default)", report.PermittedRepos)
	assert.Equal(t, "none", report.MinIntegrity)
	assert.Contains(t, formatGuardPolicyDryRunReport(report), "repository scope can be overridden to public")
}

// TestBuildGuardPolicyDryRunReport_BlockedTrustedApproval verifies that
// blocked-users, trusted-users, and approval-labels are surfaced in the report.
func TestBuildGuardPolicyDryRunReport_BlockedTrustedApproval(t *testing.T) {
	github := &workflow.GitHubToolConfig{
		MinIntegrity:   workflow.GitHubIntegrityApproved,
		BlockedUsers:   []string{"spam-bot"},
		TrustedUsers:   []string{"trusted-user"},
		ApprovalLabels: []string{"human-reviewed"},
	}

	report := buildGuardPolicyDryRunReport("test-workflow.md", github)
	require.NotNil(t, report)
	assert.Equal(t, []string{"spam-bot"}, report.BlockedUsers)
	assert.Equal(t, []string{"trusted-user"}, report.TrustedUsers)
	assert.Equal(t, []string{"human-reviewed"}, report.ApprovalLabels)

	rendered := formatGuardPolicyDryRunReport(report)
	assert.Contains(t, rendered, "blocked-users: spam-bot")
	assert.Contains(t, rendered, "trusted-users: trusted-user")
	assert.Contains(t, rendered, "approval-labels: human-reviewed")
}

// TestBuildGuardPolicyDryRunReport_Lockdown verifies that lockdown is
// surfaced in the report to make clear the guard-policy fields are ignored
// at runtime per §9.5 of scratchpad/github-mcp-access-control-specification.md.
func TestBuildGuardPolicyDryRunReport_Lockdown(t *testing.T) {
	github := &workflow.GitHubToolConfig{
		Lockdown:     true,
		AllowedRepos: workflow.GitHubReposScope{"all"},
		MinIntegrity: workflow.GitHubIntegrityApproved,
	}

	report := buildGuardPolicyDryRunReport("test-workflow.md", github)
	require.NotNil(t, report)
	assert.True(t, report.Lockdown)
	assert.Equal(t, "all", report.PermittedRepos)

	rendered := formatGuardPolicyDryRunReport(report)
	assert.Contains(t, rendered, "lockdown: true")
}

// TestBuildGuardPolicyDryRunReport_LockdownScopedRepos verifies the rendered scope.
func TestBuildGuardPolicyDryRunReport_LockdownScopedRepos(t *testing.T) {
	github := &workflow.GitHubToolConfig{
		Lockdown:     true,
		AllowedRepos: workflow.GitHubReposScope{"owner/repo"},
		MinIntegrity: workflow.GitHubIntegrityApproved,
	}

	report := buildGuardPolicyDryRunReport("test-workflow.md", github)
	require.NotNil(t, report)
	assert.True(t, report.Lockdown)
	assert.Equal(t, "owner/repo", report.PermittedRepos)

	rendered := formatGuardPolicyDryRunReport(report)
	assert.Contains(t, rendered, "lockdown: true")
	assert.Contains(t, rendered, "allowed-repos: owner/repo")
	for line := range strings.SplitSeq(rendered, "\n") {
		assert.False(t, strings.HasPrefix(strings.TrimSpace(line), "repos:"),
			"rendered output should not contain deprecated 'repos:' key: %q", line)
	}
}

// TestPrintGuardPolicyDryRunReport_OnlyWhenStrict verifies that the dry-run
// report is only emitted when strict compilation and GitHub tools are enabled.
func TestPrintGuardPolicyDryRunReport_OnlyWhenStrict(t *testing.T) {
	workflowData := &workflow.WorkflowData{
		ParsedTools: workflow.NewTools(map[string]any{"github": nil}),
	}

	stderrOutput := captureStderrForGuardPolicyReportTest(func() {
		printGuardPolicyDryRunReport("test-workflow.md", workflowData, false)
	})
	assert.Empty(t, stderrOutput, "no report should be emitted when --strict is not set")

	stderrOutput = captureStderrForGuardPolicyReportTest(func() {
		printGuardPolicyDryRunReport("test-workflow.md", workflowData, true)
	})
	assert.Contains(t, stderrOutput, "guard policy dry-run report for test-workflow.md")
	assert.Contains(t, stderrOutput, "public: approved")

	noGitHubTools := map[string]any{"github": false}
	noGitHub := &workflow.WorkflowData{Tools: noGitHubTools, ParsedTools: workflow.NewTools(noGitHubTools)}
	stderrOutput = captureStderrForGuardPolicyReportTest(func() {
		printGuardPolicyDryRunReport("test-workflow.md", noGitHub, true)
	})
	assert.Empty(t, stderrOutput, "no report should be emitted without GitHub tools")
}

func TestPrintGuardPolicyDryRunReport_PRContentAdvisory(t *testing.T) {
	tests := []struct {
		name   string
		on     string
		github map[string]any
		want   bool
	}{
		{name: "default PR reads", on: "on: pull_request", want: true},
		{
			name: "PR target with explicit tool and floor",
			on:   "on:\n  pull_request_target:\n    types: [opened]",
			github: map[string]any{
				"toolsets":      []any{"pull_requests"},
				"allowed":       []any{"pull_request_read"},
				"min-integrity": "approved",
			},
			want: true,
		},
		{name: "review event", on: "on: [push, pull_request_review]", want: true},
		{name: "PR text is not a trigger", on: "on:\n  workflow_dispatch:\n    inputs:\n      pull_request:"},
		{name: "tool excluded", on: "on: pull_request", github: map[string]any{"allowed": []any{"list_pull_requests"}}},
		{name: "toolset excluded", on: "on: pull_request", github: map[string]any{"toolsets": []any{"issues"}}},
		{name: "CLI proxy", on: "on: pull_request", github: map[string]any{"mode": "gh-proxy"}},
		{name: "explicit none floor", on: "on: pull_request", github: map[string]any{"min-integrity": "none"}},
		{name: "lockdown", on: "on: pull_request", github: map[string]any{"lockdown": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := map[string]any{"github": tt.github}
			data := &workflow.WorkflowData{Triggers: workflow.TriggerSummary{YAML: tt.on}, Tools: tools, ParsedTools: workflow.NewTools(tools)}
			output := captureStderrForGuardPolicyReportTest(func() {
				printGuardPolicyDryRunReport("test.md", data, true)
			})
			if tt.want {
				assert.Contains(t, output, "advisory: pull_request_read metadata (get)", "the advisory must identify the affected tool and metadata read")
				assert.Contains(t, output, "get_diff, get_files", "the advisory must name the revision reads")
				assert.Contains(t, output, "checked separately", "metadata and revision content have separate checks")
				assert.Contains(t, output, "Trusted authors and approval labels", "the advisory must identify both trust signals")
				assert.Contains(t, output, "do not promote revision content", "trust signals cannot promote revision content")
			} else {
				assert.NotContains(t, output, "advisory: pull_request_read")
			}
		})
	}
}

func TestCompileGuardPolicyReport_AutomaticPullRequestPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pr-review.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: pull_request
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
---

# Review pull request
`), 0644))
	compiler := workflow.NewCompiler()
	compiler.SetStrictMode(true)
	var result compileWorkflowFileResult
	output := captureStderrForGuardPolicyReportTest(func() {
		result = compileWorkflowFile(t.Context(), compiler, path, compileWorkflowFileOptions{strict: true})
	})
	require.True(t, result.success, "%+v", result.validationResult.Errors)
	assert.Contains(t, output, "min-integrity: automatic at runtime", "strict compile must report the default floor as runtime-dependent")
	assert.Contains(t, output, "advisory: pull_request_read", "strict compile must warn about pull request revision reads")

	lock, err := os.ReadFile(result.lockFile)
	require.NoError(t, err)
	assert.Contains(t, string(lock), `"min-integrity": "$GITHUB_MCP_GUARD_MIN_INTEGRITY"`)
	assert.Contains(t, string(lock), `"repos": "$GITHUB_MCP_GUARD_REPOS"`)
}
