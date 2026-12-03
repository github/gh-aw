package workflow

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var maintenanceWorkflowYAMLLog = logger.New("workflow:maintenance_workflow_yaml")

// buildMaintenanceWorkflowYAMLOptions configures the maintenance workflow YAML builder.
type buildMaintenanceWorkflowYAMLOptions struct {
	cronSchedule        string
	scheduleDesc        string
	minExpiresDays      int
	runsOnValue         string
	actionMode          ActionMode
	version             string
	actionTag           string
	resolver            SHAResolver
	configuredRunsOn    RunsOnValue
	defaultBranch       string
	disableLabelTrigger bool
	maintenanceConfig   *MaintenanceConfig
	compileGitHubToken  string
	createCompilePR     bool
	copilotOrgBilling   bool // all Copilot workflows use copilot-requests: write (GITHUB_TOKEN); COPILOT_GITHUB_TOKEN is not required
	compactionLedgers   []LedgerConfig
	hasWorkQueue        bool
	workQueuePolicy     string
	hasCacheMemory      bool
	hasSteering         bool
	noLogo              bool
	issueLabel          string
	// workQueueDispatchers are the generated per-pool dispatcher jobs, each on its own cron.
	workQueueDispatchers []workQueueDispatcher
	// workQueueIssues grants dispatcher jobs issues: write to refresh mirrored task cards and boards.
	workQueueIssues bool
}

// buildMaintenanceWorkflowYAML generates the complete YAML content for the
// agentics-maintenance.yml workflow. It is called by GenerateMaintenanceWorkflow
// after the cron schedule and setup parameters have been resolved.
func buildMaintenanceWorkflowYAML(
	ctx context.Context,
	opts buildMaintenanceWorkflowYAMLOptions,
) (string, error) {
	maintenanceWorkflowYAMLLog.Printf("Building maintenance workflow YAML: actionMode=%s minExpiresDays=%d cronSchedule=%q defaultBranch=%q disableLabelTrigger=%v createCompilePR=%v copilotOrgBilling=%v", opts.actionMode, opts.minExpiresDays, opts.cronSchedule, opts.defaultBranch, opts.disableLabelTrigger, opts.createCompilePR, opts.copilotOrgBilling)
	var pinValidator *maintenanceActionPinValidator
	if opts.resolver != nil {
		pinValidator = &maintenanceActionPinValidator{resolver: opts.resolver}
		opts.resolver = pinValidator
	}
	labelDisableJobEnabled := !opts.disableLabelTrigger && !opts.maintenanceConfig.IsJobDisabled("label_disable_agentic_workflow")
	labelApplySafeOutputsJobEnabled := !opts.disableLabelTrigger && !opts.maintenanceConfig.IsJobDisabled("label_apply_safe_outputs")
	appliedRunURLValue, appliedRunURLDescription := buildMaintenanceAppliedRunURLOutput(opts)
	setupActionRef := ResolveSetupActionReference(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver)

	var yaml strings.Builder
	yaml.WriteString(buildMaintenanceWorkflowHeaderYAML(opts))
	yaml.WriteString(buildMaintenanceWorkflowTriggerYAML(opts, labelDisableJobEnabled, labelApplySafeOutputsJobEnabled, appliedRunURLDescription, appliedRunURLValue))
	yaml.WriteString(buildMaintenanceCloseExpiredJobs(opts, setupActionRef))
	if opts.hasSteering {
		yaml.WriteString(buildMaintenanceCleanupStaleSteeringIssuesJob(opts, setupActionRef))
	}
	if opts.hasCacheMemory {
		yaml.WriteString(buildMaintenanceCleanupCacheJob(opts, setupActionRef))
	}
	yaml.WriteString(buildMaintenanceRunOperationJob(ctx, opts, setupActionRef))
	yaml.WriteString(buildMaintenanceUpdatePRBranchesJob(opts, setupActionRef))
	yaml.WriteString(buildMaintenanceApplySafeOutputsJob(opts, setupActionRef))
	yaml.WriteString(buildMaintenanceCreateLabelsJob(ctx, opts, setupActionRef))
	yaml.WriteString(buildMaintenanceActivityReportJob(ctx, opts, setupActionRef))
	yaml.WriteString(buildMaintenanceForecastReportJob(ctx, opts, setupActionRef))
	yaml.WriteString(buildMaintenanceCloseIssuesJob(opts, setupActionRef))
	yaml.WriteString(buildMaintenanceValidateWorkflowsJob(ctx, opts, setupActionRef))
	labelJobs, err := buildMaintenanceLabelTriggeredJobs(opts, setupActionRef)
	if err != nil {
		return "", err
	}
	yaml.WriteString(labelJobs)
	yaml.WriteString(buildMaintenanceDevOnlyJobs(ctx, opts, setupActionRef))
	ledgerJobs, err := buildMaintenanceLedgerCompactionJobs(opts, setupActionRef)
	if err != nil {
		return "", err
	}
	yaml.WriteString(ledgerJobs)
	if opts.hasWorkQueue {
		yaml.WriteString(buildMaintenanceWorkQueueCompactionJobs(opts, setupActionRef))
	}
	dispatchJobs, err := buildMaintenanceWorkQueueDispatchJobs(opts, setupActionRef)
	if err != nil {
		return "", err
	}
	yaml.WriteString(dispatchJobs)
	if pinValidator != nil && pinValidator.err != nil {
		return "", pinValidator.err
	}
	finalYAML, err := finalizeRunnerTempSafety(yaml.String())
	if err != nil {
		return "", fmt.Errorf("runner temp safety: %w", err)
	}
	return documentPermissionComments(finalYAML, "")
}

