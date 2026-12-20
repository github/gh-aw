package workqueue

import (
	"context"
	"io"
	"maps"
	"os/exec"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// effectResourceExecution opens the execution of the open Claim of a claim
// scenario fixture, as the worker run bound to it.
func effectResourceExecution(t *testing.T, env map[string]string) *claimExecution {
	t.Helper()
	fixture := newClaimScenarioFixture(t, nil)
	sc := scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy()}
	step := fixture.step(t, "claim_effect", "open", nil, env, nil)
	fake := newFakeGitHub(scenarioRepository, protocol.DefaultBranch, map[string]any{}, sc.Ledger)
	fake.scope = "claims"
	dir := t.TempDir()
	prepareScenarioStep(t, step, dir)
	rt := &runtime{
		Env: scenarioEnv(t, sc, step, dir), Out: io.Discard, Err: io.Discard,
		Now:       func() time.Time { return time.UnixMilli(step.Now) },
		NewUUID:   func() string { return "00000000-0000-4000-8000-000000000001" },
		NewGitHub: func(string) (gitHub, error) { return fake, nil },
		openStore: func(context.Context, string, string, string) (ledgerStore, error) { return fake.store(), nil },
	}
	payload, present, err := runEventPayload(rt)
	require.NoError(t, err)
	scope, err := readClaimScopeContext(rt, payload, present)
	require.NoError(t, err)
	x, err := newClaimExecution(rt, scope.Assignment, fake)
	require.NoError(t, err)
	return x
}

func TestEffectResourceWithGitEffects(t *testing.T) {
	target := map[string]any{"host": "github.com", "ref": "refs/heads/feature", "repository": scenarioRepository, "repository_id": "1"}
	withPath := func(path string) object {
		resource := object{"path": path}
		maps.Copy(resource, target)
		return resource
	}
	cases := []struct {
		name       string
		repository string
		paths      []string
		staged     bool
		targets    []object
		code       string
		message    string
	}{
		{name: "allowed branch", repository: scenarioRepository, targets: []object{target}},
		{name: "allowed paths deduplicated", repository: scenarioRepository, paths: []string{"a.txt", "dir/b.txt", "a.txt"}, targets: []object{withPath("a.txt"), withPath("dir/b.txt")}},
		{name: "foreign repository", repository: "other/repo", code: "E004", message: "work_queue_effect_scope_denied"},
		{name: "path outside repository", repository: scenarioRepository, paths: []string{"../escape"}, code: "claim_scope_invalid", message: "effect paths must be exact nontraversing repository-relative paths"},
		{name: "staged preview", repository: scenarioRepository, staged: true, code: "claim_scope_invalid", message: "read-only Claim preview cannot perform resource effects"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x := effectResourceExecution(t, nil)
			x.staged = tc.staged
			var seen []object
			err := x.withGitEffects(t.Context(), tc.repository, "feature", tc.paths, func() error {
				seen = x.resourceEffects("git.push")
				return nil
			})
			if tc.code != "" {
				requireCode(t, err, tc.code)
				require.Contains(t, err.Error(), tc.message)
				require.Nil(t, seen, "fn must not run when authorization fails")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.targets, seen)
			require.Nil(t, x.resourceEffects("git.push"), "scope is restored after fn")
		})
	}
}

func TestEffectResourceAuthorizeGitPush(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, exec.Command("git", "init", "-q", dir).Run())
	require.NoError(t, exec.Command("git", "-C", dir, "remote", "add", "origin", "https://github.com/owner/repo.git").Run())
	require.NoError(t, exec.Command("git", "-C", dir, "remote", "add", "foreign", "https://github.com/other/repo.git").Run())
	cases := []struct {
		name    string
		remote  string
		want    []string
		code    string
		message string
	}{
		{name: "https url", remote: "https://github.com/owner/repo.git", want: []string{scenarioRepository}},
		{name: "scp url", remote: "git@github.com:owner/repo.git", want: []string{scenarioRepository}},
		{name: "default origin alias", remote: "", want: []string{scenarioRepository}},
		{name: "foreign repository alias", remote: "foreign", code: "E004", message: "work_queue_effect_scope_denied"},
		{name: "foreign repository url", remote: "https://github.com/other/repo.git", code: "E004", message: "work_queue_effect_scope_denied"},
		{name: "unapproved server", remote: "https://evil.example/owner/repo.git", message: "Claim git push uses an unapproved server"},
		{name: "unapproved port", remote: "https://github.com:8443/owner/repo.git", message: "Claim git push uses an unapproved server"},
		{name: "invalid alias", remote: "bad alias!", message: "Claim git remote alias is invalid"},
		{name: "unknown alias", remote: "missing", message: "Failed to resolve Claim git remote"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x := effectResourceExecution(t, nil)
			repositories, err := x.authorizeGitPush(t.Context(), tc.remote, dir, "feature")
			if tc.message != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.message)
				if tc.code != "" {
					requireCode(t, err, tc.code)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, repositories)
		})
	}
}
