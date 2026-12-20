//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"errors"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"maps"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestCliRunStepFailure(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetContext(context.Background())
	err := runStep(cmd, stepSpec{name: "boom", run: func(context.Context, *runtime, *cobra.Command) error {
		return errors.New("it broke")
	}})
	var exit *ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 1, exit.Code)
	require.Contains(t, errOut.String()+out.String(), "::error::it broke")
}

func TestCliFinishRequireAssignment(t *testing.T) {
	t.Setenv("GITHUB_EVENT_PATH", "")
	var output bytes.Buffer
	cmd := stepCommand()
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs([]string{"finish", "--require-assignment"})
	require.Error(t, cmd.Execute())
	require.Contains(t, output.String(), "work_queue_assignment_required")

	cmd = stepCommand()
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"finish"})
	require.NoError(t, cmd.Execute())
}

func TestCliServeRPCFailures(t *testing.T) {
	t.Parallel()
	rt := newRuntime(&bytes.Buffer{}, &bytes.Buffer{})
	cases := []struct {
		name    string
		op      string
		request []byte
		code    string
	}{
		{"unknown op", "no.such-op", []byte(`{}`), "rpc_unknown_operation"},
		{"oversize", "claim.normalize", make([]byte, maxRPCRequestBytes+1), "resource_limit"},
		{"malformed", "control.dispatch-intent", []byte(`{"staged":"yes"}`), "request_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := serveRPC(context.Background(), rt, tc.op, tc.request)
			require.Equal(t, false, response["ok"])
			failure, ok := response["error"].(rpcError)
			require.True(t, ok)
			require.Equal(t, tc.code, failure.Code, failure.Message)
		})
	}
}

func TestCliRPCFailureClaimDenied(t *testing.T) {
	t.Parallel()
	err := &claimDeniedError{messageError: messageError{protocol.ProtocolError{Code: "claim_denied", Message: "denied"}}, State: "stale", Suppressed: true}
	response := rpcFailure(err)
	suppressed := true
	require.Equal(t, map[string]any{"ok": false, "error": rpcError{Code: "claim_denied", Message: "denied", State: "stale", Suppressed: &suppressed}}, response)
}

func TestCliRPCOpsMatchJavaScriptCallers(t *testing.T) {
	t.Parallel()
	// Ops named by actions/setup/js/work_queue_client.cjs and work_queue_client.test_helpers.cjs,
	// plus testing.oracle, the Go side of the spec-triangulation harness.
	want := []string{
		"adapter.project", "claim.artifact", "claim.authorize", "claim.context", "claim.normalize",
		"continuation.assert-budget", "control.dispatch-intent", "effect.append", "effect.execute",
		"effect.gate", "effect.resources", "finish.failure-note", "git.authorize-push",
		"memory.prepare", "testing.build-ledger", "testing.oracle",
	}
	require.Equal(t, want, slices.Sorted(maps.Keys(rpcOps)))
}
