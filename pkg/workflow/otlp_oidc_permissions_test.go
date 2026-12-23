//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestOIDC() observability.Resolved {
	return observability.Resolved{State: observability.StateConfigured, GitHubApp: &observability.GitHubAppAuth{Audience: "collector"}}
}

func requireSetupParity(t *testing.T, job *Job) {
	t.Helper()
	steps := strings.Join(job.stepFragments(), "")
	require.Equal(t, strings.Contains(steps, "id: "+otlpOIDCMintStepID+"\n") || strings.Contains(steps, "id: "+otlpWIFExchangeStepID+"\n"), job.setup.telemetryOIDC, job.Name)
	require.Equal(t, strings.Contains(steps, "name: Checkout actions folder"), job.setup.actionsCheckout, job.Name)
}

func TestSetupRequirementsAcrossJobs(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "setup.md"
	c := newHostContractCompiler(t, "string", path)
	data, err := c.ParseWorkflowString(`---
on: workflow_dispatch
strict: false
engine: copilot
permissions:
  contents: read
  id-token: write
tools:
  repo-memory: true
  cache-memory: true
  lsp:
    languages: [typescript]
    structural-diffs: true
safe-outputs:
  add-comment:
  upload-asset:
jobs:
  restore:
    runs-on: ubuntu-latest
    restore-memory: true
    steps:
      - run: echo restored
        network: {}
  isolated:
    runs-on: ubuntu-latest
    steps:
      - run: echo isolated
        network: {}
---
Review changes.
`, path)
	require.NoError(t, err)
	data.Observability = setupTestOIDC()
	data.Triggers.ActivationFeedback.LockForAgent = true
	data.Triggers.ActivationFeedback.StatusComment.Mode = activationfeedback.StatusCommentFailureOnly
	build := c.testBuild(t, data, c.inputsFor(path))
	jobs := NewJobManager()
	_, err = build.buildJobs(jobs, data, jobInputs{engineBinding: build.engines, markdownPath: path})
	require.NoError(t, err)
	for _, name := range []string{"activation", "agent", "conclusion", "safe_outputs", "upload_assets", "unlock", "restore", "isolated", "push_repo_memory", "update_cache_memory", commandFailureStatusJob} {
		job, ok := jobs.GetJob(name)
		require.True(t, ok, name)
		require.True(t, job.setup.telemetryOIDC, name)
		require.Contains(t, job.Permissions.RenderToYAML(), "id-token: write", name)
		require.Equal(t, 1, strings.Count(strings.Join(job.stepFragments(), ""), "id: setup\n"), name)
	}
	for _, job := range jobs.ordered {
		requireSetupParity(t, job)
	}
	require.False(t, jobs.GetAllJobs()[structuralDiffsJobName].setup.telemetryOIDC)
}

func TestSetupRequirementsAndAuthoredIDs(t *testing.T) {
	c := newJobBuilderCompiler()
	c.settings.actionMode = ActionModeDev
	data := &WorkflowData{Observability: setupTestOIDC()}
	setup := c.buildSafeOutputsSetupSteps(c.engines, data)
	generated := &Job{Name: "safe_outputs"}
	generated.addSetup(setup)
	require.True(t, generated.setup.actionsCheckout)
	require.True(t, generated.setup.telemetryOIDC)
	requireSetupParity(t, generated)
	require.Nil(t, generated.Permissions)

	data.WorkflowPolicy = workflowpolicy.Resolved{Features: map[string]any{"action-tag": "v1.2.3"}}
	suppressed := *data
	suppressed.Observability = data.Observability.DryRun()
	mixed := &Job{Name: "agent"}
	mixedSetup := c.buildSafeOutputsSetupSteps(c.engines, &suppressed)
	mixed.addSetup(mixedSetup)
	mixed.steps.Reserve(preStepsAt(mixed.steps.Len())...)
	require.Empty(t, mixed.setup)
	requireSetupParity(t, mixed)
	authored := &Job{Name: "custom", steps: jobsteps.LegacyText([]string{"      - name: Author step\n        id: " + otlpOIDCMintStepID + "\n        run: echo custom\n"}, nil)}
	for _, job := range []*Job{generated, mixed, authored} {
		require.NoError(t, c.jobManager.AddJob(job))
	}
	data.Jobs = map[string]any{"agent": map[string]any{"pre-steps": []any{
		map[string]any{"id": otlpWIFExchangeStepID, "run": "echo hook"},
	}}}
	require.NoError(t, c.applyBuiltinJobPreSteps(c.jobManager, data))
	require.Contains(t, strings.Join(mixed.stepFragments(), ""), otlpWIFExchangeStepID)
	c.jobManager.ensureOTLPOIDCJobPermissions()
	require.Contains(t, generated.Permissions.RenderToYAML(), "id-token: write")
	for _, job := range []*Job{authored, mixed} {
		require.False(t, job.setup.telemetryOIDC)
		_, granted := job.Permissions.Get(PermissionIdToken)
		require.False(t, granted, job.Name)
	}
	data.Observability.GitHubApp = &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	app := c.buildSafeOutputsSetupSteps(c.engines, data)
	require.Contains(t, strings.Join(testPrepared(preparedJobSteps{steps: app.steps, stepSlots: app.stepSlots}), ""), "create-github-app-token")
	require.False(t, app.requirements.telemetryOIDC)
	data.Observability.GitHubApp = &GitHubAppConfig{AppID: "${{ vars.OTLP_CLIENT_ID }}", WorkloadFederation: true}
	federated := c.buildSafeOutputsSetupSteps(c.engines, data)
	require.Contains(t, strings.Join(testPrepared(preparedJobSteps{steps: federated.steps, stepSlots: federated.stepSlots}), ""), "create-github-app-token")
	require.False(t, federated.requirements.telemetryOIDC, "App federation grants its own token independently of direct telemetry")
}

