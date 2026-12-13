package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var runtimeLog = logger.New("workqueue:runtime")

var resourceHostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ErrRuntimeUnavailable indicates that the Node.js work queue runtime could not be executed.
var ErrRuntimeUnavailable = errors.New("work queue runtime unavailable: Node.js is required (install Node.js and ensure node is on PATH)")

// Branch is the Git-backed queue ledger of one repository branch.
type Branch struct {
	Remote string
	Name   string
	Host   string
}

// Snapshot is one read of the queue branch.
type Snapshot struct {
	Head  string
	State Projection
}

// Publication is the outcome of one request publication.
type Publication struct {
	Committed  bool     `json:"committed"`
	Recovered  bool     `json:"recovered"`
	Head       string   `json:"head"`
	RequestID  string   `json:"request_id"`
	CommitID   string   `json:"commit_id"`
	Operations int      `json:"operations"`
	WorkIDs    []string `json:"work_ids"`
}

// CheckpointResult is the outcome of a checkpoint compaction.
type CheckpointResult struct {
	Checkpointed bool   `json:"checkpointed"`
	Head         string `json:"head"`
	Lines        int    `json:"lines"`
	Tip          string `json:"tip"`
}

// Prediction is the predicted dispatch_next selection for a snapshot replay.
type Prediction struct {
	Reason     string   `json:"reason"`
	WorkIDs    []string `json:"work_ids"`
	Dispatches []string `json:"dispatches"`
}

// MaxAttempts configures default and per-pool retry limits for Release.
type MaxAttempts struct {
	Default int
	Pools   map[string]int
}

// NewWorkRequest describes one Work node to construct and submit.
type NewWorkRequest struct {
	Payload       []byte
	GraphID       *string
	NodeKey       string
	Pool          string
	WorkerProfile string
	Priority      int
}

// PredictionRequest specifies budgets for snapshot dispatch prediction.
type PredictionRequest struct {
	Pool          string
	MaxClaims     int
	MaxDispatches int
	Concurrency   int
}

// SnapshotReplay is the validated result of replaying an activation snapshot.
type SnapshotReplay struct {
	Envelope      json.RawMessage
	State         Projection
	FinishIntents json.RawMessage
	Prediction    *Prediction
}

// runtimeBranch addresses one queue branch with the credential its Git transport uses.
type runtimeBranch struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Token      string `json:"token"`
}

type runtimeConstantsRequest struct {
	Op string `json:"op"`
}

type runtimeReadRequest struct {
	Op string `json:"op"`
	runtimeBranch
}

type runtimeReplayRequest struct {
	Op      string `json:"op"`
	LogPath string `json:"log_path"`
}

type runtimeRenderRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Pool string `json:"pool"`
}

type runtimeRenderLogRequest struct {
	Op      string `json:"op"`
	LogPath string `json:"log_path"`
	Pool    string `json:"pool"`
}

type runtimeSnapshotRequest struct {
	Op                string `json:"op"`
	Path              string `json:"path"`
	FinishIntentsPath string `json:"finish_intents_path,omitempty"`
	Pool              string `json:"pool,omitempty"`
	MaxClaims         int    `json:"max_claims,omitempty"`
	MaxDispatches     int    `json:"max_dispatches,omitempty"`
	Concurrency       int    `json:"concurrency,omitempty"`
}

type runtimeSubmitWorkRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Actor         Actor   `json:"actor"`
	PayloadPath   string  `json:"payload_path"`
	GraphID       *string `json:"graph_id,omitempty"`
	NodeKey       string  `json:"node_key"`
	Pool          string  `json:"pool"`
	Priority      int     `json:"priority"`
	WorkerProfile string  `json:"worker_profile"`
}

type runtimeSubmitGraphRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Actor     Actor  `json:"actor"`
	WorksPath string `json:"works_path"`
}

type runtimeCancelWorkRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Actor         Actor    `json:"actor"`
	WorkIDs       []string `json:"work_ids"`
	Reason        string   `json:"reason"`
	AvailableOnly bool     `json:"available_only"`
}

type runtimeReleaseRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Actor           Actor          `json:"actor"`
	DispatchID      string         `json:"dispatch_id"`
	Reason          string         `json:"reason"`
	MaxAttempts     int            `json:"max_attempts"`
	PoolMaxAttempts map[string]int `json:"pool_max_attempts"`
}

