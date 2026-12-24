//go:build !integration

package workflow

import (
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	runnerfeature "github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDetectionJobLevelCondition verifies that the detection job-level `if:` condition
// always runs the detection job when the agent ran (not skipped), regardless of whether
// the agent produced any outputs. This ensures detection is never bypassed for noop/boop runs;
// the detection_guard step inside the job handles the no-output case.
func TestDetectionJobLevelCondition(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test]",
			},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("Unexpected error building detection job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected detection job to be built, got nil")
	}

	condition := job.If

	// Must use always() so the job runs even when the agent job fails
	if !strings.Contains(condition, "always()") {
		t.Errorf("Expected detection job condition to include always(), got: %q", condition)
	}

	// Must skip when agent was skipped
	if !strings.Contains(condition, "needs."+string(constants.AgentJobName)+".result") {
		t.Errorf("Expected detection job condition to check agent result, got: %q", condition)
	}
	if !strings.Contains(condition, "'skipped'") {
		t.Errorf("Expected detection job condition to check for skipped status, got: %q", condition)
	}

	// Must NOT require output_types or has_patch — detection runs unconditionally when the agent ran,
	// and the detection_guard step inside the job handles the no-output case.
	if strings.Contains(condition, "outputs.output_types") {
		t.Errorf("Detection job condition must not gate on output_types; got: %q", condition)
	}
	if strings.Contains(condition, "outputs.has_patch") {
		t.Errorf("Detection job condition must not gate on has_patch; got: %q", condition)
	}
}

// TestDetectionJobPermissionsIndentation verifies that the detection job's permissions block
// is correctly indented in the rendered YAML output.
// Regression test for the indentation bug where c.indentYAMLLines was called on
// RenderToYAML() output which already uses 6-space indentation for permission values,
// resulting in 10-space indentation instead of the correct 6.
func TestDetectionJobPermissionsIndentation(t *testing.T) {
	tests := []struct {
		name            string
		data            *WorkflowData
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "copilot-requests permission produces correctly indented permissions",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
				Permissions: permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite}),
			},
			// permission values must be indented by exactly 6 spaces (4 for job key + 2 for sub-key)
			wantContains: []string{
				"      copilot-requests: write",
				"COPILOT_GITHUB_TOKEN: ${{ github.token }}",
			},
			// Over-indented value (10 spaces) must not appear - this was the bug
			wantNotContains: []string{
				"          copilot-requests: write",
				"COPILOT_GITHUB_TOKEN: ${{ secrets.COPILOT_GITHUB_TOKEN }}",
			},
		},
		{
			name: "copilot-requests permission omitted from output when not configured",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			// copilot-requests should not be in the output when the permission is not set
			wantContains:    []string{},
			wantNotContains: []string{"copilot-requests: write"},
		},
		{
			name: "github-oidc engine auth adds id-token: write to detection job",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine: &EngineConfig{
					ID:   "claude",
					Auth: &EngineAuthConfig{Type: "github-oidc"},
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
				Permissions: permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIdToken: PermissionWrite}),
			},
			wantContains:    []string{"      id-token: write"},
			wantNotContains: []string{},
		},
		{
			name: "complete OpenAI OIDC environment adds id-token permission",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine: &EngineConfig{
					ID: "codex",
					Env: map[string]string{
						"AWF_AUTH_TYPE":                        "github-oidc",
						"AWF_AUTH_PROVIDER":                    "openai",
						"AWF_AUTH_OPENAI_IDENTITY_PROVIDER_ID": "idp",
						"AWF_AUTH_OPENAI_SERVICE_ACCOUNT_ID":   "service-account",
						"AWF_AUTH_OIDC_AUDIENCE":               "https://api.openai.com/v1",
					},
				},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			wantContains: []string{"      id-token: write"},
		},
		{
			name: "unvalidated OIDC environment does not grant id-token permission",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine: &EngineConfig{
					ID: "codex",
					Env: map[string]string{
						"AWF_AUTH_TYPE":     "github-oidc",
						"AWF_AUTH_PROVIDER": "openai",
					},
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			wantNotContains: []string{"id-token: write"},
		},
		{
			name: "observability.otlp.github-app auth adds id-token: write to detection job",
			data: &WorkflowData{
				DisplayName: "test-workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					GitHubApp: &observability.GitHubAppAuth{},
				},
			},
			wantContains:    []string{"      id-token: write"},
			wantNotContains: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			job, err := compiler.buildDetectionJob(tt.data, activationResult{hasActivation: true})
			if err != nil {
				t.Fatalf("buildDetectionJob() error: %v", err)
			}
			if job == nil {
				t.Fatal("buildDetectionJob() returned nil job")
			}

			job.steps = job.loweredTestSteps()
			if err := compiler.jobManager.AddJob(job); err != nil {
				t.Fatalf("AddJob() error: %v", err)
			}

			compiler.jobManager.ensureOTLPOIDCJobPermissions()
			var yamlBuf strings.Builder
			compiler.jobManager.WriteJobsYAML(&yamlBuf)
			yamlOutput := yamlBuf.String()

			for _, expected := range tt.wantContains {
				if !strings.Contains(yamlOutput, expected) {
					t.Errorf("YAML output should contain %q, but got:\n%s", expected, yamlOutput)
				}
			}
			for _, unexpected := range tt.wantNotContains {
				if strings.Contains(yamlOutput, unexpected) {
					t.Errorf("YAML output should NOT contain %q, but got:\n%s", unexpected, yamlOutput)
				}
			}
		})
	}
}

