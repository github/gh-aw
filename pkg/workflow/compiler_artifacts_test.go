//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
)

func TestMCPScriptsPostAgentPlacement(t *testing.T) {
	compiler := newJobBuilderCompiler()
	engine := NewCopilotEngine()
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}
	data.MCPScripts.Tools = map[string]*MCPScriptToolConfig{"echo": {Run: "echo ok"}}
	outputs := compiler.collectPostAgentOutputs(data, engine, constants.AgentStdioLogPath, nil)
	logs := slices.Index(outputs.artifactPaths, constants.TmpMcpLogsDir)
	require.GreaterOrEqual(t, logs, 0)
	assert.Equal(t, logs+1, slices.Index(outputs.artifactPaths, constants.TmpMcpScriptsLogsDir))

	var summary strings.Builder
	built := &agentResult{}
	compiler.generateSummarySteps(data, &summary, built, engine, outputs.summaryStep)
	text := renderAgentSteps(t, built, summary.String())
	scripts := strings.Index(text, "Parse MCP Scripts logs")
	require.GreaterOrEqual(t, scripts, 0)
	assert.Less(t, scripts, strings.Index(text, "Parse MCP Gateway logs"))
}

func TestClaimAgentArtifactPreservesRawClaimOutputsWhenStaging(t *testing.T) {
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		Tools:       &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		SafeOutputs: &SafeOutputsConfig{CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{}},
	}
	paths := newJobBuilderCompiler().collectPostAgentOutputs(data, NewCopilotEngine(), constants.AgentStdioLogPath, nil).artifactPaths
	for _, extension := range secretRedactionScannedExtensions {
		assert.Contains(t, paths, constants.WorkQueueClaimArtifactsPath+"/**/*"+extension)
	}
	assert.NotContains(t, paths, constants.WorkQueueClaimArtifactsPath+"/*/aw-*.patch")
	assert.NotContains(t, paths, constants.WorkQueueClaimArtifactsPath+"/*/aw-*.bundle")
	assert.Contains(t, paths, constants.WorkQueueFinishIntentPath)
	assert.Contains(t, paths, constants.WorkQueueIntentPath)
}

func TestUnifiedArtifactUploadRequiresProtectedParserSuccess(t *testing.T) {
	compiler := newJobBuilderCompiler()
	var protected strings.Builder
	compiler.generateUnifiedArtifactUpload(compiler.stepOrderTracker, &protected, []string{"/tmp/gh-aw/agent-session.jsonl"}, "", &WorkflowData{}, true)
	assert.Contains(t, protected.String(), "steps.parse_agent_logs.outcome == 'success'")

	var unprotected strings.Builder
	compiler.generateUnifiedArtifactUpload(compiler.stepOrderTracker, &unprotected, []string{"/tmp/gh-aw/agent-session.jsonl"}, "", &WorkflowData{}, false)
	assert.NotContains(t, unprotected.String(), "parse_agent_logs")
}

func TestAWFReflectArtifactRequiresVerifiedStaging(t *testing.T) {
	for _, arcDind := range []bool{false, true} {
		t.Run(map[bool]string{false: "standard", true: "arc-dind"}[arcDind], func(t *testing.T) {
			data := &WorkflowData{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}}}
			if arcDind {
				data.Runner = runner.Config{Topology: runner.TopologyArcDind}
			}
			compiler := newJobBuilderCompiler()
			paths := compiler.collectPostAgentOutputs(data, NewCopilotEngine(), "/tmp/gh-aw/agent-stdio.log", nil).artifactPaths
			reflectPath := buildConditionalAWFReflectArtifactPath(arcDind)
			require.Contains(t, paths, reflectPath)
			assert.Contains(t, reflectPath, "steps.awf_reflect_summary.outputs.artifact_ready == 'true'")
			assert.NotContains(t, paths, constants.AWFReflectFilePath.String())
			assert.NotContains(t, paths, constants.AWFReflectFilePathExpr)
			assert.Empty(t, recoveryArtifactScanRoots([]string{reflectPath}))
			assert.True(t, isPathScannedBySecretRedaction(reflectPath))
			assert.False(t, isPathScannedBySecretRedaction(strings.ReplaceAll(reflectPath, "sandbox/firewall/awf-reflect.json", "../../outside.json")))

			var summary, upload strings.Builder
			compiler.generateAWFReflectSummary(&summary)
			compiler.generateUnifiedArtifactUpload(compiler.stepOrderTracker, &upload, paths, "", data, false)
			assert.Contains(t, summary.String(), "id: awf_reflect_summary")
			assert.Contains(t, upload.String(), reflectPath)
		})
	}
}

