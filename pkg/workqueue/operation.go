package workqueue

import (
	"encoding/json"
	"slices"
)

// operationKind is the strategy of one ledger operation kind: its closed field
// set, the actor roles that may write it, its field rules and how replay
// applies it to the projection.
type operationKind struct {
	shape    shape
	roles    []string
	validate func(operation object) error                                                               // nil when the kind has no field rules
	apply    func(state *Projection, operation Operation, commit QueueCommit, ordinal, index int) error // nil for Checkpoint
}

var operationKinds = map[string]operationKind{
	"Work": {
		shape: workShape, roles: []string{"producer", "dispatcher", "administrator", "worker"},
		validate: validateWorkOperation, apply: applyWork,
	},
	"Observation": {
		shape: shapeOf[ObservationOperation](), roles: []string{"dispatcher", "administrator"},
		validate: validateObservationValue, apply: applyObservation,
	},
	"Claim": {
		shape: shapeOf[ClaimOperation](), roles: []string{"dispatcher", "administrator"},
		apply: applyAs((*Projection).applyClaim),
	},
	"Dispatch": {
		shape: shapeOf[DispatchOperation](), roles: []string{"dispatcher", "administrator"},
		validate: validateDispatchOperation, apply: applyAs((*Projection).applyDispatch),
	},
	"Bound": {
		shape: shapeOf[BoundOperation](), roles: []string{"worker"},
		validate: validateBoundOperation, apply: applyAs((*Projection).applyBound),
	},
	"Completion": {
		shape: shapeOf[CompletionOperation](), roles: []string{"worker"},
		validate: validateCompletionOperation, apply: applyAs((*Projection).applyCompletion),
	},
	"ClaimCancellation": {
		shape: shapeOf[claimCancellationOperation](), roles: []string{"worker"},
		validate: validateClaimCancellationOperation, apply: applyAs((*Projection).applyClaimCancellation),
	},
	"WorkCancellation": {
		shape: shapeOf[WorkCancellationOperation](), roles: []string{"producer", "administrator", "reconciler", "worker", "dispatcher"},
		validate: validateWorkCancellationOperation, apply: applyAs((*Projection).applyWorkCancellation),
	},
	"Release": {
		shape: shapeOf[ReleaseOperation](), roles: []string{"dispatcher", "reconciler", "administrator"},
		validate: validateReleaseOperation, apply: applyAs((*Projection).applyRelease),
	},
	"Checkpoint": {
		shape: shapeOf[CheckpointOperation](), roles: []string{"administrator", "reconciler"},
		validate: validateCheckpointOperation,
	},
	"TrackerLink": {
		shape: shapeOf[TrackerLinkOperation](), roles: []string{"projector"},
		validate: validateTrackerLinkOperation, apply: applyAs((*Projection).applyTrackerLink),
	},
	"TrackerUpdate": {
		shape: shapeOf[trackerUpdateOperation](), roles: []string{"projector"},
		apply: applyAs((*Projection).applyTrackerUpdate),
	},
	"WorkSteer": {
		shape: shapeOf[workSteerOperation](), roles: []string{"projector"},
		validate: validateWorkSteerOperation, apply: applyAs((*Projection).applyWorkSteer),
	},
}

// applyAs decodes an operation into T and applies it with method.
func applyAs[T any](method func(*Projection, T, QueueCommit) error) func(*Projection, Operation, QueueCommit, int, int) error {
	return func(state *Projection, operation Operation, commit QueueCommit, _, _ int) error {
		var typed T
		if err := json.Unmarshal(operation, &typed); err != nil {
			return err
		}
		return method(state, typed, commit)
	}
}

func validateWorkOperation(operation object) error {
	_, err := validateWorkValue(operation)
	return err
}

func validateDispatchOperation(operation object) error {
	if operation["state"] != "started" {
		return queueError("request_invalid", "a Dispatch operation records only the started launch")
	}
	if _, err := decimal(operation["run_id"], "launched run ID", "request_invalid"); err != nil {
		return err
	}
	if revision, named := operation["revision"].(string); !named || !revisionPattern.MatchString(revision) {
		return queueError("request_invalid", "a started Dispatch records the launched run's full commit revision")
	}
	return nil
}

func validateBoundOperation(operation object) error {
	if _, err := decimal(operation["run_id"], "bound run ID", "request_invalid"); err != nil {
		return err
	}
	_, err := integer(operation["run_attempt"], 1, 4096, "bound run attempt")
	return err
}

func validateCompletionOperation(operation object) error {
	effects, isArray := operation["effects"].([]any)
	if !isArray || slices.ContainsFunc(effects, func(effect any) bool { return !plainObject(effect) }) {
		return queueError("request_invalid", "Completion effects must be an array of objects")
	}
	return boundedBytes(effects, effectsBytes, "Completion effects")
}

func validateClaimCancellationOperation(operation object) error {
	if _, err := oneOf(operation["reason"], claimCancellationReasons, "ClaimCancellation"); err != nil {
		return err
	}
	if has(operation, "message") {
		return validateCancellationMessage(operation["message"])
	}
	return nil
}

func validateWorkCancellationOperation(operation object) error {
	_, err := oneOf(operation["reason"], WorkCancellationReasons, "WorkCancellation")
	return err
}

func validateReleaseOperation(operation object) error {
	_, err := oneOf(operation["reason"], ReleaseReasons, "Release")
	return err
}

func validateCheckpointOperation(operation object) error {
	if !plainObject(operation["state"]) {
		return queueError("checkpoint_invalid", "checkpoint requires a projection state object")
	}
	return nil
}

func validateTrackerLinkOperation(operation object) error {
	_, err := validateTrackerValue(operation["tracker"])
	return err
}

func validateWorkSteerOperation(operation object) error {
	return validateSteerMessage(operation["message"])
}
