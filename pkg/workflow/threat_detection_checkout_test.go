package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	yaml "github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Standalone detector tests have no preceding agent build.
func (c *compilerInputs) testWorkspaceCheckouts(data *WorkflowData) ([]detectionCheckout, error) {
	sections := prepareDetectionCheckoutStepSections(data)
	selected := agentCheckouts{merged: data.Checkout.Merge(), defaultEmitted: c.shouldAddCheckoutStep(data)}
	return selected.workspaceCheckouts(sections)
}

func (c *compilerInputs) detectionCheckouts(data *WorkflowData) ([]detectionCheckout, error) {
	selected, err := c.testWorkspaceCheckouts(data)
	if err != nil {
		return nil, err
	}
	return replayCheckouts(selected, readWorkflowEnv(data.Env))
}

func (c *compilation) testReplaySteps(t *testing.T, data *WorkflowData) []string {
	t.Helper()
	checkouts, err := c.detectionCheckouts(data)
	require.NoError(t, err)
	steps, _ := c.renderDetectionCheckouts(data, checkouts)
	return steps
}

func TestDetectionUsesAgentSelection(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		PreSteps:      testSteps(t, "pre-steps:\n  - uses: actions/checkout@v6\n    with:\n      path: source\n"),
		Steps:         testSteps(t, "steps:\n  - uses: actions/checkout@v6\n    if: ${{ false }}\n    with:\n      path: source\n"),
		PreAgentSteps: testSteps(t, "pre-agent-steps:\n  - uses: actions/checkout@v6\n    with:\n      repository: ${{ steps.select.outputs.repo }}\n      path: other\n"),
		SafeOutputs:   &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	job, result, err := c.builderInputs().buildMainJob(c.compilation, c.stepOrderTracker, data, activationResult{})
	require.NoError(t, err)
	require.Len(t, result.checkouts, 3)
	agent := strings.Join(job.stepFragments(), "")
	result.data.PreSteps, result.data.Steps, result.data.PreAgentSteps = nil, nil, nil
	detector, err := c.assembleDetectionJob(c.engineBinding, result.data, activationResult{}, result.checkouts)
	require.NoError(t, err)
	replay := strings.Join(detector.stepFragments(), "")
	for _, item := range result.checkouts {
		require.NotEmpty(t, item.stepID)
		require.Contains(t, agent, "steps."+item.stepID+".outcome")
		require.Contains(t, replay, "."+item.key+"[0].sha")
	}
	require.NotContains(t, replay, "steps.select.outputs.repo")
	require.NotContains(t, replay, ".root[0].sha")
}

func TestDetectionTrialRootMatchesAgent(t *testing.T) {
	c := newJobBuilderCompiler()
	c.trialMode = true
	c.trialLogicalRepoSlug = "org/trial"
	data := &WorkflowData{
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{
			GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubToken: "${{ secrets.DETECTOR }}",
		}}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	job, result, err := c.builderInputs().buildMainJob(c.compilation, c.stepOrderTracker, data, activationResult{})
	require.NoError(t, err)
	steps := strings.Join(job.stepFragments(), "")
	require.Contains(t, steps, "repository: org/trial")
	require.Contains(t, steps, `GH_AW_CHECKOUT_STATE_0_REPOSITORY: "org/trial"`)
	require.NotContains(t, steps, "secrets.DETECTOR")
	replay, err := replayCheckouts(result.checkouts, readWorkflowEnv(data.Env))
	require.NoError(t, err)
	require.Len(t, replay, 1)
	require.Equal(t, "${{ secrets.DETECTOR }}", replay[0].entry.Token)
}

