//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"github.com/github/gh-aw/pkg/workqueue/protocol"

	"github.com/spf13/cobra"
)

// Commands and rpc operations of the worker lifecycle: activation snapshot,
// finish, termination, maintenance, conclusion summary and the MCP server.

// rpcFailureNote stages {claim_handle, messages, file?} as a failure note.
func rpcFailureNote(_ context.Context, runtime *runtime, request json.RawMessage) (any, error) {
	var input struct {
		ClaimHandle *string     `json:"claim_handle"`
		Messages    genericJSON `json:"messages"`
		File        string      `json:"file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	list, ok := input.Messages.Value.([]any)
	if input.ClaimHandle == nil || !ok {
		return nil, protocol.QueueError("request_invalid", "finish.failure-note requires claim_handle and messages")
	}
	staged, err := stageFailureNote(*input.ClaimHandle, list, cmp.Or(input.File, failureNotesPath(runtime.Env)))
	return map[string]bool{"staged": staged}, err
}

// rpcAssertBudget checks {payload, continuation} against the Work payload bound.
func rpcAssertBudget(_ context.Context, _ *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Payload      genericJSON `json:"payload"`
		Continuation genericJSON `json:"continuation"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	return nil, assertContinuationBudget(input.Payload.Value, input.Continuation.Value)
}

// snapshotShowCommand is `work-queue snapshot show`: the activation snapshot
// with its replayed projection as JSON.
func snapshotShowCommand() *cobra.Command {
	command := &cobra.Command{Use: "snapshot", Short: "Inspect the activation snapshot of this job", Args: cobra.NoArgs}
	show := &cobra.Command{
		Use: "show", Short: "Print the activation snapshot and its replayed projection as JSON",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, _ := cmd.Flags().GetString("path")
			runtime := newRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr())
			snapshot, err := loadActivationSnapshot(runtime.Env, path)
			if err != nil {
				return err
			}
			projection, err := protocol.SerializeProjection(snapshot.projection)
			if err != nil {
				return err
			}
			var sha, worker any
			if snapshot.envelope.SHA != nil {
				sha = *snapshot.envelope.SHA
			}
			if snapshot.envelope.Worker != nil {
				worker = snapshot.envelope.Worker
			}
			output, err := json.Marshal(map[string]any{"version": protocol.Version, "sha": sha, "role": snapshot.envelope.Role, "worker": worker, "projection": json.RawMessage(projection), "stats": snapshot.projection.Stats})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(output))
			return err
		},
	}
	show.Flags().String("path", "", "Snapshot file (default: GH_AW_WORK_QUEUE_SNAPSHOT or "+defaultSnapshotPath+")")
	command.AddCommand(show)
	return command
}