// TestWorkspaceCheckoutForDetectionStep verifies that a conditional checkout step
// is added to the detection job when threat detection is enabled, allowing the
// bundled reader to resolve prerequisites from the prepared repository.
func TestWorkspaceCheckoutForDetectionStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	stepsString := strings.Join(job.stepFragments(), "")

	// Workspace checkout step should be present
	if !strings.Contains(stepsString, "Checkout repository (gh-aw default)") {
		t.Error("Detection job should include workspace checkout step")
	}

	// Checkout preparation must still run after an earlier preparation failure,
	// while remaining conditional on the agent having produced a patch.
	checkoutStep := extractWorkflowStepByName(t, stepsString, "Checkout repository (gh-aw default)")
	expectedCondition := "if: always() && needs." + string(constants.AgentJobName) + ".outputs.has_patch == 'true'"
	if !strings.Contains(checkoutStep, expectedCondition) {
		t.Errorf("Workspace checkout step should have has_patch condition, expected %q in steps", expectedCondition)
	}

	// Step should disable credential persistence
	if !strings.Contains(stepsString, "persist-credentials: false") {
		t.Error("Workspace checkout step should set persist-credentials: false")
	}

	// Step should use pinned actions/checkout
	checkoutPin := getActionPin("actions/checkout")
	if checkoutPin == "" {
		t.Fatal("Expected actions/checkout to have a pin")
	}
	if !strings.Contains(stepsString, checkoutPin) {
		t.Errorf("Workspace checkout step should use pinned action %q", checkoutPin)
	}
}

// TestDetectionJobAlwaysHasContentsRead verifies that the detection job always
// receives contents: read permission (required for the workspace checkout step),
// even in production mode.
func TestDetectionJobAlwaysHasContentsRead(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	// contents: read should be present in all modes
	if !strings.Contains(job.Permissions.RenderToYAML(), "contents: read") {
		t.Errorf("Detection job should always have contents: read permission, got permissions:\n%s", job.Permissions.RenderToYAML())
	}
}

// TestWorkspaceCheckoutPresentWithCustomSteps verifies that when the
// detection engine is disabled but custom steps exist, the detection job
// still includes the workspace checkout step (custom steps may also need context).
func TestWorkspaceCheckoutPresentWithCustomSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{
				EngineDisabled: true,
				Steps: []any{
					map[string]any{"name": "Custom check", "run": "echo custom"},
				},
			},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job, but custom steps are configured")
	}

	stepsString := strings.Join(job.stepFragments(), "")
	if !strings.Contains(stepsString, "Checkout repository (gh-aw default)") {
		t.Error("Detection job with custom steps should still include workspace checkout step")
	}
}

