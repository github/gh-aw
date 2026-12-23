//go:build !integration

package lint

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeCommitVerifier struct {
	results map[string]CommitReachability
	calls   []string
}

func (f *fakeCommitVerifier) CommitReachability(_ context.Context, action, sha string) CommitReachability {
	f.calls = append(f.calls, action+"@"+sha)
	return f.results[action+"@"+sha]
}

const (
	impostorSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reachableSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	unknownSHA   = "cccccccccccccccccccccccccccccccccccccccc"
)

func TestInterpolatedScriptStillChecksActionReferences(t *testing.T) {
	const pin = "actions/github-script@" + impostorSHA
	step := actions.GitHubScript(pin, "core.info('${{ github.actor }}')")
	workflow := &actions.Workflow{On: "push", Jobs: []*actions.Job{{
		ID: "build", RunsOn: "ubuntu-latest", Steps: []actions.Step{step},
	}}}
	verifier := &fakeCommitVerifier{results: map[string]CommitReachability{pin: CommitReachabilityUnreachable}}
	advisory := knownVulnerableAdvisory("critical", "9.0.0")
	advisory.Package = "actions/github-script"
	runner, err := Default().Select("action-pin", "bot-conditions", "impostor-commit", "known-vulnerable-actions", "step-reference")
	require.NoError(t, err)
	diagnostics, err := runner.Run(context.Background(), Input{
		Workflow: workflow, CommitVerifier: verifier,
		ActionAdvisories: map[string][]ActionAdvisory{pin: {advisory}},
	})
	require.NoError(t, err)
	var rules []string
	for _, diagnostic := range diagnostics {
		rules = append(rules, diagnostic.RuleID)
	}
	assert.ElementsMatch(t, []string{"impostor-commit", "known-vulnerable-actions"}, rules)
}

func TestImpostorCommitRule(t *testing.T) {
	source := `on: push
jobs:
  reuse:
    uses: octo/workflows/.github/workflows/ci.yml@` + impostorSHA + `
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: octo/action/sub@AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA
      - uses: octo/action@` + reachableSHA + `
      - uses: octo/action@` + unknownSHA + `
      - uses: octo/action@v1
      - uses: ./local
      - uses: docker://alpine@sha256:0000000000000000000000000000000000000000000000000000000000000000
      - run: echo hi
`
	workflow, err := actions.Parse([]byte(source))
	require.NoError(t, err)
	verifier := &fakeCommitVerifier{results: map[string]CommitReachability{
		"octo/workflows/.github/workflows/ci.yml@" + impostorSHA: CommitReachabilityUnreachable,
		"octo/action/sub@" + impostorSHA:                         CommitReachabilityUnreachable,
		"octo/action@" + reachableSHA:                            CommitReachabilityReachable,
	}}
	runner, err := New(ImpostorCommitRule())
	require.NoError(t, err)

	diagnostics, err := runner.Run(context.Background(), Input{Workflow: workflow, CommitVerifier: verifier})
	require.NoError(t, err)
	var paths []string
	for _, diagnostic := range diagnostics {
		paths = append(paths, diagnostic.Path)
		assert.Equal(t, "impostor-commit", diagnostic.RuleID)
		assert.Equal(t, Warning, diagnostic.Severity)
		assert.Equal(t, "CTR-002", diagnostic.ThreatRuleID)
		assert.NotContains(t, diagnostic.Message, impostorSHA, "messages must not echo authored values")
	}

	assert.ElementsMatch(t, []string{"jobs.reuse.uses", "jobs.build.steps[0].uses"}, paths)
	assert.ElementsMatch(t, []string{
		"octo/workflows/.github/workflows/ci.yml@" + impostorSHA,
		"octo/action/sub@" + impostorSHA,
		"octo/action@" + reachableSHA,
		"octo/action@" + unknownSHA,
	}, verifier.calls, "only remote full-SHA pins are verified, with lowercase SHAs")

	diagnostics, err = runner.Run(context.Background(), Input{Workflow: workflow})
	require.NoError(t, err)
	assert.Empty(t, diagnostics, "without a verifier the rule must stay silent")
}

