//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const splitDeploySpec = "octo/central/.github/workflows/triage.md@release/v1"

func TestDeploySplitPRBody(t *testing.T) {
	d := splitDeployment{
		repo: "octo/central", source: "octo/central/.github/workflows/triage.lock.yml@release/v1",
		path: ".github/workflows/custom.lock.yml",
	}
	body := d.prBody("git.example.com/team/app", "deploy-workflows-1234", "new_split_deployment")
	assert.Contains(t, body, "[team/app](https://git.example.com/team/app)")
	assert.Contains(t, body, "(https://git.example.com/team/app/blob/deploy-workflows-1234/.github/workflows/custom.lock.yml)")
	assert.Contains(t, body, "(https://git.example.com/octo/central/blob/release/v1/.github/workflows/triage.lock.yml)")
	assert.Contains(t, body, "(https://git.example.com/octo/central/blob/release/v1/.github/workflows/triage.md)")
	assert.Contains(t, body, "[release/v1](https://git.example.com/octo/central/tree/release/v1)")
	assert.Contains(t, body, d.prMarker())

	const sha = "0123456789abcdef0123456789abcdef01234567"
	d.source = "octo/central/.github/workflows/triage.lock.yml@" + sha
	body = d.prBody("github.com/team/app", "deploy-workflows-1234", "new_split_deployment")
	assert.Contains(t, body, "[0123456789ab](https://github.com/octo/central/commit/"+sha+")")
	assert.Contains(t, body, "/blob/"+sha+"/.github/workflows/triage.md")
}

func TestDeploySplitValidation(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--split-events", "issues", splitDeploySpec}, "requires --split"},
		{[]string{"--split", "--split-events=", splitDeploySpec}, "at least one event"},
		{[]string{"--split", "--append", "prompt", splitDeploySpec}, "--append"},
		{[]string{"--split", splitDeploySpec, splitDeploySpec}, "same caller path"},
		{[]string{"--split", "./triage.md"}, "owner/repo"},
		{[]string{"--split", "octo/central/.github/workflows/triage.md@"}, "owner/repo"},
		{[]string{"--split-ref", "main", splitDeploySpec}, "requires --split"},
		{[]string{"--split", "--split-ref=", splitDeploySpec}, "requires a branch"},
		{[]string{"--split", "octo/central/.github/workflows/../triage.md@v1"}, "owner/repo"},
		{[]string{"--split", "--name", "../triage", splitDeploySpec}, "--name"},
	} {
		cmd := NewDeployCommand(func(string) error { return nil })
		cmd.SetArgs(append(tc.args, "--repo", "octo/app"))
		cmd.SilenceUsage = true
		require.ErrorContains(t, cmd.Execute(), tc.want, "%v", tc.args)
	}
}

func TestDeploySplitDefaultRef(t *testing.T) {
	t.Chdir(t.TempDir())
	callee := compileDeploySplitCallee(t, "  issues:\n    types: [opened]")
	t.Chdir(initPRTransferRepo(t))
	runGit(t, ".", "switch", "-c", "review/current")
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	const source = "octo/central/.github/workflows/triage.md"
	for _, tc := range []struct {
		spec, override, want, query string
	}{
		{source, "", "review/current", "review%2Fcurrent"},
		{source, "main", "main", "main"},
		{source + "@v1", "main", "v1", "v1"},
	} {
		splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[1] == "/repos/octo/central" {
				return []byte("public"), nil
			}
			require.Equal(t, "/repos/octo/central/contents/.github/workflows/triage.lock.yml?ref="+tc.query, args[1])
			return callee, nil
		}
		cmd := NewDeployCommand(func(string) error { return nil })
		require.NoError(t, cmd.Flags().Set("split", "true"))
		if tc.override != "" {
			require.NoError(t, cmd.Flags().Set("split-ref", tc.override))
		}
		plans, err := prepareSplitDeployments(cmd, []string{tc.spec}, "octo/app")
		require.NoError(t, err)
		caller, err := plans[0].plan.Render("octo/app", ".github/workflows/triage.md")
		require.NoError(t, err)
		require.Contains(t, string(caller), "uses: octo/central/.github/workflows/triage.lock.yml@"+tc.want)
		metadata, err := workflow.ReadSplitMetadata(caller)
		require.NoError(t, err)
		require.Equal(t, tc.want, metadata.SplitCallee.Ref)
	}
	runGit(t, ".", "switch", "--detach")
	cmd := NewDeployCommand(func(string) error { return nil })
	require.NoError(t, cmd.Flags().Set("split", "true"))
	_, err := prepareSplitDeployments(cmd, []string{source}, "octo/app")
	require.ErrorContains(t, err, "specify --split-ref or @ref")
}