func TestDetectionTrialAdditionalRefs(t *testing.T) {
	depth := 0
	manager := NewCheckoutManager([]*CheckoutConfig{{
		GitHubToken: "${{ steps.agent.outputs.token }}",
		FetchDepth:  &depth, Fetch: []string{"refs/heads/base:refs/remotes/origin/base"},
	}})
	selected, err := manager.agentCheckouts(true, "org/trial").workspaceCheckouts(detectionCheckoutStepSections{})
	require.NoError(t, err)
	replay, err := replayCheckouts(selected, readWorkflowEnv(WorkflowEnv{}))
	require.NoError(t, err)
	c := newJobBuilderCompiler()
	require.Contains(t, c.captureCheckoutStateStep(selected), `GH_AW_CHECKOUT_STATE_0_FETCH_DEPTH: "0"`)
	rendered, _ := c.renderDetectionCheckouts(&WorkflowData{}, replay)
	steps := strings.Join(rendered, "")
	require.Contains(t, steps, `GH_AW_CHECKOUT_DEPTH: "0"`)
	require.Contains(t, steps, resolveGitHubToken(""))
	require.NotContains(t, steps, "steps.agent.outputs.token")
}

func TestDetectionCheckoutValidationOnlyWhenCapturing(t *testing.T) {
	data := &WorkflowData{
		Steps:       testSteps(t, "steps:\n  - uses: actions/checkout@v6\n    with:\n      fetch-depth: ${{ inputs.depth }}\n"),
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	c := newJobBuilderCompiler()
	_, _, err := c.buildMainJob(data, activationResult{})
	require.ErrorContains(t, err, "authored checkout fetch-depth")
	data.SafeOutputs = nil
	job, _, err := c.buildMainJob(data, activationResult{})
	require.NoError(t, err)
	require.NotContains(t, strings.Join(job.stepFragments(), ""), "capture_checkout_state")
}

func TestCompiledWorkflowStepNames(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
checkout: false
steps:
  - name: Optional first checkout
    id: first
    if: ${{ false }}
    uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
    with:
      path: first
      persist-credentials: false
  - name: Optional second checkout
    id: second
    if: ${{ false }}
    uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
    with:
      path: second
      persist-credentials: false
tools:
  cache-memory:
    - id: default
      key: memory-default
    - id: notes
      key: memory-notes
safe-outputs:
  create-pull-request:
  threat-detection: true
---
Make a change.
`)
	var workflow struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	require.Contains(t, workflow.Jobs, "agent")
	require.Contains(t, workflow.Jobs, "detection")
	for job, data := range workflow.Jobs {
		t.Run(job, func(t *testing.T) {
			names := make(map[string]bool)
			for i, step := range data.Steps {
				name, _ := step["name"].(string)
				name = strings.TrimSpace(name)
				assert.NotEmpty(t, name, "step %d", i+1)
				assert.False(t, names[name], "duplicate step name %q", name)
				names[name] = true
			}
		})
	}

	agentNames := make(map[string]any)
	var gitSetupNames []string
	for _, step := range workflow.Jobs["agent"].Steps {
		if id, ok := step["id"].(string); ok {
			agentNames[id] = step["name"]
		}
		if name, _ := step["name"].(string); strings.HasPrefix(name, "Configure Git credentials") {
			gitSetupNames = append(gitSetupNames, name)
		}
	}
	assert.Equal(t, []string{"Configure Git credentials", "Configure Git credentials after agent execution"}, gitSetupNames)
	assert.Equal(t, "Optional first checkout", agentNames["first"])
	assert.Equal(t, "Optional second checkout", agentNames["second"])
	for _, id := range []string{"validate_recovery_envelopes", "validate_final_recovery_envelopes", "validate_recovery_cache_default", "validate_recovery_cache_notes"} {
		assert.Contains(t, agentNames, id)
	}

	var replayNames []string
	for _, step := range workflow.Jobs["detection"].Steps {
		uses, _ := step["uses"].(string)
		guard, _ := step["if"].(string)
		if strings.HasPrefix(uses, "actions/checkout@") && strings.Contains(guard, "steps.detection_checkout_state.outputs.state") {
			name, _ := step["name"].(string)
			replayNames = append(replayNames, name)
		}
	}
	// Both authored checkouts are skipped, so replay names must not depend on their state.
	assert.Equal(t, []string{"Checkout recorded repository (0)", "Checkout recorded repository (1)"}, replayNames)
}

func detectionReviewSteps(t *testing.T, content string) []map[string]any {
	t.Helper()
	var document struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+content), &document))
	return document.Steps
}

func TestDetectionCheckoutIgnoresStepLabelsInSparsePatterns(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
checkout:
  - sparse-checkout: |
      name: Clear partial clone markers
      continue-on-error: false
    fetch: ["main"]
  - repository: org/side
    path: side
    fetch-depth: 0
    fetch: ["release"]
safe-outputs:
  create-pull-request:
  threat-detection: true
---
Make a change.
`)
	agent := extractJobSection(lock, "agent")
	detection := extractJobSection(lock, "detection")
	for _, command := range []string{"ls-remote --exit-code", "remote.origin.promisor"} {
		require.Contains(t, agent, command)
		require.NotContains(t, detection, command)
	}
	require.Equal(t, 2, strings.Count(detection, "restoreRefs(entry,"))
	require.Contains(t, detection, "fetch-depth: 0")
	var jobs map[string]struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(detection), &jobs))
	for _, step := range jobs["detection"].Steps {
		inputs, _ := step["with"].(map[string]any)
		ref, _ := inputs["ref"].(string)
		if step["name"] == "Checkout repository (gh-aw default)" && ref == "" && inputs["sparse-checkout"] != nil {
			require.Contains(t, inputs["sparse-checkout"], "name: Clear partial clone markers")
			require.Equal(t, true, step["continue-on-error"])
			return
		}
	}
	t.Fatal("missing sparse replay checkout")
}

