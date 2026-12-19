//go:build !integration

package workflow

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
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

func disableCommitReachabilityNetwork() {
	commitReachabilityAPI = func(context.Context, string, string) (string, error) {
		return "", errors.New("commit reachability network disabled in unit tests")
	}
}

type stubGHAPI struct {
	responses map[string]string
	errors    map[string]error
	calls     []string
}

func TestCommitReachabilityPublicRequestDoesNotForwardEnterpriseToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh requires a POSIX shell")
	}
	t.Setenv("GH_HOST", "")
	t.Setenv("GITHUB_SERVER_URL", "")
	t.Setenv("GH_TOKEN", "test-enterprise-token")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv(GitHubComTokenEnvVar, "")
	SetOriginRemoteHostDetector(func() string { return "github.example.com" })
	t.Cleanup(func() { SetOriginRemoteHostDetector(nil) })
	fakeGHBin(t, `test "$GH_HOST" = github.com && test -z "$GH_TOKEN" && echo safe`)

	c := NewCompiler(WithDefaultGHHost(""))
	got, err := defaultGHAPI(c.requestContext(), reachCmp, ".status")
	require.NoError(t, err)
	require.Equal(t, "safe", got)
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

func TestCommitReachability(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(responses map[string]string, errs map[string]error)
		want    workflowlint.CommitReachability
		calls   int
		breaker bool
	}{
		{name: "fork-only commit is unreachable", want: workflowlint.CommitReachabilityUnreachable, calls: 2},
		{
			name: "fork-only commit with unrelated history is unreachable",
			mutate: func(r map[string]string, _ map[string]error) {
				delete(r, reachCmp)
			},
			want: workflowlint.CommitReachabilityUnreachable, calls: 3,
		},
		{
			name: "default branch ancestor is reachable in one request",
			mutate: func(r map[string]string, _ map[string]error) {
				r[reachCmp] = "behind"
			},
			want: workflowlint.CommitReachabilityReachable, calls: 1,
		},
		{
			name: "commit on another branch or tag is reachable",
			mutate: func(r map[string]string, _ map[string]error) {
				r[reachRefs] = "2"
			},
			want: workflowlint.CommitReachabilityReachable, calls: 2,
		},
		{
			name: "nonexistent commit is unknown",
			mutate: func(r map[string]string, e map[string]error) {
				delete(r, reachCmp)
				e[reachGet] = errors.New("gh: No commit found for SHA (HTTP 422)")
			},
			want: workflowlint.CommitReachabilityUnknown, calls: 2,
		},
		{
			name: "auth failure is unknown and disables later checks",
			mutate: func(_ map[string]string, e map[string]error) {
				e[reachCmp] = errors.New("gh: Bad credentials (HTTP 401)")
			},
			want: workflowlint.CommitReachabilityUnknown, calls: 1, breaker: true,
		},
		{
			name: "unexpected output is unknown",
			mutate: func(r map[string]string, _ map[string]error) {
				r[reachCmp] = "gh CLI not available in Wasm"
			},
			want: workflowlint.CommitReachabilityUnknown, calls: 1, breaker: true,
		},
		{
			name: "unexpected branch_commits shape is unknown",
			mutate: func(r map[string]string, _ map[string]error) {
				r[reachRefs] = "invalid"
			},
			want: workflowlint.CommitReachabilityUnknown, calls: 2, breaker: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &stubGHAPI{responses: impostorResponses(), errors: map[string]error{}}
			if tt.mutate != nil {
				tt.mutate(stub.responses, stub.errors)
			}
			resolver := NewActionResolver(nil)
			resolver.ghAPI = stub.call

			got := resolver.CommitReachability(context.Background(), reachRepo+"/sub", strings.ToUpper(reachSHA))
			assert.Equal(t, tt.want, got)
			calls := len(stub.calls)
			assert.Equal(t, tt.calls, calls, "API calls: %v", stub.calls)

			// Results are memoized per repository and commit.
			assert.Equal(t, tt.want, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
			assert.Len(t, stub.calls, calls, "repeat checks must use the memo")

			const otherSHA = "dddddddddddddddddddddddddddddddddddddddd"
			resolver.CommitReachability(context.Background(), reachRepo, otherSHA)
			if tt.breaker {
				assert.Len(t, stub.calls, calls, "a transport failure must stop further API calls")
			} else {
				assert.Greater(t, len(stub.calls), calls)
			}
		})
	}
}

func TestCommitReachabilityMalformedReference(t *testing.T) {
	for _, tt := range []struct{ name, baseRepo, sha string }{
		{name: "parent segment repo", baseRepo: "octo/..", sha: reachSHA},
		{name: "parent segment owner", baseRepo: "../action", sha: reachSHA},
		{name: "missing repo", baseRepo: "octo", sha: reachSHA},
		{name: "extra segment", baseRepo: "octo/action/sub", sha: reachSHA},
		{name: "query characters", baseRepo: "octo/action?x=1", sha: reachSHA},
		{name: "fragment characters", baseRepo: "octo/action#x", sha: reachSHA},
		{name: "leading dash owner", baseRepo: "-octo/action", sha: reachSHA},
		{name: "short sha", baseRepo: reachRepo, sha: reachSHA[:39]},
		{name: "non-hex sha", baseRepo: reachRepo, sha: strings.Repeat("g", 40)},
		{name: "sha with path", baseRepo: reachRepo, sha: reachSHA + "/x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stub := &stubGHAPI{responses: impostorResponses()}
			got, unavailable := verifyCommitReachability(context.Background(), stub.call, tt.baseRepo, tt.sha)
			assert.Equal(t, workflowlint.CommitReachabilityUnknown, got)
			assert.False(t, unavailable, "malformed references must not trip the breaker")
			assert.Empty(t, stub.calls, "malformed references must not reach the API")
		})
	}

	stub := &stubGHAPI{responses: impostorResponses()}
	resolver := NewActionResolver(nil)
	resolver.ghAPI = stub.call
	assert.Equal(t, workflowlint.CommitReachabilityUnknown, resolver.CommitReachability(context.Background(), "octo/..", reachSHA))
	assert.Empty(t, stub.calls)
	assert.Equal(t, workflowlint.CommitReachabilityUnreachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA), "valid references are still verified")
}

