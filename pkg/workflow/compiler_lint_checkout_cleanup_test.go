package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/stretchr/testify/require"
)

func TestCompilerLintVerifiedCheckoutCleanup(t *testing.T) {
	t.Parallel()
	const authored = "      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567\n        with:\n          persist-credentials: true\n"
	for _, tc := range []struct {
		name, job, before, after, old, replacement, path string
		noProvenance, duplicate                          bool
		warnings, exemptions                             int
	}{
		{name: "generated", exemptions: 1, warnings: 1},
		{name: "root path", path: ".", exemptions: 1, warnings: 1},
		{name: "config at depth 15", path: strings.Repeat("dir/", 12) + "repo", exemptions: 1, warnings: 1},
		{name: "config at depth 16", path: strings.Repeat("dir/", 13) + "repo", warnings: 1},
		{name: "normalized config at depth 15", path: "./" + strings.Repeat("dir//./", 12) + "repo/", exemptions: 1, warnings: 1},
		{name: "normalized config at depth 16", path: "./" + strings.Repeat("dir//./", 13) + "repo/", warnings: 1},
		{name: "dynamic path", path: "${{ inputs.checkout_path }}", warnings: 1},
		{name: "dynamic path component", path: "repos/${{ inputs.checkout_path }}/repo", warnings: 1},
		{name: "absolute path", path: "/workspace/repo", warnings: 1},
		{name: "parent traversal", path: "repos/../repo", warnings: 1},
		{name: "windows absolute path", path: "C:/workspace/repo", warnings: 1},
		{name: "backslash path", path: `repos\repo`, warnings: 1},
		{name: "backslash dot components", path: strings.Repeat(`\./`, 14), warnings: 1},
		{name: "authored before", before: authored, exemptions: 1, warnings: 2},
		{name: "authored after", after: authored, exemptions: 1, warnings: 2},
		{name: "no provenance", noProvenance: true, warnings: 1},
		{name: "identical authored copy before generated", duplicate: true, exemptions: 1, warnings: 2},
		{name: "custom job", job: "custom", warnings: 1},
		{name: "intervening step", old: "      - name: Clean git credentials", replacement: "      - run: echo intervening\n      - name: Clean git credentials", warnings: 1},
		{name: "no cleanup step", old: renderedSharedStep(checkoutCleanupStep()), warnings: 1},
		{name: "missing verifier", old: "          bash \"${RUNNER_TEMP}/gh-aw/actions/verify_git_credentials.sh\"\n", warnings: 1},
		{name: "missing cleanup", old: "          bash \"${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials_checkout.sh\"\n", warnings: 1},
		{name: "different cleanup command", old: "clean_git_credentials_checkout.sh", replacement: "authored_cleanup.sh", warnings: 1},
		{name: "conditional cleanup", old: "        run: |", replacement: "        if: false\n        run: |", warnings: 1},
		{name: "ignored failure", old: "        run: |", replacement: "        continue-on-error: true\n        run: |", warnings: 1},
		{name: "masked failure", old: "verify_git_credentials.sh\"", replacement: "verify_git_credentials.sh\" || true", warnings: 1},
		{name: "different shell", old: "        run: |", replacement: "        shell: bash {0}\n        run: |", warnings: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			compiler := NewCompiler(WithLint(true))
			manager := NewCheckoutManager([]*CheckoutConfig{{Path: tc.path, CleanGitCredentials: true}})
			steps := manager.GenerateDefaultCheckoutStep(false, "", compiler.getActionPin)
			steps = append(steps, manager.GenerateAdditionalCheckoutSteps(compiler.getActionPin)...)
			if tc.old != "" {
				for i, step := range steps {
					steps[i] = strings.Replace(step, tc.old, tc.replacement, 1)
				}
			}
			block := strings.Join(steps, "")
			job := tc.job
			if job == "" {
				job = "agent"
			}
			assembled := &Job{Name: job, RunsOn: "runs-on: ubuntu-latest", steps: jobsteps.LegacyText([]string{tc.before}, nil)}
			if tc.duplicate {
				assembled.steps.Append(jobsteps.LegacyText([]string{block}, nil))
			}
			if tc.noProvenance {
				assembled.steps.Append(jobsteps.LegacyText([]string{block}, nil))
			} else {
				assembled.steps.Append(jobsteps.LegacyText(steps, &jobsteps.Legacy{CheckoutFragments: true}))
			}
			assembled.steps.Append(jobsteps.LegacyText([]string{tc.after}, nil))
			source, positions := renderCheckoutLintTestJob(t, assembled)
			graph, err := actions.Parse([]byte(source))
			require.NoError(t, err)
			exempt, err := artipackedCheckoutLintPaths(graph, positions)
			require.NoError(t, err)
			require.Len(t, exempt, tc.exemptions)
			runner, err := workflowlint.New(workflowlint.ArtipackedRule())
			require.NoError(t, err)
			diagnostics, err := runner.Run(context.Background(), workflowlint.Input{Workflow: graph})
			require.NoError(t, err)
			require.Len(t, diagnostics, tc.warnings, "standalone lint must not trust generated-looking cleanup")
			for _, diagnostic := range diagnostics {
				require.Equal(t, workflowlint.Warning, diagnostic.Severity)
			}
			if tc.duplicate {
				require.Contains(t, exempt, diagnostics[1].Path, "only the actual compiler checkout is exempt")
			}
			require.NoError(t, compiler.standaloneSteps().lintFinalWorkflow(&WorkflowData{}, source, "cleanup.md", lintOrigins{checkouts: positions}))
			require.Equal(t, tc.warnings-tc.exemptions, compiler.BatchReport().WarningCount)
		})
	}
}

