//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProtectedSessionCaptureRejectsEvals(t *testing.T) {
	dir := t.TempDir()
	engineYAML := "---\nengine:\n  id: protected-evals\n  display-name: Protected evals\n  behaviors:\n" +
		"    log-parser: |\n      function parseLog() { return { markdown: '', logEntries: [] }; }\n" +
		"    execution:\n      command-name: recorder\n      protected-session-capture: true\n---\nProtected engine.\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "engine.md"), []byte(engineYAML), 0o600))

	rejected := filepath.Join(dir, "protected-with-evals.md")
	require.NoError(t, os.WriteFile(rejected, []byte(
		"---\non: workflow_dispatch\nengine:\n  id: protected-evals\nimports: [engine.md]\nevals:\n  - id: review\n    question: Does the answer match?\n---\nDo the task.\n",
	), 0o600))
	err := NewCompiler().CompileWorkflow(rejected)
	require.ErrorContains(t, err, "engine.behaviors.execution.protected-session-capture is not supported with evals")
	assert.Contains(t, err.Error(), "protected-session-capture: false")
	assert.NoFileExists(t, strings.TrimSuffix(rejected, ".md")+".lock.yml")

	allowed := filepath.Join(dir, "protected-without-evals.md")
	require.NoError(t, os.WriteFile(allowed, []byte(
		"---\non: workflow_dispatch\nengine:\n  id: protected-evals\nimports: [engine.md]\n---\nDo the task.\n",
	), 0o600))
	require.NoError(t, NewCompiler().CompileWorkflow(allowed))

	unprotectedEngine, err := NewBehaviorDefinedEngine(&EngineDefinition{
		ID: "unprotected",
		Behaviors: &EngineBehaviorDefinition{
			Execution: &EngineExecutionDefinition{ProtectedSessionCapture: false},
			LogParser: `function parseLog() { return { markdown: "", logEntries: [] }; }`,
		},
	})
	require.NoError(t, err)
	require.NoError(t, validateProtectedSessionCaptureEvals(unprotectedEngine, evals.Config{
		Questions: []evals.Question{{ID: "review", Question: "Does the answer match?"}},
	}))
}

// TestBuildInitialWorkflowData_BasicFields tests that buildInitialWorkflowData correctly populates basic fields
func TestBuildInitialWorkflowData_BasicFields(t *testing.T) {
	compiler := NewCompiler()

	// Mock frontmatter result
	frontmatterResult := &parser.FrontmatterResult{
		Frontmatter:      map[string]any{"description": "Test workflow", "metadata": map[string]any{"docs": "https://docs.example.com/test-workflow"}, "source": "test-source"},
		FrontmatterLines: []string{"description: Test workflow", "metadata:", "  docs: https://docs.example.com/test-workflow", "source: test-source"},
		Markdown:         "# Test\n\nContent",
	}

	// Mock tools processing result
	toolsResult := &toolsProcessingResult{
		workflowName: "Test Workflow",
		parsedFrontmatter: &FrontmatterConfig{
			Name:        "Test Frontmatter Name",
			Description: "Test workflow",
			Source:      "test-source",
			TrackerID:   "TRACKER-123",
		},
		importedMarkdown:     "Imported content",
		importPaths:          []string{"/path/to/import"},
		mainWorkflowMarkdown: "Main markdown",
		allIncludedFiles:     []string{"/file1", "/file2"},
		markdownContent:      "Full markdown content",
		tools:                map[string]any{"bash": []string{"echo"}},
		runtimes:             runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Version: "18"}}},
		toolsTimeout:         "300",
		toolsStartupTimeout:  "60",
		needsTextOutput:      true,
		safeOutputs:          &SafeOutputsConfig{},
	}

	// Mock engine setup result
	engineSetup := &engineSetupResult{
		agenticEngine: NewCopilotEngine(),
		engineSetting: "copilot",
		engineConfig:  &EngineConfig{ID: "copilot"},
		networkSlice:  NetworkPermissions{Allowed: []string{"defaults"}},
		importsResult: &parser.ImportsResult{
			ImportedFiles:   []string{"/imported/file"},
			ImportInputs:    map[string]any{"test": map[string]any{"key": "value"}},
			AgentFile:       "agent.md",
			AgentImportSpec: "agent.md",
		},
	}

	// Call buildInitialWorkflowData
	workflowData, err := compiler.buildInitialWorkflowData(frontmatterResult, &resolutionResults{tools: toolsResult, engine: engineSetup, features: &settingsFeatures{}, prompt: PromptConfig{}})
	require.NoError(t, err)

	// Verify all fields are populated correctly
	assert.Equal(t, "Test Workflow", workflowData.DisplayName)
	assert.Equal(t, "Test Frontmatter Name", workflowData.Name)
	assert.Equal(t, "Test workflow", workflowData.Description)
	assert.Equal(t, "test-source", workflowData.Source)
	assert.Equal(t, "TRACKER-123", workflowData.TrackerID)
	assert.Equal(t, []string{"/imported/file"}, workflowData.Document.ImportedFiles)
	assert.Equal(t, "Imported content", workflowData.Prompt.ImportedMarkdown)
	assert.Equal(t, []string{"/path/to/import"}, workflowData.Prompt.ImportPaths)
	assert.Equal(t, "Main markdown", workflowData.Prompt.MainWorkflowMarkdown)
	assert.Equal(t, []string{"/file1", "/file2"}, workflowData.Document.IncludedFiles)
	assert.Equal(t, "Full markdown content", workflowData.Prompt.MarkdownContent)
	assert.Equal(t, "copilot", ResolveEngineID(workflowData))
	assert.NotNil(t, workflowData.Engine)
	assert.NotNil(t, workflowData.Tools)
	assert.Equal(t, []string{"defaults"}, workflowData.Network.Allowed)
	assert.True(t, workflowData.Sandbox.Configured())
	assert.Equal(t, "300", workflowData.EffectiveTools().ResolvedTimeout)
	assert.Equal(t, "60", workflowData.EffectiveTools().ResolvedStartupTimeout)
	assert.True(t, workflowData.NeedsTextOutput)
	assert.Equal(t, "agent.md", workflowData.AgentFile)
}

// TestBuildInitialWorkflowData_EmptyFields tests buildInitialWorkflowData with minimal/empty fields
func TestBuildInitialWorkflowData_EmptyFields(t *testing.T) {
	compiler := NewCompiler()

	frontmatterResult := &parser.FrontmatterResult{
		Frontmatter:      map[string]any{},
		FrontmatterLines: []string{},
	}

	toolsResult := &toolsProcessingResult{
		tools:             map[string]any{},
		parsedFrontmatter: &FrontmatterConfig{},
	}

	engineSetup := &engineSetupResult{
		agenticEngine: NewCopilotEngine(),
		engineSetting: "copilot",
		engineConfig:  &EngineConfig{},
		networkSlice:  NetworkPermissions{},
		importsResult: &parser.ImportsResult{},
	}

	workflowData, err := compiler.buildInitialWorkflowData(frontmatterResult, &resolutionResults{tools: toolsResult, engine: engineSetup, features: &settingsFeatures{}, prompt: PromptConfig{}})
	require.NoError(t, err)

	// Should not panic and should create valid structure
	assert.NotNil(t, workflowData)
	assert.Empty(t, workflowData.DisplayName)
	assert.Empty(t, workflowData.Description)
	assert.Empty(t, workflowData.TimeoutMinutes)
	assert.Empty(t, workflowData.Document.ImportedFiles)
}

// TestExtractYAMLSections_AllSections tests extraction of all YAML sections
func TestExtractYAMLSections_AllSections(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"on": map[string]any{
			"push": map[string]any{
				"branches": []string{"main"},
			},
		},
		"permissions": map[string]any{
			"contents": "read",
			"issues":   "write",
		},
		"network": map[string]any{
			"allowed": []string{"github.com"},
		},
		"concurrency": map[string]any{
			"group":              "ci-${{ github.ref }}",
			"cancel-in-progress": true,
		},
		"run-name":    "Test Run ${{ github.run_id }}",
		"env":         map[string]any{"NODE_ENV": "production"},
		"features":    map[string]any{"mcp-scripts": true},
		"if":          "github.event_name == 'push'",
		"runs-on":     "ubuntu-latest",
		"environment": "production",
		"container":   "node:18",
		"cache": []any{
			map[string]any{
				"key":  "${{ runner.os }}-node",
				"path": "node_modules",
			},
		},
	}

	workflowData.Concurrency, workflowData.ConcurrencyJobDiscriminator, workflowData.RunName = compiler.extractYAMLSections(frontmatter, workflowData.Concurrency)
	env, _, err := mergeWorkflowEnv(frontmatter, nil)
	require.NoError(t, err)
	jobs, err := resolveJobSettings(&compiler.report, frontmatter, &parser.ImportsResult{})
	require.NoError(t, err)

	// Verify all sections were extracted
	assert.NotEmpty(t, jobs.Permissions)
	assert.Contains(t, jobs.Permissions.RenderToYAML(), "contents")
	assert.NotEmpty(t, workflowData.Concurrency)
	assert.Contains(t, workflowData.Concurrency, "group")
	assert.NotEmpty(t, workflowData.RunName)
	assert.Contains(t, workflowData.RunName, "Test Run")
	assert.NotEmpty(t, env.YAML)
	assert.Contains(t, env.YAML, "NODE_ENV")
	assert.NotEmpty(t, jobs.RunsOn)
	assert.Contains(t, jobs.RunsOn, "ubuntu-latest")
	assert.NotEmpty(t, jobs.Environment)
	assert.Contains(t, jobs.Environment, "production")
	assert.NotEmpty(t, jobs.Container)
	assert.Contains(t, jobs.Container, "node:18")
	assert.NotEmpty(t, jobs.Cache)
	assert.Contains(t, jobs.Cache, "runner.os")
}

