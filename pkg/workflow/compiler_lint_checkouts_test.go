package workflow

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
)

func TestCompilerLintRetainedCheckoutException(t *testing.T) {
	t.Parallel()
	const authored = "      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567\n        with:\n          persist-credentials: true\n"
	for _, tc := range []struct {
		name, job, before, after                     string
		provenance, duplicate, sameFragment, windows bool
		warnings, exemptions                         int
	}{
		{name: "generated", job: "safe_outputs", provenance: true, warnings: 1, exemptions: 1},
		{name: "authored before", job: "safe_outputs", before: authored, provenance: true, warnings: 2, exemptions: 1},
		{name: "authored name with Unicode line separator", job: "safe_outputs", before: "      - name: First\u2028part\n        run: echo hello\n", provenance: true, warnings: 1, exemptions: 1},
		{name: "authored after", job: "safe_outputs", after: authored, provenance: true, warnings: 2, exemptions: 1},
		{name: "agent", job: "agent", provenance: true, warnings: 1},
		{name: "custom job", job: "custom", provenance: true, warnings: 1},
		{name: "no provenance", job: "safe_outputs", warnings: 1},
		{name: "identical authored copy after generated", job: "safe_outputs", provenance: true, duplicate: true, warnings: 2, exemptions: 1},
		{name: "unmarked step inside one fragment", job: "safe_outputs", provenance: true, duplicate: true, sameFragment: true, warnings: 2, exemptions: 1},
		{name: "Windows inserts WSL bootstrap and Node steps", job: "safe_outputs",
			before:     "      - name: Set up Node\n        uses: actions/setup-node@0123456789abcdef0123456789abcdef01234567\n",
			provenance: true, duplicate: true, windows: true, warnings: 2, exemptions: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			compiler := newJobBuilderCompiler()
			data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}}}
			block := strings.Join(compiler.buildSharedPRCheckoutSteps(data), "")
			job := &Job{Name: tc.job, RunsOn: "ubuntu-latest"}
			if tc.windows {
				job.RunsOn = "windows-latest"
			}
			if tc.sameFragment {
				job.steps.Append(jobsteps.LegacyText([]string{block + block}, &jobsteps.Legacy{CheckoutFragments: true}))
			} else {
				if tc.provenance {
					compiler.appendSharedPRCheckoutSteps(job, data)
				} else {
					job.steps.Append(jobsteps.LegacyText([]string{block}, nil))
				}
				if tc.duplicate {
					job.steps.Append(jobsteps.LegacyText([]string{block}, nil))
				}
			}
			if tc.before != "" {
				require.NoError(t, job.steps.Insert(job.Name, 0, jobsteps.LegacyText([]string{tc.before}, nil)))
			}
			if tc.windows {
				require.NoError(t, job.steps.LowerSlot(job.Name, jobsteps.Slot{
					Name: "before-checkout", Steps: []actions.Step{actions.RunStep{Run: "echo prepare"}},
				}, nil, renderGeneratedStep))
			}
			job.steps.Append(jobsteps.LegacyText([]string{tc.after}, nil))
			source, positions := renderCheckoutLintTestJob(t, job)
			if tc.windows {
				doc := yamlFinalization{data: data, content: source, header: compiler.settings.headerInputs(compiler.engines, compiler.settings.workflowStrict(data.WorkflowPolicy), compiler.settings.effectiveUseSamples(data)), pins: compiler.finalPinContext()}
				var err error
				source, _, _, err = doc.finalize("checkout.md")
				require.NoError(t, err)
				require.Contains(t, source, "echo prepare")
			}
			graph, err := actions.Parse([]byte(source))
			require.NoError(t, err)
			exempt, err := artipackedCheckoutLintPaths(graph, positions)
			require.NoError(t, err)
			require.Len(t, exempt, tc.exemptions, "rendered checkout origins: %v", positions[job.Name])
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
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}},
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Path: "./control"},
			{Repository: "example/one", Path: "./one", GitHubToken: "${{ secrets.ONE_TOKEN }}"},
			{Repository: "example/two", Path: "./two", GitHubToken: "${{ secrets.TWO_TOKEN }}", CleanGitCredentials: true},
			{Repository: "example/docs", Path: "./wiki", Wiki: true},
		}},
	}
	job := &Job{Name: "safe_outputs", RunsOn: compiler.formatFrameworkJobRunsOn(data)}
	compiler.appendSharedPRCheckoutSteps(job, data)
	block := strings.Join(job.stepFragments(), "")
	require.Contains(t, block, "token: ${{ secrets.ONE_TOKEN }}")
	require.Contains(t, block, "token: ${{ secrets.TWO_TOKEN }}")
	require.NotContains(t, block, "persist-credentials: false")
	source, positions := renderCheckoutLintTestJob(t, job)
	source, err := finalizeRunnerTempSafety(source)
	require.NoError(t, err)
	graph, err := actions.Parse([]byte(source))
	require.NoError(t, err)
	exempt, err := artipackedCheckoutLintPaths(graph, positions)
	require.NoError(t, err)
	require.Len(t, exempt, strings.Count(block, "persist-credentials: true"))
}

func (c *compilation) buildSharedPRCheckoutSteps(data *WorkflowData) []string {
	job := &Job{}
	c.appendSharedPRCheckoutSteps(job, data)
	return job.stepFragments()
}
