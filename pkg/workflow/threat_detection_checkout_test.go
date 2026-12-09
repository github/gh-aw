package workflow

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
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
	require.NotContains(t, job.Needs, "select", "repository selection is captured by agent; detection must not re-evaluate it")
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

func TestDetectionAuthoredCheckoutAndAgentExpressions(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{
		CheckoutDisabled: true,
		CustomSteps:      "steps:\n  - uses: actions/checkout@v6\n    with:\n      repository: ${{ steps.select.outputs.repo }}\n      path: ${{ steps.select.outputs.path }}\n      token: ${{ secrets.READ_TOKEN }}\n      fetch-depth: 7\n",
		SafeOutputs:      &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	checkouts, err := c.detectionCheckouts(data)
	require.NoError(t, err)
	require.Len(t, checkouts, 1)
	capture := c.buildCaptureDetectionCheckoutStateStep(data)
	require.Contains(t, capture, "steps.select.outputs.repo")
	require.Contains(t, capture, "steps.select.outputs.path")
	replay := strings.Join(c.buildWorkspaceCheckoutForDetectionStep(data), "")
	require.NotContains(t, replay, "steps.select")
	require.Contains(t, replay, ".checkout_0[0].repository")
	require.Contains(t, replay, ".checkout_0[0].path")
	require.Contains(t, replay, "fetch-depth: 7")
	require.Contains(t, replay, "secrets.READ_TOKEN")

	// Custom checkout actions suppress the implicit root even without checkout:false.
	data.CheckoutDisabled = false
	checkouts, err = c.detectionCheckouts(data)
	require.NoError(t, err)
	require.Len(t, checkouts, 1)
}

func TestDetectionRejectsAgentOnlyCheckoutCredentials(t *testing.T) {
	for _, token := range []string{"${{ steps.mint.outputs.token }}", "${{ steps['mint'].outputs.token }}", "${{ env.CHECKOUT_TOKEN }}"} {
		data := &WorkflowData{CheckoutConfigs: []*CheckoutConfig{{GitHubToken: token}}, SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}
		_, err := NewCompiler().buildDetectionJob(data)
		require.ErrorContains(t, err, "configure checkout.github-token with a secret or checkout.github-app")
	}
}

func TestDetectionWildcardCheckoutAppCompilesStrictly(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, "---\non: workflow_dispatch\nengine: copilot\nstrict: true\ncheckout:\n  github-app:\n    client-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    repositories: ['*']\nsafe-outputs:\n  create-pull-request:\n---\nMake a change.\n")
	require.Contains(t, lock, "detection_checkout_credentials")
}