// TestExtractYAMLSections_MissingSections tests extraction when sections are missing
func TestExtractYAMLSections_MissingSections(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	// Empty frontmatter
	frontmatter := map[string]any{}

	workflowData.Concurrency, workflowData.ConcurrencyJobDiscriminator, workflowData.RunName = compiler.extractYAMLSections(frontmatter, workflowData.Concurrency)
	env, _, err := mergeWorkflowEnv(frontmatter, nil)
	require.NoError(t, err)
	jobs, err := resolveJobSettings(&compiler.report, frontmatter, &parser.ImportsResult{})
	require.NoError(t, err)

	// All fields should be empty strings when not present
	assert.Empty(t, jobs.Permissions)
	assert.Empty(t, workflowData.Concurrency)
	assert.Empty(t, workflowData.RunName)
	assert.Empty(t, env.YAML)
	assert.Empty(t, jobs.RunsOn)
	assert.Empty(t, jobs.Environment)
	assert.Empty(t, jobs.Container)
	assert.Empty(t, jobs.Cache)
}

func TestExtractYAMLSections_EmptyRunsOnSlimTreatedAsUnset(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name  string
		value any
	}{
		{
			name:  "empty string",
			value: "",
		},
		{
			name:  "empty array",
			value: []any{},
		},
		{
			name:  "empty object",
			value: map[string]any{},
		},
		{
			name:  "object with empty group and labels",
			value: map[string]any{"group": "", "labels": []any{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			frontmatter := map[string]any{
				"runs-on-slim": tt.value,
			}

			jobs, err := resolveJobSettings(&compiler.report, frontmatter, &parser.ImportsResult{})
			require.NoError(t, err)

			assert.Empty(t, jobs.RunsOnSlim)
		})
	}
}

// TestExtractYAMLSections_NonEmptyRunsOnSlimRenderedSnippet pins the rendered
// snippet format that extractYAMLSections stores in WorkflowData.RunsOnSlim for
// non-empty values. Downstream helpers (indentYAMLLines, formatRunsOnSnippetForInlineValue)
// depend on these exact forms, so changes to the rendering path are intentional.
func TestExtractYAMLSections_NonEmptyRunsOnSlimRenderedSnippet(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name            string
		value           any
		expectedSnippet string
	}{
		{
			name:            "string value produces plain string snippet",
			value:           "self-hosted",
			expectedSnippet: "runs-on: self-hosted",
		},
		{
			// Array branch uses standard yaml.Marshal (no DefaultMarshalOptions),
			// which produces zero-indented list items.
			name:            "array value produces zero-indented list snippet",
			value:           []any{"self-hosted", "ubuntu2404"},
			expectedSnippet: "runs-on:\n- self-hosted\n- ubuntu2404",
		},
		{
			// Object branch uses DefaultMarshalOptions (yaml.Indent(2)), so
			// map continuation lines carry exactly 2-space indentation.
			// formatRunsOnSnippetForInlineValue's TrimPrefix("  ") and
			// indentYAMLLines rely on this exact form.
			name: "group+labels object produces 2-space-indented map snippet",
			value: map[string]any{
				"group":  "runner-group",
				"labels": []any{"ubuntu2404", "x64"},
			},
			expectedSnippet: "runs-on:\n  group: runner-group\n  labels:\n  - ubuntu2404\n  - x64",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			frontmatter := map[string]any{
				"runs-on-slim": tt.value,
			}

			jobs, err := resolveJobSettings(&compiler.report, frontmatter, &parser.ImportsResult{})
			require.NoError(t, err)

			assert.Equal(t, tt.expectedSnippet, jobs.RunsOnSlim)
		})
	}
}

func TestValidateWorkflowEngineSettings_PreservesLegacyErrorOrder(t *testing.T) {
	compiler := NewCompiler()
	compiler.strictMode = true

	workflowData := &WorkflowData{
		Runtimes: runtimes.Resolved{RunInstallScripts: true},
		Engine: &EngineConfig{
			HarnessScript: "invalid/path.js",
		},
	}

	err := compiler.newEngineResolution().validateWorkflowEngineSettings("workflow.md", workflowData)
	require.Error(t, err)
	require.ErrorContains(t, err, "workflow.md: strict mode: run-install-scripts: true is set")
	assert.NotContains(t, err.Error(), "engine.harness")
}

func TestValidateWorkflowEngineSettings_LSPRequiresCopilot(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{
		Engine: &EngineConfig{ID: "codex"},
		Tools: &ToolsConfig{LSP: lsp.Resolved{AgentServers: map[string]LSPServerConfig{
			"go": {
				Command: "gopls",
				Args:    []string{"serve"},
				FileExtensions: map[string]string{
					".go": "go",
				},
			},
		}}},
	}

	err := compiler.newEngineResolution().validateWorkflowEngineSettings("workflow.md", workflowData)
	require.Error(t, err)
	require.ErrorContains(t, err, "workflow.md: lsp is currently only supported for engine: copilot")
}

func TestResolveObservability_MergesResourceAttributesWithMainPrecedence(t *testing.T) {
	frontmatter := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"shared.key":    "from-main",
					"main.only.key": "main-value",
				},
			},
		},
	}
	importedFM := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"shared.key":      "from-import",
					"import.only.key": "import-value",
				},
			},
		},
	}

	workflowData := &WorkflowData{}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "shared/otlp.md", Frontmatter: importedFM},
		},
	}

	resolvedObservability, resolveErr := resolveObservability(frontmatter, importsResult)
	require.NoError(t, resolveErr)
	workflowData.Observability = resolvedObservability

	assert.Equal(t, map[string]string{
		"shared.key":      "from-main",
		"main.only.key":   "main-value",
		"import.only.key": "import-value",
	}, workflowData.Observability.ResourceAttributes)
	assert.Equal(t, map[string]any{
		"shared.key":    "from-main",
		"main.only.key": "main-value",
	}, frontmatter["observability"].(map[string]any)["otlp"].(map[string]any)["resource-attributes"])
}

func TestResolveObservabilityResolvesRootMetadataReferences(t *testing.T) {
	mainFM := map[string]any{
		"metadata": map[string]any{
			"version":  "root-version",
			"category": "automation",
		},
	}
	importedFM := map[string]any{
		"metadata": map[string]any{"version": "import-version"},
		"observability": map[string]any{
			"otlp": map[string]any{
				"attributes": map[string]any{
					"catalogue.version": "${{ github.aw.metadata.version }}",
				},
				"resource-attributes": map[string]any{
					"catalogue.category": "${{ github.aw.metadata.category }}",
				},
			},
		},
	}

	workflowData := &WorkflowData{}
	ctx := &workflowBuildContext{
		cleanPath:   "workflow.md",
		frontmatter: &parser.FrontmatterResult{Frontmatter: mainFM},
		engineSetup: &engineSetupResult{
			importsResult: &parser.ImportsResult{
				Frontmatters: []parser.ImportedFrontmatter{
					{Path: "shared/otlp.md", Frontmatter: importedFM},
				},
			},
		},
		workflowData: workflowData,
	}
	features, err := resolveSettingsFeatures(mainFM, ctx.engineSetup.importsResult, nil)
	require.NoError(t, err)
	workflowData.Observability = features.Observability
	workflowData.Env, workflowData.Network = resolveOTLPConfig(workflowData)

	assert.Equal(t, map[string]string{"catalogue.version": "root-version"}, workflowData.Observability.Attributes)
	assert.Equal(t, map[string]string{"catalogue.category": "automation"}, workflowData.Observability.ResourceAttributes)
	assert.Contains(t, workflowData.Env.YAML, `"catalogue.version":"root-version"`)
	assert.Contains(t, workflowData.Env.YAML, "catalogue.category=automation")
	// Neither main nor imported parser frontmatter maps were mutated.
	assert.NotContains(t, mainFM, "observability")
	assert.Equal(t, "${{ github.aw.metadata.version }}", importedFM["observability"].(map[string]any)["otlp"].(map[string]any)["attributes"].(map[string]any)["catalogue.version"])
}

func TestMergeWorkflowEnv_MainWorkflowWinsEnvSources(t *testing.T) {

	frontmatter := map[string]any{
		"env": map[string]any{
			"MAIN_ONLY": "1",
			"BOTH":      "3",
		},
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:        "imports/shared.md",
				Frontmatter: map[string]any{"env": map[string]any{"IMPORT_ONLY": "2"}},
			},
			{
				Path:        "imports/overridden.md",
				Frontmatter: map[string]any{"env": map[string]any{"BOTH": "0"}},
			},
		},
	}

	env, _, err := mergeWorkflowEnv(frontmatter, importsResult)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"MAIN_ONLY":   "(main workflow)",
		"IMPORT_ONLY": "imports/shared.md",
		"BOTH":        "(main workflow)",
	}, env.Sources)
}

