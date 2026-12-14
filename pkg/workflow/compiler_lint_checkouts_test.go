package workflow

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/stretchr/testify/require"
)

func TestCompilerLintRetainedCheckoutException(t *testing.T) {
	t.Parallel()
	const authored = "      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567\n        with:\n          persist-credentials: true\n"
	for _, tc := range []struct {
		name, job, before, after string
		provenance, duplicate    bool
		warnings, exemptions     int
	}{
		{"generated", "safe_outputs", "", "", true, false, 1, 1},
		{"authored before", "safe_outputs", authored, "", true, false, 2, 1},
		{"authored after", "safe_outputs", "", authored, true, false, 2, 1},
		{"agent", "agent", "", "", true, false, 1, 0},
		{"custom job", "custom", "", "", true, false, 1, 0},
		{"no provenance", "safe_outputs", "", "", false, false, 1, 0},
		{"identical authored copy after generated", "safe_outputs", "", "", true, true, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			compiler := NewCompiler()
			data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}}}
			block := strings.Join(compiler.buildSharedPRCheckoutSteps(data), "")
			job := &Job{Name: tc.job, RunsOn: "runs-on: ubuntu-latest", Steps: []string{tc.before}}
			if tc.provenance {
				job.appendOwnedCheckoutSteps([]string{block})
			} else {
				job.Steps = append(job.Steps, block)
			}
			if tc.duplicate {
				job.Steps = append(job.Steps, block)
			}
			job.Steps = append(job.Steps, tc.after)
			source := renderCheckoutLintTestJob(t, compiler, job)
			graph, err := actions.Parse([]byte(source))
			require.NoError(t, err)
			exempt, err := compiler.artipackedCheckoutLintPaths(graph)
			require.NoError(t, err)
			require.Len(t, exempt, tc.exemptions)
			runner, err := workflowlint.New(workflowlint.ArtipackedRule())
			require.NoError(t, err)
			diagnostics, err := runner.Run(context.Background(), workflowlint.Input{Workflow: graph})
			require.NoError(t, err)
			require.Len(t, diagnostics, tc.warnings, "the standalone artipacked rule must remain unchanged")
			exemptions := 0
			for _, diagnostic := range diagnostics {
				if _, exists := exempt[diagnostic.Path]; exists {
					exemptions++
				}
			}
			require.Equal(t, tc.exemptions, exemptions)
			if tc.duplicate {
				require.Contains(t, exempt, diagnostics[0].Path, "only the actual compiler checkout is exempt")
			}
		})
	}
}

func TestCompilerLintRetainedMultiRepoCheckouts(t *testing.T) {
	t.Parallel()
	compiler := NewCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}},
		Slices: FeatureSlices{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Path: "./control"},
			{Repository: "example/one", Path: "./one", GitHubToken: "${{ secrets.ONE_TOKEN }}"},
			{Repository: "example/two", Path: "./two", GitHubToken: "${{ secrets.TWO_TOKEN }}", CleanGitCredentials: true},
			{Repository: "example/docs", Path: "./wiki", Wiki: true},
		}}},
	}
	job := &Job{Name: "safe_outputs", RunsOn: compiler.formatFrameworkJobRunsOn(data)}
	job.appendOwnedCheckoutSteps(compiler.buildSharedPRCheckoutSteps(data))
	block := strings.Join(job.Steps, "")
	require.Contains(t, block, "token: ${{ secrets.ONE_TOKEN }}")
	require.Contains(t, block, "token: ${{ secrets.TWO_TOKEN }}")
	require.NotContains(t, block, "persist-credentials: false")
	source, err := finalizeRunnerTempSafety(renderCheckoutLintTestJob(t, compiler, job))
	require.NoError(t, err)
	graph, err := actions.Parse([]byte(source))
	require.NoError(t, err)
	exempt, err := compiler.artipackedCheckoutLintPaths(graph)
	require.NoError(t, err)
	require.Len(t, exempt, strings.Count(block, "persist-credentials: true"))
}
