//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// The pool dispatcher (`gh aw work-queue step dispatch`): one tick of a generated wq-<pool>.yml
// workflow collects garbage, then claims and launches, then projects Issues.

// maxTickClaims bounds the Claims of one tick; it leaves the observation
// refresh its full 128 inside the 256-operation commit bound.
const maxTickClaims = 128

// dispatcherTickStates are the ordered states of one pool dispatcher tick.
var dispatcherTickStates = []string{"gc", "dispatch"}

var (
	dispatcherFrequency = regexp.MustCompile(`^[A-Za-z0-9:+*/, -]{1,128}$`)
	dispatcherTraceID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// dispatcherConfig is the compiled GH_AW_WORK_QUEUE_DISPATCHER of a pool dispatcher.
type dispatcherConfig struct {
	Pool      string `json:"pool"`
	Parallel  int    `json:"parallel"`
	Retry     int    `json:"retry"`
	Frequency string `json:"frequency"`
}

// parseDispatcherConfig parses GH_AW_WORK_QUEUE_DISPATCHER.
func parseDispatcherConfig(raw string) (dispatcherConfig, error) {
	invalid := func(message string) error { return queueError("dispatcher_invalid", "%s", message) }
	if raw == "" {
		return dispatcherConfig{}, invalid("GH_AW_WORK_QUEUE_DISPATCHER is missing; recompile the workflows")
	}
	value, err := decodeStrict([]byte(raw))
	if err != nil {
		return dispatcherConfig{}, invalid("GH_AW_WORK_QUEUE_DISPATCHER must be a JSON object")
	}
	record, err := closed(value, []string{"pool", "parallel", "retry", "frequency"}, nil, "dispatcher config", "dispatcher_invalid")
	if err != nil {
		return dispatcherConfig{}, err
	}
	pool, ok := record["pool"].(string)
	if !ok || pool == "" || len(pool) > 256 {
		return dispatcherConfig{}, invalid("pool must be a nonempty string of at most 256 bytes")
	}
	parallel, err := integer(record["parallel"], 1, 4096, "parallel")
	if err != nil {
		return dispatcherConfig{}, invalid("parallel must be an integer in 1..4096")
	}
	retry, err := integer(record["retry"], 1, 16, "retry")
	if err != nil {
		return dispatcherConfig{}, invalid("retry must be an integer in 1..16")
	}
	frequency, ok := record["frequency"].(string)
	if !ok || !dispatcherFrequency.MatchString(frequency) {
		return dispatcherConfig{}, invalid("frequency must be a schedule expression of at most 128 letters, digits, spaces, and : + - * / ,")
	}
	return dispatcherConfig{Pool: pool, Parallel: int(parallel), Retry: int(retry), Frequency: frequency}, nil
}

// dispatcherPolicy is the compiled policy a dispatcher tick requires.
func dispatcherPolicy(runtime *runtime) (*PolicyEnv, error) {
	policy, err := readPolicyEnv(runtime.Env)
	if err != nil {
		return nil, err
	}
	if policy == nil {
		return nil, queueError("policy_missing", "work queue tasks require the compiled policy environment")
	}
	return policy, nil
}

// garbageCounts are the Work one garbage collection cancelled per reason.
type garbageCounts struct {
	DeadlineExceeded int `json:"deadline_exceeded"`
	DependencyFailed int `json:"dependency_failed"`
	MaxCountExceeded int `json:"max_count_exceeded"`
}

// overflowRounds bounds the max_count passes of one collection; each pass
// re-plans from the latest state, replacing Work another dispatcher claimed.
const overflowRounds = 4

// collectGarbage cancels three kinds of available Work of one pool as reconciler,
// in commits of at most OperationsPerCommit cancellations: expired Work, then
// unreachable Work, then the Work above the pool's max_count (lowest priority,
// then oldest) followed by the Work that eviction made unreachable.
func collectGarbage(ctx context.Context, runtime *runtime, policy *PolicyEnv, pool string) (garbageCounts, error) {
	cutoff := runtime.Now().UnixMilli()
	maxCount := policy.Pools[pool].MaxCount
	queue, err := runtime.OpenQueue("reconciler", policy)
	if err != nil {
		return garbageCounts{}, err
	}
	loaded, err := queue.Load(ctx)
	if err != nil {
		return garbageCounts{}, err
	}
	latest := loaded.State
	counts := garbageCounts{}
	cancelBatch := func(workIDs []string, reason string, collected *int, plan func(Projection, map[string]struct{}) []string) error {
		for offset := 0; offset < len(workIDs); offset += OperationsPerCommit {
			ids := workIDs[offset:min(offset+OperationsPerCommit, len(workIDs))]
			candidates := map[string]struct{}{}
			for _, id := range ids {
				candidates[id] = struct{}{}
			}
			published, err := queue.Publish(ctx, "cancel_work", CancelWorkParameters{WorkIDs: ids, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
				planned := plan(state, candidates)
				operations := make([]Operation, 0, len(planned))
				for _, id := range planned {
					operation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: reason})
					if err != nil {
						return nil, err
					}
					operations = append(operations, operation)
				}
				return operations, nil
			})
			if err != nil {
				return err
			}
			latest = published.State
			if published.Commit != nil {
				*collected += len(published.Commit.Operations)
			}
		}
		return nil
	}
	expiredPlan := func(state Projection, candidates map[string]struct{}) []string {
		expired, _ := garbageWork(state, pool, cutoff, candidates)
		return expired
	}
	unreachablePlan := func(state Projection, candidates map[string]struct{}) []string {
		_, unreachable := garbageWork(state, pool, cutoff, candidates)
		return unreachable
	}
	overflowPlan := func(state Projection, candidates map[string]struct{}) []string {
		return overflowWork(state, pool, maxCount, cutoff, candidates)
	}
	if err := cancelBatch(expiredPlan(latest, nil), "deadline_exceeded", &counts.DeadlineExceeded, expiredPlan); err != nil {
		return counts, err
	}
	collectUnreachable := func() error {
		return cancelBatch(unreachablePlan(latest, nil), "dependency_failed", &counts.DependencyFailed, unreachablePlan)
	}
	if err := collectUnreachable(); err != nil {
		return counts, err
	}
	// Dead Work goes first, so live Work is never evicted to make room for it. A
	// retried publication skips Work claimed meanwhile, so the next round replaces it.
	for range overflowRounds {
		overflow := overflowPlan(latest, nil)
		if len(overflow) == 0 {
			break
		}
		if err := cancelBatch(overflow, "max_count_exceeded", &counts.MaxCountExceeded, overflowPlan); err != nil {
			return counts, err
		}
	}
	if counts.MaxCountExceeded > 0 {
		if err := collectUnreachable(); err != nil {
			return counts, err
		}
	}
	return counts, nil
}