func TestCompilerLintVerifiedCleanupMultiRepo(t *testing.T) {
	t.Parallel()
	for _, sparse := range []bool{false, true} {
		t.Run(fmt.Sprintf("sparse=%t", sparse), func(t *testing.T) {
			t.Parallel()
			configs := []*CheckoutConfig{
				{Path: "./control", CleanGitCredentials: true, GitHubToken: "${{\r            secrets.CONTROL_TOKEN }}"},
				{Repository: "example/one", Path: "./one", CleanGitCredentials: true, GitHubToken: "${{ secrets.ONE_TOKEN }}"},
				{Repository: "example/two", Path: "./two", CleanGitCredentials: true, GitHubToken: "${{ secrets.TWO_TOKEN }}"},
			}
			if sparse {
				for _, config := range configs {
					config.SparseCheckout = "src"
				}
			}
			compiler := newJobBuilderCompiler()
			var generated strings.Builder
			result := new(agentResult)
			_, _, err := compiler.generateInitialAndCheckoutSteps(result, new(appTokenOrigins), &generated, &WorkflowData{Checkout: checkout.Resolved{Entries: configs}}, nil)
			require.NoError(t, err)
			list := jobsteps.LegacyText([]string{generated.String()}, &jobsteps.Legacy{Slots: result.stepSlots(0)})
			require.NoError(t, result.fillSteps(&list))
			job := &Job{Name: "agent", RunsOn: "runs-on: ubuntu-latest", steps: list}
			jobs := NewJobManager()
			require.NoError(t, jobs.AddJob(job))
			require.NoError(t, jobs.ValidateDuplicateSteps())
			source, positions := renderCheckoutLintTestJob(t, job)
			for _, token := range []string{"CONTROL_TOKEN", "ONE_TOKEN", "TWO_TOKEN"} {
				require.Contains(t, source, "secrets."+token+" }}")
			}
			require.Equal(t, 3, strings.Count(source, "persist-credentials: true"))
			require.Equal(t, 3, strings.Count(source, "verify_git_credentials.sh"))
			graph, err := actions.Parse([]byte(source))
			require.NoError(t, err)
			exempt, err := artipackedCheckoutLintPaths(graph, positions)
			require.NoError(t, err)
			if sparse {
				require.Empty(t, exempt, "the partial-clone repair step interrupts immediate cleanup")
			} else {
				require.Len(t, exempt, 3)
			}
		})
	}
}

func TestCheckoutWithinCleanupDiscoveryUnknownPaths(t *testing.T) {
	t.Parallel()
	for _, value := range []any{nil, true, 42, []string{"repo"}, "repo\nnested", "repo\rnested", " /outside", " ../outside"} {
		t.Run(fmt.Sprintf("%T:%q", value, value), func(t *testing.T) {
			t.Parallel()
			require.False(t, checkoutWithinCleanupDiscovery(map[string]any{"path": value}))
		})
	}
}

func TestCompilerLintGeneratedCheckoutCleanup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "cleanup.md")
	source := `---
on:
  workflow_dispatch:
  admission: true
engine: copilot
permissions:
  contents: read
checkout:
  force-clean-git-credentials: true
tools:
  github: false
---
Maintain the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewCompiler(WithLint(true))
	compiler.gitRoot = dir
	compiler.readOnly = true
	compiler.skipValidation = true
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Zero(t, compiler.BatchReport().WarningCount)
	lockPath := filepath.Join(dir, "cleanup.lock.yml")
	lock, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	require.Contains(t, string(lock), "persist-credentials: true")
	require.Contains(t, string(lock), "clean_git_credentials_checkout.sh")
	require.Contains(t, string(lock), "verify_git_credentials.sh")
	compiler.lint = false
	require.NoError(t, compiler.CompileWorkflow(path))
	unlinted, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	require.Equal(t, string(lock), string(unlinted), "lint filtering must not alter runtime YAML")
	authored := "pre-steps:\n  - name: Checkout repository (gh-aw default)\n    uses: " + compiler.getActionPin("actions/checkout") +
		"\n    with:\n      persist-credentials: true\n"
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(source, "tools:\n", authored+"tools:\n", 1)), 0o600))
	compiler.lint = true
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Equal(t, 1, compiler.BatchReport().WarningCount, "the authored checkout copy still warns")
	require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\ncheckout: false\ntools:\n  github: false\n---\nNo checkout.\n"), 0o600))
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Equal(t, 1, compiler.BatchReport().WarningCount, "compiler reuse must discard previous checkout provenance")
}

func TestCompilerLintCheckoutCleanupProvenanceErrors(t *testing.T) {
	t.Parallel()
	compiler := newJobBuilderCompiler(WithLint(true))
	job := &Job{Name: "agent", RunsOn: "runs-on: ubuntu-latest"}
	job.steps.Append(jobsteps.Generated(checkoutCleanupStep(), &jobsteps.GeneratedOptions{Checkout: true}))
	source, positions := renderCheckoutLintTestJob(t, job)
	source += "      - run: echo extra\n"
	require.ErrorContains(t, compiler.lintFinalWorkflow(&WorkflowData{}, source, "cleanup.md", lintOrigins{checkouts: positions}), "checkout origins do not align")
}

func renderCheckoutLintTestJob(t *testing.T, job *Job) (string, checkoutPositions) {
	t.Helper()
	jobs := NewJobManager()
	job.steps = job.loweredTestSteps()
	require.NoError(t, jobs.AddJob(job))
	var out strings.Builder
	positions, err := jobs.writeJobsYAML(&out)
	require.NoError(t, err)
	return out.String(), positions
}
