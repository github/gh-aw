package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	yaml "github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestDetectionCheckoutAuthIsolation(t *testing.T) {
	for _, override := range []string{
		"detection-github-token: ${{ secrets.DETECTION_TOKEN }}",
		"detection-github-app:\n    client-id: ${{ vars.DETECTION_APP_ID }}\n    private-key: ${{ secrets.DETECTION_APP_KEY }}",
	} {
		t.Run(override, func(t *testing.T) {
			source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  issues: read
pre-steps:
  - id: mint
    run: echo 'token=fixture' >> "$GITHUB_OUTPUT"
checkout:
  repository: other/target
  current: true
  github-token: ${{ github.job == 'agent' && steps.mint.outputs.token || secrets.WRITE_TOKEN }}
  safe-outputs-github-app:
    client-id: ${{ vars.WRITE_APP_ID }}
    private-key: ${{ secrets.WRITE_APP_KEY }}
    repositories: [target]
  %s
safe-outputs:
  create-pull-request:
    target-repo: other/target
---
Make a change.
`
			jobs := lockJobs(t, compileWorkflowAndReadLock(t, fmt.Sprintf(source, override)))
			// Changing only detection credentials must preserve the other jobs.
			baseline := fmt.Sprintf(source, "detection-github-token: ${{ github.token }}")
			baselineJobs := lockJobs(t, compileWorkflowAndReadLock(t, baseline))
			// Authored credential changes intentionally change the admission hash.
			delete(stepEnv(t, jobs["activation"], "admission"), "GH_AW_ADMISSION_WORKFLOW_HASH")
			delete(stepEnv(t, baselineJobs["activation"], "admission"), "GH_AW_ADMISSION_WORKFLOW_HASH")
			for _, name := range []string{"activation", "agent", "safe_outputs"} {
				got, err := yaml.Marshal(jobs[name])
				require.NoError(t, err)
				want, err := yaml.Marshal(baselineJobs[name])
				require.NoError(t, err)
				require.Equal(t, string(want), string(got), name+" authentication must remain unchanged")
			}
			detection, err := yaml.Marshal(jobs["detection"])
			require.NoError(t, err)
			text := string(detection)
			require.NotContains(t, text, "steps.mint.outputs.token")
			require.NotContains(t, text, "secrets.WRITE_TOKEN")
			require.NotContains(t, text, "secrets.WRITE_APP_KEY")
			require.Contains(t, text, "persist-credentials: false")
			require.Contains(t, text, "detection_checkout_state.outputs.state")
			if strings.HasPrefix(override, "detection-github-app:") {
				require.Contains(t, text, "secrets.DETECTION_APP_KEY")
				require.Contains(t, text, "repositories: ${{ steps.checkout-app-token-0-owner.outputs.repository }}")
				require.Contains(t, text, "permission-contents: read")
				require.NotContains(t, text, "permission-issues:")
				require.Contains(t, text, "skip-token-revoke: false")
			} else {
				require.Contains(t, text, "secrets.DETECTION_TOKEN")
			}
			cleanup, execution := -1, -1
			for i, raw := range jobs["detection"]["steps"].([]any) {
				step := raw.(map[string]any)
				switch step["id"] {
				case "detection_checkout_credentials":
					cleanup = i
				case "detection_agentic_execution":
					execution = i
					require.Contains(t, step["if"], detectionCredentialsCondition)
				}
			}
			require.GreaterOrEqual(t, cleanup, 0)
			require.Greater(t, execution, cleanup)
		})
	}
}

func TestDetectionCheckoutWorkflowEnvironment(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
env:
  SELF_CAMPAIGN: "false"
github-app:
  client-id: ${{ env.SELF_CAMPAIGN != 'true' && vars.READ_APP_ID || '' }}
  private-key: ${{ env.SELF_CAMPAIGN != 'true' && secrets.READ_APP_KEY || '' }}
  ignore-if-missing: true
checkout:
  pull-request: false
safe-outputs:
  create-pull-request:
---
Make a change.
`)
	jobs := lockJobs(t, lock)
	detection, err := yaml.Marshal(jobs["detection"])
	require.NoError(t, err)
	require.Contains(t, string(detection), "env.SELF_CAMPAIGN")
	require.Contains(t, string(detection), "secrets.READ_APP_KEY")

	for _, tc := range []struct {
		name, token, env string
		valid            bool
	}{
		{"literal", "${{ env.MODE == 'pat' && secrets.READ_PAT || github.token }}", "env:\n  MODE: pat\n", true},
		{"brackets", "${{ env['MODE'] }}", "env:\n  MODE: ${{ vars.MODE }}\n", true},
		{"missing", "${{ env.RUNTIME_TOKEN }}", "", false},
		{"step dependency", "${{ env.TOKEN }}", "env:\n  TOKEN: ${{ steps.mint.outputs.token }}\n", false},
		{"env dependency", "${{ env.TOKEN }}", "env:\n  TOKEN: ${{ env.RUNTIME_TOKEN }}\n", false},
		{"dynamic", "${{ env[inputs.name] }}", "env:\n  TOKEN: fixture\n", false},
		{"step override", "${{ steps.mint.outputs.token }}", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Env:      WorkflowEnv{YAML: tc.env},
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubToken: tc.token}}},
			}
			_, err := NewCompiler().detectionCheckouts(data)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "checkout.detection-github-token or checkout.detection-github-app")
			}
		})
	}
}

func TestDetectionCheckoutAuthMergeAndRuntimeSelection(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.DETECTOR }}", PrivateKey: "${{ secrets.DETECTOR_KEY }}", Owner: "org", Repositories: []string{"one", "two"}}
	for _, firstApp := range []bool{false, true} {
		first := &CheckoutConfig{GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubToken: "${{ secrets.DETECTOR }}"}
		second := &CheckoutConfig{DetectionGitHubApp: app}
		if firstApp {
			first, second = second, first
		}
		data := &WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{first, second}}}
		entries, err := NewCompiler().detectionCheckouts(data)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		if firstApp {
			require.Same(t, app, entries[0].entry.githubApp)
			require.Empty(t, entries[0].entry.token)
		} else {
			require.Equal(t, "${{ secrets.DETECTOR }}", entries[0].entry.token)
			require.Nil(t, entries[0].entry.githubApp)
		}
	}
	data := &WorkflowData{Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{
		Repository: "${{ inputs.repos }}", Multi: true, Path: "targets", AllowedRepos: []string{"org/*"},
		GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubApp: app,
	}}}}
	steps := strings.Join(newJobBuilderCompiler().buildWorkspaceCheckoutForDetectionStep(data), "")
	require.Contains(t, steps, "GH_AW_DYNAMIC_CHECKOUT_STATE:")
	require.Contains(t, steps, "GH_AW_DYNAMIC_PERSIST: \"false\"")
	require.Contains(t, steps, "secrets.DETECTOR_KEY")
	require.NotContains(t, steps, "steps.agent.outputs.token")
	require.Equal(t, "${{ steps.agent.outputs.token }}", data.Checkout.Entries[0].GitHubToken)
}
