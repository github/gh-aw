package workqueue

import "slices"

// maxAssignmentBytes bounds a snapshot assignment: its Claim's payload plus
// predecessor effects.
const maxAssignmentBytes = AssignmentBytes + 16*1024

var (
	assignmentKeys      = []string{"dispatch_id", "claims"}
	assignmentClaimKeys = []string{"handle", "claim_id", "work_id", "work", "result_refs", "continuation", "steering"}
	resultReferenceKeys = []string{"work_id", "result_commit_id", "descriptor"}
)

// claimScopeError is a claim-scope violation; its message carries the
// ERR_WORK_QUEUE_CLAIM_SCOPE catalog prefix.
func claimScopeError(message string) error {
	return &ProtocolError{Code: "claim_scope_invalid", Message: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: " + message}
}

// NormalizeAssignment validates a snapshot assignment {dispatch_id, claims:[one
// Claim]} produced by AssignmentForDispatch and returns a deep copy.
func NormalizeAssignment(value any) (object, error) {
	assignment, ok := value.(object)
	if !ok {
		return nil, claimScopeError("work queue assignment requires exactly one open Claim")
	}
	claims, ok := assignment["claims"].([]any)
	if !ok || len(claims) != 1 {
		return nil, claimScopeError("work queue assignment requires exactly one open Claim")
	}
	data, err := canonicalGeneric(assignment)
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
	if !has(assignment, "dispatch_id") {
		return nil, claimScopeError("assignment fields must be exactly dispatch_id and claims")
	}
	if _, err := identity(assignment["dispatch_id"], "dispatch_id"); err != nil {
		return nil, err
	}
	member, ok := claims[0].(object)
	if !ok || !plainObject(member["work"]) {
		return nil, claimScopeError("the Claim must include its Work payload and bounded predecessor results")
	}
	references, ok := member["result_refs"].([]any)
	if !ok || len(references) > Predecessors {
		return nil, claimScopeError("the Claim must include its Work payload and bounded predecessor results")
	}
	for key := range member {
		if !slices.Contains(assignmentClaimKeys, key) {
			return nil, claimScopeError("unknown assignment Claim field")
		}
	}
	if has(member, "continuation") && validateContinuationValue(member["continuation"]) != nil {
		return nil, claimScopeError("invalid assignment continuation")
	}
	if has(member, "steering") && validateSteeringValue(member["steering"]) != nil {
		return nil, claimScopeError("invalid assignment steering")
	}
	for _, field := range []string{"handle", "claim_id", "work_id"} {
		if _, err := identity(member[field], field); err != nil {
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
			if !has(reference, key) {
				return nil, claimScopeError("invalid predecessor result reference")
			}
		}
		workID, err := identity(reference["work_id"], "result work_id")
		if err != nil {
			return nil, err
		}
		if _, err := identity(reference["result_commit_id"], "result_commit_id"); err != nil {
			return nil, err
		}
		if _, repeated := dependencies[workID]; repeated {
			return nil, claimScopeError("duplicate predecessor result reference")
		}
		dependencies[workID] = struct{}{}
	}
	copied, err := decodeStrict(data)
	if err != nil {
		return nil, err
	}
	return copied.(object), nil
}

// ClaimIdentityRecord is the immutable identity of one Claim of an assignment.
type ClaimIdentityRecord struct {
	DispatchID  string `json:"dispatch_id"`
	ClaimID     string `json:"claim_id"`
	WorkID      string `json:"work_id"`
	ClaimHandle string `json:"claim_handle"`
}

// ClaimIdentityOf returns the identity of handle in a normalized assignment.
func ClaimIdentityOf(handle string, assignment object) (ClaimIdentityRecord, error) {
	if _, err := identity(handle, "claim_handle"); err != nil {
		return ClaimIdentityRecord{}, err
	}
	if assignment == nil {
		return ClaimIdentityRecord{}, claimScopeError("Claim identity requires its original assignment")
	}
	member := assignment["claims"].([]any)[0].(object)
	if member["handle"] != handle {
		return ClaimIdentityRecord{}, claimScopeError("Claim identity is foreign to its original assignment")
	}
	return ClaimIdentityRecord{DispatchID: assignment["dispatch_id"].(string), ClaimID: member["claim_id"].(string), WorkID: member["work_id"].(string), ClaimHandle: handle}, nil
}

// ClaimNamespace is the SHA-256 of a Claim identity's canonical JSON; it names
// the Claim's artifact directory and Claim branches.
func ClaimNamespace(identity ClaimIdentityRecord) string {
	data, _ := CanonicalValue(identity)
	return hashBytes(data)
}
