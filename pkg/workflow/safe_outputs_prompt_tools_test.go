//go:build !integration

package workflow

import (
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildSafeOutputsSectionsSecurityAdvisories(t *testing.T) {
	for _, tool := range []string{"create_security_advisory", "add_security_advisory_comment"} {
		for _, tt := range []struct {
			name    string
			enabled bool
			max     *string
			budget  string
		}{
			{name: "disabled"},
			{name: "default budget", enabled: true},
			{name: "single call", enabled: true, max: strPtr("1")},
			{name: "multiple calls", enabled: true, max: strPtr("3"), budget: "(max:3)"},
			{name: "dynamic budget", enabled: true, max: strPtr("${{ inputs.limit }}"), budget: "(max:__GH_AW_INPUTS_LIMIT__)"},
		} {
			t.Run(tool+"/"+tt.name, func(t *testing.T) {
				config := &SafeOutputsConfig{NoOp: &NoOpConfig{}}
				if tt.enabled {
					base := BaseSafeOutputConfig{Max: tt.max}
					if tool == "create_security_advisory" {
						config.CreateSecurityAdvisory = &CreateSecurityAdvisoryConfig{BaseSafeOutputConfig: base}
					} else {
						config.AddSecurityAdvisoryComment = &AddSecurityAdvisoryCommentConfig{BaseSafeOutputConfig: base}
					}
				}
				sections := buildSafeOutputsSections(diagnosticSink{}, config, nil, nil)
				require.NotEmpty(t, sections)
				if !tt.enabled {
					assert.NotContains(t, sections[0].Content, tool)
					return
				}
				assert.Equal(t, "<safe-output-tools>\nTools: "+tool+tt.budget+", noop", sections[0].Content)
				if tt.name == "dynamic budget" {
					assert.Equal(t, "${{ inputs.limit }}", sections[0].EnvVars["GH_AW_INPUTS_LIMIT"])
				}
			})
		}
	}
}

func TestBuildSafeOutputsSectionsReportIncomplete(t *testing.T) {
	for _, tt := range []struct {
		name     string
		config   *ReportIncompleteConfig
		expected string
	}{
		{name: "disabled"},
		{name: "default budget", config: &ReportIncompleteConfig{}, expected: "report_incomplete"},
		{name: "single report", config: &ReportIncompleteConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")}}, expected: "report_incomplete"},
		{name: "multiple reports", config: &ReportIncompleteConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("3")}}, expected: "report_incomplete(max:3)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := &SafeOutputsConfig{NoOp: &NoOpConfig{}, ReportIncomplete: tt.config}
			sections := buildSafeOutputsSections(diagnosticSink{}, config, nil, nil)
			require.NotEmpty(t, sections)
			manifestTools := collectSafeOutputsManifestTools(&WorkflowData{SafeOutputs: config})
			assert.Equal(t, tt.config != nil, slices.Contains(manifestTools, "report_incomplete"))
			_, enabled := computeEnabledToolNames(&WorkflowData{SafeOutputs: config})["report_incomplete"]
			assert.Equal(t, tt.config != nil, enabled)
			if tt.expected == "" {
				assert.NotContains(t, sections[0].Content, "report_incomplete")
			} else {
				assert.Equal(t, "<safe-output-tools>\nTools: "+tt.expected+", noop", sections[0].Content)
			}
		})
	}
}

func TestBuildSafeOutputsSectionsCodeCoverage(t *testing.T) {
	for _, tt := range []struct {
		name     string
		config   *UploadCodeCoverageConfig
		expected string
	}{
		{name: "disabled"},
		{name: "default budget", config: &UploadCodeCoverageConfig{}, expected: "upload_code_coverage"},
		{name: "single upload", config: &UploadCodeCoverageConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")}}, expected: "upload_code_coverage"},
		{name: "multiple uploads", config: &UploadCodeCoverageConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("3")}}, expected: "upload_code_coverage(max:3)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := &SafeOutputsConfig{
				NoOp:               &NoOpConfig{},
				UploadCodeCoverage: tt.config,
			}
			sections := buildSafeOutputsSections(diagnosticSink{}, config, nil, nil)
			require.NotEmpty(t, sections)
			_, enabled := computeEnabledToolNames(&WorkflowData{SafeOutputs: config})["upload_code_coverage"]
			assert.Equal(t, tt.config != nil, enabled)
			if tt.expected == "" {
				assert.NotContains(t, sections[0].Content, "upload_code_coverage")
			} else {
				assert.Equal(t, "<safe-output-tools>\nTools: "+tt.expected+", noop", sections[0].Content)
			}
		})
	}
}