func TestCommitReachabilityTrustAnchorsAndOffline(t *testing.T) {
	stub := &stubGHAPI{responses: impostorResponses()}

	root := t.TempDir()
	cache := NewActionCache(root)
	cache.Set(reachRepo, "v1", reachSHA)
	require.NoError(t, cache.Save())
	cache = NewActionCache(root)
	require.NoError(t, cache.Load())
	resolver := NewActionResolver(cache)
	resolver.ghAPI = stub.call
	assert.Equal(t, workflowlint.CommitReachabilityUnreachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
	assert.Equal(t, []string{reachCmp, reachRefs}, stub.calls, "workspace lock entries are not trust anchors")
	stub.calls = nil

	pins := actionpins.GetActionPinsByRepo("actions/checkout")
	require.NotEmpty(t, pins, "embedded pins must include actions/checkout")
	assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), "actions/checkout", pins[0].SHA))
	assert.Empty(t, stub.calls, "trusted pins must not use the network")

	offline := NewActionResolver(nil)
	offline.offline = true
	offline.ghAPI = stub.call
	assert.Equal(t, workflowlint.CommitReachabilityUnknown, offline.CommitReachability(context.Background(), reachRepo, reachSHA))
	assert.Empty(t, stub.calls, "offline resolvers must not use the network")

	var nilResolver *ActionResolver
	assert.Equal(t, workflowlint.CommitReachabilityUnknown, nilResolver.CommitReachability(context.Background(), reachRepo, reachSHA))
}

func TestCommitReachabilityReset(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		t.Run(fmt.Sprint("unavailable=", unavailable), func(t *testing.T) {
			stub := &stubGHAPI{responses: impostorResponses(), errors: map[string]error{}}
			want := workflowlint.CommitReachabilityUnreachable
			if unavailable {
				stub.errors[reachCmp] = errors.New("connection failed")
				want = workflowlint.CommitReachabilityUnknown
			}
			resolver := NewActionResolver(nil)
			resolver.ghAPI = stub.call
			assert.Equal(t, want, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
			calls := len(stub.calls)
			delete(stub.errors, reachCmp)
			stub.responses[reachCmp] = "behind"
			assert.Equal(t, want, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
			assert.Len(t, stub.calls, calls, "one batch shares cached results")
			resolver.ResetCommitReachability()
			assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
			assert.Len(t, stub.calls, calls+1, "next batch checks again")
		})
	}
}

func TestCommitReachabilityDefaultOffline(t *testing.T) {
	resolver := NewActionResolver(nil)
	assert.Equal(t, workflowlint.CommitReachabilityUnknown, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
	assert.True(t, resolver.reachabilityUnavailable, "TestMain must prevent live requests by default")
}

func TestCommitReachabilityResetDiscardsInflightResult(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	resolver := NewActionResolver(nil)
	resolver.ghAPI = func(context.Context, string, string) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return "", errors.New("old batch connection failure")
		}
		return "behind", nil
	}
	oldResult := make(chan workflowlint.CommitReachability, 1)
	go func() {
		oldResult <- resolver.CommitReachability(context.Background(), reachRepo, reachSHA)
	}()
	<-started
	resolver.ResetCommitReachability()
	assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))
	close(release)
	assert.Equal(t, workflowlint.CommitReachabilityUnknown, <-oldResult)
	assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA), "old results must not overwrite the new memo")
	assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), reachRepo, strings.Repeat("b", 40)), "old failures must not trip the new breaker")
	assert.EqualValues(t, 3, calls.Load())
}

func TestCommitReachabilityCoalescesConcurrentChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var cmpCalls atomic.Int32
		resolver := NewActionResolver(nil)
		responses := impostorResponses()
		resolver.ghAPI = func(_ context.Context, path, _ string) (string, error) {
			if path == reachCmp {
				cmpCalls.Add(1)
				<-release
			}
			if out, ok := responses[path]; ok {
				return out, nil
			}
			return "", errors.New("gh: Not Found (HTTP 404)")
		}

		for range 6 {
			go func() {
				got := resolver.CommitReachability(context.Background(), reachRepo, reachSHA)
				if got != workflowlint.CommitReachabilityUnreachable {
					t.Errorf("got %d, want unreachable", got)
				}
			}()
		}
		synctest.Wait()
		close(release)
		synctest.Wait()

		assert.EqualValues(t, 1, cmpCalls.Load(), "concurrent checks for the same repo@sha should coalesce")
	})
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
			compiler.GetSharedActionResolver().ghAPI = stub.call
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
	parent.GetSharedActionResolver().ghAPI = stub.call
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