type runtimeCheckpointRequest struct {
	Op string `json:"op"`
	runtimeBranch
	Actor        Actor `json:"actor"`
	MinimumLines int   `json:"minimum_lines"`
}

type runtimeEnvelope struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// runtimeState is the state-bearing part of a reply.
type runtimeState struct {
	Head       *string         `json:"head"`
	Projection json.RawMessage `json:"projection"`
	Stats      Stats           `json:"stats"`
	View       ProjectionView  `json:"view"`
}

func (r runtimeState) state() (Projection, error) {
	var state Projection
	if err := json.Unmarshal(r.Projection, &state); err != nil {
		return Projection{}, fmt.Errorf("failed to decode work queue projection: %w", err)
	}
	state.Stats = r.Stats
	state.View = r.View
	state.Canonical = r.Projection
	return state, nil
}

func (b Branch) resolveCredentials() (string, runtimeBranch, error) {
	host := b.Host
	if host == "" {
		host, _ = auth.DefaultHost()
	}
	host = strings.ToLower(host)
	if !resourceHostPattern.MatchString(host) {
		return "", runtimeBranch{}, errors.New("invalid queue Git host")
	}
	token, _ := auth.TokenForHost(host)
	if token == "" {
		return "", runtimeBranch{}, errors.New("queue Git transport requires credentials for the selected GitHub host")
	}
	return host, runtimeBranch{Repository: b.Remote, Branch: b.Name, Token: token}, nil
}

// Read fetches and replays the queue branch ledger.
func (b Branch) Read(ctx context.Context) (Snapshot, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return Snapshot{}, err
	}
	var reply runtimeState
	if err := runRuntime(ctx, host, runtimeReadRequest{Op: "read", runtimeBranch: branch}, &reply); err != nil {
		return Snapshot{}, err
	}
	state, err := reply.state()
	if err != nil {
		return Snapshot{}, err
	}
	head := ""
	if reply.Head != nil {
		head = *reply.Head
	}
	return Snapshot{Head: head, State: state}, nil
}

// Render fetches the queue branch and renders one pool's Markdown kanban board.
func (b Branch) Render(ctx context.Context, pool string) (string, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return "", err
	}
	var reply struct {
		Markdown string `json:"markdown"`
	}
	if err := runRuntime(ctx, host, runtimeRenderRequest{Op: "render", runtimeBranch: branch, Pool: pool}, &reply); err != nil {
		return "", err
	}
	return reply.Markdown, nil
}

// SubmitWork constructs and publishes one Work operation.
func (b Branch) SubmitWork(ctx context.Context, actor Actor, work NewWorkRequest) (Publication, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return Publication{}, err
	}
	payloadPath, cleanup, err := stageRuntimeInput(work.Payload)
	if err != nil {
		return Publication{}, err
	}
	defer cleanup()

	var pub Publication
	req := runtimeSubmitWorkRequest{
		Op:            "submit_work",
		runtimeBranch: branch,
		Actor:         actor,
		PayloadPath:   payloadPath,
		GraphID:       work.GraphID,
		NodeKey:       work.NodeKey,
		Pool:          work.Pool,
		Priority:      work.Priority,
		WorkerProfile: work.WorkerProfile,
	}
	if err := runRuntime(ctx, host, req, &pub); err != nil {
		return Publication{}, err
	}
	return pub, nil
}

// SubmitGraph publishes a JSON array of complete Work operations.
func (b Branch) SubmitGraph(ctx context.Context, actor Actor, works []byte) (Publication, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return Publication{}, err
	}
	worksPath, cleanup, err := stageRuntimeInput(works)
	if err != nil {
		return Publication{}, err
	}
	defer cleanup()

	var pub Publication
	req := runtimeSubmitGraphRequest{
		Op:            "submit_graph",
		runtimeBranch: branch,
		Actor:         actor,
		WorksPath:     worksPath,
	}
	if err := runRuntime(ctx, host, req, &pub); err != nil {
		return Publication{}, err
	}
	return pub, nil
}

