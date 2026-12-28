//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestGetWorkflowIDFromPath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		expected string
	}{
		{
			name:     "simple filename",
			path:     "ai-moderator.md",
			expected: "ai-moderator",
		},
		{
			name:     "full path",
			path:     "/home/user/workflows/test-workflow.md",
			expected: "test-workflow",
		},
		{
			name:     "filename with multiple dots",
			path:     "/path/to/workflow.test.md",
			expected: "workflow.test",
		},
		{
			name:     "relative path",
			path:     ".github/workflows/daily-fact.md",
			expected: "daily-fact",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := GetWorkflowIDFromPath(tt.path)
			if result != tt.expected {
				t.Errorf("GetWorkflowIDFromPath(%q) = %q, want %q", tt.path, result, tt.expected)
			}
		})
	}
}

func TestSanitizeWorkflowIDForCacheKey(t *testing.T) {
	tests := []struct {
		name       string
		workflowID string
		expected   string
	}{
		{
			name:       "smoke-copilot with hyphens",
			workflowID: "smoke-copilot",
			expected:   "smokecopilot",
		},
		{
			name:       "Smoke-Copilot with capital letters",
			workflowID: "Smoke-Copilot",
			expected:   "smokecopilot",
		},
		{
			name:       "multiple hyphens",
			workflowID: "daily-code-metrics",
			expected:   "dailycodemetrics",
		},
		{
			name:       "no hyphens",
			workflowID: "simple",
			expected:   "simple",
		},
		{
			name:       "uppercase no hyphens",
			workflowID: "SIMPLE",
			expected:   "simple",
		},
		{
			name:       "mixed case with many hyphens",
			workflowID: "Test-Workflow-With-Many-Parts",
			expected:   "testworkflowwithmanyparts",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeWorkflowIDForCacheKey(tt.workflowID)
			if result != tt.expected {
				t.Errorf("SanitizeWorkflowIDForCacheKey(%q) = %q, want %q", tt.workflowID, result, tt.expected)
			}
		})
	}
}

// TestBuildJobsAndValidate tests the buildJobsAndValidate helper function
func TestBuildJobsAndValidate(t *testing.T) {
	tests := []struct {
		name        string
		setupData   func() *WorkflowData
		shouldError bool
		errorMsg    string
	}{
		{
			name: "successful build and validation",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test Workflow",
					Triggers:    TriggerSummary{YAML: "on:\n  push:"},
					Permissions: permissions.NewContentsRead(),
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Prompt:   PromptConfig{MarkdownContent: "Test content"},
					Document: WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
				}
			},
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := tt.setupData()

			jobs := NewJobManager()
			err := compiler.buildJobsAndValidate(jobs, data, jobInputs{engineBinding: compiler.engines, markdownPath: "test.md"})

			if tt.shouldError && err == nil {
				t.Errorf("buildJobsAndValidate() expected error but got none")
			}
			if !tt.shouldError && err != nil {
				t.Errorf("buildJobsAndValidate() unexpected error: %v", err)
			}
			if tt.shouldError && err != nil && tt.errorMsg != "" {
				if !strings.Contains(err.Error(), tt.errorMsg) {
					t.Errorf("buildJobsAndValidate() error = %v, want error containing %q", err, tt.errorMsg)
				}
			}

			if _, ok := jobs.GetJob("agent"); !tt.shouldError && !ok {
				t.Error("buildJobsAndValidate() did not populate the supplied graph")
			}
		})
	}
}

