//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/github/gh-aw/pkg/logger"
)

// Trusted queue controls (`gh aw work-queue step controls`): staged submit and
// dispatch_next intents become ledger requests, dispatch_next launches one
// worker per committed Dispatch, and every intent yields a control receipt.

var controlLog = logger.New("workqueue:dispatch")

// controlOptions is the job context of one control pass.
type controlOptions struct {
	runtime *Runtime
	payload object
	// config is the compiled safe-outputs.dispatch-workflow configuration.
	config object
	// policy overrides the compiled policy environment (the dispatcher tick
	// narrows max_attempts).
	policy *PolicyEnv
	// role overrides GH_AW_WORK_QUEUE_ROLE when roleSet.
	role              string
	roleSet           bool
	requireAssignment bool
	// staged forces a preview pass (dispatch_workflow's staged flag).
	staged bool
	// resolver reads external dependencies; nil skips refresh and rejects
	// incompletely identified references.
	resolver *dependencyResolver
	// dispatchClient launches workers; nil uses the queue client.
	dispatchClient GitHub
}

func newControlOptions(runtime *Runtime) (*controlOptions, error) {
	payload, err := runtime.Event()
	if err != nil {
		return nil, err
	}
	return &controlOptions{runtime: runtime, payload: payload, config: object{}}, nil
}

// controlRuntime is the job's queue role (resolveWorkQueueRuntime); the role
// defaults to GH_AW_WORK_QUEUE_ROLE, where an empty value is invalid.
func controlRuntime(runtime *Runtime, payload object, role string, roleSet, requireAssignment bool) (WorkQueueRuntimeRole, error) {
	if !roleSet {
		role, roleSet = runtime.LookupEnv("GH_AW_WORK_QUEUE_ROLE")
	}
	if roleSet && role == "" {
		if _, err := ReadInboundWorkQueueAssignment(payload); err != nil {
			return WorkQueueRuntimeRole{}, err
		}
		return WorkQueueRuntimeRole{}, typeError("work_queue_runtime_role_invalid")
	}
	return ResolveWorkQueueRuntime(payload, role, requireAssignment)
}

// queueRuntime is the job's queue role; observers never write the ledger.
func (o *controlOptions) queueRuntime() (WorkQueueRuntimeRole, error) {
	runtime, err := controlRuntime(o.runtime, o.payload, o.role, o.roleSet, o.requireAssignment)
	if err != nil {
		return WorkQueueRuntimeRole{}, err
	}
	if runtime.Role == "observer" {
		return WorkQueueRuntimeRole{}, queueError("unauthorized_operation", "observers cannot publish queue controls")
	}
	return runtime, nil
}

func (o *controlOptions) requirePolicy() (*PolicyEnv, error) {
	if o.policy != nil {
		return o.policy, nil
	}
	policy, err := ReadPolicyEnv(o.runtime.Env)
	if err != nil {
		return nil, err
	}
	if policy == nil {
		return nil, queueError("policy_missing", "work queue controls require the compiled policy environment")
	}
	return policy, nil
}

// controlStagedMode is isStagedMode(config): the job's staged flags or a
// templatable-true config.staged.
func controlStagedMode(env map[string]string, config object) bool {
	if env["GH_AW_SAFE_OUTPUTS_STAGED"] == "true" || env["GH_AW_CLAIM_ADAPTER_STAGED"] == "true" {
		return true
	}
	staged := config["staged"]
	return staged == true || staged == "true"
}

func (o *controlOptions) isStaged() bool {
	return o.staged || controlStagedMode(o.runtime.Env, o.config)
}

func (o *controlOptions) queue(role string, policy *PolicyEnv) (Queue, error) {
	return o.runtime.OpenQueue(role, policy)
}

// launchClient is the worker-launch client: the dispatch client, else the queue client.
func (o *controlOptions) launchClient() (GitHub, error) {
	if o.dispatchClient != nil {
		return o.dispatchClient, nil
	}
	return o.runtime.GitHub(TokenQueue)
}