// TestBuildSafeOutputsSectionsCustomTools verifies that custom and workflow-derived tools
// defined in safe-outputs are included in the compiled <safe-output-tools> prompt block.
// This prevents silent drift between the runtime configuration surface and the
// agent-facing compiled instructions.
func TestBuildSafeOutputsSectionsCustomTools(t *testing.T) {
	tests := []struct {
		name          string
		safeOutputs   *SafeOutputsConfig
		expectedTools []string
		expectNil     bool
	}{
		{
			name:      "nil safe outputs returns nil",
			expectNil: true,
		},
		{
			name:        "empty safe outputs returns nil",
			safeOutputs: &SafeOutputsConfig{},
			expectNil:   true,
		},
		{
			name: "custom job appears in tools list",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"deploy": {Description: "Deploy to production"},
				},
			},
			expectedTools: []string{"noop", "deploy"},
		},
		{
			name: "custom job name with dashes is normalized to underscores",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"send-notification": {Description: "Send a notification"},
				},
			},
			expectedTools: []string{"noop", "send_notification"},
		},
		{
			name: "multiple custom jobs are sorted and appear in tools list",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"zebra-job": {},
					"alpha-job": {},
				},
			},
			expectedTools: []string{"noop", "alpha_job", "zebra_job"},
		},
		{
			name: "custom script appears in tools list",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Scripts: map[string]*SafeScriptConfig{
					"my-script": {Description: "Run my script"},
				},
			},
			expectedTools: []string{"noop", "my_script"},
		},
		{
			name: "custom action appears in tools list",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Actions: map[string]*SafeOutputActionConfig{
					"my-action": {Description: "Run my custom action"},
				},
			},
			expectedTools: []string{"noop", "my_action"},
		},
		{
			name: "custom jobs are listed even without predefined tools",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"custom-deploy": {},
				},
			},
			expectedTools: []string{"noop", "custom_deploy"},
		},
		{
			name: "mix of predefined tools and custom jobs both appear in tools list",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				AddComments:  &AddCommentsConfig{},
				NoOp:         &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"deploy": {},
				},
				Scripts: map[string]*SafeScriptConfig{
					"notify": {},
				},
			},
			expectedTools: []string{"add_comment", "create_issue", "noop", "deploy", "notify"},
		},
		{
			name: "noop does not implicitly enable external issue tools",
			safeOutputs: &SafeOutputsConfig{
				NoOp: &NoOpConfig{},
			},
			expectedTools: []string{
				"noop",
			},
		},
		{
			name: "mix of predefined tools, custom jobs, scripts, and actions all appear",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				NoOp:         &NoOpConfig{},
				Jobs: map[string]*SafeJobConfig{
					"custom-job": {},
				},
				Scripts: map[string]*SafeScriptConfig{
					"custom-script": {},
				},
				Actions: map[string]*SafeOutputActionConfig{
					"custom-action": {},
				},
			},
			expectedTools: []string{"create_issue", "noop", "custom_job", "custom_script", "custom_action"},
		},
		{
			name: "workflow-derived tools appear instead of generic tool names",
			safeOutputs: &SafeOutputsConfig{
				DispatchWorkflow: &DispatchWorkflowConfig{
					Workflows: []string{"my-fixer"},
				},
				DispatchRepository: &DispatchRepositoryConfig{
					Tools: map[string]*DispatchRepositoryToolConfig{
						"send-event": {},
					},
				},
				CallWorkflow: &CallWorkflowConfig{
					Workflows: []string{"my-worker"},
				},
				NoOp: &NoOpConfig{},
			},
			expectedTools: []string{"my_fixer", "send_event", "my_worker", "noop"},
		},
		{
			name: "empty dispatch workflows fall back to generic tool name",
			safeOutputs: &SafeOutputsConfig{
				DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{}},
				NoOp:             &NoOpConfig{},
			},
			expectedTools: []string{"dispatch_workflow", "noop"},
		},
		{
			name: "empty repository dispatch tools fall back to generic tool name",
			safeOutputs: &SafeOutputsConfig{
				DispatchRepository: &DispatchRepositoryConfig{Tools: map[string]*DispatchRepositoryToolConfig{}},
				NoOp:               &NoOpConfig{},
			},
			expectedTools: []string{"dispatch_repository", "noop"},
		},
		{
			name: "empty reusable workflows fall back to generic tool name",
			safeOutputs: &SafeOutputsConfig{
				CallWorkflow: &CallWorkflowConfig{Workflows: []string{}},
				NoOp:         &NoOpConfig{},
			},
			expectedTools: []string{"call_workflow", "noop"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sections := buildSafeOutputsSections(diagnosticSink{}, tt.safeOutputs, nil, nil)

			if tt.expectNil {
				assert.Nil(t, sections, "Expected nil sections for empty/nil config")
				return
			}

			require.NotNil(t, sections, "Expected non-nil sections")

			actualToolNames := extractToolNamesFromSections(t, sections)

			assert.Equal(t, tt.expectedTools, actualToolNames,
				"Tool names in <safe-output-tools> should match expected order and set")
		})
	}
}