// CancelWork cancels the named Work items.
func (b Branch) CancelWork(ctx context.Context, actor Actor, workIDs []string, reason string, availableOnly bool) (Publication, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return Publication{}, err
	}
	if workIDs == nil {
		workIDs = []string{}
	}
	var pub Publication
	req := runtimeCancelWorkRequest{
		Op:            "cancel_work",
		runtimeBranch: branch,
		Actor:         actor,
		WorkIDs:       workIDs,
		Reason:        reason,
		AvailableOnly: availableOnly,
	}
	if err := runRuntime(ctx, host, req, &pub); err != nil {
		return Publication{}, err
	}
	return pub, nil
}

// Release releases a non-closed dispatch and applies pool attempt limits.
func (b Branch) Release(ctx context.Context, actor Actor, dispatchID, reason string, attempts MaxAttempts) (Publication, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return Publication{}, err
	}
	pools := attempts.Pools
	if pools == nil {
		pools = map[string]int{}
	}
	var pub Publication
	req := runtimeReleaseRequest{
		Op:              "release",
		runtimeBranch:   branch,
		Actor:           actor,
		DispatchID:      dispatchID,
		Reason:          reason,
		MaxAttempts:     attempts.Default,
		PoolMaxAttempts: pools,
	}
	if err := runRuntime(ctx, host, req, &pub); err != nil {
		return Publication{}, err
	}
	return pub, nil
}

// Checkpoint compacts the queue branch ledger into a single Checkpoint commit.
func (b Branch) Checkpoint(ctx context.Context, actor Actor, minimumLines int) (CheckpointResult, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return CheckpointResult{}, err
	}
	var res CheckpointResult
	req := runtimeCheckpointRequest{
		Op:            "checkpoint",
		runtimeBranch: branch,
		Actor:         actor,
		MinimumLines:  minimumLines,
	}
	if err := runRuntime(ctx, host, req, &res); err != nil {
		return CheckpointResult{}, err
	}
	return res, nil
}

// ReplayLog replays a local work-queue.jsonl ledger.
func ReplayLog(ctx context.Context, data []byte) (Projection, error) {
	logPath, cleanup, err := stageRuntimeInput(data)
	if err != nil {
		return Projection{}, err
	}
	defer cleanup()

	var reply runtimeState
	if err := runRuntime(ctx, "", runtimeReplayRequest{Op: "replay", LogPath: logPath}, &reply); err != nil {
		return Projection{}, err
	}
	return reply.state()
}

// RenderLog replays a local work-queue.jsonl ledger and renders one pool's Markdown kanban board.
func RenderLog(ctx context.Context, data []byte, pool string) (string, error) {
	logPath, cleanup, err := stageRuntimeInput(data)
	if err != nil {
		return "", err
	}
	defer cleanup()

	var reply struct {
		Markdown string `json:"markdown"`
	}
	if err := runRuntime(ctx, "", runtimeRenderLogRequest{Op: "render_log", LogPath: logPath, Pool: pool}, &reply); err != nil {
		return "", err
	}
	return reply.Markdown, nil
}

// ReplaySnapshot validates and replays an activation snapshot artifact.
func ReplaySnapshot(ctx context.Context, data []byte, finishIntentsPath string, prediction *PredictionRequest) (SnapshotReplay, error) {
	snapPath, cleanup, err := stageRuntimeInput(data)
	if err != nil {
		return SnapshotReplay{}, err
	}
	defer cleanup()

	if finishIntentsPath != "" {
		absFinishPath, err := filepath.Abs(finishIntentsPath)
		if err != nil {
			return SnapshotReplay{}, fmt.Errorf("failed to resolve finish intents path: %w", err)
		}
		finishIntentsPath = absFinishPath
	}

	req := runtimeSnapshotRequest{
		Op:                "snapshot",
		Path:              snapPath,
		FinishIntentsPath: finishIntentsPath,
	}
	if prediction != nil {
		req.Pool = prediction.Pool
		req.MaxClaims = prediction.MaxClaims
		req.MaxDispatches = prediction.MaxDispatches
		req.Concurrency = prediction.Concurrency
	}

	var reply struct {
		Envelope json.RawMessage `json:"envelope"`
		runtimeState
		FinishIntents json.RawMessage `json:"finish_intents"`
		Prediction    *Prediction     `json:"prediction"`
	}
	if err := runRuntime(ctx, "", req, &reply); err != nil {
		return SnapshotReplay{}, err
	}
	state, err := reply.state()
	if err != nil {
		return SnapshotReplay{}, err
	}
	return SnapshotReplay{
		Envelope:      reply.Envelope,
		State:         state,
		FinishIntents: reply.FinishIntents,
		Prediction:    reply.Prediction,
	}, nil
}

