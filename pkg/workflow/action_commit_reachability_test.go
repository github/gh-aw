//go:build !integration

package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	reachRepo = "octo/action"
	reachSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reachRefs = "https://github.com/octo/action/branch_commits/" + reachSHA
	reachCmp  = "/repos/octo/action/compare/HEAD..." + reachSHA
	reachGet  = "/repos/octo/action/commits/" + reachSHA
)

type stubGHAPI struct {
	responses map[string]string
	errors    map[string]error
	calls     []string
}

func (s *stubGHAPI) call(_ context.Context, path, _ string) (string, error) {
	s.calls = append(s.calls, path)
	if err, ok := s.errors[path]; ok {
		return "", err
	}
	if out, ok := s.responses[path]; ok {
		return out, nil
	}
	return "", errors.New("gh: Not Found (HTTP 404)")
}

// impostorResponses describes a commit that exists in the fork network but
// that neither the default branch nor any other branch or tag contains.
func impostorResponses() map[string]string {
	return map[string]string{
		reachCmp:  "diverged",
		reachGet:  reachSHA,
		reachRefs: "0",
	}
}

func TestCompilerLintCommitVerifierHost(t *testing.T) {
	originalHost := ghcli.DefaultHost()
	t.Cleanup(func() { SetDefaultGHHost(originalHost) })
	for _, tt := range []struct {
		name, envHost, defaultHost   string
		ghes, authorization, enabled bool
	}{
		{name: "default github.com", enabled: true},
		{name: "explicit github.com", envHost: "github.com", enabled: true},
		{name: "enterprise environment", envHost: "ghe.example.com"},
		{name: "enterprise default", defaultHost: "ghe.example.com"},
		{name: "environment takes precedence", envHost: "github.com", defaultHost: "ghe.example.com", enabled: true},
		{name: "GHES target", ghes: true},
		{name: "authorization compile", authorization: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GH_HOST", tt.envHost)
			SetDefaultGHHost(tt.defaultHost)
			compiler := NewCompiler(WithLint(true))
			compiler.verifyAuthorization = tt.authorization
			compiler.ghesArtifactCompat = tt.ghes
			input := compiler.compilerLintInput(&WorkflowData{}, &actions.Workflow{}, "test.md")
			if tt.enabled {
				assert.NotNil(t, input.CommitVerifier)
			} else {
				assert.Nil(t, input.CommitVerifier, "unsupported hosts must never reach the public verifier")
			}
		})
	}
}

func TestCompilerLintImpostorCommitSuppression(t *testing.T) {
	t.Setenv("GH_HOST", "github.com")
	const ignore = "  # gh-aw: ignore[impostor-commit] -- Reviewed historical pin\n"
	const compiled = "jobs:\n  agent:\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n    steps:\n" +
		"      - uses: " + reachRepo + "@" + reachSHA + "\n"
	for _, strict := range []string{"true", "false"} {
		t.Run(strict, func(t *testing.T) {
			stub := &stubGHAPI{responses: impostorResponses()}
			compiler := newJobBuilderCompiler(WithLint(true))
			compiler.GetSharedActionResolver().SetReachabilityForTesting(stub.call)
			source := "---\nstrict: " + strict + "\npre-steps:\n" + ignore +
				"  - uses: " + reachRepo + "@" + reachSHA + "\n---\nPrompt.\n"
			document, err := aw.Parse(source)
			require.NoError(t, err)
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, compiled, "test.md"))
			baseline := compiler.BatchReport().WarningCount
			document, err = aw.Parse(strings.ReplaceAll(source, ignore, ""))
			require.NoError(t, err)
			compiler.ResetWarningCount()
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, compiled, "test.md"), "impostor findings are warnings even in strict mode")
			require.Equal(t, baseline+1, compiler.BatchReport().WarningCount)
			require.Equal(t, []string{reachCmp, reachRefs}, stub.calls, "compiles in one batch share verification")
		})
	}
}

func TestCompilerWorkerCommitReachabilityOrder(t *testing.T) {
	t.Setenv("GH_HOST", "github.com")
	const later = "octo/later"
	const laterCompare = "/repos/" + later + "/compare/HEAD..." + reachSHA
	stub := &stubGHAPI{responses: impostorResponses(), errors: map[string]error{laterCompare: errors.New("temporarily offline")}}
	var diagnostics strings.Builder
	parent := NewCompiler(WithLint(true), WithDiagnosticSink(&diagnostics))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	parent.GetSharedActionResolver().SetReachabilityForTesting(stub.call)
	compile := func(repo, path string) WorkerOutcome {
		t.Helper()
		source := "---\npre-steps:\n  - uses: " + repo + "@" + reachSHA + "\n---\nPrompt.\n"
		document, err := aw.Parse(source)
		require.NoError(t, err)
		compiled := "jobs:\n  agent:\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n    steps:\n" +
			"      - uses: " + repo + "@" + reachSHA + "\n"
		worker := parent.CloneForWorker()
		require.NoError(t, worker.standaloneSteps().lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, compiled, path))
		// Ordinary diagnostics precede accepted lint regardless of registration order.
		worker.emitDiagnostic("prepared " + path)
		return worker.WorkerOutcome()
	}
	second := compile(later, "b.md")
	first := compile(reachRepo, "a.md")
	require.Empty(t, stub.calls, "speculative workers must not query or disable commit reachability")
	require.Empty(t, diagnostics.String())
	require.Empty(t, testutil.CaptureStderr(t, func() {
		_, err := parent.MergeBatchState(first)
		require.NoError(t, err)
	}))
	require.True(t, strings.HasPrefix(diagnostics.String(), "prepared a.md\n"), diagnostics.String())
	require.Contains(t, diagnostics.String(), "[impostor-commit]")
	require.Equal(t, []string{reachCmp, reachRefs}, stub.calls)
	require.Equal(t, first.warningCount+1, parent.BatchReport().WarningCount)
	_, err := parent.MergeBatchState(second)
	require.NoError(t, err)
	require.Equal(t, []string{reachCmp, reachRefs, laterCompare}, stub.calls)
}
