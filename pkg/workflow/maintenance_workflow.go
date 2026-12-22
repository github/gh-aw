package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
)

var maintenanceLog = logger.New("workflow:maintenance_workflow")

// generateInstallCLISteps generates YAML steps to install or build the gh-aw CLI.
// In dev mode: builds from source using Setup Go + Build gh-aw (./gh-aw binary available)
// In release mode: installs the released CLI via the setup-cli action (gh aw available)
// In action mode: installs the released CLI via the gh-aw-actions/setup-cli action (gh aw available)
// When resolver is non-nil, attempts to resolve the setup-cli action to a SHA-pinned reference.
func generateInstallCLISteps(ctx context.Context, actionMode ActionMode, version string, actionTag string, resolver SHAResolver) string {
	if actionMode == ActionModeDev {
		return `      - name: Setup Go
        uses: ` + getActionPin("actions/setup-go") + `
        with:
          go-version-file: go.mod
          cache: true

      - name: Build gh-aw
        run: make build

`
	}

	cliTag := actionTag
	if cliTag == "" {
		cliTag = version
	}

	// Action mode: use setup-cli action from external gh-aw-actions repository
	if actionMode == ActionModeAction {
		actionRepo := GitHubActionsOrgRepo + "/setup-cli"
		ref := resolveActionRef(ctx, actionRepo, cliTag, resolver)
		return `      - name: Install gh-aw
        uses: ` + ref + `
        with:
          version: ` + cliTag + `

`
	}

	// Release mode: use setup-cli action from external gh-aw-actions repository
	actionRepo := GitHubActionsOrgRepo + "/setup-cli"
	ref := resolveActionRef(ctx, actionRepo, cliTag, resolver)
	return `      - name: Install gh-aw
        uses: ` + ref + `
        with:
          version: ` + cliTag + `

`
}

// resolveActionRef attempts to resolve an action repo@tag to a SHA-pinned reference
// using the provided resolver. If the resolver is nil or resolution fails, it returns
// the tag-based reference (repo@tag).
func resolveActionRef(ctx context.Context, actionRepo, tag string, resolver SHAResolver) string {
	if resolver != nil && tag != "" && tag != "dev" {
		sha, err := resolver.ResolveSHA(ctx, actionRepo, tag)
		if err != nil {
			maintenanceLog.Printf("Failed to resolve SHA for %s@%s: %v, falling back to tag reference", actionRepo, tag, err)
		} else if sha != "" {
			return formatActionReference(actionRepo, sha, tag)
		}
	}
	return actionRepo + "@" + tag
}

// getCLICmdPrefix returns the CLI command prefix based on action mode.
// In dev mode: "./gh-aw" (local binary built from source)
// In release mode: "gh aw" (installed via gh extension)
func getCLICmdPrefix(actionMode ActionMode) string {
	if actionMode == ActionModeDev {
		return "./gh-aw"
	}
	return "gh aw"
}

// FetchDefaultBranch queries the GitHub API to determine the default branch of the
// given repository slug (owner/repo). Returns "main" as a fallback when the slug is
// empty, not in owner/repo format, or when the API call fails.
func FetchDefaultBranch(slug string) string {
	const fallback = "main"
	if slug == "" || strings.Count(slug, "/") != 1 {
		maintenanceLog.Printf("No valid repository slug, using default branch fallback: %s", fallback)
		return fallback
	}
	maintenanceLog.Printf("Fetching default branch for repository: %s", slug)
	output, err := RunGH("Fetching default branch...", "api", "/repos/"+slug, "--jq", ".default_branch")
	if err != nil {
		maintenanceLog.Printf("Failed to fetch default branch for %s: %v, falling back to %s", slug, err, fallback)
		return fallback
	}
	branch := strings.TrimSpace(string(output))
	if branch == "" {
		maintenanceLog.Printf("Empty default branch response for %s, falling back to %s", slug, fallback)
		return fallback
	}
	maintenanceLog.Printf("Default branch for %s: %s", slug, branch)
	return branch
}

