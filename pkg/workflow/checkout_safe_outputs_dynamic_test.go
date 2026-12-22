//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestSharedPRCheckoutGuards(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	data := &WorkflowData{
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Repository: "${{ inputs.target }}", Path: "target", GitHubApp: app, Fetch: []string{"main"}, SparseCheckout: "src"},
			{Multi: true, Repository: "${{ inputs.repositories }}", Path: "repos", AllowedRepos: []string{"org/*"}, SafeOutputGitHubApp: app},
		}},
		SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}, PushToPullRequestBranch: &PushToPullRequestBranchConfig{}},
	}
	gate := RenderCondition(buildPRCheckoutCondition(data.SafeOutputs))
	for _, optional := range []bool{false, true} {
		app.IgnoreIfMissing = optional
		steps := NewCompiler().standaloneSteps().buildSharedPRCheckoutSteps(data)
		var rendered []struct {
			ID string `yaml:"id"`
			If string `yaml:"if"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(strings.Join(steps, "")), &rendered))
		var guarded []string
		for _, step := range rendered {
			if step.ID == "checkout-app-token-0" || step.ID == "checkout-safe-output-app-token-1" {
				guarded = append(guarded, step.ID)
				if optional {
					require.Contains(t, step.If, "("+gate+") && (")
					require.Contains(t, step.If, "vars.APP_ID")
					continue
				}
			}
			require.Equal(t, gate, step.If, step.ID)
		}
		require.ElementsMatch(t, []string{"checkout-app-token-0", "checkout-safe-output-app-token-1"}, guarded)
	}
}

func TestSafeOutputDynamicCheckoutTokenPriority(t *testing.T) {
	const globalAppToken = "${{ steps.safe-outputs-app-token.outputs.token }}"
	const defaultToken = "${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	const readToken = "${{ secrets.READ_TOKEN }}"
	const writeToken = "${{ steps.checkout-safe-output-app-token-0.outputs.token }}"
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	optionalApp := &GitHubAppConfig{AppID: app.AppID, PrivateKey: app.PrivateKey, IgnoreIfMissing: true}
	tests := []struct {
		name        string
		entry       CheckoutConfig
		globalApp   *GitHubAppConfig
		globalToken string
		createToken string
		pushToken   string
		staged      bool
		want        string
		agentWant   string
	}{
		{name: "global app", globalApp: app, want: globalAppToken, agentWant: defaultToken},
		{name: "global app overrides global PAT", globalApp: app, globalToken: "${{ secrets.GLOBAL_PAT }}", want: globalAppToken, agentWant: defaultToken},
		{name: "optional global app falls back to PAT", globalApp: optionalApp, globalToken: "${{ secrets.GLOBAL_PAT }}", want: "${{ steps.safe-outputs-app-token.outputs.token || secrets.GLOBAL_PAT || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: defaultToken},
		{name: "optional global app falls back to defaults", globalApp: optionalApp, want: "${{ steps.safe-outputs-app-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: defaultToken},
		{name: "create PAT overrides global app", globalApp: app, createToken: "${{ secrets.CREATE_PAT }}", pushToken: "${{ secrets.PUSH_PAT }}", want: "${{ secrets.CREATE_PAT }}", agentWant: defaultToken},
		{name: "push PAT overrides global app", globalApp: app, pushToken: "${{ secrets.PUSH_PAT }}", want: "${{ secrets.PUSH_PAT }}", agentWant: defaultToken},
		{name: "global PAT", globalToken: "${{ secrets.GLOBAL_PAT }}", want: "${{ secrets.GLOBAL_PAT }}", agentWant: defaultToken},
		{name: "default safe-output fallback", want: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: defaultToken},
		{name: "entry PAT overrides global app", entry: CheckoutConfig{GitHubToken: readToken}, globalApp: app, want: readToken, agentWant: readToken},
		{name: "entry read app overrides global app", entry: CheckoutConfig{GitHubApp: app}, globalApp: app, want: "${{ steps.checkout-app-token-0.outputs.token }}", agentWant: "${{ steps.checkout-app-token-0.outputs.token }}"},
		{name: "optional entry read app preserves default fallback", entry: CheckoutConfig{GitHubApp: optionalApp}, globalApp: app, want: "${{ steps.checkout-app-token-0.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: "${{ steps.checkout-app-token-0.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
		{name: "entry write app overrides read PAT", entry: CheckoutConfig{GitHubToken: readToken, SafeOutputGitHubApp: app}, globalApp: app, want: writeToken, agentWant: readToken},
		{name: "optional write app falls back to read PAT", entry: CheckoutConfig{GitHubToken: readToken, SafeOutputGitHubApp: optionalApp}, globalApp: app, want: "${{ steps.checkout-safe-output-app-token-0.outputs.token || secrets.READ_TOKEN }}", agentWant: readToken},
		{name: "optional write app falls back to read app", entry: CheckoutConfig{GitHubApp: app, SafeOutputGitHubApp: optionalApp}, globalApp: app, want: "${{ steps.checkout-safe-output-app-token-0.outputs.token || steps.checkout-app-token-0.outputs.token }}", agentWant: "${{ steps.checkout-app-token-0.outputs.token }}"},
		{name: "optional write app falls back to global app", entry: CheckoutConfig{SafeOutputGitHubApp: optionalApp}, globalApp: app, want: "${{ steps.checkout-safe-output-app-token-0.outputs.token || steps.safe-outputs-app-token.outputs.token }}", agentWant: defaultToken},
		{name: "optional write app falls back to safe-output defaults", entry: CheckoutConfig{SafeOutputGitHubApp: optionalApp}, want: "${{ steps.checkout-safe-output-app-token-0.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: defaultToken},
		{name: "current optional write app retains global fallback", entry: CheckoutConfig{SafeOutputGitHubApp: optionalApp, Current: true}, globalApp: app, want: "${{ steps.checkout-safe-output-app-token-0.outputs.token || steps.safe-outputs-app-token.outputs.token }}", agentWant: defaultToken},
		{name: "staged global app fallback", globalApp: app, staged: true, want: "${{ steps.safe-outputs-app-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", agentWant: defaultToken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := tt.entry
			entry.Multi = true
			entry.Repository = "${{ inputs.repositories }}"
			entry.Path = "one/two/three/four/five/six/targets"
			entry.AllowedRepos = []string{"org/*"}
			safeOutputs := &SafeOutputsConfig{
				GitHubApp: tt.globalApp, GitHubToken: tt.globalToken,
				CreatePullRequests:      &CreatePullRequestsConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubToken: tt.createToken}},
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubToken: tt.pushToken}},
			}
			if tt.staged {
				staged := TemplatableBool("true")
				safeOutputs.Staged = &staged
			}
			manager, _ := prepareSharedPRCheckout(&WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{&entry}}, SafeOutputs: safeOutputs})
			pin := func(action string) string { return action + "@test" }
			safeSteps := strings.Join(manager.GenerateAdditionalCheckoutSteps(pin), "")
			require.Equal(t, 3, strings.Count(safeSteps, "GH_AW_DYNAMIC_TOKEN: "+tt.want+"\n"), "prepare, checkout and finalize must use identical auth")
			require.Contains(t, safeSteps, `GH_AW_DYNAMIC_PERSIST: "true"`)
			require.Contains(t, safeSteps, "await finish({ cleanCredentials: false });")

			agentSteps := strings.Join(NewCheckoutManager([]*CheckoutConfig{&entry}).GenerateAdditionalCheckoutSteps(pin), "")
			require.Equal(t, 3, strings.Count(agentSteps, "GH_AW_DYNAMIC_TOKEN: "+tt.agentWant+"\n"))
			require.Contains(t, agentSteps, `GH_AW_DYNAMIC_PERSIST: "false"`)
			require.Contains(t, agentSteps, "await finish({ cleanCredentials: true });")
			require.NotContains(t, agentSteps, "steps.safe-outputs-app-token")
			require.NotContains(t, agentSteps, "steps.checkout-safe-output-app-token")
		})
	}
}

func TestSafeOutputDynamicCheckoutKeepsHostingAndStaticAuth(t *testing.T) {
	configs := []*CheckoutConfig{
		{GitHubToken: "${{ secrets.HOST_TOKEN }}"},
		{Repository: "org/static", Path: "static"},
		{Repository: "${{ inputs.repositories }}", Path: "targets", Multi: true, AllowedRepos: []string{"org/*"}},
	}
	data := &WorkflowData{
		Checkout: checkout.Resolved{Entries: configs},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"},
			CreatePullRequests: &CreatePullRequestsConfig{},
		},
	}
	steps := strings.Join(newJobBuilderCompiler().buildSharedPRCheckoutSteps(data), "")
	require.Contains(t, steps, "token: ${{ secrets.HOST_TOKEN }}")
	require.Equal(t, 2, strings.Count(steps, "token: ${{ secrets.HOST_TOKEN }}"), "hosting and static checkouts keep existing token priority")
	require.Equal(t, 3, strings.Count(steps, "GH_AW_DYNAMIC_TOKEN: ${{ steps.safe-outputs-app-token.outputs.token }}"))
}

func TestSafeOutputDynamicCheckoutDoesNotInheritAnotherEntryApp(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	data := &WorkflowData{
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Repository: "org/current", Path: "current", Current: true, SafeOutputGitHubApp: app},
			{Repository: "${{ inputs.repositories }}", Path: "targets", Multi: true, AllowedRepos: []string{"org/*"}},
		}},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          app,
			CreatePullRequests: &CreatePullRequestsConfig{},
		},
	}
	manager, prToken := prepareSharedPRCheckout(data)
	require.Equal(t, "${{ steps.checkout-safe-output-app-token-0.outputs.token }}", prToken, "static credentials still select the current checkout app")
	pin := func(action string) string { return action + "@test" }
	steps := strings.Join(manager.GenerateAdditionalCheckoutSteps(pin), "")
	require.Equal(t, 3, strings.Count(steps, "GH_AW_DYNAMIC_TOKEN: ${{ steps.safe-outputs-app-token.outputs.token }}"))
	require.NotContains(t, steps, "GH_AW_DYNAMIC_TOKEN: ${{ steps.checkout-safe-output-app-token-0.outputs.token }}", "entry-scoped write credentials must not leak to other runtime repositories")
}

func TestRuntimeCheckoutManifestCredentialMetadata(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}", IgnoreIfMissing: true}
	manager := NewCheckoutManager([]*CheckoutConfig{
		{Repository: "${{ inputs.repo }}", Path: "single", GitHubToken: "${{ secrets.CHECKOUT_TOKEN }}", LFS: true},
		{Repository: "${{ inputs.repos }}", Path: "multiple", Multi: true, AllowedRepos: []string{"org/target"}, SafeOutputGitHubApp: app},
	})
	manager.keepCredentialsForPush = true
	manager.unsignedPushRepositories = map[int]string{1: "org/target"}
	step := strings.Join(manager.GenerateCheckoutManifestStep(func(action string) string { return action + "@test" }), "")
	require.Contains(t, step, "GH_AW_CHECKOUT_LFS_0: \"true\"")
	require.Contains(t, step, "GH_AW_CHECKOUT_EXPLICIT_0: ${{ (secrets.CHECKOUT_TOKEN) != '' }}")
	require.Contains(t, step, "GH_AW_DYNAMIC_PUSH_REPO_1: \"org/target\"")
	require.Contains(t, step, "GH_AW_DYNAMIC_PUSH_MINTED_1: ${{ steps.checkout-safe-output-app-token-1.outputs.token != '' }}")
	require.NotContains(t, step, "GH_AW_DYNAMIC_EXPLICIT_1:")

	single := NewCheckoutManager([]*CheckoutConfig{{Repository: "${{ inputs.repo }}", Path: "single", SafeOutputGitHubApp: app}})
	single.keepCredentialsForPush = true
	step = strings.Join(single.GenerateCheckoutManifestStep(func(action string) string { return action + "@test" }), "")
	require.NotContains(t, step, "GH_AW_CHECKOUT_EXPLICIT_0:")
}

func TestExplicitCheckoutCredentialCondition(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}", IgnoreIfMissing: true}
	for _, tc := range []struct {
		name    string
		config  CheckoutConfig
		dynamic bool
		want    string
	}{
		{"ordinary app", CheckoutConfig{GitHubApp: app, SafeOutputGitHubApp: app}, true, ""},
		{"explicit token", CheckoutConfig{GitHubToken: "${{ secrets.CHECKOUT_TOKEN }}"}, true, "${{ (secrets.CHECKOUT_TOKEN) != '' }}"},
		{"literal token", CheckoutConfig{GitHubToken: "fixture"}, true, `"true"`},
		{"fallback token", CheckoutConfig{GitHubToken: "${{ secrets.CHECKOUT_TOKEN }}", GitHubApp: app, SafeOutputGitHubApp: app}, true, "${{ steps.checkout-safe-output-app-token-0.outputs.token == '' && steps.checkout-app-token-0.outputs.token == '' && (secrets.CHECKOUT_TOKEN) != '' }}"},
		{"single checkout ignores safe output app", CheckoutConfig{GitHubToken: "fixture", SafeOutputGitHubApp: app}, false, `"true"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := NewCheckoutManager([]*CheckoutConfig{&tc.config})
			require.Equal(t, tc.want, explicitCheckoutCredentialCondition(manager.merged.Ordered[0], 0, tc.dynamic))
		})
	}
}

