//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/github/gh-aw/pkg/wireshape"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/spf13/cobra"
)

// maxOracleRequestBytes bounds one oracle request.
const maxOracleRequestBytes = 256 * 1024 * 1024

// StandaloneAnnotation marks a command that reads only stdin and needs no
// repository, so the work-queue command skips repository inference for it.
const StandaloneAnnotation = "workqueue.standalone"

// OracleCommand returns the hidden `work-queue oracle` command: it reads one
// request from stdin and prints {"ok":true,"result":…} or
// {"ok":false,"error":{"code","message"}}.
func OracleCommand() *cobra.Command {
	return &cobra.Command{
		Use: "oracle", Short: "Answer one spec-triangulation oracle request",
		Hidden: true, Args: cobra.NoArgs, SilenceUsage: true,
		Annotations: map[string]string{StandaloneAnnotation: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			request, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxOracleRequestBytes+1))
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(serveOracle(cmd.Context(), request))
		},
	}
}

func serveOracle(ctx context.Context, request []byte) map[string]any {
	if len(request) > maxOracleRequestBytes {
		err := protocol.QueueError("resource_limit", "oracle request exceeds its bounded input limit")
		return map[string]any{"ok": false, "error": map[string]string{"code": protocol.ErrorCode(err), "message": err.Error()}}
	}
	result, err := rpcOracle(ctx, request)
	if err != nil {
		return map[string]any{"ok": false, "error": map[string]string{"code": protocol.ErrorCode(err), "message": err.Error()}}
	}
	return map[string]any{"ok": true, "result": result}
}

// rpcOracle answers `work-queue oracle`: the Go side of the spec-triangulation
// differential. Request {"cases":[{"op","input"}]}; result {"results":[…]} in
// case order, each {"ok":true,"value"} or {"ok":false,"code"}.
func rpcOracle(ctx context.Context, request json.RawMessage) (any, error) {
	value, err := protocol.DecodeStrict(request)
	if err != nil {
		return nil, err
	}
	envelope, ok := value.(map[string]any)
	if !ok {
		return nil, protocol.QueueError("request_invalid", "oracle request must be an object")
	}
	cases, ok := envelope["cases"].([]any)
	if !ok {
		return nil, protocol.QueueError("request_invalid", "oracle request needs a cases array")
	}
	results := make([]any, len(cases))
	for index, entry := range cases {
		testCase, _ := entry.(map[string]any)
		op, _ := testCase["op"].(string)
		results[index] = oracleCase(ctx, op, testCase["input"])
	}
	return map[string]any{"results": results}, nil
}

func oracleCase(ctx context.Context, op string, input any) map[string]any {
	var (
		value any
		err   error
	)
	switch op {
	case "shapes":
		value, err = oracleShapes()
	case "canonical":
		value, err = oracleCanonical(input)
	case "replay":
		var replay parityInput
		if err = oracleDecode(input, &replay); err == nil {
			// Transactions stay generic values, as replay reads them from the ledger.
			fields, _ := input.(map[string]any)
			replay.Transactions, _ = fields["transactions"].([]any)
			value, err = oracleReplay(replay)
		}
	case "trace":
		value, err = oracleTrace(ctx, input)
	default:
		return map[string]any{"ok": false, "code": "oracle_unknown_operation"}
	}
	if err != nil {
		return map[string]any{"ok": false, "code": oracleErrorKey(err)}
	}
	return map[string]any{"ok": true, "value": value}
}

// oracleErrorKey is the protocol code of err, or its message without one.
func oracleErrorKey(err error) string {
	if code := protocol.ErrorCode(err); code != "" {
		return code
	}
	return err.Error()
}

// oracleDecode converts a generic value into a wire struct.
func oracleDecode(value any, target any) error {
	data, err := protocol.MarshalJSON(value)
	if err != nil {
		return err
	}
	return decodeRPC(data, target)
}

