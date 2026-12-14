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
		{name: "no cleanup step", old: generateCheckoutCredentialsCleanupStep(), warnings: 1},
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
			assembled := &Job{Name: job, RunsOn: "runs-on: ubuntu-latest", Steps: []string{tc.before}}
			if tc.duplicate {
				assembled.Steps = append(assembled.Steps, block)
			}
			if tc.noProvenance {
				assembled.Steps = append(assembled.Steps, block)
			} else {
				assembled.appendOwnedCheckoutSteps(steps)
			}
			assembled.Steps = append(assembled.Steps, tc.after)
			source := renderCheckoutLintTestJob(t, compiler, assembled)
			graph, err := actions.Parse([]byte(source))
			require.NoError(t, err)
			exempt, err := compiler.artipackedCheckoutLintPaths(graph)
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
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{ParsedFrontmatter: &FrontmatterConfig{}}, source, "cleanup.md"))
			require.Equal(t, tc.warnings-tc.exemptions, compiler.GetWarningCount())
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
			compiler := NewCompiler()
			var generated strings.Builder
			var origins []stepFragmentPosition
			_, _, err := compiler.generateInitialAndCheckoutSteps(&generated, &WorkflowData{Slices: FeatureSlices{Checkout: checkout.Resolved{Entries: configs}}}, &origins)
			require.NoError(t, err)
			block := generated.String()
			for _, token := range []string{"CONTROL_TOKEN", "ONE_TOKEN", "TWO_TOKEN"} {
				require.Contains(t, block, "secrets."+token+" }}")
			}
			require.Contains(t, block, "\r            secrets.CONTROL_TOKEN")
			require.Equal(t, 3, strings.Count(block, "persist-credentials: true"))
			require.Equal(t, 3, strings.Count(block, "verify_git_credentials.sh"))
			job := &Job{Name: "agent", RunsOn: "runs-on: ubuntu-latest", Steps: []string{block}, checkoutStepStarts: origins}
			graph, err := actions.Parse([]byte(renderCheckoutLintTestJob(t, compiler, job)))
			require.NoError(t, err)
			exempt, err := compiler.artipackedCheckoutLintPaths(graph)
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
	compiler.SetReadOnly(true)
	compiler.SetSkipValidation(true)
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Zero(t, compiler.GetWarningCount())
	job, ok := compiler.jobManager.GetJob("agent")
	require.True(t, ok)
	require.NotEmpty(t, job.emittedCheckoutOrigins)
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
	require.Equal(t, 1, compiler.GetWarningCount(), "the authored checkout copy still warns")
	require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\ncheckout: false\ntools:\n  github: false\n---\nNo checkout.\n"), 0o600))
	require.NoError(t, compiler.CompileWorkflow(path))
	job, ok = compiler.jobManager.GetJob("agent")
	require.True(t, ok)
	require.Empty(t, job.emittedCheckoutOrigins, "compiler reuse must discard previous checkout provenance")
}

func TestCompilerLintCheckoutCleanupProvenanceErrors(t *testing.T) {
	t.Parallel()
	compiler := NewCompiler(WithLint(true))
	job := &Job{Name: "agent", RunsOn: "runs-on: ubuntu-latest"}
	job.appendOwnedCheckoutSteps([]string{generateCheckoutCredentialsCleanupStep()})
	source := renderCheckoutLintTestJob(t, compiler, job) + "      - run: echo extra\n"
	require.ErrorContains(t, compiler.lintCompiledWorkflow(&WorkflowData{ParsedFrontmatter: &FrontmatterConfig{}}, source, "cleanup.md"), "checkout origins do not align")
}

func renderCheckoutLintTestJob(t *testing.T, compiler *Compiler, job *Job) string {
	t.Helper()
	require.NoError(t, job.indexCheckoutOrigins())
	require.NoError(t, compiler.jobManager.AddJob(job))
	var out strings.Builder
	compiler.jobManager.WriteJobsYAML(&out)
	return out.String()
}
