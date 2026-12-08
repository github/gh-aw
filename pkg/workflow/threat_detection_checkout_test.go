package workflow

import (
	"strings"
	"testing"

	yaml "github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestDetectionReusesConfiguredCheckouts(t *testing.T) {
	depth := 12
	data := &WorkflowData{
		CheckoutConfigs: []*CheckoutConfig{
			{Ref: "development", FetchDepth: &depth, SparseCheckout: "src", GitHubToken: "${{ secrets.READ_TOKEN }}", Fetch: []string{"refs/heads/base:refs/remotes/origin/base"}},
			{Repository: "org/side", Path: "side", Ref: "release", FetchDepth: &depth, GitHubToken: "${{ secrets.SIDE_TOKEN }}"},
		},
	}
	c := NewCompiler()
	steps := strings.Join(c.buildWorkspaceCheckoutForDetectionStep(data), "")
	var parsed struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+steps), &parsed))
	checkouts := 0
	for _, step := range parsed.Steps {
		require.Contains(t, step["if"], "needs.agent.outputs.has_patch == 'true'")
		if uses, ok := step["uses"].(string); ok && strings.HasPrefix(uses, "actions/checkout@") {
			checkouts++
			inputs := step["with"].(map[string]any)
			require.Equal(t, false, inputs["persist-credentials"])
			require.Contains(t, inputs["ref"], "detection_checkout_state.outputs.state")
		}
	}
	require.Equal(t, 2, checkouts)
	for _, want := range []string{"fetch-depth: 12", "sparse-checkout:", "secrets.READ_TOKEN", "secrets.SIDE_TOKEN", "repository: org/side", "path: side", "refs/heads/base:refs/remotes/origin/base", "verify_git_credentials.sh"} {
		require.Contains(t, steps, want)
	}
	require.NotContains(t, steps, "ref: development")
	require.NotContains(t, steps, "ref: release")
	require.Equal(t, "development", data.CheckoutConfigs[0].Ref, "detector generation must not mutate agent configuration")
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
	checkoutCleanup := -1
	for i, step := range detection.Steps {
		if step["name"] == "Clean git credentials after checkout" {
			checkoutCleanup = i
		}
		if step["name"] == "Verify detection checkout credentials" {
			cleanup = i
		}
		if step["id"] == "detection_agentic_execution" {
			execution = i
		}
	}
	require.GreaterOrEqual(t, checkoutCleanup, 0)
	require.Greater(t, cleanup, checkoutCleanup)
	require.Greater(t, execution, cleanup)
	require.Contains(t, lock, "GH_AW_DETECTION_CHECKOUT_PATHS:")
}

func TestDetectionCheckoutDisabledAndRuntimeSelection(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{CheckoutDisabled: true}
	require.NotContains(t, strings.Join(c.buildWorkspaceCheckoutForDetectionStep(data), ""), "uses: actions/checkout@")
	data.CheckoutConfigs = []*CheckoutConfig{{Repository: "${{ needs.select.outputs.repos }}", Multi: true, Path: "targets", AllowedRepos: []string{"org/*"}}}
	steps := strings.Join(c.buildWorkspaceCheckoutForDetectionStep(data), "")
	require.Contains(t, steps, "GH_AW_DYNAMIC_CHECKOUT_STATE:")
	require.Contains(t, steps, "GH_AW_DYNAMIC_PERSIST: \"false\"")
	require.Contains(t, steps, "GH_AW_DYNAMIC_ALLOWED_REPOS:")
	require.Contains(t, steps, "cleanCredentials: true")
}

func TestDetectionCheckoutAppCredentialsAndDependencies(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{
		AI:                  "copilot",
		CheckoutSkipDefault: true,
		CheckoutConfigs:     []*CheckoutConfig{{Repository: "${{ needs.select.outputs.repo }}", Path: "target", GitHubApp: &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}}},
		SafeOutputs:         &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		Jobs:                map[string]any{"select": map[string]any{"runs-on": "ubuntu-latest"}},
	}
	job, err := c.buildDetectionJob(data)
	require.NoError(t, err)
	require.Contains(t, job.Needs, "select")
	steps := strings.Join(job.Steps, "")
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