func TestSafeOutputToolConsumers(t *testing.T) {
	t.Parallel()
	cfg := &SafeOutputsConfig{
		DispatchWorkflow: &DispatchWorkflowConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("2")},
			Workflows:            []string{"first-run", "second-run"},
		},
		NoOp: &NoOpConfig{},
	}
	data := &WorkflowData{SafeOutputs: cfg}
	assert.Equal(t, map[string]struct{}{"noop": {}}, computeEnabledToolNames(data))
	assert.ElementsMatch(t, []string{"dispatch_workflow", "first_run", "second_run", "noop"}, collectSafeOutputsManifestTools(data, false))
	assert.Equal(t, []string{"noop"}, collectSafeOutputsManifestTools(data, true))
	tools, shared := safeoutputs.SystemToolBudgets(cfg, nil)
	assert.Contains(t, tools, "first-run")
	assert.Contains(t, tools, "second-run")
	assert.NotContains(t, tools, "dispatch_workflow")
	assert.Equal(t, map[string]any{"tools": []string{"first-run", "second-run"}, "max": 2}, shared["dispatch_workflow"])
	assert.Equal(t, []string{"first-run", "second-run"}, cfg.DispatchWorkflow.Workflows)
}

func TestBuildSafeOutputsSectionsWorkflowBudgetsAreShared(t *testing.T) {
	dispatchMax := "2"
	callMax := "3"
	sections := buildSafeOutputsSections(diagnosticSink{}, &SafeOutputsConfig{
		DispatchWorkflow: &DispatchWorkflowConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{Max: &dispatchMax},
			Workflows:            []string{"first-dispatch", "second-dispatch"},
		},
		CallWorkflow: &CallWorkflowConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{Max: &callMax},
			Workflows:            []string{"first-call", "second-call"},
		},
		NoOp: &NoOpConfig{},
	}, nil, nil)

	require.NotNil(t, sections)
	content := sections[0].Content
	assert.Contains(t, content, "Tools: first_dispatch, second_dispatch, first_call, second_call, noop")
	assert.Contains(t, content, "Shared budgets: dispatch-workflow [first_dispatch, second_dispatch](max:2 total); call-workflow [first_call, second_call](max:3 total)")
	assert.NotContains(t, content, "first_dispatch(max:2)")
	assert.NotContains(t, content, "first_call(max:3)")
}

