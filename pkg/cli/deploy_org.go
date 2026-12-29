package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var deployOrgLog = logger.New("cli:deploy_org")

var searchOrgDeployReposFn = searchOrgLockWorkflowRepos
var listSplitTargets = listOrgRolloutRepos
var runDeployForTargetRepoFn = runDeploy

func runDeployForOrg(ctx context.Context, org string, repoGlobs []string, workflows []string, addOpts AddOptions, coolDown time.Duration, yes, dryRun, verbose bool) error {
	deployOrgLog.Printf("Running org deploy: org=%s, globs=%d, workflows=%d, coolDown=%s", org, len(repoGlobs), len(workflows), coolDown)
	const createIssue = false
	return runCommandForOrg(ctx, org, repoGlobs, orgRunCallbacks{
		AutoYes: yes,
		SearchFn: func(ctx context.Context, org string, verbose bool) ([]string, error) {
			if len(addOpts.splitDeployments) > 0 {
				// Initial consumers need not have any existing agentic workflows.
				repos, err := listSplitTargets(ctx, org)
				return slices.DeleteFunc(repos, func(repo string) bool {
					return slices.ContainsFunc(addOpts.splitDeployments, func(split *splitDeployment) bool {
						return strings.EqualFold(repo, split.repo)
					})
				}), err
			}
			return searchOrgDeployReposFn(ctx, org, verbose)
		},
		ReportFn: renderOrgDeployReport,
		ApplyFn: func(ctx context.Context, preview orgRepoPreview, v bool) error {
			return runDeployForTargetRepoFn(ctx, preview.Repo, workflows, addOpts, coolDown)
		},
		DiscoveringMsg:  "Discovering repositories in " + org + " with agentic workflows...",
		NoReposMsg:      "No repositories found with agentic workflows",
		ApplyLabel:      "Deploying",
		AllFailApplyMsg: "failed to deploy workflows to any repository",
	}, !dryRun, createIssue, verbose)
}

func renderOrgDeployReport(results []orgRepoPreview, applying bool) {
	deployOrgLog.Printf("Rendering deploy report: repos=%d, applying=%v", len(results), applying)
	if applying {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Repositories selected for deploy (%d):", len(results))))
	} else {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Dry-run preview of selected repositories (individual changes not inspected):"))
	}
	for _, result := range results {
		fmt.Fprintf(os.Stderr, "- %s\n", result.Repo)
	}
}