func TestProtectedSessionCapturePublicationPipeline(t *testing.T) {
	for _, protected := range []bool{false, true} {
		t.Run(map[bool]string{false: "shared", true: "protected"}[protected], func(t *testing.T) {
			dir := testutil.TempDir(t, "protected-publication")
			capture := "false"
			if protected {
				capture = "true"
			}
			definition := `---
engine:
  id: protected-test
  display-name: Protected Test
  auth:
    - role: api-key
      secret: CAPTURE_TEST_SECRET
  behaviors:
    execution:
      command-name: protected-test
      protected-session-capture: ` + capture + `
    log-parser: |
      function parseLog() { return { markdown: "verified", logEntries: [{ type: "assistant.message", data: { content: "verified" } }] }; }
---
`
			require.NoError(t, os.WriteFile(filepath.Join(dir, "engine.md"), []byte(definition), 0o600))
			content := `---
on: workflow_dispatch
strict: false
permissions:
  contents: read
engine:
  id: protected-test
env:
  GLOBAL_SECRET: ${{ secrets.CAPTURE_GLOBAL_SECRET }}
imports: [engine.md]
safe-outputs:
  threat-detection:
    engine: copilot
  create-issue:
    max: 1
---
Test protected publication.
`
			source := filepath.Join(dir, "capture.md")
			require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(source))
			lock, err := os.ReadFile(filepath.Join(dir, "capture.lock.yml"))
			require.NoError(t, err)
			workflow := string(lock)
			require.Equal(t, 1, strings.Count(workflow, "      - name: Parse agent logs for step summary\n"))
			parserStep := extractWorkflowStepByName(t, workflow, "Parse agent logs for step summary")
			ingestStep := extractWorkflowStepByName(t, workflow, "Ingest agent output")
			fallbackStep := extractWorkflowStepByName(t, workflow, "Upload agent output fallback artifact")
			uploadStep := extractWorkflowStepByName(t, workflow, "Upload agent artifacts")
			parserPosition := strings.Index(workflow, "      - name: Parse agent logs for step summary\n")
			redactionPosition := strings.Index(workflow, "      - name: Redact secrets in logs\n")
			ingestPosition := strings.Index(workflow, "      - name: Ingest agent output\n")
			if protected {
				assert.Contains(t, parserStep, "        if: always() && steps.agentic_execution.outcome != 'skipped'\n")
				assert.Less(t, parserPosition, redactionPosition)
				assert.Less(t, parserPosition, ingestPosition)
				assert.Contains(t, parserStep, `GH_AW_SECRET_NAMES: "CAPTURE_GLOBAL_SECRET,CAPTURE_TEST_SECRET,`)
				assert.Contains(t, parserStep, "SECRET_CAPTURE_TEST_SECRET: ${{ secrets.CAPTURE_TEST_SECRET }}")
				assert.Contains(t, parserStep, "SECRET_CAPTURE_GLOBAL_SECRET: ${{ secrets.CAPTURE_GLOBAL_SECRET }}")
				assert.Contains(t, ingestStep, `GH_AW_PROTECTED_SESSION_CAPTURE: "1"`)
				for _, step := range []string{ingestStep, fallbackStep, uploadStep} {
					assert.Contains(t, step, "steps.parse_agent_logs.outcome == 'success'")
				}
			} else {
				assert.Contains(t, parserStep, "        if: always()\n")
				assert.Less(t, redactionPosition, ingestPosition)
				assert.Less(t, ingestPosition, parserPosition)
				assert.NotContains(t, parserStep, "SECRET_CAPTURE_TEST_SECRET:")
				for _, step := range []string{ingestStep, fallbackStep, uploadStep} {
					assert.NotContains(t, step, "parse_agent_logs")
					assert.NotContains(t, step, "GH_AW_PROTECTED_SESSION_CAPTURE")
				}
			}
		})
	}
}

func TestArtifactDownloadSingleArtifactUsesExactName(t *testing.T) {
	steps := renderedSharedSteps(buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: "detection",
		DownloadPath: "/tmp/gh-aw/threat-detection/",
		StepName:     "Download detection artifact",
		StepID:       "download-detection-artifact",
	}, getActionPin))

	assert.Contains(t, steps, "name: detection", "single-artifact downloads should use exact names to avoid ambiguous multi-match merges")
	assert.NotContains(t, steps, "pattern: detection", "single-artifact downloads should not use pattern matching")
	assert.NotContains(t, steps, "merge-multiple: true", "single-artifact downloads should not merge multiple matches")
}

