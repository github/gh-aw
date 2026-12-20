package workqueue

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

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

// claimIdentityRecord is the immutable identity of one Claim of an assignment.
type claimIdentityRecord struct {
	DispatchID  string `json:"dispatch_id"`
	ClaimID     string `json:"claim_id"`
	WorkID      string `json:"work_id"`
	ClaimHandle string `json:"claim_handle"`
}

// claimIdentityOf returns the identity of handle in a normalized assignment.
func claimIdentityOf(handle string, assignment object) (claimIdentityRecord, error) {
	if _, err := protocol.Identity(handle, "claim_handle"); err != nil {
		return claimIdentityRecord{}, err
	}
	if assignment == nil {
		return claimIdentityRecord{}, claimScopeError("Claim identity requires its original assignment")
	}
	member := assignmentMember(assignment)
	if member == nil || member["handle"] != handle {
		return claimIdentityRecord{}, claimScopeError("Claim identity is foreign to its original assignment")
	}
	dispatchID, _ := assignment["dispatch_id"].(string)
	claimID, _ := member["claim_id"].(string)
	workID, _ := member["work_id"].(string)
	return claimIdentityRecord{DispatchID: dispatchID, ClaimID: claimID, WorkID: workID, ClaimHandle: handle}, nil
}

// claimNamespace is the SHA-256 of a Claim identity's canonical JSON; it names
// the Claim's artifact directory and Claim branches.
func claimNamespace(identity claimIdentityRecord) string {
	data, _ := protocol.CanonicalValue(identity)
	return protocol.HashBytes(data)
}

// claimAuthorityFields are message fields only trusted runtime context may set.
var claimAuthorityFields = []string{"work_queue_claim", "work_queue_assignment", "assignment", "run_id", "run_attempt", "authorized"}

// suppressedClaimStates are proof states that suppress a Claim's outputs instead
// of failing them.
var suppressedClaimStates = []string{"cancelled", "completed", "failed"}

// observerControlTypes are queue-control outputs a protected observer cannot emit.
var observerControlTypes = []string{"work_queue_submit", "work_queue_dispatch_next", "work_queue_claim_finish"}

// assignmentMember is the sole Claim of a normalized assignment, nil when
// assignment is not normalized.
func assignmentMember(assignment object) object {
	claims, _ := assignment["claims"].([]any)
	if len(claims) == 0 {
		return nil
	}
	member, _ := claims[0].(object)
	return member
}

// normalizeClaimScope binds a safe-output message to the Claim of assignment:
// any claim_handle, claim_id or work_id it names must be the Claim's own, and it
// cannot carry trusted authority fields.
func normalizeClaimScope(message any, assignment any) (object, error) {
	record, ok := message.(object)
	if !ok {
		return nil, claimScopeError("safe-output message must be an object")
	}
	normalized, err := normalizeAssignment(assignment)
	if err != nil {
		return nil, err
	}
	member := assignmentMember(normalized)
	if protocol.Has(record, "claim_handle") {
		handle, err := protocol.Identity(record["claim_handle"], "claim_handle")
		if err != nil {
			return nil, err
		}
		if handle != member["handle"] {
			return nil, claimScopeError("claim_handle is foreign to this assignment")
		}
	}
	for _, field := range []string{"claim_id", "work_id"} {
		if !protocol.Has(record, field) {
			continue
		}
		if value, ok := record[field].(string); !ok || value != member[field] {
			return nil, claimScopeError("explicit " + field + " conflicts with claim_handle")
		}
	}
	for _, field := range claimAuthorityFields {
		// This handler's run_id identifies its target, not the worker's run binding.
		if field == "run_id" && record["type"] == "approve_workflow_run" {
			continue
		}
		if protocol.Has(record, field) {
			return nil, claimScopeError("agent-supplied " + field + " cannot replace trusted authority")
		}
	}
	result := make(object, len(record)+1)
	maps.Copy(result, record)
	result["claim_handle"] = member["handle"]
	return result, nil
}

