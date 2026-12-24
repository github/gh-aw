//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestBuiltinPreStepsSetupPacking(t *testing.T) {
	for _, mode := range []ActionMode{ActionModeRelease, ActionModeDev, ActionModeScript, ActionModeAction} {
		t.Run(string(mode), func(t *testing.T) {
			c := newJobBuilderCompiler(WithVersion("1.0.0"))
			c.settings.actionMode = mode
			data := &WorkflowData{Jobs: map[string]any{"safe-outputs": map[string]any{
				"setup-steps": []any{map[string]any{"name": "First", "run": "echo first"}},
				"pre-steps":   []any{map[string]any{"name": "Prepare", "run": "echo prepare"}},
			}}}
			setup := c.buildSafeOutputsSetupSteps(c.engines, data)
			job := &Job{Name: "safe_outputs"}
			require.NoError(t, c.jobManager.AddJob(job))
			var baseline string
			for _, fragments := range [][]string{setup.steps, {strings.Join(setup.steps, "")}} {
				setup.steps = fragments
				job.steps = jobsteps.LegacyText(fragments, &jobsteps.Legacy{Slots: setup.preStepSlots()})
				job.steps.Append(jobsteps.LegacyText([]string{"      - name: Work\n        run: echo work\n"}, nil))

				require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
				output := strings.Join(job.stepFragments(), "")
				var steps []map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(output), &steps))
				require.Equal(t, "First", steps[0]["name"])
				require.Equal(t, "setup", steps[len(steps)-3]["id"])
				require.Equal(t, "Prepare", steps[len(steps)-2]["name"])
				require.Equal(t, "Work", steps[len(steps)-1]["name"])
				if baseline != "" {
					require.Equal(t, baseline, output)
				}
				baseline = output
			}
			job.steps = jobsteps.LegacyText(job.stepFragments(), nil)
			require.ErrorContains(t, c.applyBuiltinJobPreSteps(c.jobManager, data), "missing step slot")
		})
	}
}

func TestBuiltinPreStepsCoverageWithAndWithoutSetup(t *testing.T) {
	for _, authorized := range []bool{false, true} {
		c := newJobBuilderCompiler()
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{UploadCodeCoverage: &UploadCodeCoverageConfig{}},
			Jobs: map[string]any{"upload_code_coverage": map[string]any{
				"pre-steps": []any{map[string]any{"name": "Prepare", "run": "echo prepare"}},
			}},
		}
		if authorized {
			data.Env.YAML = "env:\n  OTEL_EXPORTER_OTLP_HEADERS: ${{ secrets.OTLP_HEADERS }}\n"
			data.SafeOutputs.AuthorizationRequirements = map[string]*SafeOutputAuthorization{"upload_code_coverage": {}}
		}
		job, err := c.assembleUploadCodeCoverageJob(c.outputInputs(c.settings.markdownPath), data, "agent")
		require.NoError(t, err)
		require.NoError(t, c.jobManager.AddJob(job))
		require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
		output := strings.Join(job.stepFragments(), "")
		if authorized {
			assertStepOrderInSection(t, output, "id: setup", "name: Prepare", "Mask OTLP telemetry headers", "uses: actions/download-artifact")
		} else {
			assertStepOrderInSection(t, output, "uses: actions/download-artifact", "name: Prepare")
		}
	}
}

func TestBuiltinPreStepsSafeJobActions(t *testing.T) {
	jobs := compileContinueOnErrorTestWorkflow(t, `safe-outputs:
  jobs:
    record-note:
      steps:
        - run: 'echo "uses: actions/checkout@v4"'
        - run: echo done
    prepare-note:
      steps:
        - run: 'echo "uses: actions/create-github-app-token@v2"'
        - uses: actions/checkout@v7.0.1
        - run: echo done
    mint-first:
      steps:
        - uses: actions/create-github-app-token@v3.5.0
        - uses: actions/checkout@v7.0.1
jobs:
  record_note:
    needs: [agent]
    pre-steps: [{name: Prepare, run: echo prepare}]
  prepare_note:
    needs: [agent]
    pre-steps: [{name: Prepare, run: echo prepare}]
  mint_first:
    needs: [agent]
    pre-steps: [{name: Prepare, run: echo prepare}]
`)
	for _, tc := range []struct {
		name, next string
		fromEnd    int
	}{
		{"record_note", "", 1},
		{"prepare_note", "actions/checkout@", 3},
		{"mint_first", "actions/create-github-app-token@", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := jobs[tc.name]["steps"].([]any)
			i := len(steps) - tc.fromEnd
			require.Equal(t, "Prepare", steps[i].(map[string]any)["name"])
			if tc.next != "" {
				require.Contains(t, steps[i+1].(map[string]any)["uses"], tc.next)
			}
		})
	}
}

