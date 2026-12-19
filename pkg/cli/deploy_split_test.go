//go:build !integration

package cli

import (
	"context"
	"errors"
	"os"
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
		{[]string{"--split", splitDeploySpec, splitDeploySpec}, "exactly one"},
		{[]string{"--split", "./triage.md"}, "owner/repo"},
		{[]string{"--split", "octo/central/.github/workflows/triage.md"}, "explicit"},
		{[]string{"--split", "octo/central/.github/workflows/../triage.md@v1"}, "owner/repo"},
		{[]string{"--split", "--name", "../triage", splitDeploySpec}, "--name"},
	} {
		cmd := NewDeployCommand(func(string) error { return nil })
		cmd.SetArgs(append(tc.args, "--repo", "octo/app"))
		cmd.SilenceUsage = true
		require.ErrorContains(t, cmd.Execute(), tc.want, "%v", tc.args)
	}
}

func TestDeploySplitOrgPublishedCaller(t *testing.T) {
	t.Chdir(testutil.TempDir(t, "split-central-*"))
	require.NoError(t, os.WriteFile("triage.md", []byte(`---
on:
  issues:
    types: [opened]
  workflow_dispatch:
permissions:
  contents: read
---
# Triage

Triage issues.
`), 0o600))
	compiler := workflow.NewFileCompiler(workflow.CompilerOptions{
		Split: true, Version: "v1.0.0", ActionMode: workflow.ActionModeRelease,
		ActionTag: "0123456789012345678901234567890123456789",
	})
	require.NoError(t, compiler.CompileWorkflow("triage.md"))
	callee, err := os.ReadFile("triage.lock.yml")
	require.NoError(t, err)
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
		d := opts.splitDeploy
		require.NotNil(t, d)
		reason, err := d.install(t.Context(), target)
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
		reason, err = d.install(t.Context(), target)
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

func TestDeploySplitAccessPreflight(t *testing.T) {
	original := splitDeployAPI
	t.Cleanup(func() { splitDeployAPI = original })
	for _, tc := range []struct {
		name, source, access, target, policy, want string
	}{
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
					return []byte(tc.source), nil
				case "/repos/octo/central/actions/permissions/access":
					return []byte(tc.access), nil
				case "/repos/octo/app":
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
	_, err := d.install(t.Context(), "octo/app")
	require.ErrorContains(t, err, "locally managed")
	require.NoError(t, os.Remove(".github/workflows/triage.md"))
	require.NoError(t, os.WriteFile("README.md", []byte("original"), 0o600))
	if err := os.Symlink("../../README.md", d.path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	_, err = d.install(t.Context(), "octo/app")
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