// TestWorkspaceCheckoutStepOrdering verifies that the workspace checkout step
// appears after the artifact download and before the detection steps.
func TestWorkspaceCheckoutStepOrdering(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	stepsString := strings.Join(job.stepFragments(), "")

	downloadIdx := strings.Index(stepsString, "Download agent output artifact")
	checkoutIdx := strings.Index(stepsString, "Checkout repository (gh-aw default)")
	guardIdx := strings.Index(stepsString, "Check if detection needed")

	if downloadIdx < 0 {
		t.Fatal("Expected 'Download agent output artifact' step in detection job")
	}
	if checkoutIdx < 0 {
		t.Fatal("Expected 'Checkout repository (gh-aw default)' step in detection job")
	}
	if guardIdx < 0 {
		t.Fatal("Expected 'Check if detection needed' step in detection job")
	}

	if checkoutIdx < downloadIdx {
		t.Error("Workspace checkout step should appear after artifact download step")
	}
	if checkoutIdx > guardIdx {
		t.Error("Workspace checkout step should appear before detection guard step")
	}
}

func TestDetectionJobSeparatesActivationAndAgentArtifacts(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	stepsString := strings.Join(job.stepFragments(), "")
	activationDownloadIdx := strings.Index(stepsString, "Download activation artifact")
	agentDownloadIdx := strings.Index(stepsString, "Download agent output artifact")
	prepareIdx := strings.Index(stepsString, "Prepare threat detection files")

	if activationDownloadIdx < 0 {
		t.Fatal("Expected 'Download activation artifact' step in detection job")
	}
	if agentDownloadIdx < 0 {
		t.Fatal("Expected 'Download agent output artifact' step in detection job")
	}
	if prepareIdx < 0 {
		t.Fatal("Expected 'Prepare threat detection files' step in detection job")
	}
	if activationDownloadIdx > agentDownloadIdx {
		t.Error("Activation artifact download should appear before agent output download")
	}
	if agentDownloadIdx > prepareIdx {
		t.Error("Agent output download should appear before detection file preparation")
	}
	if !strings.Contains(stepsString, "name: activation") {
		t.Error("Detection job should download the activation artifact so prompt files are available")
	}
	if !strings.Contains(stepsString[activationDownloadIdx:agentDownloadIdx], "path: ${{ runner.temp }}/gh-aw-detection-activation\n") {
		t.Error("Activation must download outside the agent artifact directory")
	}
	if !strings.Contains(stepsString[agentDownloadIdx:prepareIdx], "path: /tmp/gh-aw/\n") {
		t.Error("Agent outputs must still download to the shared artifact directory")
	}
	if !strings.Contains(stepsString[prepareIdx:], `prepare_detection_inputs.sh" "${RUNNER_TEMP}/gh-aw-detection-activation" "/tmp/gh-aw"`) ||
		!strings.Contains(stepsString[prepareIdx:], `ACTIVATION_DOWNLOAD_OUTCOME: ${{ steps.download-detection-activation.outcome }}`) {
		t.Error("Preparation must use the isolated activation directory and check the download outcome")
	}
	restoreIdx := strings.Index(stepsString, "name: Restore activation metadata")
	if restoreIdx < agentDownloadIdx || restoreIdx > prepareIdx {
		t.Fatal("Activation metadata must be restored after the agent download and before preparation")
	}
	restoreStep := stepsString[restoreIdx:prepareIdx]
	if !strings.Contains(restoreStep, `bash "${RUNNER_TEMP}/gh-aw/actions/restore_detection_activation_metadata.sh" "${RUNNER_TEMP}/gh-aw-detection-activation" "/tmp/gh-aw"`) {
		t.Errorf("Activation metadata restoration must use the isolated activation directory:\n%s", restoreStep)
	}
	if strings.Contains(restoreStep, "for metadata_file") {
		t.Error("Activation metadata restoration must not inline runtime logic")
	}
}

