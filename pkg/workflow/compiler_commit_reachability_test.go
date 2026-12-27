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
)

type impostorAPI struct{ calls []string }

func (s *impostorAPI) call(_ context.Context, path, _ string) (string, error) {
	s.calls = append(s.calls, path)
	switch path {
	case reachCmp:
		return "diverged", nil
	case reachRefs:
		return "0", nil
	default:
		return "", errors.New("temporarily offline")
	}
}

func TestCompilerStartBatch(t *testing.T) {
	t.Chdir(t.TempDir())
	compiler := NewCompiler()
	cache := compiler.GetSharedActionCache()
	resolver := compiler.GetSharedActionResolver()
	compiler.GetSharedActionPinWarnings()["session-warning"] = struct{}{}
	api := &impostorAPI{}
	resolver.SetReachabilityForTesting(api.call)
	lookups := 0
	resolver.SetLookupForTesting(func(context.Context, string, string) (string, error) {
		lookups++
		return reachSHA, nil
	})

	for batch := 1; batch <= 2; batch++ {
		recordLowSeverityWarning(&compiler.standaloneSteps().settings.report, "test.md", "warning")
		compiler.StartBatch()
		require.Zero(t, compiler.BatchReport().WarningCount)
		require.Contains(t, compiler.GetSharedActionPinWarnings(), "session-warning")
		require.Same(t, cache, compiler.GetSharedActionCache())
		require.Same(t, resolver, compiler.GetSharedActionResolver())
		for range 2 {
			// Remove the floating alias as a cache save can, leaving only the batch memo.
			cache.Delete("owner/action", "v1")
			_, err := resolver.ResolveSHA(t.Context(), "owner/action", "v1")
			require.NoError(t, err)
			resolver.CommitReachability(t.Context(), reachRepo, reachSHA)
		}
		require.Equal(t, batch, lookups)
		require.Len(t, api.calls, 2*batch)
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
			compiler.ghesCompat = tt.ghes
			data := &WorkflowData{}
			build := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, "test.md"))
			input := build.settings.compilerLintInput(data, &actions.Workflow{}, "test.md")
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
			stub := &impostorAPI{}
			host := NewCompiler(WithLint(true))
			host.GetSharedActionResolver().SetReachabilityForTesting(stub.call)
			compiler := withTestJobs(host)
			source := "---\nstrict: " + strict + "\npre-steps:\n" + ignore +
				"  - uses: " + reachRepo + "@" + reachSHA + "\n---\nPrompt.\n"
			document, err := aw.Parse(source)
			require.NoError(t, err)
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, compiled, "test.md"))
			baseline := compiler.settings.report.BatchReport().WarningCount
			document, err = aw.Parse(strings.ReplaceAll(source, ignore, ""))
			require.NoError(t, err)
			compiler.settings.report.ResetWarningCount()
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, compiled, "test.md"), "impostor findings are warnings even in strict mode")
			require.Equal(t, baseline+1, compiler.settings.report.BatchReport().WarningCount)
			require.Equal(t, []string{reachCmp, reachRefs}, stub.calls, "compiles in one batch share verification")
		})
	}
}

func TestCompilerWorkerCommitReachabilityOrder(t *testing.T) {
	t.Setenv("GH_HOST", "github.com")
	const later = "octo/later"
	const laterCompare = "/repos/" + later + "/compare/HEAD..." + reachSHA
	stub := &impostorAPI{}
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
		worker.report.Notice("prepared " + path)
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
	require.Equal(t, first.contribution.WarningCount+1, parent.BatchReport().WarningCount)
	_, err := parent.MergeBatchState(second)
	require.NoError(t, err)
	require.Equal(t, []string{reachCmp, reachRefs, laterCompare}, stub.calls)
}