// TestBuildSafeOutputsSectionsCustomToolsConsistency verifies that every custom
// tool type registered in the runtime configuration has a corresponding entry in
// the compiled <safe-output-tools> prompt block — preventing silent drift.
func TestBuildSafeOutputsSectionsCustomToolsConsistency(t *testing.T) {
	config := &SafeOutputsConfig{
		NoOp: &NoOpConfig{},
		Jobs: map[string]*SafeJobConfig{
			"job-alpha": {Description: "Alpha job"},
			"job-beta":  {Description: "Beta job"},
		},
		Scripts: map[string]*SafeScriptConfig{
			"script-one": {Description: "Script one"},
		},
		Actions: map[string]*SafeOutputActionConfig{
			"action-x": {Description: "Action X"},
		},
		DispatchWorkflow: &DispatchWorkflowConfig{
			Workflows: []string{"dispatch-target"},
		},
		DispatchRepository: &DispatchRepositoryConfig{
			Tools: map[string]*DispatchRepositoryToolConfig{
				"repository-target": {},
			},
		},
		CallWorkflow: &CallWorkflowConfig{
			Workflows: []string{"call-target"},
		},
	}

	sections := buildSafeOutputsSections(diagnosticSink{}, config, nil, nil)
	require.NotNil(t, sections, "Expected non-nil sections")

	actualToolNames := extractToolNamesFromSections(t, sections)
	actualToolSet := make(map[string]bool, len(actualToolNames))
	for _, name := range actualToolNames {
		actualToolSet[name] = true
	}

	// Every custom job name (normalized) must appear as an exact tool identifier.
	for jobName := range config.Jobs {
		normalized := stringutil.NormalizeSafeOutputIdentifier(jobName)
		assert.True(t, actualToolSet[normalized],
			"Custom job %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", jobName, normalized)
	}

	// Every custom script name (normalized) must appear as an exact tool identifier.
	for scriptName := range config.Scripts {
		normalized := stringutil.NormalizeSafeOutputIdentifier(scriptName)
		assert.True(t, actualToolSet[normalized],
			"Custom script %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", scriptName, normalized)
	}

	// Every custom action name (normalized) must appear as an exact tool identifier.
	for actionName := range config.Actions {
		normalized := stringutil.NormalizeSafeOutputIdentifier(actionName)
		assert.True(t, actualToolSet[normalized],
			"Custom action %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", actionName, normalized)
	}

	for _, workflowName := range config.DispatchWorkflow.Workflows {
		normalized := stringutil.NormalizeSafeOutputIdentifier(workflowName)
		assert.True(t, actualToolSet[normalized],
			"Dispatch workflow %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", workflowName, normalized)
	}
	assert.NotContains(t, actualToolSet, "dispatch_workflow",
		"The untyped dispatch_workflow tool should not appear when typed workflow tools are configured")

	for _, toolName := range sliceutil.SortedKeys(config.DispatchRepository.Tools) {
		normalized := stringutil.NormalizeSafeOutputIdentifier(toolName)
		assert.True(t, actualToolSet[normalized],
			"Dispatch repository tool %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", toolName, normalized)
	}
	assert.NotContains(t, actualToolSet, "dispatch_repository",
		"The generic dispatch_repository tool should not appear when typed repository tools are configured")

	for _, workflowName := range config.CallWorkflow.Workflows {
		normalized := stringutil.NormalizeSafeOutputIdentifier(workflowName)
		assert.True(t, actualToolSet[normalized],
			"Call workflow %q (normalized: %q) should appear as an exact tool identifier in <safe-output-tools>", workflowName, normalized)
	}
	assert.NotContains(t, actualToolSet, "call_workflow",
		"The generic call_workflow tool should not appear when typed workflow tools are configured")
}

// TestBuildSafeOutputsSectionsMaxExpressionExtraction verifies that ${{ }} expressions
// in safe-output max: values are extracted to GH_AW_* env vars and replaced with
// __GH_AW_*__ placeholders in the <safe-output-tools> prompt block.
// This prevents ${{ }} from appearing in the run: heredoc, which is subject to the
// GitHub Actions 21KB expression-size limit (regression guard for gh-aw#21158).
func TestBuildSafeOutputsSectionsMaxExpressionExtraction(t *testing.T) {
	maxExpr := "${{ inputs.review-comment-max }}"
	sections := buildSafeOutputsSections(diagnosticSink{}, &SafeOutputsConfig{
		CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{
				Max: &maxExpr,
			},
		},
		NoOp: &NoOpConfig{},
	}, nil, nil)

	require.NotNil(t, sections, "Expected non-nil sections")

	// Find the opening <safe-output-tools> section
	var openingSection *PromptSection
	for i := range sections {
		if !sections[i].IsFile && strings.HasPrefix(sections[i].Content, "<safe-output-tools>") {
			openingSection = &sections[i]
			break
		}
	}
	require.NotNil(t, openingSection, "Expected to find <safe-output-tools> opening section")

	// The raw ${{ }} expression must NOT appear in the content (would hit the 21KB limit)
	assert.NotContains(t, openingSection.Content, "${{",
		"${{ }} expressions must not appear in the tools content (triggers 21KB expression-size limit)")

	// A __GH_AW_*__ placeholder must appear instead
	assert.Contains(t, openingSection.Content, "__GH_AW_",
		"A __GH_AW_*__ placeholder should replace the ${{ }} expression")

	// The EnvVars map must have an entry mapping the placeholder key to the original expression
	require.NotEmpty(t, openingSection.EnvVars,
		"EnvVars must be populated so the substitution step can resolve the placeholder")

	var foundExpr bool
	for _, v := range openingSection.EnvVars {
		if v == "${{ inputs.review-comment-max }}" {
			foundExpr = true
			break
		}
	}
	assert.True(t, foundExpr, "EnvVars must contain the original ${{ inputs.review-comment-max }} expression")
}

func TestBuildSafeOutputsSections_IncludesCommentMemoryPromptFile(t *testing.T) {
	sections := buildSafeOutputsSections(diagnosticSink{}, nil, &CommentMemoryConfig{}, nil)

	require.NotNil(t, sections, "Expected non-nil sections")

	found := false
	for _, section := range sections {
		if section.IsFile && section.Content == safeOutputsCommentMemoryFile {
			found = true
			break
		}
	}

	assert.True(t, found, "Expected comment-memory guidance file to be included when comment_memory is enabled")

	for _, section := range sections {
		if !section.IsFile {
			assert.NotContains(t, section.Content, "comment_memory", "comment_memory should not be exposed as an agent tool when file-based sync is enabled")
		}
	}
}