func TestDetectionSetupDependentConditions(t *testing.T) {
	type conditionStep struct {
		Name string `yaml:"name"`
		ID   string `yaml:"id"`
		If   string `yaml:"if"`
	}
	parseSteps := func(content string) map[string]conditionStep {
		t.Helper()
		var parsed struct {
			Steps []conditionStep `yaml:"steps"`
		}
		require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+content), &parsed))
		steps := make(map[string]conditionStep, len(parsed.Steps))
		for _, step := range parsed.Steps {
			steps[step.Name] = step
		}
		return steps
	}
	evaluate := func(condition string, outcomes map[string]string) bool {
		t.Helper()
		parsed, err := conditions.ParseExpression(condition)
		require.NoError(t, err)
		return evaluateRedactionUploadGate(t, parsed, outcomes)
	}
	dataForTest := func(arc bool) *WorkflowData {
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		}
		if arc {
			data.Runner = runnerfeature.Config{Topology: runnerfeature.TopologyArcDind}
		}
		return data
	}

	for _, tt := range []struct {
		name string
		mode ActionMode
		arc  bool
	}{
		{name: "local action mode hosted"},
		{name: "script mode hosted", mode: ActionModeScript},
		{name: "local action mode ARC DinD", arc: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			if tt.mode != "" {
				compiler.settings.actionMode = tt.mode
			}
			job, err := compiler.buildDetectionJob(dataForTest(tt.arc), activationResult{hasActivation: true})
			require.NoError(t, err)
			require.NotNil(t, job)

			steps := parseSteps(strings.Join(job.stepFragments(), ""))
			require.Equal(t, "setup", steps["Setup Scripts"].ID)
			require.Equal(t, "detection_guard", steps["Check if detection needed"].ID)

			for _, name := range []string{"Restore activation metadata", "Check if detection needed"} {
				condition := steps[name].If
				assert.False(t, evaluate(condition, map[string]string{"steps.setup.outcome": "failure"}), "setup failure must skip %s", name)
				assert.True(t, evaluate(condition, map[string]string{
					"steps.setup.outcome":             "success",
					"steps.detection_prepare.outcome": "failure",
				}), "a later failure must not suppress %s", name)
			}

			reset := steps["Reset threat detection staging"].If
			if tt.arc {
				assert.False(t, evaluate(reset, map[string]string{"steps.setup.outcome": "failure"}))
				assert.True(t, evaluate(reset, map[string]string{"steps.setup.outcome": "success"}))
			} else {
				assert.True(t, evaluate(reset, nil), "non-ARC reset remains unconditional")
			}
		})
	}

	steps := parseSteps(strings.Join(newJobBuilderCompiler().buildDetectionJobSteps(
		dataForTest(true), activationResult{hasActivation: true},
	), ""))
	require.NotContains(t, steps, "Setup Scripts")
	assert.True(t, evaluate(steps["Check if detection needed"].If, nil), "no-setup fallback must remain unconditional")
	assert.True(t, evaluate(steps["Reset threat detection staging"].If, nil), "no-setup fallback must remain unconditional")

	outcomes := map[string]string{
		"steps.detection_guard.outputs.run_detection":  "",
		"steps.detection_checkout_credentials.outcome": "success",
		"steps.detection_prepare.outcome":              "success",
	}
	assert.False(t, evaluate(detectionPreparedCondition, outcomes), "empty guard output must not enter the detection branch")
	assert.False(t, evaluate(detectionSkippedCondition, outcomes), "empty guard output must not enter the skipped-detection branch")
	outcomes["steps.detection_guard.outputs.run_detection"] = "true"
	assert.True(t, evaluate(detectionPreparedCondition, outcomes))
	assert.False(t, evaluate(detectionSkippedCondition, outcomes))
	outcomes["steps.detection_guard.outputs.run_detection"] = "false"
	assert.False(t, evaluate(detectionPreparedCondition, outcomes))
	assert.True(t, evaluate(detectionSkippedCondition, outcomes))
}

