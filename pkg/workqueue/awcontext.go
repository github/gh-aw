package workqueue

import (
	"encoding/json"
	"slices"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// workQueueAssignmentInput is the dispatched worker input `work_queue_assignment`:
// exactly {"version":6,"dispatch_id":"d_…"}; the worker loads its Claims from the
// ledger by dispatch_id.
type workQueueAssignmentInput struct {
	Version    int    `json:"version"`
	DispatchID string `json:"dispatch_id"`
}

var legacyAssignmentKeys = []string{"work_queue_claim", "work_claim", "work_queue"}

// parseWorkQueueAssignment parses a work_queue_assignment input (a JSON string or object).
func parseWorkQueueAssignment(raw any) (workQueueAssignmentInput, error) {
	invalid := protocol.PlainError("work_queue_assignment_invalid")
	value := raw
	if text, ok := raw.(string); ok {
		parsed, err := protocol.DecodeStrict([]byte(text))
		if err != nil {
			return workQueueAssignmentInput{}, invalid
		}
		value = parsed
	}
	record, ok := value.(object)
	if version, isNumber := record["version"].(json.Number); !ok || len(record) != 2 || !isNumber || string(version) != "6" || !protocol.Has(record, "dispatch_id") {
		return workQueueAssignmentInput{}, invalid
	}
	dispatchID, err := protocol.Identity(record["dispatch_id"], "dispatch_id")
	if err != nil {
		return workQueueAssignmentInput{}, invalid
	}
	return workQueueAssignmentInput{Version: protocol.Version, DispatchID: dispatchID}, nil
}

// readAwContextAssignment is the assignment embedded in an aw_context object.
func readAwContextAssignment(awContext object) (*workQueueAssignmentInput, error) {
	if awContext == nil {
		return nil, nil
	}
	for _, key := range []string{"work_queue", "work_claim", "work_queue_claim"} {
		if protocol.Has(awContext, key) {
			return nil, protocol.PlainError("legacy scalar work queue assignments are unsupported")
		}
	}
	if !protocol.Has(awContext, "work_queue_assignment") {
		return nil, nil
	}
	assignment, err := parseWorkQueueAssignment(awContext["work_queue_assignment"])
	if err != nil {
		return nil, err
	}
	return &assignment, nil
}

// readInboundWorkQueueAssignment returns the run's assignment from its event
// payload (inputs or client_payload, directly or inside aw_context), or nil.
func readInboundWorkQueueAssignment(payload object) (*workQueueAssignmentInput, error) {
	assignments := []workQueueAssignmentInput{}
	for _, key := range []string{"inputs", "client_payload"} {
		raw, present := payload[key]
		if !present || raw == nil || raw == false || raw == "" || raw == json.Number("0") {
			continue
		}
		source, ok := raw.(object)
		if !ok {
			return nil, protocol.PlainError("work queue input context must be an object")
		}
		if slices.ContainsFunc(legacyAssignmentKeys, func(key string) bool { return protocol.Has(source, key) }) {
			return nil, protocol.PlainError("legacy scalar work queue assignments are unsupported")
		}
		if protocol.Has(source, "work_queue_assignment") {
			assignment, err := parseWorkQueueAssignment(source["work_queue_assignment"])
			if err != nil {
				return nil, err
			}
			assignments = append(assignments, assignment)
		}
		if embedded := source["aw_context"]; embedded != nil && embedded != "" {
			if text, ok := embedded.(string); ok {
				parsed, err := protocol.DecodeStrict([]byte(text))
				if err != nil {
					return nil, err
				}
				embedded = parsed
			}
			context, ok := embedded.(object)
			if !ok {
				return nil, protocol.PlainError("work queue input context must be an object")
			}
			assignment, err := readAwContextAssignment(context)
			if err != nil {
				return nil, err
			}
			if assignment != nil {
				assignments = append(assignments, *assignment)
			}
		}
	}
	if len(assignments) > 1 {
		return nil, protocol.PlainError("work_queue_assignment must have exactly one source")
	}
	if len(assignments) == 0 {
		return nil, nil
	}
	return &assignments[0], nil
}

// workQueueRuntimeRole is the resolved runtime role of a run and its assignment.
type workQueueRuntimeRole struct {
	Role       string                    `json:"role"`
	Assignment *workQueueAssignmentInput `json:"assignment"`
}

// resolveWorkQueueRuntime resolves the run's runtime role (role "" is unset,
// i.e. GH_AW_WORK_QUEUE_ROLE absent) against its inbound assignment.
func resolveWorkQueueRuntime(payload object, role string, requireAssignment bool) (workQueueRuntimeRole, error) {
	assignment, err := readInboundWorkQueueAssignment(payload)
	if err != nil {
		return workQueueRuntimeRole{}, err
	}
	if role != "" && !slices.Contains(snapshotRoles, role) {
		return workQueueRuntimeRole{}, protocol.PlainError("work_queue_runtime_role_invalid")
	}
	if requireAssignment && role != "" && role != "worker" {
		return workQueueRuntimeRole{}, protocol.PlainError("work_queue_runtime_role_conflict")
	}
	if role == "observer" && assignment != nil {
		return workQueueRuntimeRole{}, protocol.PlainError("work_queue_observer_assignment_forbidden")
	}
	if role == "dispatcher" && assignment != nil {
		return workQueueRuntimeRole{}, protocol.PlainError("work_queue_runtime_role_conflict")
	}
	resolved := role
	if resolved == "" {
		resolved = "dispatcher"
		if assignment != nil || requireAssignment {
			resolved = "worker"
		}
	}
	if resolved == "worker" && assignment == nil {
		return workQueueRuntimeRole{}, protocol.PlainError("work_queue_assignment_required")
	}
	return workQueueRuntimeRole{Role: resolved, Assignment: assignment}, nil
}