func TestBuildSafeOutputsSections_IncludesSteerPromptFile(t *testing.T) {
	sections := buildSafeOutputsSections(diagnosticSink{}, &SafeOutputsConfig{
		Steer: true,
	}, nil, nil)

	require.NotNil(t, sections, "Expected non-nil sections")

	found := false
	for _, section := range sections {
		if section.IsFile && section.Content == safeOutputsSteeringIssueFile {
			found = true
			break
		}
	}

	assert.True(t, found, "Expected steering issue guidance file to be included when steering is enabled")
}

func TestBuildSafeOutputsSectionsLedgerTools(t *testing.T) {
	for _, tt := range []struct {
		name     string
		ledgers  []LedgerConfig
		expected []string
	}{
		{name: "table", ledgers: []LedgerConfig{{Name: "history", Type: "table", Key: "run_id"}}, expected: []string{"ledger_append"}},
		{name: "log", ledgers: []LedgerConfig{{Name: "history", Type: "log"}}, expected: []string{"ledger_append"}},
		{name: "set", ledgers: []LedgerConfig{{Name: "history", Type: "set"}}, expected: []string{"ledger_append"}},
		{name: "counter", ledgers: []LedgerConfig{{Name: "history", Type: "counter"}}, expected: []string{"ledger_append"}},
		{name: "map", ledgers: []LedgerConfig{{Name: "cache", Type: "map"}}, expected: []string{"ledger_map_delete", "ledger_map_put"}},
		{name: "notes", ledgers: []LedgerConfig{{Name: "notes", Type: "notes"}}, expected: []string{"ledger_note_add", "ledger_note_vote"}},
		{name: "mixed", ledgers: []LedgerConfig{{Name: "history"}, {Name: "cache", Type: "map"}, {Name: "other-cache", Type: "map"}}, expected: []string{"ledger_append", "ledger_map_delete", "ledger_map_put"}},
		{name: "compaction enabled", ledgers: []LedgerConfig{{Name: "history", Compaction: &LedgerCompactionConfig{}}}, expected: []string{"ledger_append", "ledger_request_compaction"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := &LedgerToolConfig{Ledgers: tt.ledgers}
			sections := buildSafeOutputsSections(diagnosticSink{}, nil, nil, config)
			require.Equal(t, tt.expected, extractToolNamesFromSections(t, sections))

			for _, safeOutputs := range []*SafeOutputsConfig{nil, {NoOp: &NoOpConfig{}}} {
				data := &WorkflowData{SafeOutputs: safeOutputs, Tools: &ToolsConfig{Memory: memory.Config{Ledger: config}}}
				names := extractToolNamesFromSections(t, NewCompiler().standaloneSteps().collectPromptSections(data))
				require.Subset(t, names, tt.expected)
				assert.ElementsMatch(t, names, collectSafeOutputsManifestTools(data))
				for _, tool := range tt.expected {
					assert.True(t, promptToolAvailable(data, promptToolRequirement{server: "safeoutputs", tool: tool}, EngineCapabilities{}))
				}
			}
		})
	}
}

// the list of tool names in the order they appear, stripping any max-budget annotations
// (e.g. "noop(max:5)" → "noop").
func extractToolNamesFromSections(t *testing.T, sections []PromptSection) []string {
	t.Helper()

	var toolsLine string
	for _, section := range sections {
		if !section.IsFile && strings.HasPrefix(section.Content, "<safe-output-tools>") {
			toolsLine = section.Content
			break
		}
	}

	require.NotEmpty(t, toolsLine, "Expected to find <safe-output-tools> opening section")

	lines := strings.Split(toolsLine, "\n")
	require.GreaterOrEqual(t, len(lines), 2, "Expected at least two lines in tools section")

	toolsListLine := lines[1]
	require.True(t, strings.HasPrefix(toolsListLine, "Tools: "),
		"Second line should start with 'Tools: ', got: %q", toolsListLine)
	toolsList := strings.TrimPrefix(toolsListLine, "Tools: ")
	toolEntries := strings.Split(toolsList, ", ")

	names := make([]string, 0, len(toolEntries))
	for _, entry := range toolEntries {
		// Strip optional budget annotation: "noop(max:5)" → "noop"
		if name, _, found := strings.Cut(entry, "("); found {
			names = append(names, name)
		} else {
			names = append(names, entry)
		}
	}
	return names
}
