//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// The agent-facing work queue MCP server (`gh aw work-queue mcp-server`): a bounded
// read view of the immutable activation snapshot and staging of control and
// finish intents, by role.

var mcpLog = logger.New("workqueue:mcp")

const (
	maxMCPRead = 128
	// mcpStartupFailure is printed when the activation snapshot cannot be loaded.
	mcpStartupFailure = "Error starting work queue MCP server: current activation snapshot is unavailable or invalid"
)

// activationSnapshot is a loaded activation snapshot with its replayed projection.
type activationSnapshot struct {
	envelope   snapshotEnvelope
	projection protocol.Projection
}

// loadActivationSnapshot reads and replays the activation snapshot at path
// (GH_AW_WORK_QUEUE_SNAPSHOT, else the default path, when empty).
func loadActivationSnapshot(env map[string]string, path string) (activationSnapshot, error) {
	path = cmp.Or(path, snapshotPath(env))
	info, err := os.Stat(path)
	if err != nil {
		return activationSnapshot{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSnapshotParseBytes {
		return activationSnapshot{}, protocol.PlainError("work queue snapshot exceeds its bounded input limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return activationSnapshot{}, err
	}
	envelope, err := parseSnapshotEnvelope(data)
	if err != nil {
		return activationSnapshot{}, err
	}
	if declared, ok := env["GH_AW_WORK_QUEUE_ROLE"]; ok && declared != envelope.Role {
		return activationSnapshot{}, protocol.PlainError("work_queue_runtime_role_conflict")
	}
	projection := protocol.NewProjection()
	if envelope.TransactionLog != "" {
		if projection, err = protocol.ReplayLedger([]byte(envelope.TransactionLog)); err != nil {
			return activationSnapshot{}, err
		}
	}
	mcpLog.Printf("snapshot.load.complete bytes=%d works=%d worker=%t", info.Size(), len(projection.Works), envelope.Worker != nil)
	return activationSnapshot{envelope: envelope, projection: projection}, nil
}

// workQueueTool is one MCP tool: its schema JSON and handler over decoded arguments.
type workQueueTool struct {
	name        string
	description string
	schema      string
	handler     func(args object) (any, error)
}

// workQueueToolOptions are the intent files and intent identity source of the tools.
type workQueueToolOptions struct {
	env              map[string]string
	intentPath       string
	finishIntentPath string
	newIntentID      func() string
}

const mcpSortSchema = `{"type":"array","minItems":1,"maxItems":4,"description":"Presentation only; sorting never changes the scheduler's priority-then-FIFO order.","items":{"type":"object","properties":{"key":{"enum":["id","position","priority"]},"direction":{"enum":["asc","desc"]}},"required":["key","direction"],"additionalProperties":false}}`

func validateReadSort(value any, present bool) ([]object, error) {
	if !present {
		return nil, nil
	}
	terms, ok := value.([]any)
	if !ok || len(terms) < 1 || len(terms) > 4 {
		return nil, protocol.PlainError("sort must contain one to four presentation operators")
	}
	sorted := make([]object, len(terms))
	for index, term := range terms {
		record, err := protocol.Closed(term, []string{"key", "direction"}, nil, "sort operator", "ledger_invalid")
		if err != nil {
			return nil, err
		}
		if !slices.Contains([]string{"id", "position", "priority"}, fmt.Sprint(record["key"])) || !slices.Contains([]string{"asc", "desc"}, fmt.Sprint(record["direction"])) {
			return nil, protocol.PlainError("sort must use supported presentation keys and directions")
		}
		if _, ok := record["key"].(string); !ok {
			return nil, protocol.PlainError("sort must use supported presentation keys and directions")
		}
		if _, ok := record["direction"].(string); !ok {
			return nil, protocol.PlainError("sort must use supported presentation keys and directions")
		}
		sorted[index] = record
	}
	return sorted, nil
}

func compareReadKey(left, right *protocol.WorkState, key string) int {
	switch key {
	case "id":
		return strings.Compare(left.WorkID, right.WorkID)
	case "priority":
		return left.Priority - right.Priority
	}
	return (left.Position.Commit*1024 + left.Position.Operation) - (right.Position.Commit*1024 + right.Position.Operation)
}

// assignmentView is the worker's assignment as the read tool shows it;
// continuation and steering text is sanitized again before reaching the agent.
func assignmentView(worker object) object {
	if worker == nil {
		return nil
	}
	members, _ := worker["claims"].([]any)
	claims := make([]any, 0, len(members))
	for _, value := range members {
		member, _ := value.(object)
		claim := object{"claim_handle": member["handle"], "claim_id": member["claim_id"], "work_id": member["work_id"], "work": member["work"], "result_refs": member["result_refs"]}
		if continuation, ok := member["continuation"].(object); ok {
			copied := object{}
			maps.Copy(copied, continuation)
			copied["message"] = sanitizeContinuationMessage(fmt.Sprint(continuation["message"]))
			claim["continuation"] = copied
		}
		if steering, ok := member["steering"].([]any); ok {
			lines := make([]any, len(steering))
			for index, entry := range steering {
				record, _ := entry.(object)
				lines[index] = "steer: " + sanitizeContinuationMessage(fmt.Sprint(record["message"]))
			}
			claim["steering"] = lines
		}
		claims = append(claims, claim)
	}
	return object{"dispatch_id": worker["dispatch_id"], "claims": claims}
}

// readWorkQueueState is the bounded read-only view of one pool; a worker's pool
// defaults to its assigned Work's.
func readWorkQueueState(snapshot activationSnapshot, args object) (any, error) {
	if _, err := protocol.Closed(args, nil, []string{"work", "pool", "limit", "offset", "sort"}, "work_queue_read", "ledger_invalid"); err != nil {
		return nil, err
	}
	workID, hasWork := args["work"]
	if hasWork {
		if _, err := protocol.Identity(workID, "Work ID"); err != nil {
			return nil, err
		}
	}
	limitValue := args["limit"]
	if limitValue == nil {
		limitValue = json.Number("32")
	}
	offsetValue := args["offset"]
	if offsetValue == nil {
		offsetValue = json.Number("0")
	}
	limit, err := protocol.Integer(limitValue, 1, maxMCPRead, "read limit")
	if err != nil {
		return nil, err
	}
	offset, err := protocol.Integer(offsetValue, 0, 1000000, "read offset")
	if err != nil {
		return nil, err
	}
	sortTerms, err := validateReadSort(args["sort"], protocol.Has(args, "sort"))
	if err != nil {
		return nil, err
	}
	state := snapshot.projection
	assignment := assignmentView(snapshot.envelope.Worker)
	pool := args["pool"]
	if pool == nil {
		pool = "default"
		if assignment != nil {
			first := assignmentMember(assignment)
			if work := state.Works[fmt.Sprint(first["work_id"])]; work != nil {
				pool = work.Pool
			}
		}
	}
	poolName, err := protocol.Identity(pool, "pool")
	if err != nil {
		return nil, err
	}
	visible := func(work *protocol.WorkState) bool {
		return !snapshot.envelope.hasVisible || slices.Contains(snapshot.envelope.VisibleWorkIDs, work.WorkID)
	}
	works := []*protocol.WorkState{}
	for _, work := range state.Works {
		if work.Pool == poolName && visible(work) && (!hasWork || workID == work.WorkID) {
			works = append(works, work)
		}
	}
	slices.SortFunc(works, func(left, right *protocol.WorkState) int {
		for _, term := range sortTerms {
			key, _ := term["key"].(string)
			difference := compareReadKey(left, right, key)
			if difference != 0 {
				if term["direction"] == "asc" {
					return difference
				}
				return -difference
			}
		}
		return protocol.FIFOCompare(left.Position, right.Position)
	})
	var next any
	for _, work := range state.EligibleWork(poolName) {
		if visible(work) {
			next = work.WorkID
			break
		}
	}
	counts := map[string]int{}
	selected := map[string]bool{}
	for _, work := range works {
		counts[work.State]++
		selected[work.WorkID] = true
	}
	claimCounts := map[string]int{}
	for _, claim := range state.Claims {
		if selected[claim.WorkID] {
			claimCounts[claim.State]++
		}
	}
	total, unbound := 0, 0
	for _, dispatch := range state.Dispatches {
		if dispatch.Pool == poolName && dispatch.State != "closed" {
			total++
			if dispatch.State != "bound" {
				unbound++
			}
		}
	}
	var sha any
	if snapshot.envelope.SHA != nil {
		sha = *snapshot.envelope.SHA
	}
	view := object{
		"view":            "activation_snapshot",
		"snapshot_sha":    sha,
		"queue_tip":       state.Tip,
		"pool":            poolName,
		"prediction":      object{"work_id": next, "authoritative": false},
		"counts":          counts,
		"claim_counts":    claimCounts,
		"open_dispatches": object{"total": total, "unbound": unbound},
		"total":           len(works),
		"offset":          offset,
	}
	if assignment != nil {
		view["assignment"] = assignment
	}
	if hasWork {
		current := "absent"
		if len(works) > 0 {
			current = works[0].State
		}
		view["work"] = object{"id": workID, "state": current}
	}
	if offset+limit < int64(len(works)) {
		view["next_offset"] = offset + limit
	} else {
		view["next_offset"] = nil
	}
	page := []any{}
	for index := offset; index < min(int64(len(works)), offset+limit); index++ {
		work := works[index]
		entry := object{"id": work.WorkID, "graph_id": work.GraphID, "node_key": work.NodeKey, "state": work.State, "pool": work.Pool, "priority": work.Priority, "worker_profile": work.WorkerProfile, "attempts": work.Attempts, "position": work.Position}
		if work.ClaimID != "" {
			entry["claim_id"] = work.ClaimID
		} else {
			entry["claim_id"] = nil
		}
		if work.State == "available" {
			_, readiness := state.DependencyStatus(work)
			entry["readiness"] = readiness
		}
		if work.CancellationReason != "" {
			entry["cancellation_reason"] = work.CancellationReason
		}
		page = append(page, entry)
	}
	view["works"] = page
	return view, nil
}

// assignedHandle is the worker's own Claim handle; a supplied handle must equal it.
func assignedHandle(snapshot activationSnapshot, handle any, supplied bool) (string, bool, error) {
	if snapshot.envelope.Worker == nil {
		if supplied {
			return "", false, protocol.PlainError("work_queue_claim_scope_invalid")
		}
		return "", false, nil
	}
	member := assignmentMember(snapshot.envelope.Worker)
	assigned, _ := member["handle"].(string)
	if supplied && handle != assigned {
		return "", false, protocol.PlainError("work_queue_claim_scope_invalid")
	}
	return assigned, true, nil
}

func stageControlIntent(options workQueueToolOptions, kind string, parameters any, claimHandle string, hasHandle bool) (any, error) {
	intentID := options.newIntentID()
	intent := object{"version": json.Number("6"), "intent_id": intentID, "kind": kind, "parameters": parameters}
	if hasHandle {
		intent["claim_handle"] = claimHandle
	}
	path := cmp.Or(options.intentPath, controlIntentPath(options.env))
	if err := stageIntent(path, intent); err != nil {
		return nil, err
	}
	mcpLog.Printf("tool.intent.staged submit=%t", kind == "submit")
	result := object{"intent_id": intentID, "status": "staged"}
	if hasHandle {
		result["claim_handle"] = claimHandle
	}
	return result, nil
}

// stagedNodeSchema is the input schema of one work_queue_submit node: the
// payload plus the optional fields validateStagedNode accepts.
var stagedNodeSchema = `{"type":"object","required":["payload"],"additionalProperties":false,"properties":{` +
	`"payload":{"type":"object"},` +
	`"graph_id":` + mcpIdentitySchema + `,"node_key":` + mcpIdentitySchema + `,"work_id":` + mcpIdentitySchema + `,` +
	`"pool":` + mcpIdentitySchema + `,"priority":{"type":"integer","minimum":1,"maximum":5},"worker_profile":` + mcpIdentitySchema + `,` +
	`"depends_on":{"type":"array","maxItems":` + strconv.Itoa(protocol.Predecessors) + `,"items":{"type":"object"}},` +
	`"blocked_by":{"type":"array","maxItems":` + strconv.Itoa(protocol.Predecessors) + `,"items":` + mcpIdentitySchema + `},` +
	`"subject":{"type":"object"},"tracker":{"type":"object"},"replacement_of":{"type":"object"}}}`

const mcpIdentitySchema = `{"type":"string","minLength":1,"maxLength":256}`

// workQueueTools returns the tools of the snapshot's role: observers read;
// dispatchers submit, dispatch or idle; workers finish Claims and optionally submit children.
func workQueueTools(snapshot activationSnapshot, options workQueueToolOptions) []workQueueTool {
	read := workQueueTool{
		name:        "work_queue_read",
		description: "Read a bounded immutable activation snapshot of one pool. The prediction is the next eligible Work by priority then FIFO, where an available blocker takes its blocked Work's turn; it may be stale and is never a grant. A Claim's `steering` lists maintainer instructions recorded on its Issue; follow them within the Claim's task and effect scope.",
		schema:      `{"type":"object","properties":{"work":{"type":"string","minLength":1,"maxLength":256},"pool":{"type":"string","minLength":1,"maxLength":256},"limit":{"type":"integer","minimum":1,"maximum":128},"offset":{"type":"integer","minimum":0,"maximum":1000000},"sort":` + mcpSortSchema + `},"additionalProperties":false}`,
		handler:     func(args object) (any, error) { return readWorkQueueState(snapshot, args) },
	}
	submit := workQueueTool{
		name:        "work_queue_submit",
		description: "Stage a bounded graph of immutable Work payloads. Omitted graph/node IDs default to the canonical payload hash and root; use explicit IDs for distinct nodes. Workers' children default to their own Work's graph, pool and priority. Trusted ingestion resolves dependencies and pool limits; staging grants no authority. `blocked_by` lists Work IDs a node waits for; a node that omits `graph_id` joins the graph and pool of its first listed blocker already in the queue.",
		schema:      `{"type":"object","properties":{"nodes":{"type":"array","minItems":1,"maxItems":256,"items":` + stagedNodeSchema + `},"claim_handle":{"type":"string","minLength":1,"maxLength":256}},"required":["nodes"],"additionalProperties":false}`,
		handler: func(args object) (any, error) {
			if snapshot.envelope.Role == "worker" && !workerSubmitAllowed(options.env) {
				return nil, protocol.PlainError("work_queue_worker_submit_disabled")
			}
			if _, err := protocol.Closed(args, []string{"nodes"}, []string{"claim_handle"}, "work_queue_submit", "ledger_invalid"); err != nil {
				return nil, err
			}
			nodes, ok := args["nodes"].([]any)
			if !ok || len(nodes) < 1 || len(nodes) > 256 {
				return nil, protocol.PlainError("submission must contain 1 to 256 nodes")
			}
			for _, node := range nodes {
				if _, err := validateStagedNode(node); err != nil {
					return nil, err
				}
			}
			handle, hasHandle, err := assignedHandle(snapshot, args["claim_handle"], protocol.Has(args, "claim_handle"))
			if err != nil {
				return nil, err
			}
			return stageControlIntent(options, "submit", object{"nodes": nodes}, handle, hasHandle)
		},
	}
	dispatch := workQueueTool{
		name:        "work_queue_dispatch_next",
		description: "Stage a bounded request for the trusted scheduler to claim the pool's next eligible Work (priority, then FIFO; available blockers first) and launch workers. Accepts no Work selector; returns the staged intent identity, not Claims.",
		schema:      `{"type":"object","properties":{"pool":{"type":"string","minLength":1,"maxLength":256},"max_claims":{"type":"integer","minimum":1,"maximum":256},"max_dispatches":{"type":"integer","minimum":1,"maximum":256}},"required":["pool","max_claims","max_dispatches"],"additionalProperties":false}`,
		handler: func(args object) (any, error) {
			parameters, err := normalizeDispatchParameters(args)
			if err != nil {
				return nil, err
			}
			return stageControlIntent(options, "dispatch_next", object{"pool": parameters.Pool, "max_claims": json.Number(strconv.Itoa(parameters.MaxClaims)), "max_dispatches": json.Number(strconv.Itoa(parameters.MaxDispatches))}, "", false)
		},
	}
	idle := workQueueTool{
		name:        "work_queue_idle",
		description: "End an idle or terminal dispatcher tick without submitting or dispatching Work. Call once, only when no other queue controls were staged.",
		schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		handler: func(args object) (any, error) {
			if _, err := protocol.Closed(args, nil, nil, "work_queue_idle", "ledger_invalid"); err != nil {
				return nil, err
			}
			return stageControlIntent(options, "idle", object{}, "", false)
		},
	}
	finish := workQueueTool{
		name:        "work_queue_claim_finish",
		description: "Stage the outcome of the assigned Claim: completed (default) authorizes its safe-output effects; failed returns the Work to the queue. A missing outcome counts as failed. claim_handle may be omitted; if supplied it must be the assigned handle. Staging is not completion.",
		schema:      `{"type":"object","properties":{"claim_handle":{"type":"string","minLength":1,"maxLength":256},"outcome":{"enum":["completed","failed"]}},"additionalProperties":false}`,
		handler: func(args object) (any, error) {
			if _, err := protocol.Closed(args, nil, []string{"claim_handle", "outcome"}, "work_queue_claim_finish", "ledger_invalid"); err != nil {
				return nil, err
			}
			if snapshot.envelope.Worker == nil {
				return nil, protocol.PlainError("work_queue_assignment_required")
			}
			handle, _, err := assignedHandle(snapshot, args["claim_handle"], protocol.Has(args, "claim_handle"))
			if err != nil {
				return nil, err
			}
			outcome := any("completed")
			if value, ok := args["outcome"]; ok && value != nil {
				outcome = value
			}
			text, ok := outcome.(string)
			if !ok {
				return nil, protocol.PlainError("outcome must be completed or failed")
			}
			path := cmp.Or(options.finishIntentPath, finishIntentPath(options.env))
			if _, err := stageFinishIntent(path, handle, text); err != nil {
				return nil, err
			}
			return object{"claim_handle": handle, "outcome": text, "status": "staged"}, nil
		},
	}
	tools := []workQueueTool{read}
	switch snapshot.envelope.Role {
	case "dispatcher":
		tools = append(tools, submit, dispatch, idle)
	case "worker":
		if workerSubmitAllowed(options.env) {
			tools = append(tools, submit)
		}
		tools = append(tools, finish)
	}
	return tools
}

// mcpServerLog appends diagnostics to GH_AW_MCP_LOG_DIR/server.log as mcp_server_core.cjs does.
type mcpServerLog struct {
	path        string
	initialized bool
}

func (l *mcpServerLog) write(message string) {
	if l.path == "" {
		return
	}
	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if !l.initialized {
		if err := os.MkdirAll(filepath.Dir(l.path), constants.DirPermPublic); err != nil {
			return
		}
		if err := os.WriteFile(l.path, []byte("# work-queue MCP Server Log\n# Started: "+timestamp+"\n# Version: 6.0.0\n\n"), constants.FilePermPublic); err != nil {
			return
		}
		l.initialized = true
	}
	file, err := os.OpenFile(l.path, os.O_APPEND|os.O_WRONLY, constants.FilePermPublic)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "[%s] [work-queue] %s\n", timestamp, message)
}

// newWorkQueueMCPServer registers the role's tools on an MCP server.
func newWorkQueueMCPServer(snapshot activationSnapshot, options workQueueToolOptions, serverLog *mcpServerLog) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "work-queue", Version: "6.0.0"}, nil)
	for _, tool := range workQueueTools(snapshot, options) {
		mcp.AddTool(server, &mcp.Tool{Name: tool.name, Description: tool.description, InputSchema: json.RawMessage(tool.schema)},
			func(_ context.Context, _ *mcp.CallToolRequest, input json.RawMessage) (*mcp.CallToolResult, any, error) {
				serverLog.write("Calling tool " + tool.name)
				args := object{}
				if len(input) > 0 && string(input) != "null" {
					value, err := protocol.DecodeStrict(input)
					if err != nil {
						return nil, nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: err.Error()}
					}
					// The SDK has already rejected arguments that are not a JSON object.
					args, _ = value.(object)
				}
				result, err := tool.handler(args)
				if err != nil {
					serverLog.write(tool.name + " failed: " + err.Error())
					return nil, nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: err.Error()}
				}
				text, err := protocol.MarshalJSON(result)
				if err != nil {
					return nil, nil, err
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil, nil
			})
	}
	return server
}