func TestArtifactDownloadFallbackUsesPatternWhenSupported(t *testing.T) {
	steps := renderedSharedSteps(buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:     "agent",
		FallbackArtifact: "agent-output-fallback",
		DownloadPath:     "/tmp/gh-aw/",
		StepName:         "Download agent output artifact",
	}, getActionPin))

	assert.Contains(t, steps, `pattern: "{agent,agent-output-fallback}"`, "fallback downloads should intentionally match both candidate artifact names")
	assert.Contains(t, steps, "merge-multiple: true", "fallback downloads should merge both candidate artifact contents")
	assert.NotContains(t, steps, "name: agent\n", "fallback downloads should not use exact-name downloads when pattern matching is supported")
}

func TestArtifactDownloadFallbackUsesNameWithDownloadArtifactV3(t *testing.T) {
	steps := renderedSharedSteps(buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:     "agent",
		FallbackArtifact: "agent-output-fallback",
		DownloadPath:     "/tmp/gh-aw/",
		StepName:         "Download agent output artifact",
	}, func(string) string {
		return "actions/download-artifact@a9bc5e6ef2cb54c177f32aa5726adaa15e7e2d59 # v3.1.0"
	}))

	assert.Contains(t, steps, "name: agent\n", "download-artifact v3 only supports exact name downloads")
	assert.NotContains(t, steps, "pattern:", "download-artifact v3 should not receive unsupported pattern input")
	assert.NotContains(t, steps, "merge-multiple:", "download-artifact v3 should not receive unsupported merge-multiple input")
}

func TestDownloadArtifactInputLinesUsePatternOnlyWhenSupported(t *testing.T) {
	v4Lines := renderedSharedStep(mergedArtifactDownload("Download evals", "evals", "out", "actions/download-artifact@abc123 # v4.3.0"))
	assert.Contains(t, v4Lines, "pattern: evals")
	assert.Contains(t, v4Lines, "merge-multiple: true")
	assert.NotContains(t, v4Lines, "name: evals")

	v3Lines := renderedSharedStep(mergedArtifactDownload("Download evals", "evals", "out", "actions/download-artifact@abc123 # v3.1.0"))
	assert.Contains(t, v3Lines, "name: evals")
	assert.NotContains(t, v3Lines, "pattern: evals")
	assert.NotContains(t, v3Lines, "merge-multiple: true")
}

// TestPullRequestForksArrayFilter tests the pull_request forks: []string filter functionality with glob support
func TestPostStepsIndentationFix(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "post-steps-indentation-test")

	// Test case with various post-steps configurations
	testContent := `---
on: push
permissions:
  contents: read
  issues: read
  pull-requests: read
tools:
  github:
    allowed: [list_issues]
post-steps:
  - name: First Post Step
    run: echo "first"
  - name: Second Post Step
    uses: actions/upload-artifact@v4 # SHA will be pinned
    with:
      name: test-artifact
      path: test-file.txt
      retention-days: 7
  - name: Third Post Step
    if: success()
    run: |
      echo "multiline"
      echo "script"
engine: claude
strict: false
---

# Test Post Steps Indentation

Test post-steps indentation fix.
`

	testFile := filepath.Join(tmpDir, "test-post-steps-indentation.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()

	// Compile the workflow
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Unexpected error compiling workflow: %v", err)
	}

	// Read the generated lock file
	lockFile := filepath.Join(tmpDir, "test-post-steps-indentation.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read generated lock file: %v", err)
	}

	lockContent := string(content)

	// Verify all post-steps are present
	if !strings.Contains(lockContent, "- name: First Post Step") {
		t.Error("Expected post-step 'First Post Step' to be in generated workflow")
	}
	if !strings.Contains(lockContent, "- name: Second Post Step") {
		t.Error("Expected post-step 'Second Post Step' to be in generated workflow")
	}
	// Note: "Third Post Step" has an 'if' condition, so it appears as "name: Third Post Step" not "- name:"
	if !strings.Contains(lockContent, "name: Third Post Step") {
		t.Error("Expected post-step 'Third Post Step' to be in generated workflow")
	}

	// Verify indentation is correct (6 spaces for list items, 8 for properties)
	// Only check non-comment lines (frontmatter is embedded as comments)
	lines := strings.Split(lockContent, "\n")
	for i, line := range lines {
		// Skip comment lines
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(line, "- name: First Post Step") {
			// Check that this line has exactly 6 leading spaces
			if !strings.HasPrefix(line, "      - name: First Post Step") {
				t.Errorf("Line %d: Expected 6 spaces before '- name: First Post Step', got: %q", i+1, line)
			}
			// Check the next non-comment line (run:) has 8 spaces
			for j := i + 1; j < len(lines); j++ {
				nextTrimmed := strings.TrimLeft(lines[j], " \t")
				if strings.HasPrefix(nextTrimmed, "#") {
					continue
				}
				nextLine := lines[j]
				if strings.Contains(nextLine, "run:") && !strings.HasPrefix(nextLine, "        run:") {
					t.Errorf("Line %d: Expected 8 spaces before 'run:', got: %q", j+1, nextLine)
				}
				break
			}
		}
		if strings.Contains(line, "- name: Second Post Step") {
			// Check that this line has exactly 6 leading spaces
			if !strings.HasPrefix(line, "      - name: Second Post Step") {
				t.Errorf("Line %d: Expected 6 spaces before '- name: Second Post Step', got: %q", i+1, line)
			}
			// Check subsequent non-comment lines have correct indentation
			checkIdx := 0
			for j := i + 1; j < len(lines) && checkIdx < 2; j++ {
				nextTrimmed := strings.TrimLeft(lines[j], " \t")
				if strings.HasPrefix(nextTrimmed, "#") {
					continue
				}
				if checkIdx == 0 && strings.Contains(lines[j], "uses:") {
					if !strings.HasPrefix(lines[j], "        uses:") {
						t.Errorf("Line %d: Expected 8 spaces before 'uses:', got: %q", j+1, lines[j])
					}
					checkIdx++
				} else if checkIdx == 1 && strings.Contains(lines[j], "with:") {
					if !strings.HasPrefix(lines[j], "        with:") {
						t.Errorf("Line %d: Expected 8 spaces before 'with:', got: %q", j+1, lines[j])
					}
					checkIdx++
				}
			}
		}
	}

	t.Log("Post-steps indentation verified successfully")
}