func TestDetectionDefaultCheckoutUsesEventRevision(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: issues
engine: copilot
permissions:
  contents: read
safe-outputs:
  create-pull-request:
---
Make a change.
`)
	detection := extractJobSection(lock, "detection")
	var jobs map[string]struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(detection), &jobs))
	for _, step := range jobs["detection"].Steps {
		if step["name"] != "Checkout repository (gh-aw default)" {
			continue
		}
		require.Equal(t, map[string]any{"persist-credentials": false}, step["with"])
		require.Contains(t, step["if"], "needs.agent.outputs.has_patch == 'true'")
		require.Contains(t, detection, "process.env.GITHUB_REPOSITORY || ''")
		require.NotContains(t, detection, ".root[0].repository")
		require.NotContains(t, detection, ".root[0].path")
		return
	}
	t.Fatal("missing event checkout in detection job")
}

func TestDetectionReusesConfiguredCheckouts(t *testing.T) {
	depth := 12
	data := &WorkflowData{
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Ref: "development", FetchDepth: &depth, SparseCheckout: "src", GitHubToken: "${{ secrets.READ_TOKEN }}", Fetch: []string{"refs/heads/base:refs/remotes/origin/base"}},
			{Repository: "org/side", Path: "side", Ref: "release", FetchDepth: &depth, GitHubToken: "${{ secrets.SIDE_TOKEN }}"},
		}},
	}
	c := newJobBuilderCompiler()
	steps := strings.Join(c.testReplaySteps(t, data), "")
	checkouts := 0
	for _, step := range detectionReviewSteps(t, steps) {
		if step["id"] == "detection_checkout_credentials" {
			require.Equal(t, "always()", step["if"])
			require.Nil(t, step["continue-on-error"])
		} else {
			require.Contains(t, step["if"], "needs.agent.outputs.has_patch == 'true'")
			require.Contains(t, step["if"], "always()")
			require.Equal(t, true, step["continue-on-error"])
		}
		if uses, ok := step["uses"].(string); ok && strings.HasPrefix(uses, "actions/checkout@") {
			checkouts++
			inputs := step["with"].(map[string]any)
			require.Equal(t, false, inputs["persist-credentials"])
			require.Contains(t, inputs["ref"], "detection_checkout_state.outputs.state")
		}
	}
	require.Equal(t, 2, checkouts)
	for _, want := range []string{"fetch-depth: 12", "sparse-checkout:", "secrets.READ_TOKEN", "secrets.SIDE_TOKEN", ".checkout_1[0].repository", ".checkout_1[0].path", "Restore recorded checkout refs", "verify_git_credentials.sh"} {
		require.Contains(t, steps, want)
	}
	require.NotContains(t, steps, "ref: development")
	require.NotContains(t, steps, "ref: release")
	require.Equal(t, "development", data.Checkout.Entries[0].Ref, "detector generation must not mutate agent configuration")
}

func TestDetectionCheckoutStateAndCleanupOrdering(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, "---\non: workflow_dispatch\nengine: copilot\ncheckout:\n  ref: development\n  force-clean-git-credentials: true\nsafe-outputs:\n  create-pull-request:\n---\nMake a change.\n")
	var workflow struct {
		Jobs map[string]struct {
			Steps   []map[string]any  `yaml:"steps"`
			Outputs map[string]string `yaml:"outputs"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	agent := workflow.Jobs["agent"]
	require.Equal(t, "${{ steps.capture_checkout_state.outputs.state }}", agent.Outputs["checkout_state"])
	capture, execution := -1, -1
	for i, step := range agent.Steps {
		if step["id"] == "capture_checkout_state" {
			capture = i
		}
		if step["id"] == "agentic_execution" {
			execution = i
		}
	}
	require.GreaterOrEqual(t, capture, 0)
	require.Greater(t, execution, capture)
	detection := workflow.Jobs["detection"]
	cleanup, execution := -1, -1

	for i, step := range detection.Steps {
		if step["name"] == "Verify detection checkout credentials" {
			cleanup = i
			require.Equal(t, "always()", step["if"])
			require.Equal(t, "detection_checkout_credentials", step["id"])
		}
		if step["id"] == "detection_agentic_execution" {
			execution = i
			require.Contains(t, step["if"], detectionCredentialsCondition)
		}
	}
	require.GreaterOrEqual(t, cleanup, 0)
	require.Greater(t, execution, cleanup)
	require.Contains(t, lock, "GH_AW_DETECTION_CHECKOUT_PATHS:")
}

