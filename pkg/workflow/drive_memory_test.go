//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestExtractDriveMemoryConfig(t *testing.T) {
	tests := []struct {
		name         string
		raw          any
		wantDrives   int
		wantErr      string
		wantDiskSize string
	}{
		{name: "null enables default", raw: nil, wantDrives: 1},
		{name: "true enables default", raw: true, wantDrives: 1},
		{name: "false disables", raw: false, wantDrives: 0},
		{
			name: "object configuration",
			raw: map[string]any{
				"drive-name":   "agent-state",
				"disk-size":    "20G",
				"prefetch":     true,
				"restore-only": true,
			},
			wantDrives: 1,
		},
		{
			name: "multiple drives",
			raw: []any{
				map[string]any{"id": "default"},
				map[string]any{"id": "reference"},
			},
			wantDrives: 2,
		},
		{
			name: "duplicate IDs",
			raw: []any{
				map[string]any{"id": "notes"},
				map[string]any{"id": "notes"},
			},
			wantErr: "duplicate drive-memory id",
		},
		{
			name:    "unsafe ID",
			raw:     []any{map[string]any{"id": "../../outside"}},
			wantErr: "invalid drive-memory id",
		},
		{
			name:    "unsafe drive name",
			raw:     map[string]any{"drive-name": "../outside"},
			wantErr: "invalid drive-memory drive-name",
		},
		{
			name:    "invalid allowed extension",
			raw:     map[string]any{"allowed-extensions": []any{".json", "invalid"}},
			wantErr: `invalid allowed-extension "invalid"`,
		},
		{
			name:    "non-object array entry",
			raw:     []any{"notes"},
			wantErr: "array entries must be objects",
		},
		{
			name:       "disk size without suffix",
			raw:        map[string]any{"disk-size": "500"},
			wantDrives: 1,
		},
		{
			name:    "disk size with invalid suffix",
			raw:     map[string]any{"disk-size": "1GB"},
			wantErr: "invalid drive-memory disk-size",
		},
		{
			name:         "disk size with lowercase suffix is normalized",
			raw:          map[string]any{"disk-size": "100m"},
			wantDrives:   1,
			wantDiskSize: "100M",
		},
		{
			name:         "disk size with surrounding whitespace is trimmed",
			raw:          map[string]any{"disk-size": "  100M  "},
			wantDrives:   1,
			wantDiskSize: "100M",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := testDecodeDriveMemory(&ToolsConfig{
				DriveMemory: &DriveMemoryToolConfig{Raw: tt.raw},
			})
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, config)
			require.Len(t, config.Drives, tt.wantDrives)
			if tt.wantDrives > 0 {
				assert.NotEmpty(t, config.Drives[0].DriveName)
			}
			if tt.wantDiskSize != "" {
				assert.Equal(t, tt.wantDiskSize, config.Drives[0].DiskSize)
			}
		})
	}
}

func TestDriveMemoryPathsRejectUnsafeIDs(t *testing.T) {
	assert.Equal(t, "/tmp/gh-aw/drive-memory", driveMemoryDirFor("default"))
	assert.Equal(t, "/tmp/gh-aw/drive-memory-notes", driveMemoryDirFor("notes"))
	assert.Equal(t, ".gh-aw-drive-memory-notes", driveMemoryMountPathFor("notes"))
	assert.NotContains(t, driveMemoryDirFor("../outside"), "../")
	assert.NotContains(t, driveMemoryMountPathFor("nested/path"), "/")
}

func TestDriveMemoryEmitsExperimentalWarning(t *testing.T) {
	compiler := NewCompiler(WithVersion("dev"))
	compiler.batchMode = true
	emitExperimentalFeatureWarnings(&compiler.report, compiler.batchMode, &WorkflowData{
		Tools: &ToolsConfig{Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: memory.DefaultDriveEntries()}}},
	})

	assert.Equal(t, 1, compiler.BatchReport().FeatureUsage["Using experimental feature: drive-memory"])
	assert.Positive(t, compiler.BatchReport().WarningCount)
}

