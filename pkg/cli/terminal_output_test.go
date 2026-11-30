//go:build !integration

package cli

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/testutil"
)

func TestPlainTerminalHeadingsAndRules(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("PATH", "")

	originalStats := actionlintStats
	t.Cleanup(func() { actionlintStats = originalStats })
	actionlintStats = &ActionlintStats{TotalWorkflows: 1}

	tests := []struct {
		name     string
		render   func()
		expected []string
	}{
		{"actionlint", displayActionlintSummary, []string{"Actionlint Summary", console.FormatRule(60)}},
		{"cross-run", func() {
			renderCrossRunReportPretty(&CrossRunAuditReport{MetricsTrend: MetricsTrendData{TotalTokens: 1}})
		}, []string{"Audit Report — Cross-Run Analysis", "Executive Summary", "Metrics Trends"}},
		{"dependencies", func() {
			DisplayDependencyReport(&DependencyReport{TotalDeps: 1, DirectDeps: 1, V0Count: 1, Outdated: []OutdatedDependency{{}}})
		}, []string{"Dependency Health Report", "Summary", "Outdated Dependencies", "Security Status", "Dependency Maturity", "Recommendations", console.FormatRule(39), console.FormatLightRule(15)}},
		{"compilation", func() {
			displayStatsTable([]*WorkflowStats{{Workflow: "test"}})
		}, []string{"Summary:"}},
		{"trial", func() {
			_ = showTrialConfirmation(trialConfirmationOptions{})
		}, []string{console.FormatRule(77)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := testutil.CaptureStderr(t, tt.render)
			for _, expected := range tt.expected {
				found := false
				for line := range strings.SplitSeq(output, "\n") {
					if strings.TrimSpace(line) == expected {
						found = true
					}
					if strings.Contains(line, expected) && strings.HasPrefix(line, " i  ") {
						t.Errorf("info-prefixed heading or rule: %q", line)
					}
				}
				if !found {
					t.Errorf("missing plain line %q in output:\n%s", expected, output)
				}
			}
		})
	}
}