func TestPromptUploadArtifact(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "prompt-upload-test")

	// Create a test markdown file with basic frontmatter
	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
strict: false
---

# Test Prompt Upload

This workflow should generate a unified artifact upload step that includes the prompt.
`

	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the generated lock file
	lockFile := stringutil.MarkdownToLockFile(testFile)
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	lockYAML := string(lockContent)

	// Verify that the unified artifact upload step is present
	if !strings.Contains(lockYAML, "- name: Upload agent artifacts") {
		t.Error("Expected 'Upload agent artifacts' step to be in generated workflow")
	}

	// Verify the upload step uses the correct action
	if !strings.Contains(lockYAML, "uses: actions/upload-artifact@") { // SHA varies
		t.Error("Expected 'actions/upload-artifact' action to be used")
	}

	// Verify the unified artifact name
	if !strings.Contains(lockYAML, "name: agent\n") {
		t.Error("Expected artifact name to be 'agent'")
	}

	// Verify the prompt path is included in the unified upload
	if !strings.Contains(lockYAML, "/tmp/gh-aw/aw-prompts/prompt.txt") {
		t.Error("Expected prompt path '/tmp/gh-aw/aw-prompts/prompt.txt' to be in unified upload")
	}

	// Verify the upload step has the if-no-files-found configuration set to ignore
	if !strings.Contains(lockYAML, "if-no-files-found: ignore") {
		t.Error("Expected 'if-no-files-found: ignore' in upload step")
	}

	// Verify the upload step runs always (with if: always())
	uploadStepIndex := strings.Index(lockYAML, "- name: Upload agent artifacts")
	if uploadStepIndex == -1 {
		t.Fatal("Upload agent artifacts step not found")
	}

	// Check for "if: always()" in the section after the upload step name
	afterUploadStep := lockYAML[uploadStepIndex:]
	nextStepIndex := strings.Index(afterUploadStep[20:], "- name:")
	if nextStepIndex == -1 {
		nextStepIndex = len(afterUploadStep) - 20
	}
	uploadStepSection := afterUploadStep[:20+nextStepIndex]

	if !strings.Contains(uploadStepSection, "if: always()") {
		t.Error("Expected 'if: always()' in upload agent artifacts step")
	}

	// Verify continue-on-error is set
	if !strings.Contains(uploadStepSection, "continue-on-error: true") {
		t.Error("Expected 'continue-on-error: true' in upload agent artifacts step")
	}

	t.Log("Unified artifact upload step verified successfully (includes prompt)")
}

func TestAmbientFoldersIncludedInActivationArtifact(t *testing.T) {
	tmpDir := testutil.TempDir(t, "ambient-folders-artifact-test")
	sharedDir := filepath.Join(tmpDir, "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}
	sharedContent := `---
ambient-folders:
  - .squad
jobs:
  activation:
    pre-steps:
      - name: Create ambient folder
        run: |
          mkdir -p .squad
          echo team > .squad/team.md
---

