//go:build !integration

package workflow

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLedgerCompactionConfigParsing(t *testing.T) {
	t.Run("defaults to daily maintenance compaction", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{"findings": map[string]any{}})
		require.NoError(t, err)
		require.Len(t, config.Ledgers, 1)
		assert.Equal(t, &LedgerCompactionConfig{Schedule: "daily", MinSegments: 32, MaxSegments: 128}, config.Ledgers[0].Compaction)
		assert.Len(t, config.CompactionEnabledLedgers(), 1)
	})

	t.Run("supports per-ledger policies and opt-out", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{
			"findings": map[string]any{"compaction": map[string]any{"schedule": "weekly", "min-segments": 4}},
			"metrics":  map[string]any{"compaction": false},
		})
		require.NoError(t, err)
		require.Len(t, config.Ledgers, 2)
		assert.Equal(t, &LedgerCompactionConfig{Schedule: "weekly", MinSegments: 4, MaxSegments: 128}, config.Ledgers[0].Compaction)
		assert.Nil(t, config.Ledgers[1].Compaction)
		enabled := config.CompactionEnabledLedgers()
		require.Len(t, enabled, 1)
		assert.Equal(t, "findings", enabled[0].Name)
	})

	t.Run("treats a compaction policy as the single-ledger form", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{"compaction": map[string]any{"schedule": "manual"}})
		require.NoError(t, err)
		require.Len(t, config.Ledgers, 1)
		assert.Equal(t, defaultLedgerName, config.Ledgers[0].Name)
		assert.Equal(t, "manual", config.Ledgers[0].Compaction.Schedule)
	})

	t.Run("raises max-segments to min-segments when only min is set", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{"findings": map[string]any{"compaction": map[string]any{"min-segments": 200}}})
		require.NoError(t, err)
		require.Len(t, config.Ledgers, 1)
		assert.Equal(t, 200, config.Ledgers[0].Compaction.MaxSegments)
	})

	for name, value := range map[string]any{
		"unknown schedule":   map[string]any{"schedule": "hourly"},
		"cron schedule":      map[string]any{"schedule": "0 0 * * *"},
		"too few segments":   map[string]any{"min-segments": 1},
		"too many segments":  map[string]any{"max-segments": 1000},
		"max below min":      map[string]any{"min-segments": 10, "max-segments": 5},
		"unknown property":   map[string]any{"command": "git push"},
		"expression script":  map[string]any{"script": "return ${{ secrets.TOKEN }}"},
		"empty script":       map[string]any{"script": " "},
		"valid script":       map[string]any{"script": "return { sources: [] }"},
		"non-object setting": "daily",
	} {
		t.Run("rejects "+name, func(t *testing.T) {
			_, err := testDecodeLedger(map[string]any{"findings": map[string]any{"compaction": value}})
			require.Error(t, err)
		})
	}

	t.Run("excludes compaction policy from the agent-facing ledger config", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{"findings": map[string]any{"compaction": map[string]any{"schedule": "weekly"}}})
		require.NoError(t, err)
		encoded, err := encodeLedgerConfigBase64(config)
		require.NoError(t, err)
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		require.NoError(t, err)
		assert.NotContains(t, string(decoded), "compaction")
	})
}

func TestLedgerPromptDescribesMaintenanceOwnedCompaction(t *testing.T) {
	enabled, err := testDecodeLedger(map[string]any{"findings": map[string]any{}})
	require.NoError(t, err)
	section := buildLedgerPromptSection(enabled)
	require.NotNil(t, section)
	assert.Contains(t, section.Content, "Ledger compaction is owned by Agentic Maintenance")
	assert.Contains(t, section.Content, "ledger request compaction safe output")

	disabled, err := testDecodeLedger(map[string]any{"findings": map[string]any{"compaction": false}})
	require.NoError(t, err)
	section = buildLedgerPromptSection(disabled)
	require.NotNil(t, section)
	assert.Contains(t, section.Content, "Ledger compaction is owned by Agentic Maintenance")
	assert.NotContains(t, section.Content, "ledger request compaction safe output")
}