func TestDeploySplitCompatiblePR(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, initTestGitRepo("."))
	d := splitDeployment{path: writeSplitCallerFixture(t, ".github/workflows")}
	caller, err := os.ReadFile(d.path)
	require.NoError(t, err)
	original, originalGH := splitDeployAPI, createPRRunGHContextWithHost
	t.Cleanup(func() { splitDeployAPI, createPRRunGHContextWithHost = original, originalGH })
	const sha = "0123456789abcdef0123456789abcdef01234567"
	const prURL = "https://github.com/octo/app/pull/42"
	for _, tc := range []struct {
		name, head string
		file       []byte
		readErr    error
		number     int
		wantErr    string
	}{
		{"compatible", sha, caller, nil, 42, ""},
		{"already labeled", sha, caller, nil, 42, ""},
		{"changed", sha, []byte(strings.Replace(string(caller), "on: push", "on: issues", 1)), nil, 0, ""},
		{"invalid head", "main", nil, nil, 0, "invalid split deployment"},
		{"read failed", sha, nil, errors.New("403"), 0, "cannot verify split caller"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labels := `[]`
			if tc.name == "already labeled" {
				labels = `[{"name":"agentic-workflows"}]`
			}
			labeled := false
			createPRRunGHContextWithHost = func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				require.Equal(t, []string{"pr", "edit", prURL, "--add-label", "agentic-workflows"}, args)
				labeled = true
				return nil, nil
			}
			splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[1] {
				case "/repos/octo/app/pulls?state=open&base=main&per_page=100":
					return fmt.Appendf(nil, `[[],[{"number":42,"html_url":%q,"labels":%s,"body":%q,"head":{"sha":%q,"repo":{"full_name":"octo/app"}}}]]`, prURL, labels, d.prMarker(), tc.head), nil
				case "/repos/octo/app/contents/" + d.path + "?ref=" + sha:
					return tc.file, tc.readErr
				default:
					t.Fatalf("unexpected API call: %v", args)
					return nil, nil
				}
			}
			number, err := d.compatiblePR(t.Context(), "octo/app", caller)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
			assert.Equal(t, tc.number, number)
			assert.Equal(t, tc.name == "compatible", labeled)
		})
	}
}

func compileDeploySplitCallee(t *testing.T, triggers string) []byte {
	t.Helper()
	source := "---\non:\n" + triggers + "\npermissions:\n  contents: read\n---\n# Triage\n\nTriage issues.\n"
	require.NoError(t, os.WriteFile("triage.md", []byte(source), 0o600))
	compiler := workflow.NewFileCompiler(workflow.CompilerOptions{
		Split: true, Version: "v1.0.0", ActionMode: workflow.ActionModeRelease,
		ActionTag: "0123456789012345678901234567890123456789",
	})
	require.NoError(t, compiler.CompileWorkflow("triage.md"))
	callee, err := os.ReadFile("triage.lock.yml")
	require.NoError(t, err)
	return callee
}

func TestDeploySplitGatewayCallerName(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, initTestGitRepo("."))
	require.NoError(t, os.MkdirAll(filepath.Dir(workflow.RepoConfigFileName), 0o755))
	require.NoError(t, os.WriteFile(workflow.RepoConfigFileName, []byte(`{"gateway-dispatch":true}`), 0o600))
	callee := compileDeploySplitCallee(t, "  gateway-dispatch:\n    issue: {}")
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[1] == "/repos/octo/central" {
			return []byte("public"), nil
		}

		require.Contains(t, args[1], "/contents/")
		return callee, nil
	}
	for _, name := range []string{"triage", "renamed"} {
		cmd := NewDeployCommand(func(string) error { return nil })
		require.NoError(t, cmd.ParseFlags([]string{"--split", "--name", name}))
		_, err := prepareSplitDeployments(cmd, []string{splitDeploySpec}, "octo/app")
		if name == "triage" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "gateway-dispatch admission requires caller path")
		}
	}
}