func TestCompiledRuntimeCheckoutCredentialFixtures(t *testing.T) {
	data, err := os.ReadFile("../../actions/setup/js/testdata/runtime_checkout_compiled_env.json")
	require.NoError(t, err)
	var fixtures map[string]map[string]string
	require.NoError(t, json.Unmarshal(data, &fixtures))
	for _, operation := range []string{"create-pull-request", "push-to-pull-request-branch"} {
		for _, tc := range []struct{ name, allowlist, optional string }{
			{"dynamic wildcard", `"test-owner/*"`, ""},
			{"dynamic singleton optional mint", `"test-owner/test-repo"`, "      ignore-if-missing: true\n"},
		} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				source := fmt.Sprintf(`---
on:
  workflow_dispatch:
    inputs:
      repositories:
        type: string
engine: copilot
network: defaults
permissions:
  contents: read
checkout:
  - ref: main
  - repository: ${{ inputs.repositories }}
    multi: true
    path: repos
    allowed-repos: [%s]
    github-app:
      client-id: ${{ vars.READ_ID }}
      private-key: ${{ secrets.READ_KEY }}
      owner: test-owner
      repositories: [test-repo]
    safe-outputs-github-app:
      client-id: ${{ vars.CHECKOUT_ID }}
      private-key: ${{ secrets.CHECKOUT_KEY }}
      owner: test-owner
      repositories: [test-repo]
%ssafe-outputs:
  github-app:
    client-id: ${{ vars.PR_ID }}
    private-key: ${{ secrets.PR_KEY }}
  %s:
    target-repo: test-owner/test-repo
    signed-commits: false
---
Test credentials.
`, tc.allowlist, tc.optional, operation)
				workflowPath := filepath.Join(t.TempDir(), "checkout.md")
				require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o644))
				require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
				lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)
				var workflow struct {
					Jobs map[string]struct {
						Steps []struct {
							Name string            `yaml:"name"`
							ID   string            `yaml:"id"`
							Env  map[string]string `yaml:"env"`
							With map[string]string `yaml:"with"`
						} `yaml:"steps"`
					} `yaml:"jobs"`
				}
				require.NoError(t, yaml.Unmarshal(lock, &workflow))
				actual := make(map[string]string)
				permissions := make(map[string]string)
				for _, step := range workflow.Jobs["safe_outputs"].Steps {
					if step.ID == "checkout-app-token-1" || step.ID == "checkout-safe-output-app-token-1" {
						permissions[step.ID] = step.With["permission-contents"]
					}
					if step.Name == "Build checkout manifest for safe-outputs handlers" {
						for key, value := range step.Env {
							if strings.HasPrefix(key, "GH_AW_DYNAMIC_") {
								actual[key] = value
							}
						}
					}
					if step.Name == "Finalize runtime checkouts (1)" {
						actual["GH_AW_DYNAMIC_TOKEN"] = step.Env["GH_AW_DYNAMIC_TOKEN"]
					}
				}
				require.Equal(t, fixtures[tc.name], actual)
				require.Equal(t, "read", permissions["checkout-app-token-1"])
				if tc.name == "dynamic wildcard" {
					require.Equal(t, "read", permissions["checkout-safe-output-app-token-1"])
				} else {
					require.Equal(t, "write", permissions["checkout-safe-output-app-token-1"])
				}
			})
		}
	}
}

