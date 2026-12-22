//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
		{"job dependency", "${{ env.TOKEN }}", "env:\n  TOKEN: ${{ github.job == 'agent' && secrets.AGENT_TOKEN || secrets.DETECT_TOKEN }}\n", false},
		{"env dependency", "${{ env.TOKEN }}", "env:\n  TOKEN: ${{ env.RUNTIME_TOKEN }}\n", false},
		{"dynamic", "${{ env[inputs.name] }}", "env:\n  TOKEN: fixture\n", false},
		{"step override", "${{ steps.mint.outputs.token }}", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Env:      WorkflowEnv{YAML: tc.env},
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubToken: tc.token}}},
			}
			_, err := NewCompiler().standaloneSteps().detectionCheckouts(data)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "checkout.detection-github-token or checkout.detection-github-app")
			}
		})
	}
}

func TestDetectionCheckoutRejectsJobDependentAuth(t *testing.T) {
	for _, reference := range []string{"github.job", "github['job']", "GITHUB.JOB"} {
		t.Run(reference, func(t *testing.T) {
			token := "${{ " + reference + " == 'agent' && secrets.AGENT_TOKEN || secrets.DETECT_TOKEN }}"
			data := &WorkflowData{
				Checkout:    checkout.Resolved{Entries: []*CheckoutConfig{{GitHubToken: token}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			}
			_, err := newJobBuilderCompiler().buildDetectionJob(data, activationResult{hasActivation: true})
			require.ErrorContains(t, err, "agent-only github.job context", "inherited auth must not silently select a different credential in detection")
			data.Checkout.Entries[0].DetectionGitHubToken = "${{ secrets.DETECTION_READ_TOKEN }}"
			_, err = newJobBuilderCompiler().buildDetectionJob(data, activationResult{hasActivation: true})
			require.NoError(t, err, "an independent detection credential must replace job-dependent agent auth")
		})
	}
}

func TestDetectionCheckoutAppScopePreservesRepositoryName(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to execute the generated scope-resolution step")
	}
	for _, tc := range []struct {
		name string
		wiki bool
		want string
	}{
		{"repository named docs.wiki", false, "docs.wiki"},
		{"wiki of repository docs", true, "docs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{
				Repository: "org/docs.wiki", Wiki: tc.wiki,
				DetectionGitHubApp: &GitHubAppConfig{AppID: "fixture", PrivateKey: "fixture"},
			}}}}
			steps := strings.Join(newJobBuilderCompiler().testReplaySteps(t, data), "")
			var script string
			for _, step := range detectionReviewSteps(t, steps) {
				if step["id"] == "checkout-app-token-0-owner" {
					require.Equal(t, "Derive GitHub App owner for checkout (0)", step["name"])
					script = step["run"].(string)
				}
			}
			require.NotEmpty(t, script, "detection must derive the App scope from the recorded checkout")
			outputFile := filepath.Join(t.TempDir(), "outputs")
			cmd := exec.CommandContext(t.Context(), bash, "-c", script)
			cmd.Env = append(os.Environ(), "GH_AW_TARGET_REPOSITORY=org/docs.wiki", "GITHUB_OUTPUT="+outputFile)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "scope-resolution step failed: %s", output)
			outputs, err := os.ReadFile(outputFile)
			require.NoError(t, err)
			require.Equal(t, "owner=org\nrepository="+tc.want+"\n", string(outputs), "App scope must identify the recorded repository, stripping .wiki only for wiki checkouts")
		})
	}
}

func TestDetectionCheckoutAuthBracketNeedsDependencies(t *testing.T) {
	for _, reference := range []string{"needs.select.outputs.use_app", "needs['select'].outputs.use_app", "needs['select']['outputs']['use_app']"} {
		t.Run(reference, func(t *testing.T) {
			data := &WorkflowData{
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{
					DetectionGitHubToken: "${{ " + reference + " == 'true' && secrets.APP_TOKEN || secrets.PAT }}",
				}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				Jobs:        map[string]any{"select": map[string]any{"runs-on": "ubuntu-latest"}},
			}
			job, err := newJobBuilderCompiler().buildDetectionJob(data, activationResult{hasActivation: true})
			require.NoError(t, err)
			require.Equal(t, []string{"agent", "activation", "select"}, job.Needs)
		})
	}
}

func TestDetectionCheckoutReplayNeeds(t *testing.T) {
	data := &WorkflowData{
		Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{
			Multi: true, Repository: "${{ needs.source.outputs.repos }}", Path: "targets",
			AllowedRepos: []string{"${{ needs.allow.outputs.pattern }}"},
			GitHubToken:  "${{ needs.original.outputs.token }}",
			DetectionGitHubApp: &GitHubAppConfig{
				AppID: "${{ needs.select.outputs.id }}", PrivateKey: "${{ secrets.KEY }}",
				Owner:        "${{ needs['select'].outputs.owner }}",
				Repositories: []string{"${{ needs.scope.outputs.repo || 'needs.example.outputs.repo' }}"},
			},
		}}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		Jobs:        map[string]any{},
	}
	for _, name := range []string{"source", "allow", "original", "select", "scope", "example"} {
		data.Jobs[name] = map[string]any{"runs-on": "ubuntu-latest"}
	}
	job, err := newJobBuilderCompiler().buildDetectionJob(data, activationResult{})
	require.NoError(t, err)
	require.Equal(t, []string{"agent", "allow", "scope", "select"}, job.Needs)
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
		entries, err := NewCompiler().standaloneSteps().detectionCheckouts(data)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		if firstApp {
			require.Same(t, app, entries[0].entry.GitHubApp)
			require.Empty(t, entries[0].entry.Token)
		} else {
			require.Equal(t, "${{ secrets.DETECTOR }}", entries[0].entry.Token)
			require.Nil(t, entries[0].entry.GitHubApp)
		}
	}
	data := &WorkflowData{Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{
		Repository: "${{ inputs.repos }}", Multi: true, Path: "targets", AllowedRepos: []string{"org/*"},
		GitHubToken: "${{ steps.agent.outputs.token }}", DetectionGitHubApp: app,
	}}}}
	steps := strings.Join(newJobBuilderCompiler().testReplaySteps(t, data), "")
	require.Contains(t, steps, "GH_AW_DYNAMIC_CHECKOUT_STATE:")
	require.Contains(t, steps, "GH_AW_DYNAMIC_PERSIST: \"false\"")
	require.Contains(t, steps, "secrets.DETECTOR_KEY")
	require.NotContains(t, steps, "steps.agent.outputs.token")
	require.Equal(t, "${{ steps.agent.outputs.token }}", data.Checkout.Entries[0].GitHubToken)
}