func TestDeploySplitBatchCreatesOnePRWithJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	callee := compileDeploySplitCallee(t, "  issues:\n    types: [opened]")
	t.Chdir(initPRTransferRepo(t))
	api, run, create := splitDeployAPI, runDeployFn, createPRRunGHContextWithHost
	t.Cleanup(func() {
		splitDeployAPI, runDeployFn, createPRRunGHContextWithHost = api, run, create
	})
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch {
		case strings.Contains(args[1], "/contents/"):
			return callee, nil
		case strings.Contains(args[1], "/pulls?"):
			return []byte("[[]]"), nil
		default:
			require.Equal(t, "/repos/octo/central", args[1])
			return []byte("public"), nil
		}
	}
	var plans []*splitDeployment
	runDeployFn = func(ctx context.Context, repo string, _ []string, opts AddOptions, _ time.Duration) error {
		plans = opts.splitDeployments
		require.Len(t, plans, 2)
		return deploySplitCallers(ctx, repo, opts)
	}
	const url = "https://github.com/octo/app/pull/42"
	created := 0
	labeled := 0
	createPRRunGHContextWithHost = func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		if args[0] == "repo" {
			return []byte(`{"owner":{"login":"octo"},"name":"app"}`), nil
		}
		if args[1] == "edit" {
			require.Equal(t, []string{"pr", "edit", url, "--add-label", "agentic-workflows"}, args)
			labeled++
			return nil, nil
		}
		created++
		for i, arg := range args {
			if arg == "--body-file" {
				body, err := os.ReadFile(args[i+1])
				require.NoError(t, err)
				for _, plan := range plans {
					require.Contains(t, string(body), plan.prMarker())
					require.FileExists(t, plan.path)
				}
			}
		}
		return []byte(url), nil
	}
	cmd := NewDeployCommand(func(string) error { return nil })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--json", "--split", splitDeploySpec, "octo/central/.github/workflows/review.md@v1", "--repo", "octo/app"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, 1, created)
	require.Equal(t, 1, labeled)
	var events []updateJSONLEvent
	require.NoError(t, json.Unmarshal(out.Bytes(), &events))
	require.Len(t, events, 4)
	require.Equal(t, "pull_request", events[1].Event)
	require.Equal(t, "created", events[1].Status)
	require.Equal(t, "octo/app", events[1].Repository)
	require.Equal(t, url, events[1].URL)
}

