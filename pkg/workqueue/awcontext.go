package workqueue

import (
	"encoding/json"
	"slices"
)

// WorkQueueAssignmentInput is the dispatched worker input `work_queue_assignment`:
// exactly {"version":6,"dispatch_id":"d_…"}; the worker loads its Claims from the
// ledger by dispatch_id.
type WorkQueueAssignmentInput struct {
	Version    int    `json:"version"`
	DispatchID string `json:"dispatch_id"`
}

var legacyAssignmentKeys = []string{"work_queue_claim", "work_claim", "work_queue"}

// ParseWorkQueueAssignment parses a work_queue_assignment input (a JSON string or object).
func ParseWorkQueueAssignment(raw any) (WorkQueueAssignmentInput, error) {
	invalid := typeError("work_queue_assignment_invalid")
	value := raw
	if text, ok := raw.(string); ok {
		parsed, err := decodeStrict([]byte(text))
		if err != nil {
			return WorkQueueAssignmentInput{}, invalid
		}
		value = parsed
	}
	record, ok := value.(object)
	if version, isNumber := record["version"].(json.Number); !ok || len(record) != 2 || !isNumber || string(version) != "6" || !has(record, "dispatch_id") {
		return WorkQueueAssignmentInput{}, invalid
	}
	dispatchID, err := identity(record["dispatch_id"], "dispatch_id")
	if err != nil {
		return WorkQueueAssignmentInput{}, invalid
	}
	return WorkQueueAssignmentInput{Version: Version, DispatchID: dispatchID}, nil
}

// readAwContextAssignment is the assignment embedded in an aw_context object.
func readAwContextAssignment(awContext object) (*WorkQueueAssignmentInput, error) {
	if awContext == nil {
		return nil, nil
	}
	for _, key := range []string{"work_queue", "work_claim", "work_queue_claim"} {
		if has(awContext, key) {
			return nil, typeError("legacy scalar work queue assignments are unsupported")
		}
	}
	if !has(awContext, "work_queue_assignment") {
		return nil, nil
	}
	assignment, err := ParseWorkQueueAssignment(awContext["work_queue_assignment"])
	if err != nil {
		return nil, err
	}
	return &assignment, nil
}

// ReadInboundWorkQueueAssignment returns the run's assignment from its event
// payload (inputs or client_payload, directly or inside aw_context), or nil.
func ReadInboundWorkQueueAssignment(payload object) (*WorkQueueAssignmentInput, error) {
	assignments := []WorkQueueAssignmentInput{}
	for _, key := range []string{"inputs", "client_payload"} {
		raw, present := payload[key]
		if !present || raw == nil || raw == false || raw == "" || raw == json.Number("0") {
			continue
		}
		source, ok := raw.(object)
		if !ok {
			return nil, typeError("work queue input context must be an object")
		}
		if slices.ContainsFunc(legacyAssignmentKeys, func(key string) bool { return has(source, key) }) {
			return nil, typeError("legacy scalar work queue assignments are unsupported")
		}
		if has(source, "work_queue_assignment") {
			assignment, err := ParseWorkQueueAssignment(source["work_queue_assignment"])
			if err != nil {
				return nil, err
			}
			assignments = append(assignments, assignment)
		}
		if embedded := source["aw_context"]; embedded != nil && embedded != "" {
			if text, ok := embedded.(string); ok {
				parsed, err := decodeStrict([]byte(text))
				if err != nil {
					return nil, err
				}
				embedded = parsed
			}
			context, ok := embedded.(object)
			if !ok {
				return nil, typeError("work queue input context must be an object")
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
		return nil, typeError("work_queue_assignment must have exactly one source")
	}
	if len(assignments) == 0 {
		return nil, nil
	}
	return &assignments[0], nil
}

// WorkQueueRuntimeRole is the resolved runtime role of a run and its assignment.
type WorkQueueRuntimeRole struct {
	Role       string                    `json:"role"`
	Assignment *WorkQueueAssignmentInput `json:"assignment"`
}

// ResolveWorkQueueRuntime resolves the run's runtime role (role "" is unset,
// i.e. GH_AW_WORK_QUEUE_ROLE absent) against its inbound assignment.
func ResolveWorkQueueRuntime(payload object, role string, requireAssignment bool) (WorkQueueRuntimeRole, error) {
	assignment, err := ReadInboundWorkQueueAssignment(payload)
	if err != nil {
		return WorkQueueRuntimeRole{}, err
	}
	if role != "" && !slices.Contains(SnapshotRoles, role) {
		return WorkQueueRuntimeRole{}, typeError("work_queue_runtime_role_invalid")
	}
	if requireAssignment && role != "" && role != "worker" {
		return WorkQueueRuntimeRole{}, plainError("work_queue_runtime_role_conflict")
	}
	if role == "observer" && assignment != nil {
		return WorkQueueRuntimeRole{}, plainError("work_queue_observer_assignment_forbidden")
	}
	if role == "dispatcher" && assignment != nil {
		return WorkQueueRuntimeRole{}, plainError("work_queue_runtime_role_conflict")
	}
	resolved := role
	if resolved == "" {
		resolved = "dispatcher"
		if assignment != nil || requireAssignment {
			resolved = "worker"
		}
	}
	if resolved == "worker" && assignment == nil {
		return WorkQueueRuntimeRole{}, plainError("work_queue_assignment_required")
	}
	return WorkQueueRuntimeRole{Role: resolved, Assignment: assignment}, nil
}

// NormalizeWorkQueueContext merges a raw work_queue_assignment input into aw_context.
func NormalizeWorkQueueContext(awContext object, raw any, rawPresent bool) (object, error) {
	assignment, err := readAwContextAssignment(awContext)
	if err != nil {
		return nil, err
	}
	if rawPresent {
		if assignment != nil {
			return nil, typeError("work_queue_assignment must have exactly one source")
		}
		parsed, err := ParseWorkQueueAssignment(raw)
		if err != nil {
			return nil, err
		}
		assignment = &parsed
	}
	normalized := object{}
	for key, value := range awContext {
		normalized[key] = value
	}
	if assignment != nil {
		normalized["work_queue_assignment"] = object{"version": json.Number("6"), "dispatch_id": assignment.DispatchID}
	}
	return normalized, nil
}