func TestCompileSafeOutputDynamicCheckoutManifestAndAuth(t *testing.T) {
	for _, operation := range []string{"create-pull-request", "push-to-pull-request-branch"} {
		for _, staged := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/staged=%t", operation, staged), func(t *testing.T) {
				dir := t.TempDir()
				workflowPath := filepath.Join(dir, "checkout.md")
				content := fmt.Sprintf(`---
on:
  workflow_dispatch:
    inputs:
      repositories:
        type: string
        required: true
engine: copilot
checkout:
  - multi: true
    repository: ${{ inputs.repositories }}
    path: one/two/three/four/five/six/targets
    allowed-repos: ["org/*"]
safe-outputs:
  staged: %t
  github-app:
    client-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_KEY }}
  %s:
---
Do nothing.
`, staged, operation)
				require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o644))
				require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
				lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)
				var workflow struct {
					Jobs map[string]struct {
						Steps []struct {
							Name string            `yaml:"name"`
							ID   string            `yaml:"id"`
							If   string            `yaml:"if"`
							Env  map[string]string `yaml:"env"`
						} `yaml:"steps"`
					} `yaml:"jobs"`
				}

				require.NoError(t, yaml.Unmarshal(lock, &workflow))
				for _, jobName := range []string{"agent", "safe_outputs"} {
					job, ok := workflow.Jobs[jobName]
					require.True(t, ok, "missing job %s", jobName)
					finalize, manifest, handler, appToken := -1, -1, -1, -1
					var checkoutCondition string
					for i, step := range job.Steps {
						switch step.Name {
						case "Finalize runtime checkouts (0)":
							finalize = i
							checkoutCondition = step.If
							require.Equal(t, "one/two/three/four/five/six/targets", step.Env["GH_AW_DYNAMIC_PREFIX"])
							if jobName == "safe_outputs" {
								require.Equal(t, "${{ steps.safe-outputs-app-token.outputs.token }}", step.Env["GH_AW_DYNAMIC_TOKEN"])
								require.Equal(t, "true", step.Env["GH_AW_DYNAMIC_PERSIST"])
							} else {
								require.Equal(t, "false", step.Env["GH_AW_DYNAMIC_PERSIST"])
								require.NotContains(t, step.Env["GH_AW_DYNAMIC_TOKEN"], "safe-outputs-app-token")
							}
						case "Build checkout manifest for safe-outputs handlers":
							manifest = i
							require.Equal(t, "0", step.Env["GH_AW_DYNAMIC_CHECKOUT_INDEXES"])
							require.Equal(t, checkoutCondition, step.If, "manifest must use the checkout gate")
						case "Process Safe Outputs":
							handler = i
						}
						if step.ID == "safe-outputs-app-token" {
							appToken = i
						}
					}
					if jobName == "safe_outputs" && staged {
						require.Equal(t, -1, finalize)
						require.Equal(t, -1, manifest)
						require.Equal(t, -1, appToken)
						continue
					}
					require.GreaterOrEqual(t, finalize, 0)
					require.Greater(t, manifest, finalize, "manifest must consume finalized runtime checkout records")
					if jobName == "safe_outputs" {
						require.GreaterOrEqual(t, appToken, 0)
						require.Less(t, appToken, finalize, "same-job global app token must be minted before runtime checkout")
						require.Greater(t, handler, manifest, "handler must see the manifest before repository lookup")
						require.NotEmpty(t, checkoutCondition)
					}
				}
			})
		}
	}
}

