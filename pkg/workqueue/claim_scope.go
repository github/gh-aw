package workqueue

import (
	"slices"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// maxAssignmentBytes bounds a snapshot assignment: its Claim's payload plus
// predecessor effects.
const maxAssignmentBytes = protocol.AssignmentBytes + 16*1024

var (
	assignmentKeys      = []string{"dispatch_id", "claims"}
	assignmentClaimKeys = []string{"handle", "claim_id", "work_id", "work", "result_refs", "continuation", "steering"}
	resultReferenceKeys = []string{"work_id", "result_commit_id", "descriptor"}
)

// claimScopeError is a claim-scope violation; its message carries the
// ERR_WORK_QUEUE_CLAIM_SCOPE catalog prefix.
func claimScopeError(message string) error {
	return codedError("claim_scope_invalid", "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: "+message)
}

// messageError carries a protocol code whose message, unlike a
// queueError's, does not repeat the code.
type messageError struct{ protocol.ProtocolError }

func (e *messageError) Error() string { return e.Message }

// Unwrap exposes the protocol code to ErrorCode.
func (e *messageError) Unwrap() error { return &e.ProtocolError }

func codedError(code, message string) error {
	return &messageError{protocol.ProtocolError{Code: code, Message: message}}
}

// normalizeAssignment validates a snapshot assignment {dispatch_id, claims:[one
// Claim]} produced by AssignmentForDispatch and returns a deep copy.
func normalizeAssignment(value any) (object, error) {
	assignment, ok := value.(object)
	if !ok {
		return nil, claimScopeError("work queue assignment requires exactly one open Claim")
	}
	claims, ok := assignment["claims"].([]any)
	if !ok || len(claims) != 1 {
		return nil, claimScopeError("work queue assignment requires exactly one open Claim")
	}
	data, err := protocol.CanonicalGeneric(assignment)
	if err != nil {
		return nil, err
	}
	if len(data) > maxAssignmentBytes {
		return nil, claimScopeError("assignment exceeds its bounded host-input ceiling")
	}
	for key := range assignment {
		if !slices.Contains(assignmentKeys, key) {
			return nil, claimScopeError("assignment fields must be exactly dispatch_id and claims")
		}
	}
	if !protocol.Has(assignment, "dispatch_id") {
		return nil, claimScopeError("assignment fields must be exactly dispatch_id and claims")
	}
	if _, err := protocol.Identity(assignment["dispatch_id"], "dispatch_id"); err != nil {
		return nil, err
	}
	member, ok := claims[0].(object)
	if !ok || !protocol.PlainObject(member["work"]) {
		return nil, claimScopeError("the Claim must include its Work payload and bounded predecessor results")
	}
	references, ok := member["result_refs"].([]any)
	if !ok || len(references) > protocol.Predecessors {
		return nil, claimScopeError("the Claim must include its Work payload and bounded predecessor results")
	}
	for key := range member {
		if !slices.Contains(assignmentClaimKeys, key) {
			return nil, claimScopeError("unknown assignment Claim field")
		}
	}
	if protocol.Has(member, "continuation") && protocol.ValidateContinuationValue(member["continuation"]) != nil {
		return nil, claimScopeError("invalid assignment continuation")
	}
	if protocol.Has(member, "steering") && protocol.ValidateSteeringValue(member["steering"]) != nil {
		return nil, claimScopeError("invalid assignment steering")
	}
	for _, field := range []string{"handle", "claim_id", "work_id"} {
		if _, err := protocol.Identity(member[field], field); err != nil {
			return nil, err
		}
	}
	dependencies := map[string]struct{}{}
	for _, value := range references {
		reference, ok := value.(object)
		if !ok || len(reference) != len(resultReferenceKeys) {
			return nil, claimScopeError("invalid predecessor result reference")
		}
		if _, ok := reference["descriptor"].([]any); !ok {
			return nil, claimScopeError("invalid predecessor result reference")
		}
		for _, key := range resultReferenceKeys {
			if !protocol.Has(reference, key) {
				return nil, claimScopeError("invalid predecessor result reference")
			}
		}
		workID, err := protocol.Identity(reference["work_id"], "result work_id")
		if err != nil {
			return nil, err
		}
		if _, err := protocol.Identity(reference["result_commit_id"], "result_commit_id"); err != nil {
			return nil, err
		}
		if _, repeated := dependencies[workID]; repeated {
			return nil, claimScopeError("duplicate predecessor result reference")
		}
		dependencies[workID] = struct{}{}
	}
	copied, err := protocol.DecodeStrict(data)
	if err != nil {
		return nil, err
	}
	record, ok := copied.(object)
	if !ok {
		return nil, claimScopeError("Claim assignment is malformed")
	}
	return record, nil
}
