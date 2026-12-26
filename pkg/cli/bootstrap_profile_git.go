package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var bootstrapGitLog = logger.New("cli:bootstrap_profile_git")

func runBootstrapCommitAndPushAction(ctx context.Context, repoDir string, action repositoryPackageBootstrapAction) error {
	bootstrapGitLog.Printf("Running commit-and-push action: repoDir=%q", repoDir)
	if repoDir == "" {
		bootstrapGitLog.Print("Rejecting commit-and-push: no local checkout directory provided")
		return errors.New("bootstrap commit-and-push requires a local checkout directory. Example: rerun from a git checkout and then rerun gh aw add from that checkout")
	}

	pending, err := bootstrapRepoHasPendingChanges(ctx, repoDir)
	if err != nil {
		return err
	}
	if !pending {
		bootstrapGitLog.Print("Skipping commit-and-push: local checkout is already clean")
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping commit and push because the local checkout is already clean."))
		return nil
	}

	if _, err := runBootstrapGitCommand(ctx, repoDir, "add", "-A"); err != nil {
		return err
	}
	if _, err := runBootstrapGitCommand(ctx, repoDir, "commit", "-m", action.Message); err != nil {
		return err
	}
	branch, err := getCurrentBranchIn(repoDir)
	if err != nil {
		return fmt.Errorf("failed to determine current branch for bootstrap commit-and-push: %w", err)
	}
	bootstrapGitLog.Printf("Pushing bootstrap changes to origin: branch=%s", branch)
	if _, err := runBootstrapGitCommand(ctx, repoDir, "push", "-u", "origin", branch); err != nil {
		return err
	}

	bootstrapGitLog.Print("Committed and pushed bootstrap changes successfully")
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Committed and pushed bootstrap changes"))
	return nil
}

func bootstrapRepoHasPendingChanges(ctx context.Context, repoDir string) (bool, error) {
	bootstrapGitLog.Printf("Checking pending changes in %s: git status --porcelain", repoDir)
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = repoDir
	// Read stdout separately: only the porcelain entries decide whether there is
	// anything to commit, and git may print warnings on stderr even on a clean tree.
	stdout, stderr, err := runCommandSeparateStreams(cmd)
	if err != nil {
		diagnostics := strings.TrimSpace(string(combineDiagnostics(stdout, stderr)))
		return false, fmt.Errorf("failed to run git status --porcelain in %s: %w\n%s", repoDir, err, diagnostics)
	}
	return strings.TrimSpace(string(stdout)) != "", nil
}

func runBootstrapGitCommand(ctx context.Context, repoDir string, args ...string) ([]byte, error) {
	bootstrapGitLog.Printf("Running git command in %s: git %s", repoDir, strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		return output, fmt.Errorf("failed to run git %s in %s: %w\n%s", strings.Join(args, " "), repoDir, err, strings.TrimSpace(string(output)))
	}
	return output, nil
}