func TestDetectionCheckoutDisabledAndRuntimeSelection(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{Checkout: checkout.Resolved{Disabled: true}}
	require.NotContains(t, strings.Join(c.testReplaySteps(t, data), ""), "uses: actions/checkout@")
	data.SafeOutputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}
	request := func() *CheckoutConfig {
		return &CheckoutConfig{Repository: "${{ needs.select.outputs.repos }}", Multi: true, Path: "targets", AllowedRepos: []string{"org/*"}}
	}
	data.Checkout.Entries = []*CheckoutConfig{request()}
	selected, err := c.testWorkspaceCheckouts(data)
	require.NoError(t, err)
	capture := detectionReviewSteps(t, c.captureCheckoutStateStep(selected))
	env := capture[0]["env"].(map[string]any)
	require.Equal(t, "checkout_0", env["GH_AW_CHECKOUT_STATE_0_KEY"])
	require.Equal(t, "0", env["GH_AW_CHECKOUT_STATE_0_DYNAMIC"])
	steps := strings.Join(c.testReplaySteps(t, data), "")
	require.Equal(t, []*CheckoutConfig{request()}, data.Checkout.Entries)
	require.Contains(t, steps, "toJSON(fromJSON(steps.detection_checkout_state.outputs.state || '{}').checkout_0)")
	require.NotContains(t, steps, "needs.select.outputs.repos")
	require.Contains(t, steps, "GH_AW_DYNAMIC_PERSIST: \"false\"")
	require.Contains(t, steps, "GH_AW_DYNAMIC_ALLOWED_REPOS:")
	require.Contains(t, steps, "cleanCredentials: true")
}