func TestBuiltinPreStepsUploads(t *testing.T) {
	for _, app := range []*GitHubAppConfig{nil, {Owner: "example"}} {
		c := newJobBuilderCompiler()
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{
			GitHubApp: app, CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{},
			UploadCodeCoverage: &UploadCodeCoverageConfig{},
		}}
		scan := c.assembleCodeScanningUploadJob(data)
		coverage, err := c.assembleUploadCodeCoverageJob(c.outputInputs(""), data, "agent")
		require.NoError(t, err)
		for _, job := range []*Job{scan, coverage} {
			require.NoError(t, c.jobManager.AddJob(job))
			data.Jobs = map[string]any{job.Name: preStepHook()}
			require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
			var steps []map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(strings.Join(job.stepFragments(), "")), &steps))
			if job == scan {
				require.Equal(t, "Prepare", steps[0]["name"])
				if app == nil {
					require.Contains(t, steps[1]["uses"], "actions/checkout@")
				} else {
					require.Contains(t, steps[1]["uses"], "actions/create-github-app-token@")
				}
			} else if app == nil {
				require.Equal(t, "Prepare", steps[len(steps)-1]["name"])
			} else {
				require.Contains(t, steps[0]["uses"], "actions/download-artifact@")
				require.Equal(t, "Prepare", steps[1]["name"])
				require.Contains(t, steps[2]["uses"], "actions/create-github-app-token@")
			}
		}
	}
}

func preStepHook() map[string]any {
	return map[string]any{"pre-steps": []any{map[string]any{"name": "Prepare", "run": "echo prepare"}}}
}

func TestBuiltinPreStepsDryRunCall(t *testing.T) {
	compiler := NewCompiler()
	compiler.dryRun = true
	c := withTestJobs(compiler)
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{CallWorkflow: &CallWorkflowConfig{Workflows: []string{"worker"}}},
		Jobs:        map[string]any{"call-worker": preStepHook()},
	}
	_, err := c.buildCallWorkflowJobs(c.outputInputs(""), data)
	require.NoError(t, err)
	require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
	job, ok := c.jobManager.GetJob("call-worker")
	require.True(t, ok)
	require.Empty(t, job.Uses)
	require.Equal(t, "${{ !always() }}", job.If)
	assertStepOrderInSection(t, strings.Join(job.stepFragments(), ""), "Custom job disabled in dry-run", "name: Prepare")
}

func TestBuiltinPreStepsGeneratedReceivers(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{SafeOutputs: authorizationTestConfig(t, map[string]any{
		"call-workflow": map[string]any{"workflows": []any{"worker"}, "authorization": authorizationTestAuthority("https://authority.example/a")},
	})}
	require.NoError(t, resolveWorkflowSafeOutputAuthorizations(data))
	_, err := c.buildCallWorkflowJobs(c.outputInputs(""), data)
	require.NoError(t, err)
	claim, err := c.buildWorkQueuePreparedAdapterJob(&WorkflowData{
		SafeOutputs: &SafeOutputsConfig{Steps: []any{map[string]any{"run": "echo claim"}}},
		Tools:       &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
	}, "raw_steps", []byte("{}"), false)
	require.NoError(t, err)
	require.NoError(t, c.jobManager.AddJob(claim))
	data.Jobs = map[string]any{
		claim.Name: preStepHook(), "authorize-call-worker": preStepHook(),
		"call-worker": preStepHook(), "upload_code_coverage": preStepHook(),
	}
	require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
	_, exists := c.jobManager.GetJob("upload_code_coverage")
	require.False(t, exists)
	for _, name := range []string{claim.Name, "authorize-call-worker", "call-worker"} {
		job, ok := c.jobManager.GetJob(name)
		require.True(t, ok)
		var b strings.Builder
		c.jobManager.renderJobTo(&b, job)
		rendered := lockJobs(t, "jobs:\n"+b.String())[name]
		if name == "call-worker" {
			require.NotEmpty(t, rendered["uses"])
			require.NotContains(t, rendered, "steps")
			continue
		}
		assertStepOrderInSection(t, b.String(), "id: setup", "name: Prepare", "uses: actions/download-artifact")
	}
	scheduled := scheduledWorkerData()
	scheduled.Jobs = map[string]any{workQueueScheduleJobName: preStepHook()}
	require.ErrorContains(t, c.addWorkQueueScheduleJob(c.jobManager, scheduled), "compiler-owned")
}