type maintenanceBilling uint8

const (
	notCopilot maintenanceBilling = iota
	copilotOrg
	copilotOther
)

type maintenanceInput struct {
	DisplayName, WorkflowID                       string
	DiscussionHours, IssueHours, PullRequestHours int
	ReportNoOp, FailureReportingDisabled          bool
	HasCacheMemory, HasWorkQueue, HasSteering     bool
	Ledgers                                       []LedgerConfig
	SideRepos                                     []SideRepoTarget
	Billing                                       maintenanceBilling
}

type maintenanceOptions struct {
	Workflows         []maintenanceInput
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

const defaultNoOpIssueExpirationHours = 24 * 30

func isNoOpReportAsIssueEnabled(reportAsIssue *string) bool {
	return reportAsIssue == nil || !strings.EqualFold(strings.TrimSpace(*reportAsIssue), "false")
}

// generateMaintenanceWorkflow reports whether maintenance was intentionally
// skipped (disabled or unnecessary), independently of ancillary file errors.
func generateMaintenanceWorkflow(ctx context.Context, opts maintenanceOptions) (skipped bool, err error) { //nolint:largefunc // Existing workflow orchestration remains centralized.
	workflowDataList := opts.Workflows
	pinWarnings := opts.PinWarnings
	if pinWarnings == nil {
		pinWarnings = make(map[string]bool) //nolint:seenmapbool // PinContext.Warnings requires map[string]bool for shared deduplication.
	}
	workflowDir := opts.WorkflowDir
	version := opts.Version
	actionMode := opts.ActionMode
	actionTag := opts.ActionTag
	repoConfig := opts.RepoConfig
	repoSlug := opts.RepoSlug
	maintenanceLog.Print("Checking if maintenance workflow is needed")

	// Compute the resolver and setup action reference early — needed in all code
	// paths including the maintenance-disabled early-exit path.
	resolver := opts.Resolver
	setupActionRef := ResolveSetupActionReference(ctx, actionMode, version, actionTag, resolver)
	githubScriptPin := getCachedActionPinFromResolver("actions/github-script", resolver)
	workQueuePolicy := opts.WorkQueuePolicies.repositoryPolicyJSON()

	// Respect explicit opt-out from aw.json: maintenance: false
	if repoConfig != nil && repoConfig.MaintenanceDisabled {
		if err := handleMaintenanceDisabled(workflowDataList, workflowDir); err != nil {
			return true, err
		}
		return true, GenerateAutoUpdateWorkflow(GenerateAutoUpdateWorkflowOptions{
			RepoConfig:      repoConfig,
			NoLogo:          opts.NoLogo,
			PinWarnings:     pinWarnings,
			Context:         ctx,
			WorkflowDir:     workflowDir,
			Enabled:         repoConfig.IsAutoUpgradeEnabled(),
			RepoSlug:        repoSlug,
			SetupActionRef:  setupActionRef,
			GitHubScriptPin: githubScriptPin,
			ActionMode:      actionMode,
			Version:         version,
			ActionTag:       actionTag,
			Resolver:        resolver,
			CustomCron:      autoUpgradeCronFrom(repoConfig),
			UpgradeOptions:  autoUpgradeOptionsFrom(repoConfig),
		})
	}

	// Determine the runs-on value to use for all maintenance jobs.
	const defaultRunsOn = "ubuntu-slim"
	var configuredRunsOn RunsOnValue
	disableLabelTrigger := true // default: disable label-triggered jobs (opt-in)
	var maintenanceConfig *MaintenanceConfig
	var compileGitHubTokenSecret string
	enableCompileCreatePullRequest := false
	if repoConfig != nil && repoConfig.Maintenance != nil {
		maintenanceConfig = repoConfig.Maintenance
		configuredRunsOn = maintenanceConfig.RunsOn
		disableLabelTrigger = !maintenanceConfig.IsLabelTriggerEnabled()
		if maintenanceConfig.Compile != nil {
			compileGitHubTokenSecret = maintenanceConfig.Compile.CreatePullRequestGitHubToken
			enableCompileCreatePullRequest = strings.TrimSpace(compileGitHubTokenSecret) != ""
		}
	}
	runsOnValue := FormatRunsOn(configuredRunsOn, defaultRunsOn)

	// Scan workflows for expires fields and track the minimum expires value
	hasExpires, minExpires, triggerReason := scanWorkflowsForExpires(workflowDataList, repoConfig)
	compactionLedgers := collectMaintenanceCompactionLedgers(workflowDataList)
	hasWorkQueue := slices.ContainsFunc(workflowDataList, func(input maintenanceInput) bool { return input.HasWorkQueue })
	hasSteering := slices.ContainsFunc(workflowDataList, func(input maintenanceInput) bool { return input.HasSteering })

	if !hasExpires && len(compactionLedgers) == 0 && !hasWorkQueue && !hasSteering {
		maintenanceLog.Print("No workflows require scheduled maintenance, skipping maintenance workflow generation")

		// Delete existing maintenance workflow file if it exists (no expires means no need for maintenance)
		maintenanceFile := filepath.Join(workflowDir, "agentics-maintenance.yml")
		if _, err := os.Stat(maintenanceFile); err == nil {
			maintenanceLog.Printf("Deleting existing maintenance workflow: %s", maintenanceFile)
			if err := os.Remove(maintenanceFile); err != nil {
				return true, fmt.Errorf("failed to delete maintenance workflow: %w", err)
			}
			maintenanceLog.Print("Maintenance workflow deleted successfully")
		}

		// Even without expires, side-repo targets still need maintenance workflows
		// for safe_outputs, create_labels, and validate operations.
		if err := generateAllSideRepoMaintenanceWorkflows(ctx, generateAllSideRepoMaintenanceWorkflowsOptions{
			workflowDataList: workflowDataList,
			pinWarnings:      pinWarnings,
			repoConfig:       repoConfig,
			noLogo:           opts.NoLogo,
			workflowDir:      workflowDir,
			version:          version,
			actionMode:       actionMode,
			actionTag:        actionTag,
			runsOnValue:      runsOnValue,
			resolver:         resolver,
			hasExpires:       false,
			minExpiresDays:   0,
		}); err != nil {
			return true, err
		}

		return true, GenerateAutoUpdateWorkflow(GenerateAutoUpdateWorkflowOptions{
			RepoConfig:      repoConfig,
			NoLogo:          opts.NoLogo,
			PinWarnings:     pinWarnings,
			Context:         ctx,
			WorkflowDir:     workflowDir,
			Enabled:         repoConfig != nil && repoConfig.IsAutoUpgradeEnabled(),
			RepoSlug:        repoSlug,
			SetupActionRef:  setupActionRef,
			GitHubScriptPin: githubScriptPin,
			ActionMode:      actionMode,
			Version:         version,
			ActionTag:       actionTag,
			Resolver:        resolver,
			CustomCron:      autoUpgradeCronFrom(repoConfig),
			UpgradeOptions:  autoUpgradeOptionsFrom(repoConfig),
		})
	}

	if triggerReason == "" {
		if hasWorkQueue {
			triggerReason = "work queue maintenance"
		} else if hasSteering {
			triggerReason = "steering issue cleanup"
		} else {
			triggerReason = fmt.Sprintf("%d compaction-enabled ledger(s)", len(compactionLedgers))
		}
	}
	maintenanceLog.Printf("Maintenance workflow generation triggered: %s", triggerReason)
	maintenanceLog.Printf("Generating maintenance workflow for expired discussions, issues, and pull requests (minimum expires: %d hours)", minExpires)

	// Convert hours to days for cron schedule generation
	minExpiresDays := minExpires / 24
	if minExpires%24 > 0 {
		minExpiresDays++ // Round up partial days
	}

	// Generate cron schedule based on minimum expires value. Without expiring safe outputs,
	// ledger compaction needs daily maintenance (ledgers default to a daily schedule and the
	// compaction plan job no-ops when a ledger is not yet due). In generateMaintenanceCron,
	// any minExpiresDays > 4 maps to a daily schedule ("37 0 * * *", "Daily").
	cronDays := minExpiresDays
	if !hasExpires {
		cronDays = 7 // maps to daily in generateMaintenanceCron (> 4 days)
	}
	cronSchedule, scheduleDesc := generateMaintenanceCron(cronDays)
	maintenanceLog.Printf("Maintenance schedule: %s (%s)", cronSchedule, scheduleDesc)

	// Fetch the default branch for the push trigger (dev mode only)
	// Resolved here to avoid passing it through multiple layers; empty slug falls back to "main"
	defaultBranch := FetchDefaultBranch(repoSlug)

	// Generate the YAML content for the maintenance workflow
	maintenanceLog.Printf(
		"Maintenance compile configuration: createPullRequest=%v tokenSecretConfigured=%v",
		enableCompileCreatePullRequest,
		strings.TrimSpace(compileGitHubTokenSecret) != "",
	)
	copilotOrgBilling := allCopilotWorkflowsUseOrgBilling(workflowDataList)
	hasCacheMemory := slices.ContainsFunc(workflowDataList, func(input maintenanceInput) bool { return input.HasCacheMemory })
	issueLabel := ""
	if repoConfig != nil {
		issueLabel = repoConfig.IssueLabel
	}
	content, err := buildMaintenanceWorkflowYAML(ctx, buildMaintenanceWorkflowYAMLOptions{
		cronSchedule:        cronSchedule,
		scheduleDesc:        scheduleDesc,
		minExpiresDays:      minExpiresDays,
		runsOnValue:         runsOnValue,
		actionMode:          actionMode,
		version:             version,
		actionTag:           actionTag,
		resolver:            resolver,
		configuredRunsOn:    configuredRunsOn,
		defaultBranch:       defaultBranch,
		disableLabelTrigger: disableLabelTrigger,
		maintenanceConfig:   maintenanceConfig,
		compileGitHubToken:  getEffectiveMaintenanceGitHubToken(compileGitHubTokenSecret),
		createCompilePR:     enableCompileCreatePullRequest,
		copilotOrgBilling:   copilotOrgBilling,
		compactionLedgers:   compactionLedgers,
		hasWorkQueue:        hasWorkQueue,
		workQueuePolicy:     workQueuePolicy,
		hasCacheMemory:      hasCacheMemory,
		hasSteering:         hasSteering,
		noLogo:              !shouldIncludeLockFileLogo(repoConfig, opts.NoLogo),
		issueLabel:          issueLabel,
	})
	if err != nil {
		return false, fmt.Errorf("failed to finalize maintenance workflow YAML: %w", err)
	}
	content, err = applyArtifactRetention(content, repoConfig)
	if err != nil {
		return false, fmt.Errorf("failed to configure maintenance artifact retention: %w", err)
	}
	if repoConfig != nil {
		content, err = mapPinnedUsesInYAML(content, repoConfig.ActionPins, repoConfig.ActionPinPrefixes, pinWarnings, resolver)
		if err != nil {
			return false, err
		}
	}

	// Write the maintenance workflow file
	maintenanceFile := filepath.Join(workflowDir, "agentics-maintenance.yml")
	maintenanceLog.Printf("Writing maintenance workflow to %s", maintenanceFile)

	if err := fileutil.EnsureParentDir(maintenanceFile, constants.DirPermPublic); err != nil {
		return false, fmt.Errorf("failed to create maintenance workflow directory: %w", err)
	}
	if err := os.WriteFile(maintenanceFile, []byte(content), constants.FilePermPublic); err != nil {
		return false, fmt.Errorf("failed to write maintenance workflow: %w", err)
	}

	maintenanceLog.Print("Maintenance workflow generated successfully")

	// Generate side-repo maintenance workflows for any SideRepoOps targets detected.
	if err := generateAllSideRepoMaintenanceWorkflows(ctx, generateAllSideRepoMaintenanceWorkflowsOptions{
		workflowDataList: workflowDataList,
		pinWarnings:      pinWarnings,
		repoConfig:       repoConfig,
		noLogo:           opts.NoLogo,
		workflowDir:      workflowDir,
		version:          version,
		actionMode:       actionMode,
		actionTag:        actionTag,
		runsOnValue:      runsOnValue,
		resolver:         resolver,
		hasExpires:       hasExpires,
		minExpiresDays:   minExpiresDays,
	}); err != nil {
		return false, err
	}

	return false, GenerateAutoUpdateWorkflow(GenerateAutoUpdateWorkflowOptions{
		RepoConfig:      repoConfig,
		NoLogo:          opts.NoLogo,
		PinWarnings:     pinWarnings,
		Context:         ctx,
		WorkflowDir:     workflowDir,
		Enabled:         repoConfig != nil && repoConfig.IsAutoUpgradeEnabled(),
		RepoSlug:        repoSlug,
		SetupActionRef:  setupActionRef,
		GitHubScriptPin: githubScriptPin,
		ActionMode:      actionMode,
		Version:         version,
		ActionTag:       actionTag,
		Resolver:        resolver,
		CustomCron:      autoUpgradeCronFrom(repoConfig),
		UpgradeOptions:  autoUpgradeOptionsFrom(repoConfig),
	})
}

// autoUpgradeCronFrom returns the custom cron expression from the repo config,
// or an empty string if the config is nil or no custom cron is set.
func autoUpgradeCronFrom(cfg *RepoConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.AutoUpgradeCron
}

func autoUpgradeOptionsFrom(cfg *RepoConfig) []string {
	if cfg == nil {
		return nil
	}
	return cfg.AutoUpgradeOptions
}

// handleMaintenanceDisabled handles the case where maintenance is disabled in repo config.
// It warns about workflows that use expires and deletes any existing maintenance workflow.
func handleMaintenanceDisabled(workflowDataList []maintenanceInput, workflowDir string) error {
	maintenanceLog.Print("Maintenance disabled via repo config, skipping generation")

	// Warn if any workflow uses expires — those features rely on maintenance
	// and will silently become no-ops when it is disabled.
	for _, workflowData := range workflowDataList {
		usesExpires := workflowData.DiscussionHours > 0 || workflowData.IssueHours > 0 || workflowData.PullRequestHours > 0
		if usesExpires {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(
				fmt.Sprintf("Workflow '%s' uses the 'expires' field but maintenance is disabled in aw.json. "+
					"Expiration will not run until maintenance is re-enabled.", workflowData.DisplayName)))
		}
	}

	// Ledger compaction is owned by maintenance; without it ledgers grow until they reach shard limits.
	for _, ledger := range collectMaintenanceCompactionLedgers(workflowDataList) {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(
			fmt.Sprintf("Ledger '%s' has compaction enabled but maintenance is disabled in aw.json. "+
				"Ledger compaction will not run until maintenance is re-enabled.", ledger.Name)))
	}

	maintenanceFile := filepath.Join(workflowDir, "agentics-maintenance.yml")
	if _, err := os.Stat(maintenanceFile); err == nil {
		maintenanceLog.Printf("Deleting existing maintenance workflow: %s", maintenanceFile)
		if err := os.Remove(maintenanceFile); err != nil {
			return fmt.Errorf("failed to delete maintenance workflow: %w", err)
		}
	}
	return nil
}