// workerParent is the Work of a worker run's own bound open Claim; its
// children inherit its graph and pool.
func (o *controlOptions) workerParent(state Projection, runtime WorkQueueRuntimeRole) (*WorkState, error) {
	var dispatch *DispatchState
	if runtime.Assignment != nil {
		dispatch = state.Dispatches[runtime.Assignment.DispatchID]
	}
	var claim *ClaimState
	if dispatch != nil && dispatch.State == "bound" && dispatch.Run != nil && dispatch.Run.RunID == contextRunID(o.runtime) {
		claim = state.OpenClaim(dispatch)
	}
	if claim == nil {
		return nil, queueError("work_queue_control_claim_not_authorized", "a worker submits child Work only while its bound Claim is open")
	}
	return state.Works[claim.WorkID], nil
}

// inheritWorkerSubmission defaults a worker's child graph, pool, priority and
// profile to its parent Work.
func (o *controlOptions) inheritWorkerSubmission(state Projection, runtime WorkQueueRuntimeRole, parameters any) (any, error) {
	if runtime.Role != "worker" {
		return parameters, nil
	}
	parent, err := o.workerParent(state, runtime)
	if err != nil {
		return nil, err
	}
	record, err := closed(parameters, []string{"nodes"}, nil, "submit intent", "work_queue_intent_invalid")
	if err != nil {
		return nil, err
	}
	nodes, ok := record["nodes"].([]any)
	if !ok {
		return nil, queueError("work_queue_graph_limit", "submission requires a node array")
	}
	inherited := make([]any, len(nodes))
	for index, value := range nodes {
		node := object{}
		if source, ok := value.(object); ok {
			for key, field := range source {
				node[key] = field
			}
		}
		if node["graph_id"] == nil {
			node["graph_id"] = parent.GraphID
		}
		if node["pool"] == nil {
			node["pool"] = parent.Pool
		}
		if node["priority"] == nil {
			node["priority"] = json.Number(fmt.Sprint(parent.Priority))
		}
		if _, set := node["worker_profile"]; !set && node["pool"] == parent.Pool {
			node["worker_profile"] = parent.WorkerProfile
		}
		inherited[index] = node
	}
	return object{"nodes": inherited}, nil
}

// admissionReference is one incompletely identified external reference of a
// submission and where its binding goes.
type admissionReference struct {
	resource object
	apply    func(binding object)
}

// incompleteResource reports a reference lacking its numeric identities.
func incompleteResource(resource any) bool {
	if !jsTruthy(resource, true) {
		return false
	}
	record, _ := resource.(object)
	return !has(record, "repository_id") || !has(record, "resource_id")
}

// referenceResource is {...resource, condition}.
func referenceResource(resource any, condition any, hasCondition bool) object {
	reference := object{}
	if record, ok := resource.(object); ok {
		for key, value := range record {
			reference[key] = value
		}
	}
	delete(reference, "condition")
	if hasCondition {
		reference["condition"] = condition
	}
	return reference
}

// resolveAdmissionResources fills missing numeric identities of external
// references through the dependency resolver; fully identified references are
// left for replay to validate.
func (o *controlOptions) resolveAdmissionResources(ctx context.Context, works []object) error {
	references := []admissionReference{}
	for _, work := range works {
		edges, ok := work["depends_on"].([]any)
		if !ok {
			return typeError("work.depends_on.forEach is not a function")
		}
		for index, value := range edges {
			edge, ok := value.(object)
			if !ok {
				return typeError("Cannot read properties of edge")
			}
			if edge["kind"] != "work" && incompleteResource(edge["resource"]) {
				condition, hasCondition := edge["condition"]
				references = append(references, admissionReference{resource: referenceResource(edge["resource"], condition, hasCondition), apply: func(binding object) {
					bound := object{}
					for key, field := range edge {
						bound[key] = field
					}
					bound["resource"] = binding
					edges[index] = bound
				}})
			}
		}
		if incompleteResource(work["subject"]) {
			subject, _ := work["subject"].(object)
			condition := "merged"
			if subject["kind"] == "issue" {
				condition = "completed"
			}
			references = append(references, admissionReference{resource: referenceResource(work["subject"], condition, true), apply: func(binding object) { work["subject"] = binding }})
		}
		if incompleteResource(work["tracker"]) {
			references = append(references, admissionReference{resource: referenceResource(work["tracker"], "completed", true), apply: func(binding object) { work["tracker"] = binding }})
		}
	}
	if len(references) == 0 {
		return nil
	}
	if o.resolver == nil {
		return queueError("external_admission_unverified", "external references need the dependency resolver")
	}
	resources := make([]object, len(references))
	for index, reference := range references {
		resources[index] = reference.resource
	}
	resolution, err := o.resolver.resolve(ctx, resources, 128, 256)
	if err != nil {
		return queueError("external_admission_unverified", "external references could not be resolved")
	}
	for _, reference := range references {
		key, _ := dependencyKey(reference.resource)
		binding := resolution.results[key].binding
		if binding == nil {
			return queueError("external_admission_unverified", "an external reference could not be identified")
		}
		reference.apply(binding)
	}
	return nil
}

