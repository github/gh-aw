//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/spf13/cobra"
)

// Activation step `work_queue_snapshot` (`gh aw work-queue step snapshot`): a
// worker proves it is the run its dispatcher launched, binds its Dispatch to
// this run and captures its open Claims; other roles capture a read-only
// snapshot.

// defaultSnapshotPath is the activation snapshot of a job.
const defaultSnapshotPath = "/tmp/gh-aw/work-queue.snapshot.json"

// bindOperations binds a Dispatch with an open Claim to this run attempt; none
// when it has no open Claim or is already bound to this attempt.
func bindOperations(state Projection, dispatchID string, run RunBinding) []Operation {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil || state.OpenClaim(dispatch) == nil {
		return nil
	}
	if dispatch.State == "bound" && dispatch.Run != nil && dispatch.Run.RunID == run.RunID && dispatch.Run.RunAttempt == run.RunAttempt {
		return nil
	}
	operation, _ := Op(BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: run.RunID, RunAttempt: run.RunAttempt})
	return []Operation{operation}
}

// verifyRunProvenance checks that this run is the workflow_dispatch run the
// dispatcher recorded launching for the Dispatch, at the recorded revision.
func verifyRunProvenance(ctx context.Context, runtime *runtime, dispatch *DispatchState) error {
	runID, err := runtime.RunID()
	if err != nil {
		return err
	}
	if dispatch.Launch == nil || dispatch.Launch.RunID != runID {
		return queueError(launchUnverified, "this run is not the run the dispatcher recorded launching")
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return err
	}
	client, err := runtime.GitHub(tokenQueue)
	if err != nil {
		return err
	}
	run, err := readWorkflowRun(ctx, client, owner, repo, runID)
	if err != nil {
		return err
	}
	if _, err := verifyLaunchedRun(run, launchExpectation{Owner: owner, Repo: repo, RunID: runID, Workflow: dispatch.Workflow, Revision: dispatch.Launch.Revision}); err != nil {
		return err
	}
	if runtime.Getenv("GITHUB_SHA") != dispatch.Launch.Revision {
		return queueError(launchUnverified, "this job is not running the revision the dispatcher launched")
	}
	return nil
}

// runtimeRole is GH_AW_WORK_QUEUE_ROLE resolved against the run's assignment.
func runtimeRole(runtime *runtime, event map[string]any, requireAssignment bool) (workQueueRuntimeRole, error) {
	role, set := runtime.LookupEnv("GH_AW_WORK_QUEUE_ROLE")
	if set && role == "" {
		if _, err := readInboundWorkQueueAssignment(event); err != nil {
			return workQueueRuntimeRole{}, err
		}
		return workQueueRuntimeRole{}, plainError("work_queue_runtime_role_invalid")
	}
	return resolveWorkQueueRuntime(event, role, requireAssignment)
}

// serializeLedger is the canonical transaction log of a projection.
func serializeLedger(state Projection) (string, error) {
	if len(state.Transactions) == 0 {
		return "", nil
	}
	data, err := Serialize(state.Transactions)
	return string(data), err
}

// writeSnapshotFile writes the snapshot read-only (mode 0444).
func writeSnapshotFile(path string, encoded []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), constants.DirPermPublic); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		if err := os.Chmod(path, constants.FilePermPublic); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, encoded, constants.FilePermPublicReadOnly); err != nil {
		return err
	}
	return os.Chmod(path, constants.FilePermPublicReadOnly)
}

// readVisibleWorkIDs reads the --visible-work-ids-file JSON array of Work IDs.
func readVisibleWorkIDs(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil || ids == nil {
		return nil, plainError("work queue snapshot visibility is invalid")
	}
	return ids, nil
}

