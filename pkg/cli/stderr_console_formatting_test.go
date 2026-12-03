//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCrossRunSectionHeadings(t *testing.T) {
	report := &CrossRunAuditReport{
		RunsAnalyzed:    1,
		ModelRouting:    &ModelRoutingLogsSummary{},
		MCPHealth:       []MCPServerCrossRunHealth{{}},
		DomainInventory: []DomainInventoryEntry{{}},
		Drain3Insights:  []ObservabilityInsight{{}},
		PerRunBreakdown: []PerRunFirewallBreakdown{{}},
	}
	_, stderr := captureOutput(t, func() error {
		renderCrossRunReportPretty(report)
		return nil
	})
	lines := strings.Split(stderr, "\n")
	for _, heading := range []string{
		"Model Routing",
		"MCP Server Health (1 runs)",
		"Domain Inventory (1 domains)",
		"Agent Event Pattern Analysis (1 insights)",
		"Per-Run Breakdown",
	} {
		assert.Contains(t, lines, console.FormatSectionHeader(heading))
		assert.NotContains(t, lines, console.FormatInfoMessage(heading))
	}
}

func TestActionlintSummarySectionAndList(t *testing.T) {
	previous := actionlintStats
	t.Cleanup(func() { actionlintStats = previous })
	actionlintStats = &ActionlintStats{
		TotalWorkflows: 1,
		TotalErrors:    2,
		ErrorsByKind:   map[string]int{"syntax": 2},
	}
	_, stderr := captureOutput(t, func() error {
		displayActionlintSummary()
		return nil
	})
	lines := strings.Split(stderr, "\n")
	assert.Contains(t, lines, console.FormatSectionHeader("Issues by type:"))
	assert.Contains(t, lines, console.FormatListItem("syntax: 2"))
}

func TestWorkflowInfoListFormatting(t *testing.T) {
	wf := &WorkflowOption{
		Name: "example",
		Inputs: map[string]*workflow.InputDefinition{
			"environment": {Required: true, Description: "Target", Default: "dev"},
		},
	}
	_, stderr := captureOutput(t, func() error {
		showWorkflowInfo(wf)
		return nil
	})
	assert.Contains(t, stderr, console.FormatSectionHeader("\nWorkflow Inputs:"))
	assert.NotContains(t, stderr, console.FormatInfoMessage("\nWorkflow Inputs:"))
	item := "environment (required) - Target [default: dev]"
	assert.Contains(t, strings.Split(stderr, "\n"), console.FormatListItem(item))
}

func TestDependencyReportWarningFormatting(t *testing.T) {
	for _, tc := range []struct {
		name        string
		v0Count     int
		wantWarning bool
	}{
		{name: "threshold", v0Count: 3},
		{name: "above threshold", v0Count: 4, wantWarning: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr := captureOutput(t, func() error {
				DisplayDependencyReport(&DependencyReport{TotalDeps: 10, V0Count: tc.v0Count})
				return nil
			})
			lines := strings.Split(stderr, "\n")
			for _, line := range lines {
				assert.Equal(t, strings.TrimRight(line, " \t"), line, "report lines must not end in whitespace")
			}
			if tc.wantWarning {
				assert.Contains(t, lines, console.FormatWarningMessage("v0.x dependencies: 4 (40%)"))
				assert.Contains(t, lines, console.FormatWarningMessage("v0.x (unstable): 4 (40%)"))
				assert.Contains(t, lines, console.FormatWarningMessage("Reduce v0.x exposure from 40% to <30%"))
				assert.Equal(t, 3, strings.Count(stderr, "⚠"))
				assert.NotContains(t, stderr, "⚠️")
			} else {
				assert.Contains(t, lines, "v0.x dependencies: 3 (30%)")
				assert.Contains(t, lines, "v0.x (unstable): 3 (30%)")
				assert.NotContains(t, stderr, "⚠")
				assert.NotContains(t, stderr, "Reduce v0.x exposure")
			}
		})
	}
}

func TestMissingSecretWarningList(t *testing.T) {
	t.Setenv("GH_AW_TEST_MISSING_SECRET", "")
	config := parser.RegistryMCPServerConfig{
		Name: "example",
		Env:  map[string]string{"TOKEN": "${{ secrets.GH_AW_TEST_MISSING_SECRET }}"},
	}
	_, stderr := captureOutput(t, func() error {
		return validateServerSecrets(config, false, false)
	})
	lines := strings.Split(stderr, "\n")
	assert.Contains(t, lines, console.FormatWarningMessage("1 required secret(s) not found:"))
	assert.Contains(t, lines, console.FormatListItem("GH_AW_TEST_MISSING_SECRET"))
	assert.Equal(t, 1, strings.Count(stderr, "⚠"))
	assert.NotContains(t, stderr, "✗")
}

func TestRenderOrgActionSummaryUsesConsoleFormatListItemStderr(t *testing.T) {
	preview := orgRepoPreview{
		Repo:           "octo/repo",
		TotalWorkflows: 2,
		Workflows: []orgWorkflowPreview{
			{Name: "repo-assist", CurrentRef: "v1.0.0", LatestRef: "v1.1.0"},
		},
	}

	_, stderr := captureOutput(t, func() error {
		renderOrgActionSummary(preview, "update")
		return nil
	})

	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	require.Len(t, lines, 5)
	assert.Equal(t, console.FormatInfoMessageStderr("Ready to update"), lines[0])
	assert.Equal(t, console.FormatListItemStderr("Repository: octo/repo"), lines[1])
	assert.Equal(t, console.FormatListItemStderr("Workflows: 2"), lines[2])
	assert.Equal(t, console.FormatListItemStderr("Pending workflow updates:"), lines[3])
	assert.Equal(t, console.FormatListItemStderr("repo-assist: v1.0.0 -> v1.1.0"), lines[4])
}

func TestRenderOrgActionSummaryShowsUncompiledOnlyVersion(t *testing.T) {
	_, stderr := captureOutput(t, func() error {
		renderOrgActionSummary(orgRepoPreview{
			Repo: "octo/repo", TotalWorkflows: 1, MissingWorkflowLocks: 1,
		}, "upgrade")
		return nil
	})
	assert.Contains(t, stderr, "Compiler versions: uncompiled (1 workflow(s)) ->")
}

func TestFindWorkflowsWithMCPServerUsesConsoleFormatInfoMessageStderr(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "workflow1.md"), []byte(`---
tools:
  github:
    allowed: ["create_issue"]
---
# Workflow 1
`), 0o644))

	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() {
		_ = os.Chdir(originalDir)
	}()
	require.NoError(t, os.Chdir(tmpDir))

	_, stderr := captureOutput(t, func() error {
		return findWorkflowsWithMCPServer(workflowsDir, "github", false)
	})

	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	require.Len(t, lines, 3)
	assert.Equal(t, console.FormatInfoMessageStderr("Found MCP server 'github' in 1 workflow(s): workflow1"), lines[0])
	assert.Empty(t, lines[1])
	assert.Equal(t, console.FormatInfoMessageStderr("Run 'gh aw mcp list-tools <workflow-name> --server github' to list tools for a specific workflow"), lines[2])
}
