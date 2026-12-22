package workflow

import (
	"context"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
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
	PinWarnings       map[string]bool
	NoLogo            bool
}

// GenerateMaintenanceWorkflow adapts compiled workflows to maintenance inputs.
// Keep lock-file edits here, even if a subsequent side-repo or auto-update write fails.
func GenerateMaintenanceWorkflow(ctx context.Context, opts GenerateMaintenanceWorkflowOptions) error {
	workflows := summarizeMaintenance(opts.WorkflowDataList)
	skipped, err := generateMaintenanceWorkflow(ctx, maintenanceOptions{
		GHESCompat:        opts.GHESCompat,
		Workflows:         workflows,
		WorkQueuePolicies: opts.WorkQueuePolicies,
		WorkflowDir:       opts.WorkflowDir,
		Version:           opts.Version,
		ActionMode:        opts.ActionMode,
		ActionTag:         opts.ActionTag,
		RepoConfig:        opts.RepoConfig,
		RepoSlug:          opts.RepoSlug,
		Resolver:          opts.Resolver,
		PinWarnings:       opts.PinWarnings,
		NoLogo:            opts.NoLogo,
	})
	if skipped {
		disableDefaultActionFailureExpiryMarkers(workflows, opts.WorkflowDir)
	}
	return err
}

func summarizeMaintenance(list []*WorkflowData) []maintenanceInput {
	inputs := make([]maintenanceInput, 0, len(list))
	for _, data := range list {
		if data == nil {
			continue
		}
		tools := data.EffectiveTools()
		input := maintenanceInput{
			DisplayName:    data.DisplayName,
			WorkflowID:     data.WorkflowID,
			HasWorkQueue:   tools.WorkQueue.RequiresMaintenance(),
			HasSteering:    isSteeringIssueEnabled(data),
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
		if engine := ResolveEngineID(data); engine == "" || engine == string(constants.CopilotEngine) {
			input.Billing = copilotOther
			if hasCopilotRequestsWritePermission(data) {
				input.Billing = copilotOrg
			}
		}
		inputs = append(inputs, input)
	}
	return inputs
}
