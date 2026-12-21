package workflow

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/stretchr/testify/require"
)

func workQueueMemoryFixture() map[string]any {
	return map[string]any{
		"path": "memory/snapshot.json", "target-repo": "owner/repo",
		"base-revision": strings.Repeat("a", 40), "branch-prefix": "memory/runs",
		"schema": map[string]any{"type": "object", "additionalProperties": false,
			"required": []any{"work_id"}, "properties": map[string]any{"work_id": map[string]any{"type": "string"}}},
	}
}

func memoryWorker(raw any) *WorkflowData {
	return &WorkflowData{
		Tools: &ToolsConfig{
			WorkQueue: workqueueslice.FromConfig(workqueueslice.Config{
				Enabled:   true,
				Worker:    true,
				HasMemory: true,
				RawMemory: raw,
			}, workqueueslice.ParseFacts{}),
		},
	}
}

func TestWorkQueueMemoryLowering(t *testing.T) {
	data := memoryWorker(workQueueMemoryFixture())
	require.NoError(t, validateWorkQueueConfiguration(data))
	script := data.SafeOutputs.Scripts["persist_work_queue_memory"]
	require.NotNil(t, script)
	require.Equal(t, 1, script.Max)
	require.Equal(t, "object", script.Inputs["memory"].Type)
	require.True(t, script.Inputs["memory"].Required)
	require.Equal(t, "git_tree", data.SafeOutputs.ClaimAdapters["persist_work_queue_memory"].EffectType)
	require.NoError(t, validateWorkQueueConfiguration(data))
	tool := generateCustomScriptToolDefinition("persist_work_queue_memory", script)
	schema := tool["inputSchema"].(map[string]any)
	require.Equal(t, script.MemorySchema, schema["properties"].(map[string]any)["memory"])
	config := map[string]any{}
	addSafeScriptsConfig(config, data.SafeOutputs.Scripts)
	require.Equal(t, 1, config["persist_work_queue_memory"].(map[string]any)["max"])
	require.Contains(t, generateSafeOutputScriptContent("persist_work_queue_memory", script), "prepareMemorySnapshot(item, JSON.parse(")
}

func TestWorkQueueMemoryWithoutBase(t *testing.T) {
	raw := workQueueMemoryFixture()
	delete(raw, "base-revision")
	data := memoryWorker(raw)
	require.NoError(t, validateWorkQueueConfiguration(data))
	require.NoError(t, validateWorkQueueConfiguration(data))
	adapter := data.SafeOutputs.ClaimAdapters["persist_work_queue_memory"]
	encoded, err := json.Marshal(adapter)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "base-revision")
	require.Contains(t, string(encoded), `"orphan-memory-path":"memory/snapshot.json"`)

	var authored map[string]any
	require.NoError(t, json.Unmarshal(encoded, &authored))
	_, err = parseWorkQueueClaimAdapters(map[string]any{"code": authored})
	require.ErrorContains(t, err, "reserved")
	adapter.GitTree.OrphanMemoryPath = ""
	require.ErrorContains(t, validateWorkQueueGitTreeAdapter("code", adapter), "immutable base")
}

func TestWorkQueueMemoryValidation(t *testing.T) {
	for _, test := range []struct {
		name, field string
		value       any
	}{
		{"traversal", "path", "../memory.json"}, {"git-metadata", "path", ".GIT/memory.json"},
		{"git-metadata-trailing-dot", "path", ".git./memory.json"}, {"git-metadata-trailing-space", "path", "a/.git /memory.json"},
		{"git-metadata-stream", "path", ".git::$INDEX_ALLOCATION/memory.json"}, {"git-metadata-short-name", "path", "GIT~1/memory.json"},
		{"git-metadata-zwnj", "path", ".g\u200cit/memory.json"}, {"git-metadata-bom", "path", "a/.gi\ufeffT/memory.json"},
		{"control", "path", "memory\t.json"}, {"absolute", "path", "/memory.json"},
		{"mutable-base", "base-revision", "main"}, {"expression", "branch-prefix", "${{ inputs.prefix }}"},
		{"null-base", "base-revision", nil}, {"empty-base", "base-revision", ""},
		{"repository", "target-repo", "${{ github.repository }}"}, {"reserved", "name", "work_queue_read"},
		{"builtin", "name", "create_issue"}, {"maximum", "max-bytes", 262145}, {"zero", "max-bytes", 0},
		{"null-name", "name", nil}, {"null-limit", "max-bytes", nil},
		{"root-array-type", "schema", map[string]any{"type": []any{"object"}}},
		{"root-map-type", "schema", map[string]any{"type": map[string]any{}}},
		{"nested-array-type", "schema", map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": []any{"string"}}}}},
		{"ref", "schema", map[string]any{"type": "object", "$ref": "https://example.com/schema"}},
		{"regex", "schema", map[string]any{"type": "object", "pattern": ".*"}},
		{"schema-size", "schema", map[string]any{"type": "object", "description": strings.Repeat("a", 16384)}},
		{"metadata", "schema", map[string]any{"type": "object", "required": []any{1}}},
		{"literal-metadata", "schema", map[string]any{"type": "object", "description": "${{ github.actor }}"}},
		{"object-enum", "schema", map[string]any{"type": "object", "enum": []any{map[string]any{}}}},
		{"unknown", "validator", "return true"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := workQueueMemoryFixture()
			raw[test.field] = test.value
			require.Error(t, configureWorkQueueMemory(memoryWorker(raw)))
		})
	}
	require.Error(t, configureWorkQueueMemory(memoryWorker(nil)))
	worker := memoryWorker(workQueueMemoryFixture())
	worker.Tools.WorkQueue.Config.Worker = false
	require.ErrorContains(t, configureWorkQueueMemory(worker), "worker")
	ordinary := &WorkflowData{SafeOutputs: &SafeOutputsConfig{Scripts: map[string]*SafeScriptConfig{"custom": {Script: "return item;"}}}}
	require.NoError(t, validateWorkQueueConfiguration(ordinary))
	require.Nil(t, ordinary.SafeOutputs.ClaimAdapters)
	require.Len(t, ordinary.SafeOutputs.Scripts, 1)
}