func TestDeploySplitOrgPublishedCaller(t *testing.T) {
	t.Chdir(testutil.TempDir(t, "split-central-*"))
	callee := compileDeploySplitCallee(t, "  issues:\n    types: [opened]\n  workflow_dispatch:")
	ordinary := workflow.NewFileCompiler(workflow.CompilerOptions{Version: "v1.0.0", ActionMode: workflow.ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
	require.NoError(t, CompileWorkflowWithValidation(t.Context(), ordinary, "triage.md", CompileValidationOptions{}))
	prior, err := readLockMetadataFromHeader("triage.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, prior.SplitMetadata)
	require.Equal(t, "callee", prior.SplitRole)
	require.NoError(t, os.WriteFile("ordinary.md", []byte("---\non: push\n---\n# Independent\nCheck."), 0600))
	require.NoError(t, CompileWorkflowWithValidation(t.Context(), ordinary, "ordinary.md", CompileValidationOptions{}))
	conventional, err := readLockMetadataFromHeader("ordinary.lock.yml")
	require.NoError(t, err)
	require.Nil(t, conventional.SplitMetadata)

	api, search, run, wait := splitDeployAPI, listSplitTargets, runDeployForTargetRepoFn, waitForOrgRateLimitFn
	t.Cleanup(func() {
		splitDeployAPI, listSplitTargets, runDeployForTargetRepoFn, waitForOrgRateLimitFn = api, search, run, wait
	})
	fetches := 0
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[1] {
		case "/repos/octo/central/contents/.github/workflows/triage.lock.yml?ref=release%2Fv1":
			fetches++
			assert.Contains(t, args, "Accept: application/vnd.github.raw+json")
			return callee, nil
		case "/repos/octo/central":
			return []byte("public"), nil
		case "/repos/octo/app-one/pulls?state=open&base=main&per_page=100", "/repos/octo/app-two/pulls?state=open&base=main&per_page=100":
			return []byte("[[]]"), nil
		default:
			t.Fatalf("unexpected API call: %v", args)
			return nil, nil
		}
	}
	listSplitTargets = func(context.Context, string) ([]string, error) {
		return []string{"octo/app-one", "octo/app-two", "octo/central", "octo/other"}, nil
	}
	waitForOrgRateLimitFn = func(context.Context, string, bool) error { return nil }
	var targets []string
	runDeployForTargetRepoFn = func(_ context.Context, target string, _ []string, opts AddOptions, _ time.Duration) error {
		targets = append(targets, target)
		t.Chdir(testutil.TempDir(t, "split-target-*"))
		require.NoError(t, initTestGitRepo("."))
		d := opts.splitDeployments[0]
		require.NotNil(t, d)
		reason, err := d.install(t.Context(), target, opts.Force)
		require.NoError(t, err)
		assert.Equal(t, "new_split_deployment", reason)
		caller, err := os.ReadFile(".github/workflows/triage.lock.yml")
		require.NoError(t, err)
		assert.NoFileExists(t, ".github/workflows/triage.md")
		assert.Contains(t, string(caller), "octo/central/.github/workflows/triage.lock.yml@release/v1")
		metadata, err := workflow.ReadSplitMetadata(caller)
		require.NoError(t, err)
		require.NotNil(t, metadata)
		assert.Equal(t, []string{"issues"}, metadata.SplitEvents)
		unchanged := append(caller, []byte("\n# Existing comment\n")...)
		require.NoError(t, os.WriteFile(d.path, unchanged, 0o600))
		reason, err = d.install(t.Context(), target, opts.Force)
		require.NoError(t, err)
		assert.Equal(t, "compatible", reason)
		after, err := os.ReadFile(d.path)
		require.NoError(t, err)
		assert.Equal(t, unchanged, after)
		return nil
	}
	cmd := NewDeployCommand(func(string) error { return nil })
	cmd.SetArgs([]string{"--split", splitDeploySpec, "--split-events", "issues", "--org", "octo", "--repos", "app-*,central", "--yes"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, 1, fetches)
	assert.ElementsMatch(t, []string{"octo/app-one", "octo/app-two"}, targets)
}

func TestDeploySplitOverwrite(t *testing.T) {
	t.Chdir(t.TempDir())
	callee := compileDeploySplitCallee(t, "  issues: {types: [opened]}")
	d := splitDeployment{repo: "octo/central", path: ".github/workflows/triage.lock.yml"}
	plan, err := workflow.NewSplitCallerPlan(callee, d.repo, d.path, "main", "v1.0.0", nil)
	require.NoError(t, err)
	d.plan = plan
	t.Chdir(t.TempDir())
	require.NoError(t, initTestGitRepo("."))
	require.NoError(t, os.MkdirAll(".github/workflows", 0o755))
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		require.Contains(t, args[1], "/pulls?")
		return []byte("[[]]"), nil
	}
	unrelated := []byte("on: push\njobs: {}\n")
	for _, existing := range [][]byte{callee, {}, unrelated} {
		require.NoError(t, os.WriteFile(d.path, existing, 0o600))
		_, err = d.install(t.Context(), "octo/app", false)
		require.ErrorContains(t, err, "--force")
		after, err := os.ReadFile(d.path)
		require.NoError(t, err)
		require.Equal(t, existing, after)
	}
	_, err = d.install(t.Context(), "octo/app", true)
	require.NoError(t, err)
	caller, err := os.ReadFile(d.path)
	require.NoError(t, err)
	metadata, err := workflow.ReadSplitMetadata(caller)
	require.NoError(t, err)
	require.NotNil(t, metadata)
	damaged := strings.Replace(string(caller), metadata.SplitSignature, "broken", 1)
	require.NoError(t, os.WriteFile(d.path, []byte(damaged), 0o600))
	reason, err := d.install(t.Context(), "octo/app", false)
	require.NoError(t, err)
	require.Equal(t, "invalid_split_metadata", reason)
	after, err := os.ReadFile(d.path)
	require.NoError(t, err)
	require.Equal(t, caller, after)
}

func TestDeploySplitLocalOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	callee := compileDeploySplitCallee(t, "  issues: {types: [opened]}")
	plan, err := workflow.NewSplitCallerPlan(callee, "octo/central", ".github/workflows/triage.lock.yml", "main", "v1.0.0", nil)
	require.NoError(t, err)
	d := splitDeployment{repo: "octo/central", plan: plan}
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		require.Equal(t, "/repos/octo/app/actions/permissions", args[1])
		return []byte(`{"enabled":true,"allowed_actions":"local_only"}`), nil
	}
	require.ErrorContains(t, d.checkAccess(t.Context(), "octo/app"), "does not allow actions from")
	plan.Dependencies = workflow.SplitDependencies{ActionRepositories: []string{"Octo/setup"}}
	stderr := testutil.CaptureStderr(t, func() { require.NoError(t, d.checkAccess(t.Context(), "octo/app")) })
	assert.Empty(t, stderr)
	plan.Dependencies.UnverifiedActions = true
	stderr = testutil.CaptureStderr(t, func() { require.NoError(t, d.checkAccess(t.Context(), "octo/app")) })
	assert.Contains(t, stderr, "whether local_only permits all actions")
}

