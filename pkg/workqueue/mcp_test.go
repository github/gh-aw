//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mcpTestServer is a client session connected in memory to the work queue MCP
// server of one activation snapshot, with the files the server writes.
type mcpTestServer struct {
	session    *mcp.ClientSession
	intentPath string
	finishPath string
	logPath    string
}

// mcpTestConnect serves snapshot (an activation snapshot document) under env
// with intent, finish and log files in a temporary directory.
func mcpTestConnect(t *testing.T, snapshot string, env map[string]string) mcpTestServer {
	t.Helper()
	directory := t.TempDir()
	served := mcpTestServer{
		intentPath: filepath.Join(directory, "intents.jsonl"),
		finishPath: filepath.Join(directory, "finish.jsonl"),
		logPath:    filepath.Join(directory, "logs", "server.log"),
	}
	served.session = mcpTestSession(t, snapshot, workQueueToolOptions{env: env, intentPath: served.intentPath, finishIntentPath: served.finishPath}, served.logPath)
	return served
}

// mcpTestSession serves snapshot with options, whose intent IDs are intent:1,
// intent:2, …, and connects a client to it in memory.
func mcpTestSession(t *testing.T, snapshot string, options workQueueToolOptions, logPath string) *mcp.ClientSession {
	t.Helper()
	snapshotPath := filepath.Join(t.TempDir(), "snapshot.json")
	require.NoError(t, os.WriteFile(snapshotPath, []byte(snapshot), 0o644))
	if options.env == nil {
		options.env = map[string]string{}
	}
	loaded, err := loadActivationSnapshot(options.env, snapshotPath)
	require.NoError(t, err)
	next := 0
	options.newIntentID = func() string { next++; return "intent:" + strconv.Itoa(next) }
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	_, err = newWorkQueueMCPServer(loaded, options, &mcpServerLog{path: logPath}).Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, nil).Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// mcpTestFile is the content of path, or "" when the server never wrote it.
func mcpTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

// TestMcpIntentFileLocation stages into the file named by the environment, else
// under RUNNER_TEMP, when the server is given no explicit intent paths.
func TestMcpIntentFileLocation(t *testing.T) {
	t.Parallel()
	snapshots := lifecycleSnapshots(t)
	tests := []struct {
		name     string
		snapshot string
		tool     string
		args     any
		envKey   string
		envValue string // relative to the temporary directory
		file     string // relative to the temporary directory
		content  string
	}{
		{
			name: "GH_AW_WORK_QUEUE_INTENTS", snapshot: "dispatcher", tool: "work_queue_dispatch_next",
			args:   map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1},
			envKey: "GH_AW_WORK_QUEUE_INTENTS", envValue: "custom/intents.jsonl", file: "custom/intents.jsonl",
			content: `{"intent_id":"intent:1","kind":"dispatch_next","parameters":{"max_claims":1,"max_dispatches":1,"pool":"default"},"version":6}` + "\n",
		},
		{
			name: "intents under RUNNER_TEMP", snapshot: "dispatcher", tool: "work_queue_dispatch_next",
			args:   map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1},
			envKey: "RUNNER_TEMP", file: "gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl",
			content: `{"intent_id":"intent:1","kind":"dispatch_next","parameters":{"max_claims":1,"max_dispatches":1,"pool":"default"},"version":6}` + "\n",
		},
		{
			name: "GH_AW_WORK_QUEUE_FINISH_INTENT", snapshot: "worker", tool: "work_queue_claim_finish",
			envKey: "GH_AW_WORK_QUEUE_FINISH_INTENT", envValue: "custom/finish.jsonl", file: "custom/finish.jsonl",
			content: `{"claim_handle":"h1","outcome":"completed","version":6}` + "\n",
		},
		{
			name: "finish under RUNNER_TEMP", snapshot: "worker", tool: "work_queue_claim_finish",
			envKey: "RUNNER_TEMP", file: "gh-aw/safeoutputs/work-queue/work-queue.finish.jsonl",
			content: `{"claim_handle":"h1","outcome":"completed","version":6}` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			env := map[string]string{tt.envKey: filepath.Join(directory, tt.envValue)}
			session := mcpTestSession(t, snapshots[tt.snapshot], workQueueToolOptions{env: env}, "")
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
			require.NoError(t, err)
			require.False(t, result.IsError)
			assert.Equal(t, tt.content, mcpTestFile(t, filepath.Join(directory, tt.file)))
		})
	}
}