func TestLedgerRequestCompactionHandlerConfig(t *testing.T) {
	assert.Nil(t, buildLedgerRequestCompactionHandlerConfig(nil))
	disabled, err := testDecodeLedger(map[string]any{"findings": map[string]any{"compaction": false}})
	require.NoError(t, err)
	assert.Nil(t, buildLedgerRequestCompactionHandlerConfig(disabled))

	config, err := testDecodeLedger(map[string]any{"findings": map[string]any{}, "metrics": map[string]any{}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"max": 2, "ledgers": []string{"findings", "metrics"}, "workflow": "agentics-maintenance.yml"}, buildLedgerRequestCompactionHandlerConfig(config))
}

func TestGenerateMaintenanceWorkflow_LedgerCompaction(t *testing.T) {
	findings, err := testDecodeLedger(map[string]any{
		"findings": map[string]any{"compaction": map[string]any{"schedule": "daily"}},
		"metrics":  map[string]any{"compaction": false},
	})
	require.NoError(t, err)
	audit, err := testDecodeLedger(map[string]any{"audit": map[string]any{"compaction": map[string]any{"schedule": "weekly"}}})
	require.NoError(t, err)

	tmpDir := t.TempDir()
	err = GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{
			{DisplayName: "wf1", WorkflowID: "wf1", Tools: &ToolsConfig{Memory: memory.Config{Ledger: findings}}},
			{DisplayName: "wf2", WorkflowID: "wf2", Tools: &ToolsConfig{Memory: memory.Config{Ledger: audit}}},
		},
		WorkflowDir: tmpDir,
		Version:     "v1.0.0",
		ActionMode:  ActionModeDev,
	})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
	require.NoError(t, err, "maintenance workflow should be generated for ledgers even without expiring safe outputs")
	yaml := string(content)

	jobs := parseMaintenanceJobs(t, yaml)
	plan := jobs["ledger_compaction_plan"]
	apply := jobs["ledger_compaction_apply"]
	require.NotEmpty(t, plan)
	require.NotEmpty(t, apply)
	for name := range jobs {
		assert.False(t, strings.HasPrefix(name, "ledger_compaction_plan_") || strings.HasPrefix(name, "ledger_compaction_apply_"), "unexpected per-ledger job %s", name)
	}

	assert.Contains(t, plan, "contents: read")
	assert.NotContains(t, plan, "contents: write")
	assert.NotContains(t, plan, "secrets.GITHUB_TOKEN")
	assert.Contains(t, plan, "ledger_compaction_plan.cjs")
	assert.NotContains(t, plan, "ledger_compaction_apply.cjs")
	assert.Contains(t, plan, "GH_AW_LEDGER_COMPACTION_CONFIG: |-")
	assert.NotContains(t, plan, "GH_AW_LEDGER_COMPACTION_CONFIG_B64")
	assert.Equal(t, 1, strings.Count(plan, "upload-artifact"))
	assert.Contains(t, plan, "steps.plan_0.outputs.plan_created == 'true' || steps.plan_1.outputs.plan_created == 'true'")
	assert.Contains(t, plan, "steps.plan_0.outcome == 'failure' || steps.plan_1.outcome == 'failure'")
	assert.Contains(t, plan, "plans_uploaded: ${{ steps.upload_plans.outcome == 'success' }}")
	assert.Equal(t, 2, strings.Count(plan, "continue-on-error: true"))
	assert.Equal(t, 2, strings.Count(plan, "timeout-minutes: 15"))
	assert.Contains(t, apply, "needs: ledger_compaction_plan")
	assert.Contains(t, apply, "!cancelled() && needs.ledger_compaction_plan.outputs.plans_uploaded == 'true' && needs.ledger_compaction_plan.outputs.plan_created == 'true'")
	assert.Contains(t, apply, "contents: write")
	assert.Equal(t, 1, strings.Count(apply, "download-artifact"))
	assert.Contains(t, apply, "ledger_compaction_apply.cjs")
	assert.NotContains(t, apply, "ledger_compaction_plan.cjs")
	assert.Contains(t, apply, "steps.apply_0.outcome == 'failure' || steps.apply_1.outcome == 'failure'")
	assert.Equal(t, 2, strings.Count(apply, "continue-on-error: true"))
	for _, body := range []string{plan, apply} {
		assert.NotContains(t, body, "concurrency:")
		assert.Contains(t, body, "name: ledger-compaction-plans")
	}
	for i, name := range []string{"audit", "findings"} {
		stepID := "plan_" + strconv.Itoa(i)
		assert.Contains(t, plan, "inputs.ledger == '"+name+"'")
		assert.Contains(t, plan, "id: "+stepID)
		assert.Contains(t, plan, stepID+"_created: ${{ steps."+stepID+".outputs.plan_created }}")
		assert.Contains(t, apply, "needs.ledger_compaction_plan.outputs."+stepID+"_created == 'true'")
		for _, body := range []string{plan, apply} {
			assert.Contains(t, body, "GH_AW_LEDGER_COMPACTION_PLAN_FILE: ${{ runner.temp }}/gh-aw/ledger-compaction/plan-"+strconv.Itoa(i)+".json")
		}
	}
	assert.NotContains(t, plan, "plan-metrics.json", "ledgers with compaction disabled get no maintenance steps")
	assert.Contains(t, yaml, "- 'compact_ledger'")
	assert.Contains(t, yaml, "ledger:")
	assert.Contains(t, jobs["run_operation"], "'compact_ledger'", "the generic operation job must not handle compact_ledger")
	assert.Contains(t, yaml, "schedule:")
}

