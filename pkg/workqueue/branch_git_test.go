package workqueue

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Git transport tests run the real Git plumbing against a local bare repository
// reached through Branch.remoteURL.

func TestBranchGitTransportRetries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(`#!/bin/sh
echo "$@" >> "$calls"
if [ "$mode" = recover ] && [ "$(wc -l < "$calls")" -gt 1 ]; then
  echo success
  exit 0
fi
echo partial
echo "private diagnostic: $mode" >&2
exit 128
`), 0o700))
	for _, tc := range []struct {
		command, mode string
		attempts      int
	}{
		{"ls-remote", "recover", 2}, {"fetch", "recover", 2}, {"push", "recover", 2},
		{"ls-remote", "connection reset", 4}, {"fetch", "Authentication failed", 1}, {"init", "local", 1},
	} {
		t.Run(tc.command+"/"+tc.mode, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			env := append(os.Environ(), "calls="+calls, "mode="+tc.mode)
			store := gitLedgerStore{dir: dir, networkEnv: env, baseEnv: env}
			output, err := store.git(t.Context(), tc.command != "init", nil, tc.command)
			if tc.mode == "recover" {
				require.NoError(t, err)
				require.Equal(t, "success\n", string(output))
			} else {
				require.ErrorContains(t, err, "failed (128)")
				require.NotContains(t, err.Error(), "private diagnostic")
			}
			log, err := os.ReadFile(calls)
			require.NoError(t, err)
			require.Equal(t, tc.attempts, strings.Count(string(log), "\n"))
		})
	}
}

func gitTestRun(t *testing.T, dir string, input string, args ...string) string {
	t.Helper()
	if dir != "" {
		args = append([]string{"--git-dir", dir}, args...)
	}
	command := exec.Command("git", args...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	command.Stdin = strings.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	return strings.TrimSpace(string(output))
}

// gitTestRemote is a bare repository whose default branch main holds one commit.
func gitTestRemote(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for the queue Git transport")
	}
	dir := filepath.Join(t.TempDir(), "remote.git")
	gitTestRun(t, "", "", "init", "--bare", "--quiet", dir)
	tree := gitTestRun(t, dir, "", "mktree")
	commit := gitTestRun(t, dir, "init\n", "commit-tree", tree)
	gitTestRun(t, dir, "", "update-ref", "refs/heads/main", commit)
	gitTestRun(t, dir, "", "symbolic-ref", "HEAD", "refs/heads/main")
	return dir, commit
}

func gitTestBranch(remote string) Branch {
	return Branch{Remote: testRepository, Name: DefaultBranch, Host: "github.com", token: "test-token", remoteURL: remote}
}

func gitTestHook(t *testing.T, remote, script string) {
	t.Helper()
	path := filepath.Join(remote, "hooks", "pre-receive")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.RemoveAll(path+".done"))
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nmarker=\"$0.done\"\n[ -e \"$marker\" ] && exit 0\ntouch \"$marker\"\n"+script), 0o755))
}

func TestBranchGitPublishesAndReadsTheLedger(t *testing.T) {
	remote, _ := gitTestRemote(t)
	branch := gitTestBranch(remote)
	empty, err := branch.Read(t.Context())
	require.NoError(t, err)
	require.Empty(t, empty.Head)

	var lines []string
	branch.info = func(line string) { lines = append(lines, line) }
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	published, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, published.Committed)
	require.Equal(t, published.Head, gitTestRun(t, remote, "", "rev-parse", "refs/heads/"+DefaultBranch))
	require.Equal(t, "work queue: submit", gitTestRun(t, remote, "", "log", "-1", "--format=%B", published.Head))
	require.Equal(t, "github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>", gitTestRun(t, remote, "", "log", "-1", "--format=%an <%ae>", published.Head))
	require.Equal(t, []string{"Work queue: committed submit (1 operations)"}, lines)

	parameters, operationsFor = submitOperations(t, testWork(t, "b", nil))
	second, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.Equal(t, published.Head, gitTestRun(t, remote, "", "rev-parse", second.Head+"^"))

	snapshot, err := gitTestBranch(remote).Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, second.Head, snapshot.Head)
	require.Len(t, snapshot.State.Transactions, 2)
	at, err := gitTestBranch(remote).ReadAt(t.Context(), published.Head)
	require.NoError(t, err)
	first, err := ReplayLedger(at.Data)
	require.NoError(t, err)
	require.Len(t, first.Transactions, 1)
	_, err = gitTestBranch(remote).ReadAt(t.Context(), strings.Repeat("f", 40))
	requireCode(t, err, "ledger_invalid")
}

