//go:build !integration

package workflow

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompilePolicy_SplitPrecedence(t *testing.T) {
	tests := []struct {
		name      string
		fileSplit bool
		explicit  bool
		split     bool
		source    bool
		resolved  bool
		want      bool
	}{
		{name: "file default", fileSplit: true, want: true},
		{name: "explicit true", explicit: true, split: true, want: true},
		{name: "explicit false", fileSplit: true, explicit: true},
		{name: "parsed split", source: true, resolved: true, want: true},
		{name: "parsed non-split", fileSplit: true, source: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{SplitSet: tt.explicit, Split: tt.split}
			data.WorkflowPolicy.Split = tt.resolved
			if tt.source {
				data.Document.Source = &model.SourceDocument{}
			}
			settings := NewCompiler().bindBuildSettings(data, fileInputs{split: tt.fileSplit})
			assert.Equal(t, tt.want, settings.split)
		})
	}
}

func TestCompilePolicy_BuildKeepsResolvedSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	host := NewCompiler()
	data := &WorkflowData{}
	data.WorkflowPolicy.ImportedSamples = true
	file := host.inputsFor(host.split, "example.md")
	file.split = true
	build, err := host.beginCompilation(data, file)
	require.NoError(t, err)
	defer host.finishOperation(&build.settings)

	other := &WorkflowData{}
	other.WorkflowPolicy, err = resolveWorkflowPolicy(map[string]any{"strict": false}, nil)
	require.NoError(t, err)
	assert.True(t, build.settings.workflowStrict(other.WorkflowPolicy))
	assert.True(t, build.settings.effectiveUseSamples(other))
	assert.True(t, build.settings.split)
	assert.False(t, host.workflowStrict(other.WorkflowPolicy))
	assert.False(t, host.effectiveUseSamples(other))
	assert.False(t, host.split)
}

func TestCompilePolicy_SamplesForPinServicesDoesNotLoadRepoConfig(t *testing.T) {
	c := NewCompiler()
	c.useSamples = true

	assert.True(t, c.pinServices().useSamples)
	assert.Nil(t, c.repoConfig, "reading the samples flag must not replace the repository pins")
	require.NoError(t, c.repoConfigErr)
}

func TestCompilePolicy_BoundGatesAcrossDryRun(t *testing.T) {
	t.Chdir(t.TempDir())
	writeAWJSON(t, ".", `{"admission":true,"model_routing":{"adaptive":true}}`)
	const path = "triage.md"
	c := newHostContractCompiler(t, "file", path)
	source := adaptiveRoutingSource("\n  workflow_dispatch:\n  admission: false\n  stop-after: +1d", "")
	writeWorkflowFile(t, ".", path, source)
	data, err := c.ParseWorkflowFile(path)
	require.NoError(t, err)
	before := snapshotWorkflowData(data)

	// The lock appeared after parsing. Use its deadline, not the relative
	// declaration or the time at which the source was parsed.
	const deadline = "2030-01-02 03:04:05"
	require.NoError(t, os.WriteFile("triage.lock.yml", []byte("GH_AW_STOP_TIME: "+deadline+"\n"), 0o600))
	compile := func(dry bool) string {
		t.Helper()
		c.dryRun = dry
		require.NoError(t, c.CompileWorkflowData(data, path))
		content, err := os.ReadFile("triage.lock.yml")
		require.NoError(t, err)
		lock := string(content)
		require.Contains(t, lock, `GH_AW_STOP_TIME: "`+deadline+`"`)
		metadata, _, err := ExtractMetadataFromLockFile(lock)
		require.NoError(t, err)
		require.NotNil(t, metadata)
		require.Equal(t, deadline, metadata.StopTime)
		require.Contains(t, lock, "activation_admission.cjs")
		require.Contains(t, lock, "conclusion_admission.cjs")
		agent := extractJobSection(lock, "agent")
		require.Equal(t, !dry, strings.Contains(agent, "GH_AW_ADMISSION_RESULT: ${{ needs.activation.outputs.admission-result }}"))
		require.Equal(t, !dry, strings.Contains(agent, prepareRoutingHistoryStepID))
		require.Equal(t, before, snapshotWorkflowData(data))
		return lock
	}
	normal := compile(false)
	compile(true)
	require.Equal(t, normal, compile(false))
}