func TestImpostorCommitNilJob(t *testing.T) {
	runner, err := New(ImpostorCommitRule(), JobTimeoutRule())
	require.NoError(t, err)
	input := Input{
		Workflow:       &actions.Workflow{Jobs: []*actions.Job{nil}},
		CommitVerifier: &fakeCommitVerifier{},
	}
	_, err = runner.Run(t.Context(), input)
	require.ErrorContains(t, err, "nil Actions job")
	_, workerErr := runner.PrepareWorkerLint(t.Context(), input)()
	require.EqualError(t, workerErr, err.Error())
}

func TestImpostorCommitAuthoredSuppressions(t *testing.T) {
	const pin = "octo/action@" + impostorSHA
	const ignore = "# gh-aw: ignore[impostor-commit] -- Reviewed historical pin\n"
	const job = "jobs:\n  agent:\n    runs-on: ubuntu-latest\n    steps:\n"
	for _, tt := range []struct {
		name, authored, compiled string
		want                     int
	}{
		{
			name:     "pre-step with shifted index",
			authored: "pre-steps:\n  " + ignore + "  - uses: " + pin,
			compiled: job + "      - run: echo generated\n      - uses: " + pin,
		},
		{
			name:     "activation step",
			authored: "on:\n  steps:\n    - id: reviewed\n      " + ignore + "      uses: " + pin,
			compiled: "jobs:\n  pre_activation:\n    runs-on: ubuntu-latest\n    steps:\n      - id: reviewed\n        uses: " + pin,
		},
		{
			name:     "reusable workflow",
			authored: "jobs:\n  reuse:\n    " + ignore + "    uses: " + pin,
			compiled: "jobs:\n  reuse:\n    uses: " + pin,
		},
		{
			name:     "duplicate references with explicit IDs",
			authored: "post-steps:\n  - id: reviewed\n    " + ignore + "    uses: " + pin + "\n  - id: other\n    uses: " + pin,
			compiled: job + "      - id: reviewed\n        uses: " + pin + "\n      - id: other\n        uses: " + pin,
			want:     1,
		},
		{
			name:     "ambiguous compiled references stay unsuppressed",
			authored: "pre-steps:\n  " + ignore + "  - uses: " + pin,
			compiled: job + "      - uses: " + pin + "\n      - uses: " + pin,
			want:     2,
		},
		{
			name:     "ambiguous authored references stay unsuppressed",
			authored: "pre-steps:\n  " + ignore + "  - uses: " + pin + "\npost-steps:\n  - uses: " + pin,
			compiled: job + "      - uses: " + pin,
			want:     1,
		},
		{
			name:     "different compiled reference retains ownership",
			authored: "pre-steps:\n  " + ignore + "  - uses: other/action@" + impostorSHA,
			compiled: job + "      - uses: " + pin,
			want:     1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			document, err := aw.Parse("---\n" + tt.authored + "\n---\nPrompt.\n")
			require.NoError(t, err)
			graph, err := actions.Parse([]byte(tt.compiled))
			require.NoError(t, err)
			runner, err := New(ImpostorCommitRule())
			require.NoError(t, err)
			verifier := &fakeCommitVerifier{results: map[string]CommitReachability{pin: CommitReachabilityUnreachable}}
			input := Input{Workflow: graph, Document: document, CommitVerifier: verifier}
			diagnostics, err := runner.Run(context.Background(), input)
			require.NoError(t, err)
			assert.Len(t, diagnostics, tt.want)
			replayed, err := runner.PrepareWorkerLint(t.Context(), input)()
			require.NoError(t, err)
			assert.Equal(t, diagnostics, replayed)
			input.Document, err = aw.Parse("---\n" + strings.ReplaceAll(tt.authored, ignore, "\n") + "\n---\nPrompt.\n")
			require.NoError(t, err)
			diagnostics, err = runner.Run(context.Background(), input)
			require.NoError(t, err)
			assert.NotEmpty(t, diagnostics, "removing the suppression must restore the warning")
		})
	}
}