func TestCompileUnsignedCheckoutAppPush(t *testing.T) {
	const readApp = `      client-id: ${{ vars.READ_APP_ID }}
      private-key: ${{ secrets.READ_APP_KEY }}
      owner: org
      repositories: ["target"]
`
	const checkoutApp = `      client-id: ${{ vars.CHECKOUT_APP_ID }}
      private-key: ${{ secrets.CHECKOUT_APP_KEY }}
      owner: org
      repositories: ["target", "unrelated"]
      permissions:
        members: read
`
	for _, handler := range []string{"create-pull-request", "push-to-pull-request-branch"} {
		for _, tc := range []struct {
			name, checkout, options, permissions string
		}{
			{"named", "repository: org/target", "    signed-commits: false\n", "write"},
			{"workflow opt-in", "repository: org/target", "    signed-commits: false\n    allow-workflows: true\n", "write"},
			{"wildcard", "repository: org/target", "    signed-commits: false\n    allowed-repos: [org/target]\n", "write"},
			{"authorized pattern", "repository: org/target", "    signed-commits: false\n    allowed-repos: [org/tar*]\n", "write"},
			{"dynamic singleton", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target]", "    signed-commits: false\n", "write"},
			{"dynamic singleton pattern", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target]", "    signed-commits: false\n    allowed-repos: [org/tar*]\n", "write"},
			{"dynamic multiple", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target, org/unrelated]", "    signed-commits: false\n", "read"},
			{"dynamic head repository expression", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target, org/unrelated]", "    signed-commits: false\n    head-repo: ${{ inputs.repositories }}\n", "read"},
			{"dynamic head token expression", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target, org/unrelated]", "    signed-commits: false\n    head-github-token: ${{ secrets.HEAD_TOKEN }}\n", "read"},
			{"dynamic multiple without checkout write app", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/target, org/unrelated]", "    signed-commits: false\n", "read"},
			{"dynamic variable", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [\"${{ vars.CHECKOUT_REPOS }}\"]", "    signed-commits: false\n", "read"},
			{"single expression", "repository: ${{ inputs.repositories }}", "    signed-commits: false\n", "read"},
			{"disjoint expression", "repository: other/${{ inputs.repositories }}", "    signed-commits: false\n", "read"},
			{"dynamic wildcard", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/*]", "    signed-commits: false\n", "read"},
			{"dynamic unrelated", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [other/*]", "    signed-commits: false\n", "read"},
			{"overwritten path", "repository: org/target", "    signed-commits: false\n", "read"},
			{"later ancestor", "repository: org/target", "    signed-commits: false\n", "read"},
			{"later descendant", "repository: org/target", "    signed-commits: false\n", "write"},
			{"later sibling prefix", "repository: org/target", "    signed-commits: false\n", "write"},
			{"later dynamic ancestor", "repository: org/target", "    signed-commits: false\n", "read"},
			{"later expression path", "repository: org/target", "    signed-commits: false\n", "read"},
			{"submodules", "repository: org/target\n    submodules: recursive", "    signed-commits: false\n", "read"},
			{"lfs", "repository: org/target\n    lfs: true", "    signed-commits: false\n", "read"},
			{"signed", "repository: org/target", "    signed-commits: true\n", "read"},
			{"explicit token", "repository: org/target", "    signed-commits: false\n    github-token: ${{ secrets.PUSH_TOKEN }}\n", "read"},
			{"fork", "repository: org/target", "    signed-commits: false\n    head-repo: org/fork\n    head-github-token: ${{ secrets.FORK_TOKEN }}\n    allowed-repos: [org/fork]\n", "read"},
			{"staged", "repository: org/target", "    signed-commits: false\n    staged: true\n", "read"},
		} {
			t.Run(handler+"/"+tc.name, func(t *testing.T) {
				target := "org/target"
				if tc.name == "wildcard" || strings.Contains(tc.name, "pattern") {
					target = `"*"`
				}
				source := fmt.Sprintf(`---
strict: true
on:
  workflow_dispatch:
    inputs:
      repositories:
        type: string
engine: copilot
network: defaults
permissions:
  contents: read
  issues: read
checkout:
  - ref: main
  - %s
    path: target
    github-app:
%s    safe-outputs-github-app:
%s  - repository: org/unrelated
    path: unrelated
    safe-outputs-github-app:
%ssafe-outputs:
  threat-detection: true
  github-app:
    client-id: ${{ vars.WRITE_APP_ID }}
    private-key: ${{ secrets.WRITE_APP_KEY }}
    owner: org
    repositories: [target]
  %s:
    target-repo: %s
%s---
Test checkout credentials.
`, tc.checkout, readApp, checkoutApp, checkoutApp, handler, target, tc.options)
				noCheckoutApp := tc.name == "dynamic multiple without checkout write app"
				if noCheckoutApp {
					source = strings.Replace(source, "    safe-outputs-github-app:\n"+checkoutApp, "", 1)
				}
				if tc.name == "overwritten path" {
					source = strings.Replace(source, "path: unrelated", "path: ./target", 1)
				}
				if tc.name == "later expression path" {
					source = strings.Replace(source, "path: unrelated", "path: ${{ inputs.repositories }}", 1)
				}
				switch tc.name {
				case "later ancestor":
					source = strings.Replace(source, "path: target", "path: parent/target", 1)
					source = strings.Replace(source, "path: unrelated", "path: parent", 1)
				case "later descendant":
					source = strings.Replace(source, "path: unrelated", "path: target/child", 1)
				case "later sibling prefix":
					source = strings.Replace(source, "path: unrelated", "path: target-other", 1)
				case "later dynamic ancestor":
					source = strings.Replace(source, "path: target", "path: parent/target", 1)
					source = strings.Replace(source, "repository: org/unrelated\n    path: unrelated", "repository: ${{ inputs.repositories }}\n    multi: true\n    allowed-repos: [org/*]\n    path: parent", 1)
				}
				workflowPath := filepath.Join(t.TempDir(), "checkout.md")
				require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o644))
				var diagnostics strings.Builder
				require.NoError(t, NewCompiler(WithDiagnosticSink(&diagnostics)).CompileWorkflow(workflowPath))
				if tc.name == "overwritten path" || tc.name == "later expression path" || tc.name == "later ancestor" || tc.name == "later dynamic ancestor" {
					require.Contains(t, diagnostics.String(), "No contents: write grant was added for unresolved or overwritten checkouts")
				} else {
					require.NotContains(t, diagnostics.String(), "No contents: write grant was added for unresolved or overwritten checkouts")
				}
				if tc.name == "submodules" || tc.name == "lfs" {
					require.Contains(t, diagnostics.String(), "shares its credential with submodules or LFS")
				} else {
					require.NotContains(t, diagnostics.String(), "shares its credential with submodules or LFS")
				}
				lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)
				type step struct {
					Name string
					ID   string
					If   string
					Run  string
					With map[string]string
					Env  map[string]string
				}
				var workflow struct {
					Jobs map[string]struct{ Steps []step }
				}
				require.NoError(t, yaml.Unmarshal(lock, &workflow))
				find := func(job, nameOrID string) step {
					t.Helper()
					for _, s := range workflow.Jobs[job].Steps {
						if s.ID == nameOrID || s.Name == nameOrID {
							return s
						}
					}
					t.Fatalf("step %q missing from job %q", nameOrID, job)
					return step{}
				}
				for _, job := range []string{"agent", "detection", "safe_outputs"} {
					if tc.name == "staged" && job == "safe_outputs" {
						for _, s := range workflow.Jobs[job].Steps {
							require.NotEqual(t, "checkout-safe-output-app-token-1", s.ID)
						}
						return
					}
					require.Equal(t, "read", find(job, "checkout-app-token-1").With["permission-contents"])
				}

				var mint step
				if !noCheckoutApp {
					mint = find("safe_outputs", "checkout-safe-output-app-token-1")
					require.Equal(t, tc.permissions, mint.With["permission-contents"])
				}
				grant := mint.With
				require.Equal(t, "read", find("safe_outputs", "checkout-safe-output-app-token-2").With["permission-contents"])
				process := find("safe_outputs", "process_safe_outputs")
				require.Contains(t, process.With["github-token"], "steps.safe-outputs-app-token.outputs.token")
				if strings.Contains(tc.checkout, "${{") || tc.name == "later dynamic ancestor" {
					require.Equal(t, process.With["github-token"], process.Env["GH_AW_PR_API_TOKEN"])
				} else {
					require.NotContains(t, process.Env, "GH_AW_PR_API_TOKEN")
				}
				if tc.name == "single expression" || tc.name == "disjoint expression" {
					require.Equal(t, "true", find("safe_outputs", "Build checkout manifest for safe-outputs handlers").Env["GH_AW_CHECKOUT_RUNTIME_0"])
					require.Empty(t, find("agent", "Build checkout manifest for safe-outputs handlers").Env["GH_AW_CHECKOUT_RUNTIME_0"])
				}
				if strings.Contains(tc.checkout, "multi: true") {
					manifest := find("safe_outputs", "Build checkout manifest for safe-outputs handlers")
					require.NotContains(t, manifest.Env, "GH_AW_DYNAMIC_EXPLICIT_1", "App mints do not establish an explicit checkout token")
					if tc.permissions == "write" {
						require.Equal(t, "org/target", manifest.Env["GH_AW_DYNAMIC_PUSH_REPO_1"])
						require.Equal(t, "${{ steps.checkout-safe-output-app-token-1.outputs.token != '' }}", manifest.Env["GH_AW_DYNAMIC_PUSH_MINTED_1"])
					} else {
						require.Empty(t, manifest.Env["GH_AW_DYNAMIC_PUSH_REPO_1"])
					}
					require.Empty(t, find("agent", "Build checkout manifest for safe-outputs handlers").Env["GH_AW_DYNAMIC_PUSH_REPO_1"])
				}
				if tc.name == "explicit token" {
					require.Equal(t, "${{ secrets.PUSH_TOKEN }}", process.Env["GITHUB_TOKEN"])
				} else {
					require.Equal(t, "write", find("safe_outputs", "safe-outputs-app-token").With["permission-contents"])
				}
				const scoped = "${{ steps.checkout-safe-output-app-token-1.outputs.token }}"
				if tc.permissions == "write" {
					require.Equal(t, "target", grant["repositories"])
					require.NotContains(t, grant, "permission-issues")
					require.NotContains(t, grant, "permission-members")
					if tc.name == "workflow opt-in" {
						require.Equal(t, "write", grant["permission-workflows"])
					} else {
						require.NotContains(t, grant, "permission-workflows")
					}
					require.NotContains(t, process.Env["GITHUB_TOKEN"], "checkout-safe-output-app-token-1")
					require.Equal(t, "${{ steps.safe-outputs-app-token.outputs.token }}", process.Env["GITHUB_TOKEN"])
					require.Contains(t, mint.If, strings.ReplaceAll(handler, "-", "_"))
					cleanup := find("safe_outputs", "Clean unsigned push checkout credentials")
					require.Equal(t, "always()", cleanup.If)
					require.Contains(t, cleanup.Run, `clean_git_credentials.sh" "$config"`)
					require.Greater(t, strings.Index(string(lock), cleanup.Name), strings.Index(string(lock), "name: Process Safe Outputs"))
				}
				if strings.Contains(tc.checkout, "multi: true") {
					runtime := find("safe_outputs", "Checkout runtime repositories (1)")
					expectedToken := scoped
					if noCheckoutApp {
						expectedToken = "${{ steps.checkout-app-token-1.outputs.token }}"
					}
					require.Equal(t, expectedToken, runtime.Env["GH_AW_DYNAMIC_TOKEN"])
					require.Equal(t, "true", runtime.Env["GH_AW_DYNAMIC_PERSIST"])
					require.Empty(t, runtime.Env["GH_AW_DYNAMIC_VERIFY_REMOTE"])
					finish := find("safe_outputs", "Finalize runtime checkouts (1)")
					if tc.permissions == "write" {
						require.Equal(t, "true", finish.Env["GH_AW_DYNAMIC_VERIFY_REMOTE"])
					} else {
						require.Empty(t, finish.Env["GH_AW_DYNAMIC_VERIFY_REMOTE"])
					}
					for _, job := range []string{"agent", "detection"} {
						require.Empty(t, find(job, "Finalize runtime checkouts (1)").Env["GH_AW_DYNAMIC_VERIFY_REMOTE"])
					}
				} else if tc.permissions == "write" {
					checkoutStep := find("safe_outputs", "Checkout org/target into target")
					require.Equal(t, scoped, checkoutStep.With["token"])
					require.Equal(t, "true", checkoutStep.With["persist-credentials"])
					configure := find("safe_outputs", "Configure Git credentials")
					require.Equal(t, "target", configure.Env["GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS"])
					require.NotContains(t, configure.Env["GIT_TOKEN"], scoped)
				}
			})
		}
	}
}

func TestCompileUnsignedCheckoutSelectionAndFallback(t *testing.T) {
	for _, target := range []string{"org/target", `"*"`} {
		for _, global := range []string{
			"  github-token: ${{ secrets.GLOBAL_TOKEN }}\n",
			"  github-app:\n    client-id: ${{ vars.GLOBAL_APP_ID }}\n    private-key: ${{ secrets.GLOBAL_APP_KEY }}\n",
		} {
			t.Run(target+"/"+global, func(t *testing.T) {
				lock := compileWorkflowAndReadLock(t, fmt.Sprintf(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
checkout:
  - ref: main
  - repository: org/target
    path: selected
    safe-outputs-github-app:
      client-id: ${{ vars.CHECKOUT_APP_ID }}
      private-key: ${{ secrets.CHECKOUT_APP_KEY }}
      ignore-if-missing: true
  - repository: org/target
    path: duplicate
    safe-outputs-github-app:
      client-id: ${{ vars.CHECKOUT_APP_ID }}
      private-key: ${{ secrets.CHECKOUT_APP_KEY }}
  - repository: org/unrelated
    path: unrelated
    safe-outputs-github-app:
      client-id: ${{ vars.CHECKOUT_APP_ID }}
      private-key: ${{ secrets.CHECKOUT_APP_KEY }}
safe-outputs:
%s  create-pull-request:
    target-repo: %s
    allowed-repos: [org/tar*, org/runtime]
    signed-commits: false
  push-to-pull-request-branch:
    target-repo: org/runtime
    signed-commits: true
---
Test scoped credentials.
`, global, target))
				jobs := lockJobs(t, lock)
				env := stepEnv(t, jobs["safe_outputs"], "process_safe_outputs")
				require.NotContains(t, env["GITHUB_TOKEN"], "checkout-safe-output-app-token")
				if strings.Contains(global, "github-token") {
					require.Equal(t, "${{ secrets.GLOBAL_TOKEN }}", env["GITHUB_TOKEN"])
				} else {
					require.Equal(t, "${{ steps.safe-outputs-app-token.outputs.token }}", env["GITHUB_TOKEN"])
				}
				var config map[string]struct {
					Mapping       map[string]string `json:"scoped_checkout_mapping"`
					LegacyMapping map[string]string `json:"checkout_mapping"`
				}
				require.NoError(t, json.Unmarshal([]byte(env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"].(string)), &config))
				require.Equal(t, "selected", config["create_pull_request"].Mapping["org/target"])
				require.NotContains(t, config["push_to_pull_request_branch"].Mapping, "org/runtime")
				if target == `"*"` {
					require.Equal(t, "duplicate", config["create_pull_request"].LegacyMapping["org/target"])
				} else {
					require.Empty(t, config["create_pull_request"].LegacyMapping)
				}
				var seenCleanup, seenHandler bool
				var configureStep, cleanupStep map[string]any
				for _, value := range jobs["safe_outputs"]["steps"].([]any) {
					s := value.(map[string]any)
					switch s["id"] {
					case "checkout-safe-output-app-token-1":
						with := s["with"].(map[string]any)
						require.Equal(t, "write", with["permission-contents"])
						require.Equal(t, "target", with["repositories"])
						require.Equal(t, false, with["skip-token-revoke"])
						condition := s["if"].(string)
						require.True(t, strings.HasPrefix(condition, "${{ ("))
						require.True(t, strings.HasSuffix(condition, ") }}"))
						require.Equal(t, 1, strings.Count(condition, "${{"))
						require.Equal(t, 1, strings.Count(condition, "}}"))
						require.Contains(t, condition, "create_pull_request")
						require.Contains(t, condition, "push_to_pull_request_branch")
						require.Contains(t, condition, ") && (")
						require.Contains(t, condition, "env.GH_AW_IGNORE_IF_MISSING_PRIVATE_KEY != ''")
						require.Less(t, strings.Index(condition, "push_to_pull_request_branch"), strings.Index(condition, ") && ("))
						verifyOptionalAppMintCondition(t, condition)
					case "checkout-safe-output-app-token-2", "checkout-safe-output-app-token-3":
						require.Equal(t, "read", s["with"].(map[string]any)["permission-contents"])
					case "process_safe_outputs":
						seenHandler = true
					}
					switch s["name"] {
					case "Configure Git credentials":
						configureStep = s
						require.Equal(t, "selected", s["env"].(map[string]any)["GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS"])
						require.Contains(t, s["run"], `cd -- "selected"`)
						require.Contains(t, s["run"], `cd -- "duplicate"`)
					case "Clean unsigned push checkout credentials":
						cleanupStep = s
						require.True(t, seenHandler)
						require.Equal(t, "always()", s["if"])
						require.Equal(t, "selected", s["env"].(map[string]any)["GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS"])
						seenCleanup = true
					}
				}
				require.True(t, seenCleanup)
				verifyUnsignedCheckoutCredentialLifecycle(t, configureStep, cleanupStep)
			})
		}
	}
}

func verifyOptionalAppMintCondition(t *testing.T, condition string) {
	t.Helper()
	inner, ok := extractWrappedGitHubExpression(condition)
	require.True(t, ok)
	for _, create := range []bool{false, true} {
		for _, push := range []bool{false, true} {
			for _, idPresent := range []bool{false, true} {
				for _, keyPresent := range []bool{false, true} {
					replacer := strings.NewReplacer(
						"!cancelled()", "true",
						"needs.agent.result != 'skipped'", "true",
						"contains(needs.agent.outputs.output_types, 'create_pull_request')", strconv.FormatBool(create),
						"contains(needs.agent.outputs.output_types, 'push_to_pull_request_branch')", strconv.FormatBool(push),
						"vars.CHECKOUT_APP_ID != ''", strconv.FormatBool(idPresent),
						"env.GH_AW_IGNORE_IF_MISSING_PRIVATE_KEY != ''", strconv.FormatBool(keyPresent),
					)
					expr, err := parser.ParseExpr(replacer.Replace(inner))
					require.NoError(t, err, "condition: %s", inner)
					var evaluate func(ast.Expr) bool
					evaluate = func(node ast.Expr) bool {
						switch n := node.(type) {
						case *ast.ParenExpr:
							return evaluate(n.X)
						case *ast.Ident:
							require.Contains(t, []string{"true", "false"}, n.Name)
							return n.Name == "true"
						case *ast.BinaryExpr:
							left, right := evaluate(n.X), evaluate(n.Y)
							switch n.Op {
							case token.LAND:
								return left && right
							case token.LOR:
								return left || right
							}
						}
						t.Fatalf("unexpected expression node %T: %s", node, inner)
						return false
					}
					require.Equal(t, (create || push) && idPresent && keyPresent, evaluate(expr),
						"create=%t push=%t id=%t key=%t", create, push, idPresent, keyPresent)
				}
			}
		}
	}
}

func TestCompileUnsignedCheckoutDefaultAuthoredLast(t *testing.T) {
	source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
checkout:
  - repository: org/target
    path: target
    safe-outputs-github-app:
      client-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_KEY }}
  - ref: main
safe-outputs:
  create-pull-request:
    target-repo: org/target
    signed-commits: false
---
Test checkout order.
`
	workflowPath := filepath.Join(t.TempDir(), "checkout.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o644))
	var diagnostics strings.Builder
	require.NoError(t, NewCompiler(WithDiagnosticSink(&diagnostics)).CompileWorkflow(workflowPath))
	require.NotContains(t, diagnostics.String(), "No contents: write grant was added")
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	jobs := lockJobs(t, string(lock))
	for _, value := range jobs["safe_outputs"]["steps"].([]any) {
		step := value.(map[string]any)
		if step["id"] == "checkout-safe-output-app-token-0" {
			require.Equal(t, "write", step["with"].(map[string]any)["permission-contents"])
			return
		}
	}
	t.Fatal("selected checkout App token step missing")
}

func TestCompileUnsignedCheckoutFallbackFromIneligibleFirstPath(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
checkout:
  - repository: org/target
    path: nested-auth
    submodules: recursive
    safe-outputs-github-app:
      client-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_KEY }}
  - repository: org/target
    path: selected
    safe-outputs-github-app:
      client-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_KEY }}
safe-outputs:
  github-token: ${{ secrets.GLOBAL_TOKEN }}
  create-pull-request:
    target-repo: org/target
    signed-commits: false
---
Test selection after an ineligible checkout.
`)
	jobs := lockJobs(t, lock)
	env := stepEnv(t, jobs["safe_outputs"], "process_safe_outputs")
	require.Equal(t, "${{ secrets.GLOBAL_TOKEN }}", env["GITHUB_TOKEN"])
	var config map[string]struct {
		Mapping map[string]string `json:"scoped_checkout_mapping"`
	}
	require.NoError(t, json.Unmarshal([]byte(env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"].(string)), &config))
	require.Equal(t, "selected", config["create_pull_request"].Mapping["org/target"])
	for _, value := range jobs["safe_outputs"]["steps"].([]any) {
		s := value.(map[string]any)
		switch s["id"] {
		case "checkout-safe-output-app-token-0":
			require.Equal(t, "read", s["with"].(map[string]any)["permission-contents"])
		case "checkout-safe-output-app-token-1":
			require.Equal(t, "write", s["with"].(map[string]any)["permission-contents"])
		}
	}
}

func verifyUnsignedCheckoutCredentialLifecycle(t *testing.T, configure, cleanup map[string]any) {
	t.Helper()
	workspace := t.TempDir()
	temp := t.TempDir()
	home := t.TempDir()
	scripts := filepath.Join(temp, "gh-aw", "actions")
	require.NoError(t, os.MkdirAll(scripts, 0o755))
	for _, name := range []string{"configure_git_credentials.sh", "clean_git_credentials.sh"} {
		content, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", "sh", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(scripts, name), content, 0o644))
	}
	git := func(directory string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = directory
		cmd.Env = append(os.Environ(), "HOME="+home, "GIT_CONFIG_NOSYSTEM=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return strings.TrimSpace(string(output))
	}
	const header = "http.https://github.com/.extraheader"
	for _, entry := range []struct{ directory, repo, credential string }{
		{".", "org/host", "read"},
		{"selected", "org/target", "write"},
		{"duplicate", "org/target", "read"},
		{"unrelated", "org/unrelated", "read"},
	} {
		directory := filepath.Join(workspace, entry.directory)
		require.NoError(t, os.MkdirAll(directory, 0o755))
		git(directory, "init")
		git(directory, "remote", "add", "origin", "https://github.com/"+entry.repo+".git")
		git(directory, "config", header, "AUTHORIZATION: Basic "+entry.credential)
	}
	run := func(step map[string]any) {
		t.Helper()
		cmd := exec.Command("bash", "-e", "-c", step["run"].(string))
		cmd.Dir = workspace
		cmd.Env = append(os.Environ(), "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GITHUB_WORKSPACE="+workspace, "RUNNER_TEMP="+temp, "GITHUB_TOKEN=")
		for key, value := range step["env"].(map[string]any) {
			switch key {
			case "GH_AW_GIT_REPOSITORY":
				value = "org/host"
			case "GITHUB_SERVER_URL":
				value = "https://github.com"
			case "GIT_TOKEN":
				value = "shared-fixture"
			}
			cmd.Env = append(cmd.Env, key+"="+value.(string))
		}
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.NotContains(t, string(output), "shared-fixture")
	}
	run(configure)
	selected := filepath.Join(workspace, "selected")
	require.Equal(t, "AUTHORIZATION: Basic write", git(selected, "config", "--get", header))
	require.Equal(t, "https://github.com/org/target.git", git(selected, "remote", "get-url", "origin"))
	require.Contains(t, git(filepath.Join(workspace, "duplicate"), "remote", "get-url", "origin"), "shared-fixture")
	run(cleanup)
	require.NotContains(t, git(selected, "config", "--list"), "AUTHORIZATION")
	require.Equal(t, "AUTHORIZATION: Basic read", git(filepath.Join(workspace, "duplicate"), "config", "--get", header))
}