func TestValidateDriveMemoryRuntime(t *testing.T) {
	driveConfig := &DriveMemoryConfig{Drives: memory.DefaultDriveEntries()}
	tests := []struct {
		name    string
		data    *WorkflowData
		wantErr string
	}{
		{
			name: "default runner",
			data: &WorkflowData{Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}}},
		},
		{
			name: "ubuntu-latest runner",
			data: &WorkflowData{RunsOn: "runs-on: ubuntu-latest", Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}}},
		},
		{
			name:    "unsupported runner",
			data:    &WorkflowData{RunsOn: "runs-on: windows-latest", Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}}},
			wantErr: "requires runs-on: ubuntu-latest",
		},
		{
			name:    "main job container",
			data:    &WorkflowData{Container: "container: node:24", Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}}},
			wantErr: "cannot be used with a job container",
		},
		{
			name: "custom restore job runner",
			data: &WorkflowData{
				Jobs: map[string]any{
					"reader": map[string]any{"restore-memory": true, "runs-on": "self-hosted"},
				},
				Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}},
			},
			wantErr: "jobs.reader.restore-memory requires runs-on: ubuntu-latest",
		},
		{
			name: "custom restore job container",
			data: &WorkflowData{
				Jobs: map[string]any{
					"reader": map[string]any{"restore-memory": true, "container": "node:24"},
				},
				Tools: &ToolsConfig{Memory: memory.Config{Drive: driveConfig}},
			},
			wantErr: "jobs.reader.restore-memory cannot use drive-memory with a job container",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDriveMemoryRuntime(tt.data)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestGenerateDriveMemorySteps(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{
			Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{
				{
					ID:                "default",
					DriveName:         "agent-state",
					DiskSize:          "20G",
					Prefetch:          true,
					AllowedExtensions: []string{".json"},
				},
				{
					ID:                "reference",
					DriveName:         "shared-reference",
					RestoreOnly:       true,
					AllowedExtensions: []string{".md"},
				},
			}}},
		},
	}

	var setup strings.Builder
	setup.WriteString(renderedSharedSteps(driveMemorySteps(driveEntries(data.EffectiveTools().Memory.Drive), driveSetup{pin: func(action string) string { return action + "@test-pin" }, integrity: cacheIntegrityLevel(data.EffectiveTools().GitHub), detection: IsDetectionJobEnabled(data.SafeOutputs)})))
	setupYAML := setup.String()
	assert.Contains(t, setupYAML, "actions/gh-drives-preview/checkout@")
	assert.Contains(t, setupYAML, "drive-name: agent-state")
	assert.Contains(t, setupYAML, "disk-size: 20G")
	assert.Contains(t, setupYAML, "prefetch: true")
	assert.Contains(t, setupYAML, "write: true")
	assert.Contains(t, setupYAML, "drive-name: shared-reference")
	assert.Contains(t, setupYAML, "write: false")
	assert.Contains(t, setupYAML, "ln -s \"$GITHUB_WORKSPACE/.gh-aw-drive-memory\" \"/tmp/gh-aw/drive-memory\"")
	assert.Contains(t, setupYAML, `GH_AW_MIN_INTEGRITY: "none"`)

	var persist strings.Builder
	testDrivePersistence(&persist, data, func(action string) string { return action + "@test-pin" })
	persistYAML := persist.String()
	assert.Contains(t, persistYAML, "actions/gh-drives-preview/commit@")
	assert.Contains(t, persistYAML, "if: success()")
	assert.NotContains(t, persistYAML, "if: always()")
	assert.NotContains(t, persistYAML, "shared-reference")

	prompt := buildDriveMemoryPromptSection(data.EffectiveTools().Memory.Drive)
	require.NotNil(t, prompt)
	assert.Contains(t, prompt.Content, "/tmp/gh-aw/drive-memory/")
	assert.Contains(t, prompt.Content, "/tmp/gh-aw/drive-memory-reference/")
	assert.Contains(t, prompt.Content, "read-only")
}

