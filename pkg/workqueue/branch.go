package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var branchLog = logger.New("workqueue:branch")

var (
	branchPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	repoPattern     = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}(?:[0-9a-f]{24})?$`)
	protocolPattern = regexp.MustCompile(`,"version":[0-9]+}\r?$`)
)

// errLedgerConflict reports a lost compare-and-swap: the queue head moved.
var errLedgerConflict = errors.New("work queue head changed")

// ledgerStore reads and writes the single queue log file of the queue branch.
type ledgerStore interface {
	// head returns the branch head commit, or "" when the branch does not exist.
	head(ctx context.Context) (string, error)
	// defaultBranch is the repository default branch, "" when unknown.
	defaultBranch(ctx context.Context) (string, error)
	// advertisedRef is the commit of a full ref name, "" when absent.
	advertisedRef(ctx context.Context, ref string) (string, error)
	// deleteRef deletes a full ref name leased at expected.
	deleteRef(ctx context.Context, ref, expected string) error
	// read returns the log bytes and tree of a head commit.
	read(ctx context.Context, head string) ([]byte, string, error)
	// write commits content as the whole log with parent (or as a root when
	// parent is "") and moves the branch without force; errLedgerConflict when
	// the head moved.
	write(ctx context.Context, parent, baseTree string, content []byte, message string) (string, error)
	close()
}

// Branch is the Git-backed queue ledger of one repository branch.
type Branch struct {
	Remote string
	Name   string
	Host   string
	// token authenticates the Git transport; empty resolves the host's gh credentials.
	token string
	// remoteURL overrides https://<host>/<Remote>.git (tests reach a local bare repository).
	remoteURL string
	store     ledgerStore
	// clock stamps commits; nil is time.Now.
	clock func() time.Time
}

// now is the commit time in Unix milliseconds.
func (b Branch) now() int64 {
	if b.clock != nil {
		return b.clock().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// Snapshot is one read of the queue branch.
type Snapshot struct {
	Head  string
	Tree  string
	Data  []byte
	State Projection
	// Protocol is the ledger version; a v3 or v5 Snapshot (read with
	// allowLegacy) carries Data but no State.
	Protocol int
}

// Publication is the outcome of one request publication. Head and CommitID are
// empty when the branch is absent or nothing was committed.
type Publication struct {
	Committed  bool     `json:"committed"`
	Recovered  bool     `json:"recovered"`
	Head       string   `json:"head"`
	RequestID  string   `json:"request_id"`
	CommitID   string   `json:"commit_id"`
	Operations int      `json:"operations"`
	WorkIDs    []string `json:"work_ids"`

	Commit  *QueueCommit `json:"-"`
	State   Projection   `json:"-"`
	Request Request      `json:"-"`
}

func newPublication(committed, recovered bool, commit *QueueCommit, state Projection, head string, request Request) Publication {
	publication := Publication{Committed: committed, Recovered: recovered, Head: head, RequestID: request.ID, Commit: commit, State: state, Request: request}
	if commit != nil {
		publication.CommitID = commit.ID
		publication.Operations = len(commit.Operations)
	}
	return publication
}

// OperationsFor plans a request's operations against the current projection; it
// is re-evaluated after every lost compare-and-swap. No operations commits nothing.
type OperationsFor func(state Projection, request Request) ([]Operation, error)

func (b Branch) validate() error {
	if !repoPattern.MatchString(b.Remote) {
		return errors.New("repo must be owner/repo")
	}
	for part := range strings.SplitSeq(b.Remote, "/") {
		if part == "." || part == ".." {
			return errors.New("repo must be owner/repo")
		}
	}
	if !branchPattern.MatchString(b.Name) || strings.Contains(b.Name, "..") || strings.Contains(b.Name, "//") ||
		strings.HasSuffix(b.Name, ".") || strings.HasSuffix(b.Name, "/") {
		return errors.New("invalid queue branch")
	}
	for part := range strings.SplitSeq(b.Name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return errors.New("invalid queue branch")
		}
	}
	return nil
}

// open returns a branch bound to a ledger store and its cleanup.
func (b Branch) open(ctx context.Context) (Branch, func(), error) {
	if err := b.validate(); err != nil {
		return b, nil, err
	}
	if b.store != nil {
		return b, func() {}, nil
	}
	store, err := newGitLedgerStore(ctx, b)
	if err != nil {
		return b, nil, err
	}
	b.store = store
	return b, store.close, nil
}

// LedgerProtocol returns the protocol version of a canonical log, read from the end
// of its first line (canonical JSON sorts version last), or 0 when unknown.
func LedgerProtocol(data []byte) int {
	line, _, _ := bytes.Cut(data, []byte{'\n'})
	if len(line) > 32 {
		line = line[len(line)-32:]
	}
	match := protocolPattern.Find(line)
	if match == nil {
		return 0
	}
	digits := bytes.TrimRight(bytes.TrimPrefix(match, []byte(`,"version":`)), "}\r")
	version, err := strconv.Atoi(string(digits))
	if err != nil {
		return 0
	}
	return version
}

func (b Branch) snapshot(ctx context.Context) (Snapshot, error) {
	return b.readLedger(ctx, false)
}

// readLedger reads the head; allowLegacy returns a v3 or v5 ledger unreplayed
// for its converter instead of rejecting it.
func (b Branch) readLedger(ctx context.Context, allowLegacy bool) (Snapshot, error) {
	head, err := b.store.head(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	if head == "" {
		return Snapshot{State: NewProjection()}, nil
	}
	data, tree, err := b.store.read(ctx, head)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Head: head, Tree: tree, Data: data}
	if len(data) == 0 {
		snapshot.State = NewProjection()
		return snapshot, nil
	}
	if version := LedgerProtocol(data); version == 4 {
		return Snapshot{}, queueError("unsupported_protocol", "the %s branch holds a v4 ledger and v6 has no converter: archive and delete the branch, then let producers resubmit", b.Name)
	} else if allowLegacy && (version == 3 || version == 5) {
		snapshot.Protocol = version
		return snapshot, nil
	} else if version != 0 && version < Version {
		return Snapshot{}, queueError("unsupported_protocol", "the %s branch holds a v%d ledger; the next dispatcher or agentics-maintenance run converts it to v6", b.Name, version)
	}
	snapshot.State, err = ReplayLedger(data)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.Protocol = Version
	branchLog.Printf("read %s at %s: %d commits", b.Name, head, len(snapshot.State.Transactions))
	return snapshot, nil
}

// Read returns the replayed queue; an absent branch or empty log is an empty queue.
func (b Branch) Read(ctx context.Context) (Snapshot, error) {
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	snapshot, err := b.snapshot(ctx)
	if err == nil && snapshot.State.Repository == "" {
		snapshot.State.Repository = b.Remote
	}
	return snapshot, err
}

func (b Branch) checkActor(actor Actor) error {
	if err := ValidateActor(actor); err != nil {
		return err
	}
	if !strings.EqualFold(actor.Repository, b.Remote) {
		return queueError("actor_unauthorized", "actor belongs to another repository")
	}
	return nil
}

// Publish commits one request with up to CASAttempts compare-and-swap attempts.
// Each attempt re-reads the ledger (the re-read is the only backoff) and first
// recovers a request that is already committed.
func (b Branch) Publish(ctx context.Context, actor Actor, kind string, parameters any, operationsFor OperationsFor) (Publication, error) {
	if err := b.checkActor(actor); err != nil {
		return Publication{}, err
	}
	request, err := NewRequest(kind, actor, parameters)
	if err != nil {
		return Publication{}, err
	}
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return Publication{}, err
	}
	defer cleanup()
	for attempt := 1; attempt <= CASAttempts; attempt++ {
		current, err := b.snapshot(ctx)
		if err != nil {
			return Publication{}, err
		}
		if prior, committed := current.State.CommittedRequest(request.ID); committed {
			return newPublication(true, true, prior, current.State, current.Head, request), nil
		}
		operations, err := operationsFor(current.State, request)
		if err != nil {
			return Publication{}, err
		}
		if len(operations) == 0 {
			return newPublication(false, false, nil, current.State, current.Head, request), nil
		}
		commit := BuildCommit(current.State, actor, request, operations, b.now())
		next, err := AppendCommit(current.State, commit)
		if err != nil {
			return Publication{}, err
		}
		line, err := CanonicalValue(commit)
		if err != nil {
			return Publication{}, err
		}
		content := append(append(bytes.Clone(current.Data), line...), '\n')
		if len(content) > LedgerBytes {
			return Publication{}, queueError("ledger_limit", "the ledger would exceed its byte bound; a checkpoint is required")
		}
		head, err := b.store.write(ctx, current.Head, current.Tree, content, "work queue: "+kind)
		if err == nil {
			return newPublication(true, false, &commit, next, head, request), nil
		}
		if !errors.Is(err, errLedgerConflict) {
			return b.recoverPublication(ctx, request, err)
		}
		branchLog.Printf("publish %s attempt %d lost the compare-and-swap", kind, attempt)
	}
	return b.recoverPublication(ctx, request, queueError("cas_exhausted", "work queue head changed on all %d publication attempts", CASAttempts))
}

// recoverPublication reports an ambiguous or exhausted write as committed when
// the re-read ledger already carries the request.
func (b Branch) recoverPublication(ctx context.Context, request Request, failure error) (Publication, error) {
	latest, err := b.snapshot(ctx)
	if err != nil {
		return Publication{}, errors.Join(failure, err)
	}
	if prior, committed := latest.State.CommittedRequest(request.ID); committed {
		return newPublication(true, true, prior, latest.State, latest.Head, request), nil
	}
	return Publication{}, failure
}

// CheckpointResult is the outcome of a checkpoint publication.
type CheckpointResult struct {
	Checkpointed bool   `json:"checkpointed"`
	Head         string `json:"head"`
	Lines        int    `json:"lines"`
	Tip          string `json:"tip"`

	State Projection `json:"-"`
	// CleanupPending reports a checkpoint deferred by its beforeCheckpoint hook.
	CleanupPending bool `json:"-"`
	// RetainedClaims are the Claims the published checkpoint keeps.
	RetainedClaims map[string]*ClaimState `json:"-"`
}

// BeforeCheckpoint runs before each checkpoint write with the current state and
// the Claims the checkpoint would keep; pending defers the checkpoint.
type BeforeCheckpoint func(ctx context.Context, state Projection, retainedClaims map[string]*ClaimState) (pending bool, err error)

// Checkpoint replaces the whole log with one Checkpoint commit (the Git parent
// keeps the prior content) when the log has more than minimumLines lines.
func (b Branch) Checkpoint(ctx context.Context, actor Actor, minimumLines int) (CheckpointResult, error) {
	return b.CheckpointWith(ctx, actor, minimumLines, nil)
}

// CheckpointWith is Checkpoint with a hook run before every checkpoint write.
func (b Branch) CheckpointWith(ctx context.Context, actor Actor, minimumLines int, before BeforeCheckpoint) (CheckpointResult, error) {
	if err := b.checkActor(actor); err != nil {
		return CheckpointResult{}, err
	}
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return CheckpointResult{}, err
	}
	defer cleanup()
	for range CASAttempts {
		current, err := b.snapshot(ctx)
		if err != nil {
			return CheckpointResult{}, err
		}
		lines := len(current.State.Transactions)
		if current.Head == "" || lines <= max(1, minimumLines) {
			return CheckpointResult{Head: current.Head, Lines: lines, Tip: current.State.Tip, State: current.State}, nil
		}
		commit, err := CheckpointCommit(current.State, actor, b.now())
		if err != nil {
			return CheckpointResult{}, err
		}
		retained, err := checkpointRetainedClaims(commit)
		if err != nil {
			return CheckpointResult{}, err
		}
		if before != nil {
			pending, err := before(ctx, current.State, retained)
			if err != nil {
				return CheckpointResult{}, err
			}
			if pending {
				return CheckpointResult{Head: current.Head, Lines: lines, Tip: current.State.Tip, State: current.State, CleanupPending: true}, nil
			}
		}
		line, err := CanonicalValue(commit)
		if err != nil {
			return CheckpointResult{}, err
		}
		head, err := b.store.write(ctx, current.Head, current.Tree, append(line, '\n'), "work queue: checkpoint")
		if err == nil {
			state, err := ReplayLedger(append(line, '\n'))
			if err != nil {
				return CheckpointResult{}, err
			}
			return CheckpointResult{Checkpointed: true, Head: head, Lines: lines, Tip: commit.ID, State: state, RetainedClaims: retained}, nil
		}
		if !errors.Is(err, errLedgerConflict) {
			return CheckpointResult{}, err
		}
	}
	return CheckpointResult{}, queueError("cas_exhausted", "work queue head changed on all %d checkpoint attempts", CASAttempts)
}

// checkpointRetainedClaims decodes the Claims a checkpoint commit keeps.
func checkpointRetainedClaims(commit QueueCommit) (map[string]*ClaimState, error) {
	var operation struct {
		State struct {
			Claims map[string]*ClaimState `json:"claims"`
		} `json:"state"`
	}
	if err := json.Unmarshal(commit.Operations[0], &operation); err != nil {
		return nil, err
	}
	return operation.State.Claims, nil
}

// claimRefPrefixPattern is a branch prefix of Claim branches.
var claimRefPrefixPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*$`)

var claimRefNamespacePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// ClaimRefMatches reports whether ref is a Claim branch under prefix, not the
// default or queue branch, currently at expected.
func (b Branch) ClaimRefMatches(ctx context.Context, ref, expected, prefix string) (bool, error) {
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return false, err
	}
	defer cleanup()
	return b.claimRefMatches(ctx, ref, expected, prefix)
}

func (b Branch) claimRefMatches(ctx context.Context, ref, expected, prefix string) (bool, error) {
	defaultBranch, err := b.store.defaultBranch(ctx)
	if err != nil || defaultBranch == "" {
		return false, err
	}
	claims := "refs/heads/" + prefix + "/claims/"
	if ref == "refs/heads/"+defaultBranch || ref == "refs/heads/"+b.Name || !claimRefPrefixPattern.MatchString(prefix) ||
		!strings.HasPrefix(ref, claims) || !claimRefNamespacePattern.MatchString(ref[len(claims):]) || !revisionPattern.MatchString(expected) {
		return false, nil
	}
	advertised, err := b.store.advertisedRef(ctx, ref)
	return advertised == expected, err
}

// PruneClaimRef deletes a matching Claim branch leased at expected; false when it
// does not match.
func (b Branch) PruneClaimRef(ctx context.Context, ref, expected, prefix string) (bool, error) {
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return false, err
	}
	defer cleanup()
	matches, err := b.claimRefMatches(ctx, ref, expected, prefix)
	if err != nil || !matches {
		return false, err
	}
	return true, b.store.deleteRef(ctx, ref, expected)
}
