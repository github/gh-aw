//go:build !integration

package workflow

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestExternalEngineStepList(t *testing.T) {
	lines := GitHubActionStep{
		"      # engine setup",
		"      - name: Prepare",
		"        run: |",
		"          echo ready",
		"          # preserved",
		"      - name: Execute # keep",
		"        env:",
		"          KEY: ${{ secrets.ENGINE_KEY }}",
		"        run: echo done",
	}
	var result agentResult
	result.steps.Append(result.external.Steps([]GitHubActionStep{lines}))
	require.NoError(t, result.steps.Err())
	require.Equal(t, 2, result.steps.Len())
	require.Equal(t, strings.Join(lines, "\n")+"\n", renderAgentSteps(t, &result))
	require.Contains(t, result.steps.Secrets().Static, "ENGINE_KEY")
}

func TestExternalInstallationWindowsAliases(t *testing.T) {
	blocks := []GitHubActionStep{
		{"      - name: Prepare", "        env: &shared", "          KEY: shared-value", "        run: echo ready"},
		{"      - uses: example/setup@v1", "        env: *shared"},
		{"      - uses: actions/setup-node@v4", "        env: ${{ fromJSON(vars.INSTALL_ENV) }}"},
	}
	var result agentResult
	emitRuntimeSetupSteps(&result, acceptInstallation(blocks), false)
	require.NoError(t, result.steps.Err())
	for _, block := range blocks {
		require.Contains(t, renderAgentSteps(t, &result), strings.Join(block, "\n"))
	}
	steps, err := windowsSteps(&Job{Name: "agent", RunsOn: "windows-latest", steps: result.steps}, nil)
	require.NoError(t, err)
	var out strings.Builder
	require.NoError(t, steps.WriteYAML(&out))
	require.NotContains(t, out.String(), "*shared")
	require.Equal(t, 2, strings.Count(out.String(), "shared-value"))
	require.Contains(t, out.String(), "${{ fromJSON(vars.INSTALL_ENV) }}")
	require.Contains(t, out.String(), "id: wsl_setup_node")
}

func TestAgentSetupKeepsBlankLineAfterRetentionChange(t *testing.T) {
	var result agentResult
	fields := stepList{{"uses": "actions/upload-artifact@v4", "with": map[string]any{"path": "artifacts"}}}
	require.NoError(t, writeCustomSteps(&result, fields, customStepLayout{}, NewCompiler().report.Warning))
	steps, err := result.steps.Transform(func(_ int, step map[string]any) error {
		step["with"] = map[string]any{"path": "artifacts", "retention-days": 7}
		return nil
	})
	require.NoError(t, err)
	output := renderAgentSteps(t, &agentResult{steps: steps})
	require.Contains(t, output, "retention-days: 7")
	require.True(t, strings.HasSuffix(output, "\n\n"), output)
}

func TestWindowsAgentSetupStepLayout(t *testing.T) {
	fields := stepList{{"name": "Prepare", "env": map[string]any{"KEY": "value"}, "run": "echo ready"}}
	var result agentResult
	require.NoError(t, writeCustomSteps(&result, fields, customStepLayout{}, NewCompiler().report.Warning))
	render := func(list jobsteps.List) string {
		steps, err := windowsSteps(&Job{Name: "agent", RunsOn: "windows-latest", steps: list}, nil)
		require.NoError(t, err)
		return renderAgentSteps(t, &agentResult{steps: steps})
	}
	want := render(testStepList([]string{"      - name: Prepare\n        env:\n          KEY: value\n        run: echo ready\n"}))
	require.Contains(t, want, "shell: pwsh")
	require.Equal(t, want, render(result.steps))
	require.Equal(t, want, render(setupSection(fields)))
}

func TestAgentEvidenceKeepsFollowingCacheNamesInternal(t *testing.T) {
	var result agentResult
	result.add(executionEvidenceStep("agent", agentExecutionEvidencePath))
	cache := actions.RunStep{StepOptions: actions.StepOptions{Name: "Cache"}, Run: "echo cache"}
	result.add(cache, cache)
	list := result.steps.AsFragment()
	name, _, _ := list.DuplicateName()
	require.Empty(t, name)
}

func TestAgentStepSectionPreservesRepeatedNamesAndScript(t *testing.T) {
	const script = "cat <<'EOF'\nenv:\n  message: status: ready\nEOF\n"
	var result agentResult
	result.add(actions.RunStep{Run: "echo agent"})
	result.addAgentSection(&WorkflowData{}, "post-steps", stepList{
		{"name": "Report", "run": script},
		{"name": "Report", "run": "echo done"},
	})
	list := result.steps
	name, _, _ := list.DuplicateName()
	require.Empty(t, name)
	steps := parseGeneratedSteps(t, renderAgentSteps(t, &result))
	require.Len(t, steps, 3)
	require.Equal(t, script, steps[1]["run"])
	require.Equal(t, "echo done", steps[2]["run"])
}

// TestParseRepositoryImportSpec tests parsing of repository import specifications
func TestParseRepositoryImportSpec(t *testing.T) {
	tests := []struct {
		name         string
		importSpec   string
		wantOwner    string
		wantRepo     string
		wantRef      string
		shouldBeZero bool
	}{
		{
			name:       "full spec with ref",
			importSpec: "owner/repo@branch",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantRef:    "branch",
		},
		{
			name:       "spec without ref defaults to main",
			importSpec: "owner/repo",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantRef:    "main",
		},
		{
			name:       "spec with section reference",
			importSpec: "owner/repo@v1.0.0#Section",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantRef:    "v1.0.0",
		},
		{
			name:       "spec with sha ref",
			importSpec: "owner/repo@abc123def456",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantRef:    "abc123def456",
		},
		{
			name:         "invalid spec without slash",
			importSpec:   "invalid-spec",
			shouldBeZero: true,
		},
		{
			name:         "invalid spec with too many slashes",
			importSpec:   "owner/repo/extra/path@ref",
			shouldBeZero: true,
		},
		{
			name:       "spec with branch name containing slash",
			importSpec: "owner/repo@feature/branch-name",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantRef:    "feature/branch-name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner, repo, ref := parseRepositoryImportSpec(tt.importSpec)

			if tt.shouldBeZero {
				assert.Empty(t, owner, "owner should be empty for invalid spec")
				assert.Empty(t, repo, "repo should be empty for invalid spec")
			} else {
				assert.Equal(t, tt.wantOwner, owner, "owner mismatch")
				assert.Equal(t, tt.wantRepo, repo, "repo mismatch")
				assert.Equal(t, tt.wantRef, ref, "ref mismatch")
			}
		})
	}
}

