package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/nodejs"
)

var runtimeLog = logger.New("workqueue:runtime")

var resourceHostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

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

type runtimeConstantsRequest struct{}

type runtimeReadRequest struct {
	runtimeBranch
}

type runtimeReplayRequest struct {
	LogPath string `json:"log_path"`
}

type runtimeRenderRequest struct {
	runtimeBranch
	Pool string `json:"pool"`
}

type runtimeRenderLogRequest struct {
	LogPath string `json:"log_path"`
	Pool    string `json:"pool"`
}

type runtimeSnapshotRequest struct {
	Path              string `json:"path"`
	FinishIntentsPath string `json:"finish_intents_path,omitempty"`
	Pool              string `json:"pool,omitempty"`
	MaxClaims         int    `json:"max_claims,omitempty"`
	MaxDispatches     int    `json:"max_dispatches,omitempty"`
	Concurrency       int    `json:"concurrency,omitempty"`
}

type runtimeSubmitWorkRequest struct {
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
	runtimeBranch
	Actor     Actor  `json:"actor"`
	WorksPath string `json:"works_path"`
}

type runtimeCancelWorkRequest struct {
	runtimeBranch
	Actor         Actor    `json:"actor"`
	WorkIDs       []string `json:"work_ids"`
	Reason        string   `json:"reason"`
	AvailableOnly bool     `json:"available_only"`
}

type runtimeReleaseRequest struct {
	runtimeBranch
	Actor           Actor          `json:"actor"`
	DispatchID      string         `json:"dispatch_id"`
	Reason          string         `json:"reason"`
	MaxAttempts     int            `json:"max_attempts"`
	PoolMaxAttempts map[string]int `json:"pool_max_attempts"`
}

type runtimeCheckpointRequest struct {
	runtimeBranch
	Actor        Actor `json:"actor"`
	MinimumLines int   `json:"minimum_lines"`
}

type runtimeConstants struct {
	Version                 int      `json:"version"`
	DefaultBranch           string   `json:"default_branch"`
	FileName                string   `json:"file_name"`
	OperationsPerCommit     int      `json:"operations_per_commit"`
	LedgerBytes             int      `json:"ledger_bytes"`
	WorkCancellationReasons []string `json:"work_cancellation_reasons"`
	ReleaseReasons          []string `json:"release_reasons"`
}

type runtimeMarkdown struct {
	Markdown string `json:"markdown"`
}

type runtimeProjection struct {
	Projection json.RawMessage `json:"projection"`
	Stats      Stats           `json:"stats"`
	View       ProjectionView  `json:"view"`
}

func (r runtimeProjection) state() (Projection, error) {
	var state Projection
	if err := json.Unmarshal(r.Projection, &state); err != nil {
		return Projection{}, fmt.Errorf("failed to decode work queue projection: %w", err)
	}
	state.Stats = r.Stats
	state.View = r.View
	state.Canonical = r.Projection
	return state, nil
}

type runtimeState struct {
	Head *string `json:"head"`
	runtimeProjection
}

type runtimeSnapshotReply struct {
	Envelope json.RawMessage `json:"envelope"`
	runtimeProjection
	FinishIntents json.RawMessage `json:"finish_intents"`
	Prediction    *Prediction     `json:"prediction,omitempty"`
}

type publicationReply struct {
	Committed  bool   `json:"committed"`
	Recovered  bool   `json:"recovered"`
	Head       string `json:"head"`
	RequestID  string `json:"request_id"`
	CommitID   string `json:"commit_id"`
	Operations int    `json:"operations"`
}

func (r publicationReply) publication() Publication {
	return Publication{
		Committed:  r.Committed,
		Recovered:  r.Recovered,
		Head:       r.Head,
		RequestID:  r.RequestID,
		CommitID:   r.CommitID,
		Operations: r.Operations,
	}
}

