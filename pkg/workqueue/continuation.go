//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Routed request_continuation for queue workers: match the manager's receipt
// to the bound agent output and plan the successor Work beside its parent's
// Completion. Only continuation.assert-budget is served over rpc; the other
// continuation routes stay in request_continuation_routes.cjs.

const (
	maxRoutedMessageBytes    = 16384
	maxContinuationDepth     = 16
	maxContinuationReceipts  = 64 * 1024
	maxBoundAgentOutputBytes = 64 * 1024 * 1024
)

var (
	continuationDepthPattern    = regexp.MustCompile(`^(?:[1-9]|1[0-6])$`)
	continuationEvidencePattern = regexp.MustCompile(`^([1-9][0-9]{0,19}):([1-9][0-9]{0,9}):([0-9a-f]{64})$`)
	continuationReceiptFields   = []string{"claim_handle", "claim_id", "message_sha256", "status"}
	collectedRequestFields      = []string{"type", "message", "claim_handle", "output_id", "output_ids", "timestamp"}
)

// continuationRouteError is a routed-continuation rejection whose message is its code.
type continuationRouteError struct{ protocolErr protocol.ProtocolError }

func (e *continuationRouteError) Error() string { return e.protocolErr.Code }

// As exposes the code to ErrorCode.
func (e *continuationRouteError) As(target any) bool {
	if protocolErr, ok := target.(**protocol.ProtocolError); ok {
		*protocolErr = &e.protocolErr
		return true
	}
	return false
}

func routeError(code string) error {
	return &continuationRouteError{protocolErr: protocol.ProtocolError{Code: code, Message: code}}
}

// continuationConfig is the compiled route of a routed worker finish step.
type continuationConfig struct {
	Route    string `json:"route"`
	MaxDepth int    `json:"maxDepth"`
}

// readContinuationConfig returns the compiled route, or nil for unrouted workers.
func readContinuationConfig(env map[string]string) (*continuationConfig, error) {
	raw := env["GH_AW_CONTINUATION_ROUTE"]
	if raw == "" {
		return nil, nil
	}
	if raw != "workqueue" && raw != "issue" {
		return nil, protocol.QueueError("continuation_config_invalid", "GH_AW_CONTINUATION_ROUTE must be workqueue or issue")
	}
	depth := env["GH_AW_CONTINUATION_MAX_DEPTH"]
	if depth == "" {
		return &continuationConfig{Route: raw, MaxDepth: 1}, nil
	}
	if !continuationDepthPattern.MatchString(depth) {
		return nil, protocol.QueueError("continuation_config_invalid", "GH_AW_CONTINUATION_MAX_DEPTH must be an integer 1..16")
	}
	value, err := strconv.Atoi(depth)
	if err != nil {
		return nil, protocol.QueueError("continuation_config_invalid", "GH_AW_CONTINUATION_MAX_DEPTH must be an integer 1..16")
	}
	return &continuationConfig{Route: raw, MaxDepth: value}, nil
}

// continuationReceipt is the manager's accepted-request receipt.
type continuationReceipt struct {
	record        object
	ClaimHandle   string
	ClaimID       string
	MessageSHA256 string
	Status        string
	// Issue is the approval Issue of an issue-routed receipt, nil otherwise.
	Issue object
}

