package cli

import (
	"context"
	"errors"
	"fmt"
	"math/rand"

	"github.com/github/gh-aw/pkg/logger"
)

var prHelpersLog = logger.New("cli:pr_helpers")

// PreflightCheckForCreatePR validates preconditions for creating a pull request.
// Returns an error if the working directory is dirty or the GitHub CLI is unavailable.
func PreflightCheckForCreatePR(verbose bool) error {
	if !isGHCLIAvailable() {
		return errors.New("GitHub CLI (gh) is required for PR creation but not available")
	}
	if err := checkCleanWorkingDirectory(verbose); err != nil {
		return fmt.Errorf("--create-pull-request requires a clean working directory: %w", err)
	}
	return nil
}

func requireAutoMergePR(autoMerge, createPR bool) error {
	if autoMerge && !createPR {
		return errors.New("--auto-merge requires --create-pull-request")
	}
	return nil
}

var switchPRBranch = switchBranch

func createPRWithChanges(ctx context.Context, branchPrefix, commitMessage, prTitle, prBody string, verbose, autoMerge bool) (string, error) {
	return createPRWithBranch(ctx, newPRBranchName(branchPrefix), commitMessage, prTitle, prBody, verbose, autoMerge)
}

func newPRBranchName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, rand.Intn(9000)+1000)
}

func createPRWithBranch(ctx context.Context, branchName, commitMessage, prTitle, prBody string, verbose, autoMerge bool) (string, error) {
	return createPRWithBranchForRepo(ctx, branchName, commitMessage, prTitle, prBody, "", verbose, autoMerge)
}

func createPRWithBranchForRepo(ctx context.Context, branchName, commitMessage, prTitle, prBody, repo string, verbose, autoMerge bool) (string, error) {
	if err := validatePRBody(prBody); err != nil {
		return "", err
	}

	currentBranch, err := getCurrentBranch()
	if err != nil {
		return "", fmt.Errorf("failed to get current branch: %w", err)
	}

	prHelpersLog.Printf("Creating branch: %s", branchName)
	if err := createAndSwitchBranch(branchName, verbose); err != nil {
		return "", fmt.Errorf("failed to create branch %s: %w", branchName, err)
	}

	// Stage all changes before committing
	if err := stageAllChanges(verbose); err != nil {
		_ = switchPRBranch(currentBranch, verbose)
		return "", fmt.Errorf("failed to stage changes: %w", err)
	}

	if err := commitChanges(commitMessage, verbose); err != nil {
		_ = switchPRBranch(currentBranch, verbose)
		return "", fmt.Errorf("failed to commit changes: %w", err)
	}

	if err := pushBranch(branchName, verbose); err != nil {
		_ = switchPRBranch(currentBranch, verbose)
		return "", err
	}

	_, prURL, err := createPRForRepo(ctx, branchName, prTitle, prBody, repo, verbose)
	if err != nil {
		_ = switchPRBranch(currentBranch, verbose)
		return "", fmt.Errorf("failed to create PR: %w", err)
	}
	if reporter := updateReporter(ctx); reporter != nil {
		reporter.recordError(emitUpdateEvent(ctx, updateJSONLEvent{Event: "pull_request", Status: "created", URL: prURL}))
	}

	var autoMergeErr error
	if autoMerge {
		autoMergeErr = enablePRAutoMerge(ctx, prURL)
	}
	if err := switchPRBranch(currentBranch, verbose); err != nil {
		return prURL, errors.Join(autoMergeErr, fmt.Errorf("failed to switch back to branch %s: %w", currentBranch, err))
	}
	if autoMergeErr != nil {
		return prURL, autoMergeErr
	}

	prHelpersLog.Printf("Created PR: %s", prURL)
	return prURL, nil
}