var (
	bridge = setup.JavaScript.Module("work_queue_cli.cjs")

	callConstants   = nodejs.Bind[runtimeConstantsRequest, runtimeConstants](bridge, "constants")
	callRead        = nodejs.Bind[runtimeReadRequest, runtimeState](bridge, "read")
	callReplay      = nodejs.Bind[runtimeReplayRequest, runtimeState](bridge, "replay")
	callRender      = nodejs.Bind[runtimeRenderRequest, runtimeMarkdown](bridge, "render")
	callRenderLog   = nodejs.Bind[runtimeRenderLogRequest, runtimeMarkdown](bridge, "renderLog")
	callSnapshot    = nodejs.Bind[runtimeSnapshotRequest, runtimeSnapshotReply](bridge, "snapshot")
	callSubmitWork  = nodejs.Bind[runtimeSubmitWorkRequest, Publication](bridge, "submitWork")
	callSubmitGraph = nodejs.Bind[runtimeSubmitGraphRequest, Publication](bridge, "submitGraph")
	callCancelWork  = nodejs.Bind[runtimeCancelWorkRequest, publicationReply](bridge, "cancelWork")
	callRelease     = nodejs.Bind[runtimeReleaseRequest, publicationReply](bridge, "release")
	callCheckpoint  = nodejs.Bind[runtimeCheckpointRequest, CheckpointResult](bridge, "checkpoint")
)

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
	reply, err := runRuntime(ctx, host, callRead, runtimeReadRequest{runtimeBranch: branch})
	if err != nil {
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
	reply, err := runRuntime(ctx, host, callRender, runtimeRenderRequest{runtimeBranch: branch, Pool: pool})
	if err != nil {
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

	req := runtimeSubmitWorkRequest{
		runtimeBranch: branch,
		Actor:         actor,
		PayloadPath:   payloadPath,
		GraphID:       work.GraphID,
		NodeKey:       work.NodeKey,
		Pool:          work.Pool,
		Priority:      work.Priority,
		WorkerProfile: work.WorkerProfile,
	}
	return runRuntime(ctx, host, callSubmitWork, req)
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

	req := runtimeSubmitGraphRequest{
		runtimeBranch: branch,
		Actor:         actor,
		WorksPath:     worksPath,
	}
	return runRuntime(ctx, host, callSubmitGraph, req)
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
	req := runtimeCancelWorkRequest{
		runtimeBranch: branch,
		Actor:         actor,
		WorkIDs:       workIDs,
		Reason:        reason,
		AvailableOnly: availableOnly,
	}
	reply, err := runRuntime(ctx, host, callCancelWork, req)
	if err != nil {
		return Publication{}, err
	}
	return reply.publication(), nil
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
	req := runtimeReleaseRequest{
		runtimeBranch:   branch,
		Actor:           actor,
		DispatchID:      dispatchID,
		Reason:          reason,
		MaxAttempts:     attempts.Default,
		PoolMaxAttempts: pools,
	}
	reply, err := runRuntime(ctx, host, callRelease, req)
	if err != nil {
		return Publication{}, err
	}
	return reply.publication(), nil
}

// Checkpoint compacts the queue branch ledger into a single Checkpoint commit.
func (b Branch) Checkpoint(ctx context.Context, actor Actor, minimumLines int) (CheckpointResult, error) {
	host, branch, err := b.resolveCredentials()
	if err != nil {
		return CheckpointResult{}, err
	}
	req := runtimeCheckpointRequest{
		runtimeBranch: branch,
		Actor:         actor,
		MinimumLines:  minimumLines,
	}
	return runRuntime(ctx, host, callCheckpoint, req)
}

// ReplayLog replays a local work-queue.jsonl ledger.
func ReplayLog(ctx context.Context, data []byte) (Projection, error) {
	logPath, cleanup, err := stageRuntimeInput(data)
	if err != nil {
		return Projection{}, err
	}
	defer cleanup()

	reply, err := runRuntime(ctx, "", callReplay, runtimeReplayRequest{LogPath: logPath})
	if err != nil {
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

	reply, err := runRuntime(ctx, "", callRenderLog, runtimeRenderLogRequest{LogPath: logPath, Pool: pool})
	if err != nil {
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
		Path:              snapPath,
		FinishIntentsPath: finishIntentsPath,
	}
	if prediction != nil {
		req.Pool = prediction.Pool
		req.MaxClaims = prediction.MaxClaims
		req.MaxDispatches = prediction.MaxDispatches
		req.Concurrency = prediction.Concurrency
	}

	reply, err := runRuntime(ctx, "", callSnapshot, req)
	if err != nil {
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

func runRuntime[Req, Res any](ctx context.Context, host string, fn nodejs.Func[Req, Res], request Req) (Res, error) {
	var zero Res
	workDir, err := os.MkdirTemp("", "gh-aw-workqueue-work-")
	if err != nil {
		return zero, fmt.Errorf("failed to create work queue scratch directory: %w", err)
	}
	defer os.RemoveAll(workDir)

	var buffer bytes.Buffer
	res, err := nodejs.Call(ctx, nodejs.Default(), fn.Env(runtimeEnv(workDir, host)).Output(&buffer), request)
	if text := strings.TrimSpace(buffer.String()); text != "" {
		runtimeLog.Printf("work queue runtime output: %s", text)
	}
	if err != nil {
		var jsErr *nodejs.Error
		if errors.As(err, &jsErr) {
			message := jsErr.Error()
			if jsErr.Code != "" {
				return zero, &ProtocolError{
					Code:    jsErr.Code,
					Message: strings.TrimPrefix(message, jsErr.Code+": "),
				}
			}
			return zero, errors.New(message)
		}
		return zero, err
	}
	return res, nil
}
