//go:build !integration

package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/actionpins"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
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

func TestCommitReachabilityTrustAnchorsAndOffline(t *testing.T) {
	stub := &stubGHAPI{responses: impostorResponses()}

	cache := NewActionCache(t.TempDir())
	cache.Set(reachRepo, "v1", reachSHA)
	resolver := NewActionResolver(cache)
	resolver.ghAPI = stub.call
	assert.Equal(t, workflowlint.CommitReachabilityReachable, resolver.CommitReachability(context.Background(), reachRepo, reachSHA))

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