// TestGenerateWorkflowHeader tests the generateWorkflowHeader helper function
func TestGenerateWorkflowHeader(t *testing.T) {
	tests := []struct {
		name        string
		data        *WorkflowData
		expectInStr []string
		notInStr    []string
	}{
		{
			name: "header with description",
			data: &WorkflowData{
				Description: "This is a test workflow",
				Source:      "test.md",
			},
			expectInStr: []string{
				"# This is a test workflow",
				"# Source: test.md",
			},
		},
		{
			name: "header with multiline description",
			data: &WorkflowData{
				Description: "Line 1\nLine 2\nLine 3",
				Source:      "test.md",
			},
			expectInStr: []string{
				"# Line 1",
				"# Line 2",
				"# Line 3",
			},
		},
		{
			name: "header with ANSI codes stripped",
			data: &WorkflowData{
				Description: "Text with \x1b[31mred\x1b[0m color",
				Source:      "path/to/\x1b[32mfile.md\x1b[0m",
			},
			expectInStr: []string{
				"# Text with red color",
				"# Source: path/to/file.md",
			},
			// Note: We don't check notInStr for ANSI codes here because
			// strings.Contains with literal escape sequences in test code
			// can be unreliable. The expectInStr check verifies correct output.
		},
		{
			name: "header with imports and includes",
			data: &WorkflowData{
				Document: WorkflowDocument{ImportedFiles: []string{"import1.md", "import2.md"}, IncludedFiles: []string{"include1.md"}},
			},
			expectInStr: []string{
				"# Resolved workflow manifest:",
				"#   Imports:",
				"#     - import1.md",
				"#     - import2.md",
				"#   Includes:",
				"#     - include1.md",
			},
		},
		{
			name: "header with stop-time",
			data: &WorkflowData{
				Triggers: TriggerSummary{RunGating: rungating.Resolved{StopAfter: "2026-12-31T23:59:59Z"}},
			},
			expectInStr: []string{
				"# Effective stop-time: 2026-12-31T23:59:59Z",
			},
		},
		{
			name: "header with manual-approval",
			data: &WorkflowData{
				Triggers: TriggerSummary{RunGating: rungating.Resolved{ManualApproval: "production"}},
			},
			expectInStr: []string{
				"# Manual approval required: environment 'production'",
			},
		},
		{
			name: "header with env sources from main and import",
			data: &WorkflowData{
				Env: WorkflowEnv{
					Sources: map[string]string{
						"MAIN_VAR":     "(main workflow)",
						"IMPORTED_VAR": ".github/shared/target.md",
					},
				},
			},
			expectInStr: []string{
				"# Frontmatter env variables:",
				"#   - IMPORTED_VAR: .github/shared/target.md",
				"#   - MAIN_VAR: (main workflow)",
			},
		},
		{
			name:        "minimal header",
			data:        &WorkflowData{},
			expectInStr: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			var yaml strings.Builder

			if err := compiler.standaloneSteps().generateWorkflowHeader(&yaml, tt.data, "", "", headerInventory{}, nil); err != nil {
				t.Fatalf("generateWorkflowHeader() error = %v", err)
			}
			result := yaml.String()

			for _, expected := range tt.expectInStr {
				if !strings.Contains(result, expected) {
					t.Errorf("generateWorkflowHeader() result missing %q\nGot:\n%s", expected, result)
				}
			}

			for _, notExpected := range tt.notInStr {
				if strings.Contains(result, notExpected) {
					t.Errorf("generateWorkflowHeader() result should not contain %q\nGot:\n%s", notExpected, result)
				}
			}
		})
	}
}

func TestGenerateWorkflowHeaderIncludesMCPManifest(t *testing.T) {
	compiler := NewCompiler()
	var yaml strings.Builder

	data := &WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{
				"allowed": []any{"list_issues"},
			},
			"custom-api": map[string]any{
				"type":    "http",
				"url":     "https://api.example.test/mcp",
				"allowed": []any{"search"},
			},
		}),
	}

	if err := compiler.standaloneSteps().generateWorkflowHeader(&yaml, data, "frontmatter-hash", "", headerInventory{}, nil); err != nil {
		t.Fatalf("generateWorkflowHeader() error = %v", err)
	}

	manifest, err := lockmanifest.Extract(yaml.String())
	if err != nil {
		t.Fatalf("lockmanifest.Extract() error = %v", err)
	}
	if manifest == nil {
		t.Fatal("expected gh-aw-manifest in generated header")
	}

	expected := []lockmanifest.MCPServer{
		{Name: "custom-api", Tools: []string{"search"}},
		{Name: "github", Tools: []string{"list_issues"}},
	}
	if len(manifest.MCPServers) != len(expected) {
		t.Fatalf("MCPServers = %#v, want %#v", manifest.MCPServers, expected)
	}
	for i := range expected {
		if manifest.MCPServers[i].Name != expected[i].Name || strings.Join(manifest.MCPServers[i].Tools, ",") != strings.Join(expected[i].Tools, ",") {
			t.Fatalf("MCPServers = %#v, want %#v", manifest.MCPServers, expected)
		}
	}
}

// TestGenerateWorkflowBody tests the generateWorkflowBody helper function
func TestGenerateWorkflowBody(t *testing.T) {
	tests := []struct {
		name        string
		data        *WorkflowData
		setupJobs   func(*jobBuilder)
		expectInStr []string
	}{
		{
			name: "basic workflow body",
			data: &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers:    TriggerSummary{YAML: "on:\n  push:"},
				Concurrency: "concurrency:\n  group: test",
				RunName:     "run-name: Test Run",
			},
			expectInStr: []string{
				`name: "Test Workflow"`,
				"on:",
				"push:",
				"permissions: {}",
				"concurrency:",
				"group: test",
				"run-name: Test Run",
			},
		},
		{
			name: "workflow with env",
			data: &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers:    TriggerSummary{YAML: "on:\n  push:"},
				Env:         WorkflowEnv{YAML: "env:\n  FOO: bar"},
			},
			expectInStr: []string{
				`name: "Test Workflow"`,
				"env:",
				"FOO: bar",
			},
		},
		{
			name: "workflow with cache comment",
			data: &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers:    TriggerSummary{YAML: "on:\n  push:"},
				Cache:       "cache: true",
			},
			expectInStr: []string{
				`name: "Test Workflow"`,
				"# Cache configuration from frontmatter was processed and added to the main job steps",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			if tt.setupJobs != nil {
				tt.setupJobs(compiler)
			}

			var yaml strings.Builder
			generateWorkflowPreamble(&yaml, tt.data, tt.data.Triggers.YAML, false)
			generateWorkflowJobsBody(&yaml, tt.data.Env.YAML, tt.data.Cache, NewJobManager(), nil)
			result := yaml.String()

			for _, expected := range tt.expectInStr {
				if !strings.Contains(result, expected) {
					t.Errorf("generateWorkflowBody() result missing %q\nGot:\n%s", expected, result)
				}
			}
		})
	}
}

