//go:build stress

package workqueue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// Local real-Git stress of the work queue (port of .github/scripts/work-queue-stress*.cjs).
// Workers are goroutines publishing through Branch.Publish with the real Git store
// against a local bare repository; no GitHub credentials or network are used.
//
//	go test -tags stress ./pkg/workqueue -run TestStress -count=1
//
// WQ_STRESS_MODE selects one profile (lifecycle, saturation or history) configured
// by WQ_STRESS_{ITEMS,WORKERS,QUEUE_ITEMS,SEED,TIMEOUT_SECONDS} (defaults 128, 4,
// 32, 1, 3600). Without it every profile runs: lifecycle with those parameters,
// saturation with 100000 requested Work, and history with 1280 Work plus Claim
// entities on 2 workers (one checkpoint epoch). The checkpoint request-window and
// checkpoint publication-race cases always run.
//
// The forced compare-and-swap race is a barrier in the planners of two concurrent
// publishers: both plan against the same head, the seed picks the first writer, and
// the second writes only after the first published, so real Git refuses its stale
// candidate and it replans. The JavaScript fault of a lost successful ref response
// has no transport seam here; recovery is exercised by replaying committed requests.

const (
	stressRepository        = "local/queue"
	stressOwner             = "local"
	stressRepo              = "queue"
	stressWorkerID          = "worker"
	stressPublisherWorkflow = ".github/workflows/publisher.lock.yml"
	stressLaunchRef         = "refs/heads/main"
	stressAt                = int64(1800000000000)
	// stressGrantClaims is the Claims one dispatcher run grants; each Claim is its own Dispatch.
	stressGrantClaims = 8
	stressSubmitBatch = 256
	// stressPublicationRounds retries a whole publication after the store's own CAS budget is spent.
	stressPublicationRounds = 8
	stressProbes            = 8
	stressHistoryBatch      = 128
	stressBarrierTimeout    = 30 * time.Second
)

var (
	stressWorkerWorkflow    = workerWorkflow(stressWorkerID)
	stressAdmissionRefusals = []string{"work_queue_pending_limit", "resource_limit", "ledger_limit"}
)

type stressOptions struct {
	mode                                          string
	items, workers, queueItems, seed, timeoutSecs int
	faults                                        bool
}

func stressEnvInt(t *testing.T, name string, fallback, minimum, maximum int) int {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	number, err := strconv.Atoi(value)
	require.NoError(t, err, "%s must be an integer", name)
	require.True(t, number >= minimum && number <= maximum, "%s must be an integer in %d..%d", name, minimum, maximum)
	return number
}

func stressOptionsFromEnv(t *testing.T) stressOptions {
	t.Helper()
	options := stressOptions{
		mode:        os.Getenv("WQ_STRESS_MODE"),
		items:       stressEnvInt(t, "WQ_STRESS_ITEMS", 128, 1, 10000000),
		workers:     stressEnvInt(t, "WQ_STRESS_WORKERS", 4, 2, 32),
		queueItems:  stressEnvInt(t, "WQ_STRESS_QUEUE_ITEMS", 32, 2, 256),
		seed:        stressEnvInt(t, "WQ_STRESS_SEED", 1, 0, 0xffffffff),
		timeoutSecs: stressEnvInt(t, "WQ_STRESS_TIMEOUT_SECONDS", 3600, 1, 86400),
		faults:      true,
	}
	require.Contains(t, []string{"", "lifecycle", "saturation", "history"}, options.mode, "WQ_STRESS_MODE must be lifecycle, saturation or history")
	if options.mode == "history" {
		require.Zero(t, options.items%2, "history mode items must be even: historical Work plus retained Claim entities")
	}
	return options
}

func TestStress(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for the queue Git transport")
	}
	options := stressOptionsFromEnv(t)
	t.Run("checkpoint request window", testStressCheckpointWindow)
	t.Run("checkpoint loses real-Git publication race", testStressCheckpointRace)
	profiles := []stressOptions{}
	if options.mode != "" {
		profiles = append(profiles, options)
	} else {
		lifecycle := options
		lifecycle.mode = "lifecycle"
		saturation := options
		saturation.mode, saturation.items = "saturation", 100000
		history := options
		history.mode, history.items, history.workers = "history", 1280, 2
		profiles = append(profiles, lifecycle, saturation, history)
	}
	for _, profile := range profiles {
		t.Run(profile.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Duration(profile.timeoutSecs)*time.Second)
			defer cancel()
			started := time.Now()
			var report map[string]any
			switch profile.mode {
			case "lifecycle":
				report = runStressLifecycle(t, ctx, profile)
			case "saturation":
				report = runStressSaturation(t, ctx, profile)
			case "history":
				report = runStressHistory(t, ctx, profile)
			}
			report["elapsed_ms"] = time.Since(started).Milliseconds()
			data, err := json.MarshalIndent(report, "", "  ")
			require.NoError(t, err)
			t.Logf("%s report:\n%s", profile.mode, data)
		})
	}
}

func stressProtocolLimits() map[string]int {
	return map[string]int{
		"ledger_bytes": protocol.LedgerBytes, "operations": protocol.OperationsPerCommit, "graph_nodes": protocol.GraphNodes, "pending_work": protocol.MaxPendingWork,
		"assignment_bytes": protocol.AssignmentBytes, "checkpoint_after_lines": protocol.CheckpointAfterLines, "retained_requests": protocol.RetainedRequests, "claims_per_dispatch": 1,
	}
}

func requireStressProtocolLimits(t *testing.T) {
	t.Helper()
	require.Equal(t, map[string]int{
		"ledger_bytes": 64 * 1024 * 1024, "operations": 256, "graph_nodes": 4096, "pending_work": 4096,
		"assignment_bytes": protocol.AssignmentBytes, "checkpoint_after_lines": 512, "retained_requests": 4096, "claims_per_dispatch": 1,
	}, stressProtocolLimits())
}

// stressActor is a publishing actor as a production job builds it from its context.
func stressActor(role, runID string, runAttempt int, workflow string) protocol.Actor {
	if runID == "" {
		runID = "100"
	}
	if runAttempt == 0 {
		runAttempt = 1
	}
	if workflow == "" {
		workflow = stressPublisherWorkflow
		if role == "worker" {
			workflow = stressWorkerWorkflow
		}
	}
	return protocol.Actor{Role: role, Repository: stressRepository, Workflow: workflow, RunID: runID, RunAttempt: runAttempt}
}

// stressPolicy is the compiled policy a dispatcher lock carries, checked by the production validator.
func stressPolicy(t *testing.T, pools map[string]PoolEnv) *PolicyEnv {
	t.Helper()
	policy := PolicyEnv{Version: PolicyEnvVersion, PendingLimit: protocol.MaxPendingWork, EffectScope: stressRepository, Workers: []string{stressWorkerID}, Pools: pools}
	require.NoError(t, ValidatePolicyEnv(policy))
	return &policy
}

// stressLifecyclePolicy is one pool whose concurrency binds while concurrent dispatchers grant.
func stressLifecyclePolicy(t *testing.T, workers int) *PolicyEnv {
	return stressPolicy(t, map[string]PoolEnv{"default": {Concurrency: min(64, 4*workers), MaxAttempts: 3}})
}

// stressRetainedPolicy gives each historical Work one attempt: its prelaunch launch_failed Release exhausts it.
func stressRetainedPolicy(t *testing.T) *PolicyEnv {
	return stressPolicy(t, map[string]PoolEnv{"default": {Concurrency: 256, MaxAttempts: 1}, "probe": {Concurrency: 16, MaxAttempts: 3}})
}

// stressDispatchParameters are dispatch_next parameters as dispatchQueueIntent derives them.
func stressDispatchParameters(policy *PolicyEnv, pool string, maxClaims int) protocol.DispatchParameters {
	return protocol.DispatchParameters{Pool: pool, MaxClaims: maxClaims, MaxDispatches: maxClaims, Concurrency: policy.Pools[pool].Concurrency, Profiles: map[string]protocol.DispatchProfile{stressWorkerID: {Workflow: stressWorkerWorkflow}}}
}