func TestGeneratedWorkflowActionPinNotificationsAreShared(t *testing.T) {
	dir := t.TempDir()
	enabled := true
	warnings := make(map[string]bool)
	data := &WorkflowData{
		DisplayName: "test",
		WorkflowID:  "test",
		Triggers: TriggerSummary{
			Commands: commands.Config{
				Slash: commands.SlashConfig{
					Names:       []string{"test"},
					Events:      []string{"issue_comment"},
					Centralized: true,
				},
			},
		},
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Repository: "org/side-a", Current: true},
			{Repository: "org/side-b", Current: true},
		}},
		SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{Expires: 48}},
	}
	script := getActionPin("actions/github-script")
	scriptSHA, _, _ := strings.Cut(strings.TrimPrefix(script, "actions/github-script@"), " ")
	exactKey := "actions/github-script@" + latestActionVersionForRepo(t, "actions/github-script")
	config := &RepoConfig{
		AutoUpgrade:       &enabled,
		ActionPins:        map[string]string{exactKey: "internal/github-script@" + scriptSHA},
		ActionPinPrefixes: map[string]string{"actions/": "mirror/actions-"},
	}
	workflows := []*WorkflowData{nil, data}
	output := captureStderrOutput(t, func() {
		err := workflowyaml.CompanionChanges(config, warnings, nil).Apply(map[string]any{"uses": script})
		require.NoError(t, err)
		require.NoError(t, GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflows, WorkflowDir: dir, Version: "v1.0.0", ActionMode: ActionModeDev, RepoConfig: config, PinWarnings: warnings,
		}))
		require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
			Inputs: CommandWorkflowInputs(workflows), WorkflowDir: dir, RepoConfig: config, PinWarnings: warnings,
		}))
	})
	require.Equal(t, 1, strings.Count(output, "Action pin mapping applied: "+exactKey+" →"))
	require.Equal(t, 1, strings.Count(output, "Action pin mapping applied: actions/checkout →"))
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	require.NoError(t, err)
	require.Len(t, files, 5)
	for _, file := range files {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NotContains(t, string(content), "uses: actions/", file)
		require.Contains(t, string(content), "uses: internal/github-script@"+scriptSHA, file)
	}
}