// parseContinuationReceipt parses work_queue_continuations: a bounded JSON
// array of at most one receipt; "" or [] is nil.
func parseContinuationReceipt(raw string) (*continuationReceipt, error) {
	if raw == "" {
		return nil, nil
	}
	invalid := func(message string) error { return protocol.QueueError("continuation_receipt_invalid", "%s", message) }
	if len(raw) > maxContinuationReceipts {
		return nil, invalid("work_queue_continuations is not bounded JSON")
	}
	value, err := protocol.DecodeStrict([]byte(raw))
	if err != nil {
		return nil, invalid("work_queue_continuations is not bounded JSON")
	}
	list, ok := value.([]any)
	if !ok || len(list) > 1 {
		return nil, invalid("work_queue_continuations must be an array of at most one receipt")
	}
	if len(list) == 0 {
		return nil, nil
	}
	record, ok := list[0].(object)
	if !ok {
		return nil, invalid("receipt must be an object")
	}
	for key := range record {
		if !slices.Contains(continuationReceiptFields, key) && key != "issue" {
			return nil, invalid("receipt fields are closed")
		}
	}
	for _, key := range continuationReceiptFields {
		if !protocol.Has(record, key) {
			return nil, invalid("receipt fields are closed")
		}
	}
	handle, handleOK := record["claim_handle"].(string)
	claimID, claimOK := record["claim_id"].(string)
	if !handleOK || handle == "" || !claimOK || claimID == "" {
		return nil, invalid("receipt Claim identity is invalid")
	}
	digest, digestOK := record["message_sha256"].(string)
	status, _ := record["status"].(string)
	if !digestOK || !protocol.Sha256HexPattern.MatchString(digest) || (status != "ready" && status != "depth_limit") {
		return nil, invalid("receipt digest or status is invalid")
	}
	receipt := &continuationReceipt{record: record, ClaimHandle: handle, ClaimID: claimID, MessageSHA256: digest, Status: status}
	if protocol.Has(record, "issue") {
		if status != "ready" {
			return nil, invalid("only a ready receipt carries an approval Issue")
		}
		if resource, err := protocol.ValidateResourceValue(record["issue"]); err != nil || resource.Kind != "issue" {
			return nil, invalid("receipt approval Issue is invalid")
		}
		receipt.Issue, _ = record["issue"].(object)
	}
	return receipt, nil
}

// continuationMessageDigest is the 64-hex SHA-256 of the UTF-8 message bytes.
func continuationMessageDigest(message any) (string, error) {
	text, ok := message.(string)
	if !ok {
		return "", routeError("continuation_request_invalid")
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:]), nil
}

// continuationEvidence is a parsed `<run_id>:<run_attempt>:<sha256>` binding.
type continuationEvidence struct {
	RunID      string `json:"run_id"`
	RunAttempt int64  `json:"run_attempt"`
	SHA256     string `json:"sha256"`
}

func parseContinuationEvidence(value any) (continuationEvidence, error) {
	text, _ := value.(string)
	match := continuationEvidencePattern.FindStringSubmatch(text)
	if match == nil {
		return continuationEvidence{}, routeError("continuation_evidence_invalid")
	}
	attempt, err := strconv.ParseInt(match[2], 10, 64)
	if err != nil {
		return continuationEvidence{}, routeError("continuation_evidence_invalid")
	}
	return continuationEvidence{RunID: match[1], RunAttempt: attempt, SHA256: match[3]}, nil
}

// continuationCurrentRun is this run attempt as the routed runtime reads it.
func continuationCurrentRun(env map[string]string) (string, int64, error) {
	runID := env["GITHUB_RUN_ID"]
	if parsed, err := strconv.ParseFloat(runID, 64); err == nil && runID != "" {
		runID = strconv.FormatFloat(parsed, 'f', -1, 64)
	}
	attempt := int64(1)
	if raw, ok := env["GITHUB_RUN_ATTEMPT"]; ok {
		parsed, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil && strings.TrimSpace(raw) != "" {
			return "", 0, routeError("continuation_evidence_invalid")
		}
		attempt = parsed
	}
	if !protocol.DecimalPattern.MatchString(runID) || attempt < 1 {
		return "", 0, routeError("continuation_evidence_invalid")
	}
	return runID, attempt, nil
}