// runSnapshotStep is `work-queue step snapshot`.
func runSnapshotStep(ctx context.Context, runtime *runtime, cmd *cobra.Command) error {
	requireAssignment, _ := cmd.Flags().GetBool("require-assignment")
	visiblePath, _ := cmd.Flags().GetString("visible-work-ids-file")
	outputPath := runtime.Getenv("GH_AW_WORK_QUEUE_SNAPSHOT")
	if outputPath == "" {
		outputPath = defaultSnapshotPath
	}
	event, err := runtime.Event()
	if err != nil {
		return err
	}
	resolved, err := runtimeRole(runtime, event, requireAssignment)
	if err != nil {
		return err
	}
	queue, err := runtime.OpenQueue(resolved.Role, nil)
	if err != nil {
		return err
	}
	latest, err := queue.Preview(ctx)
	if err != nil {
		return err
	}
	var worker any
	settled := false
	if resolved.Role == "worker" {
		dispatchID := resolved.Assignment.DispatchID
		dispatch := latest.State.Dispatches[dispatchID]
		if dispatch == nil {
			return queueError("work_queue_assignment_unknown", "Dispatch %s is not in the work queue ledger", dispatchID)
		}
		if dispatch.State == "reserved" {
			return queueError(launchUnverified, "Dispatch %s has no recorded launch; this run cannot bind it", dispatchID)
		}
		if latest.State.OpenClaim(dispatch) != nil {
			if err := verifyRunProvenance(ctx, runtime, dispatch); err != nil {
				return err
			}
			if !lifecycleStaged(runtime) {
				runID, err := runtime.RunID()
				if err != nil {
					return err
				}
				runAttempt, err := runtime.RunAttempt()
				if err != nil {
					return err
				}
				run := RunBinding{RunID: runID, RunAttempt: runAttempt}
				workerQueue := queue
				workerQueue.Actor.Role = "worker"
				published, err := workerQueue.Publish(ctx, "bind", DispatchIDParameters{DispatchID: dispatchID}, func(state Projection, _ Request) ([]Operation, error) {
					return bindOperations(state, dispatchID, run), nil
				})
				if err != nil {
					return err
				}
				if published.Committed {
					if latest, err = queue.Load(ctx); err != nil {
						return err
					}
				}
			}
		}
		assignment, err := AssignmentForDispatch(latest.State, dispatchID)
		if err != nil {
			return err
		}
		settled = len(assignment.Claims) == 0
		if settled {
			runtime.Info("Work queue activation: assignment already settled for " + dispatchID)
		} else {
			worker = assignment
			runtime.Info(fmt.Sprintf("Work queue activation: %d Claim(s) of %s bound to run %s", len(assignment.Claims), dispatchID, runtime.Getenv("GITHUB_RUN_ID")))
		}
	} else {
		at := "an empty queue"
		if latest.Head != "" {
			at = latest.Head
		}
		runtime.Info(fmt.Sprintf("Work queue activation: %s snapshot at %s", resolved.Role, at))
	}
	log, err := serializeLedger(latest.State)
	if err != nil {
		return err
	}
	origin, err := runtime.Actor(resolved.Role)
	if err != nil {
		return err
	}
	var sha any
	if latest.Head != "" {
		sha = latest.Head
	}
	snapshot := snapshotDocument{Version: Version, SHA: sha, TransactionLog: log, Origin: origin, Role: resolved.Role, Worker: worker}
	if visiblePath != "" {
		ids, err := readVisibleWorkIDs(visiblePath)
		if err != nil {
			return err
		}
		snapshot.VisibleWorkIDs = &ids
	}
	encoded, err := marshalJSON(snapshot)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if len(encoded) > maxSnapshotParseBytes {
		return plainError("work queue snapshot exceeds its bounded input limit")
	}
	if err := writeSnapshotFile(outputPath, encoded); err != nil {
		return err
	}
	originJSON, err := CanonicalValue(origin)
	if err != nil {
		return err
	}
	if err := runtime.SetOutput("work_queue_origin", string(originJSON)); err != nil {
		return err
	}
	return runtime.SetOutput("work_queue_assignment_settled", strconv.FormatBool(settled))
}

// snapshotDocument is the activation snapshot, members in document order.
type snapshotDocument struct {
	Version        int       `json:"version"`
	SHA            any       `json:"sha"`
	TransactionLog string    `json:"transactionLog"`
	Origin         Actor     `json:"origin"`
	Role           string    `json:"role"`
	Worker         any       `json:"worker"`
	VisibleWorkIDs *[]string `json:"visible_work_ids,omitempty"`
}
