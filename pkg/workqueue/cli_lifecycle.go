//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

// Commands and rpc operations of the worker lifecycle: activation snapshot,
// finish, termination, maintenance, conclusion summary and the MCP server.

func init() {
	registerStep(stepSpec{name: "snapshot", short: "Bind this run's Dispatch and write the activation snapshot",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().Bool("require-assignment", false, "Require a work_queue_assignment (worker runs)")
			cmd.Flags().String("visible-work-ids-file", "", "JSON array of the Work IDs the snapshot exposes")
		},
		run: runSnapshotStep})
	registerStep(stepSpec{name: "finish", short: "Publish the finish commit of this run's Claim", run: runFinishStep})
	registerStep(stepSpec{name: "terminate", short: "Release this worker run's Dispatch when it still holds an open Claim", run: runTerminateStep})
	registerStep(stepSpec{name: "maintain", short: "Release abandoned Dispatches and checkpoint the ledger",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().Bool("project-issues", false, "Project queue state onto Issues afterwards")
		},
		run: runMaintainStep})
	registerStep(stepSpec{name: "summary", short: "Summarize queue activity since the activation snapshot",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().String("snapshot", "", "Activation snapshot file")
		},
		run: runSummaryStep})

	registerRPC("finish.failure-note", rpcFailureNote)
	registerRPC("continuation.assert-budget", rpcAssertBudget)
}

// rpcFailureNote stages {claim_handle, messages, file?} as a failure note.
func rpcFailureNote(_ context.Context, runtime *runtime, request json.RawMessage) (any, error) {
	var input struct {
		ClaimHandle *string         `json:"claim_handle"`
		Messages    json.RawMessage `json:"messages"`
		File        string          `json:"file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	messages, _, err := decodeGeneric(input.Messages)
	if err != nil {
		return nil, err
	}
	list, ok := messages.([]any)
	if input.ClaimHandle == nil || !ok {
		return nil, queueError("request_invalid", "finish.failure-note requires claim_handle and messages")
	}
	file := input.File
	if file == "" {
		file = failureNotesPath(runtime.Env)
	}
	staged, err := stageFailureNote(*input.ClaimHandle, list, file)
	return map[string]bool{"staged": staged}, err
}

// rpcAssertBudget checks {payload, continuation} against the Work payload bound.
func rpcAssertBudget(_ context.Context, _ *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Payload      json.RawMessage `json:"payload"`
		Continuation json.RawMessage `json:"continuation"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	payload, _, err := decodeGeneric(input.Payload)
	if err != nil {
		return nil, err
	}
	continuation, _, err := decodeGeneric(input.Continuation)
	if err != nil {
		return nil, err
	}
	return nil, assertContinuationBudget(payload, continuation)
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
			projection, err := SerializeProjection(snapshot.projection)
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
			output, err := json.Marshal(map[string]any{"version": Version, "sha": sha, "role": snapshot.envelope.Role, "worker": worker, "projection": json.RawMessage(projection), "stats": snapshot.projection.Stats})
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
