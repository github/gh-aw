package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workqueue"
)

// WorkQueueCurrentSnapshot describes validated activation-time snapshot facts,
// not a live branch read. Receipts omit payloads and effect resources.
type WorkQueueCurrentSnapshot struct {
	Role        string                      `json:"role"`
	Tip         string                      `json:"tip"`
	CommitCount int                         `json:"commit_count"`
	Assignment  *WorkQueueAssignmentReceipt `json:"assignment,omitempty"`
	Diagnostics *WorkQueueDiagnostics       `json:"diagnostics,omitempty"`
}

// WorkQueueAssignmentReceipt is the worker's Dispatch as captured after binding.
type WorkQueueAssignmentReceipt struct {
	DispatchID string                  `json:"dispatch_id"`
	State      string                  `json:"state"`
	Run        *workqueue.RunBinding   `json:"run"`
	Claims     []WorkQueueClaimReceipt `json:"claims"`
}

type WorkQueueClaimReceipt struct {
	Handle  string `json:"claim_handle"`
	ClaimID string `json:"claim_id"`
	WorkID  string `json:"work_id"`
	State   string `json:"state"`
}

// WorkQueueFinishReceipt is one staged finish intent: "completed" or "failed".
type WorkQueueFinishReceipt struct {
	Handle  string `json:"claim_handle"`
	Outcome string `json:"outcome"`
}

func readBoundedWorkQueueArtifact(path string, limit int64) (data []byte, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, errors.New("could not close the work queue artifact; check filesystem access before retrying"))
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("work queue artifact exceeds bounded input limit")
	}
	data, err = io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("work queue artifact exceeds bounded input limit")
	}
	return data, err
}

func currentWorkQueueDiagnosticError(stage string, err error) error {
	code, _, _ := strings.Cut(err.Error(), ":")
	if code == "" || len(code) > 64 || strings.ContainsFunc(code, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	}) {
		code = "invalid_protocol"
	}
	// Schema/codec error details may include untrusted payload values.
	return fmt.Errorf("current snapshot %s rejected (%s)", stage, code)
}

// currentWorkQueueEnvelope defines cli.WorkQueueSnapshot. TransactionLog is a
// field-set source only: the runtime replays the ledger and omits it from its reply.
type currentWorkQueueEnvelope struct {
	Version        int                   `json:"version"`
	SHA            *string               `json:"sha"`
	TransactionLog string                `json:"transactionLog"`
	Origin         workqueue.Actor       `json:"origin"`
	Role           string                `json:"role"`
	Worker         *workqueue.Assignment `json:"worker"`
	VisibleWorkIDs []string              `json:"visible_work_ids,omitempty"`
}

type currentWorkQueueReplay struct {
	Envelope      currentWorkQueueEnvelope
	State         workqueue.Projection
	FinishIntents []workQueueFinishIntent
	Prediction    *workqueue.Prediction
}

func buildCurrentWorkQueueSnapshot(envelope currentWorkQueueEnvelope, state workqueue.Projection) (*WorkQueueSnapshot, error) {
	current := &WorkQueueCurrentSnapshot{Role: envelope.Role, Tip: state.Tip, CommitCount: state.Stats.Transactions}
	if envelope.Worker != nil {
		var err error
		if current.Assignment, err = currentWorkQueueAssignmentReceipt(state, *envelope.Worker, envelope.Origin); err != nil {
			return nil, err
		}
	}
	current.Diagnostics = capturedWorkQueueDiagnostics(state, envelope)
	return &WorkQueueSnapshot{Version: workqueue.Version, SHA: envelope.SHA, Current: current}, nil
}

func parseCurrentWorkQueueSnapshot(data []byte) (*WorkQueueSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	replay, err := replayCurrentWorkQueueSnapshot(ctx, data, "", nil)
	if err != nil {
		return nil, err
	}
	return buildCurrentWorkQueueSnapshot(replay.Envelope, replay.State)
}