# Shared ambient folder setup
`
	if err := os.WriteFile(filepath.Join(sharedDir, "ambient.md"), []byte(sharedContent), 0644); err != nil {
		t.Fatal(err)
	}

	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
imports:
  - shared/ambient.md
ambient-folders:
  - src/context
---

# Test Ambient Folders
`
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	for _, stepName := range []string{
		constants.ActivationStageAmbientFoldersStepName,
		"Restore ambient folders from activation artifact",
	} {
		step := extractWorkflowStepByName(t, lockYAML, stepName)
		assert.Contains(t, step, "\n          GH_AW_AMBIENT_FOLDERS: \".squad src/context\"\n", stepName)
		assert.Contains(t, step, "/tmp/gh-aw/ambient-folders", stepName)
	}
}

func TestAmbientFoldersRestoredAfterCustomCheckout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "ambient-folders-custom-checkout-test")
	sharedDir := filepath.Join(tmpDir, "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}
	sharedContent := `---
ambient-folders:
  - .squad
jobs:
  activation:
    pre-steps:
      - name: Create ambient folder
        run: |
          mkdir -p .squad
          echo team > .squad/team.md
---

# Shared ambient folder setup
`
	if err := os.WriteFile(filepath.Join(sharedDir, "ambient.md"), []byte(sharedContent), 0644); err != nil {
		t.Fatal(err)
	}

	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
imports:
  - shared/ambient.md
steps:
  - name: Custom checkout
    uses: actions/checkout@v4
---

# Test Ambient Folders With Custom Checkout
`
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)
	checkoutIndex := strings.Index(lockYAML, "name: Custom checkout")
	if checkoutIndex == -1 {
		t.Fatalf("Expected custom checkout step in compiled workflow, got:\n%s", lockYAML)
	}
	restoreIndex := strings.LastIndex(lockYAML, "Restore ambient folders from activation artifact")
	if restoreIndex == -1 {
		t.Fatalf("Expected ambient restore step in compiled workflow, got:\n%s", lockYAML)
	}
	if restoreIndex < checkoutIndex {
		t.Fatalf("Expected final ambient restore after custom checkout; checkout index %d, restore index %d", checkoutIndex, restoreIndex)
	}
}

func TestPatchIncludedInArtifactWhenThreatDetectionEnabled(t *testing.T) {
	// When push-to-pull-request-branch is staged, usesPatchesAndCheckouts() returns false.
	// But if threat detection is enabled, the detection job needs patches for security
	// analysis, so aw-*.patch must still be included in the agent artifact.
	tmpDir := testutil.TempDir(t, "patch-artifact-test")

	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: claude
strict: false
safe-outputs:
  push-to-pull-request-branch:
    staged: true
---

# Test Patch Upload

Push some changes.
`

	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(testFile)
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	lockYAML := string(lockContent)

	// Find the Upload agent artifacts step and verify aw-*.patch is in its paths
	uploadIdx := strings.Index(lockYAML, "- name: Upload agent artifacts")
	if uploadIdx == -1 {
		t.Fatal("Upload agent artifacts step not found")
	}

	// Extract the section up to the next step
	afterUpload := lockYAML[uploadIdx:]
	nextStep := strings.Index(afterUpload[30:], "- name:")
	if nextStep == -1 {
		nextStep = len(afterUpload) - 30
	}
	uploadSection := afterUpload[:30+nextStep]

	if !strings.Contains(uploadSection, "/tmp/gh-aw/aw-*.patch") {
		t.Error("Expected '/tmp/gh-aw/aw-*.patch' in unified artifact upload when threat detection is enabled with staged push-to-pull-request-branch")
	}
	if !strings.Contains(uploadSection, "/tmp/gh-aw/aw-*.bundle") {
		t.Error("Expected '/tmp/gh-aw/aw-*.bundle' in unified artifact upload when threat detection is enabled with staged push-to-pull-request-branch")
	}
}