func (o *controlOptions) requireSubmitAllowed(runtime WorkQueueRuntimeRole) error {
	if runtime.Role == "worker" && !WorkerSubmitAllowed(o.runtime.Env) {
		return queueError("work_queue_worker_submit_disabled", "tools.work-queue.allow-submit is false for this worker")
	}
	return nil
}

// submitIntent commits staged Work. Existing Work IDs are idempotent no-ops;
// the pool's pending Work (available or claimed) may not exceed pending_limit.
func (o *controlOptions) submitIntent(ctx context.Context, runtime WorkQueueRuntimeRole, intentID any, parameters any) (ControlReceipt, error) {
	if err := o.requireSubmitAllowed(runtime); err != nil {
		return ControlReceipt{}, err
	}
	policy, err := o.requirePolicy()
	if err != nil {
		return ControlReceipt{}, err
	}
	queue, err := o.queue(runtime.Role, policy)
	if err != nil {
		return ControlReceipt{}, err
	}
	latest, err := queue.Load(ctx)
	if err != nil {
		return ControlReceipt{}, err
	}
	inherited, err := o.inheritWorkerSubmission(latest.State, runtime, parameters)
	if err != nil {
		return ControlReceipt{}, err
	}
	works, err := NormalizeSubmitParameters(inherited, policy)
	if err != nil {
		return ControlReceipt{}, err
	}
	if err := o.resolveAdmissionResources(ctx, works); err != nil {
		return ControlReceipt{}, err
	}
	workIDs := make([]string, len(works))
	for index, work := range works {
		workIDs[index], _ = work["work_id"].(string)
	}
	published, err := queue.Publish(ctx, "submit", WorkIDsParameters{WorkIDs: workIDs}, func(state Projection, _ Request) ([]Operation, error) {
		if runtime.Role == "worker" {
			if _, err := o.workerParent(state, runtime); err != nil {
				return nil, err
			}
		}
		pending := map[string]int{}
		for _, work := range state.Works {
			if work.State == "available" || work.State == "claimed" {
				pending[work.Pool]++
			}
		}
		fresh := []Operation{}
		for _, work := range works {
			workID, _ := work["work_id"].(string)
			if _, exists := state.Works[workID]; exists {
				continue
			}
			pool, _ := work["pool"].(string)
			pending[pool]++
			if pending[pool] > policy.PendingLimit {
				return nil, queueError("work_queue_pending_limit", "pool %s would exceed its pending_limit of %d", pool, policy.PendingLimit)
			}
			operation, err := canonicalGeneric(work)
			if err != nil {
				return nil, err
			}
			fresh = append(fresh, operation)
		}
		return fresh, nil
	})
	if err != nil {
		return ControlReceipt{}, err
	}
	controlLog.Printf("intent.submit.committed works=%d recovered=%t", len(works), published.Recovered)
	receipt := ControlReceipt{IntentID: intentID, RequestID: published.Request.ID, Status: "committed"}
	if published.Commit != nil {
		receipt.CommitID = published.Commit.ID
	}
	return receipt, nil
}