func TestMergeWorkflowEnv_MainOnlyEnvSourcesTracksPresentKeys(t *testing.T) {

	frontmatter := map[string]any{
		"env": map[string]any{
			"FOO": "1",
			"BAR": "2",
		},
	}

	env, _, err := mergeWorkflowEnv(frontmatter, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"FOO": "(main workflow)",
		"BAR": "(main workflow)",
	}, env.Sources)
}

func TestMergeWorkflowEnv_InlinesImportedEnvReferences(t *testing.T) {

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/control.md",
				Frontmatter: map[string]any{
					"env": map[string]any{
						"REVIEW_OUTPUT_REPO": "${{ github.event.inputs.safe_output_repo || vars.CENTRAL_AGENTIC_OPS_REVIEW_REPO || '' }}",
						"SAFE_OUTPUT_REPO":   "${{ (github.event.inputs.safe_output_mode || vars.CENTRAL_AGENTIC_OPS_MODE || 'preview') == 'review' && env.REVIEW_OUTPUT_REPO || '' }}",
					},
				},
			},
		},
	}

	env, _, err := mergeWorkflowEnv(map[string]any{}, importsResult)
	require.NoError(t, err)
	assert.Contains(t, env.YAML, "SAFE_OUTPUT_REPO: ${{ (github.event.inputs.safe_output_mode || vars.CENTRAL_AGENTIC_OPS_MODE || 'preview') == 'review' && (github.event.inputs.safe_output_repo || vars.CENTRAL_AGENTIC_OPS_REVIEW_REPO || '') || '' }}")
	assert.NotContains(t, env.YAML, "env.REVIEW_OUTPUT_REPO")
	assert.Equal(t, "shared/control.md", env.Sources["SAFE_OUTPUT_REPO"])
}

// TestProcessAndMergeSteps_NoSteps tests merging with no steps
func TestProcessAndMergeSteps_NoSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "steps")
	require.NoError(t, err)

	// CustomSteps should be empty when no steps are defined
	assert.Empty(t, steps)
}

// TestProcessAndMergeSteps_MainStepsOnly tests merging with only main workflow steps
func TestProcessAndMergeSteps_MainStepsOnly(t *testing.T) {
	tmpDir := testutil.TempDir(t, "steps-main-only")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"steps": []any{
			map[string]any{
				"name": "Test step",
				"run":  "echo 'test'",
			},
		},
	}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "steps")
	require.NoError(t, err)

	// CustomSteps should contain the main workflow steps
	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Test step")
	assert.Contains(t, testSection(t, "steps", steps), "echo 'test'")
}

// TestProcessAndMergeSteps_WithImportedSteps tests step merging with imported steps
func TestProcessAndMergeSteps_WithImportedSteps(t *testing.T) {
	tmpDir := testutil.TempDir(t, "steps-with-imports")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"steps": []any{
			map[string]any{
				"name": "Main step",
				"run":  "echo 'main'",
			},
		},
	}

	importedSteps := []any{
		map[string]any{
			"name": "Imported step",
			"run":  "echo 'imported'",
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "shared.md", Frontmatter: map[string]any{"steps": importedSteps}},
		},
	}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "steps")
	require.NoError(t, err)

	// CustomSteps should contain both imported and main steps
	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Imported step")
	assert.Contains(t, testSection(t, "steps", steps), "Main step")

	// Imported step should come before main step
	importedIndex := strings.Index(testSection(t, "steps", steps), "Imported step")
	mainIndex := strings.Index(testSection(t, "steps", steps), "Main step")
	assert.Less(t, importedIndex, mainIndex, "Imported steps should come before main steps")
}

// TestProcessAndMergeSteps_WithCopilotSetupSteps tests step merging with copilot-setup steps
func TestProcessAndMergeSteps_WithCopilotSetupSteps(t *testing.T) {
	tmpDir := testutil.TempDir(t, "steps-copilot-setup")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"steps": []any{
			map[string]any{
				"name": "Main step",
				"run":  "echo 'main'",
			},
		},
	}

	copilotSetupSteps := []any{
		map[string]any{
			"name": "Setup Copilot",
			"run":  "echo 'setup'",
		},
	}

	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{Path: "copilot-setup-steps.yml", IsCopilotSetupSteps: true, SetupSteps: copilotSetupSteps},
		},
	}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "steps")
	require.NoError(t, err)

	// CustomSteps should contain both copilot-setup and main steps
	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Setup Copilot")
	assert.Contains(t, testSection(t, "steps", steps), "Main step")

	// Copilot setup should come before main step
	setupIndex := strings.Index(testSection(t, "steps", steps), "Setup Copilot")
	mainIndex := strings.Index(testSection(t, "steps", steps), "Main step")
	assert.Less(t, setupIndex, mainIndex, "Copilot setup steps should come before main steps")
}

// TestProcessAndMergePostSteps_NoPostSteps tests merging with no post-steps
func TestProcessAndMergePostSteps_NoPostSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "post-steps")
	require.NoError(t, err)

	assert.Empty(t, steps)
}

// TestProcessAndMergePostSteps_WithPostSteps tests merging with post-steps defined
func TestProcessAndMergePostSteps_WithPostSteps(t *testing.T) {
	tmpDir := testutil.TempDir(t, "post-steps-defined")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"post-steps": []any{
			map[string]any{
				"name": "Cleanup",
				"run":  "echo 'cleanup'",
			},
			map[string]any{
				"name": "Upload logs",
				"run":  "echo 'upload'",
			},
		},
	}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "post-steps")
	require.NoError(t, err)

	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Cleanup")
	assert.Contains(t, testSection(t, "steps", steps), "Upload logs")
}

// TestProcessAndMergePostSteps_WithImportedPostSteps tests that imported post-steps are appended
func TestProcessAndMergePostSteps_WithImportedPostSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"post-steps": []any{
			map[string]any{"name": "Main post step", "run": "echo 'main'"},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"post-steps": []any{
						map[string]any{"name": "Imported post step", "run": "echo 'imported'"},
					},
				},
			},
		},
	}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "post-steps")
	require.NoError(t, err)

	assert.Contains(t, testSection(t, "steps", steps), "Main post step")
	assert.Contains(t, testSection(t, "steps", steps), "Imported post step")

	// Main workflow's post-steps should come before imported ones
	mainIdx := strings.Index(testSection(t, "steps", steps), "Main post step")
	importedIdx := strings.Index(testSection(t, "steps", steps), "Imported post step")
	assert.Less(t, mainIdx, importedIdx, "Main post-steps should come before imported ones")
}

// TestProcessAndMergePreSteps_NoPreSteps tests merging with no pre-steps
func TestProcessAndMergePreSteps_NoPreSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-steps")
	require.NoError(t, err)

	assert.Empty(t, steps)
}

// TestProcessAndMergePreSteps_WithPreSteps tests merging with pre-steps defined
func TestProcessAndMergePreSteps_WithPreSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"pre-steps": []any{
			map[string]any{"name": "Mint token", "run": "echo 'minting'"},
		},
	}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-steps")
	require.NoError(t, err)

	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Mint token")
}

// TestProcessAndMergePreSteps_WithImportedPreSteps tests that imported pre-steps are prepended
func TestProcessAndMergePreSteps_WithImportedPreSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"pre-steps": []any{
			map[string]any{"name": "Main pre step", "run": "echo 'main'"},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"pre-steps": []any{
						map[string]any{"name": "Imported pre step", "run": "echo 'imported'"},
					},
				},
			},
		},
	}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-steps")
	require.NoError(t, err)

	assert.Contains(t, testSection(t, "steps", steps), "Main pre step")
	assert.Contains(t, testSection(t, "steps", steps), "Imported pre step")

	// Imported pre-steps should come before the main workflow's pre-steps
	importedIdx := strings.Index(testSection(t, "steps", steps), "Imported pre step")
	mainIdx := strings.Index(testSection(t, "steps", steps), "Main pre step")
	assert.Less(t, importedIdx, mainIdx, "Imported pre-steps should come before main pre-steps")
}

// TestProcessAndMergePreAgentSteps_NoPreAgentSteps tests merging with no pre-agent-steps
func TestProcessAndMergePreAgentSteps_NoPreAgentSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-agent-steps")
	require.NoError(t, err)

	assert.Empty(t, steps)
}

// TestProcessAndMergePreAgentSteps_WithPreAgentSteps tests merging with pre-agent-steps defined
func TestProcessAndMergePreAgentSteps_WithPreAgentSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"pre-agent-steps": []any{
			map[string]any{"name": "Prepare final context", "run": "echo 'prepare'"},
		},
	}
	importsResult := &parser.ImportsResult{}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-agent-steps")
	require.NoError(t, err)

	assert.NotEmpty(t, steps)
	assert.Contains(t, testSection(t, "steps", steps), "Prepare final context")
}

// TestProcessAndMergePreAgentSteps_WithImportedPreAgentSteps tests that imported pre-agent-steps are prepended
func TestProcessAndMergePreAgentSteps_WithImportedPreAgentSteps(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"pre-agent-steps": []any{
			map[string]any{"name": "Main pre-agent step", "run": "echo 'main'"},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"pre-agent-steps": []any{
						map[string]any{"name": "Imported pre-agent step", "run": "echo 'imported'"},
					},
				},
			},
		},
	}

	steps, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "pre-agent-steps")
	require.NoError(t, err)

	assert.Contains(t, testSection(t, "steps", steps), "Main pre-agent step")
	assert.Contains(t, testSection(t, "steps", steps), "Imported pre-agent step")

	importedIdx := strings.Index(testSection(t, "steps", steps), "Imported pre-agent step")
	mainIdx := strings.Index(testSection(t, "steps", steps), "Main pre-agent step")
	assert.Less(t, importedIdx, mainIdx, "Imported pre-agent-steps should come before main pre-agent-steps")
}