// normalizeSafeOutputName resolves historical diagnostic output names.
func normalizeSafeOutputName(name string) string {
	switch name {
	case "missing_tool":
		return "report_missing_tool"
	case "missing_data":
		return "report_missing_data"
	}
	return name
}

// claimSnapshotSummary is what message normalization needs of an activation
// snapshot: whether it is the absent-ledger dispatcher snapshot.
type claimSnapshotSummary struct {
	SHA            *string  `json:"sha"`
	EmptyLog       bool     `json:"empty_log"`
	WorkerNull     bool     `json:"worker_null"`
	VisibleWorkIDs []string `json:"visible_work_ids,omitempty"`
}

// claimScope is the trusted Claim context of a process: the snapshot's
// assignment (nil for a settled worker or a dispatcher) and its snapshot.
type claimScope struct {
	Role       string
	Assignment object
	Snapshot   claimSnapshotSummary
	// TransactionLog is the snapshot's ledger.
	TransactionLog string
}

// normalizeRuntimeMessage normalizes one safe-output message against the trusted
// Claim scope (nil when the queue is disabled or the process is an observer).
// executionHandle is the handle of the enclosing per-Claim execution, if any.
// enabled and configuredRole are GH_AW_WORK_QUEUE_ENABLED and GH_AW_WORK_QUEUE_ROLE.
func normalizeRuntimeMessage(message any, scope *claimScope, executionHandle string, enabled bool, configuredRole string) (any, error) {
	if record, ok := message.(object); ok {
		if kind, ok := record["type"].(string); ok && normalizeSafeOutputName(kind) != kind {
			copied := make(object, len(record))
			maps.Copy(copied, record)
			copied["type"] = normalizeSafeOutputName(kind)
			message = copied
		}
	}
	kind := ""
	if record, ok := message.(object); ok {
		kind, _ = record["type"].(string)
	}
	if scope == nil {
		if enabled && configuredRole == "observer" && slices.Contains(observerControlTypes, kind) {
			return nil, claimScopeError("protected observers cannot emit queue-control operations")
		}
		return message, nil
	}
	if scope.Assignment == nil {
		absentDispatcher := scope.Snapshot.SHA == nil && scope.Snapshot.EmptyLog && scope.Snapshot.WorkerNull
		if absentDispatcher && kind == "noop" {
			return message, nil
		}
		return nil, claimScopeError("unassigned dispatcher cannot emit worker safe outputs")
	}
	normalized, err := normalizeClaimScope(message, scope.Assignment)
	if err != nil {
		return nil, err
	}
	if executionHandle != "" && normalized["claim_handle"] != executionHandle {
		return nil, claimScopeError("message cannot escape its trusted per-Claim execution context")
	}
	return normalized, nil
}

// writesProhibited reports whether a Work payload's effect_contract forbids
// resource writes.
func writesProhibited(work any) bool {
	record, ok := work.(object)
	if !ok {
		return false
	}
	contract, ok := record["effect_contract"].(object)
	return ok && (contract["kind"] == "none" || contract["no_writes"] == true)
}

// claimProof is the trusted per-Claim authorization of one output or effect.
type claimProof struct {
	ClaimHandle string `json:"claim_handle"`
	ClaimID     string `json:"claim_id"`
	WorkID      string `json:"work_id"`
	RunID       string `json:"run_id"`
	RunAttempt  int    `json:"run_attempt"`
	EffectScope string `json:"effect_scope,omitempty"`
	Authorized  bool   `json:"authorized"`
	Suppressed  *bool  `json:"suppressed,omitempty"`
	State       string `json:"state"`
}

// claimDeniedError is a refused Claim proof; suppressed denials skip the output
// instead of failing it.
type claimDeniedError struct {
	messageError
	State      string
	Suppressed bool
}

// RPCFields carries the proof state to the JavaScript caller.
func (e *claimDeniedError) RPCFields() map[string]any {
	return map[string]any{"state": e.State, "suppressed": e.Suppressed}
}