func TestOTLPGrantWithShorthandPermissions(t *testing.T) {
	c := newJobBuilderCompiler()
	setup := c.buildSafeOutputsSetupSteps(c.engines, &WorkflowData{Observability: setupTestOIDC()})
	for _, shorthand := range []string{"none", "read-all", "write-all"} {
		t.Run(shorthand, func(t *testing.T) {
			jobs := NewJobManager()
			job := &Job{
				Name: "typed", Permissions: &Permissions{Shorthand: shorthand},
				setup:   setup.requirements,
				Actions: &actions.Job{Steps: []actions.Step{actions.RunStep{Run: "echo telemetry"}}},
			}
			require.NoError(t, jobs.AddJob(job))
			jobs.ensureOTLPOIDCJobPermissions()
			level, _ := job.Permissions.Get(PermissionIdToken)
			require.Equal(t, PermissionWrite, level)
			if shorthand == "write-all" {
				require.Equal(t, shorthand, job.Permissions.Shorthand)
			}
		})
	}
}

func TestSetupRequirementsDevAgentPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, features string
		checkout       bool
	}{
		{"local", "", true},
		{"remote", "features:\n  action-tag: v1.2.3\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("v1.0.0"))
			c.actionMode = ActionModeDev
			const path = "agent.md"
			source := "---\non: workflow_dispatch\nengine: copilot\nstrict: false\npermissions: {}\n" + tc.features + "---\nRun the task.\n"
			data, err := c.ParseWorkflowString(source, path)
			require.NoError(t, err)
			lock, err := c.CompileToYAML(data, path)
			require.NoError(t, err)
			agent := lockJobs(t, lock)["agent"]
			require.NotNil(t, agent)
			require.Equal(t, tc.checkout, strings.Contains(extractJobSection(lock, "agent"), "Checkout actions folder"))
			want := map[string]any{}
			if tc.checkout {
				want["contents"] = "read"
			}
			require.Equal(t, want, agent["permissions"])
		})
	}
}

// TestOTLPOIDCAudienceAllJobsHaveIDTokenWrite is a regression test for the bug where
// the activation, conclusion, and safe_outputs jobs were missing the id-token: write
// permission when observability.otlp.github-app was configured with audience-only
// (credential-less OIDC mode, no app-id/private-key). Each of these jobs receives the
// "Mint OTLP OIDC token" setup step (core.getIDToken) but previously lacked the
// permission required to call that API, causing:
//
//	"Unable to get ACTIONS_ID_TOKEN_REQUEST_URL env variable"
//
// The detection and evals jobs already had the fix; this test locks the invariant for
// the three that were missing it.
func TestOTLPOIDCAudienceAllJobsHaveIDTokenWrite(t *testing.T) {
	tmpDir := testutil.TempDir(t, "otlp-oidc-perms-all-jobs")
	testFile := filepath.Join(tmpDir, "otlp-oidc-audience.md")

	// Audience-only (no app-id/private-key) triggers the credential-less OIDC path.
	// safe-outputs is required to generate the conclusion and safe_outputs jobs.
	testContent := `---
on:
  issues:
    types: [opened]
permissions:
  contents: read
  id-token: write
observability:
  otlp:
    endpoint: ${{ secrets.OTEL_ENDPOINT }}
    github-app:
      audience: https://otel.example.com
safe-outputs:
  add-comment:
engine: copilot
---

# OTLP OIDC audience-only permissions regression test
`
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(testFile), "workflow should compile successfully")

	lockBytes, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	require.NoError(t, err, "failed to read generated lock file")
	lockContent := string(lockBytes)

	jobs := []string{
		string(constants.ActivationJobName),
		"conclusion",
		"safe_outputs",
	}
	for _, jobName := range jobs {
		t.Run(jobName, func(t *testing.T) {
			section := extractJobSection(lockContent, jobName)
			require.NotEmpty(t, section, "job %q should be present in the compiled output", jobName)

			// Verify the OTLP OIDC mint step is present within this job's section so that
			// the id-token: write permission is genuinely required for this specific job.
			assert.Contains(t, section, "id: mint-otlp-oidc-token",
				"job %q should contain the OTLP OIDC mint step (id: mint-otlp-oidc-token)", jobName)

			// The core assertion: every job that receives the mint step must declare id-token: write.
			assert.Contains(t, section, "id-token: write",
				"job %q must have id-token: write when OTLP OIDC audience-only auth is configured", jobName)
		})
	}
}

