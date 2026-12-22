package workqueue

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// gitLedgerStore is the Git transport of the queue ledger: ref advertisement
// with ls-remote, verified fetches into an isolated temporary bare repository,
// object reads with cat-file, and leased pushes. It never touches the caller's
// checkout, and the credential reaches Git only through the child environment.
type gitLedgerStore struct {
	dir, remote, ref, branch string
	// baseEnv runs local plumbing; networkEnv adds the Authorization header.
	baseEnv, networkEnv []string

	advertisedOnce bool
	advertised     map[string]string
	defaultName    string
	fetched        bool
	verifiedHead   string
}

const (
	gitCommandTimeout  = runtimeGitCommandTimeoutMs * time.Millisecond
	gitOutputBytes     = runtimeGitOutputBytes
	gitMaxObjectBytes  = runtimeGitObjectBytes
	gitMaxTreeEntries  = runtimeGitTreeEntries
	gitObjectHeaderMax = runtimeGitObjectHeaderBytes
)

// gitCommitIdentity is the author and committer of queue commits.
var gitCommitIdentity = [2]string{"github-actions[bot]", "41898282+github-actions[bot]@users.noreply.github.com"}

type limitedOutput struct {
	buffer   bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	exceeded bool
}

func (output *limitedOutput) Write(data []byte) (int, error) {
	if len(data) > output.limit-output.buffer.Len() {
		output.exceeded = true
		output.cancel()
		return 0, errors.New("queue Git output exceeds size limit")
	}
	return output.buffer.Write(data)
}

// boundedDiagnostic retains a prefix for retry classification but drains stderr.
type boundedDiagnostic struct {
	buffer bytes.Buffer
	limit  int
}

func (output *boundedDiagnostic) Write(data []byte) (int, error) {
	n := len(data)
	remaining := output.limit - output.buffer.Len()
	if remaining > 0 {
		_, _ = output.buffer.Write(data[:min(len(data), remaining)])
	}
	return n, nil
}

func newGitLedgerStore(ctx context.Context, b Branch) (*gitLedgerStore, error) {
	host, token := b.Host, b.token
	if host == "" {
		host, _ = auth.DefaultHost()
	}
	host = strings.ToLower(host)
	if !protocol.ResourceHostPattern.MatchString(host) {
		return nil, protocol.QueueError("repository_scope_invalid", "queue Git transport requires the configured HTTPS GitHub origin")
	}
	if token == "" {
		token, _ = auth.TokenForHost(host)
	}
	if token == "" {
		return nil, protocol.QueueError("repository_unavailable", "queue Git transport requires a repository token")
	}
	dir, err := os.MkdirTemp("", "gh-aw-queue-git-")
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return nil, err
	}
	server := (&url.URL{Scheme: "https", Host: host}).String()
	remote := cmp.Or(b.remoteURL, server+"/"+b.Remote+".git")
	store := &gitLedgerStore{dir: dir, remote: remote, ref: "refs/heads/" + b.Name, branch: b.Name, advertised: map[string]string{}}
	for _, value := range os.Environ() {
		if key, _, _ := strings.Cut(value, "="); !strings.HasPrefix(key, "GIT_") || key == "GIT_EXEC_PATH" {
			store.baseEnv = append(store.baseEnv, value)
		}
	}
	store.baseEnv = append(store.baseEnv, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1",
		"GIT_AUTHOR_NAME="+gitCommitIdentity[0], "GIT_AUTHOR_EMAIL="+gitCommitIdentity[1],
		"GIT_COMMITTER_NAME="+gitCommitIdentity[0], "GIT_COMMITTER_EMAIL="+gitCommitIdentity[1])
	// git_auth_env.cjs#buildGitAuthEnv: never argv, a URL, repository config or logs.
	header := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	store.networkEnv = append(append([]string{}, store.baseEnv...), "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http."+server+"/.extraheader", "GIT_CONFIG_VALUE_0=Authorization: basic "+header)
	if _, err := store.git(ctx, false, nil, "init", "--bare", "--quiet", "--template="); err != nil {
		store.close()
		return nil, err
	}
	if _, err := store.git(ctx, false, nil, "check-ref-format", store.ref); err != nil {
		store.close()
		return nil, err
	}
	return store, nil
}

