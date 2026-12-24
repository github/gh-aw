// Package maintenance generates repository maintenance and auto-update workflows
// from summaries, independently of workflow compilation.
package maintenance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var maintenanceLog = logger.New("workflow:maintenance_workflow")

func installCLISteps(ctx context.Context, mode actionrefs.ActionMode, version, tag string, resolver actionpins.SHAResolver) []actions.Step {
	if mode == actionrefs.ActionModeDev {
		setup := actions.ActionStep{Uses: actionrefs.CachedPin("actions/setup-go", resolver)}
		setup.Name = "Setup Go"
		setup.SetWith("go-version-file", actions.Literal("go.mod"))
		setup.SetWith("cache", actions.Boolean(true))
		return []actions.Step{setup, actions.RunStep{StepOptions: actions.StepOptions{Name: "Build gh-aw"}, Run: "make build"}}
	}
	if tag == "" {
		tag = version
	}
	install := actions.ActionStep{Uses: resolveActionRef(ctx, actionrefs.GitHubActionsOrgRepo+"/setup-cli", tag, resolver)}
	install.Name = "Install gh-aw"
	install.SetWith("version", actions.Literal(tag))
	return []actions.Step{install}
}

// generateInstallCLISteps generates YAML steps to install or build the gh-aw CLI.
// In dev mode: builds from source using Setup Go + Build gh-aw (./gh-aw binary available)
// In release mode: installs the released CLI via the setup-cli action (gh aw available)
// In action mode: installs the released CLI via the gh-aw-actions/setup-cli action (gh aw available)
// When resolver is non-nil, attempts to resolve the setup-cli action to a SHA-pinned reference.
func generateInstallCLISteps(ctx context.Context, actionMode actionrefs.ActionMode, version string, actionTag string, resolver actionpins.SHAResolver) string {
	if actionMode == actionrefs.ActionModeDev {
		return `      - name: Setup Go
        uses: ` + actionrefs.CachedPin("actions/setup-go", resolver) + `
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
	if actionMode == actionrefs.ActionModeAction {
		actionRepo := actionrefs.GitHubActionsOrgRepo + "/setup-cli"
		ref := resolveActionRef(ctx, actionRepo, cliTag, resolver)
		return `      - name: Install gh-aw
        uses: ` + ref + `
        with:
          version: ` + cliTag + `

`
	}

	// Release mode: use setup-cli action from external gh-aw-actions repository
	actionRepo := actionrefs.GitHubActionsOrgRepo + "/setup-cli"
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
func resolveActionRef(ctx context.Context, actionRepo, tag string, resolver actionpins.SHAResolver) string {
	if resolver != nil && tag != "" && tag != "dev" {
		sha, err := resolver.ResolveSHA(ctx, actionRepo, tag)
		if err != nil {
			maintenanceLog.Printf("Failed to resolve SHA for %s@%s: %v, falling back to tag reference", actionRepo, tag, err)
		} else if sha != "" {
			return actionpins.FormatPinnedActionReference(actionRepo, sha, tag)
		}
	}
	return actionRepo + "@" + tag
}

// getCLICmdPrefix returns the CLI command prefix based on action mode.
// In dev mode: "./gh-aw" (local binary built from source)
// In release mode: "gh aw" (installed via gh extension)
func getCLICmdPrefix(actionMode actionrefs.ActionMode) string {
	if actionMode == actionrefs.ActionModeDev {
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
	output, err := ghcli.RunGH("Fetching default branch...", "api", "/repos/"+slug, "--jq", ".default_branch")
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

type Billing uint8

const (
	NotCopilot Billing = iota
	CopilotOrg
	CopilotOther
)

type Input struct {
	DisplayName, WorkflowID                       string
	DiscussionHours, IssueHours, PullRequestHours int
	ReportNoOp, FailureReportingDisabled          bool
	HasCacheMemory, HasWorkQueue, HasSteering     bool
	Ledgers                                       []memory.LedgerConfig
	SideRepos                                     []SideRepoTarget
	Billing                                       Billing
}

type Options struct {
	GHESCompat      bool
	Workflows       []Input
	WorkQueuePolicy string
	Build           workflowyaml.Build // CLI build used in headers, independent of the action version.
	WorkflowDir     string
	Version         string
	ActionMode      actionrefs.ActionMode
	ActionTag       string
	RepoConfig      *repoconfig.RepoConfig
	RepoSlug        string
	Resolver        actionpins.SHAResolver
	PinWarnings     map[string]bool
	NoLogo          bool
}

const defaultNoOpIssueExpirationHours = 24 * 30

// Generate reports whether maintenance was intentionally
// skipped (disabled or unnecessary), independently of ancillary file errors.
func Generate(ctx context.Context, opts Options) (skipped bool, err error) { //nolint:largefunc // Existing workflow orchestration remains centralized.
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
	setupActionRef := actionrefs.Setup(ctx, actionMode, version, actionTag, resolver, "")
	workQueuePolicy := opts.WorkQueuePolicy

	autoUpdate := GenerateAutoUpdateWorkflowOptions{
		RepoConfig:     repoConfig,
		NoLogo:         opts.NoLogo,
		PinWarnings:    pinWarnings,
		Context:        ctx,
		WorkflowDir:    workflowDir,
		Enabled:        repoConfig != nil && repoConfig.IsAutoUpgradeEnabled(),
		RepoSlug:       repoSlug,
		SetupActionRef: setupActionRef,
		ActionMode:     actionMode,
		Version:        version,
		ActionTag:      actionTag,
		Resolver:       resolver,
		CustomCron:     autoUpgradeCronFrom(repoConfig),
		UpgradeOptions: autoUpgradeOptionsFrom(repoConfig),
	}

	// Respect explicit opt-out from aw.json: maintenance: false
	if repoConfig != nil && repoConfig.MaintenanceDisabled {
		if err := handleMaintenanceDisabled(workflowDataList, workflowDir); err != nil {
			return true, err
		}
		return true, GenerateAutoUpdateWorkflow(opts.Build, autoUpdate)
	}

	// Determine the runs-on value to use for all maintenance jobs.
	const defaultRunsOn = "ubuntu-slim"
	var configuredRunsOn repoconfig.RunsOnValue
	disableLabelTrigger := true // default: disable label-triggered jobs (opt-in)
	var maintenanceConfig *repoconfig.MaintenanceConfig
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
	runsOnValue := workflowyaml.FormatRunsOn(configuredRunsOn, defaultRunsOn)

	// Scan workflows for expires fields and track the minimum expires value
	hasExpires, minExpires, triggerReason := ScanWorkflowsForExpires(workflowDataList, repoConfig)
	compactionLedgers := collectMaintenanceCompactionLedgers(workflowDataList)
	hasWorkQueue := slices.ContainsFunc(workflowDataList, func(input Input) bool { return input.HasWorkQueue })
	hasSteering := slices.ContainsFunc(workflowDataList, func(input Input) bool { return input.HasSteering })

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
			build:            opts.Build,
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

		return true, GenerateAutoUpdateWorkflow(opts.Build, autoUpdate)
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
	copilotOrgBilling := AllCopilotWorkflowsUseOrgBilling(workflowDataList)
	hasCacheMemory := slices.ContainsFunc(workflowDataList, func(input Input) bool { return input.HasCacheMemory })
	issueLabel := ""
	if repoConfig != nil {
		issueLabel = repoConfig.IssueLabel
	}
	content, err := buildMaintenanceWorkflowYAML(ctx, buildMaintenanceWorkflowYAMLOptions{
		build:               opts.Build,
		cronSchedule:        cronSchedule,
		scheduleDesc:        scheduleDesc,
		minExpiresDays:      minExpiresDays,
		runsOnValue:         runsOnValue,
		actionMode:          actionMode,
		version:             version,
		actionTag:           actionTag,
		resolver:            resolver,
		ghes:                opts.GHESCompat || (repoConfig != nil && repoConfig.GHES),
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
		noLogo:              !workflowyaml.IncludeLogo(repoConfig, opts.NoLogo),
		issueLabel:          issueLabel,
	})
	if err != nil {
		return false, fmt.Errorf("failed to finalize maintenance workflow YAML: %w", err)
	}
	content, err = workflowyaml.ApplyArtifactRetention(content, repoConfig)
	if err != nil {
		return false, fmt.Errorf("failed to configure maintenance artifact retention: %w", err)
	}
	if repoConfig != nil {
		content, err = actionrefs.MapPinnedUsesInYAML(content, repoConfig.ActionPins, repoConfig.ActionPinPrefixes, pinWarnings, resolver)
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
		build:            opts.Build,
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

	return false, GenerateAutoUpdateWorkflow(opts.Build, autoUpdate)
}

// autoUpgradeCronFrom returns the custom cron expression from the repo config,
// or an empty string if the config is nil or no custom cron is set.
func autoUpgradeCronFrom(cfg *repoconfig.RepoConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.AutoUpgradeCron
}

func autoUpgradeOptionsFrom(cfg *repoconfig.RepoConfig) []string {
	if cfg == nil {
		return nil
	}
	return cfg.AutoUpgradeOptions
}

// handleMaintenanceDisabled handles the case where maintenance is disabled in repo config.
// It warns about workflows that use expires and deletes any existing maintenance workflow.
func handleMaintenanceDisabled(workflowDataList []Input, workflowDir string) error {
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

// AllCopilotWorkflowsUseOrgBilling reports whether all Copilot-engine workflows
// in the list have copilot-requests: write set. This indicates org billing mode,
// where the GITHUB_TOKEN is used for Copilot authentication and the
// COPILOT_GITHUB_TOKEN secret is not required.
// Returns false if no Copilot workflows are found (billing mode is indeterminate)
// or if any Copilot workflow does not have copilot-requests: write set.
func AllCopilotWorkflowsUseOrgBilling(workflowDataList []Input) bool {
	found := false
	for _, input := range workflowDataList {
		switch input.Billing {
		case CopilotOther:
			return false
		case CopilotOrg:
			found = true
		case NotCopilot:
			continue
		}
	}
	return found
}

// ScanWorkflowsForExpires checks all workflow data for expires fields and returns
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
func ScanWorkflowsForExpires(workflowDataList []Input, repoConfig *repoconfig.RepoConfig) (bool, int, string) {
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
	if repoConfig.IsActionFailureIssueExpiresExplicit() && slices.ContainsFunc(workflowDataList, func(input Input) bool { return !input.FailureReportingDisabled }) {
		hasExpires = true
		expires := repoConfig.ActionFailureIssueExpiresHours()
		setTriggerReason(fmt.Sprintf("maintenance.action_failure_issue_expires=%dh is explicitly configured in %s", expires, repoconfig.RepoConfigFileName))
		maintenanceLog.Printf("Repo config explicitly sets action_failure_issue_expires to %d hours", expires)
		if minExpires == 0 || expires < minExpires {
			minExpires = expires
		}
	}

	return hasExpires, minExpires, triggerReason
}

var tokenLog = logger.New("workflow:github_token")

// getEffectiveMaintenanceGitHubToken returns the configured GitHub token secret
// expression to use for maintenance compile-workflows operations.
//
// No fallback chain is applied here. Maintenance compile PR mode must use the
// explicitly configured secret so the generated workflow does not silently fall
// back to a token without permission to write workflow files.
func getEffectiveMaintenanceGitHubToken(secretName string) string {
	secretName = strings.TrimSpace(secretName)
	if secretName == "" {
		tokenLog.Print("No maintenance compile GitHub token secret configured")
		return ""
	}
	tokenLog.Printf("Using configured maintenance compile GitHub token secret %q", secretName)
	return conditions.WrapExpression("secrets." + secretName)
}