// allCopilotWorkflowsUseOrgBilling reports whether all Copilot-engine workflows
// in the list have copilot-requests: write set. This indicates org billing mode,
// where the GITHUB_TOKEN is used for Copilot authentication and the
// COPILOT_GITHUB_TOKEN secret is not required.
// Returns false if no Copilot workflows are found (billing mode is indeterminate)
// or if any Copilot workflow does not have copilot-requests: write set.
func allCopilotWorkflowsUseOrgBilling(workflowDataList []maintenanceInput) bool {
	found := false
	for _, input := range workflowDataList {
		switch input.Billing {
		case copilotOther:
			return false
		case copilotOrg:
			found = true
		case notCopilot:
			continue
		}
	}
	return found
}

// scanWorkflowsForExpires checks all workflow data for expires fields and returns
// whether any expires fields are set, the minimum expires value in hours, and the
// first reason that triggered maintenance workflow generation.
//
// repoConfig may be nil. When maintenance.action_failure_issue_expires is
// explicitly configured in aw.json, it is treated as an opt-in trigger for
// maintenance workflow generation (see IsActionFailureIssueExpiresExplicit).
// The implicit 168-hour default is intentionally excluded from this scan:
// since safe-outputs.report-failure-as-issue defaults to true, treating the
// implicit default as an always-on trigger would force agentics-maintenance.yml
// into essentially every repository with a gh-aw workflow.
func scanWorkflowsForExpires(workflowDataList []maintenanceInput, repoConfig *RepoConfig) (bool, int, string) {
	hasExpires := false
	minExpires := 0 // Track minimum expires value in hours
	triggerReason := ""

	setTriggerReason := func(reason string) {
		if triggerReason == "" {
			triggerReason = reason
			maintenanceLog.Printf("Maintenance workflow became required: %s", reason)
		}
	}

	for _, workflowData := range workflowDataList {
		for _, expiry := range []struct {
			kind  string
			hours int
		}{
			{"discussions", workflowData.DiscussionHours},
			{"issues", workflowData.IssueHours},
			{"pull_requests", workflowData.PullRequestHours},
		} {
			if expiry.hours > 0 {
				hasExpires = true
				setTriggerReason(fmt.Sprintf("workflow %q sets safe_outputs.create_%s.expires=%dh", workflowData.DisplayName, expiry.kind, expiry.hours))
				maintenanceLog.Printf("Workflow %s has expires field set to %d hours for %s", workflowData.DisplayName, expiry.hours, strings.ReplaceAll(expiry.kind, "_", " "))
				if minExpires == 0 || expiry.hours < minExpires {
					minExpires = expiry.hours
				}
			}
		}
		if workflowData.ReportNoOp {
			hasExpires = true
			setTriggerReason(fmt.Sprintf("workflow %q enables no-op issue reporting (default expiration %dh)", workflowData.DisplayName, defaultNoOpIssueExpirationHours))
			maintenanceLog.Printf("Workflow %s has no-op report-as-issue enabled, using %d-hour no-op issue expiration", workflowData.DisplayName, defaultNoOpIssueExpirationHours)
			if minExpires == 0 || defaultNoOpIssueExpirationHours < minExpires {
				minExpires = defaultNoOpIssueExpirationHours
			}
		}
	}

	// Check for an explicitly configured action-failure issue expiry. Unlike the
	// implicit 168-hour default, an explicit value is an opt-in and should both
	// trigger maintenance workflow generation and participate in the minimum
	// expires calculation, but only when some workflow could actually create
	// action-failure issues (report-failure-as-issue defaults to true).
	if repoConfig.IsActionFailureIssueExpiresExplicit() && slices.ContainsFunc(workflowDataList, func(input maintenanceInput) bool { return !input.FailureReportingDisabled }) {
		hasExpires = true
		expires := repoConfig.ActionFailureIssueExpiresHours()
		setTriggerReason(fmt.Sprintf("maintenance.action_failure_issue_expires=%dh is explicitly configured in %s", expires, RepoConfigFileName))
		maintenanceLog.Printf("Repo config explicitly sets action_failure_issue_expires to %d hours", expires)
		if minExpires == 0 || expires < minExpires {
			minExpires = expires
		}
	}

	return hasExpires, minExpires, triggerReason
}