func TestCompilePolicy_DirectInput(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "workflow.md"
	data := &WorkflowData{
		DisplayName: "Workflow",
		Triggers:    TriggerSummary{YAML: "on:\n  workflow_dispatch:"},
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-24.04",
		Document:    WorkflowDocument{RawMarkdown: "Review the repository.\n", FrontmatterYAML: "on: workflow_dispatch"},
	}
	normal := newHostContractCompiler(t, "file", path)
	normal.actionMode = ActionModeDev
	dry := newHostContractCompiler(t, "file", path)
	dry.dryRun = true
	dry.environmentOverride = "preview"

	data.WorkflowPolicy.Features = map[string]any{"action-mode": "invalid"}
	before := snapshotWorkflowData(data)
	_, err := normal.CompileToYAML(data, path)
	require.ErrorContains(t, err, "invalid action-mode feature flag")
	_, dryErr := dry.CompileToYAML(data, path)
	require.EqualError(t, dryErr, err.Error())
	require.Equal(t, before, snapshotWorkflowData(data))

	data.WorkflowPolicy.Features["action-mode"] = "script"
	before = snapshotWorkflowData(data)
	first, err := normal.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, first, `bash "${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/setup.sh"`)
	restricted, err := dry.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, restricted, `GH_AW_INFO_DRY_RUN: "true"`)
	require.Contains(t, extractJobSection(restricted, "agent"), `environment: "preview"`)
	again, err := normal.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Equal(t, first, again)
	require.Equal(t, before, snapshotWorkflowData(data))

	data.WorkflowPolicy.Features = nil
	next, err := normal.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, next, "uses: ./actions/setup")
}

func TestCompilePolicy_NextParseDoesNotInheritStrictness(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{NoEmit: true})
	data, err := c.ParseWorkflowString("---\non: workflow_dispatch\n---\nCompile with default strictness.\n", "strict.md")
	require.NoError(t, err)
	_, err = c.CompileToYAML(data, "strict.md")
	require.NoError(t, err)

	_, err = c.ParseWorkflowString("---\non: workflow_dispatch\nstrict: false\ncheck-for-updates: false\n---\nParse without strictness.\n", "non-strict.md")
	require.NoError(t, err)
}

func TestCompilePolicy_EarlyPreImportStrictValidationTiming(t *testing.T) {
	dir := t.TempDir()
	// Shared import declares invalid imported permissions (rejected during import
	// merging), while main workflow violates strict write permissions. When CLI or
	// repo strictness is active, pre-import strict validation must fail first;
	// without host strictness, execution proceeds into import merging.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\npermissions:\n  issues: write\n---\n"), 0o600))
	source := `---
strict: false
on: workflow_dispatch
engine: copilot
imports:
  - shared.md
permissions:
  contents: write
---
Run strict pre-import check.
`
	path := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	cliStrict := NewFileCompiler(CompilerOptions{StrictMode: true, NoEmit: true})
	err := cliStrict.CompileWorkflow(path)
	require.ErrorContains(t, err, "strict mode: write permission 'contents: write' is not allowed")

	repoRoot := t.TempDir()
	writeAWJSON(t, repoRoot, `{"strict":true}`)
	repoStrict := NewFileCompiler(CompilerOptions{NoEmit: true})
	repoStrict.gitRoot = repoRoot
	_, idErr := repoStrict.ResolveEffectiveEngineID(source, path)
	require.ErrorContains(t, idErr, "strict mode: write permission 'contents: write' is not allowed")
	_, configErr := repoStrict.ResolveEffectiveEngineConfig(source, path)
	require.EqualError(t, configErr, idErr.Error())
	err = repoStrict.CompileWorkflow(path)
	require.ErrorContains(t, err, "strict mode: write permission 'contents: write' is not allowed")

	nonStrict := NewFileCompiler(CompilerOptions{NoEmit: true})
	err = nonStrict.CompileWorkflow(path)
	require.ErrorContains(t, err, "permission validation failed")
}

func TestCompilePolicy_EngineOverrideSkipsBundledImportAndPreservesTiming(t *testing.T) {
	const source = `---
on: workflow_dispatch
engine: pi
tools:
  github: false
---
Override bundled engine.
`
	var diag bytes.Buffer
	compiler := NewFileCompiler(CompilerOptions{
		EngineOverride: "copilot",
		NoEmit:         true,
		DiagnosticSink: &diag,
	})
	id, err := compiler.ResolveEffectiveEngineID(source, "override.md")
	require.NoError(t, err)
	require.Equal(t, "copilot", id)
	require.Contains(t, diag.String(), "Command line --engine copilot overrides markdown file engine: pi")
	diag.Reset()
	data, err := compiler.ParseWorkflowString(source, "override.md")
	require.NoError(t, err)
	require.NotNil(t, data.Engine)
	assert.Equal(t, "copilot", data.Engine.ID)
	assert.Empty(t, data.Document.ImportedFiles, "--engine override must skip injecting bundled pi engine import")
	assert.Contains(t, diag.String(), "Command line --engine copilot overrides markdown file engine: pi")

	// Without --engine override, string-form `engine: pi` still injects its bundled import.
	plain := NewFileCompiler(CompilerOptions{NoEmit: true})
	plainData, err := plain.ParseWorkflowString(source, "plain.md")
	require.NoError(t, err)
	require.NotNil(t, plainData.Engine)
	assert.Equal(t, "pi", plainData.Engine.ID)
	assert.Contains(t, plainData.Document.ImportedFiles, builtinEnginePath("pi"))
}