// TestSanitizeRefForPath tests sanitization of git refs for use in file paths
func TestSanitizeRefForPath(t *testing.T) {
	tests := []struct {
		name     string
		ref      string
		expected string
	}{
		{
			name:     "simple branch name",
			ref:      "main",
			expected: "main",
		},
		{
			name:     "branch with slashes",
			ref:      "feature/my-feature",
			expected: "feature-my-feature",
		},
		{
			name:     "ref with colons",
			ref:      "refs:heads:main",
			expected: "refs-heads-main",
		},
		{
			name:     "ref with backslashes",
			ref:      "branch\\name",
			expected: "branch-name",
		},
		{
			name:     "complex ref with multiple special chars",
			ref:      "feature/test:branch\\name",
			expected: "feature-test-branch-name",
		},
		{
			name:     "tag ref",
			ref:      "v1.0.0",
			expected: "v1.0.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := sanitizeRefForPath(tt.ref)
			assert.Equal(t, tt.expected, result, "sanitized ref mismatch")
		})
	}
}

// TestGenerateRepositoryImportCheckouts tests generation of checkout steps for repository imports
func TestGenerateRepositoryImportCheckouts(t *testing.T) {
	tests := []struct {
		name              string
		repositoryImports []string
		expectInOutput    []string
		notInOutput       []string
	}{
		{
			name:              "single repository import",
			repositoryImports: []string{"github/example@main"},
			expectInOutput: []string{
				"- name: Checkout repository import github/example@main",
				"repository: github/example",
				"ref: main",
				"path: .github/aw/imports/github-example-main",
				"sparse-checkout: |",
				".github/",
				"persist-credentials: false",
			},
		},
		{
			name:              "multiple repository imports",
			repositoryImports: []string{"owner1/repo1@v1.0", "owner2/repo2@main"},
			expectInOutput: []string{
				"Checkout repository import owner1/repo1@v1.0",
				"repository: owner1/repo1",
				"ref: v1.0",
				"path: .github/aw/imports/owner1-repo1-v1.0",
				"Checkout repository import owner2/repo2@main",
				"repository: owner2/repo2",
				"ref: main",
				"path: .github/aw/imports/owner2-repo2-main",
			},
		},
		{
			name:              "repository with branch containing slash",
			repositoryImports: []string{"org/repo@feature/test-branch"},
			expectInOutput: []string{
				"Checkout repository import org/repo@feature/test-branch",
				"repository: org/repo",
				"ref: feature/test-branch",
				"path: .github/aw/imports/org-repo-feature-test-branch",
			},
		},
		{
			name:              "empty imports list",
			repositoryImports: []string{},
			expectInOutput:    []string{},
			notInOutput:       []string{"Checkout repository import"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder
			compiler := NewCompiler()

			for _, spec := range tt.repositoryImports {
				yaml.WriteString(renderedSharedSteps(importCheckout(compiler.getActionPin, spec, "repository", ".github/aw/imports")))
			}
			result := yaml.String()

			for _, expected := range tt.expectInOutput {
				assert.Contains(t, result, expected, "output should contain %q", expected)
			}

			for _, notExpected := range tt.notInOutput {
				assert.NotContains(t, result, notExpected, "output should not contain %q", notExpected)
			}
		})
	}
}

func TestGenerateImportCheckoutAndMergeStepsRejectsWindowsRunner(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		RunsOn:   "windows-latest",
		Document: WorkflowDocument{RepositoryImports: []string{"github/example@main"}},
	}

	steps, err := importCheckoutAndMergeSteps(compiler.getActionPin, compiler.getCachedActionPin, data)
	require.ErrorContains(t, err, "remote .github imports require a Linux runner")
	assert.Empty(t, steps)
}

// TestGenerateLegacyAgentImportCheckout tests generation of checkout steps for legacy agent imports
// Note: The parser extracts only owner/repo from the spec, ignoring path components
func TestGenerateLegacyAgentImportCheckout(t *testing.T) {
	tests := []struct {
		name            string
		agentImportSpec string
		expectInOutput  []string
		shouldGenerate  bool
	}{
		{
			name:            "basic legacy agent import - valid format",
			agentImportSpec: "github/example@main",
			expectInOutput: []string{
				"- name: Checkout agent import github/example@main",
				"repository: github/example",
				"ref: main",
				"path: /tmp/gh-aw/repo-imports/github-example-main",
				"sparse-checkout: |",
				".github/",
				"persist-credentials: false",
			},
			shouldGenerate: true,
		},
		{
			name:            "legacy import with complex ref",
			agentImportSpec: "org/repo@feature/branch",
			expectInOutput: []string{
				"Checkout agent import org/repo@feature/branch",
				"repository: org/repo",
				"ref: feature/branch",
				"path: /tmp/gh-aw/repo-imports/org-repo-feature-branch",
			},
			shouldGenerate: true,
		},
		{
			name:            "legacy import with path components - only owner/repo extracted",
			agentImportSpec: "github/example/agents/test.md@main",
			expectInOutput:  []string{},
			shouldGenerate:  false, // Parser rejects specs with more than 2 slash parts
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var yaml strings.Builder
			compiler := NewCompiler()

			yaml.WriteString(renderedSharedSteps(importCheckout(compiler.getActionPin, tt.agentImportSpec, "agent", "/tmp/gh-aw/repo-imports")))
			result := yaml.String()

			if tt.shouldGenerate {
				for _, expected := range tt.expectInOutput {
					assert.Contains(t, result, expected, "output should contain %q", expected)
				}
			} else {
				assert.Empty(t, result, "should not generate output for invalid spec")
			}
		})
	}
}

// TestGenerateDevModeCLIBuildSteps tests generation of dev mode CLI build steps
func TestGenerateDevModeCLIBuildSteps(t *testing.T) {
	var yaml strings.Builder
	compiler := NewCompiler()

	yaml.WriteString(renderedSharedSteps(devModeCLIBuildSteps(compiler.getActionPin)))
	result := yaml.String()

	// Verify all required build steps are present
	expectedSteps := []string{
		"- name: Setup Go for CLI build",
		"uses: actions/setup-go@",
		"go-version-file: go.mod",
		"cache: true",
		"- name: Build gh-aw CLI",
		"mkdir -p dist",
		"CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build",
		"-o dist/gh-aw-linux-amd64",
		"./cmd/gh-aw",
		"- name: Setup Docker Buildx",
		"uses: docker/setup-buildx-action@",
		"- name: Build gh-aw Docker image",
		"uses: docker/build-push-action@",
		"context: .",
		"platforms: linux/amd64",
		"push: false",
		"load: true",
		"tags: localhost/gh-aw:dev",
		"BINARY=dist/gh-aw-linux-amd64",
	}

	for _, expected := range expectedSteps {
		assert.Contains(t, result, expected, "dev mode build should contain %q", expected)
	}
}