func TestCopilotDriveMemoryAddDirWithoutCacheMemory(t *testing.T) {
	args := (&CopilotEngine{}).buildCopilotFeatureArgs(NewMainEngineRun(&WorkflowData{
		Tools: &ToolsConfig{Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{ID: "notes"}}}}},
	}), nil, nil)

	assert.Contains(t, args, "--add-dir")
	assert.Contains(t, args, "/tmp/gh-aw/drive-memory-notes/")
}

func TestDriveMemoryPersistenceWithoutValidationUsesDefaultSuccessCondition(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{
			Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{
				ID:        "default",
				DriveName: "agent-state",
			}}}},
		},
	}

	var persist strings.Builder
	testDrivePersistence(&persist, data, func(action string) string { return action + "@test-pin" })

	assert.Contains(t, persist.String(), "Commit drive-memory file share (default)")
	assert.Contains(t, persist.String(), "actions/gh-drives-preview/commit@test-pin")
	assert.NotContains(t, persist.String(), "if:")
}

// TestDriveMemoryValidationConfigAndGeneratedSteps mirrors
// TestCacheMemoryValidationConfigAndGeneratedSteps and
// TestRepoMemoryValidationConfigAndGeneratedSteps to confirm the script-based
// custom validation hook is wired uniformly for drive-memory too: parsed from
// config, passed through as VALIDATION_SCRIPT_B64 to validate_memory_step.cjs,
// and gating persistence on the validation step's outcome.
func TestDriveMemoryValidationConfigAndGeneratedSteps(t *testing.T) {
	config, err := testDecodeDriveMemory(&ToolsConfig{
		DriveMemory: &DriveMemoryToolConfig{Raw: []any{
			map[string]any{
				"id":         "default",
				"drive-name": "agent-state",
				"validation": map[string]any{
					"script":          "if (!fs.existsSync(path.join(memoryRoot, 'index.json'))) throw new Error('missing index');",
					"timeout-minutes": 1,
				},
			},
			map[string]any{
				"id":         "schema",
				"drive-name": "agent-state-schema",
				"validation": map[string]any{
					"json-schemas": []any{
						map[string]any{"file": "state.json", "format": "json", "schema": map[string]any{"type": "object"}},
					},
				},
			},
		}},
	})
	require.NoError(t, err)
	require.NotNil(t, config)
	require.Len(t, config.Drives, 2)
	require.NotNil(t, config.Drives[0].Validation)
	assert.Equal(t, 1, config.Drives[0].Validation.TimeoutMinutes)
	require.NotNil(t, config.Drives[1].Validation)
	assert.Empty(t, config.Drives[1].Validation.Script)
	require.Len(t, config.Drives[1].Validation.JSONSchemas, 1)

	data := &WorkflowData{Tools: &ToolsConfig{Memory: memory.Config{Drive: config}}}

	validationYAML := renderedSharedSteps(driveValidations(config.Drives, getActionPin))
	assert.Contains(t, validationYAML, "Validate drive-memory file types (default)")
	assert.Contains(t, validationYAML, "VALIDATION_SCRIPT_B64:")
	assert.Contains(t, validationYAML, `MEMORY_JSON_SCHEMAS_REQUIRED: "true"`)
	assert.Contains(t, validationYAML, "validate_memory_step.cjs")
	assert.Contains(t, validationYAML, "id: "+driveMemoryValidationStepID("default"))
	assert.Contains(t, validationYAML, "id: "+driveMemoryValidationStepID("schema"))

	var persist strings.Builder
	testDrivePersistence(&persist, data, func(action string) string { return action + "@test-pin" })
	assert.Contains(t, persist.String(), "steps."+driveMemoryValidationStepID("default")+".outcome == 'success'")
	assert.Contains(t, persist.String(), "steps."+driveMemoryValidationStepID("schema")+".outcome == 'success'")
}