func TestCompilePolicy_SamplesReplayDoesNotLeakAcrossCompiles(t *testing.T) {
	const source = `---
on: workflow_dispatch
engine: copilot
tools:
  github: false
safe-outputs:
  create-issue:
    samples:
      - title: "Deterministic sample issue"
        body: "Sample issue body for deterministic replay verification."
---
Replay samples.
`
	parser := NewFileCompiler(CompilerOptions{NoEmit: true})
	data, err := parser.ParseWorkflowString(source, "samples.md")
	require.NoError(t, err)
	require.False(t, data.WorkflowPolicy.SamplesEnabled())
	require.NotNil(t, data.SafeOutputs)
	require.NotNil(t, data.SafeOutputs.ThreatDetection)

	samplesCompiler := NewFileCompiler(CompilerOptions{UseSamples: true, NoEmit: true})
	samplesYAML, err := samplesCompiler.CompileToYAML(data, "samples.md")
	require.NoError(t, err)
	assert.Contains(t, samplesYAML, "Replay safe-outputs samples (deterministic)")
	assert.NotContains(t, samplesYAML, "\n  detection:\n")

	// Authored workflow data must remain unchanged for a subsequent normal compile.
	assert.False(t, data.WorkflowPolicy.SamplesEnabled())
	require.NotNil(t, data.SafeOutputs.ThreatDetection)

	normalYAML, err := parser.CompileToYAML(data, "samples.md")
	require.NoError(t, err)
	assert.NotContains(t, normalYAML, "Replay safe-outputs samples (deterministic)")
	assert.Contains(t, normalYAML, "\n  detection:\n")

	// Reverse direction: parsing with UseSamples: true (including imported safe outputs)
	// must not drop ThreatDetection from WorkflowData for a subsequent normal compiler.
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
safe-outputs:
  create-issue:
    samples:
      - title: "Imported sample issue"
        body: "Imported sample issue body for deterministic replay verification."
---
`), 0o600))
	mainPath := filepath.Join(dir, "imported-samples.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
tools:
  github: false
imports:
  - shared.md
---
Replay imported samples.
`), 0o600))
	parsedWithSamples, err := samplesCompiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	require.NotNil(t, parsedWithSamples.SafeOutputs)
	require.NotNil(t, parsedWithSamples.SafeOutputs.ThreatDetection, "host UseSamples must not clear ThreatDetection during parse")
	normalFromSamplesParse, err := parser.CompileToYAML(parsedWithSamples, mainPath)
	require.NoError(t, err)
	assert.NotContains(t, normalFromSamplesParse, "Replay safe-outputs samples (deterministic)")
	assert.Contains(t, normalFromSamplesParse, "\n  detection:\n")
}

func TestCompilePolicy_TrialModeBoundOffWorkflowDataAndReusable(t *testing.T) {
	const source = `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
safe-outputs:
  create-pull-request:
---
Run in trial mode.
`
	parser := NewFileCompiler(CompilerOptions{NoEmit: true})
	data, err := parser.ParseWorkflowString(source, "trial.md")
	require.NoError(t, err)

	trialCompiler := NewFileCompiler(CompilerOptions{
		TrialMode:            true,
		TrialLogicalRepoSlug: "org/logical-target",
		NoEmit:               true,
	})
	trialYAML, err := trialCompiler.CompileToYAML(data, "trial.md")
	require.NoError(t, err)
	assert.Contains(t, trialYAML, "GH_AW_TARGET_REPO_SLUG: \"org/logical-target\"")
	assert.Contains(t, trialYAML, `GH_AW_SAFE_OUTPUTS_STAGED: "true"`)
	assert.Contains(t, trialYAML, "- **repository**: org/logical-target")
	assert.NotContains(t, trialYAML, "GH_AW_INFO_DRY_RUN")
	assert.NotContains(t, trialYAML, "permissions: {}\n\ncache-mode: read")

	normalYAML, err := parser.CompileToYAML(data, "trial.md")
	require.NoError(t, err)
	assert.NotContains(t, normalYAML, "org/logical-target")
	assert.NotContains(t, normalYAML, `GH_AW_SAFE_OUTPUTS_STAGED: "true"`)
}