// TestProcessAndMergeServices_NoServices tests processAndMergeServices with no services
func TestProcessAndMergeServices_NoServices(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{}

	services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)

	assert.Empty(t, services)
}

// TestProcessAndMergeServices_MainServicesOnly tests processAndMergeServices with only main workflow services
func TestProcessAndMergeServices_MainServicesOnly(t *testing.T) {
	compiler := NewCompiler()

	frontmatter := map[string]any{
		"services": map[string]any{
			"postgres": map[string]any{
				"image": "postgres:14",
				"env": map[string]any{
					"POSTGRES_PASSWORD": "postgres",
				},
			},
		},
	}
	importsResult := &parser.ImportsResult{}

	services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)

	assert.NotEmpty(t, services)
	assert.Contains(t, services, "postgres")
	assert.Contains(t, services, "postgres:14")
}

// TestProcessAndMergeServices_WithImportedServices tests service merging with imported services
func TestProcessAndMergeServices_WithImportedServices(t *testing.T) {
	compiler := NewCompiler()

	frontmatter := map[string]any{
		"services": map[string]any{
			"postgres": map[string]any{
				"image": "postgres:14",
			},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:     "shared/services.md",
				Sequence: 1,
				Frontmatter: map[string]any{
					"services": map[string]any{
						"redis": map[string]any{
							"image": "redis:7",
						},
						"postgres": map[string]any{
							"image": "postgres:13", // Should be overridden by main
						},
					},
				},
			},
		},
	}

	services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)

	assert.NotEmpty(t, services)
	// Main workflow postgres should take precedence
	assert.Contains(t, services, "postgres:14")
	assert.NotContains(t, services, "postgres:13")
	// Imported redis should be included
	assert.Contains(t, services, "redis")
}

// TestProcessAndMergeServices_ImportedServicesOnly tests processAndMergeServices with only imported services
func TestProcessAndMergeServices_ImportedServicesOnly(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{} // No main services

	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path:     "db.yml",
				Sequence: 1,
				Services: map[string]any{
					"redis": map[string]any{
						"image": "redis:7",
					},
				},
			},
		},
	}

	services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)

	assert.NotEmpty(t, services)
	assert.Contains(t, services, "redis")
	assert.Contains(t, services, "redis:7")
}

// TestMergeJobsFromImports_NoImportedJobs tests mergeJobsFromImports with no imported jobs
func TestMergeJobsFromImports_NoImportedJobs(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"steps": []any{
				map[string]any{"run": "echo test"},
			},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, nil)
	require.NoError(t, err)

	assert.Equal(t, mainJobs, result)
	assert.Len(t, result, 1)
}

// TestMergeJobsFromImports_EmptyImports tests mergeJobsFromImports with empty imports
func TestMergeJobsFromImports_EmptyImports(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{"runs-on": "ubuntu-latest"},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, &parser.ImportsResult{})
	require.NoError(t, err)

	assert.Equal(t, mainJobs, result)
	assert.Len(t, result, 1)
}

// TestMergeJobsFromImports_ImportedJobsOnly tests merging with only imported jobs
func TestMergeJobsFromImports_ImportedJobsOnly(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{}
	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path: "ci.yml",
				Jobs: map[string]any{
					"imported-job": map[string]any{
						"runs-on": "ubuntu-latest",
						"steps":   []any{map[string]any{"run": "echo imported"}},
					},
				},
			},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	assert.Contains(t, result, "imported-job")
}

// TestMergeJobsFromImports_MainJobTakesPrecedence tests that main jobs override imported jobs
func TestMergeJobsFromImports_MainJobTakesPrecedence(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"steps": []any{
				map[string]any{"run": "echo main"},
			},
		},
	}

	// Imported job with same name "test"
	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path: "ci.yml",
				Jobs: map[string]any{
					"test": map[string]any{
						"runs-on": "macos-latest",
						"steps":   []any{map[string]any{"run": "echo imported"}},
					},
				},
			},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	assert.Contains(t, result, "test")

	// Main job should be preserved
	testJob := result["test"].(map[string]any)
	assert.Equal(t, "ubuntu-latest", testJob["runs-on"])
}

// TestMergeJobsFromImports_MergesPreStepsOnConflict tests deterministic merging of
// jobs.<job-id>.pre-steps when main and imported workflows define the same job.
func TestMergeJobsFromImports_MergesPreStepsOnConflict(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"pre-steps": []any{
				map[string]any{"name": "main pre", "run": "echo main"},
			},
			"steps": []any{
				map[string]any{"run": "echo main job"},
			},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"test": map[string]any{
							"runs-on":   "macos-latest",
							"pre-steps": []any{map[string]any{"name": "import pre", "run": "echo import"}},
							"steps":     []any{map[string]any{"run": "echo imported job"}},
						},
					},
				},
			},
		},
	}
	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	testJob := result["test"].(map[string]any)

	// Main job fields still take precedence.
	assert.Equal(t, "ubuntu-latest", testJob["runs-on"])

	preSteps, ok := testJob["pre-steps"].([]any)
	require.True(t, ok, "Expected merged pre-steps array")
	require.Len(t, preSteps, 2, "Expected imported+main pre-steps to be merged")

	first := preSteps[0].(map[string]any)
	second := preSteps[1].(map[string]any)
	assert.Equal(t, "import pre", first["name"], "Imported pre-steps should run first")
	assert.Equal(t, "main pre", second["name"], "Main workflow pre-steps should run after imported pre-steps")
}

// TestMergeJobsFromImports_MergesSetupStepsOnConflict tests deterministic merging of
// jobs.<job-id>.setup-steps when main and imported workflows define the same job.
func TestMergeJobsFromImports_MergesSetupStepsOnConflict(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"setup-steps": []any{
				map[string]any{"name": "main setup", "run": "echo main"},
			},
			"steps": []any{
				map[string]any{"run": "echo main job"},
			},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"test": map[string]any{
							"runs-on":     "macos-latest",
							"setup-steps": []any{map[string]any{"name": "import setup", "run": "echo import"}},
							"steps":       []any{map[string]any{"run": "echo imported job"}},
						},
					},
				},
			},
		},
	}
	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	testJob := result["test"].(map[string]any)

	// Main job fields still take precedence.
	assert.Equal(t, "ubuntu-latest", testJob["runs-on"])

	setupSteps, ok := testJob["setup-steps"].([]any)
	require.True(t, ok, "Expected merged setup-steps array")
	require.Len(t, setupSteps, 2, "Expected imported+main setup-steps to be merged")

	first := setupSteps[0].(map[string]any)
	second := setupSteps[1].(map[string]any)
	assert.Equal(t, "import setup", first["name"], "Imported setup-steps should run first")
	assert.Equal(t, "main setup", second["name"], "Main workflow setup-steps should run after imported setup-steps")
}

func TestMergeJobsFromImports_MergesSetupAndPreStepsIndependentlyOnConflict(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"setup-steps": []any{
				map[string]any{"name": "main setup", "run": "echo main"},
			},
			"pre-steps": []any{
				map[string]any{"name": "main pre", "run": "echo main pre"},
			},
			"steps": []any{
				map[string]any{"run": "echo main job"},
			},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"test": map[string]any{
							"runs-on":     "macos-latest",
							"setup-steps": []any{map[string]any{"name": "import setup", "run": "echo import setup"}},
							"pre-steps":   []any{map[string]any{"name": "import pre", "run": "echo import pre"}},
							"steps":       []any{map[string]any{"run": "echo imported job"}},
						},
					},
				},
			},
		},
	}
	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	testJob := result["test"].(map[string]any)

	setupSteps, ok := testJob["setup-steps"].([]any)
	require.True(t, ok, "Expected merged setup-steps array")
	require.Len(t, setupSteps, 2, "Expected imported+main setup-steps to be merged")

	preSteps, ok := testJob["pre-steps"].([]any)
	require.True(t, ok, "Expected merged pre-steps array")
	require.Len(t, preSteps, 2, "Expected imported+main pre-steps to be merged")

	first := setupSteps[0].(map[string]any)
	second := setupSteps[1].(map[string]any)
	assert.Equal(t, "import setup", first["name"], "Imported setup-steps should run first")
	assert.Equal(t, "main setup", second["name"], "Main workflow setup-steps should run after imported setup-steps")

	firstPre := preSteps[0].(map[string]any)
	secondPre := preSteps[1].(map[string]any)
	assert.Equal(t, "import pre", firstPre["name"], "Imported pre-steps should run first")
	assert.Equal(t, "main pre", secondPre["name"], "Main workflow pre-steps should run after imported pre-steps")
}