func stageRuntimeInput(data []byte) (string, func(), error) {
	dir, err := os.MkdirTemp("", "gh-aw-workqueue-input-")
	if err != nil {
		return "", func() {}, fmt.Errorf("failed to create work queue input directory: %w", err)
	}
	inputPath := filepath.Join(dir, "input")
	if err := os.WriteFile(inputPath, data, constants.FilePermSensitive); err != nil {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			runtimeLog.Printf("failed to clean up staged work queue input directory: %v", rmErr)
		}
		return "", func() {}, fmt.Errorf("failed to stage work queue input: %w", err)
	}
	return inputPath, func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			runtimeLog.Printf("failed to clean up staged work queue input directory: %v", rmErr)
		}
	}, nil
}

func runtimeEnv(tempDir, host string) []string {
	stripped := map[string]struct{}{
		"NODE_OPTIONS":            {},
		"NODE_PATH":               {},
		"GITHUB_API_URL":          {},
		"GITHUB_AW_OTEL_TRACE_ID": {},
		"TMPDIR":                  {},
		"TMP":                     {},
		"TEMP":                    {},
	}
	if host != "" {
		stripped["GITHUB_SERVER_URL"] = struct{}{}
	}
	raw := os.Environ()
	env := make([]string, 0, len(raw)+4)
	for _, entry := range raw {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, drop := stripped[key]; drop {
				continue
			}
		}
		env = append(env, entry)
	}
	env = append(env,
		"TMPDIR="+tempDir,
		"TMP="+tempDir,
		"TEMP="+tempDir,
	)
	if host != "" {
		env = append(env, "GITHUB_SERVER_URL=https://"+host)
	}
	return env
}

var stageRuntimeSources = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "gh-aw-workqueue-runtime-")
	if err != nil {
		return "", fmt.Errorf("failed to create work queue runtime directory: %w", err)
	}
	if err := os.CopyFS(dir, setup.SessionParserSources); err != nil {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			runtimeLog.Printf("failed to clean up staged work queue runtime directory: %v", rmErr)
		}
		return "", fmt.Errorf("failed to stage work queue runtime sources: %w", err)
	}
	return dir, nil
})

func runRuntime(ctx context.Context, host string, request, result any) error {
	node, err := exec.LookPath("node")
	if err != nil {
		return ErrRuntimeUnavailable
	}
	runtimeDir, err := stageRuntimeSources()
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "gh-aw-workqueue-work-")
	if err != nil {
		return fmt.Errorf("failed to create work queue scratch directory: %w", err)
	}
	defer os.RemoveAll(workDir)

	payload, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("failed to encode work queue runtime request: %w", err)
	}

	cmd := exec.CommandContext(ctx, node, filepath.Join(runtimeDir, "js", "work_queue_cli.cjs"))
	cmd.Dir = workDir
	cmd.WaitDelay = time.Second
	cmd.Env = runtimeEnv(workDir, host)
	cmd.Stdin = bytes.NewReader(payload)
	configureRuntimeProcess(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	if stderr.Len() > 0 {
		runtimeLog.Printf("work queue runtime stderr: %s", strings.TrimSpace(stderr.String()))
	}

	var envelope runtimeEnvelope
	decodeErr := json.Unmarshal(stdout.Bytes(), &envelope)
	if decodeErr == nil {
		if envelope.Error != nil {
			if envelope.Error.Code != "" {
				return &ProtocolError{Code: envelope.Error.Code, Message: envelope.Error.Message}
			}
			return errors.New(envelope.Error.Message)
		}
		if runErr == nil {
			if result != nil {
				if err := json.Unmarshal(envelope.Result, result); err != nil {
					return fmt.Errorf("failed to decode work queue runtime result: %w", err)
				}
			}
			return nil
		}
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runErr == nil {
		return fmt.Errorf("failed to decode work queue runtime output: %w", decodeErr)
	}
	return fmt.Errorf("work queue runtime failed (set DEBUG=workqueue:runtime for details): %w", runErr)
}