// nopWriteCloser is a WriteCloser whose Close leaves the writer open.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// mcpServerCommand is `work-queue mcp-server`.
func mcpServerCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp-server",
		Short: "Serve the agent-facing work queue MCP tools over stdio (GitHub Actions only)",
		Args:  cobra.NoArgs, SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime := newRuntime(cmd.ErrOrStderr(), cmd.ErrOrStderr())
			snapshot, err := loadActivationSnapshot(runtime.Env, "")
			if err != nil {
				logFailure(mcpLog, "server.start.failed", err)
				fmt.Fprintln(cmd.ErrOrStderr(), mcpStartupFailure)
				return &ExitError{Code: 1}
			}
			serverLog := &mcpServerLog{}
			if directory := runtime.Getenv("GH_AW_MCP_LOG_DIR"); directory != "" {
				serverLog.path = filepath.Join(directory, "server.log")
			}
			options := workQueueToolOptions{env: runtime.Env, newIntentID: func() string { return "intent:" + runtime.NewUUID() }}
			server := newWorkQueueMCPServer(snapshot, options, serverLog)
			err = server.Run(cmd.Context(), &mcp.IOTransport{Reader: io.NopCloser(cmd.InOrStdin()), Writer: nopWriteCloser{cmd.OutOrStdout()}})
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
}