func TestMergeJobsFromImports_MergesActivationStepsOnConflict(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"activation": map[string]any{
			"steps": []any{
				map[string]any{"name": "main activation", "run": "echo main"},
			},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"activation": map[string]any{
							"steps": []any{map[string]any{"name": "import activation", "run": "echo import"}},
						},
					},
				},
			},
		},
	}
	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	activationJob := result["activation"].(map[string]any)

	steps, ok := activationJob["steps"].([]any)
	require.True(t, ok, "Expected merged activation steps array")
	require.Len(t, steps, 2, "Expected imported+main activation steps to be merged")

	first := steps[0].(map[string]any)
	second := steps[1].(map[string]any)
	assert.Equal(t, "import activation", first["name"], "Imported activation steps should run first")
	assert.Equal(t, "main activation", second["name"], "Main workflow activation steps should run after imported activation steps")
}

func TestMergeJobsFromImports_DoesNotMergeRegularStepsForCustomJobConflict(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{
			"runs-on": "ubuntu-latest",
			"steps": []any{
				map[string]any{"name": "main", "run": "echo main"},
			},
		},
	}

	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path: "ci.yml",
				Jobs: map[string]any{
					"test": map[string]any{
						"runs-on": "macos-latest",
						"steps":   []any{map[string]any{"name": "import", "run": "echo import"}},
					},
				},
			},
		},
	}
	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	testJob := result["test"].(map[string]any)
	steps, ok := testJob["steps"].([]any)
	require.True(t, ok, "Expected main custom job steps array")
	require.Len(t, steps, 1, "Custom job conflicts should preserve main regular steps")
	assert.Equal(t, "main", steps[0].(map[string]any)["name"])
}

// TestMergeJobsFromImports_MultipleImportedJobs tests merging multiple imported jobs
func TestMergeJobsFromImports_MultipleImportedJobs(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"main-job": map[string]any{"runs-on": "ubuntu-latest"},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:        "a.md",
				Sequence:    1,
				Frontmatter: map[string]any{"jobs": map[string]any{"imported-1": map[string]any{"runs-on": "ubuntu-latest"}}},
			},
		},
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path:     "b.yml",
				Sequence: 2,
				Jobs:     map[string]any{"imported-2": map[string]any{"runs-on": "macos-latest"}},
			},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 3)
	assert.Contains(t, result, "main-job")
	assert.Contains(t, result, "imported-1")
	assert.Contains(t, result, "imported-2")
}

// TestMergeJobsFromImports_SkipsNonMapJobsSection tests skipping non-map Markdown jobs sections
func TestMergeJobsFromImports_SkipsNonMapJobsSection(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"test": map[string]any{"runs-on": "ubuntu-latest"},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "bad.md", Frontmatter: map[string]any{"jobs": "not-a-map"}},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 1)
	assert.Contains(t, result, "test")
}

// TestMergeJobsFromImports_EmptyEntries tests handling of empty job entries across imports
func TestMergeJobsFromImports_EmptyEntries(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "empty.md", Sequence: 1, Frontmatter: map[string]any{}},
			{Path: "one.md", Sequence: 2, Frontmatter: map[string]any{"jobs": map[string]any{"job-1": map[string]any{"runs-on": "ubuntu-latest"}}}},
		},
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{Path: "copilot-setup-steps.yml", Sequence: 3, IsCopilotSetupSteps: true},
			{Path: "two.yml", Sequence: 4, Jobs: map[string]any{"job-2": map[string]any{"runs-on": "macos-latest"}}},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 2)
	assert.Contains(t, result, "job-1")
	assert.Contains(t, result, "job-2")
}

func TestResolveSafeOutputsBeforeAssembly(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{WorkflowID: "triage"}
	imports := &parser.ImportsResult{Frontmatters: []parser.ImportedFrontmatter{
		{Frontmatter: map[string]any{"safe-outputs": map[string]any{"create-pull-request": map[string]any{}}}},
	}}
	result, err := compiler.resolveSafeOutputs(data, t.TempDir(), "", imports, nil)
	require.NoError(t, err)
	require.Nil(t, data.SafeOutputs)
	require.NotNil(t, result.config)
	assert.NotNil(t, result.config.CreatePullRequests)
	assert.NotNil(t, result.config.ThreatDetection)
	assert.Nil(t, result.config.CreateIssues)

	local := compiler.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{"add-comment": map[string]any{}}})
	combined, err := compiler.resolveSafeOutputs(data, t.TempDir(), "", imports, local)
	require.NoError(t, err)
	require.NotNil(t, combined.config)
	assert.NotNil(t, combined.config.AddComments)
	assert.NotNil(t, combined.config.CreatePullRequests)
	assert.Nil(t, combined.config.CreateIssues)

	defaults, err := compiler.resolveSafeOutputs(data, t.TempDir(), "", nil, nil)
	require.NoError(t, err)
	require.Nil(t, data.SafeOutputs)
	require.NotNil(t, defaults.config.CreateIssues)
	assert.Equal(t, "[triage]", defaults.config.CreateIssues.TitlePrefix)
}

// TestExtractAdditionalConfigurations_WithSafeOutputs tests safe-outputs extraction
func TestExtractAdditionalConfigurations_WithSafeOutputs(t *testing.T) {
	tmpDir := testutil.TempDir(t, "safe-outputs-config")
	compiler := NewCompiler()

	safeOutputs := &SafeOutputsConfig{
		CreateIssues: &CreateIssuesConfig{},
		AddComments:  &AddCommentsConfig{},
	}

	workflowData := &WorkflowData{}
	importsResult := &parser.ImportsResult{}

	result, err := compiler.resolveSafeOutputs(workflowData, tmpDir, "# Test\\n\\nContent", importsResult, safeOutputs)
	require.NoError(t, err)
	assert.NotNil(t, result.config)
	assert.Equal(t, safeOutputs, result.config)
}

func TestResolveAgentStepsWithMergedJobs(t *testing.T) {
	compiler := NewCompiler()

	frontmatter := map[string]any{
		"jobs": map[string]any{
			"main-job": map[string]any{"runs-on": "ubuntu-latest"},
		},
		"steps": []any{map[string]any{"run": "echo main"}},
	}

	workflowData := &WorkflowData{}

	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path: "ci.yml",
				Jobs: map[string]any{
					"imported-job": map[string]any{"runs-on": "macos-latest"},
					"agent":        map[string]any{"setup-steps": []any{map[string]any{"run": "echo setup"}}},
				},
			},
		},
	}

	result, err := compiler.resolveAgentSteps(stepBuildContext(frontmatter, workflowData, importsResult))
	require.NoError(t, err)
	require.Nil(t, workflowData.Jobs)
	require.Nil(t, workflowData.Steps)
	workflowData = assembleWorkflow(*workflowData, authoredChoice(workflowData), &resolvedSections{steps: result, triggers: &triggerResult{summary: workflowData.Triggers}, defaults: &resolvedDefaults{tools: workflowData.Tools, outputs: workflowData.SafeOutputs}})
	steps, err := workflowData.AgentJobSteps()
	require.NoError(t, err)
	require.Len(t, steps, 2)
	assert.Equal(t, "echo setup", steps[0].Fields["run"])
	assert.Equal(t, "echo main", steps[1].Fields["run"])
	assert.Len(t, workflowData.Jobs, 3)
	assert.Contains(t, workflowData.Jobs, "main-job")
	assert.Contains(t, workflowData.Jobs, "imported-job")
}

func TestTriggerResultPreservesSourceAndConditionOrder(t *testing.T) {
	fm := map[string]any{"on": map[string]any{
		"pull_request": map[string]any{"draft": false, "types": []any{"opened"}},
	}}
	data := &WorkflowData{Triggers: triggers.Summarize(fm), If: "github.actor != 'bot'"}
	data.Triggers.YAML = "on:\n  # Keep this comment\n  pull_request:"
	result, err := NewCompiler().processOnSectionAndFilters(fm, data, "review.md", &triggerResult{summary: data.Triggers, condition: data.If})
	require.NoError(t, err)
	assert.False(t, result.commandGenerated)
	assert.Equal(t, data.Triggers.YAML, result.summary.YAML)
	assert.Equal(t, "github.actor != 'bot'", data.If)
	assert.Regexp(t, `github.actor.*pull_request\.draft.*head\.repo.*pull_request\.stack`, result.condition)
}

// TestProcessOnSectionAndFilters_BasicFilters tests processOnSectionAndFilters with basic configuration
func TestProcessOnSectionAndFilters_BasicFilters(t *testing.T) {
	tmpDir := testutil.TempDir(t, "on-filters")
	compiler := NewCompiler()

	onMap := map[string]any{
		"pull_request": map[string]any{
			"types": []string{"opened", "synchronize"},
		},
	}
	frontmatter := map[string]any{"on": onMap}

	workflowData := &WorkflowData{
		Tools:    NewTools(map[string]any{}),
		Triggers: triggers.Summarize(frontmatter),
	}

	testFile := filepath.Join(tmpDir, "test-workflow.md")
	_, err := compiler.processOnSectionAndFilters(frontmatter, workflowData, testFile, &triggerResult{summary: workflowData.Triggers, condition: workflowData.If})

	require.NoError(t, err)
	// Basic validation that processing succeeded
	assert.NotNil(t, workflowData)
}

// TestProcessOnSectionAndFilters_DraftFilter tests draft filter application
func TestProcessOnSectionAndFilters_DraftFilter(t *testing.T) {
	tmpDir := testutil.TempDir(t, "draft-filter")
	compiler := NewCompiler()

	onMap := map[string]any{
		"pull_request": map[string]any{
			"types": []string{"opened"},
			"draft": false,
		},
	}
	frontmatter := map[string]any{"on": onMap}

	workflowData := &WorkflowData{
		Tools:    NewTools(map[string]any{}),
		Triggers: triggers.Summarize(frontmatter),
	}

	testFile := filepath.Join(tmpDir, "draft-workflow.md")
	_, err := compiler.processOnSectionAndFilters(frontmatter, workflowData, testFile, &triggerResult{summary: workflowData.Triggers, condition: workflowData.If})

	require.NoError(t, err)
	// Verify draft filter was processed
	assert.NotNil(t, workflowData)
}