func TestDriveMemoryRestorePreservesIntegrityLevel(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		Tools: &ToolsConfig{
			GitHub: &GitHubToolConfig{
				MinIntegrity: GitHubIntegrityApproved,
			},
			Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: memory.DefaultDriveEntries()}},
		},
	}

	steps := renderedSharedSteps(driveRestoreSteps(data.EffectiveTools(), compiler.getActionPin))
	assert.Contains(t, steps, `GH_AW_MIN_INTEGRITY: "approved"`)
	assert.Contains(t, steps, "write: false")
}

func TestAuthoredDrivePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "drive.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
strict: false
tools:
  drive-memory:
    restore-only: true
post-steps:
  - uses: actions/gh-drives-preview/commit@c9163b96f9720dc55e0de19b37028ae22dcfa42a
jobs:
  reader:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - uses: actions/gh-drives-preview/checkout@c9163b96f9720dc55e0de19b37028ae22dcfa42a
  writer:
    runs-on: ubuntu-latest
    restore-memory: true
    permissions: write-all
    steps:
      - uses: actions/gh-drives-preview/checkout@c9163b96f9720dc55e0de19b37028ae22dcfa42a
        with:
          write: ${{ true }}
  publisher:
    runs-on: ubuntu-latest
    restore-memory: true
    permissions:
      contents: read
      id-token: write
      drives: write
    steps:
      - uses: actions/gh-drives-preview/checkout@c9163b96f9720dc55e0de19b37028ae22dcfa42a
      - uses: actions/gh-drives-preview/commit@c9163b96f9720dc55e0de19b37028ae22dcfa42a
---
Use drive memory.
`), 0o600))
	var diagnostics strings.Builder
	require.NoError(t, NewCompiler(WithDiagnosticSink(&diagnostics)).CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "drive.lock.yml"))
	require.NoError(t, err)
	reader := extractJobSection(string(lock), "reader")
	require.Contains(t, reader, "contents: read")
	assert.NotContains(t, reader, "id-token:")
	assert.NotContains(t, reader, "drives:")
	assert.Contains(t, diagnostics.String(), `Job "reader" uses a drive action directly. Declare the missing permissions: id-token: write, drives: read.`)
	assert.NotContains(t, diagnostics.String(), `Job "writer"`)
	assert.Contains(t, extractJobSection(string(lock), "writer"), "drives: write")
	assert.Contains(t, extractJobSection(string(lock), "publisher"), "drives: write")
	assert.Contains(t, extractJobSection(string(lock), "agent"), "drives: read")
	assert.Contains(t, diagnostics.String(), `Job "agent" uses a drive action directly. Declare the missing permissions: drives: write.`)
}

func TestAuthoredDriveAccessWithoutMemory(t *testing.T) {
	steps := []any{map[string]any{"uses": "actions/gh-drives-preview/commit@v1"}}
	data := &WorkflowData{
		Jobs: map[string]any{"pre-activation": map[string]any{"pre-steps": steps}},
		SafeOutputs: &SafeOutputsConfig{
			Actions: map[string]*SafeOutputActionConfig{"publish": {
				ResolvedRef: "actions/gh-drives-preview/checkout@v1",
				Inputs:      map[string]*ActionYAMLInput{"write": {}},
			}},
			Jobs:            map[string]*SafeJobConfig{"publish-state": {Steps: steps}},
			ThreatDetection: &ThreatDetectionConfig{PostSteps: steps},
		},
	}

	agentSteps, err := data.AgentJobSteps()
	require.NoError(t, err)
	access := authoredDriveAccess(agentSteps, data.Triggers.ActivationHooks.Steps, data.Jobs, data.SafeOutputs, isWorkQueueParticipant(data))
	for _, name := range []string{"pre_activation", "safe_outputs", "publish_state", "detection"} {
		assert.Equal(t, PermissionWrite, access[name], name)
	}
}

func TestCompileParallelDrivePermissions(t *testing.T) {
	for _, section := range []string{"post-steps", "custom job"} {
		levels := []string{"read"}
		if section == "custom job" {
			levels = append(levels, "write")
		}
		for _, action := range []struct{ name, uses, inputs string }{
			{"commit", "commit", ""},
			{"writable checkout", "checkout", "\n            with:\n              write: true"},
			{"expression checkout", "checkout", "\n            with:\n              write: ${{ inputs.write }}"},
		} {
			for _, declared := range levels {
				t.Run(section+"/"+action.name+"/"+declared, func(t *testing.T) {
					steps := `  - parallel:
      - parallel:
          - uses: actions/gh-drives-preview/` + action.uses + `@c9163b96f9720dc55e0de19b37028ae22dcfa42a` + action.inputs + "\n"
					job := "agent"
					sectionYAML := "post-steps:\n" + steps
					if section == "custom job" {
						job = "writer"
						sectionYAML = `jobs:
  writer:
    runs-on: ubuntu-latest
    restore-memory: true
    permissions:
      contents: read
      id-token: write
      drives: ` + declared + `
    steps:
` + "    " + strings.ReplaceAll(strings.TrimSuffix(steps, "\n"), "\n", "\n    ") + "\n"
					}
					source := `---
on:
  workflow_dispatch:
    inputs:
      write:
        type: boolean
        default: true
strict: false
permissions:
  contents: read
  id-token: write
  drives: read
tools:
  drive-memory:
    restore-only: true
` + sectionYAML + "---\nRead memory.\n"
					var diagnostics strings.Builder
					compiler := NewCompiler(WithDiagnosticSink(&diagnostics), WithNoEmit(true), WithSkipValidation(false), WithLint(true))
					path := filepath.Join(t.TempDir(), "drive.md")
					data, err := compiler.ParseWorkflowString(source, path)
					require.NoError(t, err)
					lock, err := compiler.CompileToYAML(data, path)
					require.NoError(t, err)
					assert.Contains(t, extractJobSection(lock, job), "drives: "+declared)
					warning := `Job "` + job + `" uses a drive action directly. Declare the missing permissions: drives: write.`
					if declared == "read" {
						assert.Contains(t, diagnostics.String(), warning)
					} else {
						assert.NotContains(t, diagnostics.String(), warning)
					}
				})
			}
		}
	}
}

func TestAuthoredDriveMaskingHook(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mask.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
strict: false
tools:
  drive-memory:
    restore-only: true
secret-masking:
  steps:
    - uses: actions/gh-drives-preview/commit@c9163b96f9720dc55e0de19b37028ae22dcfa42a
---
Read memory.
`), 0o600))
	var diagnostics strings.Builder
	require.NoError(t, NewCompiler(WithDiagnosticSink(&diagnostics)).CompileWorkflow(path))
	assert.Contains(t, diagnostics.String(), `Job "agent" uses a drive action directly. Declare the missing permissions: drives: write.`)
	assert.Equal(t, 1, strings.Count(diagnostics.String(), "uses a drive action directly"))
}

