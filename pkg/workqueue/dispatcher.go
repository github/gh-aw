//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"fmt"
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

// DispatcherConfig is the compiled GH_AW_WORK_QUEUE_DISPATCHER of a pool dispatcher.
type DispatcherConfig struct {
	Pool      string `json:"pool"`
	Parallel  int    `json:"parallel"`
	Retry     int    `json:"retry"`
	Frequency string `json:"frequency"`
}

// ParseDispatcherConfig parses GH_AW_WORK_QUEUE_DISPATCHER.
func ParseDispatcherConfig(raw string) (DispatcherConfig, error) {
	invalid := func(message string) error { return queueError("dispatcher_invalid", "%s", message) }
	if raw == "" {
		return DispatcherConfig{}, invalid("GH_AW_WORK_QUEUE_DISPATCHER is missing; recompile the workflows")
	}
	value, err := decodeStrict([]byte(raw))
	if err != nil {
		return DispatcherConfig{}, invalid("GH_AW_WORK_QUEUE_DISPATCHER must be a JSON object")
	}
	record, err := closed(value, []string{"pool", "parallel", "retry", "frequency"}, nil, "dispatcher config", "dispatcher_invalid")
	if err != nil {
		return DispatcherConfig{}, err
	}
	pool, ok := record["pool"].(string)
	if !ok || pool == "" || len(pool) > 256 {
		return DispatcherConfig{}, invalid("pool must be a nonempty string of at most 256 bytes")
	}
	parallel, err := integer(record["parallel"], 1, 4096, "parallel")
	if err != nil {
		return DispatcherConfig{}, invalid("parallel must be an integer in 1..4096")
	}
	retry, err := integer(record["retry"], 1, 16, "retry")
	if err != nil {
		return DispatcherConfig{}, invalid("retry must be an integer in 1..16")
	}
	frequency, ok := record["frequency"].(string)
	if !ok || !dispatcherFrequency.MatchString(frequency) {
		return DispatcherConfig{}, invalid("frequency must be a schedule expression of at most 128 letters, digits, spaces, and : + - * / ,")
	}
	return DispatcherConfig{Pool: pool, Parallel: int(parallel), Retry: int(retry), Frequency: frequency}, nil
}

// dispatcherPolicy is the compiled policy a dispatcher tick requires.
func dispatcherPolicy(runtime *Runtime) (*PolicyEnv, error) {
	policy, err := ReadPolicyEnv(runtime.Env)
	if err != nil {
		return nil, err
	}
	if policy == nil {
		return nil, queueError("policy_missing", "work queue tasks require the compiled policy environment")
	}
	return policy, nil
}

// GarbageCounts are the Work one garbage collection cancelled per reason.
type GarbageCounts struct {
	DeadlineExceeded int `json:"deadline_exceeded"`
	DependencyFailed int `json:"dependency_failed"`
}