func TestBuiltinJobsPreStepsInsertionOrder(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-pre-steps")

	workflowContent := `---
on:
  issue_comment:
    types: [created]
  roles: [admin]
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: claude
strict: false
jobs:
  pre-activation:
    pre-steps:
      - name: Pre-activation pre-step
        run: echo "pre-activation"
  activation:
    pre-steps:
      - name: Activation pre-step
        run: echo "activation"
---

# Builtin pre-steps ordering

Run builtin pre-step ordering checks.
`

	workflowFile := filepath.Join(tmpDir, "builtin-pre-steps.md")
	if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(workflowFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "builtin-pre-steps.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	activationSection := extractJobSection(lockYAML, "activation")
	if activationSection == "" {
		t.Fatal("Expected activation job section")
	}
	assertStepOrderInSection(t, activationSection,
		"id: setup",
		"- name: Activation pre-step",
		"- name: Checkout base repository snapshot",
	)

	preActivationSection := extractJobSection(lockYAML, "pre_activation")
	if preActivationSection == "" {
		t.Fatal("Expected pre_activation job section")
	}
	assertStepOrderInSection(t, preActivationSection,
		"id: setup",
		"- name: Pre-activation pre-step",
		"- name: Check team membership",
	)

}

func TestBuiltinJobsSetupStepsRunBeforeCompilerSetup(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-setup-steps-token-order")

	workflowContent := `---
on:
  issue_comment:
    types: [created]
  roles: [admin]
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: claude
strict: false
safe-outputs:
  github-app:
    app-id: "${{ vars.ACTIONS_APP_ID }}"
    private-key: "${{ secrets.ACTIONS_PRIVATE_KEY }}"
  add-comment:
jobs:
  agent:
    setup-steps:
      - name: Agent setup-step
        run: echo "agent-setup"
    pre-steps:
      - name: Agent pre-step
        run: echo "agent-pre"
  safe_outputs:
    setup-steps:
      - name: Safe outputs setup-step
        run: echo "safe-outputs-setup"
    pre-steps:
      - name: Safe outputs pre-step
        run: echo "safe-outputs-pre"
---

# Builtin setup-steps ordering
`

	workflowFile := filepath.Join(tmpDir, "builtin-setup-steps.md")
	if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(workflowFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "builtin-setup-steps.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	agentSection := extractJobSection(lockYAML, "agent")
	if agentSection == "" {
		t.Fatal("Expected agent job section")
	}
	assertStepOrderInSection(t, agentSection,
		"- name: Agent setup-step",
		"id: setup",
		"- name: Agent pre-step",
		"- name: Set runtime paths",
	)

	safeOutputsSection := extractJobSection(lockYAML, "safe_outputs")
	if safeOutputsSection == "" {
		t.Fatal("Expected safe_outputs job section")
	}
	assertStepOrderInSection(t, safeOutputsSection,
		"- name: Safe outputs setup-step",
		"id: setup",
		"- name: Safe outputs pre-step",
		"- name: Generate GitHub App token",
	)

	conclusionSection := extractJobSection(lockYAML, "conclusion")
	if conclusionSection == "" {
		t.Fatal("Expected conclusion job section")
	}
	if strings.Contains(conclusionSection, "Conclusion setup-step") || strings.Contains(conclusionSection, "Conclusion pre-step") {
		t.Fatal("conclusion must contain compiler-generated steps only")
	}
}

func TestBuiltinJobSetupCheckoutAddsContentsReadPermission(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-setup-steps-checkout-permission")

	workflowContent := `---
on:
  issues:
    types: [opened]
engine: claude
strict: false
safe-outputs:
  add-comment:
jobs:
  safe_outputs:
    permissions:
      id-token: write
    setup-steps:
      - uses: actions/checkout@v4
        with:
          persist-credentials: false
      - uses: ./.github/actions/get-app-credentials
---

# Builtin checkout permissions
`

	workflowFile := filepath.Join(tmpDir, "builtin-checkout-permissions.md")
	if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(workflowFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "builtin-checkout-permissions.lock.yml"))
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	for _, jobName := range []string{"safe_outputs"} {
		jobSection := extractJobSection(lockYAML, jobName)
		if jobSection == "" {
			t.Fatalf("Expected %s job section", jobName)
		}
		if !strings.Contains(jobSection, "contents: read") {
			t.Errorf("Expected %s setup checkout to add contents: read, got:\n%s", jobName, jobSection)
		}
		if !strings.Contains(jobSection, "id-token: write") {
			t.Errorf("Expected %s to preserve id-token: write, got:\n%s", jobName, jobSection)
		}
	}
}

func TestBuiltinJobsPreStepsRunBeforeTokenMinting(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-pre-steps-token-order")

	workflowContent := `---
on:
  issue_comment:
    types: [created]
  roles: [admin]
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: claude
strict: false
safe-outputs:
  github-app:
    app-id: "${{ vars.ACTIONS_APP_ID }}"
    private-key: "${{ secrets.ACTIONS_PRIVATE_KEY }}"
  add-comment:
jobs:
  agent:
    pre-steps:
      - name: Agent pre-step
        run: echo "agent-pre"
  safe_outputs:
    pre-steps:
      - name: Safe outputs pre-step
        run: echo "safe-outputs-pre"
---

# Builtin pre-steps ordering with app token minting
`

	workflowFile := filepath.Join(tmpDir, "builtin-pre-steps-token-order.md")
	if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(workflowFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "builtin-pre-steps-token-order.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	agentSection := extractJobSection(lockYAML, "agent")
	if agentSection == "" {
		t.Fatal("Expected agent job section")
	}
	assertStepOrderInSection(t, agentSection,
		"id: setup",
		"- name: Agent pre-step",
		"- name: Set runtime paths",
	)

	safeOutputsSection := extractJobSection(lockYAML, "safe_outputs")
	if safeOutputsSection == "" {
		t.Fatal("Expected safe_outputs job section")
	}
	assertStepOrderInSection(t, safeOutputsSection,
		"- name: Safe outputs pre-step",
		"- name: Generate GitHub App token",
	)

	conclusionSection := extractJobSection(lockYAML, "conclusion")
	if conclusionSection == "" {
		t.Fatal("Expected conclusion job section")
	}
	if strings.Contains(conclusionSection, "Conclusion pre-step") {
		t.Fatal("conclusion must contain compiler-generated steps only")
	}
}

func TestImportedBuiltinJobSetupStepsMergeBeforeTokenMinting(t *testing.T) {
	tmpDir := testutil.TempDir(t, "imported-builtin-setup-steps")
	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	sharedWorkflowContent := `---
jobs:
  pre-activation:
    pre-steps:
      - name: Imported check
        run: echo imported
  safe_outputs:
    setup-steps:
      - name: Imported safe outputs setup-step
        run: echo "imported-safe-outputs-setup"
    pre-steps:
      - name: Imported preparation
        run: echo imported
---

# Shared setup steps
`
	sharedWorkflowFile := filepath.Join(workflowsDir, "shared-safe-outputs.md")
	if err := os.WriteFile(sharedWorkflowFile, []byte(sharedWorkflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	mainWorkflowContent := `---
on:
  issue_comment:
    types: [created]
  roles: [admin]
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: claude
strict: false
imports:
  - ./shared-safe-outputs.md
safe-outputs:
  github-app:
    app-id: "${{ vars.ACTIONS_APP_ID }}"
    private-key: "${{ secrets.ACTIONS_PRIVATE_KEY }}"
  add-comment:
jobs:
  pre_activation:
    pre-steps:
      - name: Main check
        run: echo main
  safe_outputs:
    setup-steps:
      - name: Main safe outputs setup-step
        run: echo "main-safe-outputs-setup"
    pre-steps:
      - name: Main preparation
        run: echo main
---

# Imported builtin setup-steps ordering
`
	mainWorkflowFile := filepath.Join(workflowsDir, "main.md")
	if err := os.WriteFile(mainWorkflowFile, []byte(mainWorkflowContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(mainWorkflowFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockFile := filepath.Join(workflowsDir, "main.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}
	lockYAML := string(lockContent)

	safeOutputsSection := extractJobSection(lockYAML, "safe_outputs")
	if safeOutputsSection == "" {
		t.Fatal("Expected safe_outputs job section")
	}
	assertStepOrderInSection(t, extractJobSection(lockYAML, "pre_activation"),
		"id: setup", "name: Imported check", "name: Main check", "name: Check team membership")
	assertStepOrderInSection(t, safeOutputsSection,
		"- name: Imported safe outputs setup-step",
		"- name: Main safe outputs setup-step",
		"id: setup",
		"- name: Imported preparation",
		"- name: Main preparation",
		"- name: Generate GitHub App token",
	)
}

func TestBuiltinJobsSetupStepsRejectedForActivationAndPreActivation(t *testing.T) {
	tests := []struct {
		name   string
		jobKey string
	}{
		{name: "activation", jobKey: "activation"},
		{name: "pre-activation alias", jobKey: "pre-activation"},
		{name: "pre_activation", jobKey: "pre_activation"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "reject-setup-steps-"+tt.jobKey)
			workflowContent := `---
on:
  workflow_dispatch:
engine: claude
strict: false
jobs:
  ` + tt.jobKey + `:
    setup-steps:
      - name: blocked setup
        run: echo "blocked"
---

# Reject setup-steps on protected jobs
`

			workflowFile := filepath.Join(tmpDir, "reject.md")
			if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
				t.Fatal(err)
			}

			compiler := NewCompiler()
			err := compiler.CompileWorkflow(workflowFile)
			if err == nil {
				t.Fatalf("expected compile error for jobs.%s.setup-steps, got nil", tt.jobKey)
			}

			want := "jobs." + tt.jobKey + ".setup-steps is not allowed"
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("expected error containing %q, got: %v", want, err)
			}
		})
	}
}