func stressOps(values ...any) ([]protocol.Operation, error) {
	operations := make([]protocol.Operation, 0, len(values))
	for _, value := range values {
		operation, err := protocol.Op(value)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

func stressCheck(ok bool, format string, args ...any) error {
	if ok {
		return nil
	}
	return fmt.Errorf(format, args...)
}

// stressHost is a local bare repository plus the Actions API of its worker runs.
type stressHost struct {
	dir      string
	ref      string
	mu       sync.Mutex
	runs     map[string]map[string]any
	launches map[string][]string
	receipts map[string]map[string]string
	posts    int
	gitCount atomic.Int64
}

func newStressHost(t *testing.T) *stressHost {
	t.Helper()
	host := &stressHost{dir: filepath.Join(t.TempDir(), "queue.git"), runs: map[string]map[string]any{}, launches: map[string][]string{}, receipts: map[string]map[string]string{}}
	_, err := host.git("", "init", "--bare", "--quiet", "--initial-branch=main", host.dir)
	require.NoError(t, err)
	// The harness prunes retired fixtures itself; automatic gc or maintenance
	// after a push could record commits in a commit-graph that the next prune removes.
	for _, setting := range [][2]string{{"receive.autogc", "false"}, {"gc.auto", "0"}, {"maintenance.auto", "false"}} {
		host.mustGit(t, "", "config", setting[0], setting[1])
	}
	workflow := "name: Local worker\non:\n  workflow_dispatch:\n    inputs:\n      work_queue_assignment:\n        type: string\n        required: true\njobs:\n  worker:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo local-only\n"
	blob := host.mustGit(t, workflow, "hash-object", "-w", "--stdin")
	workflows := host.mustGit(t, "100644 blob "+blob+"\tworker.lock.yml\n100644 blob "+blob+"\tpublisher.lock.yml\n", "mktree")
	github := host.mustGit(t, "040000 tree "+workflows+"\tworkflows\n", "mktree")
	tree := host.mustGit(t, "040000 tree "+github+"\t.github\n", "mktree")
	host.ref = host.mustGit(t, "Local immutable workflow revision\n", "commit-tree", tree)
	host.mustGit(t, "", "update-ref", stressLaunchRef, host.ref)
	host.runs["100"] = stressRun("100", stressPublisherWorkflow, "schedule", host.ref, "")
	return host
}

func (h *stressHost) git(input string, args ...string) (string, error) {
	h.gitCount.Add(1)
	if args[0] != "init" {
		args = append([]string{"--git-dir", h.dir}, args...)
	}
	command := exec.Command("git", args...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Dir(h.dir), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Local queue simulator", "GIT_AUTHOR_EMAIL=simulator@localhost", "GIT_COMMITTER_NAME=Local queue simulator", "GIT_COMMITTER_EMAIL=simulator@localhost",
		"GIT_AUTHOR_DATE=@1800000000 +0000", "GIT_COMMITTER_DATE=@1800000000 +0000"}
	command.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w: %s", args[2], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(output)), nil
}

func (h *stressHost) mustGit(t *testing.T, input string, args ...string) string {
	t.Helper()
	output, err := h.git(input, args...)
	require.NoError(t, err)
	return output
}

func (h *stressHost) branch(name string) Branch {
	return Branch{Remote: stressRepository, Name: name, Host: "github.com", token: "local-stress-token", remoteURL: h.dir, clock: func() time.Time { return time.UnixMilli(stressAt) }}
}

// persist commits content as the whole ledger on top of head and moves the branch with an expected-old update.
func (h *stressHost) persist(branch, head, content, message string) error {
	blob, err := h.git(content, "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	tree, err := h.git("100644 blob "+blob+"\t"+protocol.FileName+"\n", "mktree")
	if err != nil {
		return err
	}
	commit, err := h.git(message+"\n", "commit-tree", tree, "-p", head)
	if err != nil {
		return err
	}
	_, err = h.git("", "update-ref", "refs/heads/"+branch, commit, head)
	return err
}

func stressRun(id, workflow, event, revision, dispatchID string) map[string]any {
	run := map[string]any{"id": json.Number(id), "run_attempt": json.Number("1"), "repository": map[string]any{"full_name": stressRepository, "id": json.Number("7")},
		"path": workflow, "event": event, "head_sha": revision, "display_title": "local publisher", "status": "in_progress", "conclusion": nil, "created_at": "2026-10-08T00:00:00Z"}
	if dispatchID != "" {
		run["display_title"], run["dispatch_id"] = "local work-queue "+dispatchID, dispatchID
	}
	return run
}

func cloneStressRun(run map[string]any) map[string]any {
	copied := make(map[string]any, len(run))
	for key, value := range run {
		copied[key] = value
	}
	return copied
}

// Do serves the Actions API a dispatcher and worker use: workflow dispatch and run reads.
func (h *stressHost) Do(_ context.Context, request apiRequest) (apiResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	prefix := "/repos/" + stressOwner + "/" + stressRepo
	failure := func(status int, message string) (apiResponse, error) {
		return apiResponse{}, &httpError{Method: request.Method, Path: request.Path, Status: status, Message: message}
	}
	respond := func(value any) (apiResponse, error) {
		data, err := json.Marshal(value)
		return apiResponse{Status: http.StatusOK, Body: data}, err
	}
	switch {
	case request.Method == http.MethodPost && strings.HasPrefix(request.Path, prefix+"/actions/workflows/") && strings.HasSuffix(request.Path, "/dispatches"):
		data, err := json.Marshal(request.Body)
		if err != nil {
			return apiResponse{}, err
		}
		var body struct {
			Ref              string            `json:"ref"`
			Inputs           map[string]string `json:"inputs"`
			ReturnRunDetails bool              `json:"return_run_details"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			return failure(http.StatusUnprocessableEntity, err.Error())
		}
		workflow := strings.TrimSuffix(strings.TrimPrefix(request.Path, prefix+"/actions/workflows/"), "/dispatches")
		var input map[string]any
		if err := json.Unmarshal([]byte(body.Inputs["work_queue_assignment"]), &input); err != nil {
			return failure(http.StatusUnprocessableEntity, "invalid work_queue_assignment")
		}
		keys := slices.Sorted(func(yield func(string) bool) {
			for key := range input {
				if !yield(key) {
					return
				}
			}
		})
		dispatchID, _ := input["dispatch_id"].(string)
		if body.Ref != stressLaunchRef || workflow != path.Base(stressWorkerWorkflow) || !body.ReturnRunDetails || request.Headers["X-GitHub-Api-Version"] != apiVersion ||
			!slices.Equal(keys, []string{"dispatch_id", "version"}) || input["version"] != float64(6) || len(body.Inputs) != 1 || dispatchID == "" {
			return failure(http.StatusUnprocessableEntity, "unexpected workflow dispatch")
		}
		id := strconv.Itoa(1000 + h.posts)
		h.runs[id] = stressRun(id, stressWorkerWorkflow, "workflow_dispatch", h.ref, dispatchID)
		// A dispatcher that POSTs twice creates two real runs; only its recorded launch may bind.
		h.launches[dispatchID] = append(h.launches[dispatchID], id)
		h.posts++
		return respond(map[string]any{"workflow_run_id": json.Number(id), "run_url": "https://api.github.com/repos/" + stressRepository + "/actions/runs/" + id, "html_url": "https://github.com/" + stressRepository + "/actions/runs/" + id})
	case request.Method == http.MethodGet && strings.HasPrefix(request.Path, prefix+"/actions/runs/"):
		run, ok := h.runs[strings.TrimPrefix(request.Path, prefix+"/actions/runs/")]
		if !ok {
			return failure(http.StatusNotFound, "native run not found")
		}
		return respond(run)
	}
	return failure(http.StatusNotFound, "unsupported local API route "+request.Method+" "+request.Path)
}

func (h *stressHost) runHead(runID string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	run, ok := h.runs[runID]
	if !ok {
		return "", errors.New("unknown simulated native run")
	}
	return run["head_sha"].(string), nil
}

// receipt records the worker's simulated no-op effect; its receipt is what the Completion records.
func (h *stressHost) receipt(runID, dispatchID, claimID, workID, handle string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	run := h.runs[runID]
	if run == nil || run["status"] != "in_progress" || run["dispatch_id"] != dispatchID {
		return "", errors.New("only a live worker run of its Dispatch delivers effects")
	}
	record := map[string]string{"run_id": runID, "dispatch_id": dispatchID, "claim_id": claimID, "work_id": workID, "handle": handle, "effect": "none"}
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	receipt := "local_receipt:" + hex.EncodeToString(digest[:])
	h.receipts[receipt] = record
	return receipt, nil
}

func (h *stressHost) deliveredBy(runID string) bool {
	for _, record := range h.receipts {
		if record["run_id"] == runID {
			return true
		}
	}
	return false
}

func (h *stressHost) settleRun(runID, conclusion string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	run := h.runs[runID]
	if run == nil || run["dispatch_id"] == nil {
		return errors.New("unknown dispatched run")
	}
	if delivered := h.deliveredBy(runID); delivered != (conclusion == "success") {
		return fmt.Errorf("run %s concluded %s with delivered=%t", runID, conclusion, delivered)
	}
	run["status"], run["conclusion"] = "completed", conclusion
	return nil
}

// retire clears the per-branch simulation records after a branch is verified.
func (h *stressHost) retire() {
	h.mu.Lock()
	defer h.mu.Unlock()
	clear(h.receipts)
	clear(h.launches)
	for id := range h.runs {
		if id != "100" {
			delete(h.runs, id)
		}
	}
}

// stressBarrier forces a real-Git compare-and-swap race: two publishers plan against
// the same head, the seed picks the first writer, and the second writes only after it.
type stressBarrier struct {
	seed     int
	mu       sync.Mutex
	arrivals []int
	winner   int
	ready    chan struct{}
	done     chan struct{}
	finished sync.Once
	forced   atomic.Bool
}

func newStressBarrier(seed int) *stressBarrier {
	return &stressBarrier{seed: seed, ready: make(chan struct{}), done: make(chan struct{})}
}

func (b *stressBarrier) arrive(ctx context.Context, key int) error {
	b.mu.Lock()
	b.arrivals = append(b.arrivals, key)
	if len(b.arrivals) == 2 {
		ordered := slices.Clone(b.arrivals)
		sort.SliceStable(ordered, func(i, j int) bool { return (ordered[i]+b.seed)%2 < (ordered[j]+b.seed)%2 })
		b.winner = ordered[0]
		b.forced.Store(true)
		close(b.ready)
	}
	b.mu.Unlock()
	wait := func(channel chan struct{}) error {
		select {
		case <-channel:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stressBarrierTimeout):
			return errors.New("forced CAS race deadline exceeded: need two concurrent publishers")
		}
	}
	if err := wait(b.ready); err != nil {
		return err
	}
	if key == b.winner {
		return nil
	}
	return wait(b.done)
}

// release lets the second publisher write once the first has published.
func (b *stressBarrier) release(key int) {
	b.mu.Lock()
	winner := b.forced.Load() && key == b.winner
	b.mu.Unlock()
	if winner {
		b.finished.Do(func() { close(b.done) })
	}
}

type stressCounters struct {
	publicationCalls, recoveredPublications, casReplans, casExhaustedRetries, bindingChecks, duplicateLaunchRefusals, historyChecks atomic.Int64
}

func (c *stressCounters) report() map[string]int64 {
	return map[string]int64{
		"publication_calls": c.publicationCalls.Load(), "recovered_publications": c.recoveredPublications.Load(), "cas_replans": c.casReplans.Load(),
		"cas_exhausted_retries": c.casExhaustedRetries.Load(), "binding_checks": c.bindingChecks.Load(), "duplicate_launch_refusals": c.duplicateLaunchRefusals.Load(),
		"history_checks": c.historyChecks.Load(),
	}
}

type stressSimulator struct {
	host     *stressHost
	policy   *PolicyEnv
	workers  int
	counters stressCounters
}

// runAll runs jobs on the simulator's publisher goroutines and returns their results in job order.
func runAll[T any](ctx context.Context, workers int, jobs []func(ctx context.Context, worker int) (T, error)) ([]T, error) {
	results := make([]T, len(jobs))
	var next atomic.Int64
	group, ctx := errgroup.WithContext(ctx)
	for worker := range workers {
		group.Go(func() error {
			for {
				index := int(next.Add(1)) - 1
				if index >= len(jobs) {
					return nil
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				result, err := jobs[index](ctx, worker)
				if err != nil {
					return err
				}
				results[index] = result
			}
		})
	}
	return results, group.Wait()
}

// publish publishes through the production store; each store call re-plans against every
// re-read head, and a request already committed is recovered.
func (s *stressSimulator) publish(ctx context.Context, worker int, branch string, actor protocol.Actor, kind string, parameters any, operationsFor OperationsFor) (Publication, error) {
	s.counters.publicationCalls.Add(1)
	for round := 1; ; round++ {
		plans := 0
		published, err := s.host.branch(branch).Publish(ctx, actor, kind, parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
			plans++
			return operationsFor(state, request)
		})
		if plans > 1 {
			s.counters.casReplans.Add(int64(plans - 1))
		}
		if err == nil {
			if published.Recovered {
				s.counters.recoveredPublications.Add(1)
			}
			return published, nil
		}
		if protocol.ErrorCode(err) != "cas_exhausted" || round == stressPublicationRounds {
			return Publication{}, err
		}
		s.counters.casExhaustedRetries.Add(1)
		select {
		case <-ctx.Done():
			return Publication{}, ctx.Err()
		case <-time.After(time.Duration(5*round+worker) * time.Millisecond):
		}
	}
}

func (s *stressSimulator) read(ctx context.Context, branch string) (Snapshot, error) {
	return s.host.branch(branch).Read(ctx)
}

// refused requires replay to refuse operations from actor against state with one of codes; nothing is written.
func (s *stressSimulator) refused(state protocol.Projection, actor protocol.Actor, kind string, parameters any, operations []protocol.Operation, codes ...string) error {
	request, err := protocol.NewRequest(kind, actor, parameters)
	if err == nil {
		_, err = protocol.AppendCommit(state, protocol.BuildCommit(state, actor, request, operations, stressAt))
	}
	if !slices.Contains(codes, protocol.ErrorCode(err)) {
		return fmt.Errorf("%s %s by %s %s: expected %v, got %v", kind, operations, actor.Role, actor.RunID, codes, err)
	}
	s.counters.bindingChecks.Add(1)
	return nil
}

type stressSubmitJob struct {
	branch, graph string
	start, count  int
	barrier       *stressBarrier
	barrierKey    int
}

type stressSubmitResult struct {
	submitted int
	recovered bool
}

func stressNodes(job stressSubmitJob) (any, error) {
	nodes := make([]any, 0, job.count)
	for offset := range job.count {
		index := job.start + offset
		// Mixed priorities exercise priority and FIFO.
		nodes = append(nodes, map[string]any{"graph_id": job.graph, "node_key": fmt.Sprintf("item-%d", index), "pool": "default", "priority": 1 + (index*7)%5, "payload": map[string]any{"item": index}})
	}
	return protocol.GenericValue(map[string]any{"nodes": nodes})
}

func stressPendingWork(state protocol.Projection, pool string) int {
	count := 0
	for _, work := range state.Works {
		if work.Pool == pool && (work.State == "available" || work.State == "claimed") {
			count++
		}
	}
	return count
}

// submit admits Work like the producer's submit intent, including the compiled pending_limit.
func (s *stressSimulator) submit(ctx context.Context, worker int, job stressSubmitJob) (stressSubmitResult, error) {
	value, err := stressNodes(job)
	if err != nil {
		return stressSubmitResult{}, err
	}
	works, err := normalizeSubmitParameters(value, s.policy)
	if err != nil {
		return stressSubmitResult{}, err
	}
	ids := make([]string, 0, len(works))
	for _, work := range works {
		ids = append(ids, work["work_id"].(string))
	}
	first := true
	published, err := s.publish(ctx, worker, job.branch, stressActor("producer", "", 0, ""), "submit", protocol.WorkIDsParameters{WorkIDs: ids}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		if job.barrier != nil && first {
			first = false
			if err := job.barrier.arrive(ctx, job.barrierKey); err != nil {
				return nil, err
			}
		}
		fresh := []any{}
		for _, work := range works {
			if _, exists := state.Works[work["work_id"].(string)]; !exists {
				fresh = append(fresh, work)
			}
		}
		if stressPendingWork(state, "default")+len(fresh) > s.policy.PendingLimit {
			return nil, protocol.QueueError("work_queue_pending_limit", "work_queue_pending_limit: pool default would exceed %d", s.policy.PendingLimit)
		}
		return stressOps(fresh...)
	})
	if job.barrier != nil {
		job.barrier.release(job.barrierKey)
	}
	if err != nil {
		return stressSubmitResult{}, err
	}
	return stressSubmitResult{submitted: len(works), recovered: published.Recovered}, nil
}

type stressGrant struct {
	branch, runID string
	parameters    protocol.DispatchParameters
}

type stressDecision struct {
	assignments []protocol.Assignment
	reason      string
	recovered   bool
}

// dispatch is one dispatcher run's dispatch_next: one Claim per Dispatch, planned against every re-read head.
func (s *stressSimulator) dispatch(ctx context.Context, worker int, grant stressGrant) (stressDecision, error) {
	reason := ""
	published, err := s.publish(ctx, worker, grant.branch, stressActor("dispatcher", grant.runID, 0, ""), "dispatch_next", grant.parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
		decision, err := protocol.PlanDispatch(state, grant.parameters, request.ID)
		if err != nil {
			return nil, err
		}
		reason = decision.Reason
		values := []any{}
		for _, claim := range decision.Operations {
			values = append(values, claim)
		}
		return stressOps(values...)
	})
	if err != nil {
		return stressDecision{}, err
	}
	decision := stressDecision{reason: reason, recovered: published.Recovered}
	if !published.Recovered {
		for _, id := range published.State.DispatchOrder() {
			if published.State.Dispatches[id].RequestID != published.RequestID {
				continue
			}
			assignment, err := protocol.AssignmentForDispatch(published.State, id)
			if err != nil {
				return stressDecision{}, err
			}
			decision.assignments = append(decision.assignments, assignment)
		}
	}
	return decision, nil
}

type stressLifecycleJob struct {
	branch     string
	assignment protocol.Assignment
}

type stressLifecycleResult struct {
	completed     bool
	skipped       bool
	duplicateRun  string
	launchedRunID string
}

func stressDispatchIDParameters(dispatchID string) protocol.DispatchIDParameters {
	return protocol.DispatchIDParameters{DispatchID: dispatchID}
}

// refuseDuplicateRun refuses a launched run that is not the Dispatch's recorded launch.
func (s *stressSimulator) refuseDuplicateRun(job stressLifecycleJob, state protocol.Projection, runID string) (stressLifecycleResult, error) {
	recorded := state.Dispatches[job.assignment.DispatchID]
	if err := stressCheck(recorded.Launch != nil && recorded.Launch.RunID != runID, "duplicate run must not be the recorded launch"); err != nil {
		return stressLifecycleResult{}, err
	}
	bound, err := stressOps(protocol.BoundOperation{Kind: "Bound", DispatchID: recorded.DispatchID, RunID: runID, RunAttempt: 1})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if err := s.refused(state, stressActor("worker", runID, 1, ""), "bind", stressDispatchIDParameters(recorded.DispatchID), bound, "run_binding_conflict", "dispatch_state_conflict"); err != nil {
		return stressLifecycleResult{}, err
	}
	if err := s.host.settleRun(runID, "cancelled"); err != nil {
		return stressLifecycleResult{}, err
	}
	s.counters.duplicateLaunchRefusals.Add(1)
	return stressLifecycleResult{skipped: true, duplicateRun: runID}, nil
}

// lifecycle launches, binds, delivers and finishes one granted Dispatch.
func (s *stressSimulator) lifecycle(ctx context.Context, worker int, job stressLifecycleJob) (stressLifecycleResult, error) {
	dispatchID := job.assignment.DispatchID
	initial, err := s.read(ctx, job.branch)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	reserved := initial.State.Dispatches[dispatchID]
	if reserved == nil || reserved.State != "reserved" {
		return stressLifecycleResult{skipped: true}, nil
	}
	// Dispatcher: POST the worker launch, read back the created run, then record it as the
	// dispatcher attempt that reserved the Dispatch, the only actor replay lets record it.
	destination := queueDestination{Owner: stressOwner, Repo: stressRepo, Workflow: reserved.Workflow, Ref: stressLaunchRef}
	assignmentInput, err := json.Marshal(map[string]any{"version": 6, "dispatch_id": dispatchID})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	response, err := postQueueDispatch(ctx, s.host, destination, map[string]string{"work_queue_assignment": string(assignmentInput)})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	evidence, err := launchedRunEvidence(ctx, s.host, destination, response)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	launcher := stressActor("dispatcher", reserved.ReservedBy.RunID, reserved.ReservedBy.RunAttempt, "")
	launched, err := s.publish(ctx, worker, job.branch, launcher, "launch", stressDispatchIDParameters(dispatchID), func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		if dispatch := state.Dispatches[dispatchID]; dispatch == nil || dispatch.State != "reserved" {
			return nil, nil
		}
		return stressOps(protocol.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: evidence.RunID, Revision: evidence.Revision})
	})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if launch := launched.State.Dispatches[dispatchID].Launch; launch == nil || launch.RunID != evidence.RunID {
		return s.refuseDuplicateRun(job, launched.State, evidence.RunID)
	}

	// Worker: prove this run is the recorded launch, then bind it.
	runID := evidence.RunID
	head, err := s.host.runHead(runID)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	worker1 := stressActor("worker", runID, 1, "")
	startedSnapshot, err := s.read(ctx, job.branch)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	dispatch := startedSnapshot.State.Dispatches[dispatchID]
	if err := stressCheck(dispatch.Launch != nil && dispatch.Launch.RunID == runID && head == dispatch.Launch.Revision, "the worker runs the revision its dispatcher launched"); err != nil {
		return stressLifecycleResult{}, err
	}
	run, err := readWorkflowRun(ctx, s.host, stressOwner, stressRepo, runID)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	expected := launchExpectation{Owner: stressOwner, Repo: stressRepo, RunID: runID, Workflow: dispatch.Workflow, Revision: dispatch.Launch.Revision}
	if _, err := verifyLaunchedRun(run, expected); err != nil {
		return stressLifecycleResult{}, err
	}
	runNumber, _ := strconv.Atoi(runID)
	for field, value := range map[string]any{"head_sha": strings.Repeat("f", 40), "path": stressPublisherWorkflow, "event": "push", "id": json.Number(strconv.Itoa(runNumber + 1))} {
		forged := cloneStressRun(run)
		forged[field] = value
		if _, err := verifyLaunchedRun(forged, expected); protocol.ErrorCode(err) != launchUnverified {
			return stressLifecycleResult{}, fmt.Errorf("forged %s was not refused: %v", field, err)
		}
		s.counters.bindingChecks.Add(1)
	}
	bound, err := s.publish(ctx, worker, job.branch, worker1, "bind", stressDispatchIDParameters(dispatchID), func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		if current := state.Dispatches[dispatchID]; current.State == "bound" && current.Run != nil && current.Run.RunID == runID && current.Run.RunAttempt == 1 {
			return nil, nil
		}
		return stressOps(protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: runID, RunAttempt: 1})
	})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	state := bound.State
	if err := stressCheck(state.Dispatches[dispatchID].State == "bound", "the Dispatch must be bound"); err != nil {
		return stressLifecycleResult{}, err
	}
	assignment, err := protocol.AssignmentForDispatch(state, dispatchID)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	got, err := protocol.CanonicalValue(assignment)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	want, err := protocol.CanonicalValue(job.assignment)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if err := stressCheck(bytes.Equal(got, want), "bound assignment differs from the granted Claim"); err != nil {
		return stressLifecycleResult{}, err
	}
	member := assignment.Claims[0]
	completion := func(handle string, effects json.RawMessage) ([]protocol.Operation, error) {
		return stressOps(protocol.CompletionOperation{Kind: "Completion", WorkID: member.WorkID, ClaimID: member.ClaimID, DispatchID: dispatchID, ClaimHandle: handle, Effects: effects})
	}
	empty := json.RawMessage("[]")
	parameters := stressDispatchIDParameters(dispatchID)
	type refusal struct {
		state      protocol.Projection
		actor      protocol.Actor
		kind       string
		operations func() ([]protocol.Operation, error)
		code       string
	}
	boundBy := func(id string) func() ([]protocol.Operation, error) {
		return func() ([]protocol.Operation, error) {
			return stressOps(protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: id, RunAttempt: 1})
		}
	}
	completed := func(handle string) func() ([]protocol.Operation, error) {
		return func() ([]protocol.Operation, error) { return completion(handle, empty) }
	}
	// Only this run attempt of the dispatched workflow may bind or settle the Claim.
	rerun := stressActor("worker", runID, 2, "")
	rebindOperations, err := stressOps(protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: runID, RunAttempt: 2})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	rebindRequest, err := protocol.NewRequest("bind", rerun, parameters)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	// A monotone rerun may rebind; the superseded attempt then cannot complete.
	rebound, err := protocol.AppendCommit(state, protocol.BuildCommit(state, rerun, rebindRequest, rebindOperations, stressAt))
	if err != nil {
		return stressLifecycleResult{}, err
	}
	for _, check := range []refusal{
		{state, stressActor("worker", "999999", 1, ""), "bind", boundBy("999999"), "run_binding_conflict"},
		{state, stressActor("worker", runID, 1, stressPublisherWorkflow), "bind", boundBy(runID), "run_binding_conflict"},
		{state, stressActor("worker", "999999", 1, ""), "finish", completed(member.Handle), "claim_scope_invalid"},
		{state, worker1, "finish", completed(member.Handle + "x"), "claim_scope_invalid"},
		{state, stressActor("dispatcher", "", 0, ""), "finish", completed(member.Handle), "unauthorized_operation"},
		{rebound, worker1, "finish", completed(member.Handle), "claim_scope_invalid"},
	} {
		operations, err := check.operations()
		if err != nil {
			return stressLifecycleResult{}, err
		}
		if err := s.refused(check.state, check.actor, check.kind, parameters, operations, check.code); err != nil {
			return stressLifecycleResult{}, err
		}
	}

	// The run delivers its (no-op) effect and finishes its sole Claim.
	receipt, err := s.host.receipt(runID, dispatchID, member.ClaimID, member.WorkID, member.Handle)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	effects, err := json.Marshal([]map[string]string{{"kind": "local_noop", "receipt": receipt, "work_id": member.WorkID}})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	finished, err := s.publish(ctx, worker, job.branch, worker1, "finish", parameters, func(current protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		claim := current.OpenClaim(current.Dispatches[dispatchID])
		if claim == nil || claim.ClaimID != member.ClaimID {
			return nil, nil
		}
		return completion(member.Handle, effects)
	})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if err := stressCheck(finished.State.Claims[member.ClaimID].State == "completed" && finished.State.Dispatches[dispatchID].State == "closed", "the finish must complete the Claim and close its Dispatch"); err != nil {
		return stressLifecycleResult{}, err
	}
	// A settled Dispatch has no assignment and nothing for maintenance to release.
	settled, err := protocol.AssignmentForDispatch(finished.State, dispatchID)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if err := stressCheck(len(settled.Claims) == 0 && len(protocol.ReleaseOperations(finished.State, dispatchID, "run_terminal", attemptsOf(s.policy))) == 0, "a settled Dispatch must have no assignment and nothing to release"); err != nil {
		return stressLifecycleResult{}, err
	}
	release, err := stressOps(protocol.ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: "run_terminal"})
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if err := s.refused(finished.State, stressActor("reconciler", "", 0, ""), "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: "run_terminal"}, release, "dispatch_state_conflict"); err != nil {
		return stressLifecycleResult{}, err
	}
	if err := s.host.settleRun(runID, "success"); err != nil {
		return stressLifecycleResult{}, err
	}
	terminal, err := readWorkflowRun(ctx, s.host, stressOwner, stressRepo, runID)
	if err != nil {
		return stressLifecycleResult{}, err
	}
	if _, err := verifyLaunchedRun(terminal, expected); err != nil {
		return stressLifecycleResult{}, err
	}
	if err := stressCheck(terminal["status"] == "completed", "the worker run must complete"); err != nil {
		return stressLifecycleResult{}, err
	}
	return stressLifecycleResult{completed: true, launchedRunID: runID}, nil
}

// stressDigest digests the queue's entities record by record; log position (tip, commit
// ordinal, request set) is excluded, so a checkpoint restore of the same projection agrees.
func stressDigest(state protocol.Projection) (string, error) {
	data, err := protocol.SerializeProjection(state)
	if err != nil {
		return "", err
	}
	value, err := protocol.DecodeStrict(data)
	if err != nil {
		return "", err
	}
	projection := value.(map[string]any)
	hash := sha256.New()
	repository, err := protocol.CanonicalGeneric(projection["repository"])
	if err != nil {
		return "", err
	}
	fmt.Fprintf(hash, "repository\n%s\n", repository)
	for _, field := range []string{"works", "claims", "dispatches", "observations", "work_creators"} {
		fmt.Fprintf(hash, "%s\n", field)
		records := projection[field].(map[string]any)
		for _, key := range slices.Sorted(func(yield func(string) bool) {
			for key := range records {
				if !yield(key) {
					return
				}
			}
		}) {
			name, err := protocol.CanonicalGeneric(key)
			if err != nil {
				return "", err
			}
			record, err := protocol.CanonicalGeneric(records[key])
			if err != nil {
				return "", err
			}
			fmt.Fprintf(hash, "%s:%s\n", name, record)
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type stressBounded struct {
	Bytes    int `json:"bytes"`
	Requests int `json:"requests"`
	Works    int `json:"works"`
	Claims   int `json:"claims"`
}

func sameStressRecord(actual, expected any, message string) error {
	if actual == nil || (fmt.Sprint(actual) == "<nil>") {
		return errors.New(message)
	}
	got, err := protocol.CanonicalValue(actual)
	if err != nil {
		return err
	}
	want, err := protocol.CanonicalValue(expected)
	if err != nil {
		return err
	}
	return stressCheck(bytes.Equal(got, want), "%s", message)
}

// assertBoundedCheckpoint is an independent oracle for one Checkpoint commit of before (the
// projection it folds): it keeps every live record and what a live record still reads, nothing
// else, and only the request window of the folded log.
func assertBoundedCheckpoint(before protocol.Projection, checkpoint protocol.QueueCommit) (stressBounded, error) {
	if len(checkpoint.Operations) != 1 {
		return stressBounded{}, errors.New("a checkpoint carries one operation")
	}
	var operation struct {
		Kind     string `json:"kind"`
		PriorTip string `json:"prior_tip"`
		State    struct {
			Requests []string `json:"requests"`
		} `json:"state"`
	}
	if err := json.Unmarshal(checkpoint.Operations[0], &operation); err != nil {
		return stressBounded{}, err
	}
	if err := stressCheck(operation.Kind == "Checkpoint" && operation.PriorTip == before.Tip, "the checkpoint must fold before's tip"); err != nil {
		return stressBounded{}, err
	}
	restored, err := protocol.Replay([]protocol.QueueCommit{checkpoint})
	if err != nil {
		return stressBounded{}, err
	}
	// Nothing a future commit reads is lost: non-terminal Work and their Work predecessors.
	reads := map[string]bool{}
	for _, work := range before.Works {
		if protocol.TerminalWork(work) {
			continue
		}
		reads[work.WorkID] = true
		for _, edge := range work.DependsOn {
			if edge.Kind == "work" {
				reads[edge.WorkID] = true
			}
		}
	}
	for id := range reads {
		if err := sameStressRecord(restored.Works[id], before.Works[id], "checkpoint lost live Work "+id); err != nil {
			return stressBounded{}, err
		}
	}
	// Nothing else stays, except terminal Work whose backing Issue still awaits its terminal comment.
	gates := map[string]bool{}
	for id, work := range restored.Works {
		if err := sameStressRecord(work, before.Works[id], "checkpoint invented or changed Work "+id); err != nil {
			return stressBounded{}, err
		}
		if !reads[id] && (work.Tracker == nil || work.TrackerUpdate != "") {
			return stressBounded{}, errors.New("checkpoint retained unread terminal Work " + id)
		}
		creator, ok := restored.WorkCreators[id]
		if err := stressCheck(ok && creator == before.WorkCreators[id], "checkpoint lost the creator of Work %s", id); err != nil {
			return stressBounded{}, err
		}
		for _, edge := range work.DependsOn {
			if edge.Kind != "work" {
				gates[protocol.GateKey(*edge.Resource, edge.Condition)] = true
			}
		}
	}
	if err := stressCheck(len(restored.WorkCreators) == len(restored.Works), "checkpoint kept creators of folded Work"); err != nil {
		return stressBounded{}, err
	}
	// Claims and their sole Dispatches follow their Work.
	claims := 0
	for id, claim := range before.Claims {
		if _, retained := restored.Works[claim.WorkID]; !retained {
			if _, kept := restored.Claims[id]; kept {
				return stressBounded{}, errors.New("checkpoint kept Claim " + id + " of folded Work")
			}
			continue
		}
		claims++
		if err := sameStressRecord(restored.Claims[id], claim, "checkpoint lost Claim "+id); err != nil {
			return stressBounded{}, err
		}
		if err := sameStressRecord(restored.Dispatches[claim.DispatchID], before.Dispatches[claim.DispatchID], "checkpoint lost Dispatch "+claim.DispatchID); err != nil {
			return stressBounded{}, err
		}
	}
	if err := stressCheck(len(restored.Claims) == claims && len(restored.Dispatches) == claims, "one Dispatch per retained Claim"); err != nil {
		return stressBounded{}, err
	}
	for key := range gates {
		if observation, ok := before.Observations[key]; ok {
			if err := sameStressRecord(restored.Observations[key], observation, "checkpoint lost a read gate Observation"); err != nil {
				return stressBounded{}, err
			}
		}
	}
	for key := range restored.Observations {
		if !gates[key] {
			return stressBounded{}, errors.New("checkpoint kept an Observation no retained Work reads")
		}
	}
	// Request window: the most recent RetainedRequests of the folded log, never inherited ones.
	requests := operation.State.Requests
	if len(requests) > protocol.RetainedRequests {
		return stressBounded{}, fmt.Errorf("checkpoint retains %d > %d request IDs", len(requests), protocol.RetainedRequests)
	}
	window := []string{}
	for _, commit := range before.Transactions[max(0, len(before.Transactions)-protocol.RetainedRequests):] {
		window = append(window, commit.Request.ID)
	}
	slices.Sort(window)
	if err := stressCheck(slices.Equal(slices.Sorted(slices.Values(requests)), window), "checkpoint request window differs from the folded log's most recent requests"); err != nil {
		return stressBounded{}, err
	}
	if err := stressCheck(len(restored.Requests) == len(requests)+1, "the checkpoint's own request joins its window"); err != nil {
		return stressBounded{}, err
	}
	line, err := protocol.CanonicalValue(checkpoint)
	if err != nil {
		return stressBounded{}, err
	}
	return stressBounded{Bytes: len(line) + 1, Requests: len(requests), Works: len(restored.Works), Claims: claims}, nil
}

// verifiedCheckpoint builds a Checkpoint of state, strictly re-reads its bytes as persisted, and checks it is bounded.
func verifiedCheckpoint(state protocol.Projection, actor protocol.Actor) (stressBounded, error) {
	commit, err := protocol.CheckpointCommit(state, actor, stressAt)
	if err != nil {
		return stressBounded{}, err
	}
	line, err := protocol.CanonicalValue(commit)
	if err != nil {
		return stressBounded{}, err
	}
	line = append(line, '\n')
	replayed, err := protocol.ReplayLedger(line)
	if err != nil {
		return stressBounded{}, err
	}
	bounded, err := assertBoundedCheckpoint(state, replayed.Transactions[0])
	if err != nil {
		return stressBounded{}, err
	}
	return bounded, stressCheck(bounded.Bytes == len(line), "the persisted checkpoint size differs")
}

type stressCold struct {
	history         protocol.Projection
	state           protocol.Projection
	ledgerBytes     int
	bounded         stressBounded
	coldReplayMs    int64
	checkpointMs    int64
	selectionReason string
}

// coldAndCheckpoint cold-reads the branch from Git, checks its bytes are the canonical causal
// log and that a second replay agrees, then publishes a production checkpoint and verifies it.
func (s *stressSimulator) coldAndCheckpoint(t *testing.T, ctx context.Context, branch string) stressCold {
	t.Helper()
	started := time.Now()
	cold, err := s.read(ctx, branch)
	require.NoError(t, err)
	coldReplay := time.Since(started).Milliseconds()
	digest, err := stressDigest(cold.State)
	require.NoError(t, err)
	stored, err := s.host.git("", "cat-file", "blob", cold.Head+":"+protocol.FileName)
	require.NoError(t, err)
	serialized, err := protocol.Serialize(cold.State.Transactions)
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(string(serialized)), stored, "the ledger must hold canonical commits in causal order")
	replayed, err := protocol.Replay(cold.State.Transactions)
	require.NoError(t, err)
	again, err := stressDigest(replayed)
	require.NoError(t, err)
	require.Equal(t, digest, again, "replaying the same commits twice changed the projection")
	checkpointStarted := time.Now()
	published, err := s.host.branch(branch).Checkpoint(ctx, stressActor("administrator", "", 0, ""), 0)
	require.NoError(t, err)
	require.True(t, published.Checkpointed)
	restored, err := s.read(ctx, branch)
	require.NoError(t, err)
	checkpointMs := time.Since(checkpointStarted).Milliseconds()
	require.Len(t, restored.State.Transactions, 1)
	require.Equal(t, published.Tip, restored.State.Tip)
	// The root line keeps the live set, what it reads and the request window; settled Work folds away.
	bounded, err := assertBoundedCheckpoint(cold.State, restored.State.Transactions[0])
	require.NoError(t, err)
	require.Equal(t, len(restored.Data), bounded.Bytes)
	parameters := stressDispatchParameters(s.policy, "default", 1)
	request, err := protocol.NewRequest("dispatch_next", stressActor("dispatcher", "1", 0, ""), parameters)
	require.NoError(t, err)
	selection, err := protocol.PlanDispatch(restored.State, parameters, request.ID)
	require.NoError(t, err)
	return stressCold{history: cold.State, state: restored.State, ledgerBytes: len(cold.Data), bounded: bounded, coldReplayMs: coldReplay, checkpointMs: checkpointMs, selectionReason: selection.Reason}
}

// assertStressDispatchOrder is an independent oracle for every dispatch_next commit: against
// the projection just before it, Claims follow priority then causal FIFO among available Work,
// stop at pool concurrency or the request budget, and each Claim is its own Dispatch.
func assertStressDispatchOrder(t *testing.T, transactions []protocol.QueueCommit) {
	t.Helper()
	state := protocol.NewProjection()
	for _, commit := range transactions {
		if commit.Request.Kind == "dispatch_next" {
			var parameters protocol.DispatchParameters
			require.NoError(t, json.Unmarshal(commit.Request.Parameters, &parameters))
			occupied := 0
			for _, claim := range state.Claims {
				if claim.State == "open" && state.Works[claim.WorkID].Pool == parameters.Pool {
					occupied++
				}
			}
			candidates := []*protocol.WorkState{}
			for _, work := range state.Works {
				if _, profiled := parameters.Profiles[work.WorkerProfile]; work.Pool == parameters.Pool && work.State == "available" && profiled {
					candidates = append(candidates, work)
				}
			}
			slices.SortFunc(candidates, func(a, b *protocol.WorkState) int {
				if a.Priority != b.Priority {
					return a.Priority - b.Priority
				}
				if a.Position.Commit != b.Position.Commit {
					return a.Position.Commit - b.Position.Commit
				}
				return a.Position.Operation - b.Position.Operation
			})
			expected := []string{}
			for _, work := range candidates {
				if occupied >= parameters.Concurrency || len(expected) >= min(parameters.MaxClaims, parameters.MaxDispatches) {
					break
				}
				expected = append(expected, work.WorkID)
				occupied++
			}
			claimed, dispatches := []string{}, map[string]bool{}
			for _, raw := range commit.Operations {
				var operation protocol.ClaimOperation
				require.NoError(t, json.Unmarshal(raw, &operation))
				if operation.Kind == "Claim" {
					claimed = append(claimed, operation.WorkID)
					dispatches[operation.DispatchID] = true
				}
			}
			require.Equal(t, expected, claimed, "Claims departed from priority/FIFO order under the pool limit")
			require.Len(t, dispatches, len(claimed), "a Dispatch carries exactly one Claim")
		}
		next, err := protocol.AppendCommit(state, commit)
		require.NoError(t, err)
		state = next
	}
}

func assertStressLifecycle(t *testing.T, state protocol.Projection, host *stressHost, graph string, start, count int) int {
	t.Helper()
	require.Len(t, state.Works, count, "lost or duplicated Work")
	require.Len(t, state.Claims, count, "lost or duplicated Claim")
	require.Len(t, state.Dispatches, count, "one Dispatch per Claim")
	require.Equal(t, count, state.Stats.Completed)
	require.Zero(t, state.Stats.Available)
	require.Zero(t, state.Stats.Claimed)
	require.Zero(t, state.Stats.Dispatches, "no Dispatch may stay open")
	host.mu.Lock()
	defer host.mu.Unlock()
	expected := map[string]bool{}
	for index := range count {
		expected[protocol.NodeID(graph, fmt.Sprintf("item-%d", start+index))] = true
	}
	receiptOf := func(work *protocol.WorkState) map[string]string {
		var effects []struct {
			Receipt string `json:"receipt"`
		}
		require.NoError(t, json.Unmarshal(work.Effects, &effects))
		require.Len(t, effects, 1)
		return host.receipts[effects[0].Receipt]
	}
	for _, work := range state.Works {
		require.True(t, expected[work.WorkID], "unexpected or duplicated Work identity")
		delete(expected, work.WorkID)
		require.Equal(t, "completed", work.State)
		require.Zero(t, work.Attempts, "a completed first attempt consumes no attempt")
		receipt := receiptOf(work)
		require.Equal(t, work.WorkID, receipt["work_id"])
		require.Equal(t, work.ClaimID, receipt["claim_id"])
	}
	require.Empty(t, expected)
	assertStressDispatchOrder(t, state.Transactions)
	duplicateRuns := 0
	for _, dispatch := range state.Dispatches {
		launches := host.launches[dispatch.DispatchID]
		require.Equal(t, "closed", dispatch.State)
		require.NotNil(t, dispatch.Launch)
		require.Contains(t, launches, dispatch.Launch.RunID, "recorded launch is not a POSTed run")
		require.Equal(t, host.ref, dispatch.Launch.Revision)
		require.Equal(t, &protocol.RunBinding{RunID: dispatch.Launch.RunID, RunAttempt: 1}, dispatch.Run, "only the recorded launch binds")
		run := host.runs[dispatch.Launch.RunID]
		require.Equal(t, "completed", run["status"])
		require.Equal(t, "success", run["conclusion"])
		claim := state.Claims[dispatch.Claims[0]]
		work := state.Works[claim.WorkID]
		require.Equal(t, "completed", claim.State)
		require.Equal(t, work.CompletionID, claim.TerminalCommitID)
		receipt := receiptOf(work)
		require.Equal(t, dispatch.Launch.RunID, receipt["run_id"])
		require.Equal(t, dispatch.DispatchID, receipt["dispatch_id"])
		require.Equal(t, claim.Handle, receipt["handle"])
		for _, runID := range launches {
			if runID == dispatch.Launch.RunID {
				continue
			}
			// A second POST created a real run; it was refused, cancelled and delivered nothing.
			duplicateRuns++
			require.Equal(t, "cancelled", host.runs[runID]["conclusion"])
			require.False(t, host.deliveredBy(runID))
		}
	}
	return duplicateRuns
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

func stressLifecycleJobs(simulator *stressSimulator, jobs []stressLifecycleJob) []func(context.Context, int) (stressLifecycleResult, error) {
	runs := make([]func(context.Context, int) (stressLifecycleResult, error), len(jobs))
	for index, job := range jobs {
		runs[index] = func(ctx context.Context, worker int) (stressLifecycleResult, error) {
			return simulator.lifecycle(ctx, worker, job)
		}
	}
	return runs
}

func stressSubmitJobs(simulator *stressSimulator, jobs []stressSubmitJob) []func(context.Context, int) (stressSubmitResult, error) {
	runs := make([]func(context.Context, int) (stressSubmitResult, error), len(jobs))
	for index, job := range jobs {
		runs[index] = func(ctx context.Context, worker int) (stressSubmitResult, error) {
			return simulator.submit(ctx, worker, job)
		}
	}
	return runs
}

func stressGrantJobs(simulator *stressSimulator, grants []stressGrant) []func(context.Context, int) (stressDecision, error) {
	runs := make([]func(context.Context, int) (stressDecision, error), len(grants))
	for index, grant := range grants {
		runs[index] = func(ctx context.Context, worker int) (stressDecision, error) {
			return simulator.dispatch(ctx, worker, grant)
		}
	}
	return runs
}

// runStressLifecycle runs independent rotating bounded branches; workers publish concurrently
// within each branch. Every Dispatch gets a real POST, a recorded launch (only that run may
// bind), a provenance-checked Bound, a no-op effect receipt and a Completion. A concurrent
// duplicate launch on the first branch creates a second run that is refused.
func runStressLifecycle(t *testing.T, ctx context.Context, options stressOptions) map[string]any {
	t.Helper()
	host := newStressHost(t)
	simulator := &stressSimulator{host: host, policy: stressLifecyclePolicy(t, options.workers), workers: options.workers}
	planned := ceilDiv(options.items, options.queueItems)
	report := map[string]any{"mode": "lifecycle", "seed": options.seed, "workers": options.workers, "requested": options.items, "planned_branch_count": planned, "queue_item_bound": options.queueItems,
		"scope": "explicit-bounded-rotating-branch-shards; NOT single-queue 100000 support", "limits": stressProtocolLimits()}
	submitted, claimed, completedTotal, verified, closed, duplicates, forcedRaces := 0, 0, 0, 0, 0, 0, 0
	reasons := map[string]int{}
	queues := []map[string]any{}
	dispatcherRun := 2000
	start := 0
	for index := range planned {
		branch := fmt.Sprintf("stress-%d-%d", options.seed, index)
		graph := branch + "-graph"
		count := min(options.queueItems, options.items-start)
		batch := max(1, min(64, ceilDiv(count, options.workers)))
		submissions := []stressSubmitJob{}
		for offset := 0; offset < count; offset += batch {
			submissions = append(submissions, stressSubmitJob{branch: branch, graph: graph, start: start + offset, count: min(batch, count-offset)})
		}
		if options.faults && index == 0 && len(submissions) >= 2 {
			barrier := newStressBarrier(options.seed)
			forced := slices.Clone(submissions[:2])
			forced[0].barrier, forced[0].barrierKey = barrier, 0
			forced[1].barrier, forced[1].barrierKey = barrier, 1
			replans := simulator.counters.casReplans.Load()
			_, err := runAll(ctx, options.workers, stressSubmitJobs(simulator, forced))
			require.NoError(t, err)
			require.True(t, barrier.forced.Load())
			require.Greater(t, simulator.counters.casReplans.Load(), replans, "the forced race must make real Git refuse one stale candidate")
			forcedRaces++
			_, err = runAll(ctx, options.workers, stressSubmitJobs(simulator, submissions[2:]))
			require.NoError(t, err)
		} else {
			_, err := runAll(ctx, options.workers, stressSubmitJobs(simulator, submissions))
			require.NoError(t, err)
		}
		replays, err := runAll(ctx, options.workers, stressSubmitJobs(simulator, []stressSubmitJob{submissions[0], submissions[len(submissions)-1]}))
		require.NoError(t, err)
		for _, replay := range replays {
			require.True(t, replay.recovered, "stable submission replay did not recover original request")
		}
		submitted += count

		completed, round := 0, 0
		var firstGrant *stressGrant
		for completed < count {
			grants := []stressGrant{}
			for range min(options.workers, 4, ceilDiv(count-completed, stressGrantClaims)) {
				grants = append(grants, stressGrant{branch: branch, runID: strconv.Itoa(dispatcherRun), parameters: stressDispatchParameters(simulator.policy, "default", stressGrantClaims)})
				dispatcherRun++
			}
			decisions, err := runAll(ctx, options.workers, stressGrantJobs(simulator, grants))
			require.NoError(t, err)
			assignments := []protocol.Assignment{}
			for position, decision := range decisions {
				// A grant that found the pool full commits nothing; replay a committed one.
				if firstGrant == nil && len(decision.assignments) > 0 {
					firstGrant = &grants[position]
				}
				if decision.reason != "" {
					reasons[decision.reason]++
				}
				assignments = append(assignments, decision.assignments...)
			}
			require.NotEmpty(t, assignments, "queue stalled with unfinished Work")
			dispatchIDs, workIDs, claimIDs := map[string]bool{}, map[string]bool{}, map[string]bool{}
			for _, assignment := range assignments {
				require.Len(t, assignment.Claims, 1, "a granted Dispatch carries exactly one Claim")
				dispatchIDs[assignment.DispatchID] = true
				workIDs[assignment.Claims[0].WorkID] = true
				claimIDs[assignment.Claims[0].ClaimID] = true
			}
			require.Len(t, dispatchIDs, len(assignments), "duplicate Dispatch reservation")
			require.Len(t, workIDs, len(assignments), "duplicate reservation owner")
			require.Len(t, claimIDs, len(assignments))
			claimed += len(assignments)
			jobs := []stressLifecycleJob{}
			for _, assignment := range assignments {
				jobs = append(jobs, stressLifecycleJob{branch: branch, assignment: assignment})
			}
			// A concurrent second launcher of the same Dispatch: at most one launch is recorded.
			if options.faults && index == 0 && round == 0 {
				jobs = slices.Insert(jobs, 1, jobs[0])
			}
			results, err := runAll(ctx, options.workers, stressLifecycleJobs(simulator, jobs))
			require.NoError(t, err)
			finished := 0
			for _, result := range results {
				if result.completed {
					finished++
				}
			}
			require.Equal(t, len(assignments), finished, "every granted Claim completes exactly once")
			// Replay after the Dispatch closed must not launch or reopen it.
			replayed, err := runAll(ctx, options.workers, stressLifecycleJobs(simulator, jobs[:1]))
			require.NoError(t, err)
			require.True(t, replayed[0].skipped)
			completed += len(assignments)
			completedTotal += len(assignments)
			round++
		}
		cold := simulator.coldAndCheckpoint(t, ctx, branch)
		duplicateRuns := assertStressLifecycle(t, cold.history, host, graph, start, count)
		// The grant's request survives the checkpoint: its replay is still recovered, not re-planned.
		require.NotNil(t, firstGrant)
		grantReplay, err := runAll(ctx, options.workers, stressGrantJobs(simulator, []stressGrant{*firstGrant}))
		require.NoError(t, err)
		require.True(t, grantReplay[0].recovered, "stable grant request was not recovered")
		require.Len(t, host.receipts, count)
		verified += count
		closed += len(cold.history.Dispatches)
		duplicates += duplicateRuns
		require.Equal(t, "no_work", cold.selectionReason)
		queues = append(queues, map[string]any{"branch": branch, "requested": count, "submitted": len(cold.history.Works), "claimed": len(cold.history.Claims), "completed": cold.history.Stats.Completed,
			"ledger_bytes": cold.ledgerBytes, "checkpoint_bytes": cold.bounded.Bytes, "checkpoint_requests": cold.bounded.Requests, "checkpoint_works": cold.bounded.Works,
			"cold_replay_ms": cold.coldReplayMs, "checkpoint_ms": cold.checkpointMs, "transactions": len(cold.history.Transactions), "dispatches": len(cold.history.Dispatches), "duplicate_runs": duplicateRuns})
		require.Zero(t, cold.bounded.Works, "the checkpoint folds every completed Work")
		require.Equal(t, min(len(cold.history.Transactions), protocol.RetainedRequests), cold.bounded.Requests, "a short log keeps its whole request window")
		start += count
		// Retire only fully verified fixtures.
		host.mustGit(t, "", "fsck", "--strict", "--no-dangling")
		host.mustGit(t, "", "update-ref", "-d", "refs/heads/"+branch)
		host.mustGit(t, "", "prune", "--expire=now")
		host.retire()
	}
	require.Equal(t, options.items, submitted)
	require.Equal(t, options.items, claimed)
	require.Equal(t, options.items, completedTotal)
	require.Equal(t, options.items, verified)
	require.Equal(t, options.items, closed)
	require.Equal(t, closed+duplicates, host.posts)
	counters := simulator.counters.report()
	if options.faults && options.items > 1 {
		require.Positive(t, forcedRaces)
		require.Positive(t, counters["cas_replans"], "no genuine compare-and-swap conflict was observed")
		require.Positive(t, counters["recovered_publications"])
		require.LessOrEqual(t, duplicates, 1)
		require.Equal(t, int64(duplicates), counters["duplicate_launch_refusals"])
		require.GreaterOrEqual(t, counters["binding_checks"], int64(options.items*11))
	}
	requireStressProtocolLimits(t)
	host.mustGit(t, "", "fsck", "--strict", "--no-dangling")
	ledgerTotal := 0
	for _, queue := range queues {
		ledgerTotal += queue["ledger_bytes"].(int)
	}
	maps := map[string]any{"submitted": submitted, "claimed": claimed, "completed": completedTotal, "verified_results": verified, "closed_dispatches": closed, "duplicate_runs": duplicates,
		"dispatch_reasons": reasons, "branch_count": planned, "queues": queues, "publisher_metrics": counters, "ledger_bytes_total": ledgerTotal,
		"git_metrics": map[string]int64{"harness_git_commands": host.gitCount.Load(), "native_posts": int64(host.posts), "forced_races": int64(forcedRaces)}}
	for key, value := range maps {
		report[key] = value
	}
	report["ok"] = true
	return report
}

// runStressSaturation fills one queue through production admission and reports the first
// real refusal (the compiled pending_limit), then proves replay enforces the same ceiling.
func runStressSaturation(t *testing.T, ctx context.Context, options stressOptions) map[string]any {
	t.Helper()
	host := newStressHost(t)
	simulator := &stressSimulator{host: host, policy: stressLifecyclePolicy(t, options.workers), workers: options.workers}
	branch := fmt.Sprintf("stress-%d-0", options.seed)
	graph := branch + "-graph"
	accepted, attempted := 0, 0
	var saturation map[string]any
	for accepted < options.items {
		size := min(stressSubmitBatch, options.items-accepted)
		attempted += size
		_, err := runAll(ctx, options.workers, stressSubmitJobs(simulator, []stressSubmitJob{{branch: branch, graph: fmt.Sprintf("%s-%d", graph, accepted), start: accepted, count: size}}))
		if err != nil {
			require.Contains(t, stressAdmissionRefusals, protocol.ErrorCode(err), err.Error())
			saturation = map[string]any{"code": protocol.ErrorCode(err), "message": err.Error(), "accepted": accepted, "refused_batch": size, "attempted": attempted, "not_attempted": options.items - attempted}
			break
		}
		accepted += size
	}
	if saturation != nil && saturation["code"] == "work_queue_pending_limit" {
		// The replay engine enforces the protocol's pending ceiling even if a publisher skipped the policy check.
		snapshot, err := simulator.read(ctx, branch)
		require.NoError(t, err)
		value, err := protocol.GenericValue(map[string]any{"nodes": []any{map[string]any{"graph_id": branch + "-ceiling", "node_key": "over", "payload": map[string]any{}}}})
		require.NoError(t, err)
		works, err := normalizeSubmitParameters(value, simulator.policy)
		require.NoError(t, err)
		producer := stressActor("producer", "", 0, "")
		request, err := protocol.NewRequest("submit", producer, protocol.WorkIDsParameters{WorkIDs: []string{works[0]["work_id"].(string)}})
		require.NoError(t, err)
		operations, err := stressOps(works[0])
		require.NoError(t, err)
		_, err = protocol.AppendCommit(snapshot.State, protocol.BuildCommit(snapshot.State, producer, request, operations, stressAt))
		require.Error(t, err, "replay admitted Work beyond the protocol pending ceiling")
		saturation["replay_ceiling"] = map[string]any{"code": protocol.ErrorCode(err), "message": err.Error()}
	}
	cold := simulator.coldAndCheckpoint(t, ctx, branch)
	require.Len(t, cold.state.Works, accepted)
	if options.items == 100000 {
		require.NotNil(t, saturation)
		require.Equal(t, 4096, accepted)
		require.Equal(t, "work_queue_pending_limit", saturation["code"])
		require.Equal(t, 4352, saturation["attempted"])
		require.Equal(t, 256, saturation["refused_batch"])
		require.Equal(t, 95648, saturation["not_attempted"])
		require.Equal(t, "resource_limit", saturation["replay_ceiling"].(map[string]any)["code"], "replay enforces the protocol ceiling below the policy check")
		require.Equal(t, "claim_budget_reached", cold.selectionReason)
	}
	require.Zero(t, host.posts)
	host.mustGit(t, "", "fsck", "--strict", "--no-dangling")
	return map[string]any{"ok": true, "mode": "saturation", "seed": options.seed, "workers": options.workers, "requested": options.items, "submitted": accepted, "claimed": 0, "completed": 0,
		"scope": "single-queue admission saturation; NOT full-lifecycle throughput", "saturation": saturation, "limits": stressProtocolLimits(),
		"queues": []map[string]any{{"branch": branch, "requested": options.items, "submitted": accepted, "ledger_bytes": cold.ledgerBytes, "checkpoint_bytes": cold.bounded.Bytes,
			"checkpoint_requests": cold.bounded.Requests, "checkpoint_works": cold.bounded.Works, "cold_replay_ms": cold.coldReplayMs, "checkpoint_ms": cold.checkpointMs,
			"selection_reason": cold.selectionReason, "transactions": len(cold.history.Transactions)}},
		"publisher_metrics": simulator.counters.report()}
}

// appendHistoryBatch appends one historical batch to state in place and returns the bytes it
// adds: submit, dispatch_next (one Claim per Dispatch) and one dispatcher launch commit per
// Dispatch recording its prelaunch failure, each built by the production planners.
func appendHistoryBatch(state *protocol.Projection, policy *PolicyEnv, prefix string, batch, count int) (int, error) {
	bytesAdded := 0
	appendCommit := func(actor protocol.Actor, request protocol.Request, operations []protocol.Operation) error {
		commit := protocol.BuildCommit(*state, actor, request, operations, stressAt)
		value, err := protocol.GenericValue(commit)
		if err != nil {
			return err
		}
		if err := state.ApplyCommitValue(value); err != nil {
			return err
		}
		line, err := protocol.CanonicalValue(commit)
		bytesAdded += len(line) + 1
		return err
	}
	nodes := make([]any, count)
	for index := range count {
		nodes[index] = map[string]any{"graph_id": fmt.Sprintf("%s-g%d", prefix, batch), "node_key": fmt.Sprintf("n%d", index), "payload": map[string]any{}}
	}
	value, err := protocol.GenericValue(map[string]any{"nodes": nodes})
	if err != nil {
		return 0, err
	}
	works, err := normalizeSubmitParameters(value, policy)
	if err != nil {
		return 0, err
	}
	ids, values := []string{}, []any{}
	for _, work := range works {
		ids = append(ids, work["work_id"].(string))
		values = append(values, work)
	}
	producer := stressActor("producer", "", 0, "")
	submit, err := protocol.NewRequest("submit", producer, protocol.WorkIDsParameters{WorkIDs: ids})
	if err != nil {
		return 0, err
	}
	operations, err := stressOps(values...)
	if err != nil {
		return 0, err
	}
	if err := appendCommit(producer, submit, operations); err != nil {
		return 0, err
	}
	// Each grant is its own dispatcher run; identical parameters from one run are one request.
	dispatcher := stressActor("dispatcher", strconv.Itoa(1000+batch), 0, "")
	parameters := stressDispatchParameters(policy, "default", count)
	grant, err := protocol.NewRequest("dispatch_next", dispatcher, parameters)
	if err != nil {
		return 0, err
	}
	state.ProjectStats()
	decision, err := protocol.PlanDispatch(*state, parameters, grant.ID)
	if err != nil {
		return 0, err
	}
	if len(decision.Operations) != count {
		return 0, fmt.Errorf("historical batch must be granted in full: %d of %d", len(decision.Operations), count)
	}
	claims := []any{}
	for _, claim := range decision.Operations {
		claims = append(claims, claim)
	}
	if operations, err = stressOps(claims...); err != nil {
		return 0, err
	}
	if err := appendCommit(dispatcher, grant, operations); err != nil {
		return 0, err
	}
	for _, dispatchID := range decision.Dispatches {
		launch, err := protocol.NewRequest("launch", dispatcher, stressDispatchIDParameters(dispatchID))
		if err != nil {
			return 0, err
		}
		if err := appendCommit(dispatcher, launch, protocol.ReleaseOperations(*state, dispatchID, "launch_failed", attemptsOf(policy))); err != nil {
			return 0, err
		}
	}
	state.ProjectStats()
	return bytesAdded, nil
}

func stressProbeWorks(t *testing.T, policy *PolicyEnv, graph string) []object {
	t.Helper()
	nodes := make([]any, stressProbes)
	for index := range stressProbes {
		nodes[index] = map[string]any{"graph_id": graph, "node_key": fmt.Sprintf("p%d", index), "pool": "probe", "payload": map[string]any{"probe": index}}
	}
	value, err := protocol.GenericValue(map[string]any{"nodes": nodes})
	require.NoError(t, err)
	works, err := normalizeSubmitParameters(value, policy)
	require.NoError(t, err)
	return works
}

// testStressCheckpointWindow: a checkpoint never retains more than RetainedRequests request
// IDs and keeps every live record.
func testStressCheckpointWindow(t *testing.T) {
	policy := stressRetainedPolicy(t)
	producer, administrator := stressActor("producer", "", 0, ""), stressActor("administrator", "", 0, "")
	probes := stressProbeWorks(t, policy, "window-probes")
	ids, values := []string{}, []any{}
	for _, work := range probes {
		ids = append(ids, work["work_id"].(string))
		values = append(values, work)
	}
	request, err := protocol.NewRequest("submit", producer, protocol.WorkIDsParameters{WorkIDs: ids})
	require.NoError(t, err)
	operations, err := stressOps(values...)
	require.NoError(t, err)
	state, err := protocol.Replay([]protocol.QueueCommit{protocol.BuildCommit(protocol.NewProjection(), producer, request, operations, stressAt)})
	require.NoError(t, err)
	// One unfolded log longer than the request window: 1 + 33 * 130 commits.
	for batch := range 33 {
		_, err := appendHistoryBatch(&state, policy, "window", batch, stressHistoryBatch)
		require.NoError(t, err)
	}
	require.Len(t, state.Transactions, 4291)
	require.Greater(t, len(state.Requests), protocol.RetainedRequests)
	bounded, err := verifiedCheckpoint(state, administrator)
	require.NoError(t, err)
	require.Equal(t, stressBounded{Bytes: bounded.Bytes, Requests: 4096, Works: stressProbes, Claims: 0}, bounded, "only the live probes and the newest 4096 requests survive")
	checkpoint, err := protocol.CheckpointCommit(state, administrator, stressAt)
	require.NoError(t, err)
	tampered := func(mutate func(snapshot map[string]any)) protocol.QueueCommit {
		value, err := protocol.GenericValue(checkpoint)
		require.NoError(t, err)
		operation := value.(map[string]any)["operations"].([]any)[0].(map[string]any)
		mutate(operation["state"].(map[string]any))
		data, err := protocol.CanonicalGeneric(value)
		require.NoError(t, err)
		var commit protocol.QueueCommit
		require.NoError(t, json.Unmarshal(data, &commit))
		return commit
	}
	// Production restore refuses a window past the bound.
	_, err = protocol.Replay([]protocol.QueueCommit{tampered(func(snapshot map[string]any) {
		snapshot["requests"] = append(snapshot["requests"].([]any), "request:one-too-many")
	})})
	requireCode(t, err, "checkpoint_invalid")
	// The harness oracle refuses a stale window and a lost live Work, which restore cannot see.
	oldest := state.Transactions[0].Request.ID
	_, err = assertBoundedCheckpoint(state, tampered(func(snapshot map[string]any) { snapshot["requests"].([]any)[0] = oldest }))
	require.ErrorContains(t, err, "request window")
	probe := probes[0]["work_id"].(string)
	_, err = assertBoundedCheckpoint(state, tampered(func(snapshot map[string]any) {
		delete(snapshot["works"].(map[string]any), probe)
		delete(snapshot["work_creators"].(map[string]any), probe)
	}))
	require.ErrorContains(t, err, "lost live Work")
}

// testStressCheckpointRace: a checkpoint loses a real-Git publication race, refreshes, and
// preserves cold replay.
func testStressCheckpointRace(t *testing.T) {
	ctx := t.Context()
	host := newStressHost(t)
	branchName := "checkpoint-race"
	branch := host.branch(branchName)
	simulator := &stressSimulator{host: host, policy: stressLifecyclePolicy(t, 2), workers: 2}
	administrator, dispatcher := stressActor("administrator", "", 0, ""), stressActor("dispatcher", "", 0, "")
	submit := func(name string) Publication {
		t.Helper()
		value, err := protocol.GenericValue(map[string]any{"nodes": []any{map[string]any{"graph_id": "checkpoint-graph", "node_key": name, "payload": map[string]any{"item": name}}}})
		require.NoError(t, err)
		works, err := normalizeSubmitParameters(value, simulator.policy)
		require.NoError(t, err)
		published, err := branch.Publish(ctx, stressActor("producer", "", 0, ""), "submit", protocol.WorkIDsParameters{WorkIDs: []string{works[0]["work_id"].(string)}}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
			if _, exists := state.Works[works[0]["work_id"].(string)]; exists {
				return nil, nil
			}
			return stressOps(works[0])
		})
		require.NoError(t, err)
		return published
	}
	read := func() Snapshot {
		t.Helper()
		snapshot, err := branch.Read(ctx)
		require.NoError(t, err)
		return snapshot
	}
	submit("first")
	stale := read()
	require.Len(t, stale.State.Transactions, 1, "first Work is one native publication")
	require.Len(t, stale.State.Transactions[0].Operations, 1)
	require.Contains(t, string(stale.State.Transactions[0].Operations[0]), `"kind":"Work"`, "v6 genesis carries no Policy: the compiled policy stays outside the ledger")
	require.Equal(t, "submit", stale.State.Transactions[0].Request.Kind)
	require.Equal(t, "producer", stale.State.Transactions[0].Actor.Role)
	for _, work := range stale.State.Works {
		require.Equal(t, protocol.Position{Commit: 0, Operation: 0}, work.Position)
	}
	require.True(t, submit("first").Recovered, "genesis retry must recover the original submission")
	staleCheckpoint, err := protocol.CheckpointCommit(stale.State, administrator, stressAt)
	require.NoError(t, err)
	submit("racing")
	parameters := stressDispatchParameters(simulator.policy, "default", 1)
	grant, err := branch.Publish(ctx, dispatcher, "dispatch_next", parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
		decision, err := protocol.PlanDispatch(state, parameters, request.ID)
		if err != nil {
			return nil, err
		}
		values := []any{}
		for _, claim := range decision.Operations {
			values = append(values, claim)
		}
		return stressOps(values...)
	})
	require.NoError(t, err)
	require.Len(t, grant.Commit.Operations, 1)
	// A checkpoint candidate built on the stale head is refused by Git's expected-old update.
	line, err := protocol.CanonicalValue(staleCheckpoint)
	require.NoError(t, err)
	require.Error(t, host.persist(branchName, stale.Head, string(line)+"\n", "checkpoint candidate"), "a stale checkpoint candidate must not move the branch")
	fresh := read()
	require.Len(t, fresh.State.Works, 2, "failed checkpoint must not erase competing submission")
	require.Len(t, fresh.State.Claims, 1, "checkpoint must preserve an open Claim")
	checkpointed, err := branch.Checkpoint(ctx, administrator, 0)
	require.NoError(t, err)
	require.True(t, checkpointed.Checkpointed)
	restored := read()
	require.Len(t, restored.State.Transactions, 1)
	root := restored.State.Transactions[0]
	require.Nil(t, root.Previous, "a checkpoint is a root commit")
	var snapshot map[string]any
	require.NoError(t, json.Unmarshal(root.Operations[0], &snapshot))
	require.Equal(t, "Checkpoint", snapshot["kind"])
	require.NotContains(t, snapshot, "history", "checkpoint must store minimal state, not a compressed historical log")
	require.NotContains(t, snapshot["state"], "transactions", "checkpoint snapshot must not embed the transaction log")
	require.Len(t, restored.State.Works, 2)
	require.Len(t, restored.State.Claims, 1)
	require.Len(t, restored.State.Dispatches, 1)
	for id, work := range fresh.State.Works {
		require.NoError(t, sameStressRecord(restored.State.Works[id], work, "restored Work "+id))
	}
	for id, claim := range fresh.State.Claims {
		require.NoError(t, sameStressRecord(restored.State.Claims[id], claim, "restored Claim "+id))
	}
	for id, dispatch := range fresh.State.Dispatches {
		require.NoError(t, sameStressRecord(restored.State.Dispatches[id], dispatch, "restored Dispatch "+id))
	}
	var claim *protocol.ClaimState
	for _, member := range restored.State.Claims {
		claim = member
	}
	require.Equal(t, "open", claim.State, "the granted Claim stays open across the checkpoint")
	require.Equal(t, "reserved", restored.State.Dispatches[claim.DispatchID].State)
	require.Len(t, restored.State.Requests, len(fresh.State.Requests)+1)
	// Malformed one-Claim-per-Dispatch ownership is checkpoint_invalid, never an empty or truncated queue.
	tampered := func(mutate func(state map[string]any)) error {
		value, err := protocol.GenericValue(root)
		require.NoError(t, err)
		mutate(value.(map[string]any)["operations"].([]any)[0].(map[string]any)["state"].(map[string]any))
		_, err = protocol.ReplayValues([]any{value})
		return err
	}
	requireCode(t, tampered(func(state map[string]any) {
		state["dispatches"].(map[string]any)[claim.DispatchID].(map[string]any)["state"] = "closed"
	}), "checkpoint_invalid")
	requireCode(t, tampered(func(state map[string]any) {
		record := state["dispatches"].(map[string]any)[claim.DispatchID].(map[string]any)
		record["claims"] = append(record["claims"].([]any), claim.ClaimID)
	}), "checkpoint_invalid")
	var available string
	for id, work := range fresh.State.Works {
		if work.State == "available" {
			available = id
		}
	}
	requireCode(t, tampered(func(state map[string]any) {
		claims := state["claims"].(map[string]any)
		hidden := map[string]any{}
		for key, value := range claims[claim.ClaimID].(map[string]any) {
			hidden[key] = value
		}
		hidden["claim_id"], hidden["work_id"] = "hidden", available
		claims["hidden"] = hidden
		work := state["works"].(map[string]any)[available].(map[string]any)
		work["state"], work["claim_id"] = "claimed", "hidden"
	}), "checkpoint_invalid")
	submit("after-checkpoint")
	continued := read()
	require.Len(t, continued.State.Transactions, 2)
	require.Len(t, continued.State.Works, 3, "post-checkpoint append must preserve snapshot Work")
	require.Equal(t, root.ID, *continued.State.Transactions[1].Previous)

	// Two checkpoint publishers race on one head: real Git accepts one; the other refreshes.
	// Distinct administrator runs make distinct candidates (identical ones are one Git commit).
	barrier := newStressBarrier(0)
	outcomes, err := runAll(ctx, 2, []func(context.Context, int) (CheckpointResult, error){
		func(ctx context.Context, _ int) (CheckpointResult, error) {
			return racingCheckpoint(ctx, branch, administrator, barrier, 0)
		},
		func(ctx context.Context, _ int) (CheckpointResult, error) {
			return racingCheckpoint(ctx, branch, stressActor("administrator", "101", 0, ""), barrier, 1)
		},
	})
	require.NoError(t, err, "both checkpoint publishers must recover after one wins a ref race")
	require.True(t, barrier.forced.Load())
	require.Equal(t, 1, boolCount(outcomes[0].Checkpointed, outcomes[1].Checkpointed), "exactly one racing checkpoint is a fresh publication")
	require.Len(t, read().State.Works, 3, "competing checkpoint must not lose snapshot Work")

	// A checkpoint writer whose source read is overtaken by a submission and a competing
	// checkpoint retries and preserves Work published in between.
	submit("intervening-baseline")
	injected := false
	recovered, err := branch.CheckpointWith(ctx, administrator, 0, func(ctx context.Context, _ protocol.Projection, _ map[string]*protocol.ClaimState) (bool, error) {
		if !injected {
			injected = true
			submit("intervening")
			if _, err := branch.Checkpoint(ctx, administrator, 0); err != nil {
				return false, err
			}
		}
		return false, nil
	})
	require.NoError(t, err)
	require.True(t, injected, "the checkpoint writer must encounter a competing mutation and checkpoint")
	require.False(t, recovered.Checkpointed)
	current := read()
	require.Len(t, current.State.Works, 5, "checkpoint retry must preserve Work published between source read and competing checkpoint")
	require.Len(t, current.State.Transactions, 1)
	require.Contains(t, string(current.State.Transactions[0].Operations[0]), `"kind":"Checkpoint"`)
	host.mustGit(t, "", "fsck", "--strict", "--no-dangling")
}

func racingCheckpoint(ctx context.Context, branch Branch, actor protocol.Actor, barrier *stressBarrier, key int) (CheckpointResult, error) {
	first := true
	result, err := branch.CheckpointWith(ctx, actor, 0, func(ctx context.Context, _ protocol.Projection, _ map[string]*protocol.ClaimState) (bool, error) {
		if first {
			first = false
			return false, barrier.arrive(ctx, key)
		}
		return false, nil
	})
	barrier.release(key)
	return result, err
}

func boolCount(values ...bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

type stressHistoryCheck struct {
	Work           int    `json:"work"`
	Claims         int    `json:"claims"`
	Completed      int    `json:"completed"`
	LedgerBytes    int    `json:"ledger_bytes"`
	Projection     string `json:"projection_sha256"`
	ColdReplayMs   int64  `json:"cold_replay_ms"`
	TenPlansMs     int64  `json:"ten_batch_plans_ms"`
	CheckpointMs   int64  `json:"checkpoint_ms"`
	CheckpointSize int    `json:"checkpoint_bytes"`
	CheckpointReqs int    `json:"checkpoint_requests"`
}

// historyCheck cold-reads the history ledger, plans the probes ten times deterministically
// and builds a verified checkpoint, as one concurrent reader.
func (s *stressSimulator) historyCheck(ctx context.Context, branch string, expectedWork, expectedClaims int, parameters protocol.DispatchParameters, requestID string) (stressHistoryCheck, error) {
	started := time.Now()
	cold, err := s.read(ctx, branch)
	if err != nil {
		return stressHistoryCheck{}, err
	}
	coldMs := time.Since(started).Milliseconds()
	if err := stressCheck(len(cold.State.Works) == expectedWork && len(cold.State.Claims) == expectedClaims && cold.State.Stats.Cancelled == expectedClaims && cold.State.Stats.Available == expectedWork-expectedClaims,
		"history reader saw %d Work, %d Claims", len(cold.State.Works), len(cold.State.Claims)); err != nil {
		return stressHistoryCheck{}, err
	}
	digest, err := stressDigest(cold.State)
	if err != nil {
		return stressHistoryCheck{}, err
	}
	planStarted := time.Now()
	var selected []byte
	for range 10 {
		decision, err := protocol.PlanDispatch(cold.State, parameters, requestID)
		if err != nil {
			return stressHistoryCheck{}, err
		}
		prefix, err := protocol.CanonicalValue(decision.Operations)
		if err != nil {
			return stressHistoryCheck{}, err
		}
		if err := stressCheck(len(decision.Operations) == expectedWork-expectedClaims && (selected == nil || bytes.Equal(prefix, selected)), "large retained-history planning changed its deterministic prefix"); err != nil {
			return stressHistoryCheck{}, err
		}
		selected = prefix
	}
	planMs := time.Since(planStarted).Milliseconds()
	checkpointStarted := time.Now()
	bounded, err := verifiedCheckpoint(cold.State, stressActor("administrator", "", 0, ""))
	if err != nil {
		return stressHistoryCheck{}, err
	}
	s.counters.historyChecks.Add(1)
	return stressHistoryCheck{Work: len(cold.State.Works), Claims: len(cold.State.Claims), Completed: cold.State.Stats.Completed, LedgerBytes: len(cold.Data), Projection: digest,
		ColdReplayMs: coldMs, TenPlansMs: planMs, CheckpointMs: time.Since(checkpointStarted).Milliseconds(), CheckpointSize: bounded.Bytes, CheckpointReqs: bounded.Requests}, nil
}

// runStressHistory builds lifetime history (items counts historical Work plus their Claims)
// on one real Git queue the way it accrues in production: batches are appended to the head
// and, whenever the log passes CheckpointAfterLines, the epoch is persisted and maintenance's
// production checkpoint folds it. The tail epoch is cold-checked concurrently by several
// readers, then checkpointed. A 16-Work concurrent lifecycle smoke is reported separately.
func runStressHistory(t *testing.T, ctx context.Context, options stressOptions) map[string]any {
	t.Helper()
	requested := options.items / 2
	smokeOptions := options
	smokeOptions.items, smokeOptions.queueItems = 16, 32
	smoke := runStressLifecycle(t, ctx, smokeOptions)
	require.Equal(t, 16, smoke["completed"])

	host := newStressHost(t)
	policy := stressRetainedPolicy(t)
	simulator := &stressSimulator{host: host, policy: policy, workers: options.workers}
	branchName := fmt.Sprintf("retained-%d-0", options.seed)
	branch := host.branch(branchName)
	probes := stressProbeWorks(t, policy, branchName+"-probes")
	ids, values := []string{}, []any{}
	for _, work := range probes {
		ids = append(ids, work["work_id"].(string))
		values = append(values, work)
	}
	_, err := branch.Publish(ctx, stressActor("producer", "", 0, ""), "submit", protocol.WorkIDsParameters{WorkIDs: ids}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		return stressOps(values...)
	})
	require.NoError(t, err)
	current, err := branch.Read(ctx)
	require.NoError(t, err)

	state := current.State
	ledgerBytes, maxLedgerBytes := len(current.Data), len(current.Data)
	accepted, tail, batch := 0, 0, 0
	var saturation map[string]any
	epochs := []map[string]any{}
	maxCheckpointBytes, maxCheckpointRequests, maxCheckpointWorks := 0, 0, 0
	persist := func(message string) {
		t.Helper()
		content, err := protocol.SerializeTransactions(state.Transactions)
		require.NoError(t, err)
		require.Equal(t, ledgerBytes, len(content))
		require.NoError(t, host.persist(branchName, current.Head, string(content), message))
	}
	for accepted < requested {
		require.NoError(t, ctx.Err())
		count := min(stressHistoryBatch, requested-accepted)
		committed := len(state.Transactions)
		added, err := appendHistoryBatch(&state, policy, branchName, batch, count)
		require.NoError(t, err)
		if ledgerBytes+added > protocol.LedgerBytes {
			saturation = map[string]any{"code": "ledger_limit", "message": fmt.Sprintf("the next %d historical Work would exceed the %d-byte ledger bound", count, protocol.LedgerBytes),
				"accepted_history_work": accepted, "refused_batch": count, "requested_history_work": requested, "unconstructed_history_work": requested - accepted}
			state, err = protocol.Replay(state.Transactions[:committed])
			require.NoError(t, err)
			break
		}
		ledgerBytes += added
		maxLedgerBytes = max(maxLedgerBytes, ledgerBytes)
		accepted += count
		tail += count
		batch++
		if len(state.Transactions) > protocol.CheckpointAfterLines {
			persist(fmt.Sprintf("Persist retained history epoch %d", len(epochs)))
			// Production maintenance: the reconciler checkpoints once the log passes CheckpointAfterLines.
			reconciler := stressActor("reconciler", strconv.Itoa(5000+len(epochs)), 0, "")
			published, err := branch.Checkpoint(ctx, reconciler, protocol.CheckpointAfterLines)
			require.NoError(t, err)
			require.True(t, published.Checkpointed, "maintenance must checkpoint a log past CheckpointAfterLines")
			current, err = branch.Read(ctx)
			require.NoError(t, err)
			require.Len(t, current.State.Transactions, 1)
			bounded, err := assertBoundedCheckpoint(state, current.State.Transactions[0])
			require.NoError(t, err)
			require.Equal(t, len(current.Data), bounded.Bytes)
			epochs = append(epochs, map[string]any{"lines": len(state.Transactions), "ledger_bytes": ledgerBytes, "folded_history_work": tail, "checkpoint_bytes": bounded.Bytes,
				"checkpoint_requests": bounded.Requests, "checkpoint_works": bounded.Works})
			maxCheckpointBytes, maxCheckpointRequests, maxCheckpointWorks = max(maxCheckpointBytes, bounded.Bytes), max(maxCheckpointRequests, bounded.Requests), max(maxCheckpointWorks, bounded.Works)
			state = current.State
			ledgerBytes = bounded.Bytes
			tail = 0
		}
	}
	persist("Persist retained history tail epoch")

	coldStarted := time.Now()
	cold, err := branch.Read(ctx)
	require.NoError(t, err)
	coldMs := time.Since(coldStarted).Milliseconds()
	digest, err := stressDigest(cold.State)
	require.NoError(t, err)
	replayed, err := protocol.Replay(cold.State.Transactions)
	require.NoError(t, err)
	again, err := stressDigest(replayed)
	require.NoError(t, err)
	require.Equal(t, digest, again, "replaying the same commits twice changed the projection")
	// Earlier epochs are folded: the head holds the live probes plus the unfolded tail epoch.
	require.Len(t, cold.State.Works, tail+stressProbes)
	require.Len(t, cold.State.Claims, tail)
	require.Equal(t, tail, cold.State.Stats.Cancelled)
	require.Equal(t, stressProbes, cold.State.Stats.Available)
	require.Zero(t, cold.State.Stats.Completed)
	for _, claim := range cold.State.Claims {
		require.Equal(t, "cancelled", claim.State)
	}
	for _, dispatch := range cold.State.Dispatches {
		require.Equal(t, "closed", dispatch.State)
		require.Nil(t, dispatch.Launch, "a prelaunch release records no launch")
	}
	for _, work := range cold.State.Works {
		if work.Pool == "default" {
			require.Equal(t, "attempts_exhausted", work.CancellationReason)
		}
	}
	probeParameters := stressDispatchParameters(policy, "probe", stressProbes)
	probeRequest, err := protocol.NewRequest("dispatch_next", stressActor("dispatcher", "1", 0, ""), probeParameters)
	require.NoError(t, err)
	readers := min(4, options.workers)
	checks := make([]func(context.Context, int) (stressHistoryCheck, error), readers)
	for index := range checks {
		checks[index] = func(ctx context.Context, _ int) (stressHistoryCheck, error) {
			return simulator.historyCheck(ctx, branchName, tail+stressProbes, tail, probeParameters, probeRequest.ID)
		}
	}
	verifications, err := runAll(ctx, readers, checks)
	require.NoError(t, err)

	// The final checkpoint folds the tail epoch too; Git history keeps the prior content.
	administrator := stressActor("administrator", "", 0, "")
	bounded, err := verifiedCheckpoint(cold.State, administrator)
	require.NoError(t, err)
	for _, verification := range verifications {
		require.Equal(t, digest, verification.Projection)
		require.Equal(t, len(cold.Data), verification.LedgerBytes)
		require.Zero(t, verification.Completed)
		require.Equal(t, bounded.Bytes, verification.CheckpointSize, "history workers built a different checkpoint")
		require.Equal(t, bounded.Requests, verification.CheckpointReqs)
	}
	published, err := branch.Checkpoint(ctx, administrator, 0)
	require.NoError(t, err)
	require.True(t, published.Checkpointed)
	restored, err := branch.Read(ctx)
	require.NoError(t, err)
	require.Len(t, restored.State.Transactions, 1)
	require.Equal(t, bounded.Bytes, len(restored.Data))
	again2, err := assertBoundedCheckpoint(cold.State, restored.State.Transactions[0])
	require.NoError(t, err)
	require.Equal(t, bounded, again2)
	require.Len(t, restored.State.Works, stressProbes, "only live probes survive the final fold")
	maxCheckpointBytes, maxCheckpointRequests, maxCheckpointWorks = max(maxCheckpointBytes, bounded.Bytes), max(maxCheckpointRequests, bounded.Requests), max(maxCheckpointWorks, bounded.Works)
	host.mustGit(t, "", "fsck", "--strict", "--no-dangling")
	require.Zero(t, host.posts)

	report := map[string]any{"ok": true, "mode": "history", "seed": options.seed, "workers": options.workers, "requested": options.items, "requested_history_work": requested,
		"requested_unit": "combined historical Work plus Claim entities; probes and newly completed worker Work counted separately",
		"submitted":      accepted, "seeded_cancelled_work": accepted, "seeded_claims": accepted, "completed": 0, "new_worker_completions": smoke["completed"],
		"history_entities": 2 * accepted, "retained_entities": len(cold.State.Works) + len(cold.State.Claims), "probe_work": stressProbes,
		"checkpoint_epochs": len(epochs), "epochs": epochs, "tail_history_work": tail, "transactions": len(cold.State.Transactions), "pending_work": cold.State.Stats.Available,
		"historical_reservations": len(cold.State.Dispatches), "ledger_bytes": len(cold.Data), "max_ledger_bytes": maxLedgerBytes, "checkpoint_bytes": bounded.Bytes,
		"checkpoint_requests": bounded.Requests, "max_checkpoint_bytes": maxCheckpointBytes, "max_checkpoint_requests": maxCheckpointRequests, "max_checkpoint_works": maxCheckpointWorks,
		"cold_git_read_replay_ms": coldMs, "projection_sha256": digest, "history_validation_workers": readers, "history_worker_verifications": verifications,
		"saturation": saturation, "fixture_batch": stressHistoryBatch, "limits": stressProtocolLimits(), "lifecycle_smoke": smoke, "publisher_metrics": simulator.counters.report(),
		"scope": "lifetime history on one queue across production checkpoint epochs, each checkpoint bounded by the live set plus the request window; NOT 100000 completed Work or 100000 live/pending Work"}
	if options.items == 1280 {
		// Genesis plus four 130-line batches passes 512 lines once; the fifth batch is the unfolded tail.
		require.Equal(t, 640, accepted)
		require.Len(t, epochs, 1)
		require.Equal(t, 128, tail)
		require.Len(t, cold.State.Transactions, 131, "checkpoint root plus one tail batch")
		require.Equal(t, 264, len(cold.State.Works)+len(cold.State.Claims), "live probes plus the tail epoch")
		require.Equal(t, 8, maxCheckpointWorks, "every checkpoint keeps only the live probes")
		require.Equal(t, 521, maxCheckpointRequests, "the epoch checkpoint keeps its whole 521-request log")
		require.Greater(t, maxLedgerBytes, len(cold.Data), "the folded epoch was larger than the tail")
		require.Len(t, verifications, 2)
	}
	return report
}