// CollectGarbage cancels expired and unreachable available Work of one pool as
// reconciler, in commits of at most OperationsPerCommit cancellations.
func CollectGarbage(ctx context.Context, runtime *Runtime, policy *PolicyEnv, pool string) (GarbageCounts, error) {
	cutoff := runtime.Now().UnixMilli()
	queue, err := runtime.OpenQueue("reconciler", policy)
	if err != nil {
		return GarbageCounts{}, err
	}
	loaded, err := queue.Load(ctx)
	if err != nil {
		return GarbageCounts{}, err
	}
	latest := loaded.State
	counts := GarbageCounts{}
	cancelBatch := func(workIDs []string, reason string) error {
		for offset := 0; offset < len(workIDs); offset += OperationsPerCommit {
			ids := workIDs[offset:min(offset+OperationsPerCommit, len(workIDs))]
			candidates := map[string]struct{}{}
			for _, id := range ids {
				candidates[id] = struct{}{}
			}
			published, err := queue.Publish(ctx, "cancel_work", CancelWorkParameters{WorkIDs: ids, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
				expired, unreachable := GarbageWork(state, pool, cutoff, candidates)
				planned := unreachable
				if reason == "deadline_exceeded" {
					planned = expired
				}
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
				if reason == "deadline_exceeded" {
					counts.DeadlineExceeded += len(published.Commit.Operations)
				} else {
					counts.DependencyFailed += len(published.Commit.Operations)
				}
			}
		}
		return nil
	}
	expired, _ := GarbageWork(latest, pool, cutoff, nil)
	if err := cancelBatch(expired, "deadline_exceeded"); err != nil {
		return counts, err
	}
	_, unreachable := GarbageWork(latest, pool, cutoff, nil)
	if err := cancelBatch(unreachable, "dependency_failed"); err != nil {
		return counts, err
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
func dispatchTasks(ctx context.Context, runtime *Runtime, payload object, policy *PolicyEnv, dispatcher DispatcherConfig) (ControlReceipt, error) {
	start := runtime.Now()
	attributes := []telemetryAttribute{{Key: "gh-aw.work_queue.operation", Value: "dispatch"}, {Key: "gh-aw.work_queue.pool", Value: dispatcher.Pool}}
	receipt, budget, err := dispatchPoolTick(ctx, runtime, payload, policy, dispatcher)
	if budget > 0 {
		attributes = append(attributes, telemetryAttribute{Key: "gh-aw.work_queue.dispatch.budget", Value: int64(budget)})
	}
	if err != nil {
		// An allowlisted code only: error messages can carry URLs or credentials.
		attributes = append(attributes, telemetryAttribute{Key: "gh-aw.work_queue.error.type", Value: ControlErrorCode(err)})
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
	if traceID := runtime.Getenv("GITHUB_AW_OTEL_TRACE_ID"); spanExporter != nil && dispatcherTraceID.MatchString(traceID) && traceID != strings.Repeat("0", 32) {
		spanExporter(runtime.Getenv, "work_queue.dispatch", attributes, start, runtime.Now(), err != nil)
	}
	return receipt, err
}

// dispatchPoolTick is the dispatch state of a tick; budget is 0 until the pool resolved.
func dispatchPoolTick(ctx context.Context, runtime *Runtime, payload object, policy *PolicyEnv, dispatcher DispatcherConfig) (ControlReceipt, int, error) {
	pool, err := PoolEnvOf(policy, dispatcher.Pool)
	if err != nil {
		return ControlReceipt{}, 0, err
	}
	effective := *policy
	if attempts := min(pool.MaxAttempts, dispatcher.Retry); attempts != pool.MaxAttempts {
		effective.Pools = map[string]PoolEnv{}
		for name, entry := range policy.Pools {
			effective.Pools[name] = entry
		}
		pool.MaxAttempts = attempts
		effective.Pools[dispatcher.Pool] = pool
	}
	budget := min(dispatcher.Parallel, maxTickClaims)
	queueClient, err := runtime.GitHub(TokenQueue)
	if err != nil {
		return ControlReceipt{}, budget, err
	}
	resolver, err := newCompilerDependencyResolver(runtime, queueClient)
	if err != nil {
		return ControlReceipt{}, budget, err
	}
	dispatchClient, err := runtime.GitHub(TokenDispatch)
	if err != nil {
		return ControlReceipt{}, budget, err
	}
	options := &controlOptions{runtime: runtime, payload: payload, config: dispatcherWorkflowConfig(policy.Workers), policy: &effective, role: "dispatcher", roleSet: true, resolver: resolver, dispatchClient: dispatchClient}
	receipt, err := options.dispatchQueueIntent(ctx, object{"pool": dispatcher.Pool, "max_claims": jsonInteger(budget), "max_dispatches": jsonInteger(budget)}, budget)
	if err != nil {
		return ControlReceipt{}, budget, err
	}
	controlLog.Printf("dispatcher.tick.complete dispatches=%d budget=%d", receipt.dispatchCount(), budget)
	return receipt, budget, nil
}

// runDispatcherTick is the entry point of a generated wq-<pool>.yml workflow.
// A queue error fails the step; a failed launch returned its Work to the pool.
func runDispatcherTick(ctx context.Context, runtime *Runtime) error {
	payload, err := runtime.Event()
	if err != nil {
		return err
	}
	dispatcher, err := ParseDispatcherConfig(runtime.Getenv("GH_AW_WORK_QUEUE_DISPATCHER"))
	if err != nil {
		return err
	}
	policy, err := dispatcherPolicy(runtime)
	if err != nil {
		return err
	}
	collected := GarbageCounts{}
	receipt := ControlReceipt{Status: "committed", DispatchOutcome: &DispatchOutcome{Launches: []LaunchReceipt{}}}
	for _, state := range dispatcherTickStates {
		runtime.Info("Work queue dispatcher: state " + state)
		switch state {
		case "gc":
			if collected, err = CollectGarbage(ctx, runtime, policy, dispatcher.Pool); err != nil {
				runtime.Warning(fmt.Sprintf("Work queue garbage collection failed (%s); dispatching without it", ControlErrorCode(err)))
				collected = GarbageCounts{}
			}
		case "dispatch":
			if receipt, err = dispatchTasks(ctx, runtime, payload, policy, dispatcher); err != nil {
				return err
			}
		}
	}
	dispatches := receipt.dispatchCount()
	// Cards and boards follow the claims this tick made; the projection never fails the job.
	if policy.Issues != nil && projectIssues != nil {
		if client, err := runtime.GitHub(TokenProjector); err == nil {
			projectIssues(ctx, runtime, client, policy, nil)
		} else {
			runtime.Warning("Work queue Issue projection failed; maintenance retries it.")
		}
	}
	result := NewControlResult([]ControlReceipt{receipt}, min(dispatcher.Parallel, maxTickClaims)-dispatches)
	encoded, err := controlJSON(result)
	if err != nil {
		return err
	}
	if err := runtime.SetOutput("work_queue_requests", encoded); err != nil {
		return err
	}
	runtime.Info(fmt.Sprintf("Work queue dispatcher: pool %s (frequency %s); collected %d expired, %d unreachable; %d dispatches", dispatcher.Pool, dispatcher.Frequency, collected.DeadlineExceeded, collected.DependencyFailed, dispatches))
	summary := ""
	if collected.DeadlineExceeded != 0 || collected.DependencyFailed != 0 {
		summary = fmt.Sprintf("Work queue garbage collection: %d expired, %d unreachable.\n\n", collected.DeadlineExceeded, collected.DependencyFailed)
	}
	return runtime.Summary(summary + result.Summary)
}

// AddedTasks is the outcome of a producer submission.
type AddedTasks struct {
	WorkIDs   []string `json:"work_ids"`
	RequestID string   `json:"request_id"`
	CommitID  string   `json:"commit_id,omitempty"`
}

// addTasks submits Work as a producer. Existing Work IDs are no-ops; the
// pool's pending_limit applies.
func addTasks(ctx context.Context, runtime *Runtime, payload object, policy *PolicyEnv, tasks []any) (AddedTasks, error) {
	if policy == nil {
		var err error
		if policy, err = dispatcherPolicy(runtime); err != nil {
			return AddedTasks{}, err
		}
	}
	works, err := NormalizeSubmitParameters(object{"nodes": tasks}, policy)
	if err != nil {
		return AddedTasks{}, err
	}
	workIDs := make([]string, len(works))
	for index, work := range works {
		workIDs[index], _ = work["work_id"].(string)
	}
	client, err := runtime.GitHub(TokenQueue)
	if err != nil {
		return AddedTasks{}, err
	}
	resolver, err := newCompilerDependencyResolver(runtime, client)
	if err != nil {
		return AddedTasks{}, err
	}
	options := &controlOptions{runtime: runtime, payload: payload, config: object{}, policy: policy, resolver: resolver}
	receipt, err := options.submitIntent(ctx, WorkQueueRuntimeRole{Role: "producer"}, nil, object{"nodes": tasks})
	if err != nil {
		return AddedTasks{}, err
	}
	return AddedTasks{WorkIDs: workIDs, RequestID: receipt.RequestID, CommitID: receipt.CommitID}, nil
}

// jsonInteger is n as a decoded JSON number.
func jsonInteger(n int) json.Number { return json.Number(strconv.Itoa(n)) }