// TestOTLPWorkloadIdentityGrantsIDTokenWriteWithoutDeclaration verifies that
// observability.otlp.workload-identity compiles without the user declaring
// permissions.id-token: write, and that every job carrying the mint step is granted
// the permission automatically (job-level permissions override the workflow level).
func TestOTLPWorkloadIdentityGrantsIDTokenWriteWithoutDeclaration(t *testing.T) {
	tmpDir := testutil.TempDir(t, "otlp-wif-perms")
	testFile := filepath.Join(tmpDir, "otlp-wif.md")

	testContent := `---
on:
  issues:
    types: [opened]
permissions:
  contents: read
observability:
  otlp:
    endpoint: https://telemetry.googleapis.com
    workload-identity:
      provider: google
      audience: projects/123/locations/global/workloadIdentityPools/pool/providers/github
safe-outputs:
  add-comment:
engine: copilot
---

# OTLP workload identity permissions test
`
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(testFile), "workflow should compile without a declared id-token permission")

	lockBytes, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	require.NoError(t, err, "failed to read generated lock file")
	lockContent := string(lockBytes)

	jobs := []string{
		string(constants.ActivationJobName),
		string(constants.AgentJobName),
		"conclusion",
		"safe_outputs",
	}

	for _, jobName := range jobs {
		t.Run(jobName, func(t *testing.T) {
			section := extractJobSection(lockContent, jobName)
			require.NotEmpty(t, section, "job %q should be present in the compiled output", jobName)
			assert.Contains(t, section, "id: mint-otlp-oidc-token",
				"job %q should contain the OTLP OIDC mint step", jobName)
			assert.Contains(t, section, "id-token: write",
				"job %q must be granted id-token: write automatically", jobName)
		})
	}
}

func TestOTLPAzureWorkloadIdentityGrantsIDTokenWrite(t *testing.T) {
	testFile := filepath.Join(testutil.TempDir(t, "otlp-azure-wif"), "workflow.md")
	content := `---
on: workflow_dispatch
permissions:
  contents: read
observability:
  otlp:
    endpoint: https://dce.ingest.monitor.azure.com/v1/traces
    metrics-endpoint: https://dce.metrics.ingest.monitor.azure.com/v1/metrics
    workload-identity:
      provider: azure
      azure-tenant-id: ${{ vars.AZURE_TENANT_ID }}
      azure-client-id: ${{ vars.AZURE_CLIENT_ID }}
safe-outputs:
  add-comment:
jobs:
  safe_outputs:
    permissions:
      id-token: none
      checks: read
engine: copilot
---
# Azure OTLP
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(testFile))
	lockBytes, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
	require.NoError(t, err)
	lock := string(lockBytes)
	assert.Contains(t, lock, "dce.metrics.ingest.monitor.azure.com")
	assert.Contains(t, lock, "login.microsoftonline.com")
	assert.Contains(t, lock, "metrics_url")
	grants, ok := lockJobs(t, lock)["safe_outputs"]["permissions"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "read", grants["checks"])
	assert.Equal(t, "write", grants["id-token"])
	for _, name := range []string{string(constants.ActivationJobName), string(constants.AgentJobName), "conclusion", "safe_outputs"} {
		t.Run(name, func(t *testing.T) {
			section := extractJobSection(lock, name)
			require.NotEmpty(t, section)
			assert.Contains(t, section, "id-token: write")
			assert.Contains(t, section, "id: exchange-otlp-workload-identity-token")
			assert.NotContains(t, section, "id: mint-otlp-oidc-token")
		})
	}
}