// checkClaimProof is the decision of assertClaimAuthorized on a proof for handle.
func checkClaimProof(proof claimProof, handle string) error {
	suppressed := proof.Suppressed != nil && *proof.Suppressed
	if suppressed && !slices.Contains(suppressedClaimStates, proof.State) {
		return claimScopeError("trusted per-Claim proof cannot suppress an open Claim")
	}
	if proof.Authorized && suppressed {
		return claimScopeError("trusted per-Claim proof cannot authorize a suppressed Claim")
	}
	if proof.ClaimHandle == handle && !proof.Authorized {
		reason, code := "same-Claim run binding is not authorized: the Claim is not open and bound to this run attempt", "claim_not_authorized"
		switch proof.State {
		case "cancelled":
			reason, code = "Claim was cancelled; scoped outputs are suppressed", "claim_cancelled"
		case "completed":
			reason, code = "Claim already completed; scoped effects cannot be replayed", "claim_already_settled"
		case "failed":
			reason, code = "Claim finish intent is not completed; scoped effects are suppressed", "claim_failed"
		}
		return &claimDeniedError{messageError: messageError{protocol.ProtocolError{Code: code, Message: claimScopeError(reason).Error()}}, State: proof.State, Suppressed: suppressed}
	}
	if !proof.Authorized || proof.ClaimHandle != handle {
		return claimScopeError("same-Claim ownership, run binding, or repository scope is not authorized")
	}
	return nil
}

// claimArtifactPath is the Claim's private artifact directory under base.
func claimArtifactPath(base, handle string, assignment object) (string, error) {
	identity, err := claimIdentityOf(handle, assignment)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "claims", claimNamespace(identity)), nil
}

// scopedArtifactFilename moves filename into the Claim's artifact directory of
// its own directory; without a Claim it is unchanged.
func scopedArtifactFilename(filename, handle string, assignment object) (string, error) {
	if handle == "" {
		return filename, nil
	}
	directory, err := claimArtifactPath(filepath.Dir(filename), handle, assignment)
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, filepath.Base(filename)), nil
}

// realpathError mirrors Node's realpathSync failure.
func realpathError(path string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return codedError("ENOENT", "ENOENT: no such file or directory, realpath '"+path+"'")
	}
	return err
}

func realpath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", realpathError(path, err)
	}
	return filepath.Abs(resolved)
}

// assertClaimArtifactDirectory checks that directory is the Claim's own artifact
// namespace and that no link redirects it.
func assertClaimArtifactDirectory(directory, handle string, assignment object) (string, error) {
	root, err := filepath.Abs(directory)
	if err != nil {
		return "", err
	}
	namespace, err := claimArtifactPath("", handle, assignment)
	if err != nil {
		return "", err
	}
	if filepath.Base(filepath.Dir(root)) != "claims" || filepath.Base(root) != filepath.Base(namespace) {
		return "", claimScopeError("artifact directory is outside its original Claim namespace")
	}
	base, err := realpath(filepath.Dir(filepath.Dir(root)))
	if err != nil {
		return "", err
	}
	actual, err := realpath(root)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if actual != filepath.Join(base, "claims", filepath.Base(root)) || !info.IsDir() {
		return "", claimScopeError("artifact directory redirects its original Claim namespace")
	}
	return root, nil
}

// assertClaimArtifactFile checks that filename lies inside the Claim's artifact
// directory without a redirecting link.
func assertClaimArtifactFile(filename, directory, handle string, assignment object) error {
	root, err := assertClaimArtifactDirectory(directory, handle, assignment)
	if err != nil {
		return err
	}
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return claimScopeError("artifact file redirects or escapes its original Claim namespace")
	}
	actual, err := realpath(filename)
	if err != nil {
		return err
	}
	resolvedRoot, err := realpath(root)
	if err != nil {
		return err
	}
	if actual != filepath.Join(resolvedRoot, relative) {
		return claimScopeError("artifact file redirects or escapes its original Claim namespace")
	}
	return nil
}
