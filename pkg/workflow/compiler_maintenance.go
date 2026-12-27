package workflow

import (
	"context"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/maintenance"
)

// GenerateMaintenanceWorkflowOptions configures a maintenance workflow generation run.
type GenerateMaintenanceWorkflowOptions struct {
	GHESCompat        bool
	WorkflowDataList  []*WorkflowData
	WorkQueuePolicies WorkQueuePolicies
	WorkflowDir       string
	Version           string
	ActionMode        ActionMode
	ActionTag         string
	RepoConfig        *RepoConfig
	RepoSlug          string
	Resolver          SHAResolver
	PinWarnings       map[string]struct{}
	NoLogo            bool
}

// GenerateMaintenanceWorkflow adapts compiled workflows to maintenance inputs.
// Keep lock-file edits here, even if a subsequent side-repo or auto-update write fails.
func GenerateMaintenanceWorkflow(ctx context.Context, opts GenerateMaintenanceWorkflowOptions) error {
	workflows := summarizeMaintenance(opts.WorkflowDataList)
	skipped, err := maintenance.Generate(ctx, maintenance.Options{
		GHESCompat:      opts.GHESCompat,
		Workflows:       workflows,
		WorkQueuePolicy: opts.WorkQueuePolicies.repositoryPolicyJSON(),
		Build:           defaultCompilerBuild().headerBuild(),
		WorkflowDir:     opts.WorkflowDir,
		Version:         opts.Version,
		ActionMode:      opts.ActionMode,
		ActionTag:       opts.ActionTag,
		RepoConfig:      opts.RepoConfig,
		RepoSlug:        opts.RepoSlug,
		Resolver:        opts.Resolver,
		PinWarnings:     opts.PinWarnings,
		NoLogo:          opts.NoLogo,
	})
	if skipped {
		disableDefaultActionFailureExpiryMarkers(workflows, opts.WorkflowDir)
	}
	return err
}

func summarizeMaintenance(list []*WorkflowData) []maintenance.Input {
	inputs := make([]maintenance.Input, 0, len(list))
	for _, data := range list {
		if data == nil {
			continue
		}
		tools := data.EffectiveTools()
		input := maintenance.Input{
			DisplayName:    data.DisplayName,
			WorkflowID:     data.WorkflowID,
			HasWorkQueue:   tools.WorkQueue.RequiresMaintenance(),
			HasSteering:    isSteeringIssueEnabled(data.SafeOutputs),
			HasCacheMemory: tools.Memory.Cache != nil && len(tools.Memory.Cache.Caches) > 0,
			Ledgers:        tools.Memory.Ledger.CompactionEnabledLedgers(),
		}
		if outputs := data.SafeOutputs; outputs != nil {
			if outputs.CreateIssues != nil {
				input.IssueHours = outputs.CreateIssues.Expires
			}
			if outputs.CreateDiscussions != nil {
				input.DiscussionHours = outputs.CreateDiscussions.Expires
			}
			if outputs.CreatePullRequests != nil {
				input.PullRequestHours = outputs.CreatePullRequests.Expires
			}
			input.FailureReportingDisabled = outputs.ReportFailureAsIssue != nil && outputs.ReportFailureAsIssue.String() == "false"
			input.ReportNoOp = outputs.NoOp != nil && !outputs.NoOp.Implicit && isNoOpReportAsIssueEnabled(outputs.NoOp.ReportAsIssue)
		}
		for _, entry := range data.Checkout.Entries {
			if entry.Current && entry.Repository != "" && !strings.Contains(entry.Repository, "${{") {
				input.SideRepos = append(input.SideRepos, SideRepoTarget{
					Repository: entry.Repository, GitHubToken: entry.GitHubToken, GitHubApp: entry.GitHubApp,
				})
			}
		}
		if engine := engineConfigID(data.Engine); engine == "" || engine == string(constants.CopilotEngine) {
			input.Billing = maintenance.CopilotOther
			if hasCopilotRequestsWritePermission(workflowEngineSettings(data)) {
				input.Billing = maintenance.CopilotOrg
			}
		}
		inputs = append(inputs, input)
	}
	return inputs
}

func isNoOpReportAsIssueEnabled(reportAsIssue *string) bool {
	return reportAsIssue == nil || !strings.EqualFold(strings.TrimSpace(*reportAsIssue), "false")
}

type GenerateAutoUpdateWorkflowOptions = maintenance.GenerateAutoUpdateWorkflowOptions
type SideRepoTarget = maintenance.SideRepoTarget

func FetchDefaultBranch(slug string) string {
	return maintenance.FetchDefaultBranch(slug)
}

const AutoUpdateWorkflowFileName = maintenance.AutoUpdateWorkflowFileName

func GenerateAutoUpdateWorkflow(opts GenerateAutoUpdateWorkflowOptions) error {
	return maintenance.GenerateAutoUpdateWorkflow(defaultCompilerBuild().headerBuild(), opts)
}
