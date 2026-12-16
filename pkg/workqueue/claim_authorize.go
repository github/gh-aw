//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
)

var claimsLog = logger.New("workqueue:claims")

// DefaultSnapshotPath is the activation snapshot of a job.
const DefaultSnapshotPath = "/tmp/gh-aw/work-queue.snapshot.json"

// maxClaimSnapshotFileBytes bounds the snapshot file a Claim context reads.
const maxClaimSnapshotFileBytes = 162 * 1024 * 1024

// queueEnabled reports GH_AW_WORK_QUEUE_ENABLED.
func queueEnabled(env map[string]string) bool { return env["GH_AW_WORK_QUEUE_ENABLED"] == "true" }

// runEventPayload is the run's own event payload: the Actions event file, when present.
func runEventPayload(rt *Runtime) (object, bool, error) {
	path := rt.Getenv("GITHUB_EVENT_PATH")
	if path == "" {
		return nil, false, nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil, false, nil
	}
	payload, err := rt.Event()
	return payload, err == nil, err
}

// ReadClaimScopeContext reads the trusted Claim context of this job from its
// activation snapshot; nil when the queue is disabled or the job is an observer.
// payload is the run's event payload (present=false when unavailable).
func ReadClaimScopeContext(rt *Runtime, payload object, present bool) (*ClaimScope, error) {
	if !queueEnabled(rt.Env) {
		return nil, nil
	}
	configured, hasConfigured := rt.LookupEnv("GH_AW_WORK_QUEUE_ROLE")
	if hasConfigured && !slices.Contains(SnapshotRoles, configured) {
		return nil, claimScopeError("invalid protected compiler role")
	}
	if configured == "observer" {
		if _, err := ResolveWorkQueueRuntime(payload, configured, false); err != nil {
			return nil, err
		}
	}
	filename := rt.Getenv("GH_AW_WORK_QUEUE_SNAPSHOT")
	if filename == "" {
		filename = DefaultSnapshotPath
	}
	info, err := os.Lstat(filename)
	if errors.Is(err, fs.ErrNotExist) {
		if configured == "observer" {
			return nil, nil
		}
		return nil, claimScopeError("trusted activation snapshot is missing")
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || fileLinkCount(info) != 1 || info.Size() > maxClaimSnapshotFileBytes {
		return nil, claimScopeError("trusted activation snapshot exceeds its bounded regular-file transport")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, typeError("The encoded data was not valid for encoding utf-8")
	}
	snapshot, err := ParseSnapshotEnvelope(data)
	if err != nil {
		return nil, err
	}
	for _, id := range snapshot.VisibleWorkIDs {
		if _, err := identity(id, "visible Work ID"); err != nil {
			return nil, err
		}
	}
	role := snapshot.Role
	if hasConfigured && configured != role {
		return nil, claimScopeError("snapshot role conflicts with protected compiler configuration")
	}
	if role == "observer" && configured != "observer" {
		return nil, claimScopeError("ordinary observer outputs require an explicit protected compiler role")
	}
	if role == "observer" {
		return nil, nil
	}
	scope := &ClaimScope{Role: role, TransactionLog: snapshot.TransactionLog, Snapshot: ClaimSnapshotSummary{SHA: snapshot.SHA, EmptyLog: snapshot.TransactionLog == "", WorkerNull: snapshot.Worker == nil}}
	if snapshot.hasVisible {
		scope.Snapshot.VisibleWorkIDs = snapshot.VisibleWorkIDs
	}
	if snapshot.Worker == nil {
		return scope, nil
	}
	scope.Assignment = snapshot.Worker
	if present {
		inbound, err := ReadInboundWorkQueueAssignment(payload)
		if err != nil {
			return nil, err
		}
		if inbound == nil || inbound.DispatchID != scope.Assignment["dispatch_id"] {
			return nil, claimScopeError("snapshot assignment does not match this run's work_queue_assignment dispatch")
		}
	}
	return scope, nil
}

// finishIntentFilePath is GH_AW_WORK_QUEUE_FINISH_INTENT or the staged default.
func finishIntentFilePath(env map[string]string) string {
	if path := env["GH_AW_WORK_QUEUE_FINISH_INTENT"]; path != "" {
		return path
	}
	temp := env["RUNNER_TEMP"]
	if temp == "" {
		temp = "/tmp"
	}
	return filepath.Join(temp, "gh-aw", "safeoutputs", "work-queue", "work-queue.finish.jsonl")
}

// effectScopeDenied is E004: a target outside the profile's effect scope.
func effectScopeDenied() error {
	return codedError("E004", "work_queue_effect_scope_denied")
}

// assertEffectScope requires every repository the message or resource names to
// equal the profile's effect scope.
func assertEffectScope(normalized object, resource any, hasResource bool, effectScope string) error {
	for _, field := range []string{"repository", "repo", "target_repo", "target-repo"} {
		if value, ok := normalized[field]; ok {
			if text, ok := value.(string); !ok || text != effectScope {
				return effectScopeDenied()
			}
		}
	}
	if !hasResource {
		return nil
	}
	record, ok := resource.(object)
	if !ok {
		return effectScopeDenied()
	}
	targets := 0
	for _, field := range []string{"repository", "repo"} {
		if value, ok := record[field]; ok {
			targets++
			if text, ok := value.(string); !ok || text != effectScope {
				return effectScopeDenied()
			}
		}
	}
	if targets == 0 {
		return effectScopeDenied()
	}
	return nil
}

// ClaimAuthorizationRequest is one authorizeWorkerClaim call.
type ClaimAuthorizationRequest struct {
	Assignment any
	// ClaimHandle is checked against the message's handle when set.
	ClaimHandle *string
	// Message is the scoped message; nil means {claim_handle} (or {}).
	Message           any
	HasMessage        bool
	Resource          any
	HasResource       bool
	RequireCompletion bool
}

// AuthorizeWorkerClaim proves one Claim-scoped output: the Claim is open, its
// Dispatch is bound to this run attempt, the compiled policy still routes its pool
// to its worker, every target repository equals the policy's effect scope and,
// when completion is required, the finish intent for its handle is completed.
func AuthorizeWorkerClaim(ctx context.Context, rt *Runtime, request ClaimAuthorizationRequest) (ClaimProof, error) {
	assignment, err := NormalizeAssignment(request.Assignment)
	if err != nil {
		return ClaimProof{}, err
	}
	message := request.Message
	if !request.HasMessage {
		message = object{}
		if request.ClaimHandle != nil {
			message = object{"claim_handle": *request.ClaimHandle}
		}
	}
	normalized, err := NormalizeClaimScope(message, assignment)
	if err != nil {
		return ClaimProof{}, err
	}
	if request.ClaimHandle != nil && normalized["claim_handle"] != *request.ClaimHandle {
		return ClaimProof{}, plainError("work_queue_claim_scope_invalid")
	}
	member := assignmentMember(assignment)
	queue, err := rt.OpenQueue("worker", nil)
	if err != nil {
		return ClaimProof{}, err
	}
	snapshot, err := queue.Load(ctx)
	if err != nil {
		return ClaimProof{}, err
	}
	state := snapshot.State
	claimID, _ := member["claim_id"].(string)
	dispatchID, _ := assignment["dispatch_id"].(string)
	claim := state.Claims[claimID]
	dispatch := state.Dispatches[dispatchID]
	if claim == nil || dispatch == nil || claim.DispatchID != dispatch.DispatchID || claim.WorkID != member["work_id"] || claim.Handle != member["handle"] {
		return ClaimProof{}, plainError("work_queue_claim_ownership_invalid")
	}
	runID, runAttempt := rt.RunID(), rt.RunAttempt()
	handle, _ := member["handle"].(string)
	workID, _ := member["work_id"].(string)
	proof := ClaimProof{ClaimHandle: handle, ClaimID: claimID, WorkID: workID, RunID: runID, RunAttempt: runAttempt}
	suppressed := true
	if claim.State != "open" {
		proof.Suppressed, proof.State = &suppressed, claim.State
		return proof, nil
	}
	if dispatch.State != "bound" || dispatch.Run == nil || dispatch.Run.RunID != runID || dispatch.Run.RunAttempt != runAttempt {
		proof.State = "unbound"
		return proof, nil
	}
	policy, err := ReadPolicyEnv(rt.Env)
	if err != nil {
		return ClaimProof{}, err
	}
	if policy == nil || !PolicyAllowsWorker(policy, dispatch.Pool, dispatch.WorkerProfile) {
		return ClaimProof{}, effectScopeDenied()
	}
	if err := assertEffectScope(normalized, request.Resource, request.HasResource, policy.EffectScope); err != nil {
		return ClaimProof{}, err
	}
	proof.EffectScope = policy.EffectScope
	if request.RequireCompletion {
		intents, err := ReadFinishIntents(finishIntentFilePath(rt.Env))
		if err != nil {
			rt.Warning("Work queue finish intents are invalid; every Claim fails: " + err.Error())
			intents = nil
		}
		completed := slices.ContainsFunc(intents, func(intent FinishIntent) bool {
			return intent.ClaimHandle == proof.ClaimHandle && intent.Outcome == "completed"
		})
		if !completed {
			proof.Suppressed, proof.State = &suppressed, "failed"
			return proof, nil
		}
	}
	claimsLog.Printf("claim.authorize.complete require_completion=%t", request.RequireCompletion)
	proof.Authorized, proof.State = true, "open"
	return proof, nil
}

// effectAttempt is one recorded resource effect of a Claim.
type effectAttempt struct{ fields object }

// claimResourceScope is a compiled adapter's concrete targets for its native operations.
type claimResourceScope struct {
	targets    []object
	operations []string
}

// claimExecution is the trusted per-Claim context of a handler pass: the
// JavaScript AsyncLocalStorage execution with its effect inventory.
type claimExecution struct {
	rt         *Runtime
	assignment object
	identity   ClaimIdentityRecord
	// staged is a read-only preview: resource effects are refused.
	staged bool
	// client performs reads and gated writes.
	client GitHub
	// outputType tags recorded effects with the safe-output type.
	outputType string
	// targetRepository fixes the repository of every effect (adapters).
	targetRepository string
	effects          []*effectAttempt
	resources        *claimResourceScope
	// ordinal is the 1-based number of this native effect within its handler
	// factory (the JavaScript caller counts them across rpc calls).
	ordinal int64
	batch   *[]*effectAttempt
}

// newClaimExecution opens the execution of assignment's Claim.
func newClaimExecution(rt *Runtime, assignment any, client GitHub) (*claimExecution, error) {
	normalized, err := NormalizeAssignment(assignment)
	if err != nil {
		return nil, err
	}
	handle, _ := assignmentMember(normalized)["handle"].(string)
	identity, err := ClaimIdentityOf(handle, normalized)
	if err != nil {
		return nil, err
	}
	return &claimExecution{rt: rt, assignment: normalized, identity: identity, client: client}, nil
}

// claimAuthorizeOptions are assertClaimAuthorized's options.
type claimAuthorizeOptions struct {
	effect            bool
	resource          any
	hasResource       bool
	requireCompletion bool
}

// normalize normalizes a message inside this execution.
func (x *claimExecution) normalize(message any) (object, error) {
	scope := &ClaimScope{Assignment: x.assignment}
	value, err := NormalizeRuntimeMessage(message, scope, x.identity.ClaimHandle, queueEnabled(x.rt.Env), x.rt.Getenv("GH_AW_WORK_QUEUE_ROLE"))
	if err != nil {
		return nil, err
	}
	record, ok := value.(object)
	if !ok {
		return nil, plainError("Claim message is malformed")
	}
	return record, nil
}

// authorize is assertClaimAuthorized: it returns the normalized message and the proof.
func (x *claimExecution) authorize(ctx context.Context, message any, options claimAuthorizeOptions) (object, ClaimProof, error) {
	normalized, err := x.normalize(message)
	if err != nil {
		return nil, ClaimProof{}, err
	}
	if options.effect {
		if x.rt.Getenv("GH_AW_SAFE_OUTPUTS_STAGED") == "true" || x.staged {
			x.rt.Info("🎭 Staged Mode Preview — blocking resource effects for read-only Claim preview")
			return nil, ClaimProof{}, claimScopeError("read-only Claim preview cannot perform resource effects")
		}
		if writesProhibited(assignmentMember(x.assignment)["work"]) {
			return nil, ClaimProof{}, claimScopeError("Work effect_contract prohibits resource writes")
		}
		if !options.hasResource {
			return nil, ClaimProof{}, claimScopeError("resource effects require an independently resolved target")
		}
	}
	handle, _ := normalized["claim_handle"].(string)
	proof, err := AuthorizeWorkerClaim(ctx, x.rt, ClaimAuthorizationRequest{Assignment: x.assignment, ClaimHandle: &handle, Message: normalized, HasMessage: true, Resource: options.resource, HasResource: options.hasResource, RequireCompletion: options.requireCompletion})
	if err != nil {
		return nil, ClaimProof{}, err
	}
	if err := checkClaimProof(proof, handle); err != nil {
		return nil, proof, err
	}
	return normalized, proof, nil
}

// assertAuthorized authorizes a message requiring completion (the default).
func (x *claimExecution) assertAuthorized(ctx context.Context, message any, requireCompletion bool) (object, error) {
	normalized, _, err := x.authorize(ctx, message, claimAuthorizeOptions{requireCompletion: requireCompletion})
	return normalized, err
}

// record is recordClaimEffect: it appends one attempted effect to the inventory.
func (x *claimExecution) record(effect object) *effectAttempt {
	fields := object{}
	for key, value := range effect {
		fields[key] = value
	}
	if x.outputType != "" {
		fields["output_type"] = x.outputType
	}
	fields["dispatch_id"] = x.identity.DispatchID
	fields["claim_id"] = x.identity.ClaimID
	fields["work_id"] = x.identity.WorkID
	fields["claim_handle"] = x.identity.ClaimHandle
	attempt := &effectAttempt{fields: fields}
	x.effects = append(x.effects, attempt)
	if x.batch != nil {
		*x.batch = append(*x.batch, attempt)
	}
	return attempt
}

// mark is markClaimEffects: it annotates succeeded effects of kind matching match.
func (x *claimExecution) mark(kind string, fields object, match func(object) bool) int {
	count := 0
	for _, attempt := range x.effects {
		if attempt.fields["kind"] != kind || attempt.fields["outcome"] != "succeeded" || (match != nil && !match(attempt.fields)) {
			continue
		}
		for key, value := range fields {
			attempt.fields[key] = value
		}
		count++
	}
	return count
}

// withBatch runs fn collecting its recorded effects; on error they are discarded.
func (x *claimExecution) withBatch(fn func() error) error {
	batch := []*effectAttempt{}
	previous := x.batch
	x.batch = &batch
	err := fn()
	x.batch = previous
	if err != nil {
		x.effects = slices.DeleteFunc(x.effects, func(attempt *effectAttempt) bool { return slices.Contains(batch, attempt) })
	}
	return err
}

// effectRecords returns the inventory as generic records.
func (x *claimExecution) effectRecords() []object {
	records := make([]object, len(x.effects))
	for index, attempt := range x.effects {
		records[index] = attempt.fields
	}
	return records
}

// withResourceEffects is withClaimResourceEffects: it authorizes every compiled
// target, then runs fn with the targets bound to their native operations.
func (x *claimExecution) withResourceEffects(ctx context.Context, resources []object, operations []string, fn func() error) error {
	if len(resources) < 1 || len(resources) > 4096 || len(operations) < 1 || len(operations) > 16 || slices.ContainsFunc(operations, func(operation string) bool { return operation == "" || utf16Length(operation) > 256 }) {
		return claimScopeError("adapter effects require bounded concrete targets and native operations")
	}
	targets := make([]object, len(resources))
	for index, resource := range resources {
		target, err := CanonicalResourceTarget(x.rt.Env, resource)
		if err != nil {
			return err
		}
		targets[index] = target
	}
	previous := x.resources
	x.resources = &claimResourceScope{targets: targets, operations: slices.Clone(operations)}
	defer func() { x.resources = previous }()
	for _, target := range targets {
		message := object{"type": "work_queue_resource_effect", "claim_handle": x.identity.ClaimHandle, "repo": target["repository"]}
		if _, _, err := x.authorize(ctx, message, claimAuthorizeOptions{effect: true, resource: target, hasResource: true, requireCompletion: true}); err != nil {
			return err
		}
	}
	return fn()
}

// resourceEffects is currentClaimResourceEffects: the compiled targets of operation, or nil.
func (x *claimExecution) resourceEffects(operation string) []object {
	if x.resources == nil || !slices.Contains(x.resources.operations, operation) {
		return nil
	}
	return x.resources.targets
}

// effectOrdinal is the per-Claim number of the current native effect.
func (x *claimExecution) effectOrdinal() int64 {
	return max(x.ordinal, 1)
}

// jsonClone deep-copies a generic JSON value.
func jsonClone(value any) any {
	switch value := value.(type) {
	case object:
		copied := make(object, len(value))
		for key, nested := range value {
			copied[key] = jsonClone(nested)
		}
		return copied
	case []any:
		copied := make([]any, len(value))
		for index, nested := range value {
			copied[index] = jsonClone(nested)
		}
		return copied
	}
	return value
}

// jsSafeInteger returns a JSON number that is a JavaScript safe integer.
func jsSafeInteger(value any) (int64, bool) {
	switch value := value.(type) {
	case json.Number:
		parsed, err := value.Int64()
		if err != nil || parsed < -maxSafeInteger || parsed > maxSafeInteger {
			return 0, false
		}
		return parsed, true
	case int:
		return int64(value), true
	case int64:
		return value, value >= -maxSafeInteger && value <= maxSafeInteger
	case float64:
		if value != float64(int64(value)) || value < -float64(maxSafeInteger) || value > float64(maxSafeInteger) {
			return 0, false
		}
		return int64(value), true
	}
	return 0, false
}