func TestMcpListToolsPerRole(t *testing.T) {
	t.Parallel()
	snapshots := lifecycleSnapshots(t)
	tests := []struct {
		name     string
		snapshot string
		env      map[string]string
		tools    []string
	}{
		{"observer", "observer", nil, []string{"work_queue_read"}},
		{"observer with visible works", "visible", nil, []string{"work_queue_read"}},
		{"dispatcher", "dispatcher", nil, []string{"work_queue_read", "work_queue_submit", "work_queue_dispatch_next", "work_queue_idle"}},
		{"worker", "worker", nil, []string{"work_queue_read", "work_queue_submit", "work_queue_claim_finish"}},
		{"worker submit enabled", "worker", map[string]string{"GH_AW_WORK_QUEUE_ALLOW_SUBMIT": "true"}, []string{"work_queue_read", "work_queue_submit", "work_queue_claim_finish"}},
		{"worker submit disabled", "worker", map[string]string{"GH_AW_WORK_QUEUE_ALLOW_SUBMIT": "false"}, []string{"work_queue_read", "work_queue_claim_finish"}},
		{"worker without assignment", "settled", nil, []string{"work_queue_read", "work_queue_submit", "work_queue_claim_finish"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			served := mcpTestConnect(t, snapshots[tt.snapshot], tt.env)
			result, err := served.session.ListTools(t.Context(), &mcp.ListToolsParams{})
			require.NoError(t, err)
			names := make([]string, 0, len(result.Tools))
			for _, tool := range result.Tools {
				names = append(names, tool.Name)
				assert.NotEmpty(t, tool.Description, "tool %s", tool.Name)
				schema, err := json.Marshal(tool.InputSchema)
				require.NoError(t, err)
				var decoded map[string]any
				require.NoError(t, json.Unmarshal(schema, &decoded))
				assert.Equal(t, "object", decoded["type"], "tool %s accepts an arguments object", tool.Name)
				assert.Equal(t, false, decoded["additionalProperties"], "tool %s rejects unknown arguments", tool.Name)
			}
			require.ElementsMatch(t, tt.tools, names)
		})
	}
}

func TestMcpCallToolStagesIntents(t *testing.T) {
	t.Parallel()
	snapshots := lifecycleSnapshots(t)
	tests := []struct {
		name     string
		snapshot string
		tool     string
		args     any
		result   string
		intents  string
		finish   string
	}{
		{
			name:     "dispatcher dispatch_next",
			snapshot: "dispatcher",
			tool:     "work_queue_dispatch_next",
			args:     map[string]any{"pool": "default", "max_claims": 2, "max_dispatches": 1},
			result:   `{"intent_id":"intent:1","status":"staged"}`,
			intents:  `{"intent_id":"intent:1","kind":"dispatch_next","parameters":{"max_claims":2,"max_dispatches":1,"pool":"default"},"version":6}` + "\n",
		},
		{
			name:     "dispatcher idle",
			snapshot: "dispatcher",
			tool:     "work_queue_idle",
			args:     map[string]any{},
			result:   `{"intent_id":"intent:1","status":"staged"}`,
			intents:  `{"intent_id":"intent:1","kind":"idle","parameters":{},"version":6}` + "\n",
		},
		{
			name:     "dispatcher submit",
			snapshot: "dispatcher",
			tool:     "work_queue_submit",
			args:     map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{"task": "child"}}}},
			result:   `{"intent_id":"intent:1","status":"staged"}`,
			intents:  `{"intent_id":"intent:1","kind":"submit","parameters":{"nodes":[{"payload":{"task":"child"}}]},"version":6}` + "\n",
		},
		{
			name:     "worker submit carries the assigned handle",
			snapshot: "worker",
			tool:     "work_queue_submit",
			args:     map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{"task": "child"}}}},
			result:   `{"claim_handle":"h1","intent_id":"intent:1","status":"staged"}`,
			intents:  `{"claim_handle":"h1","intent_id":"intent:1","kind":"submit","parameters":{"nodes":[{"payload":{"task":"child"}}]},"version":6}` + "\n",
		},
		{
			name:     "worker finish defaults to completed",
			snapshot: "worker",
			tool:     "work_queue_claim_finish",
			result:   `{"claim_handle":"h1","outcome":"completed","status":"staged"}`,
			finish:   `{"claim_handle":"h1","outcome":"completed","version":6}` + "\n",
		},
		{
			name:     "worker finish null arguments",
			snapshot: "worker",
			tool:     "work_queue_claim_finish",
			args:     json.RawMessage(`null`),
			result:   `{"claim_handle":"h1","outcome":"completed","status":"staged"}`,
			finish:   `{"claim_handle":"h1","outcome":"completed","version":6}` + "\n",
		},
		{
			name:     "worker finish failed",
			snapshot: "worker",
			tool:     "work_queue_claim_finish",
			args:     map[string]any{"claim_handle": "h1", "outcome": "failed"},
			result:   `{"claim_handle":"h1","outcome":"failed","status":"staged"}`,
			finish:   `{"claim_handle":"h1","outcome":"failed","version":6}` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			served := mcpTestConnect(t, snapshots[tt.snapshot], nil)
			result, err := served.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
			require.NoError(t, err)
			require.False(t, result.IsError)
			require.Len(t, result.Content, 1)
			text, ok := result.Content[0].(*mcp.TextContent)
			require.True(t, ok, "content is text, got %T", result.Content[0])
			assert.Equal(t, tt.result, text.Text)
			assert.Equal(t, tt.intents, mcpTestFile(t, served.intentPath))
			assert.Equal(t, tt.finish, mcpTestFile(t, served.finishPath))
			assert.Contains(t, mcpTestFile(t, served.logPath), "[work-queue] Calling tool "+tt.tool+"\n")
		})
	}
}