func TestDetectionCheckoutAppCredentialsAndDependencies(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Checkout: checkout.Resolved{
			SkipDefault: true,
			Entries:     []*CheckoutConfig{{Repository: "${{ needs.select.outputs.repo }}", Path: "target", GitHubApp: &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}}},
		},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		Jobs:        map[string]any{"select": map[string]any{"runs-on": "ubuntu-latest"}},
	}
	job, err := c.buildDetectionJob(data, activationResult{hasActivation: true})
	require.NoError(t, err)
	require.NotContains(t, job.Needs, "select", "repository selection is captured by agent; detection must not re-evaluate it")
	steps := strings.Join(job.stepFragments(), "")
	require.Contains(t, steps, "id: checkout-app-token-0")
	require.Contains(t, steps, "token: ${{ steps.checkout-app-token-0.outputs.token }}")
	require.Contains(t, steps, "persist-credentials: false")
	require.NotContains(t, steps, "persist-credentials: true")
	require.NotContains(t, steps, "Checkout repository (gh-aw default)")
	execution := strings.Index(steps, "id: detection_agentic_execution")
	require.Positive(t, execution)
	end := strings.Index(steps[execution:], "        run: |")
	require.Positive(t, end)
	require.NotContains(t, steps[execution:execution+end], "checkout-app-token-0.outputs.token")
}

func TestDetectionAuthoredCheckoutAndAgentExpressions(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		Checkout:    checkout.Resolved{Disabled: true},
		Steps:       testSteps(t, "steps:\n  - uses: actions/checkout@v6\n    with:\n      repository: ${{ steps.select.outputs.repo }}\n      path: ${{ steps.select.outputs.path }}\n      token: ${{ secrets.READ_TOKEN }}\n      fetch-depth: 7\n"),
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	checkouts, err := c.detectionCheckouts(data)
	require.NoError(t, err)
	require.Len(t, checkouts, 1)
	capture := c.captureCheckoutStateStep(checkouts)
	require.Contains(t, capture, "steps.select.outputs.repo")
	require.Contains(t, capture, "steps.select.outputs.path")
	replay := strings.Join(c.testReplaySteps(t, data), "")
	require.NotContains(t, replay, "steps.select")
	require.Contains(t, replay, ".checkout_0[0].repository")
	require.Contains(t, replay, ".checkout_0[0].path")
	require.Contains(t, replay, "fetch-depth: 7")
	require.Contains(t, replay, "secrets.READ_TOKEN")

	// Custom checkout actions suppress the implicit root even without checkout:false.
	data.Checkout.Disabled = false
	checkouts, err = c.detectionCheckouts(data)
	require.NoError(t, err)
	require.Len(t, checkouts, 1)
}

func TestDetectionRejectsAgentOnlyCheckoutCredentials(t *testing.T) {
	for _, token := range []string{"${{ steps.mint.outputs.token }}", "${{ steps['mint'].outputs.token }}", "${{ env.CHECKOUT_TOKEN }}"} {
		data := &WorkflowData{
			Checkout:    checkout.Resolved{Entries: []*CheckoutConfig{{GitHubToken: token}}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		}
		_, err := newJobBuilderCompiler().buildDetectionJob(data, activationResult{hasActivation: true})
		require.ErrorContains(t, err, "configure checkout.github-token with a secret or checkout.github-app")
	}
}

func TestDetectionWildcardCheckoutAppCompilesStrictly(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, "---\non: workflow_dispatch\nengine: copilot\nstrict: true\ncheckout:\n  github-app:\n    client-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    repositories: ['*']\nsafe-outputs:\n  create-pull-request:\n---\nMake a change.\n")
	require.Contains(t, lock, "detection_checkout_credentials")
}