func TestMaintenanceActionPinPrefixes(t *testing.T) {
	dir := t.TempDir()
	data := &WorkflowData{
		DisplayName: "test",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{Expires: 48},
		},
	}
	err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{data},
		WorkflowDir:      dir,
		Version:          "v1.0.0",
		ActionMode:       ActionModeDev,
		RepoConfig:       &RepoConfig{ActionPinPrefixes: map[string]string{"actions/": "mirror/actions-"}},
	})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(dir, "agentics-maintenance.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "uses: mirror/actions-")
	assert.NotContains(t, string(content), "uses: actions/")
}

func TestGenerateMaintenanceWorkflow_NoLedgerCompactionInputsWithoutLedgers(t *testing.T) {
	tmpDir := t.TempDir()
	err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{{DisplayName: "wf1", SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{Expires: 48}}}},
		WorkflowDir:      tmpDir,
		Version:          "v1.0.0",
		ActionMode:       ActionModeDev,
	})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
	require.NoError(t, err)
	assert.NotContains(t, string(content), "compact_ledger")
	assert.NotContains(t, string(content), "ledger_compaction_")
}

func TestGenerateMaintenanceWorkflow_LedgerCompaction_CaseSensitivity(t *testing.T) {
	fooLedger, err := testDecodeLedger(map[string]any{"foo": map[string]any{}})
	require.NoError(t, err)
	upperFooLedger, err := testDecodeLedger(map[string]any{"Foo": map[string]any{}})
	require.NoError(t, err)

	tmpDir := t.TempDir()
	err = GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{
			{DisplayName: "wf1", WorkflowID: "wf1", Tools: &ToolsConfig{Memory: memory.Config{Ledger: fooLedger}}},
			{
				DisplayName: "wf2",
				WorkflowID:  "wf2",
				Tools:       &ToolsConfig{Memory: memory.Config{Ledger: upperFooLedger}},
			},
		},
		WorkflowDir: tmpDir,
		Version:     "v1.0.0",
		ActionMode:  ActionModeDev,
	})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
	require.NoError(t, err)
	yaml := string(content)

	jobs := parseMaintenanceJobs(t, yaml)
	plan := jobs["ledger_compaction_plan"]
	apply := jobs["ledger_compaction_apply"]
	require.NotEmpty(t, plan)
	require.NotEmpty(t, apply)
	assert.Contains(t, plan, "inputs.ledger == 'foo'")
	assert.Contains(t, plan, "inputs.ledger == 'Foo'")
	for _, filename := range []string{"plan-0.json", "plan-1.json"} {
		assert.Contains(t, plan, filename)
		assert.Contains(t, apply, filename)
	}
	assert.NotContains(t, plan, "plan-foo.json")
	assert.NotContains(t, plan, "plan-Foo.json")
}

func TestComputeEnabledToolNames_LedgerNilSafety(t *testing.T) {
	t.Run("nil SafeOutputs and nil LedgerConfig does not panic", func(t *testing.T) {
		names := computeEnabledToolNames(&WorkflowData{SafeOutputs: nil, Tools: &ToolsConfig{Memory: memory.Config{Ledger: nil}}})
		assert.Empty(t, names)
	})

	t.Run("nil SafeOutputs and disabled LedgerConfig does not panic", func(t *testing.T) {
		names := computeEnabledToolNames(&WorkflowData{SafeOutputs: nil, Tools: &ToolsConfig{Memory: memory.Config{Ledger: &LedgerToolConfig{}}}})
		assert.Empty(t, names)
	})

	t.Run("nil SafeOutputs and enabled LedgerConfig with compaction enables request tool", func(t *testing.T) {
		config, err := testDecodeLedger(map[string]any{"findings": map[string]any{}})
		require.NoError(t, err)
		names := computeEnabledToolNames(&WorkflowData{SafeOutputs: nil, Tools: &ToolsConfig{Memory: memory.Config{Ledger: config}}})
		assert.Contains(t, names, "ledger_append")
		assert.Contains(t, names, "ledger_request_compaction")
	})
}