// dispatcherWorkflowConfig is the launch allowlist of a generated dispatcher:
// every compiled worker.
func dispatcherWorkflowConfig(workers []string) object {
	names := make([]any, len(workers))
	files := object{}
	for index, worker := range workers {
		names[index] = worker
		files[worker] = ".lock.yml"
	}
	return object{"workflows": names, "work_queue_workflows": names, "aw_context_workflows": names, "workflow_files": files}
}

// dispatchTasks claims up to `parallel` Work of the pool (priority, then FIFO)
// and launches a worker per Dispatch; `retry` bounds the attempts of
// launch_failed releases.
// It emits one work_queue.dispatch span of counts only: no Work, Dispatch or payload.
func dispatchTasks(ctx context.Context, runtime *runtime, payload object, policy *PolicyEnv, dispatcher dispatcherConfig) (controlReceipt, error) {
	start := runtime.Now()
	attributes := []telemetryAttribute{{Key: "gh-aw.work_queue.operation", Value: "dispatch"}, {Key: "gh-aw.work_queue.pool", Value: dispatcher.Pool}}
	receipt, budget, err := dispatchPoolTick(ctx, runtime, payload, policy, dispatcher)
	if budget > 0 {
		attributes = append(attributes, telemetryAttribute{Key: "gh-aw.work_queue.dispatch.budget", Value: int64(budget)})
	}
	if err != nil {
		// An allowlisted code only: error messages can carry URLs or credentials.
		attributes = append(attributes, telemetryAttribute{Key: "gh-aw.work_queue.error.type", Value: controlErrorCode(err)})
	} else {
		started := 0
		for _, launch := range receipt.Launches {
			if launch.State == "started" {
				started++
			}
		}
		attributes = append(attributes,
			telemetryAttribute{Key: "gh-aw.work_queue.dispatch.count", Value: int64(receipt.dispatchCount())},
			telemetryAttribute{Key: "gh-aw.work_queue.dispatch.launched", Value: int64(started)},
			telemetryAttribute{Key: "gh-aw.work_queue.dispatch.launch_failed", Value: int64(len(receipt.Launches) - started)})
	}
	if traceID := runtime.Getenv("GITHUB_AW_OTEL_TRACE_ID"); dispatcherTraceID.MatchString(traceID) && traceID != strings.Repeat("0", 32) {
		spanExporter(runtime.Getenv, "work_queue.dispatch", attributes, start, runtime.Now(), err != nil)
	}
	return receipt, err
}