func (s *gitLedgerStore) close() {
	if err := os.RemoveAll(s.dir); err != nil {
		branchLog.Printf("failed to remove temporary queue repository: %v", err)
	}
}

// git runs one Git command; failures never carry Git's arguments, environment or stderr.
func (s *gitLedgerStore) git(ctx context.Context, network bool, input []byte, args ...string) ([]byte, error) {
	output, _, err := s.gitWithFailure(ctx, network, input, args...)
	return output, err
}

type gitFailure struct {
	retry, ambiguous, permanent bool
	status                      string
}

func (s *gitLedgerStore) gitWithFailure(ctx context.Context, network bool, input []byte, args ...string) ([]byte, gitFailure, error) {
	ctx, cancel := context.WithTimeout(ctx, gitCommandTimeout)
	defer cancel()
	var timer *time.Timer
	var ambiguous bool
	for attempt := 0; ; attempt++ {
		// Repeat only the same transport operation, including the original push lease.
		output, failure, err := s.gitAttempt(ctx, network, input, args...)
		ambiguous = ambiguous || failure.ambiguous
		failure.ambiguous = ambiguous
		if !failure.retry || attempt >= 3 {
			return output, failure, err
		}
		delay := (250 * time.Millisecond) << attempt
		delay += rand.N(delay) //nolint:gosec // Non-cryptographic retry jitter.
		if timer == nil {
			timer = time.NewTimer(delay)
		} else {
			timer.Reset(delay)
		}
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, failure, err
		case <-timer.C:
		}
	}
}

func (s *gitLedgerStore) gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	base := []string{"-c", "credential.helper=", "-c", "core.hooksPath=" + os.DevNull, "-c", "http.followRedirects=false",
		"-c", "fetch.fsckObjects=true", "--git-dir", s.dir}
	command := exec.CommandContext(ctx, "git", append(base, args...)...)
	configureGitProcess(command)
	command.WaitDelay = time.Second
	command.Env = s.baseEnv
	command.Stderr = io.Discard
	return command
}

func (s *gitLedgerStore) gitAttempt(ctx context.Context, network bool, input []byte, args ...string) ([]byte, gitFailure, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	output := &limitedOutput{limit: gitOutputBytes, cancel: cancel}
	diagnostic := &boundedDiagnostic{limit: 1024 * 1024}
	command := s.gitCommand(ctx, args...)
	if network {
		command.Env = s.networkEnv
		command.Stderr = diagnostic
	}
	command.Stdin = bytes.NewReader(input)
	command.Stdout = output
	if err := command.Run(); err != nil || output.exceeded {
		status := "transport"
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 && ctx.Err() == nil && !output.exceeded {
			status = strconv.Itoa(exitErr.ExitCode())
		}
		permanent := network && status == "128" && permanentGitFailure(diagnostic.buffer.String())
		retry := network && status == "128" && !permanent
		failure := gitFailure{status: status, retry: retry, ambiguous: network && (retry || status == "transport"), permanent: permanent}
		return nil, failure, protocol.QueueError("git_transport_failed", "queue Git %s failed (%s); check queue credentials and repository access", args[0], status)
	}
	return output.buffer.Bytes(), gitFailure{}, nil
}

