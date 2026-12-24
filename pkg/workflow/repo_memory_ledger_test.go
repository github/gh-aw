//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	featurememory "github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepoMemoryLedgerBareYAMLKey(t *testing.T) {
	var frontmatter map[string]any
	require.NoError(t, yaml.Unmarshal([]byte("on: workflow_dispatch\nengine: copilot\ntools:\n  repo-memory:\n    ledger:\n"), &frontmatter))
	require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "workflow.md"))

	toolsMap, ok := frontmatter["tools"].(map[string]any)
	require.True(t, ok)
	tools, err := ParseToolsConfig(toolsMap)
	require.NoError(t, err)
	config, err := testDecodeRepoMemory(tools, "ledger-test")
	require.NoError(t, err)
	require.Len(t, config.Memories, 1)
	assert.Equal(t, &RepoMemoryLedgerConfig{}, config.Memories[0].Ledger)
}

func TestRepoMemoryLedgerMCPSetup(t *testing.T) {
	data := &WorkflowData{
		Tools: NewTools(map[string]any{"repo-memory": map[string]any{"ledger": map[string]any{}}}),
	}
	data.Tools.Memory = featurememory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{{
		ID: "default", Ledger: &RepoMemoryLedgerConfig{},
	}}}}
	var yaml strings.Builder
	builder := NewCompiler()
	mixed := new(agentResult)
	_, setupErr := builder.standaloneSteps().generateMCPSetup(mixed, builder.standaloneSteps().builderInputs(), &yaml, NewClaudeEngine(), data, nil)
	require.NoError(t, setupErr)
	rendered := renderAgentSteps(t, mixed, yaml.String())
	assert.Contains(t, rendered, `"ledger": {`)
	assert.Contains(t, rendered, `GH_AW_MEMORY_DIR: "/tmp/gh-aw/repo-memory/default"`)
	assert.Contains(t, rendered, `ledger_mcp_server.cjs`)
	assert.NotContains(t, rendered, "GH_AW_LEDGER_SCHEMA")
}

