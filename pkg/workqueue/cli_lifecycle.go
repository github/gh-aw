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

	registerRPC("runtime.resolve", rpcRuntimeResolve)
	registerRPC("finish.failure-note", rpcFailureNote)
	registerRPC("continuation.available-depth", rpcAvailableDepth)
	registerRPC("continuation.collect-routed-request", rpcCollectRoutedRequest)
	registerRPC("continuation.message-digest", rpcMessageDigest)
	registerRPC("continuation.parse-evidence", rpcParseEvidence)
	registerRPC("continuation.read-bound-agent-output", rpcReadBoundAgentOutput)
	registerRPC("continuation.sanitize-message", rpcSanitizeMessage)
	registerRPC("continuation.assert-budget", rpcAssertBudget)
}

// decodeRPCObject strictly decodes a request object.
func decodeRPCObject(request json.RawMessage) (object, error) {
	value, err := decodeStrict(request)
	if err != nil {
		return nil, err
	}
	record, ok := value.(object)
	if !ok {
		return nil, queueError("request_invalid", "rpc request must be an object")
	}
	return record, nil
}

// rpcRuntimeResolve resolves {payload, role?, require_assignment?} to {role, assignment}.
func rpcRuntimeResolve(_ context.Context, runtime *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	payload, _ := input["payload"].(object)
	role, present := input["role"]
	if !present {
		value, set := runtime.LookupEnv("GH_AW_WORK_QUEUE_ROLE")
		if set && value == "" {
			return nil, typeError("work_queue_runtime_role_invalid")
		}
		role = value
	}
	text, ok := role.(string)
	if !ok || (present && text == "") {
		return nil, typeError("work_queue_runtime_role_invalid")
	}
	require, _ := input["require_assignment"].(bool)
	return ResolveWorkQueueRuntime(payload, text, require)
}

// rpcFailureNote stages {claim_handle, messages, file?} as a failure note.
func rpcFailureNote(_ context.Context, runtime *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	handle, ok := input["claim_handle"].(string)
	messages, listOK := input["messages"].([]any)
	if !ok || !listOK {
		return nil, queueError("request_invalid", "finish.failure-note requires claim_handle and messages")
	}
	file, _ := input["file"].(string)
	if file == "" {
		file = failureNotesPath(runtime.Env)
	}
	staged, err := stageFailureNote(handle, messages, file)
	return map[string]bool{"staged": staged}, err
}

func rpcAvailableDepth(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	inbound, present := input["inbound_remaining"]
	return availableDepth(input["compiled_max_depth"], inbound, present)
}

func rpcCollectRoutedRequest(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	assignment, present := input["assignment"]
	routed, err := collectRoutedRequest(input["items"], assignment, present)
	if err != nil || routed == nil {
		return nil, err
	}
	return routed, nil
}

func rpcMessageDigest(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	return continuationMessageDigest(input["message"])
}

func rpcParseEvidence(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	return parseContinuationEvidence(input["value"])
}

func rpcReadBoundAgentOutput(_ context.Context, runtime *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	path, ok := input["path"].(string)
	if !ok {
		path = runtime.Getenv("GH_AW_AGENT_OUTPUT")
	}
	evidence, present := input["evidence"]
	if !present {
		evidence = runtime.Getenv("GH_AW_CONTINUATION_EVIDENCE")
	}
	output, sha256, err := readBoundAgentOutput(runtime.Env, path, evidence)
	if err != nil {
		return nil, err
	}
	return object{"output": output, "sha256": sha256}, nil
}

func rpcSanitizeMessage(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	message, ok := input["message"].(string)
	if !ok {
		return "", nil
	}
	return sanitizeContinuationMessage(message), nil
}

func rpcAssertBudget(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	input, err := decodeRPCObject(request)
	if err != nil {
		return nil, err
	}
	return nil, assertContinuationBudget(input["payload"], input["continuation"])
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
			runtime := NewRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr())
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
	show.Flags().String("path", "", "Snapshot file (default: GH_AW_WORK_QUEUE_SNAPSHOT or "+DefaultSnapshotPath+")")
	command.AddCommand(show)
	return command
}
