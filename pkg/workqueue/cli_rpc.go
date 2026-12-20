//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"io"
	"strconv"

	"github.com/spf13/cobra"
)

// maxRPCRequestBytes bounds one rpc request.
const maxRPCRequestBytes = 256 * 1024 * 1024

// rpcHandler serves one `work-queue rpc <op>` request of the JavaScript seam.
type rpcHandler func(ctx context.Context, runtime *runtime, request json.RawMessage) (any, error)

// rpcOps lists every rpc operation.
var rpcOps = map[string]rpcHandler{
	"adapter.project":            rpcAdapterProject,
	"claim.artifact":             rpcClaimArtifact,
	"claim.authorize":            rpcClaimAuthorize,
	"claim.context":              rpcClaimContext,
	"claim.normalize":            rpcClaimNormalize,
	"continuation.assert-budget": rpcAssertBudget,
	"control.dispatch-intent":    rpcDispatchIntent,
	"effect.append":              rpcEffectAppend,
	"effect.execute":             rpcEffectExecute,
	"effect.gate":                rpcEffectGate,
	"effect.resources":           rpcEffectResources,
	"finish.failure-note":        rpcFailureNote,
	"git.authorize-push":         rpcGitAuthorizePush,
	"memory.prepare":             rpcMemoryPrepare,
	"testing.build-ledger":       rpcBuildLedger,
	"testing.oracle":             rpcOracle,
}

// rpcErrorFields carries the extra error properties the JavaScript caller
// rethrows (e.g. a claim proof's state and suppressed flag).
type rpcErrorFields interface {
	RPCFields() map[string]any
}

type rpcError struct {
	Code       string `json:"code"`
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
			response := serveRPC(cmd.Context(), newRuntime(cmd.ErrOrStderr(), cmd.ErrOrStderr()), args[0], request)
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response)
		},
	}
}

// serveRPC answers one request: {"ok":true,"result":…} or {"ok":false,"error":{…}}.
func serveRPC(ctx context.Context, runtime *runtime, op string, request []byte) map[string]any {
	handler, ok := rpcOps[op]
	if !ok {
		return rpcFailure(&protocol.ProtocolError{Code: "rpc_unknown_operation", Message: "unknown work queue rpc operation " + strconv.Quote(op)})
	}
	if len(request) > maxRPCRequestBytes {
		return rpcFailure(&protocol.ProtocolError{Code: "resource_limit", Message: "rpc request exceeds its bounded input limit"})
	}
	result, err := handler(ctx, runtime, request)
	if err != nil {
		return rpcFailure(err)
	}
	return map[string]any{"ok": true, "result": result}
}

func rpcFailure(err error) map[string]any {
	failure := rpcError{Code: protocol.ErrorCode(err), Message: err.Error()}
	var fields rpcErrorFields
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

// genericJSON is an rpc request member decoded by decodeStrict; Present
// reports that the request carried the member (null included).
type genericJSON struct {
	Value   any
	Present bool
}

func (g *genericJSON) UnmarshalJSON(data []byte) error {
	value, err := protocol.DecodeStrict(data)
	g.Value, g.Present = value, true
	return err
}

// required is the member's value; an absent member fails as empty JSON does.
func (g genericJSON) required() (any, error) {
	if !g.Present {
		return protocol.DecodeStrict(nil)
	}
	return g.Value, nil
}