func TestRepoMemoryLedgerSchema(t *testing.T) {
	for _, tc := range []struct {
		name   string
		memory any
		valid  bool
	}{
		{"empty object", map[string]any{"ledger": map[string]any{}}, true},
		{"null value", map[string]any{"ledger": nil}, true},
		{"schema object", map[string]any{"ledger": map[string]any{"schema": "schemas/events.json"}}, true},
		{"max shards", map[string]any{"ledger": map[string]any{"max-shards": 256}}, true},
		{"size limits", map[string]any{"ledger": map[string]any{"max-segment-kb": 1024, "max-record-kb": 16, "max-patch-kb": 512}}, true},
		{"compaction", map[string]any{"ledger": map[string]any{"compaction": map[string]any{"min-segments": 8, "max-segments": 16}}}, true},
		{"array entry", []any{map[string]any{"id": "events", "ledger": map[string]any{}}}, true},
		{"invalid value", map[string]any{"ledger": true}, false},
		{"invalid field", map[string]any{"ledger": map[string]any{"typo": true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
				"on": "workflow_dispatch", "engine": "copilot", "tools": map[string]any{"repo-memory": tc.memory},
			}, "workflow.md")
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
	tools, err := ParseToolsConfig(map[string]any{"repo-memory": []any{
		map[string]any{"id": "../other", "ledger": map[string]any{}},
	}})
	require.NoError(t, err)
	_, err = testDecodeRepoMemory(tools, "ledger-test")
	require.ErrorContains(t, err, "memory id")

	tools, err = ParseToolsConfig(map[string]any{"repo-memory": []any{
		map[string]any{"id": "first", "ledger": map[string]any{}},
		map[string]any{"id": "second", "ledger": map[string]any{}},
	}})
	require.NoError(t, err)
	_, err = testDecodeRepoMemory(tools, "ledger-test")
	require.ErrorContains(t, err, "exactly one repo-memory entry")

	tools, err = ParseToolsConfig(map[string]any{"repo-memory": []any{
		map[string]any{"id": "plain"},
		map[string]any{"id": "events", "ledger": map[string]any{}},
	}})
	require.NoError(t, err)
	_, err = testDecodeRepoMemory(tools, "ledger-test")
	require.ErrorContains(t, err, "exactly one repo-memory entry")
}

func TestRepoMemoryLedgerGeneratedMCPAndPrompt(t *testing.T) {
	data := &WorkflowData{
		Tools: NewTools(map[string]any{"repo-memory": map[string]any{}}),
	}
	data.Tools.Memory = featurememory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{{
		ID: "events", Ledger: &RepoMemoryLedgerConfig{
			Schema: "schemas/events.json", MaxSegmentKB: 1024, MaxRecordKB: 16, MaxPatchKB: 512,
			Compaction: &RepoMemoryLedgerCompactionConfig{MinSegments: 8, MaxSegments: 16},
		},
	}}}}
	assert.Contains(t, gatewaySetupServers(workflowEngineSettings(data)).names, "ledger")
	env := collectMCPEnvironmentVariables(data.Tools.ToMap(), gatewaySetupServers(workflowEngineSettings(data)).names, data, false)
	assert.Equal(t, "/tmp/gh-aw/repo-memory/events", env["GH_AW_MEMORY_DIR"])
	assert.Equal(t, "schemas/events.json", env["GH_AW_LEDGER_SCHEMA"])
	assert.Equal(t, "1024", env["GH_AW_LEDGER_MAX_SEGMENT_KB"])
	assert.Equal(t, "16", env["GH_AW_LEDGER_MAX_RECORD_KB"])
	assert.Equal(t, "512", env["GH_AW_LEDGER_MAX_PATCH_KB"])
	assert.NotContains(t, env, "GH_AW_LEDGER_SCHEMA_ROOT")

	pushStep := newJobBuilderCompiler().buildSinglePushRepoMemoryStep(data, data.EffectiveTools().Memory.Repo.Memories[0], true, false)
	assert.Contains(t, pushStep, `GH_AW_LEDGER_MAX_SEGMENT_KB: "1024"`)
	assert.Contains(t, pushStep, `GH_AW_LEDGER_MAX_RECORD_KB: "16"`)
	assert.Contains(t, pushStep, `GH_AW_LEDGER_MAX_PATCH_KB: "512"`)
	assert.NotContains(t, pushStep, "LEDGER_COMPACTION_OPTIONS_B64")
	assert.NotContains(t, pushStep, "LEDGER_COMPACTOR_SCRIPT_B64")

	var setup strings.Builder
	builder := NewCompiler()
	mixed := new(agentResult)
	_, setupErr := builder.standaloneSteps().generateMCPSetup(mixed, builder.standaloneSteps().builderInputs(), &setup, NewClaudeEngine(), data, nil)
	require.NoError(t, setupErr)
	assert.NotContains(t, renderAgentSteps(t, mixed, setup.String()), "npm ci")

	var restore strings.Builder
	newJobBuilderCompiler().testRepoMemorySteps(new(appTokenOrigins), &restore, data, "agent")
	assert.NotContains(t, restore.String(), "Checkout trusted ledger schema")

	var rendered strings.Builder
	NewMCPConfigRenderer(MCPRendererOptions{
		Format: "json", IncludeCopilotFields: true, IsLast: true,
	}).RenderLedgerMCP(&rendered, data)
	assert.Contains(t, rendered.String(), `"ledger": {`)
	assert.Contains(t, rendered.String(), `ledger_mcp_server.cjs`)
	assert.Contains(t, rendered.String(), constants.DefaultGhAwMount)
	assert.Contains(t, rendered.String(), constants.DefaultTmpGhAwMount)
	assert.Contains(t, rendered.String(), `\${GH_AW_MEMORY_DIR}`)
	assert.Contains(t, rendered.String(), `\${GITHUB_WORKSPACE}`)
	assert.Contains(t, rendered.String(), `\${GH_AW_LEDGER_SCHEMA}`)
	assert.NotContains(t, rendered.String(), "GH_AW_LEDGER_SCHEMA_ROOT")

	rendered.Reset()
	NewMCPConfigRenderer(MCPRendererOptions{Format: "toml"}).RenderLedgerMCP(&rendered, data)
	assert.Contains(t, rendered.String(), "[mcp_servers.ledger]")
	assert.Contains(t, rendered.String(), constants.DefaultGhAwMount)
	assert.Contains(t, rendered.String(), constants.DefaultTmpGhAwMount)

	sections := NewCompiler().standaloneSteps().collectPromptSections(data)
	assert.Contains(t, sections, PromptSection{Content: "Use `ledger_append`, `ledger_query`, `ledger_get`, and `ledger_status` to record and inspect structured events. Do not edit ledger storage directly."})
}

func TestRepoMemoryLedgerConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name         string
		ledger       any
		schema       string
		maxShards    int
		maxSegmentKB int
		maxRecordKB  int
		maxPatchKB   int
	}{
		{"null enabled defaults", nil, "", 0, 0, 0, 0},
		{"defaults", map[string]any{}, "", 0, 0, 0, 0},
		{"schema", map[string]any{"schema": "schemas/events.schema.json"}, "schemas/events.schema.json", 0, 0, 0, 0},
		{"max shards", map[string]any{"max-shards": 256}, "", 256, 0, 0, 0},
		{"size limits", map[string]any{"max-segment-kb": 1024, "max-record-kb": 16, "max-patch-kb": 512}, "", 0, 1024, 16, 512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools, err := ParseToolsConfig(map[string]any{"repo-memory": map[string]any{"ledger": tc.ledger}})
			require.NoError(t, err)
			config, err := testDecodeRepoMemory(tools, "ledger-test")
			require.NoError(t, err)
			require.Len(t, config.Memories, 1)
			require.NotNil(t, config.Memories[0].Ledger)
			assert.Equal(t, tc.schema, config.Memories[0].Ledger.Schema)
			assert.Equal(t, tc.maxShards, config.Memories[0].Ledger.MaxShards)
			assert.Equal(t, tc.maxSegmentKB, config.Memories[0].Ledger.MaxSegmentKB)
			assert.Equal(t, tc.maxRecordKB, config.Memories[0].Ledger.MaxRecordKB)
			assert.Equal(t, tc.maxPatchKB, config.Memories[0].Ledger.MaxPatchKB)
			assert.Equal(t, "memory/ledger-test", config.Memories[0].BranchName)
		})
	}
	tools, err := ParseToolsConfig(map[string]any{"repo-memory": map[string]any{"ledger": map[string]any{"compaction": map[string]any{}}}})
	require.NoError(t, err)
	config, err := testDecodeRepoMemory(tools, "ledger-test")
	require.NoError(t, err)
	assert.Equal(t, &RepoMemoryLedgerCompactionConfig{MinSegments: 32, MaxSegments: 32}, config.Memories[0].Ledger.Compaction)

	tools, err = ParseToolsConfig(map[string]any{"repo-memory": map[string]any{"ledger": map[string]any{
		"compaction": map[string]any{"min-segments": 8, "max-segments": 64},
	}}})
	require.NoError(t, err)
	config, err = testDecodeRepoMemory(tools, "ledger-test")
	require.NoError(t, err)
	assert.Equal(t, &RepoMemoryLedgerCompactionConfig{MinSegments: 8, MaxSegments: 64}, config.Memories[0].Ledger.Compaction)

	tools, err = ParseToolsConfig(map[string]any{"repo-memory": []any{
		map[string]any{"id": "events", "ledger": map[string]any{}},
	}})
	require.NoError(t, err)
	config, err = testDecodeRepoMemory(tools, "ledger-test")
	require.NoError(t, err)
	assert.NotNil(t, config.Memories[0].Ledger)
}

func TestRepoMemoryLedgerRequiresAWFWriteIsolation(t *testing.T) {
	memory := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{ID: "events", Ledger: &RepoMemoryLedgerConfig{}}}}
	require.ErrorContains(t, validateRepoMemoryLedgerIsolation(&WorkflowData{Tools: &ToolsConfig{Memory: featurememory.Config{Repo: memory}}}), "cloud-hypervisor")
	for _, allowWrite := range []string{"/tmp/gh-aw/repo-memory", "/tmp/gh-aw/repo-memory/events", "/tmp/gh-aw/repo-memory/events/ledger/shards"} {
		t.Run(allowWrite, func(t *testing.T) {
			workflow := &WorkflowData{
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{
					ID: "awf", Runtime: AgentRuntimeCloudHypervisor,
					Config: &SandboxRuntimeConfig{Filesystem: &SRTFilesystemConfig{AllowWrite: []string{allowWrite}}},
				}},
				Tools: &ToolsConfig{Memory: featurememory.Config{Repo: memory}},
			}
			require.ErrorContains(t, validateRepoMemoryLedgerIsolation(workflow), "overlaps repo-memory ledger storage")
		})
	}
	workflow := &WorkflowData{
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{
			ID: "awf", Runtime: AgentRuntimeCloudHypervisor,
			Config: &SandboxRuntimeConfig{Filesystem: &SRTFilesystemConfig{AllowWrite: []string{
				"/workspace", "/tmp/gh-aw/agent", "/tmp/gh-aw/repo-memory/events/centralization-baseline.json",
			}}},
		}},
		Tools: &ToolsConfig{Memory: featurememory.Config{Repo: memory}},
	}
	require.NoError(t, validateRepoMemoryLedgerIsolation(workflow))
}