func TestCompilePolicy_DryRunValidatesBeforeNarrowingAndPreservesAuthoredInputs(t *testing.T) {
	const validSource = `---
on:
  issues:
    types: [opened]
  roles: all
  bots: [dependabot]
  reaction: eyes
  status-comment: true
strict: false
engine: copilot
permissions:
  contents: read
  issues: read
env:
  OTEL_SERVICE_NAME: secret-service
  KEEP_VAR: kept
tools:
  github: {}
  cache-memory: true
safe-outputs:
  create-issue:
steps:
  - name: Authored step
    run: echo authored
post-steps:
  - name: Authored post step
    run: echo post
---
Run dry-run without mutating authored data.
`
	parser := NewFileCompiler(CompilerOptions{NoEmit: true})
	data, err := parser.ParseWorkflowString(validSource, "preserve.md")
	require.NoError(t, err)

	data.Tools.GitHub.ReadOnly = false
	origRoles := append([]string(nil), data.Triggers.TriggerAccess.Roles...)
	origBots := append([]string(nil), data.Triggers.TriggerAccess.Bots...)
	origReaction := data.Triggers.ActivationFeedback.Reaction
	origCustomSteps := data.Steps
	origPostSteps := data.PostSteps
	origEnv := data.Env.YAML
	origTriggersYAML := data.Triggers.YAML

	dryCompiler := NewFileCompiler(CompilerOptions{DryRun: true, Approve: true, NoEmit: true})
	dryYAML, err := dryCompiler.CompileToYAML(data, "preserve.md")
	require.NoError(t, err)
	assert.Contains(t, dryYAML, "cache-mode: read")
	assert.Contains(t, dryYAML, `GH_AW_INFO_DRY_RUN: "true"`)
	assert.NotContains(t, dryYAML, "echo authored")
	assert.NotContains(t, dryYAML, "OTEL_SERVICE_NAME")

	// Authored inputs on the caller-owned WorkflowData must remain untouched.
	assert.Equal(t, origRoles, data.Triggers.TriggerAccess.Roles)
	assert.Equal(t, origBots, data.Triggers.TriggerAccess.Bots)
	assert.Equal(t, origReaction, data.Triggers.ActivationFeedback.Reaction)
	assert.Equal(t, origCustomSteps, data.Steps)
	assert.Equal(t, origPostSteps, data.PostSteps)
	assert.Equal(t, origEnv, data.Env.YAML)
	assert.YAMLEq(t, origTriggersYAML, data.Triggers.YAML)
	assert.False(t, data.Tools.GitHub.ReadOnly)
	assert.Nil(t, data.SafeOutputs.Staged)
	assert.False(t, data.EffectiveTools().Memory.Cache.Caches[0].RestoreOnly)

	// Recompiling the same WorkflowData with a normal compiler restores full output.
	normalYAML, err := parser.CompileToYAML(data, "preserve.md")
	require.NoError(t, err)
	assert.Contains(t, normalYAML, "echo authored")
	assert.Contains(t, normalYAML, "OTEL_SERVICE_NAME")
	assert.NotContains(t, normalYAML, `GH_AW_INFO_DRY_RUN: "true"`)

	// Original declarations (e.g. approve-workflow-run missing token) must still
	// fail validation before dry-run narrowing stages safe outputs, both when
	// parsed with a normal compiler and when parsed with the dry-run compiler.
	const invalidSource = `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  approve-workflow-run:
    allowed-workflows: [deploy.yml]
---
Invalid original declaration.
`
	invalidData, err := parser.ParseWorkflowString(invalidSource, "invalid.md")
	require.NoError(t, err)
	_, err = dryCompiler.CompileToYAML(invalidData, "invalid.md")
	require.ErrorContains(t, err, "approve-workflow-run: requires an external github-token or github-app")

	dryParsedInvalid, err := dryCompiler.ParseWorkflowString(invalidSource, "invalid.md")
	require.NoError(t, err)
	assert.Nil(t, dryParsedInvalid.SafeOutputs.Staged, "dry-run parse must not pre-stage SafeOutputs before validation")
	_, err = dryCompiler.CompileToYAML(dryParsedInvalid, "invalid.md")
	require.ErrorContains(t, err, "approve-workflow-run: requires an external github-token or github-app")

	// Combined --use-samples + --dry-run must still validate original authored
	// threat-detection.steps before samples suppression clears ThreatDetection.
	const detectionStepsSource = `---
on: workflow_dispatch
engine: copilot
tools:
  github: false
safe-outputs:
  create-issue:
    samples:
      - title: "Deterministic sample issue"
        body: "Sample issue body for deterministic replay verification."
  threat-detection:
    steps:
      - name: Custom detector step
        run: echo host-side-effect
---
Combined samples and dry-run validation.
`
	detectionData, err := parser.ParseWorkflowString(detectionStepsSource, "combined.md")
	require.NoError(t, err)
	combinedCompiler := NewFileCompiler(CompilerOptions{DryRun: true, UseSamples: true, Approve: true, NoEmit: true})
	_, err = combinedCompiler.CompileToYAML(detectionData, "combined.md")
	require.ErrorContains(t, err, "safe-outputs.threat-detection.steps")
	assert.NotNil(t, detectionData.SafeOutputs.ThreatDetection)
}