// TestProcessOnSectionAndFilters_LabelFilter tests label filter application
func TestProcessOnSectionAndFilters_LabelFilter(t *testing.T) {
	tmpDir := testutil.TempDir(t, "label-filter")
	compiler := NewCompiler()

	onMap := map[string]any{
		"issues": map[string]any{
			"types":  []string{"labeled"},
			"labels": []string{"bug", "enhancement"},
		},
	}
	frontmatter := map[string]any{"on": onMap}

	workflowData := &WorkflowData{
		Tools:    NewTools(map[string]any{}),
		Triggers: triggers.Summarize(frontmatter),
	}

	testFile := filepath.Join(tmpDir, "label-workflow.md")
	_, err := compiler.processOnSectionAndFilters(frontmatter, workflowData, testFile, &triggerResult{summary: workflowData.Triggers, condition: workflowData.If})

	require.NoError(t, err)
	assert.NotNil(t, workflowData)
}

// TestProcessOnSectionAndFilters_ForkFilter tests fork filter application
func TestProcessOnSectionAndFilters_ForkFilter(t *testing.T) {
	tmpDir := testutil.TempDir(t, "fork-filter")
	compiler := NewCompiler()

	onMap := map[string]any{
		"pull_request": map[string]any{
			"types": []string{"opened"},
			"forks": "ignore",
		},
	}
	frontmatter := map[string]any{"on": onMap}

	workflowData := &WorkflowData{
		Tools:    NewTools(map[string]any{}),
		Triggers: triggers.Summarize(frontmatter),
	}

	testFile := filepath.Join(tmpDir, "fork-workflow.md")
	_, err := compiler.processOnSectionAndFilters(frontmatter, workflowData, testFile, &triggerResult{summary: workflowData.Triggers, condition: workflowData.If})

	require.NoError(t, err)
	assert.NotNil(t, workflowData)
}

// TestParseWorkflowFile_PhaseExecutionOrder tests that ParseWorkflowFile executes phases in correct order
func TestParseWorkflowFile_PhaseExecutionOrder(t *testing.T) {
	tmpDir := testutil.TempDir(t, "phase-order")

	// Create a complete workflow file
	testContent := `---
on: push
engine: copilot
permissions:
  contents: read
---

# Test Workflow

This tests phase execution order.
`

	testFile := filepath.Join(tmpDir, "phase-test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.NoError(t, err)
	require.NotNil(t, workflowData)

	// Verify all phases completed successfully by checking resulting data
	assert.NotEmpty(t, workflowData.Prompt.MarkdownContent, "Markdown should be processed")
	assert.NotEmpty(t, ResolveEngineID(workflowData), "Engine should be set")
	assert.NotNil(t, workflowData.Tools, "Tools should be initialized")
	assert.NotEmpty(t, workflowData.Network.Allowed, "Network permissions should be set")
	assert.NotEmpty(t, workflowData.Permissions, "Permissions should be extracted")
}

// TestParseWorkflowFile_ErrorPropagation tests error propagation through phases
func TestParseWorkflowFile_ErrorPropagation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "error-propagation")

	tests := []struct {
		name        string
		content     string
		expectError string
	}{
		{
			name: "invalid frontmatter",
			content: `---
on: [invalid: yaml
---

# Workflow
`,
			expectError: "sequence end token", // Check for actual YAML error message instead of "parse frontmatter"
		},
		{
			name: "no markdown content for main workflow",
			content: `---
on: push
engine: copilot
---
`,
			expectError: "markdown content",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testFile := filepath.Join(tmpDir, tt.name+".md")
			require.NoError(t, os.WriteFile(testFile, []byte(tt.content), 0644))

			compiler := NewCompiler()
			workflowData, err := compiler.ParseWorkflowFile(testFile)

			require.Error(t, err, "Should error for %s", tt.name)
			assert.Nil(t, workflowData)
			if tt.expectError != "" {
				require.ErrorContains(t, err, tt.expectError)
			}
		})
	}
}

// TestParseWorkflowFile_WorkflowIDGeneration tests WorkflowID generation from file path
func TestParseWorkflowFile_WorkflowIDGeneration(t *testing.T) {
	tmpDir := testutil.TempDir(t, "workflow-id")

	tests := []struct {
		filename       string
		expectedPrefix string
	}{
		{
			filename:       "my-workflow.md",
			expectedPrefix: "my-workflow",
		},
		{
			filename:       "test_workflow_with_underscores.md",
			expectedPrefix: "test_workflow_with_underscores",
		},
		{
			filename:       "simple.md",
			expectedPrefix: "simple",
		},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			testContent := `---
on: push
engine: copilot
---

# Test Workflow
`
			testFile := filepath.Join(tmpDir, tt.filename)
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()
			workflowData, err := compiler.ParseWorkflowFile(testFile)

			require.NoError(t, err)
			require.NotNil(t, workflowData)
			assert.Equal(t, tt.expectedPrefix, workflowData.WorkflowID,
				"WorkflowID should be derived from filename without .md extension")
		})
	}
}

// TestParseWorkflowFile_PhaseDataFlow tests that data flows correctly between phases
func TestParseWorkflowFile_PhaseDataFlow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "phase-data-flow")

	testContent := `---
on: push
engine: copilot
name: Phase Test Workflow
description: Tests phase data flow
source: test-source
strict: false
tools:
  bash: ["echo", "ls"]
  github:
    allowed: [list_issues]
permissions:
  contents: read
  issues: read
network:
  allowed:
    - github.com
timeout-minutes: 45
---

# Phase Test Workflow

Test content with ${{ steps.sanitized.outputs.text }} usage.
`

	testFile := filepath.Join(tmpDir, "phase-flow.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.NoError(t, err)
	require.NotNil(t, workflowData)

	// Verify data from frontmatter phase
	assert.Equal(t, "Phase Test Workflow", workflowData.Name)
	assert.Equal(t, "Tests phase data flow", workflowData.Description)
	assert.Equal(t, "test-source", workflowData.Source)

	// Verify data from engine setup phase
	assert.Equal(t, "copilot", ResolveEngineID(workflowData))
	assert.NotNil(t, workflowData.Engine)
	assert.Contains(t, workflowData.Network.Allowed, "github.com")

	// Verify data from tools processing phase
	assert.NotNil(t, workflowData.Tools)
	assert.NotNil(t, workflowData.Tools)
	assert.True(t, workflowData.NeedsTextOutput)
	assert.NotEmpty(t, workflowData.Prompt.MarkdownContent)

	// Verify data from YAML extraction phase
	assert.NotEmpty(t, workflowData.Permissions)
	assert.Contains(t, workflowData.Permissions.RenderToYAML(), "contents")
	assert.Equal(t, "timeout-minutes: 45", workflowData.TimeoutMinutes)

	// Verify WorkflowID was generated
	assert.Equal(t, "phase-flow", workflowData.WorkflowID)
}

// TestParseWorkflowFile_BashToolValidationBeforeDefaults tests bash validation occurs before defaults
func TestParseWorkflowFile_BashToolValidationBeforeDefaults(t *testing.T) {
	tmpDir := testutil.TempDir(t, "bash-validation")

	// Test that bash validation happens before applyDefaults
	testContent := `---
on: push
engine: copilot
tools:
  bash: []
  cli-proxy: false
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "bash-test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	// Empty bash array should be valid (nil bash would be converted to defaults)
	require.NoError(t, err)
	require.NotNil(t, workflowData)
}

// TestParseWorkflowFile_CompleteWorkflowWithAllSections tests a workflow with all possible sections
func TestParseWorkflowFile_CompleteWorkflowWithAllSections(t *testing.T) {
	tmpDir := testutil.TempDir(t, "complete-workflow")

	testContent := `---
name: Complete Workflow
description: Test all sections
source: complete-test
on:
  push:
    branches: [main]
  pull_request:
    types: [opened, synchronize]
    draft: false
  roles:
    - admin
    - maintainer
  bots:
    - copilot
    - dependabot
permissions:
  contents: read
  issues: read
network:
  allowed:
    - defaults
concurrency: test-concurrency
run-name: Test Run
env:
  TEST_VAR: value
features:
  test-feature: true
if: github.actor != 'bot'
timeout-minutes: 30
runs-on: ubuntu-latest
environment: production
container:
  image: node:18
cache:
  key: test-cache
  path: ~/.npm
services:
  postgres:
    image: postgres:14
    env:
      POSTGRES_PASSWORD: postgres
engine: copilot
steps:
  - name: Custom step
    run: echo "test"
post-steps:
  - name: Cleanup
    run: echo "cleanup"
jobs:
  custom-job:
    runs-on: ubuntu-latest
    steps:
      - run: echo "custom"
---

# Complete Workflow

This workflow tests all sections.
`

	testFile := filepath.Join(tmpDir, "complete.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.NoError(t, err)
	require.NotNil(t, workflowData)

	// Verify all sections were processed
	assert.Equal(t, "Complete Workflow", workflowData.Name)
	assert.Equal(t, "Test all sections", workflowData.Description)
	assert.Equal(t, "complete-test", workflowData.Source)
	assert.Equal(t, "copilot", ResolveEngineID(workflowData))
	assert.NotEmpty(t, workflowData.Triggers.YAML)
	assert.NotEmpty(t, workflowData.Permissions)
	assert.True(t, workflowData.Network.ExplicitlyDefined)
	assert.NotEmpty(t, workflowData.Concurrency)
	assert.NotEmpty(t, workflowData.RunName)
	assert.NotEmpty(t, workflowData.Env.YAML)
	assert.NotEmpty(t, workflowData.WorkflowPolicy.Features)
	assert.NotEmpty(t, workflowData.If)
	assert.NotEmpty(t, workflowData.TimeoutMinutes)
	assert.NotEmpty(t, workflowData.RunsOn)
	assert.NotEmpty(t, workflowData.Environment)
	assert.NotEmpty(t, workflowData.Container)
	assert.NotEmpty(t, workflowData.Cache)
	assert.NotEmpty(t, workflowData.Steps)
	assert.NotEmpty(t, workflowData.PostSteps)
	assert.NotEmpty(t, workflowData.Services)
	assert.NotEmpty(t, workflowData.Triggers.TriggerAccess.Roles)
	assert.NotEmpty(t, workflowData.Triggers.TriggerAccess.Bots)
	assert.NotEmpty(t, workflowData.Jobs)
	assert.NotEmpty(t, workflowData.Network.Allowed)
	assert.NotNil(t, workflowData.Tools)
}

// TestParseWorkflowFile_ErrorPropagationFromEngineSetup tests error propagation from engine setup phase
func TestParseWorkflowFile_ErrorPropagationFromEngineSetup(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-error")

	testContent := `---
on: push
engine: invalid-engine-that-does-not-exist
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "invalid-engine.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.Error(t, err, "Should error with invalid engine")
	assert.Nil(t, workflowData)
	require.ErrorContains(t, err, "invalid-engine-that-does-not-exist")
}