// TestAgentOutputFallbackArtifact verifies that safe-output processing does not depend on the
// large "agent" artifact upload succeeding: a small dedicated artifact carries the agent output
// and accounting evidence, and downstream jobs match both artifacts when downloading. See
// gh-aw#53099, where a timed-out upload of the agent artifact silently dropped every safe output.
func TestAgentOutputFallbackArtifact(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-output-fallback-test")

	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
graders: {}
safe-outputs:
  create-issue:
  create-pull-request-artifact:
    max: 1
---

# Test Agent Output Fallback

Body.
`

	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	agentJob := extractJobSection(lockYAML, string(constants.AgentJobName))
	assert.Equal(t, 1, strings.Count(agentJob, "id: redact_secrets\n"))
	redactionSection := extractWorkflowStepByName(t, lockYAML, "Redact secrets in logs")
	assert.Contains(t, redactionSection, "id: redact_secrets")
	assert.Equal(t, 1, strings.Count(redactionSection, "id: redact_secrets"))
	assert.Less(t, strings.Index(lockYAML, "id: redact_secrets"), strings.Index(lockYAML, "- name: Upload agent output fallback artifact"))
	assert.Less(t, strings.Index(agentJob, "id: collect_output"), strings.Index(agentJob, "- name: Copy Safe Outputs"))
	assert.Less(t, strings.Index(agentJob, "id: copy_safe_outputs"), strings.Index(agentJob, "- name: Upload PR artifact images"))
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Copy Safe Outputs"), "steps.collect_output.outcome == 'success'")
	assert.NotContains(t, extractWorkflowStepByName(t, lockYAML, "Copy Safe Outputs"), "|| true")
	detectionJob := extractJobSection(lockYAML, string(constants.DetectionJobName))
	assert.Contains(t, detectionJob, "safe-outputs-pr-artifact-images")
	assert.Contains(t, detectionJob, "needs.agent.outputs.pr_artifact_images_requested == 'true'")
	assert.Less(t, strings.Index(detectionJob, "- name: Download PR artifact images"), strings.Index(detectionJob, "- name: Prepare threat detection files"))
	assert.Contains(t, detectionJob, "stage_detection_images.cjs")

	uploadSection := extractWorkflowStepByName(t, lockYAML, "Upload agent output fallback artifact")
	assert.Contains(t, uploadSection, "if: always() && steps.redact_secrets.outcome == 'success'")
	assert.Contains(t, uploadSection, "steps.collect_output.outcome == 'success'")
	assert.Contains(t, uploadSection, "steps.copy_safe_outputs.outcome == 'success'")
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload agent artifacts"), "steps.collect_output.outcome == 'success'")
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload agent artifacts"), "steps.copy_safe_outputs.outcome == 'success'")
	for _, expected := range []string{
		"name: agent-output-fallback\n",
		"/tmp/gh-aw/agent_output.json",
		"/tmp/gh-aw/safeoutputs.jsonl",
		"/tmp/gh-aw/agent_execution.json",
		"/tmp/gh-aw/agent-errors.jsonl",
		"/tmp/gh-aw/agent_usage.jsonl",
		"/tmp/gh-aw/agent_usage.json",
		"/tmp/gh-aw/agent/harness_retry.json",
		"/tmp/gh-aw/agent/routing-refusal.json",
		"/tmp/gh-aw/agent/upstream-errors-fallback.jsonl",
		"/tmp/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl",
		"/tmp/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl",
		"/tmp/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl",
		"/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
		"/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
		"/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl",
		"/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json",
		"/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl",
		"/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl",
		"/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/adaptive-selection.jsonl",
		"/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json",
		constants.AWFResolvedConfigFilePath.String(),
		"if-no-files-found: ignore",
		"continue-on-error: true",
	} {
		if !strings.Contains(uploadSection, expected) {
			t.Errorf("Expected %q in fallback upload step, got:\n%s", expected, uploadSection)
		}
	}
	assert.NotContains(t, uploadSection, "/graders/")
	assert.NotContains(t, uploadSection, "sandbox/firewall-audit-logs/api-proxy-logs/agent-runtime/host-outcome.json", "fallback upload must never include agent-writable legacy host-outcome.json")
	assert.Contains(t, lockYAML, "awf_agent_runtime_invocation_id: ${{ steps.redact_secrets.outputs.awf_agent_runtime_invocation_id }}")
	assert.Contains(t, lockYAML, "GH_AW_AWF_RUNTIME_INVOCATION_ID: ${{ needs.agent.outputs.awf_agent_runtime_invocation_id }}")
	assert.Contains(t, lockYAML, "/tmp/gh-aw/usage/agent/host-outcome.json")
	assert.NotContains(t, uploadSection, "upstream-errors.jsonl", "fallback upload must never include raw upstream-errors.jsonl with headers or bodies")
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload agent artifacts"), "/tmp/gh-aw/agent/harness_retry.json")

	// The fallback artifact must be uploaded before the (large, failure-prone) agent artifact.
	uploadIdx := strings.Index(lockYAML, "- name: Upload agent output fallback artifact")
	agentUploadIdx := strings.Index(lockYAML, "- name: Upload agent artifacts")
	if agentUploadIdx == -1 {
		t.Fatal("Upload agent artifacts step not found")
	}
	if uploadIdx > agentUploadIdx {
		t.Error("Expected the agent output fallback upload to come before the unified agent artifact upload")
	}

	// Downstream jobs must match both artifacts so the agent output is still found when the
	// unified agent artifact upload failed.
	if !strings.Contains(lockYAML, `pattern: "{agent,agent-output-fallback}"`) {
		t.Error("Expected agent output download to match both the agent and fallback artifacts")
	}
	if !strings.Contains(lockYAML, "merge-multiple: true") {
		t.Error("Expected 'merge-multiple: true' so both artifacts extract into the same directory")
	}
}

func TestAgentOutputFallbackArtifactArcDind(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-output-fallback-arc-dind-test")
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
runner:
  topology: arc-dind
graders: {}
safe-outputs:
  create-issue:
---

# Test ARC/DinD Agent Output Fallback
`
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	uploadSection := extractWorkflowStepByName(t, string(lockContent), "Upload agent output fallback artifact")

	for _, expected := range []string{
		"${{ runner.temp }}/gh-aw/agent_output.json",
		"${{ runner.temp }}/gh-aw/agent-errors.jsonl",
		"${{ runner.temp }}/gh-aw/agent_usage.jsonl",
		"${{ runner.temp }}/gh-aw/agent/harness_retry.json",
		"${{ runner.temp }}/gh-aw/agent/routing-refusal.json",
		"${{ runner.temp }}/gh-aw/agent/upstream-errors-fallback.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl",
		"${{ runner.temp }}/gh-aw/sandbox/firewall/audit/api-proxy-logs/adaptive-selection.jsonl",
		"${{ runner.temp }}/gh-aw/awf-resolved-config.json",
	} {
		assert.Contains(t, uploadSection, expected)
	}
	assert.NotContains(t, uploadSection, "/tmp/gh-aw/")
	assert.NotContains(t, uploadSection, "upstream-errors.jsonl")
	consolidation := extractWorkflowStepByName(t, string(lockContent), "Consolidate artifacts for ARC/DinD")
	assert.Less(t, strings.Index(string(lockContent), "Consolidate artifacts for ARC/DinD"), strings.Index(string(lockContent), "id: validate_final_recovery_envelopes"))
	assert.Less(t, strings.Index(string(lockContent), "id: validate_final_recovery_envelopes"), strings.Index(string(lockContent), "Upload agent output fallback artifact"))
	assert.Contains(t, uploadSection, "steps.validate_final_recovery_envelopes.outcome == 'success'")
	assert.Contains(t, consolidation, `bash "${RUNNER_TEMP}/gh-aw/actions/safe_copy.sh" tree --no-clobber --exclude actions /tmp/gh-aw "${RUNNER_TEMP}/gh-aw" || true`)
	assert.Contains(t, consolidation, `bash "${RUNNER_TEMP}/gh-aw/actions/safe_copy.sh" file "${RUNNER_TEMP}/gh-aw/sandbox/agent/harness_retry.json" "${RUNNER_TEMP}/gh-aw/agent/harness_retry.json" || true`)
	assert.Contains(t, consolidation, `bash "${RUNNER_TEMP}/gh-aw/actions/safe_copy.sh" file "${RUNNER_TEMP}/gh-aw/sandbox/agent/harness_retry.json" "/tmp/gh-aw/agent/harness_retry.json" || true`)
	assert.NotContains(t, consolidation, "cp -a")
}