func TestBranchGitAbsentQueueRequiresReadableDefaultBranch(t *testing.T) {
	remote, _ := gitTestRemote(t)
	gitTestRun(t, remote, "", "symbolic-ref", "HEAD", "refs/heads/missing")
	_, err := gitTestBranch(remote).Read(t.Context())
	requireCode(t, err, "repository_unavailable")
}

func TestBranchGitReplansAfterLostCompareAndSwap(t *testing.T) {
	remote, _ := gitTestRemote(t)
	branch := gitTestBranch(remote)
	seed, seedFor := submitOperations(t, testWork(t, "a", nil))
	_, err := branch.Publish(t.Context(), testAdministrator, "submit", seed, seedFor)
	require.NoError(t, err)

	plans := 0
	parameters, operationsFor := submitOperations(t, testWork(t, "b", nil))
	published, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, func(state Projection, request Request) ([]Operation, error) {
		plans++
		if plans == 1 {
			// A concurrent writer moves the head after this attempt read it.
			concurrent, concurrentFor := submitOperations(t, testWork(t, "c", nil))
			_, err := gitTestBranch(remote).Publish(t.Context(), testAdministrator, "submit", concurrent, concurrentFor)
			require.NoError(t, err)
		}
		return operationsFor(state, request)
	})
	require.NoError(t, err)
	require.Equal(t, 2, plans)
	require.True(t, published.Committed)
	require.False(t, published.Recovered)
	snapshot, err := gitTestBranch(remote).Read(t.Context())
	require.NoError(t, err)
	require.Len(t, snapshot.State.Transactions, 3)
}

func TestBranchGitRetriesRejectedPushAndRecoversLandedWrite(t *testing.T) {
	remote, _ := gitTestRemote(t)
	// A push that fails without moving the ref is ambiguous: the next attempt commits.
	gitTestHook(t, remote, "exit 1\n")
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	published, err := gitTestBranch(remote).Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, published.Committed)
	require.False(t, published.Recovered)

	// A push whose ref update lands while its response is a failure is recovered
	// from the re-read ledger, without a second commit.
	gitTestHook(t, remote, `read old new ref
cp -R "$GIT_QUARANTINE_PATH"/. "$GIT_DIR/objects/"
env -u GIT_QUARANTINE_PATH git update-ref "$ref" "$new" "$old"
exit 1
`)
	parameters, operationsFor = submitOperations(t, testWork(t, "b", nil))
	recovered, err := gitTestBranch(remote).Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, recovered.Committed)
	require.True(t, recovered.Recovered)
	snapshot, err := gitTestBranch(remote).Read(t.Context())
	require.NoError(t, err)
	require.Len(t, snapshot.State.Transactions, 2)
}

func TestBranchGitCheckpointKeepsPriorContentInHistory(t *testing.T) {
	remote, _ := gitTestRemote(t)
	branch := gitTestBranch(remote)
	for _, key := range []string{"a", "b", "c"} {
		parameters, operationsFor := submitOperations(t, testWork(t, key, nil))
		_, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
		require.NoError(t, err)
	}
	prior := gitTestRun(t, remote, "", "rev-parse", "refs/heads/"+DefaultBranch)
	var lines []string
	branch.info = func(line string) { lines = append(lines, line) }
	result, err := branch.Checkpoint(t.Context(), testReconciler, 1)
	require.NoError(t, err)
	require.True(t, result.Checkpointed)
	require.Equal(t, 3, result.Lines)
	require.Contains(t, lines, "Work queue: checkpointed 3 lines")
	require.Equal(t, prior, gitTestRun(t, remote, "", "rev-parse", result.Head+"^"))
	require.Equal(t, "work queue: checkpoint", gitTestRun(t, remote, "", "log", "-1", "--format=%B", result.Head))
	snapshot, err := gitTestBranch(remote).Read(t.Context())
	require.NoError(t, err)
	require.Len(t, snapshot.State.Transactions, 1)
	require.Len(t, snapshot.State.Works, 3)
}