// TestAddCustomStepsAsIs tests adding custom steps without modification
func TestAddCustomStepsAsIs(t *testing.T) {
	tests := []struct {
		name           string
		customSteps    string
		expectInOutput []string
		notInOutput    []string
	}{
		{
			name: "basic custom steps",
			customSteps: `steps:
  - name: Test Step
    run: echo "test"
  - name: Another Step
    run: ls -la`,
			expectInOutput: []string{
				"- name: Test Step",
				`run: echo "test"`,
				"- name: Another Step",
				"run: ls -la",
			},
			notInOutput: []string{
				"steps:", // Should be removed
			},
		},
		{
			name: "custom steps with empty lines",
			customSteps: `steps:
  - name: Step One
    run: command1

  - name: Step Two
    run: command2`,
			expectInOutput: []string{
				"- name: Step One",
				"- name: Step Two",
			},
		},
		{
			name:           "empty custom steps",
			customSteps:    "",
			expectInOutput: []string{},
		},
		{
			name: "single line after steps",
			customSteps: `steps:
  - run: echo "hello"`,
			expectInOutput: []string{
				`- run: echo "hello"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			customResult := new(agentResult)
			if err := writeCustomSteps(customResult, testSteps(t, tt.customSteps), customStepLayout{}, compiler.report.Warning); err != nil {
				t.Fatal(err)
			}
			result := renderAgentSteps(t, customResult)

			for _, expected := range tt.expectInOutput {
				assert.Contains(t, result, expected, "output should contain %q", expected)
			}

			for _, notExpected := range tt.notInOutput {
				assert.NotContains(t, result, notExpected, "output should not contain %q", notExpected)
			}
		})
	}
}

// TestAddCustomStepsWithRuntimeInsertion tests adding custom steps with runtime insertion
func TestAddCustomStepsWithRuntimeInsertion(t *testing.T) {
	tests := []struct {
		name              string
		customSteps       string
		runtimeSetupSteps []GitHubActionStep
		tools             *ToolsConfig
		ensureArcNodePath bool
		expectInOutput    []string
		expectStepOrder   []string
		notInOutput       []string
		insertionHappened bool
	}{
		{
			name: "insert runtime after checkout",
			customSteps: `steps:
  - name: Checkout code
    uses: actions/checkout@v4
    with:
      token: ${{ secrets.GITHUB_TOKEN }}
  - name: Build
    run: make build`,
			runtimeSetupSteps: []GitHubActionStep{
				{"      - name: Setup Node.js", "        uses: actions/setup-node@v4", "        with:", "          node-version: '24'"},
			},
			tools: &ToolsConfig{},
			expectInOutput: []string{
				"- name: Checkout code",
				"uses: actions/checkout@v4",
				"- name: Setup Node.js",
				"uses: actions/setup-node@v4",
				"node-version: '24'",
				"- name: Build",
				"run: make build",
			},
			expectStepOrder: []string{
				"Checkout code",
				"Setup Node.js",
				"Build",
			},
			insertionHappened: true,
		},
		{
			name: "no insertion when checkout not found",
			customSteps: `steps:
  - name: Build
    run: make build
  - name: Test
    run: make test`,
			runtimeSetupSteps: []GitHubActionStep{
				{"      - name: Setup Node.js", "        uses: actions/setup-node@v4"},
			},
			tools: &ToolsConfig{},
			expectInOutput: []string{
				"- name: Build",
				"- name: Test",
			},
			notInOutput: []string{
				"Setup Node.js", // Should not be inserted since no checkout
			},
			insertionHappened: false,
		},
		{
			name: "checkout with uses on same line",
			customSteps: `steps:
  - uses: actions/checkout@v4
  - name: Build
    run: make build`,
			runtimeSetupSteps: []GitHubActionStep{
				{"      - name: Setup Go", "        uses: actions/setup-go@v5"},
			},
			tools: &ToolsConfig{},
			expectInOutput: []string{
				"- uses: actions/checkout@v4",
				"- name: Setup Go",
				"- name: Build",
			},
			expectStepOrder: []string{
				"Setup Go",
				"Build",
			},
			insertionHappened: true,
		},
		{
			name: "multiple runtime steps inserted",
			customSteps: `steps:
  - name: Checkout
    uses: actions/checkout@v4
  - name: Deploy
    run: deploy.sh`,
			runtimeSetupSteps: []GitHubActionStep{
				{"      - name: Setup Node.js", "        uses: actions/setup-node@v4"},
				{"      - name: Setup Python", "        uses: actions/setup-python@v5"},
			},
			tools:             &ToolsConfig{},
			ensureArcNodePath: true,
			expectInOutput: []string{
				"- name: Checkout",
				"- name: Setup Node.js",
				"- name: Ensure Node.js is at daemon-visible path",
				"- name: Setup Python",
				"- name: Deploy",
			},
			expectStepOrder: []string{
				"Checkout",
				"Setup Node.js",
				"Ensure Node.js is at daemon-visible path",
				"Setup Python",
				"Deploy",
			},
			insertionHappened: true,
		},
		{
			name: "empty runtime steps",
			customSteps: `steps:
  - name: Checkout
    uses: actions/checkout@v4
  - name: Build
    run: make build`,
			runtimeSetupSteps: []GitHubActionStep{},
			tools:             &ToolsConfig{},
			expectInOutput: []string{
				"- name: Checkout",
				"- name: Build",
			},
			insertionHappened: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			built := new(agentResult)
			if err := writeCustomSteps(built, testSteps(t, tt.customSteps), customStepLayout{runtimeSteps: acceptInstallation(tt.runtimeSetupSteps), arc: tt.ensureArcNodePath}, compiler.report.Warning); err != nil {
				t.Fatal(err)
			}
			result := renderAgentSteps(t, built)

			for _, expected := range tt.expectInOutput {
				assert.Contains(t, result, expected, "output should contain %q", expected)
			}

			for _, notExpected := range tt.notInOutput {
				assert.NotContains(t, result, notExpected, "output should not contain %q", notExpected)
			}

			// Verify step ordering if specified
			if len(tt.expectStepOrder) > 0 {
				lastPos := -1
				for _, step := range tt.expectStepOrder {
					pos := strings.Index(result, step)
					if tt.insertionHappened {
						assert.NotEqual(t, -1, pos, "step %q should be present", step)
						if lastPos != -1 {
							assert.Greater(t, pos, lastPos, "step %q should appear after previous step", step)
						}
						lastPos = pos
					}
				}
			}
		})
	}
}

// TestGenerateMainJobSteps tests the main job steps generation orchestration
func TestGenerateMainJobSteps(t *testing.T) {
	tests := []struct {
		name           string
		setupData      func() *WorkflowData
		setupCompiler  func(*jobBuilder)
		expectInOutput []string
		shouldError    bool
		errorContains  string
	}{
		{
			name: "basic workflow with copilot engine",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test Workflow",
					Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Tools: &ToolsConfig{},
				}
			},
			setupCompiler: func(c *jobBuilder) {
				// Basic setup
			},
			expectInOutput: []string{
				"- name: Checkout repository",
				"persist-credentials: false",
				"- name: Create gh-aw temp directory",
				"run: bash \"${RUNNER_TEMP}/gh-aw/actions/create_gh_aw_tmp_dir.sh\"",
			},
			shouldError: false,
		},
		{
			name: "workflow with repository imports",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test Workflow",
					Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
					Document:    WorkflowDocument{RepositoryImports: []string{"github/example@main"}},
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Tools: &ToolsConfig{},
				}
			},
			expectInOutput: []string{
				"- name: Checkout repository",
				"- name: Checkout repository import github/example@main",
				"repository: github/example",
				"- name: Merge remote .github folder",
				"GH_AW_REPOSITORY_IMPORTS:",
			},
			shouldError: false,
		},
		{
			name: "workflow with custom steps",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test Workflow",
					Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
					Steps: testSteps(t, `steps:
  - name: Custom Build
    run: make build`),
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Tools: &ToolsConfig{},
				}
			},
			expectInOutput: []string{
				"- name: Checkout repository",
				"- name: Custom Build",
				"run: make build",
			},
			shouldError: false,
		},
		{
			name: "workflow with safe outputs",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test Workflow",
					Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
					SafeOutputs: &SafeOutputsConfig{
						CreatePullRequests: &CreatePullRequestsConfig{},
					},
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Tools: &ToolsConfig{},
				}
			},
			expectInOutput: []string{
				"- name: Checkout repository",
				"/tmp/gh-aw/aw-*.patch", // Git patch glob path should be collected
			},
			shouldError: false,
		},
		{
			name: "workflow with legacy agent import",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					// Parser only handles owner/repo format

					DisplayName: "Test Workflow",
					Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
					AgentFile:   "test-agent.md",
					Document:    WorkflowDocument{AgentImportSpec: "github/example@main"},
					Engine: &EngineConfig{
						ID: "copilot",
					},
					Tools: &ToolsConfig{},
				}
			},
			expectInOutput: []string{
				"- name: Checkout agent import github/example@main",
				"path: /tmp/gh-aw/repo-imports/github-example-main",
				"- name: Merge remote .github folder",
				"GH_AW_AGENT_FILE:",
				"GH_AW_AGENT_IMPORT_SPEC:",
			},
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			if tt.setupCompiler != nil {
				tt.setupCompiler(compiler)
			}

			data := tt.setupData()

			agent, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)

			if tt.shouldError {
				require.Error(t, err, "expected error but got none")
				if tt.errorContains != "" {
					require.ErrorContains(t, err, tt.errorContains, "error message mismatch")
				}
			} else {
				require.NoError(t, err, "unexpected error: %v", err)
				result := renderAgentSteps(t, agent)

				for _, expected := range tt.expectInOutput {
					assert.Contains(t, result, expected, "output should contain %q", expected)
				}
			}
		})
	}
}

// TestGenerateMainJobStepsWithDevMode tests dev mode CLI build steps integration
func TestGenerateMainJobStepsWithDevMode(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Tools: NewTools(map[string]any{
			"agentic-workflows": map[string]any{},
		}),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)

	// Verify dev mode build steps are included
	expectedDevModeSteps := []string{
		"- name: Setup Go for CLI build",
		"- name: Build gh-aw CLI",
		"- name: Setup Docker Buildx",
		"- name: Build gh-aw Docker image",
		"tags: localhost/gh-aw:dev",
	}

	for _, expected := range expectedDevModeSteps {
		assert.Contains(t, result, expected, "dev mode should include %q", expected)
	}
}

func TestGenerateMainJobStepsArcDindRedirectsToolCacheToRunnerTemp(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner: runner.Config{Topology: runner.TopologyArcDind},
		Tools:  NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	assert.Contains(t, result, "- name: Redirect tool cache and install paths for ARC/DinD")
	assert.Contains(t, result, `mkdir -p "${RUNNER_TEMP}/gh-aw/tool-cache"`)
	assert.Contains(t, result, `echo "RUNNER_TOOL_CACHE=${RUNNER_TEMP}/gh-aw/tool-cache" >> "$GITHUB_ENV"`)
	assert.Contains(t, result, `echo "DOTNET_INSTALL_DIR=${RUNNER_TEMP}/gh-aw/tool-cache/dotnet" >> "$GITHUB_ENV"`)
	assert.Contains(t, result, `echo "GOPATH=${RUNNER_TEMP}/gh-aw/tool-cache/go" >> "$GITHUB_ENV"`)
	assert.NotContains(t, result, "/tmp/gh-aw/tool-cache")
}

func TestGenerateMainJobStepsArcDindInsertsNodePathStepWhenRuntimeStepsDeferred(t *testing.T) {
	// When runtime setup is deferred to after a custom checkout, ARC/DinD should still
	// emit the Node relocation step immediately after Setup Node.js.
	compiler := newJobBuilderCompiler()

	customStepsWithCheckout := `steps:
  - name: Custom checkout
    uses: actions/checkout@v4
    with:
      fetch-depth: 0
  - name: Prepare context
    run: echo ready
`

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner:   runner.Config{Topology: runner.TopologyArcDind},
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}}},
		Steps:    testSteps(t, customStepsWithCheckout),
		Tools:    NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	// Tool cache redirect is always emitted on ARC/DinD regardless of checkout placement.
	assert.Contains(t, result, "- name: Redirect tool cache and install paths for ARC/DinD")
	assert.Contains(t, result, "- name: Setup Node.js")
	assert.Contains(t, result, "- name: Ensure Node.js is at daemon-visible path")

	customCheckoutIndex := strings.Index(result, "- name: Custom checkout")
	setupNodeIndex := strings.Index(result, "- name: Setup Node.js")
	nodePathIndex := strings.Index(result, "- name: Ensure Node.js is at daemon-visible path")
	prepareContextIndex := strings.Index(result, "- name: Prepare context")
	assert.NotEqual(t, -1, customCheckoutIndex)
	assert.NotEqual(t, -1, setupNodeIndex)
	assert.NotEqual(t, -1, nodePathIndex)
	assert.NotEqual(t, -1, prepareContextIndex)
	assert.Greater(t, setupNodeIndex, customCheckoutIndex)
	assert.Greater(t, nodePathIndex, setupNodeIndex)
	assert.Greater(t, prepareContextIndex, nodePathIndex)
	assert.Equal(t, 1, strings.Count(result, "- name: Ensure Node.js is at daemon-visible path"))
}

func TestGenerateMainJobStepsArcDindDeferredNodePathStepPreservesRuntimeIfCondition(t *testing.T) {
	compiler := newJobBuilderCompiler()

	customStepsWithCheckout := `steps:
  - name: Custom checkout
    uses: actions/checkout@v4
  - name: Prepare context
    run: echo ready
`

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner:   runner.Config{Topology: runner.TopologyArcDind},
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {If: "hashFiles('package.json') != ''"}}},
		Steps:    testSteps(t, customStepsWithCheckout),
		Tools:    NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	assert.Contains(t, result, "- name: Setup Node.js")
	assert.Contains(t, result, "if: hashFiles('package.json') != ''")

	nodePathIndex := strings.Index(result, "- name: Ensure Node.js is at daemon-visible path")
	require.NotEqual(t, -1, nodePathIndex)
	afterNodePath := result[nodePathIndex:]
	lines := strings.SplitN(afterNodePath, "\n", 4)
	require.GreaterOrEqual(t, len(lines), 3)
	assert.Equal(t, "        if: hashFiles('package.json') != ''", lines[1])
	assert.Equal(t, "        run: |", lines[2])
}

func TestGenerateMainJobStepsArcDindSkipsNodePathStepWithoutGeneratedNodeSetup(t *testing.T) {
	compiler := newJobBuilderCompiler()

	customStepsWithCheckoutAndOwnedSetupNode := `steps:
  - name: Custom checkout
    uses: actions/checkout@v4
  - name: Setup Node
    uses: actions/setup-node@v6
    with:
      node-version: "22"
  - name: Prepare context
    run: echo ready
`

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Run npm --version"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner:   runner.Config{Topology: runner.TopologyArcDind},
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}}},
		Steps:    testSteps(t, customStepsWithCheckoutAndOwnedSetupNode),
		Tools:    NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	// User-owned setup-node remains in custom steps; no generated Setup Node.js means no ARC relocation step.
	assert.NotContains(t, result, "- name: Setup Node.js")
	assert.NotContains(t, result, "- name: Ensure Node.js is at daemon-visible path")
}

func TestGenerateMainJobStepsNonArcDeferredNodeSetupDoesNotInsertNodePathStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	customStepsWithCheckout := `steps:
  - name: Custom checkout
    uses: actions/checkout@v4
  - name: Prepare context
    run: echo ready
`

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Run npm --version"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Steps:    testSteps(t, customStepsWithCheckout),
		Tools:    NewTools(nil),
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}}},
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	assert.Contains(t, result, "- name: Setup Node.js")
	assert.NotContains(t, result, "- name: Ensure Node.js is at daemon-visible path")
}

func TestGenerateMainJobStepsArcDindManagedCheckoutKeepsNodePathStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Run npm --version"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner:   runner.Config{Topology: runner.TopologyArcDind},
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}}},
		Tools:    NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	redirectIndex := strings.Index(result, "- name: Redirect tool cache and install paths for ARC/DinD")
	setupNodeIndex := strings.Index(result, "- name: Setup Node.js")
	nodePathIndex := strings.Index(result, "- name: Ensure Node.js is at daemon-visible path")
	assert.NotEqual(t, -1, redirectIndex)
	assert.NotEqual(t, -1, setupNodeIndex)
	assert.NotEqual(t, -1, nodePathIndex)
	assert.Greater(t, setupNodeIndex, redirectIndex)
	assert.Greater(t, nodePathIndex, setupNodeIndex)
}

func TestGenerateMainJobStepsArcDindDeferredMultipleRuntimesInsertSingleNodePathStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	customStepsWithCheckout := `steps:
  - name: Custom checkout
    uses: actions/checkout@v4
  - name: Prepare context
    run: npm --version && python --version
`

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Runner:   runner.Config{Topology: runner.TopologyArcDind},
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}, "python": {}}},
		Steps:    testSteps(t, customStepsWithCheckout),
		Tools:    NewTools(nil),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err)
	result := renderAgentSteps(t, built)
	setupNodeIndex := strings.Index(result, "- name: Setup Node.js")
	nodePathIndex := strings.Index(result, "- name: Ensure Node.js is at daemon-visible path")
	setupPythonIndex := strings.Index(result, "- name: Setup Python")
	assert.NotEqual(t, -1, setupNodeIndex)
	assert.NotEqual(t, -1, nodePathIndex)
	assert.NotEqual(t, -1, setupPythonIndex)
	assert.Greater(t, nodePathIndex, setupNodeIndex)
	assert.Equal(t, 1, strings.Count(result, "- name: Ensure Node.js is at daemon-visible path"))
}

func TestGenerateMainJobStepsWithDevMode_GhAwRuntimeBuildsFromSource(t *testing.T) {
	originalRelease := IsRelease()
	t.Cleanup(func() {
		SetIsRelease(originalRelease)
	})
	SetIsRelease(false)

	compiler := newJobBuilderCompiler()
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Tools:    NewTools(nil),
		Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"gh-aw": {}}},
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err, "generateMainJobSteps should not error in dev mode with gh-aw runtime")

	result := renderAgentSteps(t, built)
	assert.Contains(t, result, "- name: Build and install gh-aw CLI from source")
	assert.Contains(t, result, "make build")
	assert.Contains(t, result, "gh extension install .")
	assert.NotContains(t, result, "uses: github/gh-aw/actions/setup-cli@")
}

type versionRecordingEngine struct {
	*configRenderingEngine
	fallback string
	seen     []string
}

func (e *versionRecordingEngine) GetInstallationSteps(run *EngineRun) []GitHubActionStep {
	version := run.EngineConfig().Version
	e.seen = append(e.seen, "install:"+version)
	if version == "" && e.fallback != "" {
		// Model an installation-only choice on the isolated installation run.
		*run = *run.WithVersion(e.fallback)
	}
	return nil
}

func (e *versionRecordingEngine) GetDurableExecutionPlan(data *WorkflowData, _ string) (*DurableExecutionPlan, error) {
	e.seen = append(e.seen, "durable:"+data.Engine.Version)
	return &DurableExecutionPlan{
		Files:          []string{"/tmp/gh-aw/agent/example/sessions"},
		ExecutionSteps: []GitHubActionStep{{"      - name: Continue session"}},
	}, nil
}

func (e *versionRecordingEngine) RenderMCPConfig(_ *strings.Builder, _ map[string]any, _ []string, data *WorkflowData) error {
	e.seen = append(e.seen, "mcp:"+data.Engine.Version)
	return nil
}

func (e *versionRecordingEngine) GetExecutionSteps(run *EngineRun, logFile string) []GitHubActionStep {
	e.seen = append(e.seen, "execute:"+run.EngineConfig().Version)
	return e.configRenderingEngine.GetExecutionSteps(run, logFile)
}

func TestBuiltinEngineUsesBoundWorkflow(t *testing.T) {
	data := &WorkflowData{Engine: &EngineConfig{ID: "gemini"}}
	binding := engineBinding{installedVersion: "2.0.0"}
	for _, id := range []string{"gemini", "copilot", "claude", "codex", "pi", "agy"} {
		engine, err := NewEngineRegistry().GetEngine(id)
		require.NoError(t, err)
		require.Same(t, data, binding.callbackWorkflow(engine, data), id)
	}
	require.Empty(t, data.Engine.Version)
}

func TestPreparedAgentVersionInputs(t *testing.T) {
	for _, tc := range []struct {
		name, declared, fallback, want string
	}{
		{"explicit", "1.0.0", "2.0.0", "1.0.0"},
		{"installation default", "", "2.0.0", "2.0.0"},
		{"no selection", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newJobBuilderCompiler()
			engine := &versionRecordingEngine{configRenderingEngine: newConfigRenderingEngine(nil), fallback: tc.fallback}
			require.NoError(t, c.engines.engineRegistry.Register(engine))
			cfg := &EngineConfig{ID: engine.GetID(), Version: tc.declared}
			data := &WorkflowData{Engine: cfg, Tools: &ToolsConfig{GitHub: &GitHubToolConfig{}}}
			agent, err := c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), data, nil, nil, false, nil)
			require.NoError(t, err)
			c.generateEngineExecutionSteps(data, c.engines, &strings.Builder{}, agent, constants.AgentStdioLogPath)
			require.Equal(t, []string{"install:" + tc.declared, "mcp:" + tc.want, "execute:" + tc.want}, engine.seen)
			require.Equal(t, tc.declared, cfg.Version)

			engine.seen = nil
			cfg.Durable = &DurableConfig{RetentionDays: 7}
			_, err = c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), data, nil, nil, false, nil)
			require.NoError(t, err)
			require.Equal(t, []string{"install:" + tc.declared, "durable:" + tc.want, "mcp:" + tc.want}, engine.seen)
			require.Equal(t, tc.declared, cfg.Version)
		})
	}
}

func TestPreparedAgentVersion(t *testing.T) {
	for _, tc := range []struct {
		name, id, declared, want string
	}{
		{"explicit", "gemini", "0.62.0", "0.62.0"},
		{"installation default", "gemini", "", string(constants.DefaultGeminiVersion)},
		{"no selection", "claude", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &EngineConfig{ID: tc.id, Version: tc.declared}
			data := &WorkflowData{Engine: cfg, Permissions: permissions.NewContentsRead()}
			job, installed, err := newJobBuilderCompiler().buildMainJob(data, activationResult{})
			require.NoError(t, err)
			require.Equal(t, tc.want, installed)
			require.Same(t, cfg, data.Engine)
			require.Equal(t, tc.declared, cfg.Version)

			steps := strings.Join(job.stepFragments(), "")
			before, _, ok := strings.Cut(steps, "id: agentic_execution")
			require.True(t, ok)
			if tc.want == "" {
				require.Contains(t, before, "GH_AW_INFO_VERSION: "+strconv.Quote(string(constants.DefaultClaudeCodeVersion)))
				require.Contains(t, before, "Execute Claude Code CLI")
				require.NotContains(t, job.Env, "GH_AW_ENGINE_VERSION")
				return
			}
			setup, install, ok := strings.Cut(before, "Install Gemini CLI")
			require.True(t, ok)
			// Setup reports a default independently even when the declaration is empty.
			require.Contains(t, setup, "GH_AW_INFO_VERSION: "+strconv.Quote(tc.want))
			require.NotContains(t, setup, "GH_AW_ENGINE_VERSION:")
			require.Contains(t, install, "@google/gemini-cli@"+tc.want)
			require.Contains(t, install, "Execute Gemini CLI")
			require.Equal(t, tc.want, job.Env["GH_AW_ENGINE_VERSION"])
		})
	}
}

func TestInstalledVersionHandoff(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "task.md"
	const source = `---
on: workflow_dispatch
strict: false
inlined-imports: true
engine:
  id: config-renderer
  cooldown: 0
safe-outputs:
  create-issue:
    max: 1
  threat-detection:
    engine:
      id: copilot
      version: "1.0.87"
      cooldown: 0
---
Review the repository.
`
	// An installation-only default cannot be recovered from the engine catalog.
	newCompiler := func() *Compiler {
		registry := NewEngineRegistry()
		engine := &versionRecordingEngine{configRenderingEngine: newConfigRenderingEngine(nil), fallback: "2.0.0"}
		require.NoError(t, registry.Register(engine))
		catalog := NewEngineCatalog(registry)
		catalog.Register(&EngineDefinition{ID: engine.GetID(), RuntimeID: engine.GetID()})
		return newHostContractCompiler(t, "file", path, WithEngineCatalog(catalog))
	}
	compile := func(c *Compiler) string {
		t.Helper()
		data, err := c.ParseWorkflowFile(path)
		require.NoError(t, err)
		before := snapshotWorkflowData(data)
		_, err = c.CompileWorkflowDataWithResult(data, path)
		require.NoError(t, err)
		require.Equal(t, before, snapshotWorkflowData(data))
		lock, err := os.ReadFile("task.lock.yml")
		require.NoError(t, err)
		return string(lock)
	}
	c := newCompiler()
	t.Run("same detector", func(t *testing.T) {
		compileDurableVersionLock(t, "claude")
	})
	t.Run("Gemini durable", func(t *testing.T) {
		compileDurableVersionLock(t, "gemini")
	})
	writeWorkflowFile(t, ".", path, source+strings.Repeat("x", MaxExpressionSize+1))
	err := c.CompileWorkflow(path)
	require.ErrorContains(t, err, "expression size validation failed")
	for _, tc := range []struct {
		name, engine, id, version string
	}{
		{"retry", "config-renderer", "config-renderer", "2.0.0"},
		{"no selection", "claude", "claude", string(constants.DefaultClaudeCodeVersion)},
		{"explicit", "config-renderer\n  version: \"1.2.3\"", "config-renderer", "1.2.3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeWorkflowFile(t, ".", path, strings.Replace(source, "config-renderer", tc.engine, 1))
			start := len(c.BatchReport().Diagnostics)
			got := compile(c)
			fresh := newCompiler()
			require.Equal(t, compile(fresh), got)
			require.True(t, slices.Equal(fresh.BatchReport().Diagnostics, c.BatchReport().Diagnostics[start:]))
			metadata, _, err := ExtractMetadataFromLockFile(got)
			require.NoError(t, err)
			require.NotNil(t, metadata)
			require.Equal(t, tc.version, metadata.EngineVersions[tc.id])
			require.Equal(t, "1.0.87", metadata.EngineVersions["copilot"])
			require.Contains(t, extractJobSection(got, "safe_outputs"), "GH_AW_INFO_VERSION: "+strconv.Quote(tc.version))
		})
	}

}

func compileDurableVersionLock(t *testing.T, id string) {
	t.Helper()
	t.Chdir(t.TempDir())
	registry := NewEngineRegistry()
	var outside *versionRecordingEngine
	if id == "claude" {
		// Register an outside implementation under a detector-capable runtime ID.
		outside = &versionRecordingEngine{configRenderingEngine: newConfigRenderingEngine(nil), fallback: "2.0.0"}
		outside.id = id
		require.NoError(t, registry.Register(outside))
	}
	catalog := NewEngineCatalog(registry)
	const path = "task.md"
	c := newHostContractCompiler(t, "file", path, WithEngineCatalog(catalog))
	writeWorkflowFile(t, ".", path, `---
on: workflow_dispatch
strict: false
inlined-imports: true
engine:
  id: `+id+`
  cooldown: 0
  durable: {}
safe-outputs:
  create-issue:
    max: 1
  report-failed-jobs: true
  threat-detection:
    engine:
      id: `+id+`
      cooldown: 0
---
Review the repository.
`)
	require.NoError(t, c.CompileWorkflow(path))
	lock, err := os.ReadFile("task.lock.yml")
	require.NoError(t, err)
	for _, job := range []string{"agent", "detection", "safe_outputs", "conclusion"} {
		require.NotEmpty(t, extractJobSection(string(lock), job), job)
	}
	if outside != nil {
		require.Contains(t, outside.seen, "durable:2.0.0")
		require.Contains(t, outside.seen, "install:2.0.0")
		require.Contains(t, outside.seen, "execute:2.0.0")
		require.Contains(t, extractJobSection(string(lock), "agent"), `GH_AW_ENGINE_VERSION: "2.0.0"`)
	}
}

func TestPreparedAgentVersionAfterFailure(t *testing.T) {
	c := newJobBuilderCompiler()
	cfg := &EngineConfig{ID: "gemini", Durable: &DurableConfig{RetentionDays: 7}, Driver: "custom.cjs"}
	data := &WorkflowData{Engine: cfg}
	_, err := c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), data, nil, nil, false, nil)
	require.ErrorContains(t, err, "drivers")
	require.Empty(t, cfg.Version)

	plain := &WorkflowData{Engine: &EngineConfig{ID: "claude"}, Permissions: permissions.NewContentsRead()}
	job, _, err := c.buildMainJob(plain, activationResult{})
	require.NoError(t, err)
	want, _, err := newJobBuilderCompiler().buildMainJob(plain, activationResult{})
	require.NoError(t, err)
	require.Equal(t, want.stepFragments(), job.stepFragments())
	require.Equal(t, want.Env, job.Env)

	cfg.Driver = ""
	var setup, fresh agentResult
	agent, err := c.generateEngineInstallAndPreAgentSteps(&setup, new(appTokenOrigins), c.builderInputs(), data, nil, nil, false, nil)
	require.NoError(t, err)
	builder := NewCompiler()
	other, err := builder.standaloneSteps().generateEngineInstallAndPreAgentSteps(&fresh, new(appTokenOrigins), builder.standaloneSteps().builderInputs(), data, nil, nil, false, nil)
	require.NoError(t, err)
	require.Equal(t, renderAgentSteps(t, &fresh), renderAgentSteps(t, &setup))
	require.Equal(t, other.durablePlan.setup, agent.durablePlan.setup)
	require.Equal(t, string(constants.DefaultGeminiVersion), agent.installedVersion)
	require.Same(t, cfg, data.Engine)
	require.Empty(t, cfg.Version)
}

// TestGenerateMainJobStepsStepOrdering tests step ordering validation
func TestGenerateMainJobStepsStepOrdering(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine: &EngineConfig{
			ID: "copilot",
		},
		Tools: &ToolsConfig{
			GitHub: &GitHubToolConfig{},
		},
	}

	job, _, err := compiler.buildMainJob(data, activationResult{})
	require.NoError(t, err, "step ordering validation should pass")

	output := strings.Join(job.stepFragments(), "")
	start := strings.Index(output, "- name: Log GitHub rate limits at agent start")
	execution := strings.Index(output, "id: agentic_execution")
	end := strings.Index(output, "- name: Log GitHub rate limits at agent end")
	upload := strings.Index(output, "uses: actions/upload-artifact@")
	require.NotEqual(t, -1, start)
	require.NotEqual(t, -1, execution)
	require.NotEqual(t, -1, end)
	require.NotEqual(t, -1, upload)
	require.Less(t, start, execution)
	require.Less(t, execution, end)
	require.Less(t, end, upload)
	assert.True(t, strings.HasPrefix(output[start:], "- name: Log GitHub rate limits at agent start\n        continue-on-error: true\n"))
	assert.True(t, strings.HasPrefix(output[end:], "- name: Log GitHub rate limits at agent end\n        if: always()\n        continue-on-error: true\n"),
		"the end snapshot itself must run even after agent failure, not just a later collection step")
	detection := strings.Index(output, "- name: Detect agent errors")
	require.NotEqual(t, -1, detection)
	assert.Less(t, end, detection, "capture the agent's final quota before post-agent error handling")
	assert.Contains(t, output[upload:], "/tmp/gh-aw/github_rate_limits.jsonl")
}

func TestAgentRuntimeStepSlots(t *testing.T) {
	for _, tc := range []struct {
		name    string
		samples bool
		docker  bool
	}{
		{name: "nvx"},
		{name: "samples still clean up", samples: true},
		{name: "other runtime", docker: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := validNVXWorkflowData()
			if tc.samples {
				data.WorkflowPolicy.Features = map[string]any{"samples": true}
			}
			if tc.docker {
				data.Sandbox.Agent.Runtime = AgentRuntimeDocker
			}
			builder := NewCompiler()
			result := new(agentResult)
			agent, err := builder.standaloneSteps().generateEngineInstallAndPreAgentSteps(result, new(appTokenOrigins), builder.standaloneSteps().builderInputs(), data, nil, nil, false, nil)
			require.NoError(t, err)
			assert.Equal(t, !tc.docker, strings.Contains(renderAgentSteps(t, result), "Verify and stage trusted NVX artifacts"))
			var yaml strings.Builder
			for _, step := range agent.afterAgent {
				yaml.WriteString(renderedSharedStep(step))
			}
			assert.Equal(t, !tc.docker && !tc.samples, strings.Contains(yaml.String(), "Collect NVX guest outputs"))
			assert.Equal(t, !tc.docker, strings.Contains(yaml.String(), "Remove staged NVX artifacts"))
		})
	}
}

func TestGenerateAgentRateLimitSnapshotStepTokenPrecedence(t *testing.T) {
	t.Parallel()

	defaultToken := "${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	customToken := "${{ secrets.CUSTOM_MCP_TOKEN }}"
	appToken := "${{ steps.github-mcp-app-token.outputs.token }}"
	tests := []struct {
		name          string
		tools         map[string]any
		githubEnabled bool
		token         string
	}{
		{name: "default magic secrets", tools: map[string]any{"github": nil}, githubEnabled: true, token: defaultToken},
		{name: "without GitHub tool"},
		{name: "disabled GitHub tool", tools: map[string]any{"github": false}},
		{name: "GitHub CLI proxy", tools: map[string]any{"github": map[string]any{"mode": "gh-proxy"}}},
		{name: "empty GitHub configuration", tools: map[string]any{"github": map[string]any{}}, githubEnabled: true, token: defaultToken},
		{name: "remote GitHub MCP", tools: map[string]any{"github": map[string]any{"mode": "remote"}}, githubEnabled: true, token: defaultToken},
		{name: "configured token", tools: map[string]any{"github": map[string]any{"github-token": customToken}}, githubEnabled: true, token: customToken},
		{name: "app overrides configured token", tools: map[string]any{"github": map[string]any{
			"github-token": customToken,
			"github-app":   map[string]any{"client-id": "${{ vars.APP_ID }}", "private-key": "${{ secrets.APP_KEY }}"},
		}}, githubEnabled: true, token: appToken},
		{name: "optional app configured fallback", tools: map[string]any{"github": map[string]any{
			"github-token": customToken,
			"github-app":   map[string]any{"client-id": "${{ vars.APP_ID }}", "private-key": "${{ secrets.APP_KEY }}", "ignore-if-missing": true},
		}}, githubEnabled: true, token: "${{ steps.github-mcp-app-token.outputs.token || secrets.CUSTOM_MCP_TOKEN }}"},
		{name: "optional app magic fallback", tools: map[string]any{"github": map[string]any{
			"github-app": map[string]any{"client-id": "${{ vars.APP_ID }}", "private-key": "${{ secrets.APP_KEY }}", "ignore-if-missing": true},
		}}, githubEnabled: true, token: "${{ steps.github-mcp-app-token.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data := &WorkflowData{Tools: NewTools(tt.tools)}
			steps := newJobBuilderCompiler().buildAgentRateLimitSteps(data)
			for phase, step := range map[string]actions.Step{"start": steps.before, "end": steps.after} {
				if !tt.githubEnabled {
					assert.Nil(t, step)
					continue
				}
				output := renderedSharedStep(step)
				assert.Contains(t, output, "github-token: "+tt.token+"\n")
				assert.Contains(t, output, "uses: actions/github-script@")
				assert.Contains(t, output, "continue-on-error: true")
				assert.Contains(t, output, "github_rate_limit_logger.cjs")
				assert.Contains(t, output, "await fetchAndLogRateLimit(github, 'agent_"+phase+"', true);")
				if phase == "end" {
					assert.Contains(t, output, "if: always()")
				} else {
					assert.NotContains(t, output, "if: always()")
				}
			}
		})
	}
}

// TestShouldAddCheckoutStepEdgeCases tests edge cases for checkout step detection
func TestShouldAddCheckoutStepEdgeCases(t *testing.T) {
	tests := []struct {
		name           string
		setupData      func() *WorkflowData
		setupCompiler  func(*Compiler)
		expectCheckout bool
	}{
		{
			name: "checkout needed in dev mode (default)",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test",
				}
			},
			expectCheckout: true,
		},
		{
			name: "checkout required in release mode without agent file",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test",
				}
			},
			setupCompiler: func(c *Compiler) {
				c.actionMode = ActionModeRelease
			},
			expectCheckout: true, // Checkout always needed unless already in steps
		},
		{
			name: "checkout required when agent file specified",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test",
					AgentFile:   "custom-agent.md",
				}
			},
			setupCompiler: func(c *Compiler) {
				c.actionMode = ActionModeRelease
			},
			expectCheckout: true,
		},
		{
			name: "no checkout when custom steps contain checkout",
			setupData: func() *WorkflowData {
				return &WorkflowData{
					DisplayName: "Test",
					Steps: testSteps(t, `steps:
  - name: Checkout
    uses: actions/checkout@v4`),
				}
			},
			expectCheckout: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			if tt.setupCompiler != nil {
				tt.setupCompiler(compiler)
			}

			data := tt.setupData()
			result := shouldAddCheckoutStep(data)

			assert.Equal(t, tt.expectCheckout, result, "checkout detection mismatch")
		})
	}
}

// TestGenerateMainJobStepsRestoreActionsFolder verifies that the "Restore actions folder" step
// is added to the agent job in dev mode when an external repository checkout targets the
// workspace root, and is NOT added when not in dev mode or when no such checkout exists.
func TestGenerateMainJobStepsRestoreActionsFolder(t *testing.T) {
	makeData := func(checkoutConfigs []*CheckoutConfig) *WorkflowData {
		return &WorkflowData{
			DisplayName: "Test Workflow",
			Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
			Engine:      &EngineConfig{ID: "copilot"},
			Tools:       &ToolsConfig{},
			Checkout:    checkout.Resolved{Entries: checkoutConfigs},
		}
	}

	t.Run("restore step added in dev mode with external root checkout", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		compiler.settings.actionMode = ActionModeDev

		data := makeData([]*CheckoutConfig{
			{Repository: "githubnext/gh-aw-side-repo", GitHubToken: "${{ secrets.SIDE_REPO_PAT }}"},
		})

		agent, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
		require.NoError(t, err, "generateMainJobSteps should not error")

		result := renderAgentSteps(t, agent)
		assert.Contains(t, result, "Restore actions folder", "agent job should have restore step in dev mode with external root checkout")
		assert.Contains(t, result, "repository: github/gh-aw", "restore step should checkout github/gh-aw")
		assert.Contains(t, result, "actions/setup", "restore step should checkout actions/setup")
		assert.Contains(t, result, "clean: false", "restore step should set clean: false to avoid workspace cleanup removing .git")
	})

	t.Run("restore step NOT added in dev mode with external subdirectory checkout only", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		compiler.settings.actionMode = ActionModeDev

		data := makeData([]*CheckoutConfig{
			{Repository: "other/repo", Path: "libs/other"},
		})

		agent, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
		require.NoError(t, err, "generateMainJobSteps should not error")

		result := renderAgentSteps(t, agent)
		assert.NotContains(t, result, "Restore actions folder", "agent job should NOT have restore step when external checkout uses a subdirectory")
	})

	t.Run("restore step NOT added in dev mode with no external checkouts", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		compiler.settings.actionMode = ActionModeDev

		data := makeData(nil)

		agent, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
		require.NoError(t, err, "generateMainJobSteps should not error")

		result := renderAgentSteps(t, agent)
		assert.NotContains(t, result, "Restore actions folder", "agent job should NOT have restore step when no external checkouts")
	})

	t.Run("restore step NOT added in action mode even with external root checkout", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		compiler.settings.actionMode = ActionModeAction

		data := makeData([]*CheckoutConfig{
			{Repository: "githubnext/gh-aw-side-repo"},
		})

		agent, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
		require.NoError(t, err, "generateMainJobSteps should not error")

		result := renderAgentSteps(t, agent)
		assert.NotContains(t, result, "Restore actions folder", "agent job should NOT have restore step in action mode")
	})
}

// TestMemoryRestoreStepsOrderBeforeCustomSteps asserts that cache-memory and repo-memory
// restore steps are emitted before user custom steps so that deterministic steps: code
// can read memory without requiring an LLM turn.
func TestMemoryRestoreStepsOrderBeforeCustomSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Prompt:      PromptConfig{MarkdownContent: "Test prompt"},
		Engine:      &EngineConfig{ID: "copilot"},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default", Key: "memory-test-${{ github.run_id }}"},
				},
			}, Repo: &RepoMemoryConfig{
				Memories: []RepoMemoryEntry{
					{
						ID:         "default",
						BranchName: "memory/default",
					},
				},
			}},
		},
		Steps: testSteps(t, `steps:
  - name: My Custom Step
    run: echo "hello"`),
	}

	built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), data, nil, nil)
	require.NoError(t, err, "generateMainJobSteps should not error")

	result := renderAgentSteps(t, built)

	// Locate the positions of the key markers in the generated YAML.
	cacheMemoryPos := strings.Index(result, "Cache memory file share")
	repoMemoryPos := strings.Index(result, "Clone repo-memory branch")
	customStepPos := strings.Index(result, "My Custom Step")

	require.Greater(t, cacheMemoryPos, -1, "cache-memory setup comment should be present in output")
	require.Greater(t, repoMemoryPos, -1, "repo-memory clone step should be present in output")
	require.Greater(t, customStepPos, -1, "custom step should be present in output")

	assert.Less(t, cacheMemoryPos, customStepPos,
		"cache-memory restore steps must appear before custom steps")
	assert.Less(t, repoMemoryPos, customStepPos,
		"repo-memory restore steps must appear before custom steps")
}