// TestParseWorkflowFile_ErrorPropagationFromToolsProcessing tests error propagation from tools phase
func TestParseWorkflowFile_ErrorPropagationFromToolsProcessing(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-error")

	// Create main workflow with invalid tool timeout
	testContent := `---
on: push
engine: copilot
tools:
  timeout: -10
  bash: ["echo"]
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "invalid-timeout.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.Error(t, err, "Should error with invalid tools timeout")
	assert.Nil(t, workflowData)
	require.ErrorContains(t, err, "timeout")
}

// TestParseWorkflowFile_ActionCacheAndResolverSetup tests action cache and resolver are properly set
func TestParseWorkflowFile_ActionCacheAndResolverSetup(t *testing.T) {
	tmpDir := testutil.TempDir(t, "action-cache")

	testContent := `---
on: push
engine: copilot
steps:
  - uses: actions/checkout@v3
    name: Checkout
    with:
      persist-credentials: false
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "action-test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)

	require.NoError(t, err)
	require.NotNil(t, workflowData)

	// Verify action cache and resolver are initialized on the compiler
	assert.NotNil(t, compiler.GetSharedActionCache(), "ActionCache should be set on compiler")
	assert.NotNil(t, compiler.GetSharedActionResolver(), "ActionResolver should be set on compiler")
}

// TestExtractYAMLSections_PartialSections tests extraction with only some sections present
func TestExtractYAMLSections_PartialSections(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"on": map[string]any{
			"push": map[string]any{
				"branches": []string{"main"},
			},
		},
		"permissions": map[string]any{
			"contents": "read",
		},
		// Missing: network, concurrency, run-name, env, if, runs-on, environment, container, cache
	}

	workflowData.Concurrency, workflowData.ConcurrencyJobDiscriminator, workflowData.RunName = compiler.extractYAMLSections(frontmatter, workflowData.Concurrency)
	env, _, err := mergeWorkflowEnv(frontmatter, nil)
	require.NoError(t, err)
	jobs, err := resolveJobSettings(&compiler.report, frontmatter, &parser.ImportsResult{})
	require.NoError(t, err)

	// Verify present sections were extracted
	assert.NotEmpty(t, jobs.Permissions)

	// Verify missing sections are empty
	assert.Empty(t, workflowData.Concurrency)
	assert.Empty(t, workflowData.RunName)
	assert.Empty(t, env.YAML)
	assert.Empty(t, jobs.RunsOn)
	assert.Empty(t, jobs.Environment)
	assert.Empty(t, jobs.Container)
	assert.Empty(t, jobs.Cache)
}

// TestMergeJobsFromImports_PreservesJobOrder tests job merge preserves main job definitions
func TestMergeJobsFromImports_PreservesJobOrder(t *testing.T) {
	compiler := NewCompiler()

	mainJobs := map[string]any{
		"job-a": map[string]any{"runs-on": "ubuntu-latest"},
		"job-b": map[string]any{"runs-on": "ubuntu-latest"},
	}

	importsResult := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{Path: "c.yml", Sequence: 1, Jobs: map[string]any{"job-c": map[string]any{"runs-on": "ubuntu-latest"}}},
			{Path: "d.yml", Sequence: 2, Jobs: map[string]any{"job-d": map[string]any{"runs-on": "macos-latest"}}},
		},
	}

	result, err := compiler.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	assert.Len(t, result, 4)
	// Verify all jobs present
	assert.Contains(t, result, "job-a")
	assert.Contains(t, result, "job-b")
	assert.Contains(t, result, "job-c")
	assert.Contains(t, result, "job-d")
}

// TestProcessAndMergeSteps_InvalidImportedSteps tests that non-list imported steps return an error
func TestProcessAndMergeSteps_InvalidImportedSteps(t *testing.T) {
	tmpDir := testutil.TempDir(t, "invalid-imported-steps")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{
		"steps": []any{
			map[string]any{"name": "Main", "run": "echo main"},
		},
	}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "shared.md", Frontmatter: map[string]any{"steps": "invalid: [yaml"}},
		},
	}

	_, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "steps")
	require.Error(t, err, "non-list imported steps should return an error")
	require.ErrorContains(t, err, "imported steps YAML is not recognized")
}

// TestProcessAndMergePostSteps_InvalidYAML tests that non-list imported post-steps return an error
func TestProcessAndMergePostSteps_InvalidYAML(t *testing.T) {
	tmpDir := testutil.TempDir(t, "invalid-post-steps-yaml")
	compiler := NewCompiler()
	actionCache := actioncache.NewActionCache(tmpDir)
	compiler.actionCache = actionCache
	compiler.actionResolver = actioncache.NewActionResolver(actionCache)
	workflowData := &WorkflowData{}

	frontmatter := map[string]any{}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "shared.md", Frontmatter: map[string]any{"post-steps": "invalid: [yaml"}},
		},
	}

	_, err := compiler.mergeAgentSection(stepBuildContext(frontmatter, workflowData, importsResult), "post-steps")
	require.Error(t, err, "non-list imported post-steps should return an error")
	require.ErrorContains(t, err, "imported post-steps YAML is not recognized")
}

// TestProcessAndMergeServices_EmptyImportedServices tests handling of empty imported services
func TestProcessAndMergeServices_EmptyImportedServices(t *testing.T) {
	compiler := NewCompiler()

	frontmatter := map[string]any{
		"services": map[string]any{
			"postgres": map[string]any{"image": "postgres:14"},
		},
	}

	importsResult := &parser.ImportsResult{}

	services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)

	// Should only have main services
	assert.NotEmpty(t, services)
	assert.Contains(t, services, "postgres")
}

// TestBuildInitialWorkflowData_FieldMapping tests correct field mapping in buildInitialWorkflowData
func TestBuildInitialWorkflowData_FieldMapping(t *testing.T) {
	compiler := NewCompiler()

	// Test that all fields from toolsResult and engineSetup are correctly mapped
	frontmatterResult := &parser.FrontmatterResult{
		Frontmatter:      map[string]any{},
		FrontmatterLines: []string{"test: value"},
	}

	toolsResult := &toolsProcessingResult{
		workflowName: "Test Name",
		parsedFrontmatter: &FrontmatterConfig{
			Name:      "Frontmatter Name",
			TrackerID: "TRK-001",
		},
		toolsTimeout:         "500",
		toolsStartupTimeout:  "100",
		needsTextOutput:      true,
		markdownContent:      "# Content",
		importedMarkdown:     "Imported",
		mainWorkflowMarkdown: "Main",
		importPaths:          []string{"/path1", "/path2"},
		allIncludedFiles:     []string{"/file1"},
		tools:                map[string]any{"tool1": "config1"},
		runtimes:             runtimes.Resolved{Merged: map[string]runtimes.Entry{"runtime1": {Version: "v1"}}},
		safeOutputs:          &SafeOutputsConfig{},
	}

	engineSetup := &engineSetupResult{
		agenticEngine: NewCopilotEngine(),
		engineSetting: "copilot",
		engineConfig:  &EngineConfig{ID: "copilot"},
		networkSlice:  NetworkPermissions{Allowed: []string{"defaults"}},
		importsResult: &parser.ImportsResult{
			ImportedFiles: []string{"/imported1"},
			ImportInputs:  map[string]any{"input1": "value1"},
		},
	}

	workflowData, err := compiler.buildInitialWorkflowData(frontmatterResult, &resolutionResults{tools: toolsResult, engine: engineSetup, features: &settingsFeatures{}, prompt: PromptConfig{}})
	require.NoError(t, err)

	// Verify all mappings
	assert.Equal(t, "Test Name", workflowData.DisplayName)
	assert.Equal(t, "Frontmatter Name", workflowData.Name)
	assert.Equal(t, "TRK-001", workflowData.TrackerID)
	assert.Equal(t, "500", workflowData.EffectiveTools().ResolvedTimeout)
	assert.Equal(t, "100", workflowData.EffectiveTools().ResolvedStartupTimeout)
	assert.True(t, workflowData.NeedsTextOutput)
	assert.Equal(t, "# Content", workflowData.Prompt.MarkdownContent)
	assert.Equal(t, "Imported", workflowData.Prompt.ImportedMarkdown)
	assert.Equal(t, "Main", workflowData.Prompt.MainWorkflowMarkdown)
	assert.Equal(t, []string{"/path1", "/path2"}, workflowData.Prompt.ImportPaths)
	assert.Equal(t, []string{"/file1"}, workflowData.Document.IncludedFiles)
	assert.Equal(t, "copilot", ResolveEngineID(workflowData))
	assert.NotNil(t, workflowData.Tools)
	assert.Equal(t, "v1", workflowData.Runtimes.Merged["runtime1"].Version)
	assert.NotNil(t, workflowData.Engine)
	assert.Equal(t, []string{"defaults"}, workflowData.Network.Allowed)
	assert.True(t, workflowData.Sandbox.Configured())
	assert.Equal(t, []string{"/imported1"}, workflowData.Document.ImportedFiles)
	assert.NotNil(t, workflowData.Document.ImportInputs)
}