func TestDeploySplitAccessPreflight(t *testing.T) {
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	for _, tc := range []struct {
		name, source, access, target, policy, want string
	}{
		{"source lookup failed", "", "", "", "", "cannot verify central repository visibility"},
		{"access lookup failed", "private", "", "", "", "cannot verify reusable workflow sharing"},
		{"target lookup failed", "private", "organization", "", "", "cannot verify target visibility"},
		{"private not shared", "private", "none", "private", "", "does not share"},
		{"private to public", "private", "organization", "public", "", "cannot call"},
		{"private to internal", "private", "organization", "internal", "", "cannot call"},
		{"internal to private", "internal", "organization", "private", `{"enabled":true,"allowed_actions":"all"}`, ""},
		{"disabled target", "public", "", "", `{"enabled":false}`, "disabled"},
		{"uncertain target", "public", "", "", "", "Cannot verify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[1] {
				case "/repos/octo/central":
					if tc.source == "" {
						return nil, errors.New("403")
					}
					return []byte(tc.source), nil
				case "/repos/octo/central/actions/permissions/access":
					if tc.access == "" {
						return nil, errors.New("403")
					}
					return []byte(tc.access), nil
				case "/repos/octo/app":
					if tc.target == "" {
						return nil, errors.New("403")
					}
					return []byte(tc.target), nil
				case "/repos/octo/app/actions/permissions":
					if tc.policy == "" {
						return nil, errors.New("403")
					}
					return []byte(tc.policy), nil
				}
				t.Fatalf("unexpected API call: %v", args)
				return nil, nil
			}
			d := splitDeployment{repo: "octo/central"}
			var err error
			stderr := testutil.CaptureStderr(t, func() {
				err = d.loadSharingPolicy(t.Context())
				if err == nil {
					err = d.checkAccess(t.Context(), "octo/app")
				}
			})
			switch tc.want {
			case "Cannot verify":
				require.NoError(t, err)
				assert.Contains(t, stderr, tc.want)
			case "":
				require.NoError(t, err)
			default:
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestDeploySplitProtectsCheckout(t *testing.T) {
	t.Chdir(testutil.TempDir(t, "split-protected-*"))
	d := splitDeployment{path: ".github/workflows/triage.lock.yml"}
	require.NoError(t, os.MkdirAll(".github/workflows", 0o755))
	require.NoError(t, os.WriteFile(".github/workflows/triage.md", nil, 0o600))
	_, err := d.install(t.Context(), "octo/app", true)
	require.ErrorContains(t, err, "locally managed")
	require.NoError(t, os.Remove(".github/workflows/triage.md"))
	require.NoError(t, os.WriteFile("README.md", []byte("original"), 0o600))
	if err := os.Symlink("../../README.md", d.path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	_, err = d.install(t.Context(), "octo/app", true)
	require.ErrorContains(t, err, "symbolic link")
	body, err := os.ReadFile("README.md")
	require.NoError(t, err)
	assert.Equal(t, "original", string(body))
}

func TestDeploySplitCrossOrganization(t *testing.T) {
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	splitDeployAPI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[1] == "/repos/team/app" {
			return []byte("private"), nil
		}
		require.Equal(t, "/repos/team/app/actions/permissions", args[1])
		return []byte(`{"enabled":true,"allowed_actions":"all"}`), nil
	}
	d := splitDeployment{repo: "platform/central", visibility: "internal", access: "organization"}
	require.ErrorContains(t, d.checkAccess(t.Context(), "team/app"), "does not share")
	d.access = "enterprise"
	require.NoError(t, d.checkAccess(t.Context(), "team/app"))
	d.visibility = "public"
	require.NoError(t, d.checkAccess(t.Context(), "team/app"))
}
