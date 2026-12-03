//go:build !integration

package cli

import (
	"context"
	"os"
	"os/exec"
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

func TestCommandSectionHeadings(t *testing.T) {
	root := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(root))
	t.Cleanup(func() { require.NoError(t, os.Chdir(originalDir)) })

	stdin, stdinWriter, err := os.Pipe()
	require.NoError(t, err)
	require.NoError(t, stdinWriter.Close())
	originalStdin := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() {
		os.Stdin = originalStdin
		_ = stdin.Close()
	})

	workflowsDir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "example.md"), []byte("---\ntools:\n  github:\n    allowed: [\"create_issue\"]\n---\n# Example\n"), 0o644))
	jsDir := filepath.Join(root, "pkg", "workflow", "js")
	require.NoError(t, os.MkdirAll(jsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(jsDir, "noop.cjs"), []byte("module.exports = async function noop() {};"), 0o644))
	require.NoError(t, exec.Command("git", "init", "-q").Run())

	tests := []struct {
		name    string
		heading string
		run     func() error
		wantErr string
	}{
		{"audit", "\nDownloaded files:", func() error {
			return renderAuditJobSummary(auditJobRunOptions{outputDir: root}, "job.log")
		}, ""},
		{"defaults", "Defaults update preview:", func() error {
			renderDefaultsUpdatePreview(defaultsTarget{scope: "repo", repoOwner: "owner", repoName: "repo"}, "defaults.yml", nil)
			return nil
		}, ""},
		{"codemods", "Available Codemods:", listAvailableCodemods, ""},
		{"samples", "Sampled runs used in computation:", func() error {
			printRunSamplesSection([]ForecastWorkflowResult{{WorkflowID: "example", RunSamples: []ForecastRunSample{{RunID: 1}}}})
			return nil
		}, ""},
		{"evaluation", "Backtesting evaluation (actual vs forecasted):", func() error {
			printEvalBreakdown(nil)
			return nil
		}, ""},
		{"metadata", "\nNext steps:", GenerateActionMetadataCommand, ""},
		{"mcp", "Workflows with MCP servers:", func() error {
			return listWorkflowsWithMCP(workflowsDir, false)
		}, ""},
		{"patch", "Patch rejection details:", func() error {
			reportPatchRejectDetails(filepath.Join(root, "missing.patch"), true)
			return nil
		}, ""},
		{"remove list", "Available workflows to remove:", func() error {
			return RemoveWorkflows("", true, workflowsDir)
		}, ""},
		{"remove preview", "The following workflows will be removed:", func() error {
			return RemoveWorkflows("example", true, workflowsDir)
		}, "confirmation"},
		{"push preview", "Ready to commit and push the following files:", func() error {
			return pushWorkflowFiles(context.Background(), "example", []string{".github/workflows/example.md"}, "", false)
		}, "confirmation"},
		{"push extra", "Extra staged files:", func() error {
			if err := os.WriteFile("extra.txt", []byte("extra"), 0o644); err != nil {
				return err
			}
			if err := exec.Command("git", "add", "extra.txt").Run(); err != nil {
				return err
			}
			return pushWorkflowFiles(context.Background(), "example", []string{".github/workflows/example.md"}, "", false)
		}, "staged files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var runErr error
			_, stderr := captureOutput(t, func() error {
				runErr = tt.run()
				return nil
			})
			if tt.wantErr == "" {
				require.NoError(t, runErr)
			} else {
				require.ErrorContains(t, runErr, tt.wantErr)
			}
			assert.Contains(t, stderr, console.FormatSectionHeader(tt.heading))
			assert.NotContains(t, stderr, console.FormatInfoMessage(tt.heading))
		})
	}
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
