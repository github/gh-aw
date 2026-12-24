package workqueue

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Git transport tests run the real Git plumbing against a local bare repository
// reached through Branch.remoteURL.

func TestBoundedDiagnosticDrainsOverflow(t *testing.T) {
	output := &boundedDiagnostic{limit: 5}
	for _, chunk := range []string{"abc", "defgh", "ijk"} {
		n, err := output.Write([]byte(chunk))
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
	}
	require.Equal(t, "abcde", output.buffer.String())
}

func TestBranchGitStderrOverflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(`#!/bin/sh
echo "$diagnostic" >&2
head -c 1100000 /dev/zero | tr '\000' x >&2
echo completed > "$marker"
echo result
exit "$status"
`), 0o700))
	for _, tc := range []struct {
		name, diagnostic, status string
		retry                    bool
	}{
		{"success", "private diagnostic", "0", false},
		{"transient", "private diagnostic", "128", true},
		{"permanent", "Authentication failed: private diagnostic", "128", false},
		{"other exit", "private diagnostic", "17", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "completed")
			env := append(os.Environ(), "marker="+marker, "diagnostic="+tc.diagnostic, "status="+tc.status)
			store := gitLedgerStore{dir: dir, networkEnv: env}
			output, failure, err := store.gitAttempt(t.Context(), true, nil, "push", "private argument")
			require.Equal(t, tc.retry, failure.retry)
			require.FileExists(t, marker)
			if tc.status == "0" {
				require.NoError(t, err)
				require.Equal(t, "result\n", string(output))
			} else {
				require.ErrorContains(t, err, "failed ("+tc.status+")")
				require.NotContains(t, err.Error(), "private")
				require.Empty(t, output)
			}
		})
	}
}

func TestBranchGitPushLostResponse(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(`#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    check-ref-format) exit 0 ;;
    push)
      printf x >> "$attempts"
      if [ "$(wc -c < "$attempts")" -eq 1 ]; then
        printf '%s' "$actual" > "$state"
        echo "$firstDiagnostic" >&2
        exit "$firstStatus"
      fi
      echo "$secondDiagnostic" >&2
      exit "$secondStatus"
      ;;
    ls-remote)
      value=$(cat "$state")
      [ -z "$value" ] || printf '%s\t%s\n' "$value" "$ref"
      exit 0
      ;;
  esac
done
exit 2
`), 0o700))
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	for _, tc := range []struct {
		name, expected, desired, actual, result, firstStatus, secondStatus, firstDiagnostic, secondDiagnostic string
	}{
		{name: "update landed", expected: a, desired: b, actual: b, result: "success"},
		{name: "creation landed", desired: b, actual: b, result: "success"},
		{name: "deletion landed", expected: a, actual: "", result: "success"},
		{name: "concurrent writer", expected: a, desired: b, actual: c, result: "conflict"},
		{name: "update not landed", expected: a, desired: b, actual: a, result: "error"},
		{name: "unchanged ref", expected: a, desired: a, actual: a, result: "error"},
		{name: "already absent", result: "error"},
		{name: "definitive rejection", expected: a, desired: b, actual: b, result: "conflict", firstStatus: "1"},
		{name: "permanent failure", expected: a, desired: b, actual: b, result: "permanent", firstDiagnostic: "Authentication failed: private diagnostic"},
		{name: "permanent after ambiguous failure", expected: a, desired: b, actual: b, result: "permanent", secondStatus: "128", secondDiagnostic: "Permission denied: private diagnostic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := "refs/heads/claim"
			state := filepath.Join(t.TempDir(), "state")
			attempts := filepath.Join(t.TempDir(), "attempts")
			require.NoError(t, os.WriteFile(state, []byte(tc.expected), 0o600))
			firstStatus, secondStatus := tc.firstStatus, tc.secondStatus
			if firstStatus == "" {
				firstStatus = "128"
			}
			if secondStatus == "" {
				secondStatus = "1"
			}
			env := append(os.Environ(), "state="+state, "attempts="+attempts, "actual="+tc.actual, "ref="+ref,
				"firstStatus="+firstStatus, "secondStatus="+secondStatus,
				"firstDiagnostic="+tc.firstDiagnostic, "secondDiagnostic="+tc.secondDiagnostic)
			store := gitLedgerStore{dir: dir, ref: "refs/heads/queue", baseEnv: env, networkEnv: env}
			err := store.push(t.Context(), ref, tc.desired, tc.expected)
			switch tc.result {
			case "success":
				require.NoError(t, err)
			case "conflict":
				require.ErrorIs(t, err, errLedgerConflict)
			case "permanent":
				require.ErrorContains(t, err, "failed (128)")
				require.NotContains(t, err.Error(), "private")
			default:
				require.ErrorContains(t, err, "failed (1)")
				require.NotErrorIs(t, err, errLedgerConflict)
			}
			log, readErr := os.ReadFile(attempts)
			require.NoError(t, readErr)
			if tc.firstStatus == "1" || tc.firstDiagnostic != "" {
				require.Equal(t, "x", string(log))
			} else {
				require.Equal(t, "xx", string(log))
			}
			if tc.result == "permanent" {
				require.False(t, store.advertisedOnce)
			} else {
				require.True(t, store.advertisedOnce)
				require.Equal(t, tc.actual, store.advertised[ref])
			}
		})
	}
}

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
	return Branch{Remote: testRepository, Name: protocol.DefaultBranch, Host: "github.com", token: "test-token", remoteURL: remote}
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
	require.Equal(t, published.Head, gitTestRun(t, remote, "", "rev-parse", "refs/heads/"+protocol.DefaultBranch))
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
	first, err := protocol.ReplayLedger(at.Data)
	require.NoError(t, err)
	require.Len(t, first.Transactions, 1)
	_, err = gitTestBranch(remote).ReadAt(t.Context(), strings.Repeat("f", 40))
	requireCode(t, err, "ledger_invalid")
}