func TestCompileDriveMemoryWorkflow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "drive-memory")
	workflowPath := filepath.Join(tmpDir, "drive.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Drive memory
on: workflow_dispatch
engine: copilot
strict: false
tools:
  drive-memory:
    drive-name: agent-state
    disk-size: 20G
    prefetch: true
---

Use drive memory.
`), 0o644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "drive.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(lockContent)

	assert.Contains(t, lockYAML, "actions/gh-drives-preview/checkout@c9163b96f9720dc55e0de19b37028ae22dcfa42a")
	assert.Contains(t, lockYAML, "actions/gh-drives-preview/commit@c9163b96f9720dc55e0de19b37028ae22dcfa42a")
	assert.Contains(t, lockYAML, "drives: write")
	assert.Contains(t, lockYAML, "id-token: write")
	assert.Contains(t, lockYAML, "contents: read")
	assert.Contains(t, lockYAML, "/tmp/gh-aw/drive-memory/")
	assert.NotContains(t, lockYAML, updateDriveMemoryJobName+":")
	assert.Contains(t, extractJobSection(lockYAML, "agent"), "actions/gh-drives-preview/commit@")
}

func TestCompileDriveMemoryThreatDetectionWorkflow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "drive-memory-threat-detection")
	workflowPath := filepath.Join(tmpDir, "drive.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Drive memory with threat detection
on: workflow_dispatch
engine: copilot
strict: false
tools:
  drive-memory: true
safe-outputs:
  create-issue:
  threat-detection: true
---

Use drive memory.
`), 0o644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "drive.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(lockContent)
	agentSection := extractJobSection(lockYAML, "agent")
	updateSection := extractJobSection(lockYAML, updateDriveMemoryJobName)

	assert.Contains(t, agentSection, "write: false")
	assert.Contains(t, agentSection, "Capture drive-memory baseline")
	assert.Contains(t, agentSection, "Upload drive-memory data as artifact")
	assert.Contains(t, agentSection, "Upload drive-memory baseline")
	assert.Contains(t, agentSection, "drives: read")
	assert.NotContains(t, agentSection, "actions/gh-drives-preview/commit@")
	assert.Contains(t, updateSection, "runs-on: ubuntu-latest")
	assert.Contains(t, updateSection, "needs.detection.outputs.detection_success == 'true'")
	assert.Contains(t, updateSection, "drives: write")
	assert.Contains(t, updateSection, "Check drive-memory for concurrent updates")
	assert.Contains(t, updateSection, "refusing to overwrite a newer version")
	assert.Contains(t, updateSection, "Download drive-memory artifact")
	assert.Contains(t, updateSection, "actions/gh-drives-preview/commit@")
}

