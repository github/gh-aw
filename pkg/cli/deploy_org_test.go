//go:build !integration

package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunDeployForOrgEmptyOrg(t *testing.T) {
	err := runDeployForOrg(context.Background(), " ", nil, []string{"githubnext/agentics/ci-doctor"}, AddOptions{}, time.Hour, false, false, false)
	require.Error(t, err)
	require.ErrorContains(t, err, "--org cannot be empty")
}

func TestRunDeployForOrgInvalidRepoGlob(t *testing.T) {
	err := runDeployForOrg(context.Background(), "octo", []string{"["}, []string{"githubnext/agentics/ci-doctor"}, AddOptions{}, time.Hour, false, false, false)
	require.Error(t, err)
	require.ErrorContains(t, err, "invalid --repos pattern")
}

func TestRunDeployForOrgCreatePRRequiresYesInCI(t *testing.T) {
	origIsCI := isRunningInCIFn
	isRunningInCIFn = func() bool { return true }
	defer func() { isRunningInCIFn = origIsCI }()

	err := runDeployForOrg(context.Background(), "octo", nil, []string{"githubnext/agentics/ci-doctor"}, AddOptions{}, time.Hour, false, false, false)
	require.Error(t, err)
	require.ErrorContains(t, err, "--yes")
}

func TestDeployOrgDryRunDoesNotDeploy(t *testing.T) {
	origSearch, origRunDeploy, origCI := searchOrgDeployReposFn, runDeployForTargetRepoFn, isRunningInCIFn
	t.Cleanup(func() {
		searchOrgDeployReposFn, runDeployForTargetRepoFn, isRunningInCIFn = origSearch, origRunDeploy, origCI
	})
	isRunningInCIFn = func() bool { return true }
	searchOrgDeployReposFn = func(context.Context, string, bool) ([]string, error) {
		return []string{"octo/api", "octo/web"}, nil
	}
	runDeployForTargetRepoFn = func(context.Context, string, []string, AddOptions, time.Duration) error {
		t.Fatal("dry-run must not deploy")
		return nil
	}
	for _, yes := range []bool{false, true} {
		cmd := NewDeployCommand(validateEngineStub)
		args := []string{"workflow", "--org", "octo", "--repos", "api", "--dry-run"}
		if yes {
			args = append(args, "--yes")
		}
		cmd.SetArgs(args)
		output := captureStderrForGuardPolicyReportTest(func() {
			require.NoError(t, cmd.Execute())
		})
		assert.Contains(t, output, "individual changes not inspected")
		assert.Contains(t, output, "octo/api")
		assert.NotContains(t, output, "octo/web")
	}
}

func TestSplitDeployOrgDryRunDoesNotDeploy(t *testing.T) {
	origList, origRunDeploy := listSplitTargets, runDeployForTargetRepoFn
	t.Cleanup(func() { listSplitTargets, runDeployForTargetRepoFn = origList, origRunDeploy })
	listSplitTargets = func(context.Context, string) ([]string, error) {
		return []string{"octo/source", "octo/app"}, nil
	}
	runDeployForTargetRepoFn = func(context.Context, string, []string, AddOptions, time.Duration) error {
		t.Fatal("dry-run must not deploy split callers")
		return nil
	}
	output := captureStderrForGuardPolicyReportTest(func() {
		require.NoError(t, runDeployForOrg(context.Background(), "octo", nil, []string{"source"}, AddOptions{
			splitDeployments: []*splitDeployment{{repo: "octo/source"}},
		}, time.Hour, true, true, false))
	})
	assert.Contains(t, output, "octo/app")
	assert.NotContains(t, output, "- octo/source")
}

func TestRunDeployForOrgAppliesAcrossRepositories(t *testing.T) {
	origSearch := searchOrgDeployReposFn
	origRunDeploy := runDeployForTargetRepoFn
	origWait := waitForOrgRateLimitFn
	searchOrgDeployReposFn = func(context.Context, string, bool) ([]string, error) {
		return []string{"octo/api", "octo/web"}, nil
	}
	var deployed []string
	runDeployForTargetRepoFn = func(_ context.Context, targetRepo string, _ []string, opts AddOptions, _ time.Duration) error {
		deployed = append(deployed, targetRepo)
		assert.True(t, opts.AutoMerge, "org deploy must preserve auto-merge for each repository")
		return nil
	}
	waitForOrgRateLimitFn = func(context.Context, string, bool) error { return nil }
	defer func() {
		searchOrgDeployReposFn = origSearch
		runDeployForTargetRepoFn = origRunDeploy
		waitForOrgRateLimitFn = origWait
	}()

	err := runDeployForOrg(context.Background(), "octo", nil, []string{"githubnext/agentics/ci-doctor"}, AddOptions{AutoMerge: true}, time.Hour, true, false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"octo/api", "octo/web"}, deployed)
}

func TestRunDeployForOrgReportsFailureWhenAllReposFail(t *testing.T) {
	origSearch := searchOrgDeployReposFn
	origRunDeploy := runDeployForTargetRepoFn
	origWait := waitForOrgRateLimitFn
	searchOrgDeployReposFn = func(context.Context, string, bool) ([]string, error) {
		return []string{"octo/api", "octo/web"}, nil
	}
	runDeployForTargetRepoFn = func(_ context.Context, targetRepo string, _ []string, _ AddOptions, _ time.Duration) error {
		return errors.New("boom")
	}
	waitForOrgRateLimitFn = func(context.Context, string, bool) error { return nil }
	defer func() {
		searchOrgDeployReposFn = origSearch
		runDeployForTargetRepoFn = origRunDeploy
		waitForOrgRateLimitFn = origWait
	}()

	err := runDeployForOrg(context.Background(), "octo", nil, []string{"githubnext/agentics/ci-doctor"}, AddOptions{}, time.Hour, true, false, false)
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to deploy workflows to any repository")
}