func oracleShapes() (any, error) {
	records := map[string]any{}
	types := protocol.WireTypes()
	types["ProjectionRecord"] = reflect.TypeFor[protocol.ProjectionRecord]()
	for name, wireType := range types {
		if name == "Dependency" {
			continue // the decoded union, not a closed record
		}
		shape, err := wireshape.Infer(wireType)
		if err != nil {
			return nil, err
		}
		records[name] = map[string]any{"required": nonNil(shape.Required), "optional": nonNil(shape.Optional)}
	}
	return map[string]any{
		"version":       protocol.Version,
		"fileName":      protocol.FileName,
		"defaultBranch": protocol.DefaultBranch,
		"limits": map[string]any{
			"payloadBytes":             protocol.PayloadBytes,
			"operationsPerCommit":      protocol.OperationsPerCommit,
			"graphNodes":               protocol.GraphNodes,
			"predecessors":             protocol.Predecessors,
			"assignmentBytes":          protocol.AssignmentBytes,
			"effectsBytes":             protocol.EffectsBytes,
			"ledgerBytes":              protocol.LedgerBytes,
			"checkpointAfterLines":     protocol.CheckpointAfterLines,
			"maxPendingWork":           protocol.MaxPendingWork,
			"retainedRequests":         protocol.RetainedRequests,
			"casAttempts":              protocol.CasAttempts,
			"deadlineMinutesMax":       protocol.DeadlineMinutesMax,
			"continuationMessageBytes": protocol.ContinuationMessageBytes,
			"continuationRemainingMax": protocol.ContinuationRemainingMax,
			"steerMessageBytes":        protocol.SteerMessageBytes,
			"steerMessages":            protocol.SteerMessages,
			"cancellationMessageBytes": protocol.CancellationMessageBytes,
			"maxSafeInteger":           int64(protocol.MaxSafeInteger),
		},
		"enums": map[string]any{
			"Role":                    protocol.Roles,
			"ClaimCancellationReason": protocol.ClaimCancellationReasons,
			"WorkCancellationReason":  protocol.WorkCancellationReasons,
			"ReleaseReason":           protocol.ReleaseReasons,
			"IssueCondition":          protocol.IssueConditions,
			"PullRequestCondition":    protocol.PullRequestConditions,
			"ObservationState":        protocol.ObservationStates,
			"ContinuationRoute":       protocol.ContinuationRoutes,
			"RequestKind":             tableKinds(protocol.RequestKinds, protocol.RequestKindTable),
			"OperationKind":           tableKinds(protocol.OperationKinds, protocol.OperationKindTable),
		},
		"records": records,
	}, nil
}