func TestRepoMemoryLedgerPersistsNestedShards(t *testing.T) {
	tools, err := ParseToolsConfig(map[string]any{"repo-memory": map[string]any{
		"file-glob":          []any{"*.md"},
		"allowed-extensions": []any{".md", ".jsonl"},
		"ledger":             map[string]any{},
	}})
	require.NoError(t, err)
	config, err := testDecodeRepoMemory(tools, "ledger-test")
	require.NoError(t, err)
	assert.Equal(t, []string{"*.md", "ledger/shards/*.jsonl"}, config.Memories[0].FileGlob)
	assert.Contains(t, config.Memories[0].AllowedExtensions, ".jsonl")

	tools, err = ParseToolsConfig(map[string]any{"repo-memory": map[string]any{
		"allowed-extensions": []any{".md"},
		"ledger":             map[string]any{},
	}})
	require.NoError(t, err)
	_, err = testDecodeRepoMemory(tools, "ledger-test")
	require.ErrorContains(t, err, "requires .jsonl in allowed-extensions")
}

func TestRepoMemoryLedgerRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"boolean", true},
		{"unknown", map[string]any{"unknown": true}},
		{"schema type", map[string]any{"schema": 2}},
		{"empty", map[string]any{"schema": ""}},
		{"absolute", map[string]any{"schema": "/etc/passwd"}},
		{"traversal", map[string]any{"schema": "../secret.json"}},
		{"nested traversal", map[string]any{"schema": "schemas/../secret.json"}},
		{"windows path", map[string]any{"schema": `C:\secret.json`}},
		{"backslash", map[string]any{"schema": `schemas\events.json`}},
		{"expression", map[string]any{"schema": "${{ inputs.schema }}"}},
		{"newline", map[string]any{"schema": "events\n.json"}},
		{"zero max shards", map[string]any{"max-shards": 0}},
		{"too many max shards", map[string]any{"max-shards": 1025}},
		{"legacy byte field", map[string]any{"max-segment-bytes": 1024}},
		{"too many segment kb", map[string]any{"max-segment-kb": 10241}},
		{"too many record kb", map[string]any{"max-record-kb": 33}},
		{"too many patch kb", map[string]any{"max-patch-kb": 1025}},
		{"record larger than segment", map[string]any{"max-segment-kb": 10}},
		{"non-integer max shards", map[string]any{"max-shards": "256"}},
		{"compactor script disabled", map[string]any{"compactor": map[string]any{"script": "return;"}}},
		{"unknown compaction field", map[string]any{"compaction": map[string]any{"unknown": 32}}},
		{"compaction too few segments", map[string]any{"compaction": map[string]any{"min-segments": 1}}},
		{"compaction exceeds shard limit", map[string]any{"compaction": map[string]any{"max-segments": 1025}}},
		{"compaction max below min", map[string]any{"compaction": map[string]any{"min-segments": 20, "max-segments": 10}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools, err := ParseToolsConfig(map[string]any{"repo-memory": map[string]any{"ledger": tc.value}})
			require.NoError(t, err)
			_, err = testDecodeRepoMemory(tools, "ledger-test")
			require.ErrorContains(t, err, "tools.repo-memory.ledger")
		})
	}
}

func TestRepoMemoryLedgerLimitWarnings(t *testing.T) {
	defaultConfig := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{
		MaxFileSize:  defaultRepoMemoryMaxFileSize,
		MaxPatchSize: defaultRepoMemoryMaxPatchSize,
		Ledger:       &RepoMemoryLedgerConfig{},
	}}}
	assert.Empty(t, repoMemoryLedgerLimitWarnings(defaultConfig))

	overflowConfig := &RepoMemoryConfig{Memories: []RepoMemoryEntry{{
		MaxFileSize:  16 * 1024,
		MaxPatchSize: defaultRepoMemoryMaxPatchSize,
		Ledger:       &RepoMemoryLedgerConfig{MaxSegmentKB: 100, MaxRecordKB: 32, MaxPatchKB: 20},
	}}}
	warnings := repoMemoryLedgerLimitWarnings(overflowConfig)
	require.Len(t, warnings, 3)
	assert.Contains(t, strings.Join(warnings, "\n"), "max-segment-kb")
	assert.Contains(t, strings.Join(warnings, "\n"), "max-record-kb")
	assert.Contains(t, strings.Join(warnings, "\n"), "max-patch-kb")
}