// refreshObservations reads unresolved external edges of the pool's available
// Work whose predecessors completed, in dispatch order, bounded by the refresh
// budget. Read failures leave the edge unsatisfied; they never block the dispatch.
func (o *controlOptions) refreshObservations(ctx context.Context, state Projection, parameters DispatchParameters) []ObservationOperation {
	budget := min(128, OperationsPerCommit-parameters.MaxClaims)
	if o.resolver == nil || budget == 0 {
		return nil
	}
	candidates := []*WorkState{}
	for _, work := range state.Works {
		if work.Pool != parameters.Pool || work.State != "available" {
			continue
		}
		if _, ok := parameters.Profiles[work.WorkerProfile]; !ok {
			continue
		}
		if slices.ContainsFunc(work.DependsOn, func(edge Dependency) bool {
			return edge.Kind == "work" && (state.Works[edge.WorkID] == nil || state.Works[edge.WorkID].State != "completed")
		}) {
			continue
		}
		candidates = append(candidates, work)
	}
	slices.SortFunc(candidates, func(a, b *WorkState) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return FIFOCompare(a.Position, b.Position)
	})
	keys := map[string]bool{}
	edges := []Dependency{}
	approvals := 0
	for _, work := range candidates {
		for _, edge := range work.DependsOn {
			if edge.Kind == "work" || len(edges) >= budget {
				continue
			}
			key := GateKey(*edge.Resource, edge.Condition)
			if observation, ok := state.Observations[key]; (!ok || observation.State != "ready") && !keys[key] {
				keys[key] = true
				edges = append(edges, edge)
				if edge.Condition == "approved" {
					approvals++
				}
			}
		}
	}
	if len(edges) == 0 {
		return nil
	}
	observations, err := o.resolver.resolveExternalEdges(ctx, edges, len(edges), min(512, len(edges)*2+approvals))
	if err != nil {
		logFailure(controlLog, "dependencies.refresh.failed", err)
		o.runtime.Warning("Work queue dependency refresh failed; external edges stay unsatisfied.")
		return nil
	}
	return observations
}

// allowedWorkerWorkflows are the worker workflow paths this dispatcher's
// compiled dispatch-workflow config allows it to launch.
func allowedWorkerWorkflows(config object) map[string]bool {
	listed, _ := config["workflows"].([]any)
	files, _ := config["workflow_files"].(object)
	names, _ := config["work_queue_workflows"].([]any)
	allowed := map[string]bool{}
	for _, value := range names {
		name, ok := value.(string)
		file, isString := files[name].(string)
		if ok && slices.Contains(listed, any(name)) && isString {
			allowed[".github/workflows/"+name+file] = true
		}
	}
	return allowed
}

// supportsAwContext reports whether a launched workflow accepts aw_context.
func supportsAwContext(config object, workflow string) bool {
	names, _ := config["aw_context_workflows"].([]any)
	files, _ := config["workflow_files"].(object)
	for _, name := range names {
		key := jsStringValue(name, true)
		file, present := files[key]
		if ".github/workflows/"+key+jsStringValue(file, present) == workflow {
			return true
		}
	}
	return false
}

// controlJSON is JSON.stringify of value (no HTML escaping).
func controlJSON(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

// launchDispatch re-checks the Dispatch's workflow against the allowlist, posts
// the worker launch and reads back the created run, then records
// Dispatch{started} with that run and revision, or a launch_failed Release.
func (o *controlOptions) launchDispatch(ctx context.Context, policy *PolicyEnv, dispatch *DispatchState, allowed map[string]bool) LaunchReceipt {
	dispatchID := dispatch.DispatchID
	failure := ""
	var launch *LaunchEvidence
	if !allowed[dispatch.Workflow] {
		controlLog.Printf("launch.workflow.not_allowlisted allowed=%d", len(allowed))
		failure = "not_allowlisted"
	} else if evidence, err := o.postLaunch(ctx, dispatch); err != nil {
		logFailure(controlLog, "launch.post.failed", err)
		failure = LaunchFailureReason(err)
	} else {
		launch = &evidence
	}
	queue, err := o.queue("dispatcher", policy)
	if err == nil {
		_, err = queue.Publish(ctx, "launch", DispatchIDParameters{DispatchID: dispatchID}, func(state Projection, _ Request) ([]Operation, error) {
			current := state.Dispatches[dispatchID]
			if current == nil || current.State != "reserved" {
				return nil, nil
			}
			if launch == nil {
				return ReleaseOperations(state, dispatchID, "launch_failed", policy), nil
			}
			operation, err := Op(DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: launch.RunID, Revision: launch.Revision})
			return []Operation{operation}, err
		})
	}
	if err != nil {
		logFailure(controlLog, "launch.record.failed", err)
		o.runtime.Warning("Work queue could not record the launch of " + dispatchID + "; maintenance resolves the dispatch.")
	}
	if failure != "" {
		return LaunchReceipt{DispatchID: dispatchID, State: "launch_failed", Reason: failure}
	}
	return LaunchReceipt{DispatchID: dispatchID, State: "started"}
}