func TestWorkQueueMemoryConflictsAndRepeatedValidation(t *testing.T) {
	for _, name := range []string{"work_queue_idle", "work_queue_submit", "work_queue_dispatch_next", "work_queue_claim_finish", "noop", "request_continuation", "constructor", "prototype"} {
		raw := workQueueMemoryFixture()
		raw["name"] = name
		data := memoryWorker(raw)
		data.Tools.WorkQueue.Config.DisableSubmit = true
		require.ErrorContains(t, configureWorkQueueMemory(data), `"`+name+`" is reserved`)
	}
	raw := workQueueMemoryFixture()
	raw["name"] = "persist_memory"
	for _, outputs := range []*SafeOutputsConfig{
		{Scripts: map[string]*SafeScriptConfig{"persist-memory": {}}},
		{Jobs: map[string]*SafeJobConfig{"persist.memory": {}}},
		{Actions: map[string]*SafeOutputActionConfig{"persist_memory": {}}},
		{ClaimAdapters: map[string]*WorkQueueClaimAdapter{"persist_memory": {}}},
	} {
		data := memoryWorker(maps.Clone(raw))
		data.SafeOutputs = outputs
		require.ErrorContains(t, configureWorkQueueMemory(data), "conflicts")
	}
	for _, mutate := range []func(*WorkflowData){
		func(data *WorkflowData) { data.SafeOutputs.Scripts["persist_memory"].Script = "return item;" },
		func(data *WorkflowData) { data.SafeOutputs.ClaimAdapters["persist_memory"].TargetRepo = "foreign/repo" },
		func(data *WorkflowData) { data.SafeOutputs.Scripts["persist-memory"] = &SafeScriptConfig{} },
	} {
		data := memoryWorker(maps.Clone(raw))
		require.NoError(t, configureWorkQueueMemory(data))
		mutate(data)
		require.Error(t, configureWorkQueueMemory(data))
	}
}

func TestWorkQueueMemoryGeneratedWrapper(t *testing.T) {
	data := memoryWorker(workQueueMemoryFixture())
	require.NoError(t, configureWorkQueueMemory(data))
	script := data.SafeOutputs.Scripts["persist_work_queue_memory"]
	const prefix = `return require("./work_queue_client.cjs").prepareMemorySnapshot(item, JSON.parse(`
	require.True(t, strings.HasPrefix(script.Script, prefix), script.Script)
	require.True(t, strings.HasSuffix(script.Script, "));"), script.Script)
	var literal string
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(script.Script, prefix), "));")), &literal))
	var preparation map[string]any
	require.NoError(t, json.Unmarshal([]byte(literal), &preparation))
	require.Equal(t, "memory/snapshot.json", preparation["path"])
	require.Equal(t, workQueueMemoryFixture()["schema"], preparation["schema"])
	require.Contains(t, preparation, "max_bytes")

	generated := generateSafeOutputScriptContent("persist_work_queue_memory", script)
	require.Contains(t, generated, "    "+script.Script+"\n")
	require.NotContains(t, generated, "work_queue_memory.cjs")
	require.Contains(t, generated, "module.exports = { main };")
}