func TestDetectionCheckoutCleanupLifecycle(t *testing.T) {
	var document struct {
		Steps []map[string]any `yaml:"steps"`
	}
	steps := strings.Join(NewCompiler().buildWorkspaceCheckoutForDetectionStep(&WorkflowData{}), "")
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+steps), &document))
	require.NotEmpty(t, document.Steps)
	cleanup := document.Steps[len(document.Steps)-1]
	require.Equal(t, "detection_checkout_credentials", cleanup["id"])
	require.Equal(t, "always()", cleanup["if"], "cleanup must be scheduled even after failure or cancellation")
	require.Nil(t, cleanup["continue-on-error"])

	for _, tc := range []struct {
		name, prepare, helper string
		blocked               bool
	}{
		{name: "success", prepare: "exit 0"},
		{name: "failure", prepare: "exit 7"},
		{name: "cancellation", prepare: "printf 'ready\\n'; exec sleep 30"},
		{name: "cleanup failure", prepare: "exit 7", helper: "exit 7", blocked: true},
		{name: "residual credentials", prepare: "exit 7", helper: "exit 0", blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			workspace := filepath.Join(dir, "workspace")
			actions := filepath.Join(dir, "gh-aw", "actions")
			bin := filepath.Join(dir, "bin")
			tempDiscovery := filepath.Join(dir, "discovery")
			for _, path := range []string{workspace, actions, bin, tempDiscovery} {
				require.NoError(t, os.MkdirAll(path, 0755))
			}
			for _, name := range []string{"clean_git_credentials_checkout.sh", "clean_git_credentials.sh", "verify_git_credentials.sh"} {
				content, err := os.ReadFile(filepath.Join("../../actions/setup/sh", name))
				require.NoError(t, err)
				if name == "clean_git_credentials.sh" && tc.helper != "" {
					content = []byte("#!/usr/bin/env bash\n" + tc.helper + "\n")
				}
				require.NoError(t, os.WriteFile(filepath.Join(actions, name), content, 0755))
			}
			find, err := exec.LookPath("find")
			require.NoError(t, err)
			// Redirect /tmp discovery to the test-owned directory.
			wrapper := "#!/usr/bin/env bash\nargs=()\nfor arg; do\n  if [[ \"$arg\" == /tmp ]]; then arg=\"$GH_AW_TEST_TMP\"; fi\n  args+=(\"$arg\")\ndone\nexec \"$GH_AW_TEST_FIND\" \"${args[@]}\"\n"
			require.NoError(t, os.WriteFile(filepath.Join(bin, "find"), []byte(wrapper), 0755))
			env := []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + dir, "RUNNER_TEMP=" + dir, "TMPDIR=" + dir,
				"GITHUB_WORKSPACE=" + workspace, "GH_AW_TEST_FIND=" + find, "GH_AW_TEST_TMP=" + tempDiscovery,
				"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0",
			}
			included := filepath.Join(dir, "git-credentials-abc123.config")
			var configs []string
			for _, config := range []string{
				filepath.Join(workspace, ".git/config"),
				filepath.Join(workspace, "side/.git/config"),
				filepath.Join(workspace, ".git/modules/sub/config"),
				filepath.Join(tempDiscovery, "checkout/.git/config"),
			} {
				require.NoError(t, os.MkdirAll(filepath.Dir(config), 0755))
				configs = append(configs, config)
			}
			preparation := `printf '[http]\nextraheader = Authorization: dummy-token\n' > "$1"
included="$1"
shift
for config; do
  printf '[core]\nrepositoryformatversion = 0\n[credential]\nhelper = store\n[http]\nextraheader = Authorization: dummy-token\n[remote "origin"]\nurl = https://dummy-token@github.com/example/repo\n[includeIf "gitdir:%s"]\npath = %s\n' "${config%/*}" "$included" > "$config"
done
` + tc.prepare
			prepare := exec.Command("bash", append([]string{"-c", preparation, "prepare", included}, configs...)...)
			prepare.Env = env
			if tc.name == "cancellation" {
				stdout, err := prepare.StdoutPipe()
				require.NoError(t, err)
				require.NoError(t, prepare.Start())
				t.Cleanup(func() { _ = prepare.Process.Kill() })
				ready, err := bufio.NewReader(stdout).ReadString('\n')
				require.NoError(t, err)
				require.Equal(t, "ready\n", ready)
				require.NoError(t, prepare.Process.Signal(syscall.SIGTERM))
				err = prepare.Wait()
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
				require.Equal(t, syscall.SIGTERM, exitErr.Sys().(syscall.WaitStatus).Signal())
			} else {
				err = prepare.Run()
				require.Equal(t, tc.name == "success", err == nil)
			}
			require.FileExists(t, included)
			for _, config := range configs {
				content, err := os.ReadFile(config)
				require.NoError(t, err)
				require.Contains(t, string(content), "dummy-token")
			}

			if tc.name == "residual credentials" {
				cleanWorkspace := exec.Command("bash", append([]string{"../../actions/setup/sh/clean_git_credentials.sh"}, configs[:3]...)...)
				cleanWorkspace.Env = env
				output, err := cleanWorkspace.CombinedOutput()
				require.NoError(t, err, "%s", output)
			}

			// Actions schedules a separate always() step, not a trap in the interrupted process.
			marker := filepath.Join(dir, "detector-started")
			cmd := exec.Command("bash", "-e", "-o", "pipefail", "-c", cleanup["run"].(string)+"\nprintf started >\"$RUNNER_TEMP/detector-started\"")
			cmd.Env = env
			output, err := cmd.CombinedOutput()
			require.NotContains(t, string(output), "dummy-token")
			if tc.blocked {
				require.Error(t, err, "%s", output)
				require.NoFileExists(t, marker)
				if tc.name == "residual credentials" {
					require.Contains(t, string(output), configs[3])
				}
				return
			}
			require.NoError(t, err, "%s", output)
			require.FileExists(t, marker)
			require.NoFileExists(t, included)
			for _, config := range configs {
				content, err := os.ReadFile(config)
				require.NoError(t, err)
				require.NotContains(t, string(content), "dummy-token")
				require.NotContains(t, string(content), "git-credentials-")
				require.Contains(t, string(content), "https://github.com/example/repo")
			}
			snapshots, err := filepath.Glob(filepath.Join(dir, "gh-aw-git-config.*"))
			require.NoError(t, err)
			require.Empty(t, snapshots)
			repeated := exec.Command("bash", "-e", "-o", "pipefail", "-c", cleanup["run"].(string))
			repeated.Env = env
			output, err = repeated.CombinedOutput()
			require.NoError(t, err, "cleanup must be idempotent: %s", output)
		})
	}
}