func buildMaintenanceAppliedRunURLOutput(opts buildMaintenanceWorkflowYAMLOptions) (string, string) {
	appliedRunURLValue := "${{ jobs.apply_safe_outputs.outputs.run_url }}"
	appliedRunURLDescription := "The run URL that safe outputs were applied from"
	if opts.maintenanceConfig.IsJobDisabled("apply_safe_outputs") {
		appliedRunURLValue = "${{ inputs.run_url }}"
		appliedRunURLDescription = "The run URL that safe outputs were applied from (workflow_call falls back to inputs.run_url when apply_safe_outputs is disabled; other triggers leave this empty)"
	}
	return appliedRunURLValue, appliedRunURLDescription
}

func buildMaintenanceWorkflowHeaderYAML(opts buildMaintenanceWorkflowYAMLOptions) string {
	customInstructions := `This file defines the generated agentic maintenance workflow for this repository.
It runs scheduled cleanup for expiring safe outputs and supports manual maintenance operations.

This workflow is generated automatically when workflows use expiring safe outputs,
when workflows enable steering (safe-outputs.steer), declare compaction-enabled
ledgers (tools.ledger) or work queues, or when repository maintenance features are
enabled in .github/workflows/aw.json.

To disable maintenance workflow generation, set in .github/workflows/aw.json:
  {"maintenance": false}

Agentic maintenance docs:
  https://github.github.com/gh-aw/reference/ephemerals/#manual-maintenance-operations`

	scheduleBasis := "based on minimum expires: " + strconv.Itoa(opts.minExpiresDays) + " days"
	if opts.minExpiresDays <= 0 {
		scheduleBasis = "for queue compaction"
		if opts.hasSteering && !opts.hasWorkQueue && len(opts.compactionLedgers) == 0 {
			scheduleBasis = "for steering issue cleanup"
		}
	}
	return GenerateWorkflowHeader("", "pkg/workflow/maintenance_workflow.go", customInstructions, !opts.noLogo) + `name: Agentic Maintenance

on:
  schedule:
    - cron: "` + opts.cronSchedule + `"  # ` + opts.scheduleDesc + ` (` + scheduleBasis + `)
` + buildMaintenanceWorkQueueDispatchScheduleYAML(opts.workQueueDispatchers)
}

func buildMaintenanceWorkflowTriggerYAML(
	opts buildMaintenanceWorkflowYAMLOptions,
	labelDisableJobEnabled bool,
	labelApplySafeOutputsJobEnabled bool,
	appliedRunURLDescription string,
	appliedRunURLValue string,
) string {
	var yaml strings.Builder
	if opts.actionMode == ActionModeDev {
		maintenanceWorkflowYAMLLog.Printf("Adding dev-mode push trigger for branch %q", opts.defaultBranch)
		yaml.WriteString("  push:\n    branches:\n      - " + opts.defaultBranch + "\n    paths:\n      - '.github/workflows/*.md'\n")
	}
	if labelDisableJobEnabled || labelApplySafeOutputsJobEnabled {
		types := ""
		if labelDisableJobEnabled || labelApplySafeOutputsJobEnabled {
			types = "labeled"
		}
		yaml.WriteString("  issues:\n    types: [" + types + "]\n")
	}
	hasLedgers := len(opts.compactionLedgers) > 0
	yaml.WriteString(buildMaintenanceDispatchInputsYAML(hasLedgers, opts.hasCacheMemory))
	yaml.WriteString(buildMaintenanceWorkflowCallYAML(appliedRunURLDescription, appliedRunURLValue, hasLedgers, opts.hasCacheMemory, opts.maintenanceConfig))
	if opts.issueLabel != "" {
		yaml.WriteString("\nenv:\n  GH_AW_ISSUE_LABEL: " + strconv.Quote(opts.issueLabel) + "\n")
	}
	group := "${{ github.workflow }}-${{ github.repository }}"
	if len(opts.workQueueDispatchers) > 0 {
		// Each dispatcher cron gets its own group so ticks never queue behind, or cancel,
		// pending manual maintenance operations or another pool's tick.
		group += "${{ github.event_name == 'schedule' && github.event.schedule != '" + opts.cronSchedule + "' && format('-work-queue-dispatch-{0}', github.event.schedule) || '' }}"
	}
	yaml.WriteString("\n# Jobs request only the permissions needed for their individual maintenance operations.\npermissions: {}\n\n# Serialize maintenance runs to avoid overlapping writes to repository resources.\nconcurrency:\n  group: " + group + "\n  cancel-in-progress: false\n\njobs:\n")
	return yaml.String()
}