// TestExtractDispatchItemNumber tests that the item_number presence is detected
// directly from the frontmatter map rather than from re-parsing YAML strings.
func TestExtractDispatchItemNumber(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
		want        bool
	}{
		{
			name: "label trigger shorthand PR workflow has item_number",
			frontmatter: map[string]any{
				"on": map[string]any{
					"pull_request": map[string]any{"types": []any{"labeled"}},
					"workflow_dispatch": map[string]any{
						"inputs": map[string]any{
							"item_number": map[string]any{
								"description": "The number of the pull request",
								"required":    true,
								"type":        "string",
							},
						},
					},
				},
			},
			want: true,
		},
		{
			name: "label trigger shorthand issue workflow has item_number",
			frontmatter: map[string]any{
				"on": map[string]any{
					"issues": map[string]any{"types": []any{"labeled"}},
					"workflow_dispatch": map[string]any{
						"inputs": map[string]any{
							"item_number": map[string]any{
								"description": "The number of the issue",
								"required":    true,
								"type":        "string",
							},
						},
					},
				},
			},
			want: true,
		},
		{
			name: "plain workflow_dispatch without item_number",
			frontmatter: map[string]any{
				"on": map[string]any{
					"workflow_dispatch": nil,
				},
			},
			want: false,
		},
		{
			name: "workflow_dispatch with unrelated inputs does not match",
			frontmatter: map[string]any{
				"on": map[string]any{
					"workflow_dispatch": map[string]any{
						"inputs": map[string]any{
							"branch": map[string]any{"type": "string"},
						},
					},
				},
			},
			want: false,
		},
		{
			name: "no workflow_dispatch",
			frontmatter: map[string]any{
				"on": map[string]any{
					"pull_request": map[string]any{"types": []any{"opened"}},
				},
			},
			want: false,
		},
		{
			name:        "empty frontmatter",
			frontmatter: map[string]any{},
			want:        false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := triggers.Summarize(tt.frontmatter).HasDispatchItemNumber
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestExtractConcurrencyJobDiscriminator tests extraction of job-discriminator from the concurrency block
func TestExtractConcurrencyJobDiscriminator(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
		want        string
	}{
		{
			name: "job-discriminator present in concurrency object",
			frontmatter: map[string]any{
				"concurrency": map[string]any{
					"group":             "gh-aw-${{ github.workflow }}-${{ inputs.finding_id }}",
					"job-discriminator": "${{ inputs.finding_id }}",
				},
			},
			want: "${{ inputs.finding_id }}",
		},
		{
			name: "concurrency object without job-discriminator",
			frontmatter: map[string]any{
				"concurrency": map[string]any{
					"group":              "gh-aw-${{ github.workflow }}",
					"cancel-in-progress": false,
				},
			},
			want: "",
		},
		{
			name: "concurrency as string (no job-discriminator)",
			frontmatter: map[string]any{
				"concurrency": "gh-aw-${{ github.workflow }}",
			},
			want: "",
		},
		{
			name:        "no concurrency key",
			frontmatter: map[string]any{},
			want:        "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractConcurrencyJobDiscriminator(tt.frontmatter)
			assert.Equal(t, tt.want, got, "extractConcurrencyJobDiscriminator() mismatch")
		})
	}
}

// TestExtractConcurrencySection tests that job-discriminator is stripped from the serialized YAML
func TestExtractConcurrencySection(t *testing.T) {
	compiler := NewCompiler()

	t.Run("job-discriminator is stripped from serialized YAML", func(t *testing.T) {
		frontmatter := map[string]any{
			"concurrency": map[string]any{
				"group":             "gh-aw-${{ github.workflow }}-${{ inputs.finding_id }}",
				"queue":             "max",
				"job-discriminator": "${{ inputs.finding_id }}",
			},
		}
		result := compiler.extractConcurrencySection(frontmatter)
		assert.NotContains(t, result, "job-discriminator", "job-discriminator should be stripped from serialized concurrency YAML")
		assert.Contains(t, result, "group:", "group field should remain in serialized YAML")
		assert.Contains(t, result, "queue: max", "queue field should remain in serialized YAML")
		assert.Contains(t, result, "gh-aw-${{ github.workflow }}-${{ inputs.finding_id }}", "group value should be preserved")
	})

	t.Run("original frontmatter is not modified", func(t *testing.T) {
		frontmatter := map[string]any{
			"concurrency": map[string]any{
				"group":             "gh-aw-${{ github.workflow }}-${{ inputs.finding_id }}",
				"job-discriminator": "${{ inputs.finding_id }}",
			},
		}
		compiler.extractConcurrencySection(frontmatter)
		// Original frontmatter should still have job-discriminator
		concurrencyMap := frontmatter["concurrency"].(map[string]any)
		_, hasDiscriminator := concurrencyMap["job-discriminator"]
		assert.True(t, hasDiscriminator, "original frontmatter should not be modified")
	})

	t.Run("concurrency without job-discriminator passes through unchanged", func(t *testing.T) {
		frontmatter := map[string]any{
			"concurrency": map[string]any{
				"group":              "gh-aw-${{ github.workflow }}",
				"cancel-in-progress": false,
			},
		}
		result := compiler.extractConcurrencySection(frontmatter)
		assert.Contains(t, result, "group:", "group field should be present")
		assert.NotContains(t, result, "job-discriminator", "no job-discriminator should appear")
	})

	t.Run("job-discriminator only (no group) returns empty string", func(t *testing.T) {
		frontmatter := map[string]any{
			"concurrency": map[string]any{
				"job-discriminator": "${{ inputs.finding_id }}",
			},
		}
		result := compiler.extractConcurrencySection(frontmatter)
		assert.Empty(t, result, "when only job-discriminator is present the workflow-level concurrency should be empty (compiler generates defaults)")
	})
}

// TestExtractYAMLSections_ConcurrencyJobDiscriminator verifies that extractYAMLSections
// populates WorkflowData.ConcurrencyJobDiscriminator from the frontmatter.
func TestExtractYAMLSections_ConcurrencyJobDiscriminator(t *testing.T) {
	compiler := NewCompiler()

	t.Run("job-discriminator is extracted and stored", func(t *testing.T) {
		workflowData := &WorkflowData{}
		frontmatter := map[string]any{
			"on": map[string]any{"workflow_dispatch": nil},
			"concurrency": map[string]any{
				"group":             "gh-aw-${{ github.workflow }}-${{ inputs.finding_id }}",
				"job-discriminator": "${{ inputs.finding_id }}",
			},
		}
		workflowData.Concurrency, workflowData.ConcurrencyJobDiscriminator, workflowData.RunName = compiler.extractYAMLSections(frontmatter, workflowData.Concurrency)
		assert.Equal(t, "${{ inputs.finding_id }}", workflowData.ConcurrencyJobDiscriminator,
			"ConcurrencyJobDiscriminator should be populated from frontmatter")
		assert.NotContains(t, workflowData.Concurrency, "job-discriminator",
			"Concurrency YAML should not include job-discriminator")
	})

	t.Run("no job-discriminator leaves field empty", func(t *testing.T) {
		workflowData := &WorkflowData{}
		frontmatter := map[string]any{
			"on": map[string]any{"workflow_dispatch": nil},
			"concurrency": map[string]any{
				"group": "gh-aw-${{ github.workflow }}",
			},
		}
		workflowData.Concurrency, workflowData.ConcurrencyJobDiscriminator, workflowData.RunName = compiler.extractYAMLSections(frontmatter, workflowData.Concurrency)
		assert.Empty(t, workflowData.ConcurrencyJobDiscriminator,
			"ConcurrencyJobDiscriminator should be empty when not in frontmatter")
	})
}
