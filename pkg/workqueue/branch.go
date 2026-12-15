package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var branchLog = logger.New("workqueue:store")

var (
	repoPartPattern      = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	branchForbiddenChars = regexp.MustCompile(`[\s~^:?*\[\\]`)
	revisionPattern      = regexp.MustCompile(`^[0-9a-f]{40}(?:[0-9a-f]{24})?$`)
	protocolPattern      = regexp.MustCompile(`,"version":([0-9]+)}\r?$`)
)

// errLedgerConflict reports a lost compare-and-swap: the leased ref moved.
var errLedgerConflict error = &ProtocolError{Code: "publication_conflict", Message: "reference update failed: queue head changed"}

// ledgerStore reads and writes the single queue log file of the queue branch.
type ledgerStore interface {
	// head returns the branch head commit, or "" when the branch does not exist
	// and the repository proves it absent (else repository_unavailable).
	head(ctx context.Context) (string, error)
	// defaultBranch is the repository default branch, "" when unknown.
	defaultBranch(ctx context.Context) (string, error)
	// advertisedRef is the commit of a full ref name, "" when absent.
	advertisedRef(ctx context.Context, ref string) (string, error)
	// deleteRef deletes a full ref name leased at expected; errLedgerConflict when it moved.
	deleteRef(ctx context.Context, ref, expected string) error
	// read returns the log bytes and tree of a commit of the branch history.
	read(ctx context.Context, head string) ([]byte, string, error)
	// write commits content as the whole log with parent (or as a root when
	// parent is "") on baseTree (none when "") and moves the branch leased at
	// parent; errLedgerConflict when the head moved.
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
	// getenv reads the job environment (telemetry); nil is os.Getenv.
	getenv func(string) string
	// info and warn print step-visible lines (JS core.info/core.warning); nil drops
	// info and prints warnings to stderr (console.warn).
	info, warn func(string)
}