// postLaunch posts one worker launch and returns its verified run.
func (o *controlOptions) postLaunch(ctx context.Context, dispatch *DispatchState) (LaunchEvidence, error) {
	client, err := o.launchClient()
	if err != nil {
		return LaunchEvidence{}, err
	}
	owner, repo, err := o.runtime.Repository()
	if err != nil {
		return LaunchEvidence{}, err
	}
	assignment, err := controlJSON(WorkQueueAssignmentInput{Version: Version, DispatchID: dispatch.DispatchID})
	if err != nil {
		return LaunchEvidence{}, err
	}
	inputs := map[string]string{"work_queue_assignment": assignment}
	if supportsAwContext(o.config, dispatch.Workflow) {
		if awContext, err := launchAwContextInput(o.runtime, o.payload); err != nil {
			controlLog.Printf("launch.aw_context.failed")
			o.runtime.Warning("Work queue worker launched without trace context: context creation failed.")
		} else {
			inputs["aw_context"] = awContext
		}
	}
	destination := QueueDestination{Owner: owner, Repo: repo, Workflow: dispatch.Workflow}
	if targetRef := o.config["target-ref"]; jsTruthy(targetRef, true) {
		ref, ok := targetRef.(string)
		if !ok {
			return LaunchEvidence{}, plainError("work_queue_dispatch_ref_missing")
		}
		destination.Ref = ref
	} else {
		destination.Ref = o.runtime.Getenv("GITHUB_REF")
	}
	response, err := PostQueueDispatch(ctx, client, destination, inputs)
	if err != nil {
		return LaunchEvidence{}, err
	}
	return LaunchedRunEvidence(ctx, client, destination, response)
}