// readBoundAgentOutput reads the agent output once and accepts it only when it
// is the artifact this run attempt bound and its collection is clean.
func readBoundAgentOutput(env map[string]string, path string, evidence any) (object, string, error) {
	bound, err := parseContinuationEvidence(evidence)
	if err != nil {
		return nil, "", err
	}
	runID, attempt, err := continuationCurrentRun(env)
	if err != nil {
		return nil, "", err
	}
	if bound.RunID != runID || bound.RunAttempt != attempt || path == "" {
		return nil, "", routeError("continuation_evidence_invalid")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBoundAgentOutputBytes {
		return nil, "", routeError("continuation_evidence_invalid")
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxBoundAgentOutputBytes {
		return nil, "", routeError("continuation_evidence_invalid")
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if digest != bound.SHA256 {
		return nil, "", routeError("continuation_evidence_invalid")
	}
	if !utf8.Valid(data) {
		return nil, "", routeError("continuation_collection_invalid")
	}
	var output any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&output) != nil || decoder.More() {
		return nil, "", routeError("continuation_collection_invalid")
	}
	record, ok := output.(object)
	if !ok {
		return nil, "", routeError("continuation_collection_invalid")
	}
	items, itemsOK := record["items"].([]any)
	errs, errsOK := record["errors"].([]any)
	if !itemsOK || items == nil || !errsOK || len(errs) != 0 {
		return nil, "", routeError("continuation_collection_invalid")
	}
	return record, digest, nil
}

// routedRequest is the one collected request_continuation of a scope.
type routedRequest struct {
	Message       string  `json:"message"`
	MessageSHA256 string  `json:"message_sha256"`
	Index         int     `json:"index"`
	ClaimHandle   *string `json:"claim_handle,omitempty"`
}

// routedRequestInvalid reports field or message violations of a collected request.
func routedRequestInvalid(item object) bool {
	for key := range item {
		if !slices.Contains(collectedRequestFields, key) {
			return true
		}
	}
	message, ok := item["message"].(string)
	return !ok || protocol.IsBlank(message) || len(message) > maxRoutedMessageBytes
}

// collectRoutedRequest returns the one collected request of this scope, bound to
// the sole Claim handle of a worker assignment (hasAssignment) or unscoped.
func collectRoutedRequest(items any, assignment any, hasAssignment bool) (*routedRequest, error) {
	list, ok := items.([]any)
	if !ok {
		return nil, routeError("continuation_request_invalid")
	}
	var handle *string
	if hasAssignment && assignment != nil {
		record, _ := assignment.(object)
		claims, ok := record["claims"].([]any)
		if !ok || len(claims) != 1 {
			return nil, routeError("continuation_request_invalid")
		}
		member, _ := claims[0].(object)
		text, ok := member["handle"].(string)
		if !ok || text == "" {
			return nil, routeError("continuation_request_invalid")
		}
		handle = &text
	}
	var request *routedRequest
	for index, value := range list {
		item, ok := value.(object)
		if !ok {
			continue
		}
		kind, ok := item["type"].(string)
		if !ok || strings.ReplaceAll(kind, "-", "_") != "request_continuation" {
			continue
		}
		if routedRequestInvalid(item) {
			return nil, routeError("continuation_request_invalid")
		}
		if selector, present := item["claim_handle"]; present && (handle == nil || selector != *handle) {
			return nil, routeError("continuation_request_invalid")
		}
		if request != nil {
			return nil, routeError("continuation_request_invalid")
		}
		message, _ := item["message"].(string)
		digest, _ := continuationMessageDigest(message)
		request = &routedRequest{Message: message, MessageSHA256: digest, Index: index, ClaimHandle: handle}
	}
	return request, nil
}

// safeIntegerOf returns a JSON value as a safe integer.
func safeIntegerOf(value any) (int64, bool) {
	switch value := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseFloat(string(value), 64)
		if err != nil || parsed != float64(int64(parsed)) || parsed > float64(protocol.MaxSafeInteger) || parsed < -float64(protocol.MaxSafeInteger) {
			return 0, false
		}
		return int64(parsed), true
	case int:
		return int64(value), true
	case int64:
		return value, true
	}
	return 0, false
}

// availableDepth is the automatic hops still available: the compiled budget at
// a root, otherwise the smaller of the compiled and inbound budgets.
func availableDepth(compiled any, inbound any, hasInbound bool) (int64, error) {
	maxDepth, ok := safeIntegerOf(compiled)
	if !ok || maxDepth < 1 || maxDepth > maxContinuationDepth {
		return 0, routeError("continuation_config_invalid")
	}
	if !hasInbound {
		return maxDepth, nil
	}
	remaining, ok := safeIntegerOf(inbound)
	if !ok || remaining < 0 || remaining > maxContinuationDepth-1 {
		return 0, routeError("continuation_inbound_invalid")
	}
	return min(maxDepth, remaining), nil
}

// assertContinuationBudget applies the child size rule shared with the ledger.
func assertContinuationBudget(payload, continuation any) error {
	payloadJSON, err := protocol.CanonicalGeneric(payload)
	if err != nil {
		return err
	}
	continuationBytes, err := protocol.CanonicalGeneric(continuation)
	if err != nil {
		return err
	}
	if len(payloadJSON)+len(continuationBytes) > protocol.PayloadBytes {
		return routeError("continuation_payload_too_large")
	}
	return nil
}

// sanitizeContinuationMessage sanitizes a continuation or steering message read
// back from the ledger before it reaches an agent.
func sanitizeContinuationMessage(message string) string {
	return sanitizeText(message, sanitizeOptions{MaxLength: maxRoutedMessageBytes, WrapMentions: true})
}

// continuationRequestRead is the producing attempt's request through the bound evidence.
type continuationRequestRead struct {
	Available bool
	Evidence  *continuationEvidence
	Request   *routedRequest
}

// readContinuationRequest reads this Claim's request. No evidence and no agent
// output is no request; output bytes without evidence are an error.
func readContinuationRequest(env map[string]string, claim *protocol.ClaimState) (continuationRequestRead, error) {
	raw := env["GH_AW_CONTINUATION_EVIDENCE"]
	filename := env["GH_AW_AGENT_OUTPUT"]
	if raw == "" {
		if filename != "" {
			if info, err := os.Stat(filename); err == nil && info.Size() > 0 {
				return continuationRequestRead{}, protocol.QueueError("continuation_evidence_invalid", "agent output exists without its bound continuation evidence")
			}
		}
		return continuationRequestRead{}, nil
	}
	evidence, err := parseContinuationEvidence(raw)
	if err != nil {
		return continuationRequestRead{}, err
	}
	output, _, err := readBoundAgentOutput(env, filename, raw)
	if err != nil {
		return continuationRequestRead{}, err
	}
	assignment := object{"claims": []any{object{"handle": claim.Handle}}}
	request, err := collectRoutedRequest(output["items"], assignment, true)
	if err != nil {
		return continuationRequestRead{}, err
	}
	return continuationRequestRead{Available: true, Evidence: &evidence, Request: request}, nil
}

// continuationEntry is a completed request matched to its receipt.
type continuationEntry struct {
	Message       string
	MessageSHA256 string
	Index         int
	Receipt       *continuationReceipt
}

// matchContinuation matches the receipt to this Claim's request. It returns the
// entry of a completed request, missing=true for a completed request without a
// receipt, or neither for no actionable request.
func matchContinuation(config continuationConfig, request *routedRequest, receipt *continuationReceipt, intent string, claim *protocol.ClaimState) (entry *continuationEntry, missing bool, err error) {
	if receipt != nil {
		if request == nil || request.ClaimHandle == nil || *request.ClaimHandle != claim.Handle || receipt.ClaimHandle != claim.Handle || receipt.ClaimID != claim.ClaimID {
			return nil, false, protocol.QueueError("continuation_receipt_mismatch", "receipt does not match a request of its original Claim")
		}
		digest, _ := continuationMessageDigest(request.Message)
		if request.MessageSHA256 != receipt.MessageSHA256 || digest != receipt.MessageSHA256 {
			return nil, false, protocol.QueueError("continuation_receipt_mismatch", "receipt message digest does not match the bound request")
		}
		mismatch := protocol.Has(receipt.record, "issue")
		if config.Route == "issue" {
			mismatch = receipt.Status != "ready" || receipt.Issue == nil
		}
		if mismatch {
			return nil, false, protocol.QueueError("continuation_receipt_mismatch", "receipt does not match the compiled %s route", config.Route)
		}
	}
	if request == nil || intent != "completed" {
		return nil, false, nil
	}
	if receipt == nil {
		return nil, true, nil
	}
	return &continuationEntry{Message: request.Message, MessageSHA256: request.MessageSHA256, Index: request.Index, Receipt: receipt}, false, nil
}

// continuationOperations is the successor following one parent's Completion:
// none at the depth limit, else one Work built from trusted ledger state.
func continuationOperations(state protocol.Projection, claim *protocol.ClaimState, entry *continuationEntry, config continuationConfig, policy *PolicyEnv) ([]protocol.WorkDefinition, error) {
	if entry.Receipt.ClaimID != claim.ClaimID {
		return nil, protocol.QueueError("continuation_receipt_mismatch", "receipt is bound to another Claim")
	}
	parent := state.Works[claim.WorkID]
	remaining := 0
	if config.Route == "workqueue" {
		var inbound any
		if parent.Continuation != nil {
			inbound = parent.Continuation.Remaining
		}
		available, err := availableDepth(config.MaxDepth, inbound, parent.Continuation != nil)
		if err != nil {
			return nil, err
		}
		status := "depth_limit"
		if available > 0 {
			status = "ready"
		}
		if status != entry.Receipt.Status {
			return nil, protocol.QueueError("continuation_receipt_mismatch", "receipt depth status disagrees with the ledger")
		}
		if available <= 0 {
			return nil, nil
		}
		remaining = int(available - 1)
	}
	if policy == nil {
		return nil, protocol.QueueError("policy_missing", "continuation admission requires the compiled work queue policy")
	}
	if !policyAllowsWorker(policy, parent.Pool, parent.WorkerProfile) {
		return nil, protocol.QueueError("continuation_destination_invalid", "worker %s or pool %s is no longer approved", parent.WorkerProfile, parent.Pool)
	}
	var approval *protocol.Resource
	if config.Route == "issue" {
		resource, err := protocol.ValidateResourceValue(entry.Receipt.Issue)
		if err != nil {
			return nil, err
		}
		approval = &resource
	}
	child, err := protocol.ContinuationChild(parent.WorkDefinition, protocol.WorkContinuation{Route: config.Route, Message: entry.Message, Remaining: remaining}, approval)
	if err != nil {
		return nil, err
	}
	return []protocol.WorkDefinition{child}, nil
}

// readHandlerConfig is the handler-manager configuration of this workflow.
func readHandlerConfig(env map[string]string) (object, error) {
	raw := env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"]
	if raw == "" {
		return object{}, nil
	}
	value, err := protocol.DecodeStrict([]byte(raw))
	if err != nil {
		return nil, err
	}
	record, ok := value.(object)
	if !ok {
		return nil, protocol.QueueError("continuation_config_invalid", "safe-output handler configuration must be an object")
	}
	return record, nil
}

// admissionRequirement is the global authorization requirement of a routed
// continuation, or nil.
func admissionRequirement(handlerConfig object) any {
	routed, _ := handlerConfig["request_continuation"].(object)
	if authorization, ok := routed["authorization"].(object); ok {
		return authorization
	}
	if authorization, ok := handlerConfig["authorization"].(object); ok {
		return authorization
	}
	return nil
}

// admissionInputs are the immutable facts one admission decision binds.
func admissionInputs(child protocol.Operation, claim *protocol.ClaimState, dispatchID, repository string, evidence *continuationEvidence, entry *continuationEntry) object {
	return object{
		"child":      child,
		"parent":     object{"work_id": claim.WorkID, "claim_id": claim.ClaimID, "dispatch_id": dispatchID},
		"repository": repository,
		"artifact":   object{"run_id": evidence.RunID, "run_attempt": evidence.RunAttempt, "sha256": evidence.SHA256, "index": entry.Index},
		"receipt":    entry.Receipt.record,
	}
}

// admissionDigest binds admission inputs for the compare-and-swap re-check.
func admissionDigest(inputs object) (string, error) {
	data, err := protocol.CanonicalValue(inputs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