// replayCurrentWorkQueueSnapshot validates a v5 activation snapshot and replays its captured ledger.
func replayCurrentWorkQueueSnapshot(ctx context.Context, data []byte, finishPath string, prediction *workqueue.PredictionRequest) (currentWorkQueueReplay, error) {
	replayed, err := workqueue.ReplaySnapshot(ctx, data, finishPath, prediction)
	if err != nil {
		switch workqueue.ErrorCode(err) {
		case "snapshot_invalid":
			return currentWorkQueueReplay{}, currentWorkQueueDiagnosticError("artifact", err)
		case "finish_intents_invalid":
			return currentWorkQueueReplay{}, fmt.Errorf("failed to read current work queue intents: %w", err)
		case "":
			return currentWorkQueueReplay{}, err
		default:
			return currentWorkQueueReplay{}, currentWorkQueueDiagnosticError("ledger", err)
		}
	}
	var envelope currentWorkQueueEnvelope
	if err := json.Unmarshal(replayed.Envelope, &envelope); err != nil {
		return currentWorkQueueReplay{}, fmt.Errorf("failed to decode work queue snapshot envelope: %w", err)
	}
	var intents []workQueueFinishIntent
	if len(replayed.FinishIntents) > 0 {
		if err := json.Unmarshal(replayed.FinishIntents, &intents); err != nil {
			return currentWorkQueueReplay{}, fmt.Errorf("failed to decode work queue finish intents: %w", err)
		}
	}
	if envelope.SHA != nil && !validWorkQueueReceiptID(*envelope.SHA) {
		return currentWorkQueueReplay{}, errors.New("invalid current work queue snapshot")
	}
	if !strings.EqualFold(replayed.State.Repository, envelope.Origin.Repository) {
		return currentWorkQueueReplay{}, errors.New("current snapshot origin repository differs from its captured queue")
	}
	return currentWorkQueueReplay{
		Envelope:      envelope,
		State:         replayed.State,
		FinishIntents: intents,
		Prediction:    replayed.Prediction,
	}, nil
}

// currentWorkQueueAssignmentReceipt checks a worker snapshot against its captured
// ledger: the Dispatch exists, is bound to the snapshot's own run and its assignment
// carries exactly the Dispatch's one Claim.
func currentWorkQueueAssignmentReceipt(state workqueue.Projection, assignment workqueue.Assignment, origin workqueue.Actor) (*WorkQueueAssignmentReceipt, error) {
	dispatch := state.Dispatches[assignment.DispatchID]
	if dispatch == nil {
		return nil, errors.New("current snapshot assignment is not in its captured ledger")
	}
	if dispatch.Run == nil || dispatch.Run.RunID != origin.RunID || dispatch.Run.RunAttempt != origin.RunAttempt {
		return nil, errors.New("current snapshot origin differs from the Dispatch's bound run")
	}
	if len(assignment.Claims) != 1 {
		return nil, errors.New("current snapshot worker assignment must carry exactly one Claim")
	}
	member := assignment.Claims[0] //nolint:uncheckedsliceindex // len(assignment.Claims) == 1 is checked above
	claim := state.Claims[member.ClaimID]
	if claim == nil || claim.DispatchID != dispatch.DispatchID || claim.WorkID != member.WorkID || claim.Handle != member.Handle {
		return nil, errors.New("current snapshot assignment differs from its captured ledger")
	}
	claims := []WorkQueueClaimReceipt{{Handle: claim.Handle, ClaimID: claim.ClaimID, WorkID: claim.WorkID, State: claim.State}}
	return &WorkQueueAssignmentReceipt{DispatchID: dispatch.DispatchID, State: dispatch.State, Run: dispatch.Run, Claims: claims}, nil
}

// workQueueFinishIntent is one line of work-queue.finish.jsonl, written by work_queue_intents.cjs.
type workQueueFinishIntent struct {
	Version int    `json:"version"`
	Handle  string `json:"claim_handle"`
	Outcome string `json:"outcome"`
}

// currentWorkQueueFinishReceipts verifies validated finish intents against the captured assignment.
func currentWorkQueueFinishReceipts(intents []workQueueFinishIntent, snapshot *WorkQueueCurrentSnapshot) ([]WorkQueueFinishReceipt, error) {
	var receipts []WorkQueueFinishReceipt
	for index, intent := range intents {
		if !validWorkQueueReceiptID(intent.Handle) {
			return nil, fmt.Errorf("invalid current finish intent at line %d", index+1)
		}
		if snapshot == nil || snapshot.Assignment == nil ||
			!slices.ContainsFunc(snapshot.Assignment.Claims, func(c WorkQueueClaimReceipt) bool { return c.Handle == intent.Handle }) {
			return nil, errors.New("finish intent is foreign to the captured assignment")
		}
		receipts = append(receipts, WorkQueueFinishReceipt{Handle: intent.Handle, Outcome: intent.Outcome})
	}
	return receipts, nil
}

func validWorkQueueReceiptID(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsFunc(value, func(r rune) bool { return r < 32 || r == 127 })
}

func boundWorkQueueDisplay(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes) + "…"
}
