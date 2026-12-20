package protocol

import (
	"encoding/json"
	"slices"
)

// operationKind is the strategy of one ledger operation kind: its closed field
// set, the actor roles that may write it, its field rules and how replay
// applies it to the projection.
type operationKind struct {
	Shape    shape
	Roles    []string
	validate func(operation object) error                                                               // nil when the kind has no field rules
	apply    func(state *Projection, operation Operation, commit QueueCommit, ordinal, index int) error // nil for Checkpoint
}

var OperationKindTable = map[string]operationKind{
	"Work": {
		Shape: WorkShape, Roles: []string{"producer", "dispatcher", "administrator", "worker"},
		validate: validateWorkOperation, apply: applyWork,
	},
	"Observation": {
		Shape: shapeOf[ObservationOperation](), Roles: []string{"dispatcher", "administrator"},
		validate: validateObservationValue, apply: applyObservation,
	},
	"Claim": {
		Shape: shapeOf[ClaimOperation](), Roles: []string{"dispatcher", "administrator"},
		apply: applyAs((*Projection).applyClaim),
	},
	"Dispatch": {
		Shape: shapeOf[DispatchOperation](), Roles: []string{"dispatcher", "administrator"},
		validate: validateDispatchOperation, apply: applyAs((*Projection).applyDispatch),
	},
	"Bound": {
		Shape: shapeOf[BoundOperation](), Roles: []string{"worker"},
		validate: validateBoundOperation, apply: applyAs((*Projection).applyBound),
	},
	"Completion": {
		Shape: shapeOf[CompletionOperation](), Roles: []string{"worker"},
		validate: validateCompletionOperation, apply: applyAs((*Projection).applyCompletion),
	},
	"ClaimCancellation": {
		Shape: shapeOf[ClaimCancellationOperation](), Roles: []string{"worker"},
		validate: validateClaimCancellationOperation, apply: applyAs((*Projection).applyClaimCancellation),
	},
	"WorkCancellation": {
		Shape: shapeOf[WorkCancellationOperation](), Roles: []string{"producer", "administrator", "reconciler", "worker", "dispatcher"},
		validate: validateWorkCancellationOperation, apply: applyAs((*Projection).applyWorkCancellation),
	},
	"Release": {
		Shape: shapeOf[ReleaseOperation](), Roles: []string{"dispatcher", "reconciler", "administrator"},
		validate: validateReleaseOperation, apply: applyAs((*Projection).applyRelease),
	},
	"Checkpoint": {
		Shape: shapeOf[CheckpointOperation](), Roles: []string{"administrator", "reconciler"},
		validate: validateCheckpointOperation,
	},
	"TrackerLink": {
		Shape: shapeOf[TrackerLinkOperation](), Roles: []string{"projector"},
		validate: validateTrackerLinkOperation, apply: applyAs((*Projection).applyTrackerLink),
	},
	"TrackerUpdate": {
		Shape: shapeOf[TrackerUpdateOperation](), Roles: []string{"projector"},
		apply: applyAs((*Projection).applyTrackerUpdate),
	},
	"WorkSteer": {
		Shape: shapeOf[WorkSteerOperation](), Roles: []string{"projector"},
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
	_, err := ValidateWorkValue(operation)
	return err
}

func validateDispatchOperation(operation object) error {
	if operation["state"] != "started" {
		return QueueError("request_invalid", "a Dispatch operation records only the started launch")
	}
	if _, err := Decimal(operation["run_id"], "launched run ID", "request_invalid"); err != nil {
		return err
	}
	if revision, named := operation["revision"].(string); !named || !RevisionPattern.MatchString(revision) {
		return QueueError("request_invalid", "a started Dispatch records the launched run's full commit revision")
	}
	return nil
}

func validateBoundOperation(operation object) error {
	if _, err := Decimal(operation["run_id"], "bound run ID", "request_invalid"); err != nil {
		return err
	}
	_, err := Integer(operation["run_attempt"], 1, 4096, "bound run attempt")
	return err
}

func validateCompletionOperation(operation object) error {
	effects, isArray := operation["effects"].([]any)
	if !isArray || slices.ContainsFunc(effects, func(effect any) bool { return !PlainObject(effect) }) {
		return QueueError("request_invalid", "Completion effects must be an array of objects")
	}
	return BoundedBytes(effects, EffectsBytes, "Completion effects")
}

func validateClaimCancellationOperation(operation object) error {
	if _, err := oneOf(operation["reason"], ClaimCancellationReasons, "ClaimCancellation"); err != nil {
		return err
	}
	if Has(operation, "message") {
		return ValidateCancellationMessage(operation["message"])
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
	if !PlainObject(operation["state"]) {
		return QueueError("checkpoint_invalid", "checkpoint requires a projection state object")
	}
	return nil
}

func validateTrackerLinkOperation(operation object) error {
	_, err := validateTrackerValue(operation["tracker"])
	return err
}

func validateWorkSteerOperation(operation object) error {
	return ValidateSteerMessage(operation["message"])
}
