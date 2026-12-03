package lint

import (
	"context"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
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
		assert.Equal(t, Error, diagnostic.Severity)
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