// TestGenerateYAMLRefactored tests the refactored generateYAML function
func TestGenerateYAMLRefactored(t *testing.T) {
	tests := []struct {
		name        string
		data        *WorkflowData
		expectInStr []string
		shouldError bool
	}{
		{
			name: "complete workflow generation",
			data: &WorkflowData{
				DisplayName: "Test Workflow",
				Description: "Test description",
				Source:      "test.md",
				Triggers:    TriggerSummary{YAML: "on:\n  push:"},
				Permissions: permissions.NewContentsRead(),
				Concurrency: "concurrency:\n  group: test",
				RunName:     "run-name: Test",
				Engine: &EngineConfig{
					ID: "copilot",
				},
				Prompt:   PromptConfig{MarkdownContent: "Test content"},
				Document: WorkflowDocument{RawMarkdown: "# Test Workflow"},
			},
			expectInStr: []string{
				"# Test description",
				"# Source: test.md",
				`name: "Test Workflow"`,
				"on:",
				"permissions: {}",
				"concurrency:",
			},
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			result, _, _, err := compiler.generateYAML(tt.data, "test.md")

			if tt.shouldError && err == nil {
				t.Errorf("generateYAML() expected error but got none")
			}
			if !tt.shouldError && err != nil {
				t.Errorf("generateYAML() unexpected error: %v", err)
			}

			if !tt.shouldError {
				for _, expected := range tt.expectInStr {
					if !strings.Contains(result, expected) {
						t.Errorf("generateYAML() result missing %q", expected)
					}
				}
			}
		})
	}
}

// TestGeneratePlaceholderSubstitutionStep tests the generatePlaceholderSubstitutionStep function
// to ensure static quoted values are not wrapped in ${{ }} but GitHub expressions are
func TestGeneratePlaceholderSubstitutionStep(t *testing.T) {
	tests := []struct {
		name        string
		mappings    []*ExpressionMapping
		expectInStr []string
		notInStr    []string
	}{
		{
			name: "static quoted values not wrapped",
			mappings: []*ExpressionMapping{
				{EnvVar: "GH_AW_CACHE_DESCRIPTION", Content: "''"},
				{EnvVar: "GH_AW_CACHE_DIR", Content: "'/tmp/gh-aw/cache-memory/'"},
			},
			expectInStr: []string{
				`GH_AW_CACHE_DESCRIPTION: ""`,
				"GH_AW_CACHE_DIR: /tmp/gh-aw/cache-memory/",
			},
			notInStr: []string{
				"${{ '' }}",
				"${{ '/tmp/gh-aw/cache-memory/' }}",
			},
		},
		{
			name: "github expressions wrapped in ${{}}}",
			mappings: []*ExpressionMapping{
				{EnvVar: "GH_AW_GITHUB_REPOSITORY", Content: "github.repository"},
				{EnvVar: "GH_AW_GITHUB_ACTOR", Content: "github.actor"},
			},
			expectInStr: []string{
				"GH_AW_GITHUB_REPOSITORY: ${{ github.repository }}",
				"GH_AW_GITHUB_ACTOR: ${{ github.actor }}",
			},
		},
		{
			name: "mixed static and expression values",
			mappings: []*ExpressionMapping{
				{EnvVar: "STATIC_VALUE", Content: "'hello'"},
				{EnvVar: "EXPRESSION_VALUE", Content: "github.event.issue.number"},
				{EnvVar: "EMPTY_STATIC", Content: "''"},
			},
			expectInStr: []string{
				"STATIC_VALUE: hello",
				"EXPRESSION_VALUE: ${{ github.event.issue.number }}",
				`EMPTY_STATIC: ""`,
			},
			notInStr: []string{
				"${{ 'hello' }}",
				"${{ '' }}",
			},
		},
		{
			name: "double-quoted static values",
			mappings: []*ExpressionMapping{
				{EnvVar: "DOUBLE_QUOTED", Content: `"value"`},
			},
			expectInStr: []string{
				`DOUBLE_QUOTED: value`,
			},
			notInStr: []string{
				`${{ "value" }}`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder
			generatePlaceholderSubstitutionStep(&yaml, tt.mappings, "      ", nil)
			result := yaml.String()

			for _, expected := range tt.expectInStr {
				if !strings.Contains(result, expected) {
					t.Errorf("Result missing expected string %q\nGot:\n%s", expected, result)
				}
			}

			for _, notExpected := range tt.notInStr {
				if strings.Contains(result, notExpected) {
					t.Errorf("Result should not contain %q\nGot:\n%s", notExpected, result)
				}
			}
		})
	}
}