func TestBranchGitPinsOnlyAdvertisedSnapshot(t *testing.T) {
	remote, _ := gitTestRemote(t)
	branch := gitTestBranch(remote)
	store, err := newGitLedgerStore(t.Context(), branch)
	require.NoError(t, err)
	t.Cleanup(store.close)
	var parent string
	appendCommit := func(data string) string {
		blob := gitTestRun(t, remote, data, "hash-object", "-w", "--stdin")
		tree := gitTestRun(t, remote, "100644 blob "+blob+"\t"+protocol.FileName+"\n", "mktree")
		args := []string{"commit-tree", tree}
		if parent != "" {
			args = append(args, "-p", parent)
		}
		parent = gitTestRun(t, remote, data, args...)
		gitTestRun(t, remote, "", "update-ref", store.ref, parent)
		return parent
	}
	first := appendCommit("first")
	for i := 1; i <= 12; i++ {
		appendCommit(strings.Repeat("x", i))
	}
	tip := appendCommit("advertised")
	head, err := store.head(t.Context())
	require.NoError(t, err)
	require.Equal(t, tip, head)
	next := appendCommit("concurrent")
	data, _, err := store.read(t.Context(), head)
	require.NoError(t, err)
	require.Equal(t, "advertised", string(data))
	require.Equal(t, tip, gitTestRun(t, store.dir, "", "rev-parse", "refs/heads/queue"))
	objects := gitTestRun(t, store.dir, "", "cat-file", "--batch-all-objects", "--batch-check=%(objecttype)")
	require.ElementsMatch(t, []string{"commit", "tree", "blob"}, strings.Fields(objects))

	head, err = store.head(t.Context())
	require.NoError(t, err)
	require.Equal(t, next, head)
	data, _, err = store.read(t.Context(), head)
	require.NoError(t, err)
	require.Equal(t, "concurrent", string(data))
	branch.store = store
	at, err := branch.ReadAt(t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, "first", string(at.Data))
}

func TestBranchGitHistoricalReadRequiresCompleteAncestry(t *testing.T) {
	remote, _ := gitTestRemote(t)
	branch := gitTestBranch(remote)
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	published, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	store, err := newGitLedgerStore(t.Context(), branch)
	require.NoError(t, err)
	t.Cleanup(store.close)
	branch.store = store
	_, err = branch.ReadAt(t.Context(), published.Head)
	require.NoError(t, err)
	tree := gitTestRun(t, store.dir, "", "rev-parse", published.Head+"^{tree}")
	unrelated := gitTestRun(t, store.dir, "unrelated", "commit-tree", tree)
	_, err = branch.ReadAt(t.Context(), unrelated)
	requireCode(t, err, "ledger_invalid")
	store.verifiedHead = strings.Repeat("f", 40)
	_, err = branch.ReadAt(t.Context(), published.Head)
	requireCode(t, err, "git_transport_failed")

	shallow, err := newGitLedgerStore(t.Context(), branch)
	require.NoError(t, err)
	t.Cleanup(shallow.close)
	branch.store = shallow
	gitTestRun(t, shallow.dir, "", "fetch", "--no-auto-maintenance", "--depth=1", remote, shallow.ref)
	_, err = branch.ReadAt(t.Context(), published.Head)
	requireCode(t, err, "checkpoint_invalid")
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
	published, err := branch.Publish(t.Context(), testAdministrator, "submit", parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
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
	prior := gitTestRun(t, remote, "", "rev-parse", "refs/heads/"+protocol.DefaultBranch)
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
		attributes map[string]telemetryValue
		isError    bool
	}
	var spans []span
	previous := spanExporter
	spanExporter = func(_ func(string) string, name string, attributes []telemetryAttribute, _, _ time.Time, isError bool) {
		values := map[string]telemetryValue{}
		for _, attribute := range attributes {
			values[attribute.Key] = attribute.Value
		}
		spans = append(spans, span{name, values, isError})
	}
	t.Cleanup(func() { spanExporter = previous })
	branch := testBranch(newMemoryLedgerStore())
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
	for key, value := range map[string]telemetryValue{"operation": stringValue("publish"), "publication.attempts": intValue(1), "publication.commits": intValue(1), "committed.Work": intValue(1), "request.kind": stringValue("submit"), "snapshot.present": boolValue(true), "work.available": intValue(1)} {
		require.Equal(t, value, spans[0].attributes[telemetryPrefix+key], key)
	}

	branch.getenv = func(string) string { return "" }
	_, err = branch.Read(t.Context())
	require.NoError(t, err)
	require.Len(t, spans, 1, "no trace ID exports nothing")
}