// maintenanceLedgerInputDescription documents the ledger input used by compact_ledger.
const maintenanceLedgerInputDescription = "Ledger name to compact when operation is compact_ledger (empty compacts every due ledger)."

// buildMaintenanceDispatchInputsYAML returns the workflow_dispatch trigger block.
// When compaction-enabled ledgers exist, it adds the compact_ledger operation and a ledger input.
func buildMaintenanceDispatchInputsYAML(hasLedgers, hasCacheMemory bool) string {
	var operationOptions strings.Builder
	for _, operation := range maintenanceOperationNames(hasCacheMemory, hasLedgers) {
		operationOptions.WriteString("          - '" + operation + "'\n")
	}
	ledgerInput := ""
	if hasLedgers {
		ledgerInput = `      ledger:
        description: '` + maintenanceLedgerInputDescription + `'
        required: false
        type: string
        default: ''
`
	}
	return fmt.Sprintf(`  workflow_dispatch:
    inputs:
      operation:
        description: 'Optional maintenance operation to run'
        required: false
        type: choice
        default: '%[1]s'
        options:
          - '%[1]s'
%[2]s      run_url:
        description: 'Run URL or run ID to replay safe outputs from (e.g. https://github.com/owner/repo/actions/runs/12345 or 12345). Required when operation is safe_outputs.'
        required: false
        type: string
        default: ''
%[3]s`, maintenanceNoOperationValue, operationOptions.String(), ledgerInput)
}

// buildMaintenanceWorkflowCallYAML returns the workflow_call trigger block.
func buildMaintenanceWorkflowCallYAML(appliedRunURLDescription, appliedRunURLValue string, hasLedgers, hasCacheMemory bool, config *MaintenanceConfig) string {
	operations := strings.Join(maintenanceOperationNames(hasCacheMemory, hasLedgers), ", ")
	completedOperation := maintenanceCompletedOperationExpression(hasLedgers, hasCacheMemory, config)
	ledgerInput := ""
	if hasLedgers {
		ledgerInput = `      ledger:
        description: '` + maintenanceLedgerInputDescription + `'
        required: false
        type: string
        default: ''
`
	}
	return `  workflow_call:
    inputs:
      operation:
        description: 'Optional maintenance operation to run (` + operations + `)'
        required: false
        type: string
        default: ''
      run_url:
        description: 'Run URL or run ID to replay safe outputs from (e.g. https://github.com/owner/repo/actions/runs/12345 or 12345). Required when operation is safe_outputs.'
        required: false
        type: string
        default: ''
` + ledgerInput + `    outputs:
      operation_completed:
        description: 'The maintenance operation that was completed (empty when none ran or a scheduled job ran)'
        value: ` + completedOperation + `
      applied_run_url:
        description: '` + appliedRunURLDescription + `'
        value: ` + appliedRunURLValue + `
`
}

func maintenanceOperationNames(hasCacheMemory, hasLedgers bool) []string {
	operations := []string{
		"disable",
		"enable",
		"update",
		"upgrade",
		"safe_outputs",
		"create_labels",
		"activity_report",
		"close_agentic_workflows_issues",
	}
	if hasCacheMemory {
		operations = append(operations, "clean_cache_memories")
	}
	operations = append(operations, "update_pull_request_branches", "validate", "forecast")
	if hasLedgers {
		operations = append(operations, maintenanceCompactLedgerOperation)
	}
	return operations
}

func maintenanceCompletedOperationExpression(hasLedgers, hasCacheMemory bool, config *MaintenanceConfig) string {
	enabledOperations := []string{}
	for _, operation := range []struct{ name, job string }{
		{"safe_outputs", "apply_safe_outputs"},
		{"create_labels", "create_labels"},
		{"activity_report", "activity_report"},
		{"close_agentic_workflows_issues", "close_agentic_workflows_issues"},
		{"update_pull_request_branches", "update_pull_request_branches"},
		{"validate", "validate_workflows"},
		{"forecast", "forecast_report"},
	} {
		if !config.IsJobDisabled(operation.job) {
			enabledOperations = append(enabledOperations, "inputs.operation == '"+operation.name+"'")
		}
	}
	if hasCacheMemory && !config.IsJobDisabled("cleanup-cache-memory") {
		enabledOperations = append(enabledOperations, "inputs.operation == 'clean_cache_memories'")
	}
	if hasLedgers {
		enabledOperations = append(enabledOperations, "inputs.operation == '"+maintenanceCompactLedgerOperation+"'")
	}
	completion := "''"
	if len(enabledOperations) > 0 {
		completion = "(" + strings.Join(enabledOperations, " || ") + ") && inputs.operation || ''"
	}
	if !config.IsJobDisabled("run_operation") {
		completion = "jobs.run_operation.outputs.operation || " + completion
	}
	return "${{ " + completion + " }}"
}