// now is the commit time in Unix milliseconds.
func (b Branch) now() int64 {
	if b.clock != nil {
		return b.clock().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (b Branch) infof(format string, args ...any) {
	if b.info != nil {
		b.info(fmt.Sprintf(format, args...))
	}
}

func (b Branch) warnf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if b.warn != nil {
		b.warn(message)
		return
	}
	fmt.Fprintln(os.Stderr, message)
}

// observe runs execute as one telemetry operation of this branch.
func (b Branch) observe(ctx context.Context, operation string, execute func(context.Context) (telemetryResult, error)) error {
	return observeQueueOperation(ctx, b.getenv, b.Remote, b.Name, operation, execute)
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

// validateQueueBranchName applies the queue branch rules of the JS store.
func validateQueueBranchName(name string) error {
	if _, err := identity(name, "queue branch"); err != nil {
		return err
	}
	if name == "@" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.Contains(name, "//") || strings.Contains(name, "..") || branchForbiddenChars.MatchString(name) || strings.Contains(name, "@{") {
		return queueError("branch_invalid", "invalid queue branch")
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return queueError("branch_invalid", "invalid queue branch")
		}
	}
	return nil
}

func (b Branch) validate() error {
	if err := validateQueueBranchName(b.Name); err != nil {
		return err
	}
	owner, repo, ok := strings.Cut(b.Remote, "/")
	if !ok || !repoPartPattern.MatchString(owner) || !repoPartPattern.MatchString(repo) ||
		owner == "." || owner == ".." || repo == "." || repo == ".." {
		return queueError("repository_scope_invalid", "invalid queue repository")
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

// ledgerProtocol is the protocol version of a canonical log, read from the end of
// its first line (canonical JSON sorts version last); ok is false when unknown.
func ledgerProtocol(data []byte) (int, bool) {
	if len(data) == 0 {
		return 0, false
	}
	line, _, _ := bytes.Cut(data, []byte{'\n'})
	if len(line) > 32 {
		line = line[len(line)-32:]
	}
	match := protocolPattern.FindSubmatch(line)
	if match == nil {
		return 0, false
	}
	version, err := strconv.Atoi(string(match[1]))
	if err != nil {
		return 0, false
	}
	return version, true
}

// LedgerProtocol returns the protocol version of a canonical log, or 0 when unknown.
func LedgerProtocol(data []byte) int {
	version, _ := ledgerProtocol(data)
	return version
}

func (b Branch) snapshot(ctx context.Context) (Snapshot, error) {
	return b.readLedger(ctx, false)
}

// readLedger reads the head; allowLegacy returns a v3 or v5 ledger unreplayed
// for its converter instead of rejecting it.
func (b Branch) readLedger(ctx context.Context, allowLegacy bool) (Snapshot, error) {
	var snapshot Snapshot
	err := b.observe(ctx, "read", func(ctx context.Context) (telemetryResult, error) {
		var err error
		snapshot, err = b.readLedgerOnce(ctx, allowLegacy)
		if err != nil || snapshot.State.Works == nil {
			return telemetryResult{}, err
		}
		return telemetryResult{State: &snapshot.State}, nil
	})
	return snapshot, err
}

func (b Branch) readLedgerOnce(ctx context.Context, allowLegacy bool) (Snapshot, error) {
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
	snapshot := Snapshot{Head: head, Tree: tree, Data: data, Protocol: Version}
	// A conversion that carried no Work leaves an empty log.
	if len(data) == 0 {
		snapshot.State = NewProjection()
		return snapshot, nil
	}
	if version, known := ledgerProtocol(data); known && version < Version {
		if allowLegacy && (version == 3 || version == 5) {
			snapshot.Protocol = version
			return snapshot, nil
		}
		if version == 4 {
			return Snapshot{}, queueError("unsupported_protocol", "the work queue ledger is protocol v4 and v6 has no converter: archive and delete the queue branch, then let producers resubmit")
		}
		return Snapshot{}, queueError("unsupported_protocol", "work queue protocol v6 required; the next dispatcher, producer or maintenance run converts the ledger")
	}
	snapshot.State, err = ReplayLedger(data)
	if err != nil {
		return Snapshot{}, err
	}
	b.infof("Work queue: replayed %d commits", len(snapshot.State.Transactions))
	branchLog.Printf("ledger.read.complete bytes=%d transactions=%d works=%d", len(data), len(snapshot.State.Transactions), len(snapshot.State.Works))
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

// ReadAt returns the unreplayed log and tree of a commit of the queue branch
// history (JS readQueueContentsAtSHA).
func (b Branch) ReadAt(ctx context.Context, sha string) (Snapshot, error) {
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	data, tree, err := b.store.read(ctx, sha)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Head: sha, Tree: tree, Data: data}, nil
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
	return b.publish(ctx, actor, kind, parameters, operationsFor, "")
}

// publish is Publish with a commit message override ("" is "work queue: <kind>").
func (b Branch) publish(ctx context.Context, actor Actor, kind string, parameters any, operationsFor OperationsFor, message string) (Publication, error) {
	if err := validateQueueBranchName(b.Name); err != nil {
		return Publication{}, err
	}
	if err := b.checkActor(actor); err != nil {
		return Publication{}, err
	}
	if operationsFor == nil {
		return Publication{}, queueError("request_invalid", "publication requires an operationsFor(state) planner")
	}
	b, cleanup, err := b.open(ctx)
	if err != nil {
		return Publication{}, err
	}
	defer cleanup()
	var publication Publication
	err = b.observe(ctx, "publish", func(ctx context.Context) (telemetryResult, error) {
		var err error
		publication, err = b.publishOnce(ctx, actor, kind, parameters, operationsFor, message)
		if err != nil {
			return telemetryResult{}, err
		}
		return telemetryResult{State: &publication.State, Committed: publication.Committed, Recovered: publication.Recovered, Commit: publication.Commit}, nil
	})
	return publication, err
}

func (b Branch) publishOnce(ctx context.Context, actor Actor, kind string, parameters any, operationsFor OperationsFor, message string) (Publication, error) {
	request, err := NewRequest(kind, actor, parameters)
	if err != nil {
		return Publication{}, err
	}
	if message == "" {
		message = "work queue: " + request.Kind
	}
	for attempt := 1; attempt <= CASAttempts; attempt++ {
		publicationAttempt(ctx)
		current, err := b.snapshot(ctx)
		if err != nil {
			return Publication{}, err
		}
		if prior, committed := current.State.CommittedRequest(request.ID); committed {
			if attempt > 1 {
				publicationRecovery(ctx, "ambiguous")
			}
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
		head, err := b.writeContent(ctx, current.Head, current.Tree, content, message)
		if err == nil {
			b.infof("Work queue: committed %s (%d operations)", request.Kind, len(operations))
			return newPublication(true, false, &commit, next, head, request), nil
		}
		// Every write failure re-reads: a lost lease replans, an unknown outcome
		// recovers the stable request if it landed.
		publicationRecovery(ctx, writeFailureKind(err))
		branchLog.Printf("request.publish.retry attempt=%d conflict=%t", attempt, errors.Is(err, errLedgerConflict))
	}
	latest, err := b.snapshot(ctx)
	if err != nil {
		return Publication{}, err
	}
	if prior, committed := latest.State.CommittedRequest(request.ID); committed {
		return newPublication(true, true, prior, latest.State, latest.Head, request), nil
	}
	return Publication{}, queueError("cas_exhausted", "work queue head changed on all %d publication attempts", CASAttempts)
}

// writeFailureKind classifies a failed write for telemetry: a lost lease is a
// conflict, anything else an ambiguous outcome.
func writeFailureKind(err error) string {
	if errors.Is(err, errLedgerConflict) {
		return "conflict"
	}
	return "ambiguous"
}

// writeContent writes the whole log within the ledger bound.
func (b Branch) writeContent(ctx context.Context, parent, baseTree string, content []byte, message string) (string, error) {
	if len(content) > LedgerBytes {
		return "", queueError("ledger_limit", "the ledger would exceed its byte bound; a checkpoint is required")
	}
	return b.store.write(ctx, parent, baseTree, content, message)
}

// CheckpointResult is the outcome of a checkpoint publication.
type CheckpointResult struct {
	Checkpointed bool   `json:"checkpointed"`
	Head         string `json:"head"`
	Lines        int    `json:"lines"`
	Tip          string `json:"tip"`

	// State is the projection the checkpoint folded (the head it read).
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
	if err := validateQueueBranchName(b.Name); err != nil {
		return CheckpointResult{}, err
	}
	if err := ValidateActor(actor); err != nil {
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
		head, err := b.writeContent(ctx, current.Head, current.Tree, append(line, '\n'), "work queue: checkpoint")
		if err == nil {
			b.infof("Work queue: checkpointed %d lines", lines)
			return CheckpointResult{Checkpointed: true, Head: head, Lines: lines, Tip: commit.ID, State: current.State, RetainedClaims: retained}, nil
		}
		branchLog.Printf("checkpoint.publish.retry conflict=%t", errors.Is(err, errLedgerConflict))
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
// default or queue branch, currently advertised at expected.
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

// PruneClaimRef deletes a matching Claim branch leased at expected (the
// advertisement is only a prefilter); false when it does not match.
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