// dispatchQueueIntent claims the pool's next eligible Work (priority, then
// FIFO) and launches one worker per Dispatch. Pool limits come from the
// compiled policy environment on every run.
func (o *controlOptions) dispatchQueueIntent(ctx context.Context, message object, remaining int) (ControlReceipt, error) {
	runtime, err := o.queueRuntime()
	if err != nil {
		return ControlReceipt{}, err
	}
	requested := object{}
	for key, value := range message {
		if key != "intent_id" && key != "type" {
			requested[key] = value
		}
	}
	if kind, typed := message["type"]; typed && kind != "work_queue_dispatch_next" {
		return ControlReceipt{}, queueError("work_queue_intent_invalid", "unsupported queue control message")
	}
	if runtime.Role != "dispatcher" {
		return ControlReceipt{}, queueError("work_queue_worker_dispatch_unsupported", "only dispatchers publish dispatch_next")
	}
	normalized, err := NormalizeDispatchParameters(requested)
	if err != nil {
		return ControlReceipt{}, err
	}
	if normalized.MaxDispatches > remaining {
		return ControlReceipt{}, queueError("work_queue_dispatch_budget_exceeded", "dispatch request exceeds the run's dispatch budget")
	}
	policy, err := o.requirePolicy()
	if err != nil {
		return ControlReceipt{}, err
	}
	pool, err := PoolEnvOf(policy, normalized.Pool)
	if err != nil {
		return ControlReceipt{}, err
	}
	// Claims go only to workers this dispatcher is compiled to launch; replay pins them to the request.
	allowed := allowedWorkerWorkflows(o.config)
	profiles := map[string]DispatchProfile{}
	for _, worker := range policy.Workers {
		if workflow := WorkerWorkflow(worker); allowed[workflow] {
			profiles[worker] = DispatchProfile{Workflow: workflow}
		}
	}
	if len(profiles) == 0 {
		return ControlReceipt{}, queueError("work_queue_worker_not_allowlisted", "pool %s has no worker profile in this dispatcher's dispatch-workflow allowlist", normalized.Pool)
	}
	controlLog.Printf("dispatch.profiles.allowlisted profiles=%d excluded=%d", len(profiles), len(policy.Workers)-len(profiles))
	parameters := DispatchParameters{Pool: normalized.Pool, MaxClaims: normalized.MaxClaims, MaxDispatches: normalized.MaxDispatches, Concurrency: pool.Concurrency, Profiles: profiles}
	intentID := message["intent_id"]
	if o.isStaged() {
		return ControlReceipt{IntentID: intentID, Status: "committed", DispatchOutcome: &DispatchOutcome{Launches: []LaunchReceipt{}}}, nil
	}
	queue, err := o.queue("dispatcher", policy)
	if err != nil {
		return ControlReceipt{}, err
	}
	latest, err := queue.Load(ctx)
	if err != nil {
		return ControlReceipt{}, err
	}
	observations := o.refreshObservations(ctx, latest.State, parameters)
	published, err := queue.Publish(ctx, "dispatch_next", parameters, func(state Projection, request Request) ([]Operation, error) {
		return planDispatchWithObservations(state, parameters, request.ID, observations)
	})
	if err != nil {
		return ControlReceipt{}, err
	}
	dispatches := []*DispatchState{}
	for _, id := range published.State.DispatchOrder() {
		if dispatch := published.State.Dispatches[id]; dispatch.RequestID == published.Request.ID {
			dispatches = append(dispatches, dispatch)
		}
	}
	launches := []LaunchReceipt{}
	for _, dispatch := range dispatches {
		if dispatch.State == "reserved" {
			launches = append(launches, o.launchDispatch(ctx, policy, dispatch, allowed))
		}
	}
	controlLog.Printf("intent.dispatch.complete dispatches=%d launches=%d", len(dispatches), len(launches))
	receipt := ControlReceipt{IntentID: intentID, RequestID: published.Request.ID, Status: "committed", DispatchOutcome: &DispatchOutcome{Dispatches: len(dispatches), Launches: launches}}
	if published.Commit != nil {
		receipt.CommitID = published.Commit.ID
	}
	return receipt, nil
}

