//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/spf13/cobra"
)

// maxRPCRequestBytes bounds one rpc request.
const maxRPCRequestBytes = 256 * 1024 * 1024

// rpcHandler serves one `work-queue rpc <op>` request of the JavaScript seam.
type rpcHandler func(ctx context.Context, runtime *Runtime, request json.RawMessage) (any, error)

// rpcOps lists every rpc operation; each component registers its own in init.
var rpcOps = map[string]rpcHandler{
	"testing.build-ledger": rpcBuildLedger,
}

func registerRPC(op string, handler rpcHandler) { rpcOps[op] = handler }

// RPCErrorFields carries the extra error properties the JavaScript caller
// rethrows (e.g. a claim proof's state and suppressed flag).
type RPCErrorFields interface {
	RPCFields() map[string]any
}

type rpcError struct {
	Code       string `json:"code"`
	Name       string `json:"name,omitempty"`
	Message    string `json:"message"`
	State      string `json:"state,omitempty"`
	Suppressed *bool  `json:"suppressed,omitempty"`
}

func rpcCommand() *cobra.Command {
	return &cobra.Command{
		Use: "rpc <op>", Short: "Serve one JavaScript runtime request (GitHub Actions only)",
		Hidden: true, Args: cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxRPCRequestBytes+1))
			if err != nil {
				return err
			}
			response := serveRPC(cmd.Context(), NewRuntime(cmd.ErrOrStderr(), cmd.ErrOrStderr()), args[0], request)
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response)
		},
	}
}

// serveRPC answers one request: {"ok":true,"result":…} or {"ok":false,"error":{…}}.
func serveRPC(ctx context.Context, runtime *Runtime, op string, request []byte) map[string]any {
	handler, ok := rpcOps[op]
	if !ok {
		return rpcFailure(&ProtocolError{Code: "rpc_unknown_operation", Message: "unknown work queue rpc operation " + quoteASCII(op)})
	}
	if len(request) > maxRPCRequestBytes {
		return rpcFailure(&ProtocolError{Code: "resource_limit", Message: "rpc request exceeds its bounded input limit"})
	}
	result, err := handler(ctx, runtime, request)
	if err != nil {
		return rpcFailure(err)
	}
	return map[string]any{"ok": true, "result": result}
}

func rpcFailure(err error) map[string]any {
	failure := rpcError{Code: ErrorCode(err), Message: err.Error()}
	var script *ScriptError
	if errors.As(err, &script) {
		failure.Name = script.Name
	}
	var fields RPCErrorFields
	if errors.As(err, &fields) {
		extra := fields.RPCFields()
		if state, ok := extra["state"].(string); ok {
			failure.State = state
		}
		if suppressed, ok := extra["suppressed"].(bool); ok {
			failure.Suppressed = &suppressed
		}
	}
	return map[string]any{"ok": false, "error": failure}
}

// decodeRPC strictly decodes a request into target.
func decodeRPC(request json.RawMessage, target any) error {
	if _, err := decodeStrict(request); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(request))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return queueError("request_invalid", "invalid rpc request: %v", err)
	}
	return nil
}

// buildLedgerStep is one commit of testing.build-ledger: a request with explicit
// operations, or a planned dispatch_next when plan is set.
type buildLedgerStep struct {
	Actor      Actor             `json:"actor"`
	Kind       string            `json:"kind"`
	Parameters json.RawMessage   `json:"parameters"`
	Operations []json.RawMessage `json:"operations"`
	Plan       bool              `json:"plan"`
	At         int64             `json:"at"`
}

// rpcBuildLedger builds a valid ledger in memory for JavaScript tests.
func rpcBuildLedger(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Ledger string            `json:"ledger"`
		Steps  []buildLedgerStep `json:"steps"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	state := NewProjection()
	if input.Ledger != "" {
		var err error
		if state, err = ReplayLedger([]byte(input.Ledger)); err != nil {
			return nil, err
		}
	}
	ledger := []byte(input.Ledger)
	commits := []QueueCommit{}
	dispatches := [][]string{}
	for _, step := range input.Steps {
		request, err := NewRequest(step.Kind, step.Actor, json.RawMessage(step.Parameters))
		if err != nil {
			return nil, err
		}
		operations := make([]Operation, 0, len(step.Operations))
		for _, operation := range step.Operations {
			operations = append(operations, Operation(operation))
		}
		var planned []string
		if step.Plan {
			var dispatch DispatchParameters
			if err := json.Unmarshal(step.Parameters, &dispatch); err != nil {
				return nil, queueError("request_invalid", "invalid dispatch_next parameters")
			}
			decision, err := PlanDispatch(state, dispatch, request.ID)
			if err != nil {
				return nil, err
			}
			for _, claim := range decision.Operations {
				operation, err := Op(claim)
				if err != nil {
					return nil, err
				}
				operations = append(operations, operation)
			}
			planned = decision.Dispatches
		}
		commit := BuildCommit(state, step.Actor, request, operations, step.At)
		if state, err = AppendCommit(state, commit); err != nil {
			return nil, err
		}
		line, err := CanonicalValue(commit)
		if err != nil {
			return nil, err
		}
		ledger = append(append(ledger, line...), '\n')
		commits = append(commits, commit)
		if planned == nil {
			planned = []string{}
		}
		dispatches = append(dispatches, planned)
	}
	return map[string]any{"ledger": string(ledger), "commits": commits, "dispatches": dispatches}, nil
}