func TestDetectionJobClearsInheritedAgentUsageWithoutDetectionGuard(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	steps := strings.Join(job.stepFragments(), "")
	cleanup := "      - name: Clear agent token usage\n" +
		"        if: always()\n" +
		"        run: rm -f /tmp/gh-aw/agent_usage.json\n"
	cleanupIdx := strings.Index(steps, cleanup)
	if cleanupIdx < 0 {
		t.Fatal("Expected agent usage cleanup to run with always(), independently of run_detection")
	}

	downloadSteps := renderedSharedSteps(buildAgentOutputDownloadSteps(artifactPrefixExprForAgentDownstreamJob(data), compiler.getActionPin))
	if !strings.Contains(steps, downloadSteps+cleanup) {
		t.Error("Agent usage cleanup should run immediately after the agent artifact download steps")
	}
	guardIdx := strings.Index(steps, "Check if detection needed")
	if guardIdx < 0 || cleanupIdx > guardIdx {
		t.Error("Agent usage cleanup should run before the detection guard")
	}
}

func TestDetectionActivationArtifactDownloadUsesActivationPrefixForWorkflowCall(t *testing.T) {
	steps := renderedSharedSteps(buildDetectionActivationArtifactDownloadSteps(artifactPrefixExprForDownstreamJob(&WorkflowData{
		Triggers: TriggerSummary{YAML: "workflow_call"},
	}), getActionPin))

	expected := "name: ${{ needs.activation.outputs.artifact_prefix }}activation"
	if !strings.Contains(steps, expected) {
		t.Fatalf("Expected workflow_call detection activation download to use %q, got:\n%s", expected, steps)
	}
	if strings.Contains(steps, "needs.agent.outputs.artifact_prefix") {
		t.Fatalf("Detection activation artifact download must not use the agent prefix, got:\n%s", steps)
	}
}

// TestBuildDetectionJobNeedsIncludesMainEngineEnvJobs verifies that when the main
// engine env contains a needs expression and a detection-specific engine config also
// exists, the referenced custom job is still added to the detection job's needs.
// This tests the merged-env dependency scan path.
func TestBuildDetectionJobNeedsIncludesMainEngineEnvJobs(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{
			ID: "codex",
			Env: map[string]string{
				// This expression references a custom job "router" from the main engine env.
				"OPENAI_BASE_URL": "${{ needs.router.outputs.url }}",
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{
				// Detection-specific config exists, which previously caused the scan
				// to use only this env, missing the main engine env expression above.
				EngineConfig: &EngineConfig{
					ID: "codex",
					Env: map[string]string{
						"CUSTOM_FLAG": "1",
					},
				},
			},
		},
		Jobs: map[string]any{
			"router": map[string]any{},
		},
	}

	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() error: %v", err)
	}
	if job == nil {
		t.Fatal("buildDetectionJob() returned nil job")
	}

	if !slices.Contains(job.Needs, "router") {
		t.Fatalf("expected detection job needs to include 'router' (referenced via main engine OPENAI_BASE_URL); got needs: %v", job.Needs)
	}

	data.SafeOutputs.ThreatDetection.EngineConfig.ID = "copilot"
	data.SafeOutputs.ThreatDetection.EngineConfig.Env["CUSTOM_FLAG"] = "${{ needs.detection_router.outputs.flag }}"
	data.Jobs["detection_router"] = map[string]any{}
	job, err = compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	if err != nil {
		t.Fatalf("buildDetectionJob() with different engine error: %v", err)
	}
	if slices.Contains(job.Needs, "router") {
		t.Fatalf("different detection engine must not depend on main provider job; got needs: %v", job.Needs)
	}
	if !slices.Contains(job.Needs, "detection_router") {
		t.Fatalf("detection-specific env job dependency was lost; got needs: %v", job.Needs)
	}
}