func permanentGitFailure(stderr string) bool {
	message := strings.ToLower(stderr)
	for _, marker := range []string{"authentication failed", "permission denied", "repository not found", "could not read username", "returned error: 401", "returned error: 403", "returned error: 404", "access denied", "write access to repository not granted"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// advertise refreshes the default branch and every advertised branch head.
func (s *gitLedgerStore) advertise(ctx context.Context) error {
	output, err := s.git(ctx, true, nil, "ls-remote", "--symref", s.remote, "HEAD", "refs/heads/*")
	if err != nil {
		return err
	}
	s.advertised, s.defaultName, s.fetched, s.advertisedOnce = map[string]string{}, "", false, true
	for line := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
		value, ref, _ := strings.Cut(line, "\t")
		if ref == "HEAD" && strings.HasPrefix(value, "ref: refs/heads/") {
			s.defaultName = strings.TrimPrefix(value, "ref: refs/heads/")
		} else if ref != "" && GitRevisionPattern.MatchString(value) {
			s.advertised[ref] = value
		}
	}
	return nil
}

// head advertises the repository; an absent queue branch is "" only when the
// repository is empty or its default branch is readable.
func (s *gitLedgerStore) head(ctx context.Context) (string, error) {
	if err := s.advertise(ctx); err != nil {
		return "", err
	}
	if sha := s.advertised[s.ref]; sha != "" {
		return sha, nil
	}
	if len(s.advertised) > 0 && (s.defaultName == "" || s.advertised["refs/heads/"+s.defaultName] == "") {
		return "", protocol.QueueError("repository_unavailable", "cannot establish contents access before treating the queue as absent")
	}
	return "", nil
}

func (s *gitLedgerStore) shallow() error {
	if _, err := os.Stat(filepath.Join(s.dir, "shallow")); err == nil {
		return protocol.QueueError("checkpoint_invalid", "queue history must not be shallow")
	}
	return nil
}

// Current reads need only the advertised snapshot. ReadAt opens a fresh store
// without an advertisement and needs complete history to prove ancestry.
func (s *gitLedgerStore) fetchObjects(ctx context.Context) error {
	if s.fetched {
		return nil
	}
	const localRef = "refs/heads/queue"
	source := s.ref
	// Detached maintenance can recreate files after the temporary store closes.
	args := []string{"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-auto-maintenance"}
	if s.advertisedOnce {
		source = s.advertised[s.ref]
		if !GitRevisionPattern.MatchString(source) {
			return gitObjectInvalid()
		}
		if source == s.verifiedHead {
			s.fetched = true
			return nil
		}
		args = append(args, "--depth=1")
	} else if err := s.shallow(); err != nil {
		return err
	}
	s.verifiedHead = ""
	if _, err := s.git(ctx, true, nil, append(args, s.remote, "+"+source+":"+localRef)...); err != nil {
		return err
	}
	head, err := s.git(ctx, false, nil, "rev-parse", "--verify", localRef)
	if err != nil {
		return err
	}
	oid := strings.TrimSpace(string(head))
	if s.advertisedOnce {
		if oid != source {
			return gitObjectInvalid()
		}
	} else if err := s.shallow(); err != nil {
		return err
	}
	if _, err := s.git(ctx, false, nil, "fsck", "--connectivity-only", "--no-dangling", "--no-reflogs", localRef); err != nil {
		return err
	}
	s.verifiedHead, s.fetched = oid, true
	return nil
}

func gitObjectReaderFailure() error {
	return protocol.QueueError("git_transport_failed", "queue Git object reader failed; check the complete queue history and repository access")
}

func gitObjectInvalid() error {
	return protocol.QueueError("ledger_invalid", "queue Git object has an invalid identity, type or size")
}

var gitObjectHeaderPattern = regexp.MustCompile(runtimePatternGitObjectHeader)

// object reads one verified object of the fetched history with cat-file --batch.
func (s *gitLedgerStore) object(ctx context.Context, oid, kind string) ([]byte, error) {
	if !GitRevisionPattern.MatchString(oid) {
		return nil, protocol.QueueError("ledger_invalid", "invalid queue Git object identity")
	}
	if err := s.fetchObjects(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, gitCommandTimeout)
	defer cancel()
	output := &limitedOutput{limit: gitMaxObjectBytes + gitObjectHeaderMax + 2, cancel: cancel}
	command := s.gitCommand(ctx, "cat-file", "--batch")
	command.Stdin = strings.NewReader(oid + "\n")
	command.Stdout = output
	runErr := command.Run()
	data := output.buffer.Bytes()
	end := bytes.IndexByte(data, '\n')
	if end == -1 {
		if output.exceeded || len(data) > gitObjectHeaderMax {
			return nil, gitObjectInvalid()
		}
		return nil, gitObjectReaderFailure()
	}
	match := gitObjectHeaderPattern.FindSubmatch(data[:end])
	if end > gitObjectHeaderMax || match == nil || string(match[1]) != oid || string(match[2]) != kind {
		return nil, gitObjectInvalid()
	}
	size, err := strconv.Atoi(string(match[3]))
	if err != nil || size > gitMaxObjectBytes {
		return nil, gitObjectInvalid()
	}
	body := data[end+1:]
	if len(body) > size+1 || (len(body) == size+1 && body[size] != '\n') {
		return nil, gitObjectInvalid()
	}
	if runErr != nil || len(body) < size+1 {
		return nil, gitObjectReaderFailure()
	}
	return body[:size], nil
}

// gitTreeEntry is one entry of a Git tree object.
type gitTreeEntry struct {
	mode, kind, sha, path string
}

func (s *gitLedgerStore) commitTree(ctx context.Context, sha string) (string, error) {
	if s.advertisedOnce && sha != s.advertised[s.ref] {
		return "", gitObjectInvalid()
	}
	data, err := s.object(ctx, sha, "commit")
	if err != nil {
		return "", err
	}
	if !s.advertisedOnce {
		if _, failure, err := s.gitWithFailure(ctx, false, nil, "merge-base", "--is-ancestor", sha, s.verifiedHead); err != nil {
			if failure.status != "1" {
				return "", err
			}
			return "", protocol.QueueError("ledger_invalid", "requested commit is not in queue history")
		}
	}
	header, _, _ := strings.Cut(string(data), "\n\n")
	for line := range strings.SplitSeq(header, "\n") {
		if tree, ok := strings.CutPrefix(line, "tree "); ok {
			return tree, nil
		}
	}
	return "", nil
}

func (s *gitLedgerStore) tree(ctx context.Context, sha string) ([]gitTreeEntry, error) {
	data, err := s.object(ctx, sha, "tree")
	if err != nil {
		return nil, err
	}
	entries := []gitTreeEntry{}
	oidBytes := len(sha) / 2
	for offset := 0; offset < len(data); {
		space := bytes.IndexByte(data[offset:], ' ')
		nul := -1
		if space >= 0 {
			space += offset
			if index := bytes.IndexByte(data[space+1:], 0); index >= 0 {
				nul = space + 1 + index
			}
		}
		if space < 0 || nul < 0 || nul+1+oidBytes > len(data) || len(entries) >= gitMaxTreeEntries {
			return nil, protocol.QueueError("ledger_invalid", "queue Git tree is malformed or oversized")
		}
		mode := fmt.Sprintf("%06s", string(data[offset:space]))
		name := data[space+1 : nul]
		if !utf8.Valid(name) {
			return nil, protocol.QueueError("request_invalid", "queue Git tree entry name must be valid UTF-8")
		}
		kind := "blob"
		switch mode {
		case "040000":
			kind = "tree"
		case "160000":
			kind = "commit"
		}
		entries = append(entries, gitTreeEntry{mode: mode, kind: kind, sha: hex.EncodeToString(data[nul+1 : nul+1+oidBytes]), path: string(name)})
		offset = nul + 1 + oidBytes
	}
	return entries, nil
}

// read returns the log of a commit of the queue history and its tree.
func (s *gitLedgerStore) read(ctx context.Context, head string) ([]byte, string, error) {
	tree, err := s.commitTree(ctx, head)
	if err != nil {
		return nil, "", err
	}
	if tree == "" {
		return nil, "", protocol.QueueError("ledger_invalid", "queue commit has no tree")
	}
	entries, err := s.tree(ctx, tree)
	if err != nil {
		return nil, "", err
	}
	var logs []gitTreeEntry
	for _, entry := range entries {
		if entry.path == protocol.FileName {
			logs = append(logs, entry)
		}
	}
	if len(logs) != 1 || logs[0].kind != "blob" || logs[0].mode != "100644" {
		return nil, "", protocol.QueueError("ledger_invalid", "existing queue must contain exactly one regular log")
	}
	data, err := s.object(ctx, logs[0].sha, "blob")
	if err != nil {
		return nil, "", err
	}
	// The bounds of the JS store's base64 blob transfer.
	if base64.StdEncoding.EncodedLen(len(data)) > (protocol.LedgerBytes+2)/3*4 {
		return nil, "", protocol.QueueError("resource_limit", "queue blob exceeds the ledger bound")
	}
	if len(data) > protocol.LedgerBytes {
		return nil, "", protocol.QueueError("ledger_invalid", "queue blob is oversized or truncated")
	}
	if !utf8.Valid(data) {
		return nil, "", protocol.QueueError("ledger_invalid", "queue blob contains malformed UTF-8")
	}
	return data, tree, nil
}

// write commits content as the whole log on baseTree and pushes it leased at parent.
func (s *gitLedgerStore) write(ctx context.Context, parent, baseTree string, content []byte, message string) (string, error) {
	if parent == "" {
		if err := s.prepareEmptyRepository(ctx); err != nil {
			return "", err
		}
	}
	blob, err := s.git(ctx, false, content, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	entries := []gitTreeEntry{}
	if baseTree != "" {
		if entries, err = s.tree(ctx, baseTree); err != nil {
			return "", err
		}
	}
	logEntry := gitTreeEntry{mode: "100644", kind: "blob", sha: strings.TrimSpace(string(blob)), path: protocol.FileName}
	replaced := false
	for index := range entries {
		if entries[index].path == protocol.FileName {
			entries[index], replaced = logEntry, true
		}
	}
	if !replaced {
		entries = append(entries, logEntry)
	}
	var input strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(&input, "%s %s %s\t%s\x00", entry.mode, entry.kind, entry.sha, entry.path)
	}
	tree, err := s.git(ctx, false, []byte(input.String()), "mktree", "-z")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", strings.TrimSpace(string(tree))}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	commit, err := s.git(ctx, false, []byte(message), append(args, "-F", "-")...)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(commit))
	return sha, s.push(ctx, s.ref, sha, parent)
}

// prepareEmptyRepository refuses a first publication the repository cannot hold
// beside a separate default branch.
func (s *gitLedgerStore) prepareEmptyRepository(ctx context.Context) error {
	if err := s.advertise(ctx); err != nil {
		return err
	}
	if len(s.advertised) != 0 {
		return nil
	}
	if err := validateQueueBranchName(s.defaultName); err != nil {
		return err
	}
	if s.defaultName == s.branch {
		return protocol.QueueError("branch_invalid", "queue branch cannot be the default branch of an empty repository")
	}
	return protocol.QueueError("repository_unavailable", "queue publication requires a readable, separate default branch")
}

// push moves ref from expected ("" = absent) to sha ("" = delete) with a lease;
// a lease lost to a proven race is errLedgerConflict, anything else ambiguous.
func (s *gitLedgerStore) push(ctx context.Context, ref, sha, expected string) error {
	if !strings.HasPrefix(ref, "refs/heads/") || (sha != "" && !GitRevisionPattern.MatchString(sha)) || (expected != "" && !GitRevisionPattern.MatchString(expected)) {
		return protocol.QueueError("publication_invalid", "invalid checked queue ref update")
	}
	if _, err := s.git(ctx, false, nil, "check-ref-format", ref); err != nil {
		return err
	}
	if ref == s.ref && expected == "" {
		output, err := s.git(ctx, true, nil, "ls-remote", "--symref", s.remote, "HEAD")
		if err != nil {
			return err
		}
		resolved := false
		for line := range strings.SplitSeq(string(output), "\n") {
			value, _, _ := strings.Cut(line, "\t")
			resolved = resolved || GitRevisionPattern.MatchString(value)
		}
		if !resolved || strings.Contains(string(output), "ref: "+ref+"\tHEAD") {
			return protocol.QueueError("repository_unavailable", "queue publication requires a readable, separate default branch")
		}
	}
	if _, failure, err := s.gitWithFailure(ctx, true, nil, "push", "--quiet", "--porcelain", "--force-with-lease="+ref+":"+expected, s.remote, sha+":"+ref); err != nil {
		if failure.permanent {
			return err
		}
		// Resolve a lost response only when the desired change is visible;
		// otherwise classify a proven race or keep the failure ambiguous.
		if advertiseErr := s.advertise(ctx); advertiseErr != nil {
			return advertiseErr
		}
		// A lost response followed by a failed lease retry can still leave the
		// requested change in place. An unchanged request proves nothing.
		if failure.ambiguous && sha != expected && s.advertised[ref] == sha {
			return nil
		}
		if s.advertised[ref] != expected {
			return errLedgerConflict
		}
		return err
	}
	if sha == "" {
		delete(s.advertised, ref)
	} else {
		s.advertised[ref] = sha
	}
	return nil
}