func TestSampledAgentExecutionEvidenceReachesUsageArtifact(t *testing.T) {
	tmpDir := testutil.TempDir(t, "sampled-agent-accounting-test")
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
safe-outputs:
  create-issue:
    samples:
      - title: Sampled issue
        body: Deterministic sample
---

# Sampled Agent Accounting
`
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewFileCompiler(CompilerOptions{UseSamples: true})
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	assert.Contains(t, lockYAML, "Replay safe-outputs samples (deterministic)")
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Initialize agent execution evidence"), `"state":"not_started"`)
	assert.NotContains(t, lockYAML, "Mark agent execution started")
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload agent output fallback artifact"), agentExecutionEvidencePath)
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload agent output fallback artifact"), agentExecutionExitCodePath)
	assert.Contains(t, lockYAML, `pattern: "{agent,agent-output-fallback}"`)
	assert.Contains(t, extractWorkflowStepByName(t, lockYAML, "Upload usage artifact"), "/tmp/gh-aw/usage/agent/execution.json")
}

func TestAgentArtifactExcludesUserGeneratedDirectory(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-artifact-paths-test")
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
---

# Test Agent Artifact Paths

Body.
`
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)
	agentJob := extractJobSection(lockYAML, string(constants.AgentJobName))
	assert.Equal(t, 1, strings.Count(agentJob, "id: redact_secrets\n"))
	redactionSection := extractWorkflowStepByName(t, lockYAML, "Redact secrets in logs")
	assert.Contains(t, redactionSection, "id: redact_secrets")
	assert.Less(t, strings.Index(lockYAML, "id: redact_secrets"), strings.Index(lockYAML, "- name: Upload agent artifacts"))
	uploadSection := extractWorkflowStepByName(t, agentJob, "Upload agent artifacts")
	assert.Contains(t, uploadSection, "if: always() && steps.redact_secrets.outcome == 'success'")

	for _, expected := range []string{
		constants.TmpMcpLogsDir,
		constants.TmpSandboxAgentLogsDir,
		constants.AgentStdioLogPath,
		constants.AWFProxyLogsDir.String() + "/",
		constants.AWFAuditDir.String() + "/",
		constants.AWFResolvedConfigFilePath.String(),
	} {
		assert.Contains(t, uploadSection, expected)
	}
	assert.NotContains(t, uploadSection, "\n            "+constants.TmpGhAwAgentDir+"\n")
}