// dispatchPoolTick is the dispatch state of a tick; budget is 0 until the pool resolved.
func dispatchPoolTick(ctx context.Context, runtime *runtime, payload object, policy *PolicyEnv, dispatcher dispatcherConfig) (controlReceipt, int, error) {
	pool, err := poolEnvOf(policy, dispatcher.Pool)
	if err != nil {
		return controlReceipt{}, 0, err
	}
	effective := *policy
	if attempts := min(pool.MaxAttempts, dispatcher.Retry); attempts != pool.MaxAttempts {
		effective.Pools = map[string]PoolEnv{}
		maps.Copy(effective.Pools, policy.Pools)
		pool.MaxAttempts = attempts
		effective.Pools[dispatcher.Pool] = pool
	}
	budget := min(dispatcher.Parallel, maxTickClaims)
	queueClient, err := runtime.GitHub(tokenQueue)
	if err != nil {
		return controlReceipt{}, budget, err
	}
	resolver, err := newCompilerDependencyResolver(runtime, queueClient)
	if err != nil {
		return controlReceipt{}, budget, err
	}
	dispatchClient, err := runtime.GitHub(tokenDispatch)
	if err != nil {
		return controlReceipt{}, budget, err
	}
	options := &controlOptions{runtime: runtime, payload: payload, config: dispatcherWorkflowConfig(policy.Workers), policy: &effective, role: "dispatcher", roleSet: true, resolver: resolver, dispatchClient: dispatchClient}
	receipt, err := options.dispatchQueueIntent(ctx, object{"pool": dispatcher.Pool, "max_claims": jsonInteger(budget), "max_dispatches": jsonInteger(budget)}, budget)
	if err != nil {
		return controlReceipt{}, budget, err
	}
	controlLog.Printf("dispatcher.tick.complete dispatches=%d budget=%d", receipt.dispatchCount(), budget)
	return receipt, budget, nil
}

