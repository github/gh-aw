//go:build !integration

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpgradeRepoBatchReportsPartialSuccess(t *testing.T) {
	t.Setenv("GH_HOST", "github.com")
	originalList, originalUpgrade := orgRolloutAPIFn, runUpgradeForTargetRepoFn
	t.Cleanup(func() { orgRolloutAPIFn, runUpgradeForTargetRepoFn = originalList, originalUpgrade })
	listCalls := 0
	orgRolloutAPIFn = func(_ context.Context, host, _ string, args ...string) ([]byte, error) {
		assert.Equal(t, "github.com", host)
		assert.Equal(t, []string{"/orgs/octo/repos?type=all&per_page=100&page=1"}, args)
		listCalls++
		return []byte(`[
			{"full_name":"octo/service-fail"}, {"full_name":"octo/service-skip"},
			{"full_name":"octo/service-ok"}, {"full_name":"octo/service-old","archived":true},
			{"full_name":"octo/unrelated"}
		]`), nil
	}
	var visited []string
	const firstURL = "https://github.com/octo/service-fail/pull/12"
	const lastURL = "https://github.com/octo/service-ok/pull/35"
	runUpgradeForTargetRepoFn = func(ctx context.Context, repo string, opts upgradeOptions, createPR, _ bool) error {
		assert.True(t, opts.skipExtensionUpgrade)
		assert.True(t, createPR)
		visited = append(visited, repo)
		switch repo {
		case "octo/service-fail":
			opts.batchResult.URL = firstURL
			require.NoError(t, emitUpdateEvent(withUpdateRepository(ctx, repo), updateJSONLEvent{Event: "pull_request", URL: firstURL}))
			return errors.New("auto-merge failed")
		case "octo/service-skip":
			opts.batchResult.Status = orgUpgradeNoWorkflowsStatus
			return nil
		case "octo/service-ok":
			opts.batchResult.Status, opts.batchResult.URL = "created", lastURL
			return emitUpdateEvent(withUpdateRepository(ctx, repo), updateJSONLEvent{Event: "pull_request", URL: lastURL})
		default:
			return errors.New("unexpected target")
		}
	}
	events, err := runUpdateJSONLCommand(t, NewUpgradeCommand(validateEngineStub),
		"--repo", "octo/service-fail", "-r", "octo/service-*", "--repo", "octo/service-o?", "--create-pull-request", "--yes")
	require.ErrorContains(t, err, "octo/service-fail: auto-merge failed")
	assert.Equal(t, 1, listCalls)
	assert.Equal(t, []string{"octo/service-fail", "octo/service-ok", "octo/service-skip"}, visited)
	require.Len(t, events, 7)
	assert.Empty(t, events[0].Repository)
	assert.Equal(t, firstURL, events[1].URL)
	assert.Equal(t, "repository_completed", events[2].Event)
	assert.Equal(t, "failed", events[2].Status)
	assert.Equal(t, firstURL, events[2].URL)
	assert.Equal(t, lastURL, events[3].URL)
	assert.Equal(t, "created", events[4].Status)
	assert.Equal(t, lastURL, events[4].URL)
	assert.Equal(t, orgUpgradeNoWorkflowsStatus, events[5].Status)
	assert.Equal(t, "command_completed", events[6].Event)
	assert.Equal(t, "error", events[6].Status)
}

func TestUpgradeRepoBatchContinuesAfterDiscoveryFailure(t *testing.T) {
	var visited []string
	err := runUpgradeForRepos(t.Context(), []string{"unavailable/service-*", "octo/explicit"}, upgradeOptions{}, false,
		func(context.Context, string) ([]string, error) { return nil, errors.New("listing denied") },
		func(_ context.Context, repo string, _ upgradeOptions, _, _ bool) error {
			visited = append(visited, repo)
			return nil
		})
	require.ErrorContains(t, err, "discovering repositories in unavailable: listing denied")
	assert.Equal(t, []string{"octo/explicit"}, visited)
}

func TestUpgradeRepoBatchRestoresDefaultHost(t *testing.T) {
	t.Setenv("GH_HOST", "caller.example.com")
	previousHost := ghcli.DefaultHost()
	ghcli.SetDefaultGHHost("original.example.com")
	t.Cleanup(func() { ghcli.SetDefaultGHHost(previousHost) })

	var hosts []string
	var envHosts []string
	err := runUpgradeForRepos(t.Context(),
		[]string{"enterprise.example.com/acme/repo", "github.com/acme/public", "acme/default"},
		upgradeOptions{}, false,
		func(context.Context, string) ([]string, error) { return nil, nil },
		func(_ context.Context, repo string, _ upgradeOptions, _, _ bool) error {
			hosts = append(hosts, ghcli.DefaultHost())
			envHosts = append(envHosts, os.Getenv("GH_HOST"))
			ghcli.SetDefaultGHHost("compiler-mutated.example.com")
			require.NoError(t, os.Setenv("GH_HOST", "compiler-mutated.example.com"))
			if repo == "enterprise.example.com/acme/repo" {
				return errors.New("upgrade failed")
			}
			return nil
		})
	require.ErrorContains(t, err, "enterprise.example.com/acme/repo: upgrade failed")
	assert.Equal(t, []string{"enterprise.example.com", "github.com", "caller.example.com"}, hosts)
	assert.Equal(t, hosts, envHosts)
	assert.Equal(t, "original.example.com", ghcli.DefaultHost())
	assert.Equal(t, "caller.example.com", os.Getenv("GH_HOST"))
}