// planDispatchWithObservations plans a dispatch_next commit: changed
// Observations, then the Claims planned with them. A new ready approval grants
// one pinned successor, so it is committed only with that Claim.
func planDispatchWithObservations(state Projection, parameters DispatchParameters, requestID string, observations []ObservationOperation) ([]Operation, error) {
	changed := []ObservationOperation{}
	for _, observation := range observations {
		next, err := CanonicalValue(observation)
		if err != nil {
			return nil, err
		}
		current := []byte("null")
		if existing, ok := state.Observations[GateKey(observation.Resource, observation.Condition)]; ok {
			if current, err = CanonicalValue(existing); err != nil {
				return nil, err
			}
		}
		if !bytes.Equal(current, next) {
			changed = append(changed, observation)
		}
	}
	plan := func(overlay []ObservationOperation) (Decision, error) {
		observed := state.Clone()
		for _, observation := range overlay {
			observed.Observations[GateKey(observation.Resource, observation.Condition)] = observation
		}
		return PlanDispatch(observed, parameters, requestID)
	}
	decision, err := plan(changed)
	if err != nil {
		return nil, err
	}
	granted := map[string]bool{}
	for _, claim := range decision.Operations {
		if work := state.Works[claim.WorkID]; work != nil {
			if gate := approvalGate(work.WorkDefinition); gate != nil {
				granted[GateKey(*gate.Resource, gate.Condition)] = true
			}
		}
	}
	fresh := []ObservationOperation{}
	for _, observation := range changed {
		if observation.Condition != "approved" || observation.State != "ready" || granted[GateKey(observation.Resource, observation.Condition)] {
			fresh = append(fresh, observation)
		}
	}
	if len(fresh) != len(changed) {
		if decision, err = plan(fresh); err != nil {
			return nil, err
		}
	}
	controlLog.Printf("dispatch.plan claims=%d observations=%d deferred_approvals=%d", len(decision.Operations), len(fresh), len(changed)-len(fresh))
	operations := make([]Operation, 0, len(fresh)+len(decision.Operations))
	for _, observation := range fresh {
		operation, err := Op(observation)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	for _, claim := range decision.Operations {
		operation, err := Op(claim)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

// projectAfterControls is the best-effort Issue projection after committed controls.
func (o *controlOptions) projectAfterControls(ctx context.Context) {
	if projectIssues == nil {
		return
	}
	policy, err := o.requirePolicy()
	var client GitHub
	if err == nil {
		client, err = o.runtime.GitHub(TokenProjector)
	}
	if err != nil {
		logFailure(controlLog, "issues.project.failed", err)
		o.runtime.Warning("Work queue Issue projection failed; maintenance retries it.")
		return
	}
	projectIssues(ctx, o.runtime, client, policy, nil)
}

// intentMessage is {intent_id, ...parameters} as JavaScript spreads it.
func intentMessage(intent object) object {
	message := object{"intent_id": intent["intent_id"]}
	switch parameters := intent["parameters"].(type) {
	case object:
		for key, value := range parameters {
			message[key] = value
		}
	case []any:
		for index, value := range parameters {
			message[fmt.Sprint(index)] = value
		}
	case string:
		for index, unit := range utf16.Encode([]rune(parameters)) {
			message[fmt.Sprint(index)] = string(utf16.Decode([]uint16{unit}))
		}
	}
	return message
}

// processIntents turns parsed staged intents into receipts and returns the
// dispatch budget left.
func (o *controlOptions) processIntents(ctx context.Context, intents []object, errs []IntentError, maxDispatches int) ([]ControlReceipt, int, error) {
	runtime, err := o.queueRuntime()
	if err != nil {
		return nil, 0, err
	}
	remaining := maxDispatches
	if runtime.Role == "dispatcher" && len(intents) == 0 && len(errs) == 0 {
		return []ControlReceipt{blockedReceipt("work_queue_dispatcher_intents_missing", nil)}, remaining, nil
	}
	if invalid := ValidatePreparedPlanIntentBatch(intents, errs); invalid != "" {
		return []ControlReceipt{blockedReceipt(invalid, nil)}, remaining, nil
	}
	receipts := []ControlReceipt{}
	for _, failure := range errs {
		var intentID any
		if failure.IntentID != "" {
			intentID = failure.IntentID
		}
		receipts = append(receipts, blockedReceipt(failure.Reason, intentID))
	}
	committed := false
	for _, intent := range intents {
		receipt, err := o.processIntent(ctx, runtime, intent, remaining)
		if err != nil {
			logFailure(controlLog, "intent.process.blocked", err)
			receipts = append(receipts, blockedReceipt(ControlErrorCode(err), intent["intent_id"]))
			continue
		}
		remaining -= receipt.dispatchCount()
		receipts = append(receipts, receipt)
		committed = committed || !o.isStaged()
	}
	if committed {
		o.projectAfterControls(ctx)
	}
	return receipts, remaining, nil
}

func (o *controlOptions) processIntent(ctx context.Context, runtime WorkQueueRuntimeRole, intent object, remaining int) (ControlReceipt, error) {
	switch {
	case intent["kind"] == "dispatch_next":
		return o.dispatchQueueIntent(ctx, intentMessage(intent), remaining)
	case o.isStaged():
		if err := o.requireSubmitAllowed(runtime); err != nil {
			return ControlReceipt{}, err
		}
		return ControlReceipt{IntentID: intent["intent_id"], Status: "committed"}, nil
	}
	return o.submitIntent(ctx, runtime, intent["intent_id"], intent["parameters"])
}

// configuredDispatchBudget is the run's dispatch budget: explicit (the step's
// GH_AW_WORK_QUEUE_DISPATCH_BUDGET), else config.max, else
// GH_AW_WORK_QUEUE_MAX_DISPATCHES, else 1.
func configuredDispatchBudget(explicit *float64, config object, env map[string]string) (int, error) {
	invalid := queueError("ledger_invalid", "invalid run dispatch budget")
	if explicit != nil {
		if !isSafeIntegerFloat(*explicit) || *explicit < 0 || *explicit > 4096 {
			return 0, invalid
		}
		return int(*explicit), nil
	}
	if limit, ok := config["max"]; ok && limit != nil {
		budget, err := integer(limit, 0, 4096, "run dispatch budget")
		return int(budget), err
	}
	raw, ok := env["GH_AW_WORK_QUEUE_MAX_DISPATCHES"]
	if !ok {
		return 1, nil
	}
	if !dispatchBudgetPattern.MatchString(raw) {
		return 0, plainError("work_queue_dispatch_budget_invalid")
	}
	number, _ := jsNumberFromString(raw)
	if !isSafeIntegerFloat(number) || number > 4096 {
		return 0, invalid
	}
	return int(number), nil
}

var (
	dispatchBudgetPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]*)$`)
	jsDecimalPattern      = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
)

// jsNumberFromString is JavaScript Number(text); ok is false for NaN.
func jsNumberFromString(text string) (float64, bool) {
	text = strings.TrimFunc(text, jsWhitespace)
	switch text {
	case "":
		return 0, true
	case "Infinity", "+Infinity":
		return math.Inf(1), true
	case "-Infinity":
		return math.Inf(-1), true
	}
	if len(text) > 2 && text[0] == '0' {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[text[1]]
		if base != 0 {
			value, err := strconv.ParseUint(text[2:], base, 64)
			if err != nil {
				return math.NaN(), false
			}
			return float64(value), true
		}
	}
	if !jsDecimalPattern.MatchString(text) {
		return math.NaN(), false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return math.NaN(), false
	}
	return value, true
}

// isSafeIntegerFloat is Number.isSafeInteger(value).
func isSafeIntegerFloat(value float64) bool {
	return value == math.Trunc(value) && math.Abs(value) <= float64(maxSafeInteger)
}

// defaultControlIntentPath is the staged control intent file of this runner.
func defaultControlIntentPath(runtime *Runtime) string {
	temp := runtime.Getenv("RUNNER_TEMP")
	if temp == "" {
		temp = "/tmp"
	}
	return filepath.Join(temp, "gh-aw", "safeoutputs", "work-queue", "work-queue.intents.jsonl")
}

// runControls processes this job's staged intents and publishes
// work_queue_requests; it fails only when an intent is blocked or a dispatcher
// staged none.
func (o *controlOptions) runControls(ctx context.Context, explicitBudget *float64) error {
	path := o.runtime.Getenv("GH_AW_WORK_QUEUE_INTENTS")
	if path == "" {
		path = defaultControlIntentPath(o.runtime)
	}
	receipts, remaining, err := func() ([]ControlReceipt, int, error) {
		batch, err := ReadStagedIntentBatch(path)
		if err != nil {
			return nil, 0, err
		}
		budget, err := configuredDispatchBudget(explicitBudget, o.config, o.runtime.Env)
		if err != nil {
			return nil, 0, err
		}
		return o.processIntents(ctx, batch.Intents, batch.Errors, budget)
	}()
	if err != nil {
		logFailure(controlLog, "controls.blocked", err)
		receipts, remaining = []ControlReceipt{blockedReceipt("staged_queue_intents_invalid", nil)}, 0
	}
	result := NewControlResult(receipts, remaining)
	encoded, err := controlJSON(result)
	if err != nil {
		return err
	}
	if err := o.runtime.SetOutput("work_queue_requests", encoded); err != nil {
		return err
	}
	if err := o.runtime.SetOutput("work_queue_controls_status", result.Status); err != nil {
		return err
	}
	o.runtime.Info(fmt.Sprintf("Work queue controls: %s; %d receipts", result.Status, len(receipts)))
	if err := o.runtime.Summary(result.Summary); err != nil {
		return err
	}
	if !result.Success {
		return errors.New(controlFailure(receipts))
	}
	return nil
}