// TestDetectionJobEnvironmentInheritance verifies that the detection job correctly
// handles all three environment wiring scenarios:
//  1. No environment configured → detection job has no environment field.
//  2. Top-level data.Environment is set → detection job inherits it unconditionally.
//  3. ThreatDetectionConfig.Environment override is set → raw name is normalised to
//     "environment: <name>" and takes precedence over data.Environment.
//
// Also verifies that multi-line environment blocks (environment:\n  name: …\n  url: …)
// are indented correctly so the compiled YAML remains valid.
func TestDetectionJobEnvironmentInheritance(t *testing.T) {
	tests := []struct {
		name            string
		topLevelEnv     string
		detectionEnv    string
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:            "no environment configured",
			topLevelEnv:     "",
			detectionEnv:    "",
			wantNotContains: []string{"environment:"},
		},
		{
			name:            "inherits top-level simple environment",
			topLevelEnv:     "environment: production",
			detectionEnv:    "",
			wantContains:    []string{"    environment: production"},
			wantNotContains: []string{},
		},
		{
			name:         "inherits top-level multi-line environment and indents correctly",
			topLevelEnv:  "environment:\n  name: production\n  url: https://example.com",
			detectionEnv: "",
			// After indentYAMLLines("    "), lines 2+ gain 4 extra spaces.
			wantContains: []string{
				"    environment:",
				"      name: production",
				"      url: https://example.com",
			},
			wantNotContains: []string{},
		},
		{
			name:            "threat-detection environment override normalises raw name",
			topLevelEnv:     "",
			detectionEnv:    "aoai-model",
			wantContains:    []string{"    environment: aoai-model"},
			wantNotContains: []string{},
		},
		{
			name:            "threat-detection environment override takes precedence over top-level",
			topLevelEnv:     "environment: production",
			detectionEnv:    "aoai-model",
			wantContains:    []string{"    environment: aoai-model"},
			wantNotContains: []string{"environment: production"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Engine:      &EngineConfig{ID: "copilot"},
				Environment: tt.topLevelEnv,
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						Environment: tt.detectionEnv,
					},
				},
			}

			job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
			if err != nil {
				t.Fatalf("buildDetectionJob() error: %v", err)
			}
			if job == nil {
				t.Fatal("buildDetectionJob() returned nil job")
			}

			if err := compiler.jobManager.AddJob(job); err != nil {
				t.Fatalf("AddJob() error: %v", err)
			}

			var yamlBuf strings.Builder
			compiler.jobManager.WriteJobsYAML(&yamlBuf)
			yamlOutput := yamlBuf.String()

			for _, want := range tt.wantContains {
				if !strings.Contains(yamlOutput, want) {
					t.Errorf("YAML output should contain %q\ngot:\n%s", want, yamlOutput)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(yamlOutput, notWant) {
					t.Errorf("YAML output should NOT contain %q\ngot:\n%s", notWant, yamlOutput)
				}
			}
		})
	}
}

func TestDetectionJobWithoutActivationJob(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	with, err := compiler.buildDetectionJob(data, activationResult{
		hasActivation: true,
		bindings:      []*ExpressionMapping{{EnvVar: "GH_AW_DEFERRED_AA", Content: "needs.release.outputs.release_id"}},
	})
	require.NoError(t, err)
	require.NotNil(t, with)
	assert.Equal(t, []string{"agent", "activation", "release"}, with.Needs)
	assert.Contains(t, strings.Join(with.stepFragments(), ""), "GH_AW_DEFERRED_AA: ${{ needs.release.outputs.release_id }}")

	without, err := compiler.buildDetectionJob(data, activationResult{})
	require.NoError(t, err)
	require.NotNil(t, without)
	assert.Equal(t, []string{"agent"}, without.Needs)
	assert.Equal(t, with.If, without.If)
	stepsString := strings.Join(without.stepFragments(), "")
	for _, unexpected := range []string{
		"Download activation artifact",
		"Restore activation metadata",
		"ACTIVATION_DOWNLOAD_OUTCOME",
		"needs.activation.",
		"GH_AW_DEFERRED_AA",
	} {
		assert.NotContains(t, stepsString, unexpected)
	}
	assert.Contains(t, stepsString, `prepare_detection_inputs.sh" --no-activation`)
	assert.Contains(t, stepsString, "Download agent output artifact")
}