func TestCompileRestoreOnlyDriveMemoryWorkflow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "drive-memory-restore-only")
	workflowPath := filepath.Join(tmpDir, "drive.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Restore-only drive memory
on: workflow_dispatch
engine: copilot
strict: false
tools:
  drive-memory:
    restore-only: true
---

Read drive memory.
`), 0o644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "drive.lock.yml"))
	require.NoError(t, err)
	agentSection := extractJobSection(string(lockContent), "agent")

	assert.Contains(t, agentSection, "write: false")
	assert.Contains(t, agentSection, "drives: read")
	assert.NotContains(t, agentSection, "actions/gh-drives-preview/commit@")
	assert.NotContains(t, string(lockContent), updateDriveMemoryJobName+":")
}

func TestDriveMemoryThreatDetectionJob(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		Tools: &ToolsConfig{
			Memory: memory.Config{Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{
				ID:                "default",
				DriveName:         "agent-state",
				AllowedExtensions: []string{".json"},
			}}}},
		},
	}

	var setup strings.Builder
	setup.WriteString(renderedSharedSteps(driveMemorySteps(driveEntries(data.EffectiveTools().Memory.Drive), driveSetup{pin: getActionPin, integrity: cacheIntegrityLevel(data.EffectiveTools().GitHub), detection: IsDetectionJobEnabled(data.SafeOutputs)})))
	assert.Contains(t, setup.String(), "write: false")

	var upload strings.Builder
	testDrivePersistence(&upload, data, getActionPin)
	assert.Contains(t, upload.String(), "name: drive-memory")
	assert.Contains(t, upload.String(), "include-hidden-files: true")

	jobs := NewJobManager()
	name, err := compiler.buildUpdateDriveMemoryJobWrapper(jobs, data, true)
	job, _ := jobs.GetJob(name)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Equal(t, "runs-on: ubuntu-latest", job.RunsOn)
	assert.Equal(t, PermissionWrite, job.storage.drive)
	assert.Contains(t, strings.Join(job.stepFragments(), "\n"), "actions/gh-drives-preview/commit@")
	assert.Equal(t, driveMemoryAcceptedCondition, job.If)

	node, err := conditions.ParseExpression(job.If)
	require.NoError(t, err)
	for _, agentResult := range []string{"success", "failure", "cancelled", "skipped", ""} {
		for _, detectionResult := range []string{"success", "failure", "cancelled", "skipped", ""} {
			for _, accepted := range []string{"true", "false", ""} {
				for _, event := range append(append([]string{}, validGitHubEventTypes...), "", "future_event") {
					values := map[string]string{
						"github.event_name":                         event,
						"needs.agent.result":                        agentResult,
						"needs.detection.result":                    detectionResult,
						"needs.detection.outputs.detection_success": accepted,
					}
					want := agentResult == "success" && detectionResult == "success" && accepted == "true"
					assert.Equal(t, want, evaluateDetectionRedactionGate(t, node, values),
						"event=%q agent=%q detection=%q detection_success=%q", event, agentResult, detectionResult, accepted)
				}
			}
		}
	}

	name, err = compiler.buildUpdateDriveMemoryJobWrapper(jobs, data, false)
	require.NoError(t, err)
	assert.Empty(t, name, "without detection, persistence remains in the agent job")
}

func TestDriveMemoryUpdateCheckoutStepIDsAreUnique(t *testing.T) {
	compiler := NewCompiler()
	steps := strings.Join([]string{
		renderedSharedStep(buildDriveMemoryUpdateSteps(compiler.standaloneSteps().references().generated, "", DriveMemoryEntry{ID: "a-b"})[0]),
		renderedSharedStep(buildDriveMemoryUpdateSteps(compiler.standaloneSteps().references().generated, "", DriveMemoryEntry{ID: "a_b"})[0]),
	}, "\n")

	assert.Contains(t, steps, "id: checkout_drive_612d62")
	assert.Contains(t, steps, "id: checkout_drive_615f62")
}

func TestDriveMemoryInputsRoundTrip(t *testing.T) {
	drives := []DriveMemoryEntry{{ID: "notes", DriveName: "a: b #2", DiskSize: "100", AllowedExtensions: []string{"a'b"}}}
	setup := driveMemorySteps(drives, driveSetup{pin: getActionPin})
	var save strings.Builder
	commits := testMemoryUploads(&save, &WorkflowData{}, getActionPin).drive(drives, false)
	require.True(t, commits)
	var steps []struct {
		With map[string]any    `yaml:"with"`
		Env  map[string]string `yaml:"env"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(renderedSharedSteps(setup)+save.String()), &steps))
	require.Len(t, steps, 4)
	assert.Equal(t, "100", steps[0].With["disk-size"])
	assert.Equal(t, "a'b", steps[2].Env["GH_AW_ALLOWED_EXTENSIONS"])
	for _, step := range []int{0, 3} {
		assert.Equal(t, "a: b #2", steps[step].With["drive-name"])
		assert.Equal(t, driveMemoryMountPathFor("notes"), steps[step].With["path"])
	}

	setup = driveMemorySteps(drives, driveSetup{pin: getActionPin, detection: true})
	save.Reset()
	require.False(t, testMemoryUploads(&save, &WorkflowData{}, getActionPin).drive(drives, true))
	require.NoError(t, yaml.Unmarshal([]byte(renderedSharedSteps(setup)+save.String()), &steps))
	require.Len(t, steps, 7)
	assert.Equal(t, 1, steps[2].With["retention-days"])
	assert.Equal(t, 1, steps[6].With["retention-days"])
}

func testDrivePersistence(out *strings.Builder, data *WorkflowData, pin func(string) string) bool {
	return testMemoryUploads(out, data, pin).drive(driveEntries(data.EffectiveTools().Memory.Drive), IsDetectionJobEnabled(data.SafeOutputs))
}