func TestUpgradeBatchWorkflowDetection(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	hasWorkflows, err := hasUpgradeWorkflowSources(root)
	require.NoError(t, err)
	assert.False(t, hasWorkflows)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Notes\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ci.yml"), []byte("name: CI\n"), 0o600))
	hasWorkflows, err = hasUpgradeWorkflowSources(root)
	require.NoError(t, err)
	assert.False(t, hasWorkflows)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "uncompiled.md"), []byte("---\non: workflow_dispatch\n---\n"), 0o600))
	hasWorkflows, err = hasUpgradeWorkflowSources(root)
	require.NoError(t, err)
	assert.True(t, hasWorkflows)
}

func TestUpgradeProjectVersionFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input, want string
	}{
		{"missing config", "", ""},
		{"no pin", `{"issue_label":"custom"}`, ""},
		{"matching range", `{"gh_aw_version":">=1.0.0 <2.0.0"}`, `{"gh_aw_version":"v1.2.0-rc.1"}`},
		{"current pin", `{"gh_aw_version":"v1.2.0-rc.1"}`, ""},
		{"old pin", `{"gh_aw_version":"v1.0.0","issue_label":"custom"}`, `{"gh_aw_version":"v1.2.0-rc.1","issue_label":"custom"}`},
		{"legacy pin", `{"compiler_version":"v1.0.0","issue_label":"custom"}`, `{"gh_aw_version":"v1.2.0-rc.1","issue_label":"custom"}`},
		{"both keys", `{"compiler_version":"v1.0.0","gh_aw_version":">=1.0.0 <2.0.0"}`, `{"gh_aw_version":"v1.2.0-rc.1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			configPath := filepath.Join(root, workflow.RepoConfigFileName)
			if tc.input != "" {
				require.NoError(t, os.MkdirAll(filepath.Dir(configPath), 0o755))
				require.NoError(t, os.WriteFile(configPath, []byte(tc.input), 0o600))
			}

			path, content, err := upgradeProjectVersionFile(root, "v1.2.0-rc.1")
			require.NoError(t, err)
			if tc.want == "" {
				assert.Nil(t, content)
				return
			}
			assert.Equal(t, configPath, path)
			assert.JSONEq(t, tc.want, string(content))
		})
	}
}

func TestUpgradePreservesLocalProjectVersionByDefault(t *testing.T) {
	dir := initUpdateJSONLRepo(t)
	configPath := filepath.Join(dir, workflow.RepoConfigFileName)
	require.NoError(t, os.WriteFile(configPath, []byte(`{"gh_aw_version":">=1.0.0 <2.0.0"}`), 0o600))
	originalVersion := GetVersion()
	SetVersionInfo("v1.2.0-rc.1")
	t.Cleanup(func() { SetVersionInfo(originalVersion) })

	events, err := runUpdateJSONLCommand(t, NewUpgradeCommand(validateEngineStub),
		"--skip-extension-upgrade", "--no-fix", "--no-agent", "--no-skill", "--no-mcp")
	require.NoError(t, err)
	content, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.JSONEq(t, `{"gh_aw_version":">=1.0.0 <2.0.0"}`, string(content))
	found := false
	for _, event := range events {
		if event.Event == "change" && event.Kind == "artifact" && event.Path == workflow.RepoConfigFileName {
			found = true
		}
	}
	assert.False(t, found, "a local upgrade must not change the pin without an explicit override")
}

func TestUpgradePreservesExplicitProjectVersionOverride(t *testing.T) {
	dir := initUpdateJSONLRepo(t)
	configPath := filepath.Join(dir, workflow.RepoConfigFileName)
	const config = `{"gh_aw_version":">=1.0.0 <2.0.0"}`
	require.NoError(t, os.WriteFile(configPath, []byte(config), 0o600))
	originalVersion := GetVersion()
	SetVersionInfo("v1.2.0-rc.1")
	t.Cleanup(func() { SetVersionInfo(originalVersion) })

	cmd := NewUpgradeCommand(validateEngineStub)
	cmd.PersistentFlags().String("update-gh-aw-version", "", "Set by the root command")
	_, err := runUpdateJSONLCommand(t, cmd, "--update-gh-aw-version=>=1.0.0 <2.0.0",
		"--skip-extension-upgrade", "--no-fix", "--no-agent", "--no-skill", "--no-mcp")
	require.NoError(t, err)
	content, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.JSONEq(t, config, string(content))
}
