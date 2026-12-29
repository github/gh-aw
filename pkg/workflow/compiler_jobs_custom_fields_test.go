//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/testutil"
)

// ========================================
// Custom Job Field Configuration Tests (runs-on, strategy, container)
// ========================================

func TestJobWorkflowIDPreservesStrings(t *testing.T) {
	for _, id := range []string{"null", "true", "010", "1e3"} {
		t.Run(id, func(t *testing.T) {
			lock := compileAndReadLock(t, filepath.Join(t.TempDir(), id+".md"), `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
tools:
  cache-memory: true
---
Review the content.
`)
			var compiled struct {
				Jobs map[string]struct {
					Env map[string]any `yaml:"env"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yamlv3.Unmarshal([]byte(lock), &compiled))
			const key = "GH_AW_WORKFLOW_ID_SANITIZED"
			require.Contains(t, compiled.Jobs["agent"].Env, key)
			for name, job := range compiled.Jobs {
				if value, ok := job.Env[key]; ok {
					require.Equal(t, id, value, name)
				}
			}
		})
	}
}

func TestReusableJobSecretsPreserveStrings(t *testing.T) {
	jobs := NewJobManager()
	secrets := map[string]string{
		"VERSION": "1.10", "EMPTY": "", "COMMENT": "a #2", "LINES": "a: b\nsecond",
		"TOKEN": "${{ secrets.TOKEN }}", "QUOTED": `"yes"`,
	}
	require.NoError(t, jobs.AddJob(&Job{Name: "report", Uses: "./.github/workflows/report.yml", Secrets: secrets}))
	var output strings.Builder
	require.NoError(t, jobs.WriteJobsYAML(&output))
	var document map[string]map[string]struct {
		Secrets map[string]any `yaml:"secrets"`
	}
	require.NoError(t, yamlv3.Unmarshal([]byte(output.String()), &document))
	for key, value := range secrets {
		require.Equal(t, value, document["jobs"]["report"].Secrets[key], key)
	}
}

func TestAuthoredJobValuesRoundTrip(t *testing.T) {
	for _, value := range []string{"1.10", "1e3", "a #2", "a: b", "yes", "${{ vars.NAME }}", "libs/b: c"} {
		t.Run(value, func(t *testing.T) {
			source := fmt.Sprintf(`---
on:
  workflow_dispatch:
  manual-approval: %[1]q
permissions:
  contents: read
engine: copilot
strict: false
checkout:
  - repository: example-org/content
    path: %[1]q
tools:
  cache-memory:
    key: %[1]q
jobs:
  prepare:
    runs-on: %[1]q
    environment: %[1]q
    concurrency: %[1]q
    env:
      VALUE: %[1]q
    steps:
      - run: echo prepare
  report:
    uses: ./.github/workflows/report.yml
    with:
      text: %[1]q
      count: 42
      enabled: true
safe-outputs:
  jobs:
    publish:
      runs-on: %[1]q
      steps:
        - run: echo publish
---
Review the content.
`, value)
			lock := compileAndReadLock(t, filepath.Join(t.TempDir(), "values.md"), source)
			var compiled struct {
				Jobs map[string]struct {
					Runner      any            `yaml:"runs-on"`
					Environment any            `yaml:"environment"`
					Concurrency any            `yaml:"concurrency"`
					Env         map[string]any `yaml:"env"`
					With        map[string]any `yaml:"with"`
					Steps       []struct {
						With map[string]any `yaml:"with"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yamlv3.Unmarshal([]byte(lock), &compiled))
			jobs := compiled.Jobs
			require.Equal(t, value, jobs["prepare"].Runner)
			require.Equal(t, value, jobs["prepare"].Environment)
			require.Equal(t, value, jobs["prepare"].Concurrency)
			require.Equal(t, value, jobs["prepare"].Env["VALUE"])
			require.Equal(t, value, jobs["activation"].Environment)
			require.Equal(t, value, jobs["publish"].Runner)
			inputs := jobs["report"].With
			require.Equal(t, value, inputs["text"])
			require.EqualValues(t, 42, inputs["count"])
			require.Equal(t, true, inputs["enabled"])

			var paths []any
			var keys []string
			for _, name := range []string{"agent", "update_cache_memory"} {
				for _, step := range jobs[name].Steps {
					paths = append(paths, step.With["path"])
					if key, ok := step.With["key"].(string); ok && strings.HasPrefix(key, "memory-") {
						keys = append(keys, key)
						require.True(t, strings.HasSuffix(key, "-"+value+"-${{ github.run_id }}"), key)
					}
				}
			}
			require.Contains(t, paths, value)
			require.Len(t, keys, 2)
		})
	}
}

func TestAuthoredCacheKeyLineBreak(t *testing.T) {
	lock := compileAndReadLock(t, filepath.Join(t.TempDir(), "memory.md"), `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
tools:
  cache-memory:
    key: "first\nsecond"
---
Review the content.
`)
	var compiled struct {
		Jobs map[string]struct {
			Steps []struct {
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yamlv3.Unmarshal([]byte(lock), &compiled))
	for _, step := range compiled.Jobs["agent"].Steps {
		if key, ok := step.With["key"].(string); ok && strings.HasPrefix(key, "memory-") {
			require.Contains(t, key, "first\nsecond-${{ github.run_id }}")
			require.Contains(t, step.With["restore-keys"], "first\nsecond-")
			return
		}
	}
	t.Fatal("missing cache restore step")
}

func TestAuthoredJobOutputsPreserveStrings(t *testing.T) {
	for _, tt := range []struct {
		name       string
		jobsPrefix string
		jobName    string
	}{
		{name: "pre_activation", jobsPrefix: "jobs:", jobName: "pre_activation"},
		{name: "pre-activation alias", jobsPrefix: "jobs:", jobName: "pre-activation"},
		{name: "custom job", jobsPrefix: "jobs:", jobName: "prepare"},
		{name: "safe job", jobsPrefix: "safe-outputs:\n  jobs:", jobName: "publish"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outputs := map[string]string{
				"actor_trusted": "true",
				"disabled":      "false",
				"integer":       "42",
				"leading_zero":  "007",
				"decimal":       "1.25",
				"exponent":      "1e3",
				"null_value":    "null",
				"empty":         "",
				"indicator":     "?",
				"quoted":        `"true"`,
				"apostrophe":    "it's trusted",
				"mapping":       "{trusted: true}",
				"sequence":      "[true, false]",
				"colon":         "trusted: true",
				"comment":       "trusted # not a comment",
				"multiline":     "first\nsecond\n",
				"expression":    "${{ steps.context.outputs.value }}",
			}
			// Safe jobs are nested one level deeper than ordinary jobs.
			indent := "  "
			if tt.name == "safe job" {
				indent = "    "
				outputs = map[string]string{
					"status": "true",
					"url":    "${{ steps.context.outputs.value }}",
				}
			}
			var config strings.Builder
			fmt.Fprintf(&config, "%s\n%s%s:\n%s  outputs:\n", tt.jobsPrefix, indent, tt.jobName, indent)
			for key, value := range outputs {
				fmt.Fprintf(&config, "%s    %s: %q\n", indent, key, value)
			}
			fmt.Fprintf(&config, "%s  steps:\n%s    - id: context\n%s      run: echo context\n", indent, indent, indent)
			source := "---\non: workflow_dispatch\nengine: copilot\npermissions:\n  contents: read\nnetwork:\n  allowed: [defaults]\n" +
				config.String() + "---\n\nReview the context.\n"
			dir := testutil.TempDir(t, "job-output-strings")
			path := filepath.Join(dir, "outputs.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))

			compiler := NewFileCompiler(CompilerOptions{ActionMode: ActionModeRelease})
			require.NoError(t, compiler.CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "outputs.lock.yml"))
			require.NoError(t, err)
			require.NoError(t, validateGitHubActionsSchema(string(content)))

			var compiled map[string]any
			require.NoError(t, yaml.Unmarshal(content, &compiled))
			jobs, ok := compiled["jobs"].(map[string]any)
			require.True(t, ok)
			jobName := strings.ReplaceAll(tt.jobName, "-", "_")
			job, ok := jobs[jobName].(map[string]any)
			require.True(t, ok, "missing job %s", jobName)
			actual, ok := job["outputs"].(map[string]any)
			require.True(t, ok)
			for key, value := range outputs {
				require.Equal(t, value, actual[key], "output %s must retain its string type and value", key)
			}
		})
	}
}

func TestFormatIndentedYAMLFieldPreservesDefaultsAndSequenceIndent(t *testing.T) {
	value := map[string]any{
		"matrix": map[string]any{
			"config": []any{"a", "b"},
		},
	}

	got, err := formatIndentedYAMLField("strategy", value, false)
	if err != nil {
		t.Fatalf("formatIndentedYAMLField() returned error: %v", err)
	}

	want := "strategy:\n      matrix:\n        config:\n          - a\n          - b\n"
	if got != want {
		t.Errorf("formatIndentedYAMLField() = %q, want %q", got, want)
	}

	multiline, err := formatIndentedYAMLField("env", map[string]any{"SCRIPT": "line one\nline two"}, false)
	if err != nil {
		t.Fatalf("formatIndentedYAMLField() returned error for multiline value: %v", err)
	}
	if !strings.Contains(multiline, "      SCRIPT: |-\n        line one\n        line two") {
		t.Errorf("formatIndentedYAMLField() did not preserve literal multiline style: %q", multiline)
	}
}

// TestBuildCustomJobsRunsOnForms tests that runs-on string, array, and object forms
// are all correctly handled in buildCustomJobs.
func TestBuildCustomJobsRunsOnForms(t *testing.T) {
	tests := []struct {
		name             string
		runsOn           any
		expectedRunsOn   string
		expectedContains []string
		shouldErr        bool
	}{
		{
			name:           "string form",
			runsOn:         "ubuntu-latest",
			expectedRunsOn: "runs-on: ubuntu-latest",
		},
		{
			name:           "array form",
			runsOn:         []any{"self-hosted", "linux", "x64", "something"},
			expectedRunsOn: "runs-on:\n      - self-hosted\n      - linux\n      - x64\n      - something",
		},
		{
			name:           "single label array",
			runsOn:         []any{"self-hosted"},
			expectedRunsOn: "runs-on:\n      - self-hosted",
		},
		{
			name:             "object form",
			runsOn:           map[string]any{"group": "my-runners"},
			expectedContains: []string{"runs-on:", "group: my-runners"},
		},
		{
			name:           "object with labels",
			runsOn:         map[string]any{"group": "my-runners", "labels": []any{"linux", "x64"}},
			expectedRunsOn: "runs-on:\n      group: my-runners\n      labels:\n        - linux\n        - x64",
		},
		{
			name:      "unmarshalable value returns error",
			runsOn:    make(chan int), // channels cannot be marshaled to YAML
			shouldErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			data := &WorkflowData{
				DisplayName: "Test Workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				RunsOn:      "ubuntu-latest",
				Jobs: map[string]any{
					"my_job": map[string]any{
						"runs-on": tt.runsOn,
						"steps":   []any{map[string]any{"run": "echo hi"}},
					},
				},
			}

			err := compiler.buildCustomJobs(data, false)
			if tt.shouldErr {
				if err == nil {
					t.Error("Expected error but got none")
				} else if !strings.Contains(err.Error(), "my_job") {
					t.Errorf("Expected error to mention job name 'my_job', got: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildCustomJobs() returned unexpected error: %v", err)
			}

			job, exists := compiler.jobManager.GetJob("my_job")
			if !exists {
				t.Fatal("Expected my_job to be added")
			}

			if tt.expectedRunsOn != "" {
				if renderedSetting(t, "runs-on", job.RunsOn) != tt.expectedRunsOn {
					t.Errorf("RunsOn = %q, want %q", job.RunsOn, tt.expectedRunsOn)
				}
			}
			for _, want := range tt.expectedContains {
				if !strings.Contains(renderedSetting(t, "runs-on", job.RunsOn), want) {
					t.Errorf("RunsOn %q does not contain %q", job.RunsOn, want)
				}
			}
		})
	}
}

func TestCompileCustomJobRunnerLabels(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-runner-labels")
	testFile := filepath.Join(tmpDir, "test.md")
	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  input_parser:
    runs-on: [self-hosted, linux, x64, something]
    steps:
      - run: echo test
---

# Test Workflow

Test content
`
	require.NoError(t, os.WriteFile(testFile, []byte(frontmatter), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(testFile))

	content, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
	require.NoError(t, err)
	require.Contains(t, string(content), "    runs-on:\n      - self-hosted\n      - linux\n      - x64\n      - something\n")

	var compiled struct {
		Jobs map[string]struct {
			RunsOn any `yaml:"runs-on"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(content, &compiled))
	require.Equal(t, []any{"self-hosted", "linux", "x64", "something"}, compiled.Jobs["input_parser"].RunsOn)
}

// TestBuildCustomJobsNewSimpleFields tests extraction of simple job fields via CompileWorkflow
func TestBuildCustomJobsNewSimpleFields(t *testing.T) {
	tmpDir := testutil.TempDir(t, "new-simple-fields-test")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  featured_job:
    runs-on: ubuntu-latest
    name: My Display Name
    timeout-minutes: 30
    continue-on-error: true
    concurrency: my-group
    env:
      MY_VAR: hello
      OTHER_VAR: world
    steps:
      - run: echo "test"
---

# Test Workflow

Test content`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	yamlStr := string(content)

	// Verify display name
	if !strings.Contains(yamlStr, "name: My Display Name") {
		t.Errorf("Expected 'name: My Display Name' in output, got:\n%s", yamlStr)
	}

	// Verify timeout-minutes
	if !strings.Contains(yamlStr, "timeout-minutes: 30") {
		t.Errorf("Expected 'timeout-minutes: 30' in output, got:\n%s", yamlStr)
	}

	// Verify continue-on-error
	if !strings.Contains(yamlStr, "continue-on-error: true") {
		t.Errorf("Expected 'continue-on-error: true' in output, got:\n%s", yamlStr)
	}

	// Verify concurrency (string form)
	if !strings.Contains(yamlStr, "concurrency: my-group") {
		t.Errorf("Expected 'concurrency: my-group' in output, got:\n%s", yamlStr)
	}

	// Verify env variables
	if !strings.Contains(yamlStr, "MY_VAR: hello") {
		t.Errorf("Expected 'MY_VAR: hello' in output, got:\n%s", yamlStr)
	}
	if !strings.Contains(yamlStr, "OTHER_VAR: world") {
		t.Errorf("Expected 'OTHER_VAR: world' in output, got:\n%s", yamlStr)
	}
}

// TestBuildCustomJobsWithContainerAndServices tests extraction of container and services fields
func TestBuildCustomJobsWithContainerAndServices(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-latest",
		Jobs: map[string]any{
			"services_job": map[string]any{
				"runs-on": "ubuntu-latest",
				"container": map[string]any{
					"image": "node:18",
				},
				"services": map[string]any{
					"redis": map[string]any{
						"image": "redis",
						"ports": []any{"6379:6379"},
					},
				},
				"steps": []any{
					map[string]any{"run": "echo 'test'"},
				},
			},
		},
	}

	err := compiler.buildCustomJobs(data, false)
	if err != nil {
		t.Fatalf("buildCustomJobs() returned error: %v", err)
	}

	job, exists := compiler.jobManager.GetJob("services_job")
	if !exists {
		t.Fatal("Expected services_job to be added")
	}

	// Verify container map form
	if !strings.Contains(renderedSetting(t, "container", job.Container), "container:") {
		t.Errorf("Expected 'container:' header, got: %q", job.Container)
	}
	if !strings.Contains(renderedSetting(t, "container", job.Container), "image: node:18") {
		t.Errorf("Expected 'image: node:18' in container, got: %q", job.Container)
	}

	// Verify services
	if !strings.Contains(renderedSetting(t, "services", job.Services), "services:") {
		t.Errorf("Expected 'services:' header, got: %q", job.Services)
	}
	if !strings.Contains(renderedSetting(t, "services", job.Services), "redis:") {
		t.Errorf("Expected 'redis:' in services, got: %q", job.Services)
	}
}

// TestBuildCustomJobsMapConcurrencyAndContainer tests map-form concurrency and string container
func TestBuildCustomJobsMapConcurrencyAndContainer(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-latest",
		Jobs: map[string]any{
			"map_fields_job": map[string]any{
				"runs-on": "ubuntu-latest",
				"concurrency": map[string]any{
					"group":              "my-group",
					"cancel-in-progress": true,
				},
				"container": "node:18",
				"steps": []any{
					map[string]any{"run": "echo 'test'"},
				},
			},
		},
	}

	err := compiler.buildCustomJobs(data, false)
	if err != nil {
		t.Fatalf("buildCustomJobs() returned error: %v", err)
	}

	job, exists := compiler.jobManager.GetJob("map_fields_job")
	if !exists {
		t.Fatal("Expected map_fields_job to be added")
	}

	// Verify concurrency map form
	if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "concurrency:") {
		t.Errorf("Expected 'concurrency:' header, got: %q", job.Concurrency)
	}
	if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "group: my-group") {
		t.Errorf("Expected 'group: my-group' in concurrency, got: %q", job.Concurrency)
	}

	// Verify container string form
	if job.Container != "node:18" {
		t.Errorf("Expected 'container: node:18', got: %q", job.Container)
	}
}

// TestBuildCustomJobsMapConcurrencyDefaultsCancelInProgress tests that map-form concurrency
// without cancel-in-progress defaults to cancel-in-progress: false for non-agent jobs.
func TestBuildCustomJobsMapConcurrencyDefaultsCancelInProgress(t *testing.T) {
	tests := []struct {
		name            string
		concurrencyMap  map[string]any
		wantCancelFalse bool
		wantCancelTrue  bool
	}{
		{
			name: "no cancel-in-progress defaults to false",
			concurrencyMap: map[string]any{
				"group": "my-group",
			},
			wantCancelFalse: true,
			wantCancelTrue:  false,
		},
		{
			name: "explicit cancel-in-progress true is preserved",
			concurrencyMap: map[string]any{
				"group":              "my-group",
				"cancel-in-progress": true,
			},
			wantCancelFalse: false,
			wantCancelTrue:  true,
		},
		{
			name: "explicit cancel-in-progress false is preserved",
			concurrencyMap: map[string]any{
				"group":              "my-group",
				"cancel-in-progress": false,
			},
			wantCancelFalse: true,
			wantCancelTrue:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			data := &WorkflowData{
				DisplayName: "Test Workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				RunsOn:      "ubuntu-latest",
				Jobs: map[string]any{
					"custom_job": map[string]any{
						"runs-on":     "ubuntu-latest",
						"concurrency": tt.concurrencyMap,
						"steps":       []any{map[string]any{"run": "echo 'test'"}},
					},
				},
			}

			err := compiler.buildCustomJobs(data, false)
			if err != nil {
				t.Fatalf("buildCustomJobs() returned error: %v", err)
			}

			job, exists := compiler.jobManager.GetJob("custom_job")
			if !exists {
				t.Fatal("Expected custom_job to be added")
			}

			if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "concurrency:") {
				t.Errorf("Expected 'concurrency:' header, got: %q", job.Concurrency)
			}
			if !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "group: my-group") {
				t.Errorf("Expected 'group: my-group' in concurrency, got: %q", job.Concurrency)
			}
			if tt.wantCancelFalse && !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: false") {
				t.Errorf("Expected 'cancel-in-progress: false' in concurrency, got: %q", job.Concurrency)
			}
			if tt.wantCancelTrue && !strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: true") {
				t.Errorf("Expected 'cancel-in-progress: true' in concurrency, got: %q", job.Concurrency)
			}
			if !tt.wantCancelFalse && strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: false") {
				t.Errorf("Did not expect 'cancel-in-progress: false' in concurrency, got: %q", job.Concurrency)
			}
			if !tt.wantCancelTrue && strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: true") {
				t.Errorf("Did not expect 'cancel-in-progress: true' in concurrency, got: %q", job.Concurrency)
			}
		})
	}
}

// TestBuildCustomJobsAllNewFieldsViaWorkflowData tests all 7 new fields via direct WorkflowData
func TestBuildCustomJobsAllNewFieldsViaWorkflowData(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-latest",
		Jobs: map[string]any{
			"full_job": map[string]any{
				"runs-on":           "ubuntu-latest",
				"name":              "My Display Name",
				"timeout-minutes":   30,
				"continue-on-error": true,
				"concurrency":       "ci-group",
				"env": map[string]any{
					"KEY1": "val1",
					"KEY2": "val2",
				},
				"container": map[string]any{
					"image": "ubuntu:22.04",
				},
				"services": map[string]any{
					"postgres": map[string]any{
						"image": "postgres:15",
					},
				},
				"steps": []any{
					map[string]any{"run": "echo 'test'"},
				},
			},
		},
	}

	err := compiler.buildCustomJobs(data, false)
	if err != nil {
		t.Fatalf("buildCustomJobs() returned error: %v", err)
	}

	job, exists := compiler.jobManager.GetJob("full_job")
	if !exists {
		t.Fatal("Expected full_job to be added")
	}

	// Verify all 7 fields
	if job.DisplayName != "My Display Name" {
		t.Errorf("DisplayName = %q, want 'My Display Name'", job.DisplayName)
	}
	if job.TimeoutMinutes != 30 {
		t.Errorf("TimeoutMinutes = %d, want 30", job.TimeoutMinutes)
	}
	if job.ContinueOnError == nil || !*job.ContinueOnError {
		t.Error("Expected ContinueOnError to be true")
	}
	if job.Concurrency != "ci-group" {
		t.Errorf("Concurrency = %q, want 'concurrency: ci-group'", job.Concurrency)
	}
	if job.Env["KEY1"] != "val1" {
		t.Errorf("Env[KEY1] = %q, want 'val1'", job.Env["KEY1"])
	}
	if job.Env["KEY2"] != "val2" {
		t.Errorf("Env[KEY2] = %q, want 'val2'", job.Env["KEY2"])
	}
	if !strings.Contains(renderedSetting(t, "container", job.Container), "container:") {
		t.Errorf("Expected 'container:' in Container, got: %q", job.Container)
	}
	if !strings.Contains(renderedSetting(t, "container", job.Container), "image: ubuntu:22.04") {
		t.Errorf("Expected 'image: ubuntu:22.04' in Container, got: %q", job.Container)
	}
	if !strings.Contains(renderedSetting(t, "services", job.Services), "services:") {
		t.Errorf("Expected 'services:' in Services, got: %q", job.Services)
	}
	if !strings.Contains(renderedSetting(t, "services", job.Services), "postgres:") {
		t.Errorf("Expected 'postgres:' in Services, got: %q", job.Services)
	}

	// Verify the rendered YAML contains all fields
	jm := NewJobManager()
	if err := jm.AddJob(job); err != nil {
		t.Fatalf("AddJob() error: %v", err)
	}
	var renderedBuf strings.Builder
	jm.WriteJobsYAML(&renderedBuf)
	rendered := renderedBuf.String()

	renderedChecks := []string{
		"name: My Display Name",
		"timeout-minutes: 30",
		"continue-on-error: true",
		"concurrency: ci-group",
		`KEY1: "val1"`,
		`KEY2: "val2"`,
		"container:",
		"image: ubuntu:22.04",
		"services:",
		"postgres:",
	}
	for _, check := range renderedChecks {
		if !strings.Contains(rendered, check) {
			t.Errorf("Expected %q in rendered YAML, got:\n%s", check, rendered)
		}
	}
}

func TestBuildCustomJobsTimeoutMinutesExpressionViaWorkflowData(t *testing.T) {
	t.Parallel()

	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-latest",
		Jobs: map[string]any{
			"templated_timeout_job": map[string]any{
				"runs-on":         "ubuntu-latest",
				"timeout-minutes": "${{ inputs.timeout }}",
				"steps": []any{
					map[string]any{"run": "echo 'test'"},
				},
			},
		},
	}

	err := compiler.buildCustomJobs(data, false)
	if err != nil {
		t.Fatalf("buildCustomJobs() returned error: %v", err)
	}

	job, exists := compiler.jobManager.GetJob("templated_timeout_job")
	if !exists {
		t.Fatal("Expected templated_timeout_job to be added")
	}

	if job.TimeoutMinutesExpression != "${{ inputs.timeout }}" {
		t.Errorf("TimeoutMinutesExpression = %q, want %q", job.TimeoutMinutesExpression, "${{ inputs.timeout }}")
	}
	if job.TimeoutMinutes != 0 {
		t.Errorf("TimeoutMinutes = %d, want 0 when expression is used", job.TimeoutMinutes)
	}

	var renderedBuf strings.Builder
	compiler.jobManager.WriteJobsYAML(&renderedBuf)
	rendered := renderedBuf.String()
	if !strings.Contains(rendered, "timeout-minutes: ${{ inputs.timeout }}") {
		t.Errorf("Expected templated timeout-minutes in rendered YAML, got:\n%s", rendered)
	}
}

func TestBuildCustomJobsTimeoutMinutesInvalidStringViaWorkflowData(t *testing.T) {
	t.Parallel()

	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "ubuntu-latest",
		Jobs: map[string]any{
			"invalid_timeout_job": map[string]any{
				"runs-on":         "ubuntu-latest",
				"timeout-minutes": "not-an-expression",
				"steps": []any{
					map[string]any{"run": "echo 'test'"},
				},
			},
		},
	}

	err := compiler.buildCustomJobs(data, false)
	if err == nil {
		t.Fatal("expected error for non-expression timeout-minutes string")
	}
	if !strings.Contains(err.Error(), "timeout-minutes must be an integer or a GitHub Actions expression") {
		t.Fatalf("expected timeout-minutes validation error, got: %v", err)
	}
}