// tableKinds lists the kinds replay implements: the declared order of those in
// table, then any table kind the declaration lacks.
func tableKinds[V any](declared []string, table map[string]V) []string {
	kinds := []string{}
	for _, kind := range declared {
		if _, ok := table[kind]; ok {
			kinds = append(kinds, kind)
		}
	}
	extra := []string{}
	for kind := range table {
		if !slices.Contains(declared, kind) {
			extra = append(extra, kind)
		}
	}
	sort.Strings(extra)
	return append(kinds, extra...)
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func oracleCanonical(input any) (any, error) {
	var request struct {
		Text string `json:"text"`
	}
	if err := oracleDecode(input, &request); err != nil {
		return nil, err
	}
	canonical, err := protocol.Canonical([]byte(request.Text))
	if err != nil {
		return nil, err
	}
	return map[string]any{"canonical": string(canonical)}, nil
}

// parityInput is the input of the oracle "replay" op.
type parityInput struct {
	Transactions []any                        `json:"transactions"`
	Parameters   *protocol.DispatchParameters `json:"parameters,omitempty"`
	RequestID    string                       `json:"request_id,omitempty"`
	// Checkpoint, when set, also builds the replayed projection's Checkpoint commit as this actor.
	Checkpoint *protocol.Actor `json:"checkpoint,omitempty"`
	label      string
	// group names the golden line that digests this input's result.
	group string
}

// oracleReplay is the oracle "replay" op: {state, canonical, decision?,
// checkpoint?}, or {error: code} for a rejected ledger. A rejection without a
// protocol code is an error.
func oracleReplay(input parityInput) (any, error) {
	state, err := protocol.ReplayValues(input.Transactions)
	if err != nil {
		code := protocol.ErrorCode(err)
		if code == "" {
			return nil, err
		}
		return map[string]any{"error": code}, nil
	}
	projection, err := protocol.SerializeProjection(state)
	if err != nil {
		return nil, err
	}
	wire, err := protocol.SerializeTransactions(state.Transactions)
	if err != nil {
		return nil, err
	}
	output := map[string]any{"state": json.RawMessage(projection), "canonical": string(wire)}
	if input.Parameters != nil {
		decision, err := protocol.PlanDispatch(state, *input.Parameters, input.RequestID)
		if err != nil {
			return nil, err
		}
		output["decision"] = decision
	}
	if input.Checkpoint != nil {
		checkpoint, err := protocol.CheckpointCommit(state, *input.Checkpoint, 1)
		if err != nil {
			return nil, err
		}
		output["checkpoint"] = checkpoint
	}
	return output, nil
}

// oracleTraceInput is the input of the oracle "trace" op.
type oracleTraceInput struct {
	Repository string `json:"repository"`
	Attempts   struct {
		Default int            `json:"default"`
		Pools   map[string]int `json:"pools"`
	} `json:"attempts"`
	PendingLimit int               `json:"pending_limit"`
	Steps        []json.RawMessage `json:"steps"`
}

// oracleStep is one ledger step of a trace; fields not used by its op are empty.
type oracleStep struct {
	Op        string         `json:"op"`
	Actor     protocol.Actor `json:"actor"`
	At        int64          `json:"at"`
	Conflicts int            `json:"conflicts"`
	Ambiguous bool           `json:"ambiguous"`

	Request       *protocol.NewWorkRequest        `json:"request"`
	Works         []any                           `json:"works"`
	Parameters    protocol.DispatchParameters     `json:"parameters"`
	Observations  []protocol.ObservationOperation `json:"observations"`
	Slot          int                             `json:"slot"`
	RunID         string                          `json:"run_id"`
	Revision      string                          `json:"revision"`
	Failed        bool                            `json:"failed"`
	RunAttempt    int                             `json:"run_attempt"`
	Outcome       string                          `json:"outcome"`
	Effects       []any                           `json:"effects"`
	Note          string                          `json:"note"`
	Continuation  *protocol.WorkContinuation      `json:"continuation"`
	Reason        string                          `json:"reason"`
	WorkIDs       []string                        `json:"work_ids"`
	AvailableOnly bool                            `json:"available_only"`
	Pool          string                          `json:"pool"`
	Now           int64                           `json:"now"`
	MinimumLines  int                             `json:"minimum_lines"`
}

// oracleTrace drives one in-memory queue branch through a trace of ledger steps.
// A failed step leaves the ledger unchanged and does not stop the trace.
func oracleTrace(ctx context.Context, value any) (any, error) {
	var input oracleTraceInput
	if err := oracleDecode(value, &input); err != nil {
		return nil, err
	}
	attempts := protocol.MaxAttempts{Default: input.Attempts.Default, Pools: input.Attempts.Pools}
	store := newMemoryLedgerStore()
	at := int64(0)
	branch := Branch{
		Remote: input.Repository, Name: protocol.DefaultBranch, Host: "github.com", store: store,
		clock:  func() time.Time { return time.UnixMilli(at) },
		getenv: func(string) string { return "" },
	}
	slots := []string{}
	dispatchID := func(slot int) string {
		if slot >= 1 && slot <= len(slots) {
			return slots[slot-1]
		}
		return "slot:" + strconv.Itoa(slot)
	}
	results := make([]any, 0, len(input.Steps))
	for _, raw := range input.Steps {
		var step oracleStep
		if err := decodeRPC(raw, &step); err != nil {
			return nil, err
		}
		at = step.At
		store.conflicts, store.ambiguousOnce = step.Conflicts, step.Ambiguous
		before := store.headSHA
		publication, minted, err := oracleRunStep(ctx, branch, step, attempts, input.PendingLimit, dispatchID)
		store.conflicts, store.ambiguousOnce = 0, false
		state, stateErr := oracleState(ctx, branch)
		if stateErr != nil {
			return nil, stateErr
		}
		if err != nil {
			results = append(results, map[string]any{"ok": false, "code": oracleErrorKey(err), "state": state})
			continue
		}
		slots = append(slots, minted...)
		result := map[string]any{"ok": true, "committed": publication.Committed, "recovered": publication.Recovered, "commit_id": publication.CommitID, "dispatches": nonNil(minted), "state": state}
		if step.Op == "garbage" || step.Op == "checkpoint" {
			result["committed"], result["recovered"], result["commit_id"] = store.headSHA != before, false, ""
		}
		results = append(results, result)
	}
	ledger := ""
	if store.headSHA != "" {
		ledger = string(store.commits[store.headSHA].data)
	}
	return map[string]any{"steps": results, "ledger": ledger}, nil
}

// oracleRunStep executes one trace step; minted lists the Dispatches a dispatch_next reserved.
func oracleRunStep(ctx context.Context, branch Branch, step oracleStep, attempts protocol.MaxAttempts, pendingLimit int, dispatchID func(int) string) (Publication, []string, error) {
	actor := step.Actor
	switch step.Op {
	case "submit_work":
		if step.Request == nil {
			return Publication{}, nil, protocol.QueueError("request_invalid", "submit_work needs a request")
		}
		publication, err := branch.SubmitWork(ctx, actor, *step.Request)
		return publication, nil, err
	case "submit":
		works, err := protocol.MarshalJSON(step.Works)
		if err != nil {
			return Publication{}, nil, err
		}
		publication, err := branch.SubmitGraph(ctx, actor, works)
		return publication, nil, err
	case "dispatch_next":
		observations := step.Observations
		publication, err := branch.Publish(ctx, actor, "dispatch_next", step.Parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
			return protocol.PlanDispatchWithObservations(state, step.Parameters, request.ID, observations)
		})
		if err != nil {
			return Publication{}, nil, err
		}
		// Replay reserves a Dispatch per Claim operation, in Decision order.
		minted := []string{}
		if publication.Commit != nil {
			for _, raw := range publication.Commit.Operations {
				var operation struct {
					Kind       string `json:"kind"`
					DispatchID string `json:"dispatch_id"`
				}
				if json.Unmarshal(raw, &operation) == nil && operation.Kind == "Claim" {
					minted = append(minted, operation.DispatchID)
				}
			}
		}
		return publication, minted, nil
	case "launch":
		id := dispatchID(step.Slot)
		var launch *protocol.LaunchRecord
		if !step.Failed {
			launch = &protocol.LaunchRecord{RunID: step.RunID, Revision: step.Revision}
		}
		publication, err := branch.Publish(ctx, actor, "launch", protocol.DispatchIDParameters{DispatchID: id}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
			return protocol.LaunchOperations(state, id, launch, attempts)
		})
		return publication, nil, err
	case "bind":
		id := dispatchID(step.Slot)
		run := protocol.RunBinding{RunID: step.RunID, RunAttempt: step.RunAttempt}
		publication, err := branch.Publish(ctx, actor, "bind", protocol.DispatchIDParameters{DispatchID: id}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
			return protocol.BindOperations(state, id, run), nil
		})
		return publication, nil, err
	case "finish":
		id := dispatchID(step.Slot)
		publication, err := branch.Publish(ctx, actor, "finish", protocol.DispatchIDParameters{DispatchID: id}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
			intent := protocol.FinishIntent{Completed: step.Outcome == "completed", Effects: step.Effects, Note: step.Note, PendingLimit: pendingLimit}
			if step.Continuation != nil {
				if dispatch := state.Dispatches[id]; dispatch != nil {
					if claim := state.OpenClaim(dispatch); claim != nil {
						successor, err := protocol.ContinuationChild(state.Works[claim.WorkID].WorkDefinition, *step.Continuation, nil)
						if err != nil {
							return nil, err
						}
						intent.Successor = &successor
					}
				}
			}
			return protocol.FinishOperations(state, id, intent, attempts)
		})
		return publication, nil, err
	case "release":
		id := dispatchID(step.Slot)
		publication, err := branch.Publish(ctx, actor, "release", protocol.ReleaseParameters{DispatchID: id, Reason: step.Reason}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
			return protocol.ReleaseOperations(state, id, step.Reason, attempts), nil
		})
		return publication, nil, err
	case "cancel_work":
		publication, err := branch.CancelWork(ctx, actor, step.WorkIDs, step.Reason, step.AvailableOnly)
		return publication, nil, err
	case "garbage":
		_, err := collectGarbageWith(ctx, queue{Branch: branch, Actor: actor}, step.Pool, step.Now)
		return Publication{}, nil, err
	case "checkpoint":
		_, err := branch.CheckpointWith(ctx, actor, step.MinimumLines, nil)
		return Publication{}, nil, err
	default:
		return Publication{}, nil, protocol.QueueError("oracle_unknown_step", "unknown trace step %s", strconv.Quote(step.Op))
	}
}

// oracleState is the serialized projection of the branch head.
func oracleState(ctx context.Context, branch Branch) (string, error) {
	snapshot, err := branch.Read(ctx)
	if err != nil {
		return "", err
	}
	data, err := protocol.SerializeProjection(snapshot.State)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// decodeRPC strictly decodes a request into target.
func decodeRPC(request json.RawMessage, target any) error {
	if _, err := protocol.DecodeStrict(request); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(request))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return protocol.QueueError("request_invalid", "invalid rpc request: %v", err)
	}
	return nil
}