func TestBranchGitPrunesLeasedClaimRef(t *testing.T) {
	remote, main := gitTestRemote(t)
	ref := "refs/heads/agent/claims/" + strings.Repeat("a", 64)
	gitTestRun(t, remote, "", "update-ref", ref, main)
	branch := gitTestBranch(remote)

	matches, err := branch.ClaimRefMatches(t.Context(), ref, main, "agent")
	require.NoError(t, err)
	require.True(t, matches)
	for _, candidate := range [][3]string{
		{ref, strings.Repeat("b", 40), "agent"},
		{ref, main, "other"},
		{"refs/heads/main", main, "agent"},
	} {
		pruned, err := branch.PruneClaimRef(t.Context(), candidate[0], candidate[1], candidate[2])
		require.NoError(t, err)
		require.False(t, pruned, candidate)
	}
	pruned, err := branch.PruneClaimRef(t.Context(), ref, main, "agent")
	require.NoError(t, err)
	require.True(t, pruned)
	command := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref)
	require.Error(t, command.Run(), "the Claim branch is deleted")

	// A lease that moved after the advertisement deletes nothing.
	gitTestRun(t, remote, "", "update-ref", ref, main)
	moved := gitTestRun(t, remote, "", "commit-tree", gitTestRun(t, remote, "", "mktree"), "-p", main, "-m", "moved")
	gitTestHook(t, remote, "env -u GIT_QUARANTINE_PATH git update-ref "+ref+" "+moved+"\nexit 1\n")
	_, err = branch.PruneClaimRef(t.Context(), ref, main, "agent")
	requireCode(t, err, "publication_conflict")
	require.Equal(t, moved, gitTestRun(t, remote, "", "rev-parse", ref))
}

func TestBranchGitRejectsInvalidBranchAndRepository(t *testing.T) {
	branch := gitTestBranch(t.TempDir())
	branch.Name = "bad..name"
	_, err := branch.Read(context.Background())
	requireCode(t, err, "branch_invalid")
	branch = gitTestBranch(t.TempDir())
	branch.Remote = "owner/.."
	_, err = branch.Read(context.Background())
	requireCode(t, err, "repository_scope_invalid")
}

func TestBranchPublishEmitsOneQueueSpanWithNestedReads(t *testing.T) {
	type span struct {
		name       string
		attributes map[string]any
		isError    bool
	}
	var spans []span
	previous := spanExporter
	spanExporter = func(_ func(string) string, name string, attributes []telemetryAttribute, _, _ time.Time, isError bool) {
		values := map[string]any{}
		for _, attribute := range attributes {
			values[attribute.Key] = attribute.Value
		}
		spans = append(spans, span{name, values, isError})
	}
	t.Cleanup(func() { spanExporter = previous })
	branch := testBranch(newFakeLedgerStore())
	branch.getenv = func(name string) string {
		if name == "GITHUB_AW_OTEL_TRACE_ID" {
			return strings.Repeat("ab", 16)
		}
		return ""
	}
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	_, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, "work_queue.publish", spans[0].name)
	require.False(t, spans[0].isError)
	for key, value := range map[string]any{"operation": "publish", "publication.attempts": int64(1), "publication.commits": int64(1), "committed.Work": int64(1), "request.kind": "submit", "snapshot.present": true, "work.available": int64(1)} {
		require.Equal(t, value, spans[0].attributes[telemetryPrefix+key], key)
	}

	branch.getenv = func(string) string { return "" }
	_, err = branch.Read(t.Context())
	require.NoError(t, err)
	require.Len(t, spans, 1, "no trace ID exports nothing")
}