func TestAgentOutputFallbackArtifact_NoSafeOutputs(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-output-fallback-no-safe-outputs-test")

	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
---

# Test No Agent Output Fallback

Body.
`

	testFile := filepath.Join(tmpDir, "test-workflow.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	if strings.Contains(lockYAML, "Upload agent output fallback artifact") {
		t.Error("Expected no fallback artifact upload when safe-outputs is not declared")
	}
}

func TestAgentOutputFallbackArtifact_AdaptiveRoutingWithoutExplicitSafeOutputs(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-output-fallback-adaptive-test")
	testContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
model: router
model-routing:
  adaptive: true
strict: false
---

# Adaptive Routing Fallback

Body.
`
	testFile := filepath.Join(tmpDir, "adaptive-fallback.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err)
	require.True(t, data.ModelPolicy.AdaptiveSetting.Enabled)
	require.True(t, data.SafeOutputs == nil || data.SafeOutputs.AutoInjectedCreateIssue)

	lockYAML, err := compiler.CompileToYAML(data, testFile)
	require.NoError(t, err)

	uploadSection := extractWorkflowStepByName(t, lockYAML, "Upload agent output fallback artifact")
	assert.Contains(t, uploadSection, "if: always() && steps.redact_secrets.outcome == 'success' && steps.validate_recovery_envelopes.outcome == 'success' && steps.validate_final_recovery_envelopes.outcome == 'success'")
	assert.Contains(t, uploadSection, "name: agent-output-fallback\n")
	for _, rel := range []string{
		"agent-errors.jsonl",
		"agent/routing-refusal.json",
		"agent/upstream-errors-fallback.jsonl",
		"sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl",
		"sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl",
		"sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl",
		"sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
		"sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
		"sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl",
		"sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json",
		"sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl",
		"sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl",
		"sandbox/firewall/audit/api-proxy-logs/adaptive-selection.jsonl",
		"sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json",
	} {
		assert.Contains(t, uploadSection, "/tmp/gh-aw/"+rel)
	}
	assert.NotContains(t, uploadSection, "sandbox/firewall-audit-logs/api-proxy-logs/agent-runtime/host-outcome.json")
	assert.NotContains(t, uploadSection, "upstream-errors.jsonl")
	assert.Less(t, strings.Index(lockYAML, "- name: Upload agent output fallback artifact"), strings.Index(lockYAML, "- name: Upload agent artifacts"))
	assert.Contains(t, lockYAML, `pattern: "{agent,agent-output-fallback}"`)

	// Direct unit checks: adaptive opt-in emits fallback even when SafeOutputs is nil,
	// including ARC/DinD path rewriting.
	var nilSafeOutputs strings.Builder
	newJobBuilderCompiler().generateAgentOutputFallbackUpload(NewStepOrderTracker(), &nilSafeOutputs, &WorkflowData{
		ModelPolicy: modelpolicy.Resolved{AdaptiveSetting: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true}},
	}, "", false)
	assert.Contains(t, nilSafeOutputs.String(), "name: agent-output-fallback\n")

	var arcDindAdaptive strings.Builder
	newJobBuilderCompiler().generateAgentOutputFallbackUpload(NewStepOrderTracker(), &arcDindAdaptive, &WorkflowData{
		ModelPolicy: modelpolicy.Resolved{AdaptiveSetting: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true}},
		Runner:      runner.Config{Topology: runner.TopologyArcDind},
	}, "", false)
	assert.Contains(t, arcDindAdaptive.String(), "${{ runner.temp }}/gh-aw/agent/routing-refusal.json")
	assert.Contains(t, arcDindAdaptive.String(), "${{ runner.temp }}/gh-aw/agent/upstream-errors-fallback.jsonl")
	assert.Contains(t, arcDindAdaptive.String(), "${{ runner.temp }}/gh-aw/sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl")
	assert.NotContains(t, arcDindAdaptive.String(), "/tmp/gh-aw/")
}