func TestMcpCallToolReadsSnapshot(t *testing.T) {
	t.Parallel()
	served := mcpTestConnect(t, lifecycleSnapshots(t)["observer"], nil)
	result, err := served.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "work_queue_read", Arguments: map[string]any{"limit": 1}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok, "content is text, got %T", result.Content[0])
	var view map[string]any
	require.NoError(t, json.Unmarshal([]byte(text.Text), &view))
	assert.Equal(t, "activation_snapshot", view["view"])
	assert.Len(t, view["works"], 1)
	assert.Empty(t, mcpTestFile(t, served.intentPath), "reading stages nothing")
}

func TestMcpCallToolErrors(t *testing.T) {
	t.Parallel()
	snapshots := lifecycleSnapshots(t)
	node := map[string]any{"payload": map[string]any{"task": "child"}}
	tests := []struct {
		name     string
		snapshot string
		env      map[string]string
		tool     string
		args     any
		// toolError prefixes the text of an IsError result (the SDK's argument
		// validation wording); rpcCode and rpcMessage are a JSON-RPC error instead.
		toolError  string
		rpcCode    int64
		rpcMessage string
	}{
		{
			name: "array arguments", snapshot: "observer", tool: "work_queue_read",
			args:      json.RawMessage(`[1]`),
			toolError: `validating "arguments": unmarshaling arguments`,
		},
		{
			name: "string arguments", snapshot: "dispatcher", tool: "work_queue_dispatch_next",
			args:      "pool",
			toolError: `validating "arguments": unmarshaling arguments`,
		},
		{
			name: "argument outside the schema", snapshot: "observer", tool: "work_queue_read",
			args:      map[string]any{"extra": 1},
			toolError: `validating "arguments": validating root: unexpected additional properties ["extra"]`,
		},
		{
			name: "non-integer payload number", snapshot: "dispatcher", tool: "work_queue_submit",
			args:    json.RawMessage(`{"nodes":[{"payload":{"ratio":1.5}}]}`),
			rpcCode: jsonrpc.CodeInternalError, rpcMessage: "noncanonical_number: use safe integer numbers or canonical decimal strings",
		},
		{
			name: "foreign claim handle", snapshot: "worker", tool: "work_queue_claim_finish",
			args:    map[string]any{"claim_handle": "other"},
			rpcCode: jsonrpc.CodeInternalError, rpcMessage: "work_queue_claim_scope_invalid",
		},
		{
			name: "finish without assignment", snapshot: "settled", tool: "work_queue_claim_finish",
			args:    map[string]any{},
			rpcCode: jsonrpc.CodeInternalError, rpcMessage: "work_queue_assignment_required",
		},
		{
			name: "staged node without a payload", snapshot: "dispatcher", tool: "work_queue_submit",
			args:      map[string]any{"nodes": []any{map[string]any{}}},
			toolError: `validating "arguments": validating root: validating /properties/nodes: validating /properties/nodes/items: required: missing properties: ["payload"]`,
		},
		{
			name: "staged node with an unknown field", snapshot: "dispatcher", tool: "work_queue_submit",
			args:      map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{}, "title": "x"}}},
			toolError: `validating "arguments": validating root: validating /properties/nodes: validating /properties/nodes/items: unexpected additional properties ["title"]`,
		},
		{
			name: "idle with arguments", snapshot: "dispatcher", tool: "work_queue_idle",
			args:      map[string]any{"reason": "nothing to do"},
			toolError: `validating "arguments": validating root: unexpected additional properties ["reason"]`,
		},
		{
			name: "worker idle", snapshot: "worker", tool: "work_queue_idle",
			rpcCode: jsonrpc.CodeInvalidParams, rpcMessage: `unknown tool "work_queue_idle"`,
		},
		{
			name: "dispatcher submit with a claim handle", snapshot: "dispatcher", tool: "work_queue_submit",
			args:    map[string]any{"nodes": []any{node}, "claim_handle": "h"},
			rpcCode: jsonrpc.CodeInternalError, rpcMessage: "work_queue_claim_scope_invalid",
		},
		{
			name: "observer submit", snapshot: "observer", tool: "work_queue_submit",
			args:    map[string]any{"nodes": []any{node}},
			rpcCode: jsonrpc.CodeInvalidParams, rpcMessage: `unknown tool "work_queue_submit"`,
		},
		{
			name: "worker dispatch_next", snapshot: "worker", tool: "work_queue_dispatch_next",
			args:    map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1},
			rpcCode: jsonrpc.CodeInvalidParams, rpcMessage: `unknown tool "work_queue_dispatch_next"`,
		},
		{
			name: "worker submit disabled", snapshot: "worker", env: map[string]string{"GH_AW_WORK_QUEUE_ALLOW_SUBMIT": "false"}, tool: "work_queue_submit",
			args:    map[string]any{"nodes": []any{node}},
			rpcCode: jsonrpc.CodeInvalidParams, rpcMessage: `unknown tool "work_queue_submit"`,
		},
		{
			name: "nonexistent tool", snapshot: "dispatcher", tool: "work_queue_delete",
			rpcCode: jsonrpc.CodeInvalidParams, rpcMessage: `unknown tool "work_queue_delete"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			served := mcpTestConnect(t, snapshots[tt.snapshot], tt.env)
			result, err := served.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
			if tt.toolError != "" {
				require.NoError(t, err)
				require.True(t, result.IsError)
				require.Len(t, result.Content, 1)
				text, ok := result.Content[0].(*mcp.TextContent)
				require.True(t, ok, "content is text, got %T", result.Content[0])
				assert.True(t, strings.HasPrefix(text.Text, tt.toolError), "error text %q", text.Text)
			} else {
				var rpcErr *jsonrpc.Error
				require.ErrorAs(t, err, &rpcErr)
				assert.Equal(t, tt.rpcCode, rpcErr.Code)
				assert.Equal(t, tt.rpcMessage, rpcErr.Message)
			}
			assert.Empty(t, mcpTestFile(t, served.intentPath), "a rejected call stages no intent")
			assert.Empty(t, mcpTestFile(t, served.finishPath), "a rejected call stages no finish")
		})
	}
}

// TestMcpServerLogRecordsFailures pins the GH_AW_MCP_LOG_DIR/server.log format:
// a header once, then one line per call and per handler failure.
func TestMcpServerLogRecordsFailures(t *testing.T) {
	t.Parallel()
	served := mcpTestConnect(t, lifecycleSnapshots(t)["worker"], nil)
	_, err := served.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "work_queue_claim_finish", Arguments: map[string]any{"claim_handle": "other"}})
	require.Error(t, err)
	_, err = served.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "work_queue_claim_finish", Arguments: map[string]any{}})
	require.NoError(t, err)
	log := mcpTestFile(t, served.logPath)
	require.True(t, strings.HasPrefix(log, "# work-queue MCP Server Log\n# Started: "), "log %q", log)
	header, body, found := strings.Cut(log, "\n\n")
	require.True(t, found, "log %q", log)
	assert.Contains(t, header, "\n# Version: 6.0.0")
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	suffixes := []string{
		"] [work-queue] Calling tool work_queue_claim_finish",
		"] [work-queue] work_queue_claim_finish failed: work_queue_claim_scope_invalid",
		"] [work-queue] Calling tool work_queue_claim_finish",
	}
	require.Len(t, lines, len(suffixes), "log %q", log)
	for index, suffix := range suffixes {
		assert.True(t, strings.HasPrefix(lines[index], "["), "line %q", lines[index])
		assert.True(t, strings.HasSuffix(lines[index], suffix), "line %q", lines[index])
	}
}