// runDispatcherTick is the entry point of a generated wq-<pool>.yml workflow.
// A queue error fails the step; a failed launch returned its Work to the pool.
func runDispatcherTick(ctx context.Context, runtime *runtime) error {
	payload, err := runtime.Event()
	if err != nil {
		return err
	}
	dispatcher, err := parseDispatcherConfig(runtime.Getenv("GH_AW_WORK_QUEUE_DISPATCHER"))
	if err != nil {
		return err
	}
	policy, err := dispatcherPolicy(runtime)
	if err != nil {
		return err
	}
	collected := garbageCounts{}
	receipt := controlReceipt{Status: "committed", DispatchOutcome: &DispatchOutcome{Launches: []launchReceipt{}}}
	for _, state := range dispatcherTickStates {
		runtime.Info("Work queue dispatcher: state " + state)
		switch state {
		case "gc":
			if collected, err = collectGarbage(ctx, runtime, policy, dispatcher.Pool); err != nil {
				runtime.Warning(fmt.Sprintf("Work queue garbage collection failed (%s); dispatching without it", controlErrorCode(err)))
				collected = garbageCounts{}
			}
		case "dispatch":
			if receipt, err = dispatchTasks(ctx, runtime, payload, policy, dispatcher); err != nil {
				return err
			}
		}
	}
	dispatches := receipt.dispatchCount()
	// Cards and boards follow the claims this tick made; the projection never fails the job.
	if policy.Issues != nil {
		if client, err := runtime.GitHub(tokenProjector); err == nil {
			projectQueueIssues(ctx, runtime, client, policy, nil)
		} else {
			runtime.Warning("Work queue Issue projection failed; maintenance retries it.")
		}
	}
	result := newControlResult([]controlReceipt{receipt}, min(dispatcher.Parallel, maxTickClaims)-dispatches)
	encoded, err := marshalJSON(result)
	if err != nil {
		return err
	}
	if err := runtime.SetOutput("work_queue_requests", string(encoded)); err != nil {
		return err
	}
	runtime.Info(fmt.Sprintf("Work queue dispatcher: pool %s (frequency %s); collected %d expired, %d unreachable, %d over max_count; %d dispatches", dispatcher.Pool, dispatcher.Frequency, collected.DeadlineExceeded, collected.DependencyFailed, collected.MaxCountExceeded, dispatches))
	summary := ""
	if collected.DeadlineExceeded != 0 || collected.DependencyFailed != 0 || collected.MaxCountExceeded != 0 {
		summary = fmt.Sprintf("Work queue garbage collection: %d expired, %d unreachable", collected.DeadlineExceeded, collected.DependencyFailed)
		if collected.MaxCountExceeded != 0 {
			summary += fmt.Sprintf(", %d over max_count", collected.MaxCountExceeded)
		}
		summary += ".\n\n"
	}
	return runtime.Summary(summary + result.Summary)
}

// addedTasks is the outcome of a producer submission.
type addedTasks struct {
	WorkIDs   []string `json:"work_ids"`
	RequestID string   `json:"request_id"`
	CommitID  string   `json:"commit_id,omitempty"`
}

// addTasks submits Work as a producer. Existing Work IDs are no-ops; the
// pool's pending_limit applies.
func addTasks(ctx context.Context, runtime *runtime, payload object, policy *PolicyEnv, tasks []any) (addedTasks, error) {
	if policy == nil {
		var err error
		if policy, err = dispatcherPolicy(runtime); err != nil {
			return addedTasks{}, err
		}
	}
	works, err := normalizeSubmitParameters(object{"nodes": tasks}, policy)
	if err != nil {
		return addedTasks{}, err
	}
	workIDs := make([]string, len(works))
	for index, work := range works {
		workIDs[index], _ = work["work_id"].(string)
	}
	client, err := runtime.GitHub(tokenQueue)
	if err != nil {
		return addedTasks{}, err
	}
	resolver, err := newCompilerDependencyResolver(runtime, client)
	if err != nil {
		return addedTasks{}, err
	}
	options := &controlOptions{runtime: runtime, payload: payload, config: object{}, policy: policy, resolver: resolver}
	receipt, err := options.submitIntent(ctx, workQueueRuntimeRole{Role: "producer"}, nil, object{"nodes": tasks})
	if err != nil {
		return addedTasks{}, err
	}
	return addedTasks{WorkIDs: workIDs, RequestID: receipt.RequestID, CommitID: receipt.CommitID}, nil
}

// jsonInteger is n as a decoded JSON number.
func jsonInteger(n int) json.Number { return json.Number(strconv.Itoa(n)) }
